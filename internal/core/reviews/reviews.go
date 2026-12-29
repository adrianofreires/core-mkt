// Package reviews keeps the versions of the records that the team approves, and what somebody decided about each one
// (EM-88). Row-Level Security shows them to nobody, because only the module knows who sees a record and who reviews it:
// each function first asks it, as the person ([modules.Reviewing]), and only then reads or writes as the system.
//
// What the team approved goes to the client from here too, and the contacts answer in the Client Portal, or by a link and a
// code (EM-91). A contact reaches a record only through [modules.Registry.ReadOut].
//
// A version that somebody sent never changes, and a decision or an answer never changes nor goes away: the database refuses it.
package reviews

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/comments"
	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// maxItems is how many files and videos a version has. Instagram takes 20 images in one post.
	maxItems   = 20
	maxCaption = 20000
	maxNote    = 2000
)

// Contents is a version as somebody sends it, or keeps it to send later.
type Contents struct {
	Items   []Item
	Caption string
	// Note says what changed since the version before.
	Note string
	// Resolves are the conversations that this version ends.
	Resolves []string
	// Send asks for the review. Without it the version is a draft, which the next one replaces.
	Send bool
	// Seen is the number of the last version that the person knows.
	Seen int
}

// Item is a file of the storage, or the address of a video.
type Item struct {
	File string `json:"file"`
	URL  string `json:"url"`
}

// Empty reports that there is nothing to keep.
func (c Contents) Empty() bool { return len(c.Items) == 0 && c.Caption == "" }

type version struct {
	id, record, author, caption, note string
	number                            int
	at                                time.Time
	sent                              bool
	items                             []item
}

type item struct{ version, file, url, name string }

func (v *version) has(items []item, caption string) bool {
	return v.caption == caption && slices.EqualFunc(v.items, items, func(a, b item) bool { return a.file == b.file && a.url == b.url })
}

type decision struct {
	version, by, kind, message, sum string
	final                           bool
	reasons                         []string
	at                              time.Time
}

const (
	approve = "approve"
	change  = "change"
	reopen  = "reopen"
)

// history has the versions of a record, the oldest first, and the decisions about them.
type history struct {
	versions  []*version
	decisions []decision
	sendings  []*sending
}

func (h *history) last(sent bool) *version {
	for _, v := range slices.Backward(h.versions) {
		if v.sent == sent {
			return v
		}
	}

	return nil
}

func read(ctx context.Context, tx *sql.Tx, tenant, key, record string) (*history, error) {
	all, err := readAll(ctx, tx, tenant, key, record)

	return all[record], err
}

// readAll returns the history of each record, also of one that has nothing yet.
func readAll(ctx context.Context, tx *sql.Tx, tenant, key string, records ...string) (map[string]*history, error) {
	all := map[string]*history{}
	for _, record := range records {
		all[record] = &history{}
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, record_id::text, author_id::text, caption, note, number, COALESCE(sent_at, created_at), sent_at IS NOT NULL FROM core.review_versions
		WHERE tenant_id = $1 AND record_key = $2 AND record_id = ANY($3::uuid[]) ORDER BY number`, tenant, key, records)
	versions, err := sdk.Collect(rows, err, func(row sdk.Scanner, v **version) error {
		*v = &version{}

		return row.Scan(&(*v).id, &(*v).record, &(*v).author, &(*v).caption, &(*v).note, &(*v).number, &(*v).at, &(*v).sent)
	})
	if err != nil || len(versions) == 0 {
		return all, err
	}
	ids, byID := []string{}, map[string]*version{}
	for _, v := range versions {
		ids, byID[v.id] = append(ids, v.id), v
		all[v.record].versions = append(all[v.record].versions, v)
	}
	rows, err = tx.QueryContext(ctx, `
		SELECT version_id::text, COALESCE(attachment_id::text, ''), COALESCE(url, ''), name FROM core.review_items
		WHERE tenant_id = $1 AND version_id = ANY($2::uuid[]) ORDER BY version_id, position`, tenant, ids)
	items, err := sdk.Collect(rows, err, func(row sdk.Scanner, i *item) error { return row.Scan(&i.version, &i.file, &i.url, &i.name) })
	if err != nil {
		return nil, err
	}
	for _, one := range items {
		v := byID[one.version]
		one.version = ""
		v.items = append(v.items, one)
	}
	rows, err = tx.QueryContext(ctx, `
		SELECT version_id::text, member_id::text, decision, message, fingerprint, final, to_json(reasons)::text, created_at FROM core.review_decisions
		WHERE tenant_id = $1 AND version_id = ANY($2::uuid[]) ORDER BY created_at, id`, tenant, ids)
	decisions, err := sdk.Collect(rows, err, func(row sdk.Scanner, d *decision) error {
		var reasons string
		if err := row.Scan(&d.version, &d.by, &d.kind, &d.message, &d.sum, &d.final, &reasons, &d.at); err != nil {
			return err
		}

		return json.Unmarshal([]byte(reasons), &d.reasons)
	})
	if err != nil {
		return nil, err
	}
	for _, d := range decisions {
		h := all[byID[d.version].record]
		h.decisions = append(h.decisions, d)
	}
	sendings, err := readSendings(ctx, tx, tenant, ids)
	for _, s := range sendings {
		h := all[byID[s.version].record]
		h.sendings = append(h.sendings, s)
	}

	return all, err
}

// standing calculates the situation of a record. It is always calculated again, and never changed on its own.
func (h *history) standing(of sdk.Reviewing) sdk.ReviewState {
	now := sdk.ReviewState{State: sdk.ReviewDraft, Approved: []string{}, Decided: len(h.decisions) > 0}
	last := h.last(true)
	if last == nil {
		return now
	}
	now.State, now.Version = sdk.ReviewWaiting, last.number
	for _, d := range h.decisions {
		if d.version != last.id {
			continue
		}
		switch d.kind {
		case reopen:
			now.State, now.Approved = sdk.ReviewWaiting, []string{}
		case change:
			now.State, now.Approved = sdk.ReviewChanges, []string{}
		case approve:
			if !slices.Contains(now.Approved, d.by) {
				now.Approved = append(now.Approved, d.by)
			}
			if d.final {
				now.State = sdk.ReviewApproved
			}
		}
	}
	// The reviewers may have changed since: whoever is missing may no longer have to approve.
	if now.State == sdk.ReviewWaiting && complete(of, now.Approved) {
		now.State = sdk.ReviewApproved
	}
	for _, s := range h.sendings {
		if s.back.IsZero() {
			now.ShownTo = of.Client
		}
	}
	if now.State == sdk.ReviewApproved {
		if out := h.out(); out != nil {
			now.State, now.Asked, now.Answered = out.state(), out.needed(), len(out.approvals())
		}
	}

	return now
}

// out is what the client has of the last version now, or nil. What went to them before somebody opened the review again no
// longer counts.
func (h *history) out() *sending {
	last := h.last(true)
	if last == nil || len(h.sendings) == 0 {
		return nil
	}
	s := h.sendings[len(h.sendings)-1]
	if s.version != last.id || !s.back.IsZero() {
		return nil
	}
	for _, d := range h.decisions {
		if d.version == last.id && d.kind == reopen && d.at.After(s.at) {
			return nil
		}
	}

	return s
}

// approved reports that nobody changes a version now, because the team, or then the client, approved it.
func approved(state string) bool {
	return state == sdk.ReviewApproved || state == sdk.ReviewClientApproved
}

func complete(of sdk.Reviewing, approved []string) bool {
	if !of.NeedsAll {
		return len(approved) > 0
	}

	return len(of.Reviewers) > 0 && !slices.ContainsFunc(of.Reviewers, func(one string) bool { return !slices.Contains(approved, one) })
}

func refuse(key string, values map[string]any) error {
	return &sdk.FieldError{Field: "contents", Key: "core.reviews." + key, Values: values}
}

// Put keeps a version of a record, and sends it when the person asks for it.
func Put(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string, c Contents) error {
	of, err := modules.Reviewing(ctx, tx, res, id)
	if err != nil {
		return err
	}
	if !of.Sends || of.Closed {
		return sdk.ErrNotFound
	}
	if c.Send && len(of.Reviewers) == 0 {
		return &sdk.FieldError{Field: "reviewers", Key: "core.reviews.no_reviewer"}
	}
	items, err := c.check()
	if err != nil {
		return err
	}
	raw, _, who := modules.Inside(tx)
	number := 0
	err = rls.AsSystem(ctx, raw, func() error {
		number, err = put(ctx, raw, who, res.ListKey(), id, of, c, items)

		return err
	})
	if refused, ok := errors.AsType[*files.Refused](err); ok {
		return &sdk.FieldError{Field: "contents", Key: refused.Key, Values: refused.Values}
	}
	if err != nil {
		return err
	}
	if c.Send {
		tx.Tell(sdk.Event{Notice: sdk.NoticeAssigned, Kind: res.Kind, ID: id, To: of.Reviewers})
		tx.Say("core.reviews.sent", map[string]any{"version": number})
	}

	return Settle(ctx, tx, res, id)
}

func (c *Contents) check() ([]item, error) {
	c.Caption, c.Note = strings.TrimSpace(strings.ReplaceAll(c.Caption, "\r\n", "\n")), strings.TrimSpace(c.Note)
	switch {
	case len(c.Items) > maxItems:
		return nil, refuse("too_many", map[string]any{"max": maxItems})
	case utf8.RuneCountInString(c.Caption) > maxCaption:
		return nil, refuse("caption_too_long", map[string]any{"max": maxCaption})
	case utf8.RuneCountInString(c.Note) > maxNote:
		return nil, refuse("note_too_long", map[string]any{"max": maxNote})
	case c.Send && c.Empty():
		return nil, refuse("empty", nil)
	}
	items := []item{}
	for _, one := range c.Items {
		if one.File != "" {
			if !sdk.IsID(one.File) {
				return nil, sdk.ErrNotFound
			}
			items = append(items, item{file: one.File})

			continue
		}
		video, ok := VideoOf(one.URL)
		if !ok {
			return nil, refuse("bad_video", nil)
		}
		items = append(items, item{url: video.URL, name: video.Site})
	}
	for _, one := range c.Resolves {
		if !sdk.IsID(one) {
			return nil, sdk.ErrNotFound
		}
	}

	return items, nil
}

func put(ctx context.Context, tx *sql.Tx, who modules.Who, key, record string, of sdk.Reviewing, c Contents, items []item) (number int, err error) {
	tenant := who.Principal.TenantID
	if err := comments.Lock(ctx, tx, key, record); err != nil {
		return 0, err
	}
	h, err := read(ctx, tx, tenant, key, record)
	if err != nil {
		return 0, err
	}
	now, last := h.standing(of), h.last(true)
	switch {
	case now.State == sdk.ReviewWithClient:
		return 0, refuse("with_client", nil)
	case approved(now.State):
		return 0, refuse("locked", nil)
	case now.Version != c.Seen:
		return 0, &sdk.Changed{Key: "core.reviews.newer"}
	case c.Send && last != nil && last.has(items, c.Caption):
		return 0, refuse("same", map[string]any{"version": last.number})
	}
	ids := []string{}
	for _, one := range items {
		if one.file != "" && !slices.Contains(ids, one.file) {
			ids = append(ids, one.file)
		}
	}
	names, err := files.Take(ctx, tx, who, key, record, ids)
	if err != nil {
		return 0, err
	}
	if draft := h.last(false); draft != nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM core.review_versions WHERE tenant_id = $1 AND id = $2 AND sent_at IS NULL`, tenant, draft.id); err != nil {
			return 0, err
		}
	}
	number = now.Version + 1
	if c.Send || !c.Empty() {
		id := sdk.NewID()
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.review_versions (id, tenant_id, record_key, record_id, number, caption, note, author_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			id, tenant, key, record, number, c.Caption, c.Note, who.Principal.MembershipID); err != nil {
			return 0, err
		}
		for i, one := range items {
			if one.file != "" {
				one.name = names[one.file]
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO core.review_items (tenant_id, version_id, position, attachment_id, url, name) VALUES ($1, $2, $3, NULLIF($4, '')::uuid, NULLIF($5, ''), $6)`,
				tenant, id, i, one.file, one.url, one.name); err != nil {
				return 0, err
			}
		}
		if c.Send { // From here on it never changes.
			if _, err := tx.ExecContext(ctx, `UPDATE core.review_versions SET sent_at = NOW() WHERE tenant_id = $1 AND id = $2`, tenant, id); err != nil {
				return 0, err
			}
		}
	}
	// What only an old draft had.
	if _, err := tx.ExecContext(ctx, `
		UPDATE core.attachments a SET deleted_at = NOW(), deleted_by = $4, purge_at = NOW() + make_interval(secs => $5)
		WHERE a.tenant_id = $1 AND a.record_key = $2 AND a.record_id = $3 AND a.deleted_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM core.review_items i WHERE i.tenant_id = a.tenant_id AND i.attachment_id = a.id)`,
		tenant, key, record, who.Principal.MembershipID, files.Trash.Seconds()); err != nil {
		return 0, err
	}
	if c.Send && len(c.Resolves) > 0 {
		return number, comments.ResolveIn(ctx, tx, who, key, record, c.Resolves)
	}

	return number, nil
}

// Settle tells the module the situation of a record. It runs after every change to its versions, its decisions, or who
// reviews it.
func Settle(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string) error {
	of, err := modules.Reviewing(ctx, tx, res, id)
	if err != nil {
		return err
	}
	raw, _, who := modules.Inside(tx)
	var h *history
	if err := rls.AsSystem(ctx, raw, func() error {
		if err := comments.Lock(ctx, raw, res.ListKey(), id); err != nil {
			return err
		}
		h, err = read(ctx, raw, who.Principal.TenantID, res.ListKey(), id)

		return err
	}); err != nil {
		return err
	}

	return res.Review.Moved(ctx, tx, id, h.standing(of))
}

// Verdict is a decision as somebody sends it. Kind is approve, change, or reopen.
type Verdict struct {
	Kind    string
	Reasons []string
	Message string
	Seen    int
}

func decides(of sdk.Reviewing, me string) bool {
	return !of.Closed && slices.Contains(of.Reviewers, me)
}

// Decide keeps a decision of one of the reviewers about the last version.
func Decide(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string, v Verdict) error {
	of, err := modules.Reviewing(ctx, tx, res, id)
	if err != nil {
		return err
	}
	raw, _, who := modules.Inside(tx)
	me := who.Principal.MembershipID
	if !decides(of, me) && !(v.Kind == reopen && !of.Closed && who.Principal.CanManageAgency()) {
		return sdk.ErrNotFound
	}
	if v.Message = strings.TrimSpace(v.Message); utf8.RuneCountInString(v.Message) > maxNote {
		return &sdk.FieldError{Field: "message", Key: "core.form.too_long", Values: map[string]any{"max": maxNote}}
	}
	reasons := []string{}
	if v.Kind == change {
		if reasons, err = reasonsOf(ctx, tx, res, v.Reasons); err != nil {
			return err
		}
	}
	var author string
	final := false
	if err := rls.AsSystem(ctx, raw, func() error {
		author, final, err = decide(ctx, raw, who, res.ListKey(), id, of, v, reasons)

		return err
	}); err != nil {
		return err
	}
	if v.Kind != approve || final {
		tx.Tell(sdk.Event{Notice: sdk.NoticeStatus, Kind: res.Kind, ID: id, To: slices.Compact([]string{author, of.Author}), Change: &sdk.Change{Label: "core.reviews.told_" + v.Kind}})
	}

	return Settle(ctx, tx, res, id)
}

// reasonsOf returns the names of the reasons that somebody chose, as they are now.
func reasonsOf(ctx context.Context, tx sdk.Tx, res *modules.Resource, chosen []string) ([]string, error) {
	options, err := res.Review.Reasons(ctx, tx)
	if err != nil {
		return nil, err
	}
	reasons := []string{}
	for _, one := range options {
		if !slices.Contains(chosen, one.Value) {
			continue
		}
		if one.Text == "" {
			if one.Text, err = tx.Text(one.Label, nil); err != nil {
				return nil, err
			}
		}
		reasons = append(reasons, one.Text)
	}
	if len(reasons) == 0 && len(options) > 0 {
		return nil, &sdk.FieldError{Field: "reasons", Key: "core.reviews.no_reason"}
	}

	return reasons, nil
}

func decide(ctx context.Context, tx *sql.Tx, who modules.Who, key, record string, of sdk.Reviewing, v Verdict, reasons []string) (author string, final bool, err error) {
	tenant, me := who.Principal.TenantID, who.Principal.MembershipID
	if err := comments.Lock(ctx, tx, key, record); err != nil {
		return "", false, err
	}
	h, err := read(ctx, tx, tenant, key, record)
	if err != nil {
		return "", false, err
	}
	now, last := h.standing(of), h.last(true)
	if last == nil {
		return "", false, sdk.ErrNotFound
	}
	if now.Version != v.Seen {
		return "", false, &sdk.Changed{Key: "core.reviews.newer"}
	}
	// Someone else may have decided while the page was open.
	fits := now.State == sdk.ReviewWaiting && !slices.Contains(now.Approved, me)
	if v.Kind == reopen {
		fits = approved(now.State) || now.State == sdk.ReviewChanges
	}
	if !fits {
		return "", false, &sdk.Changed{Key: "core.reviews.decided"}
	}
	if v.Kind == approve && last.author == me && !of.OwnWork {
		return "", false, refuse("own_work", nil)
	}
	if v.Kind == change && v.Message == "" {
		var wrote bool
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM core.comments WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 AND author_id = $4
				AND number IS NOT NULL AND resolved_at IS NULL AND deleted_at IS NULL)`, tenant, key, record, me).Scan(&wrote); err != nil {
			return "", false, err
		}
		if !wrote {
			return "", false, &sdk.FieldError{Field: "message", Key: "core.reviews.say_what"}
		}
	}
	contents, sum, err := last.seal(ctx, tx, tenant)
	if err != nil {
		return "", false, err
	}
	final = v.Kind == approve && complete(of, append(slices.Clone(now.Approved), me))
	_, err = tx.ExecContext(ctx, `
		INSERT INTO core.review_decisions (id, tenant_id, version_id, member_id, decision, final, reasons, message, fingerprint, contents)
		VALUES ($1, $2, $3, $4, $5, $6, $7::text[], $8, $9, $10)`, sdk.NewID(), tenant, last.id, me, v.Kind, final, reasons, v.Message, sum, contents)

	return last.author, final, err
}

type sealed struct {
	Name string `json:"name"`
	// SHA256 is of what is inside a file. A video of another site has only its address, which says nothing about what it
	// shows tomorrow.
	SHA256 string `json:"sha256,omitempty"`
	URL    string `json:"url,omitempty"`
}

// seal says what somebody decides about, and its fingerprint: another file, another order, or another text has another one.
func (v *version) seal(ctx context.Context, tx *sql.Tx, tenant string) (contents, sum string, err error) {
	ids := []string{}
	for _, one := range v.items {
		if one.file != "" {
			ids = append(ids, one.file)
		}
	}
	sums, err := files.Sums(ctx, tx, tenant, ids)
	if err != nil {
		return "", "", err
	}
	all := []sealed{}
	lines := strings.Builder{}
	for _, one := range v.items {
		if one.file != "" && sums[one.file] == "" {
			return "", "", refuse("not_ready", nil)
		}
		all = append(all, sealed{Name: one.name, SHA256: sums[one.file], URL: one.url})
		lines.WriteString(cmp.Or(sums[one.file], one.url) + "\n")
	}
	lines.WriteString("\n" + v.caption)
	hash := sha256.Sum256([]byte(lines.String()))
	written, err := json.Marshal(map[string]any{"items": all, "caption": v.caption})

	return string(written), hex.EncodeToString(hash[:]), err
}
