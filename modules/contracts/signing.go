package contracts

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The Core closes the text of a contract, or of an addendum, and keeps who signed it (EM-108). Here is what that means: the
// first signature keeps the contract as it is, and only the last one makes it count.

const (
	tabSigning = "signing"
	awaiting   = "waiting"
	refused    = "refused"
	joined     = "signed" // the state of a change that counts
)

// isSigned chooses the contracts that count, in a query.
const isSigned = `c.state = 'outside'`

// round is where the version that people sign is. Version is zero without one.
type round struct {
	Version, Count, People int
	// Since is when something happened for the last time, and Until how long the team said that it waits.
	Since, Until string
}

const roundColumns = `signing, signed_count, signs_count, COALESCE(waits_since::text, ''), COALESCE(waits_until::text, '')`

func (r *round) into() []any { return []any{&r.Version, &r.Count, &r.People, &r.Since, &r.Until} }

// counts reports whether everyone signed, here or somewhere else.
func (c contract) counts() bool { return c.State == outside }

func (t term) joined() bool { return t.State == joined }

// state is the one of a document: a change that counts was signed outside.
func (t term) state() string {
	if t.joined() {
		return outside
	}

	return t.State
}

// over reports whether somebody refused an addendum that another person had signed. It keeps its page, and nothing else.
func (t term) over() bool { return t.State == refused && t.Round.Count > 0 }

// held reports whether an addendum waits for signatures. What it says is about the contract as it is, so nothing changes the
// amounts or the last day meanwhile.
func (c contract) held() bool { return c.Draft != nil && c.Draft.State == awaiting }

func stepsOf(state string, r round, mayVoid bool) (all []string) {
	switch state {
	case draft:
		return []string{sdk.SignPrepare}
	case awaiting:
		all = append(all, sdk.SignPerson, sdk.SignRefuse)
		all = append(all, sdk.SignSteps...)
	case refused:
		all = append(all, sdk.SignWait)
	default:
		if all = append(all, sdk.SignFile); r.Version > 0 && mayVoid {
			all = append(all, sdk.SignVoid)
		}

		return all
	}
	if r.Count == 0 {
		return append(all, sdk.SignReopen)
	}

	return append(all, sdk.SignVoid, sdk.SignFile)
}

func signContracts() *sdk.Signing {
	return &sdk.Signing{
		Tab: tabSigning, Done: signedContract, Send: canSend,
		Hears: func(ctx context.Context, tx sdk.Tx, id string) ([]string, error) {
			c, err := find(ctx, tx, id)

			return []string{c.OwnerID}, err
		},
		Lock: func(ctx context.Context, tx sdk.Tx, id string) error {
			_, err := lock(ctx, tx, id)

			return err
		},
		Steps: func(ctx context.Context, tx sdk.Tx, id string) ([]string, error) {
			c, err := find(ctx, tx, id)

			return stepsOf(c.State, c.Round, c.mayUnsign()), err
		},
	}
}

func signAddenda() *sdk.Signing {
	return &sdk.Signing{
		Tab: tabSigning, Done: signedAddendum, Send: canSend,
		Hears: func(ctx context.Context, tx sdk.Tx, id string) ([]string, error) {
			c, _, err := findAddendum(ctx, tx, id)

			return []string{c.OwnerID}, err
		},
		Lock: func(ctx context.Context, tx sdk.Tx, id string) error {
			_, _, err := lockAddendum(ctx, tx, id)

			return err
		},
		Steps: func(ctx context.Context, tx sdk.Tx, id string) ([]string, error) {
			c, t, err := findAddendum(ctx, tx, id)

			return c.stepsOf(t), err
		},
		// The files of an addendum are with those of its contract.
		Files: func(ctx context.Context, tx sdk.Tx, id string) (string, string, error) {
			c, _, err := findAddendum(ctx, tx, id)

			return kind, c.ID, err
		},
	}
}

// fresh reports whether an addendum still is about what the contract has.
func (c contract) fresh(t term) bool { return t.Follows == c.lastID() && c.accepts(t) == nil }

func (c contract) stepsOf(t term) []string {
	all := stepsOf(t.State, t.Round, c.mayVoidAddendum(t))
	gone := []string{}
	if !t.joined() && !c.inForce() { // Its contract ended meanwhile.
		gone = append(gone, sdk.SignPrepare, sdk.SignPerson, sdk.SignWait, sdk.SignSend, sdk.SignMove, sdk.SignRemind)
	}
	if !c.fresh(t) { // Something that needed no signature changed the contract.
		gone = append(gone, sdk.SignPrepare, sdk.SignWait)
	}
	if t.over() && c.Draft != nil { // Another one took its place.
		gone = append(gone, sdk.SignWait, sdk.SignVoid)
	}

	return slices.DeleteFunc(all, func(step string) bool { return slices.Contains(gone, step) })
}

// after is the state of a contract or of an addendum, with where its version is.
func after(now sdk.Signed, today, complete string) (state string, r round) {
	r = round{now.Version, now.Count, now.People, today, now.Until}
	switch now.State {
	case sdk.SignWaiting:
		return awaiting, r
	case sdk.SignRefused:
		return refused, r
	case sdk.SignComplete:
		return complete, r
	}

	return draft, round{}
}

// steps name what each step is in the history.
var steps = map[string]string{
	sdk.SignPrepare: "prepared", sdk.SignPerson: "person", sdk.SignVoid: "person_voided", sdk.SignRefuse: "refused", sdk.SignWait: "waiting", sdk.SignReopen: "back", sdk.SignFile: "pdf",
	sdk.SignSend: "sent", sdk.SignMove: "moved", sdk.SignRemind: "reminded", sdk.SignAsk: "asked", sdk.SignAnswer: "answered",
}

// action is what the history calls a step. What people do by their own link has other words.
func action(prefix string, now sdk.Signed) string {
	if now.ByLink {
		prefix = byLink + strings.TrimSuffix(prefix, "sign_")
	}

	return prefix + steps[now.Step]
}

// signedWord is what the history calls the last signature. One in the system is not something that somebody only told.
func signedWord(now sdk.Signed) string {
	if slices.Contains([]string{"link", "system", sdk.SignSeveral}, now.Place) {
		return "signed_all"
	}

	return "signed"
}

func signedContract(ctx context.Context, tx sdk.Tx, id string, now sdk.Signed) error {
	c, err := find(ctx, tx, id)
	if err != nil {
		return err
	}
	version := now.Version
	if version == 0 { // Back to a draft, which has none.
		version = c.Round.Version
	}
	log := changes{{action("sign_", now), now.Who, strconv.Itoa(version)}}
	if now.Step == sdk.SignFile || slices.Contains(sdk.SignSteps, now.Step) { // Nothing changes for the contract.
		return log.log(ctx, tx, id)
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return err
	}
	before := c.counts()
	c.State, c.Round = after(now, today, outside)
	if _, err := tx.Exec(ctx, `
		UPDATE mod_contracts.contracts SET kept = kept OR $2 > 0, state = $6,
			signing = $1, signed_count = $2, signs_count = $3, waits_since = NULLIF($4, '')::date, waits_until = NULLIF($5, '')::date WHERE id = $7`,
		c.Round.Version, c.Round.Count, c.Round.People, c.Round.Since, c.Round.Until, c.State, id); err != nil {
		return err
	}
	if err := log.log(ctx, tx, id); err != nil {
		return err
	}
	switch {
	case c.counts() && !before:
		if err := keepSignature(ctx, tx, id, "", now.On, now.Place, now.Names, now.Version); err != nil {
			return err
		}
		if err := c.begin(ctx, tx, now.On, signedWord(now)); err != nil {
			return err
		}
		if c.Start <= today {
			tx.Say("contracts.signing.all", nil)

			return nil
		}
		from, err := tx.Date(c.Start)
		tx.Say("contracts.signing.all_later", map[string]any{"date": from})

		return err
	case before && !c.counts():
		if err := void(ctx, tx, id, "", now.Why); err != nil {
			return err
		}
		c.Stops, c.StopsNote = "", ""
	}

	return c.settle(ctx, tx)
}

func signedAddendum(ctx context.Context, tx sdk.Tx, id string, now sdk.Signed) error {
	c, t, err := findAddendum(ctx, tx, id)
	if err != nil {
		return err
	}
	log := changes{{action("addendum_sign_", now), now.Who, strconv.Itoa(t.Number)}}
	if now.Step == sdk.SignFile || slices.Contains(sdk.SignSteps, now.Step) {
		return log.log(ctx, tx, c.ID)
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return err
	}
	before := t
	t.State, t.Round = after(now, today, joined)
	if before.joined() && !t.joined() {
		if err := void(ctx, tx, c.ID, id, now.Why); err != nil {
			return err
		}
		c.leave()
	}
	if t.joined() && !c.fresh(before) {
		return &sdk.FieldError{Field: "signing", Key: "contracts.errors.look_again"}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE mod_contracts.terms SET kept = kept OR $3 > 0, state = $2, signing = $4, signed_count = $3, signs_count = $5, waits_since = NULLIF($6, '')::date, waits_until = NULLIF($7, '')::date,
			signed_at = CASE WHEN $2 = 'signed' THEN clock_timestamp() END, ended_before = CASE WHEN $2 = 'signed' THEN NULLIF($8, '')::date END,
			revision = revision + 1, updated_at = NOW() WHERE id = $1`,
		id, t.State, t.Round.Count, t.Round.Version, t.Round.People, t.Round.Since, t.Round.Until, c.End); err != nil {
		return err
	}
	if err := log.log(ctx, tx, c.ID); err != nil {
		return err
	}
	if !t.joined() {
		return c.settle(ctx, tx)
	}
	if err := keepSignature(ctx, tx, c.ID, id, now.On, now.Place, now.Names, now.Version); err != nil {
		return err
	}

	return c.takeAddendum(ctx, tx, t, now.On, "addendum_"+signedWord(now))
}

// begin makes a contract count: everyone signed it.
func (c *contract) begin(ctx context.Context, tx sdk.Tx, on, word string) error {
	c.State = outside
	if err := c.settle(ctx, tx); err != nil {
		return err
	}
	for _, id := range []string{c.ClientID, c.PayerID} {
		if id == "" {
			continue
		}
		if _, err := tx.TakeLead(ctx, id); err != nil {
			return err
		}
	}

	return changes{{word, "", on}}.log(ctx, tx, c.ID)
}

// takeAddendum makes an addendum count, whose row already says so.
func (c *contract) takeAddendum(ctx context.Context, tx sdk.Tx, t term, on, word string) error {
	if c.End != t.End { // Both sides agreed on another last day, after somebody had said that it stops.
		c.Stops, c.StopsNote = "", ""
	}
	t.State, t.EndedBefore = joined, c.End
	c.join(t)
	from, err := tx.Date(t.Start)
	if err != nil {
		return err
	}
	tx.Say("contracts.addendum.ask_sign_done", map[string]any{"date": from})

	return c.decided(ctx, tx, change{word, "", on})
}

// progress says how many people signed, for a list and for the facts of a page.
func (r round) progress() sdk.Cell {
	return sdk.Cell{Kind: "text", Label: "contracts.signing.progress", Values: map[string]any{"count": r.Count, "people": r.People}}
}

// signatureCell says where the signature of a contract or of an addendum is.
func signatureCell(state string, r round) sdk.Cell {
	if state == awaiting {
		return r.progress()
	}

	return sdk.LabelCell("contracts.state." + state)
}

// ended is the day from which the agency counts for how long it keeps a signed contract, or empty while it goes on.
func (c contract) ended(today string) string {
	switch {
	case c.State == refused:
		return c.Round.Since
	case c.ClosedWhy != "" && c.End < today, c.situation(today) == "over":
		return c.End
	}

	return ""
}

// stays is the key of why a contract is not deleted now, or empty. After the time that the agency keeps them, an owner may
// still delete one from its own page.
func (c contract) stays() string {
	switch {
	case c.Kept:
		return "contracts.errors.signed_once"
	case c.State != draft:
		return "contracts.errors.back_first"
	}

	return ""
}

// release lets go of a contract that the agency does not have to keep anymore, with its addenda. The Core checks the time and
// the person again, and the database checks the time.
func (c contract) release(ctx context.Context, tx sdk.Tx) error {
	today, err := tx.Today(ctx)
	if err != nil {
		return err
	}
	ended := c.ended(today)
	if may, err := tx.MayRelease(ctx, ended); err != nil || !may {
		return cmp.Or[error](err, &sdk.FieldError{Field: "code", Key: c.stays()})
	}
	addenda := []string{}
	for _, one := range slices.Concat(c.Terms, c.Refused) {
		if one.Kind == termAddendum {
			addenda = append(addenda, one.ID)
		}
	}
	if c.Draft != nil {
		addenda = append(addenda, c.Draft.ID)
	}
	for _, id := range addenda {
		if err := tx.ReleaseSigned(ctx, kindAddendum, id, ended); err != nil {
			return err
		}
	}
	if err := tx.ReleaseSigned(ctx, kind, c.ID, ended); err != nil {
		return err
	}
	if len(addenda) > 0 {
		if err := tx.Forget(ctx, kindAddendum, addenda...); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE mod_contracts.contracts SET kept = false, state = 'draft', closed_why = '', signed_count = 0 WHERE id = $1`, c.ID)

	return err
}

// situationCell says the situation, and how many people signed while it waits for the others.
func (c contract) situationCell(today string) sdk.Cell {
	if c.State == awaiting {
		return sdk.Cell{Kind: "text", Label: "contracts.signing.waiting", Values: map[string]any{"count": c.Round.Count, "people": c.Round.People}}
	}

	return sdk.LabelCell("contracts.situation." + c.situation(today))
}
