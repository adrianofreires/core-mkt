// Package heard shows to the contacts of the clients the notices that [portal.Tell] left, in the bell of the portal and by
// e-mail (EM-92).
//
// A notice has only IDs. Each time, this package asks again, as the contact and with the policies of the module, whether they
// still see what it is about, and what happened to it since. So nobody hears of what the team took back, and no notice asks
// for an answer that somebody has already given.
package heard

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/accesses"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/corrections"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/reviews"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/signings"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// Latest is how many notices the panel of the bell has, and most how many the page has.
	Latest = 5
	most   = 100
	// counted is up to where the bell counts.
	counted = 10
)

// Store reads the notices of the contacts.
type Store struct {
	DB   *sql.DB
	Reg  *modules.Registry
	Door portal.Door
}

// What a notice says when it is not only what happened.
const (
	saysAnswered = "answered" // It waited for an answer, and has one.
	saysWrote    = "wrote"    // The team wrote to everyone.
	saysGiven    = "given"    // The client has sent what the agency needed.
)

// Row is a notice for a page.
type Row struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Says is the event, or what became of it.
	Says  string `json:"says"`
	Title string `json:"title"`
	// Within is the name of the project of a task, when the contact sees it.
	Within string `json:"within,omitempty"`
	// Version and Due are of what waits for an answer, and Count is how many files.
	Version int    `json:"version,omitzero"`
	Due     string `json:"due,omitempty"`
	Count   int    `json:"count,omitzero"`
	At      string `json:"at"`
	Read    bool   `json:"read"`
	Path    string `json:"path"`

	key, record string
}

type notice struct {
	Row
	event, sending string
	files          []string
}

const columns = `id::text, kind, event, record_key, record_id::text, COALESCE(sending_id::text, ''), ARRAY_TO_STRING(files, ' '), happened_at, read_at IS NOT NULL`

func scan(row sdk.Scanner, n *notice) error {
	var files string
	var at time.Time
	if err := row.Scan(&n.ID, &n.Kind, &n.event, &n.key, &n.record, &n.sending, &files, &at, &n.Read); err != nil {
		return err
	}
	n.files, n.At = strings.Fields(files), at.UTC().Format(time.RFC3339)

	return nil
}

func hears(who modules.Who) bool {
	p := who.Principal

	return p.ActorType == sdk.ActorClientUser && !p.IsPreview && p.ContactID != "" && p.PartyID != ""
}

// List returns the notices of a contact for the client whose portal they are in, the newest first.
func (s *Store) List(ctx context.Context, who modules.Who, limit int) (rows []Row, err error) {
	rows = []Row{}
	if !hears(who) {
		return rows, sdk.ErrNotFound
	}
	err = s.Reg.AsContact(ctx, s.DB, who, true, func(ctx context.Context, tx *sql.Tx) error {
		found, err := s.read(ctx, tx, who, "", most)
		if err != nil {
			return err
		}
		if rows, err = s.resolve(ctx, tx, who, found); len(rows) > limit {
			rows = rows[:limit]
		}

		return err
	})

	return rows, err
}

func (s *Store) read(ctx context.Context, tx *sql.Tx, who modules.Who, more string, limit int) (found []notice, err error) {
	p := who.Principal
	err = rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT `+columns+` FROM core.contact_notices
			WHERE tenant_id = $1 AND contact_id = $2 AND party_id = $3 AND happened_at > NOW() - make_interval(days => $4) `+more+`
			ORDER BY happened_at DESC, id DESC LIMIT $5`, p.TenantID, p.ContactID, p.PartyID, portal.KeptDays, limit)
		found, err = sdk.Collect(rows, err, scan)

		return err
	})

	return found, err
}

// Unread counts those that the bell would show, up to 10.
func (s *Store) Unread(ctx context.Context, who modules.Who) (count int, err error) {
	if !hears(who) {
		return 0, nil
	}
	err = s.Reg.AsContact(ctx, s.DB, who, true, func(ctx context.Context, tx *sql.Tx) error {
		found, err := s.read(ctx, tx, who, "AND read_at IS NULL", most)
		if err != nil || len(found) == 0 {
			return err
		}
		rows, err := s.resolve(ctx, tx, who, found)
		count = min(len(rows), counted)

		return err
	})

	return count, err
}

// resolve says what the notices are about now, as the contact of tx, and leaves out what they do not see any more.
func (s *Store) resolve(ctx context.Context, tx *sql.Tx, who modules.Who, found []notice) ([]Row, error) {
	ids := map[string][]string{}
	for _, n := range found {
		if !slices.Contains(ids[n.key], n.record) {
			ids[n.key] = append(ids[n.key], n.record)
		}
	}
	rows, abouts := make([]Row, 0, len(found)), map[string]map[string]*about{}
	for key, some := range ids {
		var err error
		if abouts[key], err = s.about(ctx, tx, who, key, some); err != nil {
			return nil, err
		}
	}
	files, err := s.files(ctx, tx, who, found)
	if err != nil {
		return nil, err
	}
	for _, n := range found {
		if it := abouts[n.key][n.record]; it != nil && it.says(&n, who.Principal.ContactID, files) {
			rows = append(rows, n.Row)
		}
	}

	return rows, nil
}

// about is a record as a contact sees it.
type about struct {
	title, within, path string
	state               sdk.PortalState
	// out is what waits for an answer about it, for a kind with versions.
	out *reviews.Out
	// asks is what a notice about an access says.
	asks string
	// signs says that the contact has to sign a document, and may do it now.
	signs bool
}

func (s *Store) about(ctx context.Context, tx *sql.Tx, who modules.Who, key string, ids []string) (map[string]*about, error) {
	if key == custom.SecretKey {
		return s.asks(ctx, tx, who, ids)
	}
	if key == corrections.Key {
		return s.company(ctx, tx, who)
	}
	res, found := s.Reg.Find(key), map[string]*about{}
	if res == nil {
		return found, nil
	}
	if res.Portal != nil {
		for _, id := range ids {
			item, err := s.Reg.OpenOut(ctx, tx, who, res, id)
			if errors.Is(err, sdk.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			it := &about{title: item.Title, state: item.State, path: portal.Path + "/" + res.Portal.Path + "/" + id}
			if it.signs, err = s.signs(ctx, tx, who, res, item); err != nil {
				return nil, err
			}
			if item.Within != nil {
				it.within = item.Within.Title
			}
			found[id] = it
		}

		return found, nil
	}
	briefs, err := s.Reg.ReadOut(ctx, tx, who, res, ids...)
	if errors.Is(err, sdk.ErrNotFound) {
		return found, nil
	}
	if err != nil {
		return nil, err
	}
	var outs map[string]reviews.Out
	if err := rls.AsSystem(ctx, tx, func() error {
		outs, err = reviews.Outs(ctx, tx, who.Principal.TenantID, who.Principal.PartyID, key, ids...)

		return err
	}); err != nil {
		return nil, err
	}
	for id, brief := range briefs {
		if out, sent := outs[id]; sent {
			found[id] = &about{title: brief.Title, path: portal.Path + "/" + res.Review.Client.Path + "/" + id, out: &out}
		}
	}

	return found, nil
}

// signs reports whether a record waits for the signature of the contact.
func (s *Store) signs(ctx context.Context, tx *sql.Tx, who modules.Who, res *modules.Resource, item *sdk.PortalItem) (bool, error) {
	all, err := (&signings.Store{DB: s.DB, Reg: s.Reg, Door: s.Door}).Awaiting(ctx, tx, who, res, item, false)

	return slices.ContainsFunc(all, func(one signings.Awaits) bool { return one.State == signings.StateSign }), err
}

// asks are what the agency needs of the accounts of the client (EM-94).
func (s *Store) asks(ctx context.Context, tx *sql.Tx, who modules.Who, ids []string) (found map[string]*about, err error) {
	found = map[string]*about{}
	if !accesses.Opens(s.Reg, who.Principal) {
		return found, nil
	}

	return found, rls.AsSystem(ctx, tx, func() error {
		all, err := accesses.HearsOf(ctx, tx, who.Principal.TenantID, who.Principal.PartyID, ids...)
		for id, one := range all {
			says := saysGiven
			if one.What != "" {
				says = "asked_" + one.What
			}
			found[id] = &about{title: one.Name, path: portal.Path + "/" + auth.AreaAccesses, asks: says}
		}

		return err
	})
}

// company is the answer of the agency to a request about the data of the client (EM-117), while there is not another one.
func (s *Store) company(ctx context.Context, tx *sql.Tx, who modules.Who) (found map[string]*about, err error) {
	found = map[string]*about{}
	p := who.Principal
	if p.ActorType != sdk.ActorClientUser || !p.SeesArea(auth.AreaCompany) {
		return found, nil
	}

	return found, rls.AsSystem(ctx, tx, func() error {
		name, answered, err := corrections.Answered(ctx, tx, p.TenantID, p.PartyID)
		if answered {
			found[p.PartyID] = &about{title: name, path: corrections.Path}
		}

		return err
	})
}

// files are those of the notices that the client still sees.
func (s *Store) files(ctx context.Context, tx *sql.Tx, who modules.Who, found []notice) (shown []string, err error) {
	ids := []string{}
	for _, n := range found {
		ids = append(ids, n.files...)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	err = rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text FROM core.attachments
			WHERE tenant_id = $1 AND id = ANY($2::uuid[]) AND shown_to = $3 AND deleted_at IS NULL AND state = 'ready'`, who.Principal.TenantID, ids, who.Principal.PartyID)
		shown, err = sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })

		return err
	})

	return shown, err
}

// says fills a notice, or reports that there is nothing to say any more.
func (a *about) says(n *notice, contact string, files []string) bool {
	n.Title, n.Within, n.Path, n.Says = a.title, a.within, a.path, n.event
	waits := a.out != nil && a.out.Sending == n.sending && slices.Contains(a.out.Waits, contact)
	if waits {
		n.Version, n.Due = a.out.Version, a.out.Due
	}
	switch n.event {
	case portal.EventSent:
		if !waits {
			n.Says = saysAnswered
		}

		return a.out != nil && a.out.Sending == n.sending
	case portal.EventWaits:
		return waits
	case portal.EventReplied:
		if a.out == nil {
			n.Says = saysWrote
		}
	case portal.EventAsked:
		n.Says = a.asks

		return a.asks != ""
	case portal.EventSigns:
		return a.signs
	case portal.EventEnding, portal.EventAmount:
		return a.state != sdk.PortalEnded
	case portal.EventDone:
		return a.state == sdk.PortalDone
	case portal.EventFiles:
		seen := map[string]bool{}
		for _, id := range n.files {
			if slices.Contains(files, id) {
				seen[id] = true
			}
		}
		n.Count = len(seen)

		return n.Count > 0
	}

	return true
}

// Read marks some notices of a contact as read, or all of them when ids is empty. An e-mail about them that still waits does not go.
func (s *Store) Read(ctx context.Context, who modules.Who, ids ...string) error {
	if !hears(who) {
		return sdk.ErrNotFound
	}
	for _, id := range ids {
		if !sdk.IsID(id) {
			return sdk.ErrNotFound
		}
	}

	return s.mark(ctx, who.Principal, `(CARDINALITY($4::uuid[]) = 0 OR id = ANY($4::uuid[]))`, append([]string{}, ids...))
}

// Opened marks as read what a contact had about a record that they have on their screen, also one who came by a link.
func (s *Store) Opened(ctx context.Context, who modules.Who, key, record string) error {
	p := who.Principal
	if p.IsPreview || p.ContactID == "" || p.PartyID == "" {
		return nil
	}

	return s.mark(ctx, p, `record_key = $4 AND record_id = $5`, key, record)
}

func (s *Store) mark(ctx context.Context, p *auth.Principal, which string, args ...any) error {
	return rls.WithSystemTx(ctx, s.DB, p.TenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE core.contact_notices SET read_at = NOW(), mail_at = NULL
			WHERE tenant_id = $1 AND contact_id = $2 AND party_id = $3 AND read_at IS NULL AND `+which, append([]any{p.TenantID, p.ContactID, p.PartyID}, args...)...)

		return err
	})
}

// Go returns the page of a notice, and marks it as read. It is empty for one whose record the contact does not see any more.
func (s *Store) Go(ctx context.Context, who modules.Who, id string) (path string, err error) {
	if !hears(who) || !sdk.IsID(id) {
		return "", sdk.ErrNotFound
	}
	err = s.Reg.AsContact(ctx, s.DB, who, true, func(ctx context.Context, tx *sql.Tx) error {
		var one notice
		if err := rls.AsSystem(ctx, tx, func() error {
			p := who.Principal

			return scan(tx.QueryRowContext(ctx, `SELECT `+columns+` FROM core.contact_notices WHERE tenant_id = $1 AND contact_id = $2 AND party_id = $3 AND id = $4`,
				p.TenantID, p.ContactID, p.PartyID, id), &one)
		}); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return sdk.ErrNotFound
			}

			return err
		}
		rows, err := s.resolve(ctx, tx, who, []notice{one})
		if len(rows) > 0 {
			path = rows[0].Path
		}

		return err
	})
	if err != nil {
		return "", err
	}

	return path, s.Read(ctx, who, id)
}
