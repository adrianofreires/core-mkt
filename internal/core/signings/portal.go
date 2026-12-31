package signings

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the documents of the portal (EM-113). A contact signs there with the link that the agency already sent them,
// without the token: they are signed in with the same e-mail. Nobody else signs, and every rule of a link stays.

// PortalPath is where a contact reads and signs.
const PortalPath = "/portal/to-sign"

// Awaits is a document that waits for signatures, for whoever sees it in the portal.
type Awaits struct {
	// Sign is what the address of the page to sign has, or empty for who does not sign it.
	Sign  string `json:"sign,omitempty"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Code  string `json:"code"`
	Until string `json:"until"`
	// Names are who still has to sign for the client, and State is that of the link of the contact.
	Names []string `json:"names"`
	State string   `json:"state,omitempty"`
	// Paper is the text, for who only reads it. A list has none.
	Paper *GuestPaper `json:"paper,omitempty"`
}

// emailOf is the account of a contact, also while somebody of the agency sees the portal as them. tx is of the system.
func emailOf(ctx context.Context, tx *sql.Tx, who modules.Who) (email string, err error) {
	p := who.Principal
	if p.ContactID == "" { // A preview may be of nobody in particular.
		return "", nil
	}
	err = tx.QueryRowContext(ctx, `
		SELECT u.email FROM core.portal_accesses a
		JOIN core.memberships m ON m.tenant_id = a.tenant_id AND m.id = a.membership_id AND m.status = 'active' AND m.deleted_at IS NULL
		JOIN core.users u ON u.id = m.user_id
		WHERE a.tenant_id = $1 AND a.party_id = $2 AND a.contact_id = $3`, p.TenantID, p.PartyID, p.ContactID).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}

	return email, err
}

// Awaiting returns the documents of a record that wait for signatures by a link. The caller has opened the record as the contact,
// in tx. texts asks for those that somebody else signs.
func (s *Store) Awaiting(ctx context.Context, tx *sql.Tx, who modules.Who, res *modules.Resource, item *sdk.PortalItem, texts bool) (all []Awaits, err error) {
	all = []Awaits{}
	if len(item.Waits) == 0 || !s.Open() {
		return all, nil
	}

	return all, rls.AsSystem(ctx, tx, func() error {
		tenant := who.Principal.TenantID
		settings, err := papers.SignSettingsOf(ctx, tx, tenant)
		if err != nil || !settings.Enabled {
			return err
		}
		email, err := emailOf(ctx, tx, who)
		if err != nil {
			return err
		}
		day, err := today(ctx, tx, tenant)
		if err != nil {
			return err
		}
		for _, one := range item.Waits {
			paper := s.Reg.Sibling(res, one.Kind)
			if paper == nil {
				continue
			}
			versions, err := papers.Of{Tenant: tenant, Key: paper.ListKey(), ID: one.ID}.Signings(ctx, tx)
			if err != nil {
				return err
			}
			now := current(versions)
			if now == nil {
				continue
			}
			d, err := sent(ctx, tx, tenant, now.ID)
			if err != nil {
				return err
			}
			if d == nil || d.closed || d.until < day {
				continue
			}
			it := Awaits{Kind: one.Kind, Until: d.until, Names: []string{}}
			for i, person := range now.People {
				if person.Side == papers.Client && now.Standing(i) == nil {
					it.Names = append(it.Names, person.Name)
				}
			}
			for _, to := range d.people {
				if email == "" || !strings.EqualFold(to.email, email) || now.People[to.person].Side != papers.Client || now.Standing(to.person) != nil || !s.Door.Lets(to.email) {
					continue
				}
				l, err := s.find(ctx, tx, tenant, `r.id = $2::uuid`, to.id)
				if err != nil {
					return err
				}
				it.Sign, it.State = to.id, l.state()
			}
			page, err := keptPage(ctx, tx, papers.Of{Tenant: tenant, Key: paper.ListKey(), ID: one.ID}, now)
			if err != nil {
				return err
			}
			it.Title, it.Code = page.Title, page.Code
			if texts && it.Sign == "" {
				if it.Paper, err = drawn(ctx, tx, tenant, page, now.Version); err != nil {
					return err
				}
			}
			all = append(all, it)
		}

		return nil
	})
}

// AsContact lets a contact use their own link without its token, or answers sdk.ErrNotFound. Every request asks again: the agency
// may have taken the document out of the portal, or the contact out of the area. path is the page of the record.
func (s *Store) AsContact(ctx context.Context, who modules.Who, recipient, ip, agent string) (came Came, path string, err error) {
	p := who.Principal
	if p.ActorType != sdk.ActorClientUser || !s.Open() || !sdk.IsID(recipient) {
		return came, "", sdk.ErrNotFound
	}
	err = s.Reg.AsContact(ctx, s.DB, who, true, func(ctx context.Context, tx *sql.Tx) error {
		var l *link
		var h held
		if err := rls.AsSystem(ctx, tx, func() (err error) {
			if l, err = s.find(ctx, tx, p.TenantID, `r.id = $2::uuid`, recipient); err != nil {
				return err
			}
			email, err := emailOf(ctx, tx, who)
			if err != nil {
				return err
			}
			if email == "" || !strings.EqualFold(email, l.email) || !l.converses() {
				return sdk.ErrNotFound
			}
			h, err = s.holder(ctx, tx, p.TenantID, l.sending.author, l.key, l.record)

			return err
		}); err != nil {
			return err
		}
		// The policies of the module say whether it is of this client, and still shown.
		if _, err := s.Reg.OpenOut(ctx, tx, who, h.res, h.id); err != nil {
			return err
		}
		path = "/portal/" + h.res.Portal.Path + "/" + h.id
		came = Came{Tenant: p.TenantID, Recipient: l.id, Proved: l.id, Member: p.MembershipID, IP: ip, Agent: agent}

		return nil
	})

	return came, path, err
}

// Finished marks which documents of a record have a signed PDF that the client may download. The caller has opened the record as
// the contact, in tx.
func (s *Store) Finished(ctx context.Context, tx *sql.Tx, who modules.Who, res *modules.Resource, item *sdk.PortalItem) error {
	return rls.AsSystem(ctx, tx, func() error {
		for _, one := range papersOf(item) {
			done, err := s.finished(ctx, tx, who, res, one)
			if err != nil {
				return err
			}
			one.Ready = done.has()
		}

		return nil
	})
}

func papersOf(item *sdk.PortalItem) (all []*sdk.PortalPaper) {
	all = append(all, item.Paper)
	for i := range item.Past {
		all = append(all, item.Past[i].Paper)
	}

	return slices.DeleteFunc(all, func(one *sdk.PortalPaper) bool { return one == nil })
}

// done is a signed PDF: the copy of the system, or a file that somebody of the agency kept.
type done struct {
	signing *papers.Signing
	of      papers.Of
	file    string
}

func (d done) has() bool { return d.signing != nil || d.file != "" }

func (s *Store) finished(ctx context.Context, tx *sql.Tx, who modules.Who, res *modules.Resource, one *sdk.PortalPaper) (d done, err error) {
	paper := s.Reg.Sibling(res, one.Kind)
	if paper == nil {
		return d, nil
	}
	d.of = papers.Of{Tenant: who.Principal.TenantID, Key: paper.ListKey(), ID: one.ID}
	all, err := d.of.Signings(ctx, tx)
	if err != nil {
		return d, err
	}
	if now := current(all); now != nil && now.Complete() {
		var have bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM core.signed_copies WHERE tenant_id = $1 AND signing_id = $2)`, d.of.Tenant, now.ID).Scan(&have); err != nil {
			return d, err
		}
		if have {
			d.signing = now

			return d, nil
		}
	}
	files, err := d.of.SignedFiles(ctx, tx)
	if err != nil || len(files) == 0 {
		return d, err
	}
	found, err := s.Files.Look(ctx, tx, who, files)
	for _, id := range files {
		if found[id].State == "ready" {
			d.file = id

			break
		}
	}

	return d, err
}

// SignedOf returns the signed PDF of a document that a contact sees, or the address of the storage that has it.
func (s *Store) SignedOf(ctx context.Context, who modules.Who, res *modules.Resource, id, paper string) (name string, file []byte, address string, err error) {
	var d done
	if err := s.Reg.AsContact(ctx, s.DB, who, true, func(ctx context.Context, tx *sql.Tx) error {
		item, err := s.Reg.OpenOut(ctx, tx, who, res, id)
		if err != nil {
			return err
		}
		all := papersOf(item)
		at := slices.IndexFunc(all, func(one *sdk.PortalPaper) bool { return one.ID == paper })
		if at < 0 {
			return sdk.ErrNotFound
		}

		return rls.AsSystem(ctx, tx, func() error {
			if d, err = s.finished(ctx, tx, who, res, all[at]); err != nil || d.signing == nil {
				return err
			}
			page, err := keptPage(ctx, tx, d.of, d.signing)
			if err != nil {
				return err
			}
			name = page.Code + ".pdf"
			file, _, err = copyOf(ctx, tx, d.of.Tenant, d.signing.ID)

			return err
		})
	}); err != nil {
		return "", nil, "", err
	}
	if !d.has() {
		return "", nil, "", sdk.ErrNotFound
	}
	if d.file != "" { // It is among the files of the record.
		address, err = s.Files.OpenShared(ctx, who, res.ListKey(), id, d.file, true)
	}

	return name, file, address, err
}
