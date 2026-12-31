package signings

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has who signs for the agency, with their own account and the second factor (EM-111). They read what waits for them
// even without seeing the record: they answer for the company in the text, and the text says it all.

// Mine is a version that waits for the signature of a person.
type Mine struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Code   string `json:"code"`
	Client string `json:"client"`
	For    string `json:"for"`
	Job    string `json:"job,omitempty"`
	Until  string `json:"until"`
	// Phrase is what they accept.
	Phrase string `json:"phrase"`
	// Read says that they opened it, and only then they may sign it.
	Read bool `json:"read"`
}

// MaxMine is how many somebody signs at once.
const MaxMine = 20

// placeOf returns where somebody of the team is among the people of a version, or below zero.
func placeOf(now *papers.Signing, member string) int {
	return slices.IndexFunc(now.People, func(one papers.Person) bool { return inHere(one) && one.Member == member })
}

// mine finds a version that waits for a person now. tx is of the system.
func (s *Store) mine(ctx context.Context, tx *sql.Tx, p *auth.Principal, signing string) (*link, error) {
	l := &link{tenant: p.TenantID, email: p.Email}
	settings, err := papers.SignSettingsOf(ctx, tx, p.TenantID)
	if err != nil {
		return nil, err
	}
	if !settings.Enabled {
		return nil, sdk.ErrNotFound
	}
	if l.sending, err = sent(ctx, tx, p.TenantID, signing); err != nil {
		return nil, err
	}
	if l.sending == nil {
		return nil, sdk.ErrNotFound
	}
	if err := tx.QueryRowContext(ctx, `SELECT record_key, record_id::text FROM core.signings WHERE tenant_id = $1 AND id = $2`, p.TenantID, signing).Scan(&l.key, &l.record); err != nil {
		return nil, err
	}

	if err := s.load(ctx, tx, l, signing); err != nil {
		return nil, err
	}
	if l.place = placeOf(l.now, p.MembershipID); l.place < 0 {
		return nil, sdk.ErrNotFound
	}
	// The last day is of the links. Whoever answers for the agency may still sign after it.
	if state := l.state(); state != StateSign && state != StateLate || !l.sending.turn(l.now, l.place) {
		return nil, sdk.ErrNotFound
	}

	return l, nil
}

// Waiting returns what a person has to sign for the agency, the oldest first.
func (s *Store) Waiting(ctx context.Context, p *auth.Principal) (all []Mine, err error) {
	all = []Mine{}
	if !s.Open() || p.ActorType != sdk.ActorAgencyMember || p.IsPreview {
		return all, nil
	}
	err = rls.WithSystemTx(ctx, s.DB, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		type one struct {
			id   string
			read bool
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT s.id::text, EXISTS (SELECT 1 FROM core.sign_reads r WHERE r.tenant_id = s.tenant_id AND r.signing_id = s.id AND r.membership_id = $2)
			FROM core.sign_sendings d JOIN core.signings s ON s.tenant_id = d.tenant_id AND s.id = d.signing_id
			WHERE d.tenant_id = $1 AND d.closed_at IS NULL AND s.people @> JSONB_BUILD_ARRAY(JSONB_BUILD_OBJECT('side', 'agency', 'member', $2::text)) ORDER BY d.id`, p.TenantID, p.MembershipID)
		found, err := sdk.Collect(rows, err, func(row sdk.Scanner, o *one) error { return row.Scan(&o.id, &o.read) })
		if err != nil {
			return err
		}
		for _, o := range found {
			l, err := s.mine(ctx, tx, p, o.id)
			if ignore(err) != nil {
				return err
			}
			if err != nil {
				continue
			}
			who := l.person()
			it := Mine{ID: o.id, Title: l.page.Title, Code: l.page.Code, For: who.For, Job: who.Job, Until: l.sending.until, Phrase: l.sending.phrase, Read: o.read}
			for _, other := range l.now.People {
				if other.Side == papers.Client && it.Client == "" {
					it.Client = other.For
					if it.Client == "" {
						it.Client = other.Name
					}
				}
			}
			all = append(all, it)
		}

		return nil
	})

	return all, err
}

// ReadMine opens a version for who signs it for the agency, and keeps that they did.
func (s *Store) ReadMine(ctx context.Context, p *auth.Principal, signing string) (g *Guest, err error) {
	if !s.Open() || p.ActorType != sdk.ActorAgencyMember || p.IsPreview {
		return nil, sdk.ErrNotFound
	}
	err = s.system(ctx, p.TenantID, func(ctx context.Context, tx *sql.Tx) error {
		l, err := s.mine(ctx, tx, p, signing)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO core.sign_reads (tenant_id, signing_id, membership_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, p.TenantID, signing, p.MembershipID); err != nil {
			return err
		}
		g = &Guest{ID: l.now.ID, State: StateSign}
		if err := l.fill(ctx, tx, g, papers.SignSettings{}); err != nil {
			return err
		}
		if g.Paper.Look.Logo != "" { // The team has it at an address of its own.
			look, err := papers.LookOf(ctx, tx, p.TenantID)
			g.Paper.Look.Logo = look.Logo

			return err
		}

		return nil
	})

	return g, err
}

// SignMine signs a version for the agency. The caller has asked the person for their second factor just now.
func (s *Store) SignMine(ctx context.Context, p *auth.Principal, signing, ip, agent string) error {
	if !s.Open() || p.ActorType != sdk.ActorAgencyMember || p.IsPreview || !p.HasSecondFactor {
		return sdk.ErrNotFound
	}

	return s.system(ctx, p.TenantID, func(ctx context.Context, tx *sql.Tx) error {
		first, err := s.mine(ctx, tx, p, signing)
		if err != nil {
			return err
		}
		if err := s.asSigner(ctx, tx, first, ip, sdk.SignPerson, func(sdk.Tx) (*link, error) {
			l, err := s.mine(ctx, tx, p, signing)
			if err != nil {
				return nil, err
			}
			var read bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM core.sign_reads WHERE tenant_id = $1 AND signing_id = $2 AND membership_id = $3)`, p.TenantID, signing, p.MembershipID).Scan(&read); err != nil {
				return nil, err
			}
			if !read {
				return nil, refuse("signing", "core.sign.read_first", nil)
			}
			who := l.person()
			proof := &papers.Proof{Name: p.FullName, Document: who.Document, Email: p.Email, SecondFactor: true, IP: ip, Browser: browserOf(agent)}
			if err := l.prove(ctx, tx, proof); err != nil {
				return nil, err
			}

			return l, l.of().Happen(ctx, tx, p, l.now.ID, papers.Event{Kind: papers.Signed, Person: l.place, On: l.day, Place: papers.BySystem, Proof: proof})
		}); err != nil {
			return err
		}
		module, kind, _ := strings.Cut(first.key, ".")

		return auth.Audit(ctx, tx, p.TenantID, p.UserID, module+"."+kind+".signed_here", kind, first.record, ip)
	})
}
