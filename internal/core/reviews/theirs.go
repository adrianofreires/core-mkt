package reviews

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/comments"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file is what a contact sees and does, in the portal or by a link. Everything runs in a transaction of the contact, and
// starts with [modules.Registry.ReadOut], where the policies of the module decide what exists for them. Then it reads as the
// system, and only what somebody sent to their client: a draft, a version that the team still discusses, a comment or a
// decision of the team is not in any of these answers.

// The situations of a record for the client.
const (
	theirsWaits    = "waits"
	theirsChanges  = "changes"
	theirsApproved = "approved"
)

// most is how many records the list has, the newest first.
const most = 200

// Theirs is a record as the client sees it in a list.
type Theirs struct {
	ID string `json:"id"`
	sdk.ClientBrief
	State string `json:"state"`
	// Waits are the names of who may still answer, and Turn says that whoever looks is one of them.
	Waits []string `json:"waits"`
	Turn  bool     `json:"turn"`
	Due   string   `json:"due,omitempty"`
	Cover string   `json:"cover,omitempty"`
}

// live is what a client has of a record now: the last version that went there and did not come back. What the team does
// afterwards changes nothing here until it sends another one.
func (h *history) live(client string) *sending {
	for _, s := range slices.Backward(h.sendings) {
		if s.back.IsZero() && s.party == client {
			return s
		}
	}

	return nil
}

func (s *sending) theirs(who modules.Who, approves bool) (state string, waits []string, turn bool) {
	state = map[string]string{sdk.ReviewWithClient: theirsWaits, sdk.ReviewClientChanges: theirsChanges, sdk.ReviewClientApproved: theirsApproved}[s.state()]
	waits = []string{}
	for _, one := range s.missing() {
		waits = append(waits, one.Name)
	}

	return state, waits, approves && s.waitsFor(who.Principal.ContactID)
}

// List returns what the client received of a kind of record, in a transaction of [modules.Registry.AsContact].
func (s *Store) List(ctx context.Context, tx *sql.Tx, who modules.Who, res *modules.Resource) (list []Theirs, err error) {
	p := who.Principal
	list = []Theirs{}
	ids := []string{}
	if err := rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT v.record_id::text FROM core.review_sendings s JOIN core.review_versions v ON v.tenant_id = s.tenant_id AND v.id = s.version_id
			WHERE s.tenant_id = $1 AND s.party_id = $2 AND s.withdrawn_at IS NULL AND v.record_key = $3
			GROUP BY v.record_id ORDER BY MAX(s.created_at) DESC, v.record_id LIMIT $4`, p.TenantID, p.PartyID, res.ListKey(), most)
		ids, err = sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })

		return err
	}); err != nil {
		return nil, err
	}
	briefs, err := s.Files.Reg.ReadOut(ctx, tx, who, res, ids...)
	if err != nil || len(briefs) == 0 {
		return list, err
	}
	err = rls.AsSystem(ctx, tx, func() error {
		approves, err := portal.Approves(ctx, tx, p.TenantID, p.PartyID, p.ContactID)
		if err != nil {
			return err
		}
		all, err := readAll(ctx, tx, p.TenantID, res.ListKey(), ids...)
		if err != nil {
			return err
		}
		firsts, pictures := map[string]string{}, []string{}
		for _, id := range ids {
			brief, sees := briefs[id]
			out := all[id].live(p.PartyID)
			if !sees || out == nil {
				continue
			}
			one := Theirs{ID: id, ClientBrief: brief}
			one.State, one.Waits, one.Turn = out.theirs(who, approves)
			if one.State == theirsWaits {
				one.Due = out.due
			}
			list = append(list, one)
			for _, i := range all[id].version(out.version).items {
				if i.file != "" {
					firsts[id], pictures = i.file, append(pictures, i.file)

					break
				}
			}
		}
		found, err := s.Files.Look(ctx, tx, who, pictures)
		for i := range list {
			list[i].Cover = found[firsts[list[i].ID]].Thumbnail
		}

		return err
	})

	return list, err
}

// Sheet is a record on its own page.
type Sheet struct {
	Theirs
	// Sending is what an answer is about, so that nobody answers what they have not seen.
	Sending string `json:"sending"`
	// Acts says that whoever looks may answer and comment now. In a preview it is false, also when Turn is true.
	Acts    bool   `json:"acts"`
	Version int    `json:"version"`
	Message string `json:"message,omitempty"`
	// By signs the message, and is empty for the team, where the agency does not say who works on what.
	By       string    `json:"by,omitempty"`
	Versions []Version `json:"versions"`
	Answers  []Said    `json:"answers"`
	Notes    []Note    `json:"notes"`
	Reasons  []Reason  `json:"reasons"`
	// NextUp is the next one that waits for them, or nil.
	NextUp *Named `json:"next"`
	Max    int    `json:"max"`
}

// Reason is one that somebody may choose when they ask for a change.
type Reason struct {
	Value string `json:"value"`
	Text  string `json:"text"`
}

// Said is an answer, as the client reads it. What someone else wrote is only for the agency.
type Said struct {
	Version     int      `json:"version"`
	Name        string   `json:"name"`
	Mine        bool     `json:"mine"`
	Kind        string   `json:"kind"`
	Via         string   `json:"via"`
	At          string   `json:"at"`
	Reasons     []string `json:"reasons"`
	Message     string   `json:"message,omitempty"`
	Fingerprint string   `json:"fingerprint,omitempty"`
}

// Sheet returns the page of a record, in a transaction of [modules.Registry.AsContact].
func (s *Store) Sheet(ctx context.Context, tx *sql.Tx, who modules.Who, res *modules.Resource, id string) (sheet *Sheet, err error) {
	p, reg := who.Principal, s.Files.Reg
	list, err := s.List(ctx, tx, who, res)
	if err != nil {
		return nil, err
	}
	brief, err := s.received(ctx, tx, who, res, id)
	if err != nil {
		return nil, err
	}
	rules, err := portal.RulesOf(ctx, tx, p.TenantID)
	if err != nil {
		return nil, err
	}
	sheet = &Sheet{Theirs: Theirs{ID: id, ClientBrief: brief}, Versions: []Version{}, Answers: []Said{}, Reasons: []Reason{}, Max: maxText}
	for _, one := range list {
		if one.Turn && one.ID != id && sheet.NextUp == nil {
			sheet.NextUp = &Named{one.ID, one.Title}
		}
	}
	err = rls.AsSystem(ctx, tx, func() error {
		h, err := read(ctx, tx, p.TenantID, res.ListKey(), id)
		if err != nil {
			return err
		}
		out := h.live(p.PartyID)
		if out == nil {
			return sdk.ErrNotFound
		}
		approves, err := portal.Approves(ctx, tx, p.TenantID, p.PartyID, p.ContactID)
		if err != nil {
			return err
		}
		sheet.State, sheet.Waits, sheet.Turn = out.theirs(who, approves)
		sheet.Sending, sheet.Message, sheet.Version, sheet.Acts = out.id, out.message, h.version(out.version).number, sheet.Turn && !p.IsPreview
		if sheet.State == theirsWaits {
			sheet.Due = out.due
		}
		if rules.Names {
			names, err := notices.NamesOf(ctx, tx, p.TenantID, []string{out.author})
			if err != nil {
				return err
			}
			sheet.By = names[out.author]
		}
		if err := s.versions(ctx, tx, who, h, sheet); err != nil {
			return err
		}
		if sheet.Notes, err = readNotes(ctx, tx, p.TenantID, p.PartyID, res.ListKey(), id); err != nil {
			return err
		}
		mine := func(n *Note) {
			n.Mine = n.contact != "" && n.contact == p.ContactID && !p.IsPreview
			if !n.Client && !rules.Names {
				n.Name = ""
			}
		}
		for i := range sheet.Notes {
			mine(&sheet.Notes[i])
			for j := range sheet.Notes[i].Replies {
				mine(&sheet.Notes[i].Replies[j])
			}
		}
		if !sheet.Acts {
			return nil
		}

		return reg.AfterClient(ctx, tx, who, out.author, res, func(as sdk.Tx) error {
			options, err := res.Review.Reasons(ctx, as)
			for _, one := range options {
				if one.Text == "" && err == nil {
					one.Text, err = as.Text(one.Label, nil)
				}
				sheet.Reasons = append(sheet.Reasons, Reason{one.Value, one.Text})
			}

			return err
		})
	})

	return sheet, err
}

// versions adds those that went to the client, with every answer about them.
func (s *Store) versions(ctx context.Context, tx *sql.Tx, who modules.Who, h *history, sheet *Sheet) error {
	p := who.Principal
	ids := []string{}
	for _, v := range h.versions {
		for _, one := range v.items {
			if one.file != "" && h.went(v, p.PartyID) {
				ids = append(ids, one.file)
			}
		}
	}
	found, err := s.Files.Look(ctx, tx, who, ids)
	if err != nil {
		return err
	}
	for _, v := range h.versions {
		if !h.went(v, p.PartyID) {
			continue
		}
		shown := Version{Number: v.number, Caption: v.caption, Items: []Piece{}}
		for _, one := range v.items {
			shown.Items = append(shown.Items, pieceOf(one, found))
		}
		sheet.Versions = append(sheet.Versions, shown)
	}
	for _, out := range h.sendings {
		if out.party != p.PartyID {
			continue
		}
		for _, a := range out.answers {
			said := Said{Version: h.version(out.version).number, Name: a.name, Mine: a.contact == p.ContactID, Kind: a.kind, Via: a.via, At: a.at.UTC().Format(time.RFC3339), Reasons: []string{}}
			if said.Mine {
				said.Reasons, said.Message, said.Fingerprint = a.reasons, a.message, a.sum
			}
			sheet.Answers = append(sheet.Answers, said)
		}
	}

	return nil
}

// went reports that a client has a version.
func (h *history) went(v *version, client string) bool {
	return slices.ContainsFunc(h.sendings, func(s *sending) bool { return s.version == v.id && s.party == client && s.back.IsZero() })
}

// received answers what the client reads of a record that they have, or sdk.ErrNotFound.
func (s *Store) received(ctx context.Context, tx *sql.Tx, who modules.Who, res *modules.Resource, id string) (sdk.ClientBrief, error) {
	if !sdk.IsID(id) {
		return sdk.ClientBrief{}, sdk.ErrNotFound
	}
	briefs, err := s.Files.Reg.ReadOut(ctx, tx, who, res, id)
	brief, ok := briefs[id]
	if err == nil && !ok {
		err = sdk.ErrNotFound
	}

	return brief, err
}

// answering runs a change of a contact who may answer sent now, as the system. sent is what they saw.
func (s *Store) answering(ctx context.Context, who modules.Who, res *modules.Resource, id, sent string, fn func(ctx context.Context, tx *sql.Tx, h *history, out *sending) error) error {
	p, reg := who.Principal, s.Files.Reg
	if p.IsPreview || p.ContactID == "" {
		return sdk.ErrNotFound
	}

	return reg.AsContact(ctx, s.Files.DB, who, false, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := s.received(ctx, tx, who, res, id); err != nil {
			return err
		}

		return rls.AsSystem(ctx, tx, func() error {
			if err := comments.Lock(ctx, tx, res.ListKey(), id); err != nil {
				return err
			}
			h, err := read(ctx, tx, p.TenantID, res.ListKey(), id)
			if err != nil {
				return err
			}
			approves, err := portal.Approves(ctx, tx, p.TenantID, p.PartyID, p.ContactID)
			if err != nil {
				return err
			}
			out := h.live(p.PartyID)
			if out == nil || out.id != sent {
				return &sdk.Changed{Key: "core.reviews.theirs_newer"}
			}
			if !approves || !out.waitsFor(p.ContactID) {
				return &sdk.Changed{Key: "core.reviews.theirs_closed"}
			}

			return fn(ctx, tx, h, out)
		})
	})
}

// tell leaves a notice to the team about what the contact did, and tells the open pages. The contact may have no account, so
// their name goes in the text.
func (s *Store) tell(ctx context.Context, tx *sql.Tx, who modules.Who, res *modules.Resource, id, what string, to []string) error {
	return modules.Leave(ctx, tx, who.Principal.TenantID, res.Module, modules.Told{Events: []modules.Event{
		{Module: res.Module, Event: sdk.Event{Notice: sdk.NoticeStatus, Kind: res.Kind, ID: id, To: to, Change: told(what, who.Principal.FullName)}},
	}})
}

// via is how the contact proved who they are.
func via(p *auth.Principal) string {
	if p.ActorType == sdk.ActorGuestToken {
		return portal.ByLink
	}

	return portal.ByPortal
}

// Answer is what a contact decided about Sending. Kind is approve or change.
type Answer struct {
	Sending, Kind, Message string
	Reasons                []string
}

// Answer keeps it, tells the module, and tells the team.
func (s *Store) Answer(ctx context.Context, who modules.Who, res *modules.Resource, id string, a Answer) (err error) {
	if a.Kind != approve && a.Kind != change {
		return sdk.ErrNotFound
	}
	if a.Message, err = short(a.Message); err != nil {
		return err
	}
	p, reg := who.Principal, s.Files.Reg

	return s.answering(ctx, who, res, id, a.Sending, func(ctx context.Context, tx *sql.Tx, h *history, out *sending) error {
		reasons := []string{}
		if a.Kind == change {
			if err := reg.AfterClient(ctx, tx, who, out.author, res, func(as sdk.Tx) (err error) {
				reasons, err = reasonsOf(ctx, as, res, a.Reasons)

				return err
			}); err != nil {
				return err
			}
			if a.Message == "" {
				notes, err := readNotes(ctx, tx, p.TenantID, p.PartyID, res.ListKey(), id)
				if err != nil {
					return err
				}
				if !slices.ContainsFunc(notes, func(n Note) bool {
					return n.contact == p.ContactID && !n.Resolved && n.Version == h.version(out.version).number
				}) {
					return &sdk.FieldError{Field: "message", Key: "core.reviews.theirs_say_what"}
				}
			}
		}
		if err := h.keep(ctx, tx, p.TenantID, out, reply{
			contact: p.ContactID, name: p.FullName, email: p.Email, kind: a.Kind, message: a.Message, reasons: reasons, via: via(p), ip: who.IP,
		}); err != nil {
			return err
		}
		var hears []string
		if err := reg.AfterClient(ctx, tx, who, out.author, res, func(as sdk.Tx) error {
			of, err := modules.Reviewing(ctx, as, res, id)
			if err != nil {
				return err
			}
			hears = h.hears(of, out)

			return Settle(ctx, as, res, id)
		}); err != nil {
			return err
		}

		return s.tell(ctx, tx, who, res, id, a.Kind, hears)
	})
}

// Comment keeps what a contact says about the version that they are to answer about.
func (s *Store) Comment(ctx context.Context, who modules.Who, res *modules.Resource, id, sent string, place *comments.Place, text string) error {
	text, err := worded(text)
	if err != nil {
		return err
	}
	p := who.Principal

	return s.answering(ctx, who, res, id, sent, func(ctx context.Context, tx *sql.Tx, h *history, out *sending) error {
		var count, number int
		if err := tx.QueryRowContext(ctx, `
			SELECT count(*) FROM core.review_notes WHERE tenant_id = $1 AND contact_id = $2 AND created_at > NOW() - INTERVAL '1 hour'`, p.TenantID, p.ContactID).Scan(&count); err != nil {
			return err
		}
		if count >= hourly {
			return &sdk.FieldError{Field: "text", Key: "core.showing.too_many"}
		}
		at := comments.At{Version: h.version(out.version).number, Place: place}
		written, err := comments.PlaceIn(ctx, tx, p.TenantID, res.ListKey(), id, &at)
		if refused, ok := errors.AsType[*comments.Refused](err); ok {
			return &sdk.FieldError{Field: "text", Key: refused.Key, Values: refused.Values}
		}
		if err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `
			SELECT COALESCE(MAX(number), 0) + 1 FROM core.review_notes WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3`, p.TenantID, res.ListKey(), id).Scan(&number); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.review_notes (id, tenant_id, party_id, record_key, record_id, version, number, place, contact_id, name, body)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			sdk.NewID(), p.TenantID, p.PartyID, res.ListKey(), id, at.Version, number, written, p.ContactID, p.FullName, text); err != nil {
			return err
		}
		// The first comment is worth a notice. The others are there when somebody opens it, and the answer tells again.
		if count > 0 {
			return modules.Leave(ctx, tx, p.TenantID, res.Module, modules.Told{})
		}

		return s.tell(ctx, tx, who, res, id, "wrote", []string{out.author})
	})
}

// Erase takes back a comment that nobody answered.
func (s *Store) Erase(ctx context.Context, who modules.Who, res *modules.Resource, id, sent, note string) error {
	p := who.Principal

	return s.answering(ctx, who, res, id, sent, func(ctx context.Context, tx *sql.Tx, h *history, out *sending) error {
		erased, err := tx.ExecContext(ctx, `
			DELETE FROM core.review_notes n WHERE n.tenant_id = $1 AND n.record_key = $2 AND n.record_id = $3 AND n.id = $4 AND n.contact_id = $5 AND n.version = $6
				AND n.resolved_at IS NULL AND NOT EXISTS (SELECT 1 FROM core.review_notes r WHERE r.tenant_id = n.tenant_id AND r.root_id = n.id)`,
			p.TenantID, res.ListKey(), id, note, p.ContactID, h.version(out.version).number)
		if err := one(erased, err); err != nil {
			return err
		}

		return modules.Leave(ctx, tx, p.TenantID, res.Module, modules.Told{})
	})
}

// Open returns an address of the storage with a file of a version that the client has.
func (s *Store) Open(ctx context.Context, who modules.Who, res *modules.Resource, id, file string, save bool) (string, error) {
	p := who.Principal
	if err := s.Files.Reg.AsContact(ctx, s.Files.DB, who, true, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := s.received(ctx, tx, who, res, id); err != nil {
			return err
		}

		return rls.AsSystem(ctx, tx, func() error {
			h, err := read(ctx, tx, p.TenantID, res.ListKey(), id)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(h.versions, func(v *version) bool {
				return h.went(v, p.PartyID) && slices.ContainsFunc(v.items, func(i item) bool { return i.file == file })
			}) {
				return sdk.ErrNotFound
			}

			return nil
		})
	}); err != nil {
		return "", err
	}

	return s.Files.OpenShared(ctx, who, res.ListKey(), id, file, save)
}

// Out is what a client has of a record now.
type Out struct {
	// Sending is what an answer is about.
	Sending string
	Version int
	Due     string
	// Waits are the contacts who may still answer.
	Waits []string
}

// Outs returns that of some records of a kind. One that is not with the client is left out. tx is of the system: the caller
// says to whoever it tells what the policies of the module let them know.
func Outs(ctx context.Context, tx *sql.Tx, tenant, client, key string, records ...string) (map[string]Out, error) {
	all, err := readAll(ctx, tx, tenant, key, records...)
	found := map[string]Out{}
	for record, h := range all {
		live := h.live(client)
		if live == nil {
			continue
		}
		out := Out{Sending: live.id, Version: h.version(live.version).number, Due: live.due}
		for _, one := range live.missing() {
			out.Waits = append(out.Waits, one.ID)
		}
		found[record] = out
	}

	return found, err
}

// Went is a file of a version that a client received, for the last time that somebody sent it to them.
type Went struct {
	Record, File, Title string
	At                  time.Time
}

// Went returns the files of every version that the client has of a kind of record, in a transaction of
// [modules.Registry.AsContact].
func (s *Store) Went(ctx context.Context, tx *sql.Tx, who modules.Who, res *modules.Resource) (all []Went, err error) {
	p := who.Principal
	if err := rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT v.record_id::text, i.attachment_id::text, MAX(s.created_at)
			FROM core.review_sendings s JOIN core.review_versions v ON v.tenant_id = s.tenant_id AND v.id = s.version_id
			JOIN core.review_items i ON i.tenant_id = v.tenant_id AND i.version_id = v.id
			WHERE s.tenant_id = $1 AND s.party_id = $2 AND s.withdrawn_at IS NULL AND v.record_key = $3 AND i.attachment_id IS NOT NULL
			GROUP BY v.record_id, i.attachment_id`, p.TenantID, p.PartyID, res.ListKey())
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, one *Went) error { return row.Scan(&one.Record, &one.File, &one.At) })

		return err
	}); err != nil {
		return nil, err
	}
	ids := []string{}
	for _, one := range all {
		ids = append(ids, one.Record)
	}
	slices.Sort(ids)
	briefs, err := s.Files.Reg.ReadOut(ctx, tx, who, res, slices.Compact(ids)...)
	if err != nil {
		return nil, err
	}
	seen := []Went{}
	for _, one := range all {
		if brief, ok := briefs[one.Record]; ok {
			one.Title = brief.Title
			seen = append(seen, one)
		}
	}

	return seen, nil
}

// Marks says what happened to the version of each of these files, by file: waits, changes, approved, or old when the client
// has a newer version. "turn" is a version that waits for whoever looks. The caller got them from [Store.Went], in tx.
func (s *Store) Marks(ctx context.Context, tx *sql.Tx, who modules.Who, res *modules.Resource, files map[string]string) (map[string]string, error) {
	p, marks := who.Principal, map[string]string{}
	if len(files) == 0 {
		return marks, nil
	}

	return marks, rls.AsSystem(ctx, tx, func() error {
		approves, err := portal.Approves(ctx, tx, p.TenantID, p.PartyID, p.ContactID)
		if err != nil {
			return err
		}
		ids := slices.Sorted(maps.Values(files))
		all, err := readAll(ctx, tx, p.TenantID, res.ListKey(), slices.Compact(ids)...)
		if err != nil {
			return err
		}
		for file, record := range files {
			h := all[record]
			out := h.live(p.PartyID)
			switch {
			case out == nil:
			case !slices.ContainsFunc(h.version(out.version).items, func(one item) bool { return one.file == file }):
				marks[file] = "old"
			default:
				state, _, turn := out.theirs(who, approves)
				if marks[file] = state; turn {
					marks[file] = "turn"
				}
			}
		}

		return nil
	})
}
