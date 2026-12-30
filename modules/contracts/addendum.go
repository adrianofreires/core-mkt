package contracts

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"github.com/adrianofreires/core-mkt/sdk"
)

// An addendum is a change that both sides sign (EM-105). It has a page and a text of its own, inside its contract, and changes
// nothing until somebody registers its signature. It is all about amounts, so it does not exist for who may not see them.

const (
	kindAddendum = "addendum"
	maxReason    = 200
)

func addenda() sdk.Resource {
	return sdk.Resource{
		Kind: kindAddendum, Path: "contracts-addenda", Icon: sdk.IconContract, Read: read, Write: write, Inside: kind, Refills: []string{kind},
		Show: showAddendum, Form: addendumForm, Save: saveAddendum, Look: lookAddendum, Briefs: briefsOfAddenda,
		Delete: &sdk.Deletion{Permission: write, Run: removeAddendum},
		Paper: &sdk.Paper{Tab: tabText, Sees: sees, About: aboutAddendum, Models: models, Changed: func(ctx context.Context, tx sdk.Tx, id, what string) error {
			c, _, err := findAddendum(ctx, tx, id)
			if err != nil {
				return err
			}

			return changes{{action: "addendum_" + what}}.log(ctx, tx, c.ID)
		}},
		Asks: []sdk.Ask{
			{Name: "sign", Permission: write, Form: signAddendumForm, Run: signAddendum},
			{Name: "void", Permission: write, Danger: true, Form: voidAddendumForm, Run: voidAddendum},
		},
	}
}

func (c contract) addendum(id string) *term {
	if c.Draft != nil && c.Draft.ID == id {
		return c.Draft
	}
	if at := slices.IndexFunc(c.Terms, func(t term) bool { return t.ID == id && t.Kind == termAddendum }); at >= 0 {
		return &c.Terms[at]
	}

	return nil
}

func findAddendum(ctx context.Context, tx sdk.Tx, id string) (contract, term, error) {
	return addendumBy(ctx, tx, id, find)
}

// lockAddendum locks the contract, which has the turn of every change to it.
func lockAddendum(ctx context.Context, tx sdk.Tx, id string) (contract, term, error) {
	return addendumBy(ctx, tx, id, lock)
}

func addendumBy(ctx context.Context, tx sdk.Tx, id string, get func(context.Context, sdk.Tx, string) (contract, error)) (contract, term, error) {
	if !sees(tx) {
		return contract{}, term{}, sdk.ErrNotFound
	}
	var of string
	if err := tx.QueryRow(ctx, `SELECT contract_id::text FROM mod_contracts.terms WHERE id = $1 AND kind = 'addendum'`, id).Scan(&of); err != nil {
		return contract{}, term{}, err
	}
	c, err := get(ctx, tx, of)
	if err != nil {
		return c, term{}, err
	}
	t := c.addendum(id)
	if t == nil {
		return c, term{}, sdk.ErrNotFound
	}

	return c, *t, nil
}

func (c contract) codeOf(t term) string { return c.Code + "-A" + strconv.Itoa(t.Number) }

// prepare writes the draft of an addendum.
func (c *contract) prepare(ctx context.Context, tx sdk.Tx, t *term) error {
	t.Kind, t.State, t.ByHand, t.Follows, t.Number = termAddendum, draft, true, c.lastID(), 1
	for _, one := range c.Terms {
		t.Number = max(t.Number, one.Number+1)
	}
	if err := t.write(ctx, tx, c.ID, true); err != nil {
		return err
	}

	return changes{{"addendum_draft", "", strconv.Itoa(t.Number)}}.log(ctx, tx, c.ID)
}

// written is what the form of an addendum is about: its contract, and what it has now.
func written(ctx context.Context, tx sdk.Tx, target sdk.Target, get func(context.Context, sdk.Tx, string) (contract, error)) (c contract, t term, err error) {
	if !sees(tx) {
		return c, t, sdk.ErrNotFound
	}
	if target.Operation == sdk.Edit {
		if c, t, err = addendumBy(ctx, tx, target.ID, get); err == nil && t.State != draft {
			err = sdk.ErrNotFound
		}

		return c, t, err
	}
	id := target.With[kind]
	if !sdk.IsID(id) {
		return c, t, sdk.ErrNotFound
	}
	if c, err = get(ctx, tx, id); err != nil {
		return c, t, err
	}
	if !c.mayAddenda() {
		return c, t, sdk.ErrNotFound
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return c, t, err
	}
	t = term{Deal: c.last()}
	t.Lines, t.Parts, t.Split, t.First, t.Later, t.End = standing(t.Lines), nil, 1, "", nil, c.End
	if t.Start = opening(c.openings(today), today); t.Start == "" { // The rest of the contract has no other period.
		t.Start = min(max(today, sdk.AddDays(c.Start, 1)), cmp.Or(c.End, today))
	}

	return c, t, nil
}

func addendumForm(ctx context.Context, tx sdk.Tx, target sdk.Target) ([]sdk.Field, error) {
	c, t, err := written(ctx, tx, target, find)
	if err != nil {
		return nil, err
	}
	terms, err := tx.Terms(ctx)
	if err != nil {
		return nil, err
	}
	services, err := tx.Services(ctx)
	if err != nil {
		return nil, err
	}
	channels, err := channelOptions(ctx, tx, append(slices.Clone(c.Lines), t.Lines...))
	if err != nil {
		return nil, err
	}
	lasts := sdk.LastsOpen
	if t.End != "" {
		lasts = sdk.LastsDate
	}

	return []sdk.Field{
		{Name: "contract", Kind: sdk.FieldHidden, Value: []string{c.ID}},
		{Name: "revision", Kind: sdk.FieldHidden, Value: []string{strconv.Itoa(t.Revision)}},
		{Name: "currency", Kind: sdk.FieldHidden, Value: []string{c.Currency}},
		{Name: "start", Kind: sdk.FieldDate, Label: "contracts.addendum.start", Hint: "contracts.addendum.start_help", Required: true, Value: []string{t.Start}, Group: "contracts.addendum.when", Half: true},
		{Name: "reason", Kind: sdk.FieldText, Label: "contracts.addendum.reason", Hint: "contracts.addendum.reason_help", Max: maxReason, Value: []string{t.Reason}, Group: "contracts.addendum.when", Half: true},
		{Name: "lasts", Kind: sdk.FieldSelect, Label: "contracts.addendum.lasts", Required: true, Options: []sdk.Option{{Value: sdk.LastsDate, Label: "contracts.lasts.date"}, {Value: sdk.LastsOpen, Label: "contracts.lasts.open"}}, Value: []string{lasts}, Group: "contracts.addendum.when", Half: true},
		{Name: "end", Kind: sdk.FieldDate, Label: "contracts.contract.last_day", Required: true, Value: []string{t.End}, Group: "contracts.addendum.when", Half: true, When: "lasts", Is: []string{sdk.LastsDate}},
		{Name: "deal", Kind: sdk.FieldDeal, Label: "contracts.contract.services", Hint: "contracts.addendum.services_help", Required: true, Value: []string{t.Value()}, Group: "contracts.contract.services", Deal: &sdk.DealForm{
			Start: "start", Lasts: "lasts", End: "end", Currency: "currency", Services: services, Channels: channels, Keeps: tx.Can(sdk.PermissionServices), Changes: true, Home: terms.Home, Foreign: terms.Foreign,
		}},
	}, nil
}

// readAddendum takes one from what somebody sent.
func readAddendum(c contract, before term, sent sdk.Values) (term, error) {
	t := before
	deal, problem, _, err := sdk.ReadDeal(sent.Get("deal"))
	if err != nil {
		return t, err
	}
	if problem != "" {
		return t, &sdk.FieldError{Field: "deal", Key: problem}
	}
	deal.Every, deal.When, deal.Part = c.Every, c.When, c.Part
	t.Deal, t.Reason = deal, sent.Get("reason")
	t.Start, t.End = sent.Get("start"), ""
	if sent.Get("lasts") == sdk.LastsDate {
		t.End = sent.Get("end")
	}

	return t, c.accepts(t)
}

// accepts says whether a change fits after the last one. Nothing is left without a contract, and nothing changes the past
// of another change.
func (c contract) accepts(t term) error {
	first := sdk.AddDays(c.Start, 1)
	if len(c.Terms) > 0 {
		first = max(first, c.last().Start)
	}
	switch {
	case t.Start < first:
		return &sdk.FieldError{Field: "start", Key: "contracts.errors.addendum_early"}
	case c.End != "" && t.Start > sdk.AddDays(c.End, 1):
		return &sdk.FieldError{Field: "start", Key: "contracts.errors.addendum_late"}
	case t.End != "" && t.End < t.Start:
		return &sdk.FieldError{Field: "end", Key: "contracts.errors.end_before_start"}
	case t.End > sdk.AddMonths(c.Start, 12*sdk.MaxDealYears, 0):
		return &sdk.FieldError{Field: "end", Key: "contracts.errors.too_long", Values: map[string]any{"years": sdk.MaxDealYears}}
	}

	return nil
}

func saveAddendum(ctx context.Context, tx sdk.Tx, target sdk.Target, sent sdk.Values) (string, error) {
	if target.Operation == sdk.Create {
		target.With = map[string]string{kind: sent.Get("contract")}
	}
	c, before, err := written(ctx, tx, target, lock)
	if err != nil {
		return "", err
	}
	if target.Operation == sdk.Edit && sent.Get("revision") != strconv.Itoa(before.Revision) {
		return "", &sdk.FieldError{Field: "start", Key: "contracts.errors.changed_meanwhile"}
	}
	t, err := readAddendum(c, before, sent)
	if err != nil {
		return "", err
	}
	if err := takeLines(ctx, tx, &t.Deal, append(slices.Clone(c.Lines), before.Lines...), c.Currency); err != nil {
		return "", err
	}
	if target.Operation == sdk.Create {
		err := c.prepare(ctx, tx, &t)

		return t.ID, err
	}
	t.Follows = c.lastID()

	return t.ID, t.write(ctx, tx, c.ID, false)
}

func removeAddendum(ctx context.Context, tx sdk.Tx, id string) (title, code string, err error) {
	c, t, err := lockAddendum(ctx, tx, id)
	if err != nil {
		return "", "", err
	}
	was, err := signedOnce(ctx, tx, c.ID, id)
	if err != nil {
		return "", "", err
	}
	if t.State != draft || was {
		return "", "", &sdk.FieldError{Field: "code", Key: "contracts.errors.signed_once"}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mod_contracts.terms WHERE id = $1`, id); err != nil {
		return "", "", err
	}
	if err := tx.Forget(ctx, kindAddendum, id); err != nil {
		return "", "", err
	}
	if title, err = tx.Text("contracts.addendum.name", map[string]any{"number": t.Number}); err != nil {
		return "", "", err
	}

	return title, c.codeOf(t), changes{{"addendum_deleted", "", strconv.Itoa(t.Number)}}.log(ctx, tx, c.ID)
}

func signedOnce(ctx context.Context, tx sdk.Tx, contractID, id string) (bool, error) {
	all, err := signaturesOf(ctx, tx, contractID)

	return slices.ContainsFunc(all, func(s signature) bool { return s.term == id }), err
}

// Its signature.

func signAddendumForm(ctx context.Context, tx sdk.Tx, id string) (*sdk.AskForm, error) {
	c, t, err := findAddendum(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if t.State != draft || !c.inForce() {
		return nil, sdk.ErrNotFound
	}
	about, err := dated(tx, "contracts.sign.after_addendum", t.Start)
	if err != nil {
		return nil, err
	}
	notes := []sdk.Notice{about}
	if t.Follows != c.lastID() {
		notes = append(notes, sdk.Notice{Key: "contracts.errors.look_again"})
	}

	return signForm(ctx, tx, kindAddendum, id, stamp(t.Revision), notes...)
}

func signAddendum(ctx context.Context, tx sdk.Tx, id string, sent sdk.Values) (*sdk.Goes, error) {
	c, t, err := lockAddendum(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if t.State != draft || !c.inForce() {
		return nil, sdk.ErrNotFound
	}
	if err := stale(sent, t.Revision); err != nil {
		return nil, err
	}
	// It was written over amounts that another change has put away meanwhile.
	if t.Follows != c.lastID() {
		return nil, &sdk.FieldError{Field: "revision", Key: "contracts.errors.look_again"}
	}
	if err := c.accepts(t); err != nil {
		return nil, &sdk.FieldError{Field: "revision", Key: "contracts.errors.look_again"}
	}
	if err := sign(ctx, tx, c.ID, id, sent); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE mod_contracts.terms SET state = 'signed', signed_at = clock_timestamp(), ended_before = NULLIF($2, '')::date, revision = revision + 1, updated_at = NOW() WHERE id = $1`, id, c.End); err != nil {
		return nil, err
	}
	if c.End != t.End { // Both sides agreed on another last day, after somebody had said that it stops.
		c.Stops, c.StopsNote = "", ""
	}
	t.State, t.EndedBefore = "signed", c.End
	c.join(t)
	from, err := tx.Date(t.Start)
	if err != nil {
		return nil, err
	}
	tx.Say("contracts.addendum.ask_sign_done", map[string]any{"date": from})

	return &sdk.Goes{Kind: kind, ID: c.ID, Tab: tabTerm}, c.decided(ctx, tx, change{"addendum_signed", "", sent.Get("signed_on")})
}

// mayVoidAddendum is only for the last change: one that came later was written over it.
func (c contract) mayVoidAddendum(t term) bool {
	return t.State != draft && c.inForce() && c.Draft == nil && c.lastID() == t.ID
}

func voidAddendumForm(ctx context.Context, tx sdk.Tx, id string) (*sdk.AskForm, error) {
	c, t, err := findAddendum(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if !c.mayVoidAddendum(t) {
		return nil, sdk.ErrNotFound
	}

	return voidForm(stamp(t.Revision), "contracts.void.about_addendum"), nil
}

func voidAddendum(ctx context.Context, tx sdk.Tx, id string, sent sdk.Values) (*sdk.Goes, error) {
	c, t, err := lockAddendum(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if !c.mayVoidAddendum(t) {
		return nil, sdk.ErrNotFound
	}
	if err := stale(sent, t.Revision); err != nil {
		return nil, err
	}
	if err := void(ctx, tx, c.ID, id, sent.Get("why")); err != nil {
		return nil, err
	}
	c.leave()
	if _, err := tx.Exec(ctx, `UPDATE mod_contracts.terms SET state = 'draft', signed_at = NULL, ended_before = NULL, follows = NULLIF($2, '')::uuid, revision = revision + 1, updated_at = NOW() WHERE id = $1`, id, c.lastID()); err != nil {
		return nil, err
	}

	return nil, c.decided(ctx, tx, change{"addendum_voided", "", strconv.Itoa(t.Number)})
}

// What it changes.

// shiftOf compares a service before and after. Without from or to, it is new or it leaves.
func shiftOf(from, to *sdk.DealLine, currency string) (shift sdk.Shift, changed bool) {
	cell := func(line *sdk.DealLine) *sdk.Cell {
		if line == nil {
			return nil
		}
		one := sdk.Worth{Label: "contracts.worth." + line.Bill, Amount: line.Amount(), Percent: line.Percent, Currency: currency}
		if line.Bill != sdk.BillShare {
			one.Percent = 0
		}
		said := sdk.WorthCell([]sdk.Worth{one})
		if line.Least > 0 {
			said.Worth = append(said.Worth, sdk.Worth{Label: "contracts.worth.least", Amount: line.Least, Currency: currency})
		}

		return &said
	}
	shift = sdk.Shift{From: cell(from), To: cell(to)}
	switch {
	case from == nil:
		shift.Text = to.Name

		return shift, true
	case to == nil:
		gone := sdk.LabelCell("contracts.addendum.leaves")
		shift.Text, shift.To = from.Name, &gone

		return shift, true
	}
	shift.Text = to.Name
	changed = from.Bill != to.Bill || from.Money != to.Money || from.Amount() != to.Amount() || from.Quantity != to.Quantity || from.Percent != to.Percent || from.Base != to.Base || from.Least != to.Least

	return shift, changed
}

// piecesShift compares the pieces of a service.
func piecesShift(from, to sdk.DealLine) (sdk.Shift, bool) {
	cell := func(all []sdk.DealPieces) *sdk.Cell {
		one := sdk.NoValue("contracts.contract.no_pieces")
		if len(all) > 0 {
			one = piecesCell(all, nil)
		}

		return &one
	}
	same := func(a, b sdk.DealPieces) bool { return a.Channel == b.Channel && a.Count == b.Count }

	return sdk.Shift{Text: to.Name, Label: "contracts.contract.pieces", From: cell(from.Pieces), To: cell(to.Pieces)}, !slices.EqualFunc(from.Pieces, to.Pieces, same)
}

// shifts lists every service that differs. A service that lost its ID, as in a change from before they had one, is the next
// one with its name.
func shifts(from, to []sdk.DealLine, currency string) (all []sdk.Shift) {
	left := slices.Clone(to)
	take := func(from sdk.DealLine) *sdk.DealLine {
		at := slices.IndexFunc(left, func(line sdk.DealLine) bool { return line.ID == from.ID })
		if at < 0 {
			at = slices.IndexFunc(left, func(line sdk.DealLine) bool { return line.Name == from.Name })
		}
		if at < 0 {
			return nil
		}
		line := left[at]
		left = slices.Delete(left, at, at+1)

		return &line
	}
	for _, line := range from {
		now := take(line)
		if shift, changed := shiftOf(&line, now, currency); changed {
			all = append(all, shift)
		}
		if now == nil {
			continue
		}
		if shift, changed := piecesShift(line, *now); changed {
			all = append(all, shift)
		}
	}
	for _, line := range left {
		shift, _ := shiftOf(nil, &line, currency)
		if shift.From = nil; line.Bill != sdk.BillOnce {
			none := sdk.LabelCell("contracts.addendum.enters")
			shift.From = &none
		}
		all = append(all, shift)
	}

	return all
}

// brings says what an addendum changes, for its page and for who writes it.
func (c contract) brings(ctx context.Context, tx sdk.Tx, t term) (*sdk.Outlook, error) {
	now, was := c.before(t.ID), c.End
	if t.State != draft && t.ID != "" {
		was = t.EndedBefore
	}
	seen := &sdk.Outlook{Shifts: shifts(standing(now.Lines), t.Lines, c.Currency), Empty: "contracts.addendum.nothing"}
	dates := func(day string) *sdk.Cell {
		cell := sdk.LabelCell("contracts.contract.no_end")
		if day != "" {
			cell = sdk.DateCell(day)
		}

		return &cell
	}
	if was != t.End {
		seen.Shifts = append(seen.Shifts, sdk.Shift{Label: "contracts.contract.end", From: dates(was), To: dates(t.End)})
	}
	if now.Day != t.Day {
		before, after := sdk.NumberCell(int64(now.Day)), sdk.NumberCell(int64(t.Day))
		seen.Shifts = append(seen.Shifts, sdk.Shift{Label: "contracts.paper.values_due_day", From: &before, To: &after})
	}
	month := c.monthly(now, t)
	moves := now.Sum(sdk.BillMonthly, sdk.MoneyAgency) != t.Sum(sdk.BillMonthly, sdk.MoneyAgency)
	if moves {
		seen.Shifts = append(seen.Shifts, month)
	}
	if t.State != draft && t.ID != "" {
		return seen, nil
	}
	after := c
	after.join(t)
	if total, ends := after.Total(); ends && len(seen.Shifts) > 0 {
		shift := sdk.Shift{Label: "contracts.contract.total"}
		cell := sdk.MoneyCell(total, c.Currency)
		if before, ended := c.Total(); ended && before != total {
			from := sdk.MoneyCell(before, c.Currency)
			shift.From = &from
		}
		shift.To = &cell
		seen.Shifts = append(seen.Shifts, shift)
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	if moves && len(c.Periods(t.Start, t.Start)) == 0 {
		notice, err := dated(tx, "contracts.addendum.middle", t.Start)
		if err != nil {
			return nil, err
		}
		seen.Notes = append(seen.Notes, sdk.Note{Notice: notice})
	}
	if t.Start < today {
		note, err := warning(tx, "contracts.adjust.past", t.Start)
		if err != nil {
			return nil, err
		}
		seen.Notes = append(seen.Notes, note)
	}

	return seen, nil
}

func lookAddendum(ctx context.Context, tx sdk.Tx, target sdk.Target, sent sdk.Values) (*sdk.Outlook, error) {
	c, before, err := written(ctx, tx, target, find)
	if err != nil {
		return nil, err
	}
	if sent.Get("start") == "" || sent.Get("deal") == "" || sent.Get("lasts") == sdk.LastsDate && sent.Get("end") == "" {
		return &sdk.Outlook{Empty: "contracts.addendum.wait", Blocked: true}, nil
	}
	t, err := readAddendum(c, before, sent)
	if refused, ok := err.(*sdk.FieldError); ok { //nolint:errorlint // readAddendum returns it as it is.
		return &sdk.Outlook{Blocked: true, Notes: []sdk.Note{{Notice: sdk.Notice{Key: refused.Key, Values: refused.Values}, Tone: sdk.ToneWarning}}}, nil
	}
	if err != nil {
		return nil, err
	}

	return c.brings(ctx, tx, t)
}

func showAddendum(ctx context.Context, tx sdk.Tx, id, tab string) (*sdk.Record, error) {
	c, t, err := findAddendum(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	title, err := tx.Text("contracts.addendum.name", map[string]any{"number": t.Number})
	if err != nil {
		return nil, err
	}
	all, err := signaturesOf(ctx, tx, c.ID)
	if err != nil {
		return nil, err
	}
	record := &sdk.Record{
		Title: title, Code: c.codeOf(t), Parent: &sdk.Parent{Kind: kind, ID: c.ID, Tab: tabTerm, Title: c.Title}, Panels: []sdk.Panel{}, Tab: "overview",
		Tabs:   []sdk.Tab{{Name: "overview", Label: "contracts.addendum.changes"}, {Name: tabText, Label: "contracts.tabs.text"}},
		Locked: t.State != draft,
		Stays:  t.State != draft || slices.ContainsFunc(all, func(s signature) bool { return s.term == id }),
	}
	if tab == tabText {
		record.Tab = tab
	}
	record.Facts = []sdk.Fact{
		{Label: "contracts.contract.signature", Cell: sdk.LabelCell("contracts.state." + map[bool]string{true: draft, false: outside}[t.State == draft])},
		{Label: "contracts.addendum.start", Cell: sdk.DateCell(t.Start)},
	}
	if t.Reason != "" {
		record.Facts = append(record.Facts, sdk.Fact{Label: "contracts.addendum.reason", Cell: sdk.TextCell(t.Reason)})
	}
	switch {
	case t.State == draft && c.inForce():
		if t.Follows != c.lastID() {
			record.Banners = append(record.Banners, sdk.Banner{Note: sdk.Note{Notice: sdk.Notice{Key: "contracts.errors.look_again"}, Tone: sdk.ToneWarning}})
		}
		record.Turns = append(record.Turns, sdk.Turn{Ask: "sign", Label: "contracts.contract.ask_sign", About: "contracts.sign.turn"})
	case c.mayVoidAddendum(t):
		record.Turns = append(record.Turns, sdk.Turn{Ask: "void", Label: "contracts.contract.ask_void", About: "contracts.void.turn"})
	}
	if record.Tab == "overview" {
		seen, err := c.brings(ctx, tx, t)
		if err != nil {
			return nil, err
		}
		record.Panels = append(record.Panels, sdk.Panel{Kind: sdk.PanelOutlook, Label: "contracts.addendum.changes", Outlook: seen})
		if mine := slices.DeleteFunc(all, func(s signature) bool { return s.term != id }); len(mine) > 0 {
			panel, err := signaturesPanel(tx, c, mine)
			if err != nil {
				return nil, err
			}
			record.Panels = append(record.Panels, panel)
		}
	}

	return record, nil
}

// aboutAddendum has the fields of the text of an addendum: those of its contract, with what the addendum changes.
func aboutAddendum(ctx context.Context, tx sdk.Tx, id string) (*sdk.PaperAbout, error) {
	if id == "" {
		return about(ctx, tx, "")
	}
	c, t, err := findAddendum(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	title, err := tx.Text("contracts.addendum.name", map[string]any{"number": t.Number})
	if err != nil {
		return nil, err
	}
	whole := c
	for len(whole.Terms) > 0 && t.State != draft && whole.Terms[len(whole.Terms)-1].ID != id {
		whole.leave()
	}
	if t.State == draft {
		whole.join(t)
	}
	now := c
	now.Deal, now.Start, now.End, now.First = t.Deal, c.Start, t.End, cmp.Or(t.First, t.Start)
	w := writer{ctx: ctx, tx: tx, c: now, whole: whole, changes: &t, was: c.before(t.ID)}
	w.contract()
	w.addendum()
	w.services()
	w.values()
	all := &sdk.PaperAbout{Title: title, Code: c.codeOf(t), Client: c.ClientID, Company: c.CompanyID, State: "contracts.state." + draft, Fields: w.fields}
	if t.State != draft {
		all.State, all.Locked = "contracts.state."+outside, "contracts.paper.locked"
	}

	return all, w.err
}

// briefsOfAddenda names those whose contract the person sees, with the title of the contract below.
func briefsOfAddenda(ctx context.Context, tx sdk.Tx, ids []string) (map[string]sdk.Brief, error) {
	all := map[string]sdk.Brief{}
	if !sees(tx) {
		return all, nil
	}
	type row struct {
		id, title string
		number    int
	}
	rows, err := tx.Query(ctx, `
		SELECT t.id::text, c.title, t.number FROM mod_contracts.terms t JOIN mod_contracts.contracts c ON c.id = t.contract_id
		WHERE t.id = ANY($1::uuid[]) AND t.kind = 'addendum'`, ids)
	found, err := sdk.Collect(rows, err, func(s sdk.Scanner, r *row) error { return s.Scan(&r.id, &r.title, &r.number) })
	for _, one := range found {
		title, wrong := tx.Text("contracts.addendum.name", map[string]any{"number": one.number})
		if wrong != nil {
			return nil, wrong
		}
		all[one.id] = sdk.Brief{Title: title, Place: one.title}
	}

	return all, err
}
