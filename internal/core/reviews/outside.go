package reviews

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/comments"
	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has what the team sends to a client, and the answers (EM-91). The client only approves or asks for a change.

// Store is what the versions need of the rest of the Core.
type Store struct {
	Files *files.Store
	Door  portal.Door
}

// sending is a version that went to the client.
type sending struct {
	id, version, party, author, message, due string
	needsAll                                 bool
	at                                       time.Time
	// back is when somebody of the team took it back, before anyone answered.
	back   time.Time
	backBy string
	// to are the contacts who were asked, with their names of that day.
	to      []Named
	answers []reply
}

// reply is an answer of a contact. by is who of the team wrote it down, when via is "team".
type reply struct {
	sending, contact, name, email, kind, message, via, by, ip, sum string
	final                                                          bool
	reasons                                                        []string
	at                                                             time.Time
}

// Named is someone, for a page.
type Named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (s *sending) needed() int {
	if s.needsAll {
		return len(s.to)
	}

	return 1
}

// approvals are the contacts who approved.
func (s *sending) approvals() (contacts []string) {
	for _, a := range s.answers {
		if a.kind == approve {
			contacts = append(contacts, a.contact)
		}
	}

	return contacts
}

func (s *sending) state() string {
	switch {
	case slices.ContainsFunc(s.answers, func(a reply) bool { return a.kind == change }):
		return sdk.ReviewClientChanges
	case len(s.approvals()) >= s.needed():
		return sdk.ReviewClientApproved
	}

	return sdk.ReviewWithClient
}

// missing are those who may still answer.
func (s *sending) missing() []Named {
	left := []Named{}
	if s.state() != sdk.ReviewWithClient {
		return left
	}
	for _, one := range s.to {
		if !slices.ContainsFunc(s.answers, func(a reply) bool { return a.contact == one.ID }) {
			left = append(left, one)
		}
	}

	return left
}

func (s *sending) waitsFor(contact string) bool {
	return slices.ContainsFunc(s.missing(), func(one Named) bool { return one.ID == contact })
}

func readSendings(ctx context.Context, tx *sql.Tx, tenant string, versions []string) ([]*sending, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, version_id::text, party_id::text, author_id::text, message, COALESCE(due_on::text, ''), needs_all, created_at, withdrawn_at, COALESCE(withdrawn_by::text, '')
		FROM core.review_sendings WHERE tenant_id = $1 AND version_id = ANY($2::uuid[]) ORDER BY created_at, id`, tenant, versions)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, one **sending) error {
		s, back := &sending{}, sql.NullTime{}
		*one = s
		err := row.Scan(&s.id, &s.version, &s.party, &s.author, &s.message, &s.due, &s.needsAll, &s.at, &back, &s.backBy)
		s.back = back.Time

		return err
	})
	if err != nil || len(all) == 0 {
		return all, err
	}
	ids, byID := []string{}, map[string]*sending{}
	for _, s := range all {
		ids, byID[s.id] = append(ids, s.id), s
	}
	type recipient struct {
		sending string
		Named
	}
	rows, err = tx.QueryContext(ctx, `
		SELECT sending_id::text, contact_id::text, name FROM core.review_recipients
		WHERE tenant_id = $1 AND sending_id = ANY($2::uuid[]) ORDER BY LOWER(name), contact_id`, tenant, ids)
	people, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *recipient) error { return row.Scan(&one.sending, &one.ID, &one.Name) })
	if err != nil {
		return nil, err
	}
	for _, one := range people {
		byID[one.sending].to = append(byID[one.sending].to, one.Named)
	}
	rows, err = tx.QueryContext(ctx, `
		SELECT sending_id::text, contact_id::text, name, answer, message, via, COALESCE(recorded_by::text, ''), fingerprint, final, to_json(reasons)::text, created_at
		FROM core.review_answers WHERE tenant_id = $1 AND sending_id = ANY($2::uuid[]) ORDER BY created_at, id`, tenant, ids)
	answers, err := sdk.Collect(rows, err, func(row sdk.Scanner, a *reply) error {
		var reasons string
		if err := row.Scan(&a.sending, &a.contact, &a.name, &a.kind, &a.message, &a.via, &a.by, &a.sum, &a.final, &reasons, &a.at); err != nil {
			return err
		}

		return json.Unmarshal([]byte(reasons), &a.reasons)
	})
	for _, a := range answers {
		byID[a.sending].answers = append(byID[a.sending].answers, a)
	}

	return all, err
}

func (h *history) version(id string) *version {
	for _, v := range h.versions {
		if v.id == id {
			return v
		}
	}

	return nil
}

// keep writes an answer to s, which nobody changes from then on.
func (h *history) keep(ctx context.Context, tx *sql.Tx, tenant string, s *sending, a reply) error {
	contents, sum, err := h.version(s.version).seal(ctx, tx, tenant)
	if err != nil {
		return err
	}
	a.final = a.kind == approve && len(s.approvals())+1 >= s.needed()
	if a.reasons == nil {
		a.reasons = []string{}
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO core.review_answers (id, tenant_id, sending_id, contact_id, name, email, answer, final, reasons, message, via, recorded_by, ip_address, fingerprint, contents)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::text[], $10, $11, NULLIF($12, '')::uuid, NULLIF($13, '')::inet, $14, $15)`,
		sdk.NewID(), tenant, s.id, a.contact, a.name, a.email, a.kind, a.final, a.reasons, a.message, a.via, a.by, a.ip, sum, contents)

	return err
}

// hears are who of the team is told what the client did.
func (h *history) hears(of sdk.Reviewing, s *sending) []string {
	all := []string{}
	for _, one := range []string{s.author, h.version(s.version).author, of.Author} {
		if one != "" && !slices.Contains(all, one) {
			all = append(all, one)
		}
	}

	return all
}

// speaks answers how a record goes to its client, for a person who may send it there, take it back, and write to them.
func speaks(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string) (of sdk.Reviewing, client string, err error) {
	if of, err = modules.Reviewing(ctx, tx, res, id); err != nil {
		return of, "", err
	}
	if res.Review.Client == nil || of.Client == "" || !tx.Can(res.Review.Client.Permission) {
		return of, "", sdk.ErrNotFound
	}
	raw, _, who := modules.Inside(tx)
	client, err = portal.NameOf(ctx, raw, who.Principal, of.Client)
	if err == nil && client == "" {
		err = sdk.ErrNotFound
	}

	return of, client, err
}

// locked runs fn as the system, after everything else about the versions of the record.
func locked(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string, fn func(raw *sql.Tx, tenant string, h *history) error) error {
	raw, _, who := modules.Inside(tx)

	return rls.AsSystem(ctx, raw, func() error {
		if err := comments.Lock(ctx, raw, res.ListKey(), id); err != nil {
			return err
		}
		h, err := read(ctx, raw, who.Principal.TenantID, res.ListKey(), id)
		if err != nil {
			return err
		}

		return fn(raw, who.Principal.TenantID, h)
	})
}

var movedOn = &sdk.Changed{Key: "core.reviews.decided"}

// Sending is a version as somebody sends it to the client.
type Sending struct {
	To []string
	// All asks everyone in To to approve, and not only one of them.
	All          bool
	Due, Message string
	Seen         int
}

func trimmed(text string) string {
	return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\x00", ""))
}

func short(message string) (string, error) {
	if message = trimmed(message); utf8.RuneCountInString(message) > maxNote {
		return "", &sdk.FieldError{Field: "message", Key: "core.form.too_long", Values: map[string]any{"max": maxNote}}
	}

	return message, nil
}

// Send shows the last version to the client, once the team approved it.
func (s *Store) Send(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string, c Sending) error {
	of, _, err := speaks(ctx, tx, res, id)
	if err != nil {
		return err
	}
	if open, err := tx.InPortal(ctx, res.Review.Client.Area); err != nil || !open || of.Closed {
		return firstOf(err, sdk.ErrNotFound)
	}
	if c.Message, err = short(c.Message); err != nil {
		return err
	}
	if c.Due != "" {
		today, err := tx.Today(ctx)
		if err != nil {
			return err
		}
		if _, err := time.Parse(time.DateOnly, c.Due); err != nil || c.Due < today {
			return &sdk.FieldError{Field: "due", Key: "core.reviews.out_past"}
		}
	}
	// The policies of the database show a client to its own people only when the agency shares it. The person sees the client.
	raw, _, who := modules.Inside(tx)
	shared, err := raw.ExecContext(ctx, `
		UPDATE core.parties SET visibility = 'client_visible' WHERE tenant_id = $1 AND id = $2 AND status = 'active' AND deleted_at IS NULL`, who.Principal.TenantID, of.Client)
	if err != nil {
		return err
	}
	if count, err := shared.RowsAffected(); err != nil || count == 0 {
		return firstOf(err, &sdk.FieldError{Field: "form", Key: "core.portal_access.archived"})
	}
	chosen, to := []portal.Approver{}, []string{}
	number, mailed := 0, false
	if err := locked(ctx, tx, res, id, func(raw *sql.Tx, tenant string, h *history) error {
		now, last := h.standing(of), h.last(true)
		if last == nil || now.Version != c.Seen {
			return &sdk.Changed{Key: "core.reviews.newer"}
		}
		if now.State != sdk.ReviewApproved {
			return movedOn
		}
		all, err := s.Door.Approvers(ctx, raw, tenant, of.Client, res.Review.Client.Area)
		if err != nil {
			return err
		}
		for _, one := range all {
			if one.Way != "" && slices.Contains(c.To, one.ID) {
				chosen = append(chosen, one)
			}
		}
		if len(chosen) == 0 {
			return &sdk.FieldError{Field: "to", Key: "core.reviews.out_nobody"}
		}
		if _, _, err := last.seal(ctx, raw, tenant); err != nil {
			return err
		}
		number = last.number
		sent := sdk.NewID()
		if _, err := raw.ExecContext(ctx, `
			INSERT INTO core.review_sendings (id, tenant_id, version_id, party_id, author_id, needs_all, due_on, message) VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, '')::date, $8)`,
			sent, tenant, last.id, of.Client, who.Principal.MembershipID, c.All && len(chosen) > 1, c.Due, c.Message); err != nil {
			return err
		}
		for _, one := range chosen {
			if _, err := raw.ExecContext(ctx, `INSERT INTO core.review_recipients (tenant_id, sending_id, contact_id, name) VALUES ($1, $2, $3, $4)`, tenant, sent, one.ID, one.Name); err != nil {
				return err
			}
			to = append(to, one.ID)
			mailed = mailed || one.Hears == portal.HearsMail
		}

		return portal.Tell(ctx, raw, tenant, portal.Heard{Client: of.Client, Kind: portal.Pieces, Event: portal.EventSent, Key: res.ListKey(), Record: id, To: to, Sending: sent})
	}); err != nil {
		return err
	}
	said := "core.reviews.out_sent"
	if mailed {
		said = "core.reviews.out_sent_mailed"
	}
	tx.Say(said, map[string]any{"version": number, "count": len(chosen), "name": chosen[0].Name, "minutes": int(portal.LetterWait.Minutes())})

	return Settle(ctx, tx, res, id)
}

// Withdraw takes the last version back from the client, while nobody has answered.
func Withdraw(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string) error {
	of, _, err := speaks(ctx, tx, res, id)
	if err != nil {
		return err
	}
	_, _, who := modules.Inside(tx)
	if err := locked(ctx, tx, res, id, func(raw *sql.Tx, tenant string, h *history) error {
		out := h.out()
		if h.standing(of).State != sdk.ReviewWithClient || len(out.answers) > 0 {
			return movedOn
		}
		_, err := raw.ExecContext(ctx, `UPDATE core.review_sendings SET withdrawn_at = CLOCK_TIMESTAMP(), withdrawn_by = $3 WHERE tenant_id = $1 AND id = $2`, tenant, out.id, who.Principal.MembershipID)

		return err
	}); err != nil {
		return err
	}
	tx.Say("core.reviews.out_taken", nil)

	return Settle(ctx, tx, res, id)
}

// Registered is an answer that came in another way, such as by telephone. It proves less, and says who wrote it down.
type Registered struct {
	Contact, Kind, Message string
	Seen                   int
}

// Register keeps one.
func Register(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string, r Registered) error {
	of, _, err := speaks(ctx, tx, res, id)
	if err != nil {
		return err
	}
	if r.Kind != approve && r.Kind != change {
		return sdk.ErrNotFound
	}
	if r.Message, err = short(r.Message); err != nil {
		return err
	}
	if r.Message == "" {
		return &sdk.FieldError{Field: "message", Key: "core.reviews.register_how"}
	}
	_, _, who := modules.Inside(tx)
	var name string
	var hears []string
	if err := locked(ctx, tx, res, id, func(raw *sql.Tx, tenant string, h *history) error {
		out, now := h.out(), h.standing(of)
		if now.Version != r.Seen || now.State != sdk.ReviewWithClient || !out.waitsFor(r.Contact) {
			return movedOn
		}
		for _, one := range out.missing() {
			if one.ID == r.Contact {
				name = one.Name
			}
		}
		hears = h.hears(of, out)

		return h.keep(ctx, raw, tenant, out, reply{contact: r.Contact, name: name, kind: r.Kind, message: r.Message, via: "team", by: who.Principal.MembershipID, ip: who.IP})
	}); err != nil {
		return err
	}
	tx.Tell(sdk.Event{Notice: sdk.NoticeStatus, Kind: res.Kind, ID: id, To: hears, Change: told("registered_"+r.Kind, name)})
	tx.Say("core.reviews.registered", map[string]any{"name": name})

	return Settle(ctx, tx, res, id)
}

func told(what, name string) *sdk.Change {
	return &sdk.Change{Label: "core.reviews.told_client_" + what, From: name}
}
