package contracts

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// decision is a change to a contract that asks something first. Every one of them locks the contract and sees again whether it
// is still possible, so two people never decide over each other.
type decision struct {
	name    string
	danger  bool
	allowed func(contract) bool
	form    func(context.Context, sdk.Tx, contract) (*sdk.AskForm, error)
	look    func(context.Context, sdk.Tx, contract, sdk.Values) (*sdk.Outlook, error)
	run     func(context.Context, sdk.Tx, *contract, sdk.Values) (*sdk.Goes, error)
}

func stamp(revision int) sdk.Field {
	return sdk.Field{Name: "revision", Kind: sdk.FieldHidden, Value: []string{strconv.Itoa(revision)}}
}

func stale(sent sdk.Values, revision int) error {
	if sent.Get("revision") != strconv.Itoa(revision) {
		return &sdk.FieldError{Field: "revision", Key: "contracts.errors.changed_meanwhile"}
	}

	return nil
}

func (d decision) find(ctx context.Context, tx sdk.Tx, id string) (contract, error) {
	c, err := find(ctx, tx, id)
	if err == nil && (!sees(tx) || !d.allowed(c)) {
		err = sdk.ErrNotFound
	}

	return c, err
}

func (d decision) ask() sdk.Ask {
	one := sdk.Ask{Name: d.name, Permission: write, Danger: d.danger, Form: func(ctx context.Context, tx sdk.Tx, id string) (*sdk.AskForm, error) {
		c, err := d.find(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		asked, err := d.form(ctx, tx, c)
		if err == nil && d.run != nil {
			asked.Fields = append([]sdk.Field{stamp(c.Revision)}, asked.Fields...)
		}

		return asked, err
	}}
	if d.look != nil {
		one.Look = func(ctx context.Context, tx sdk.Tx, id string, sent sdk.Values) (*sdk.Outlook, error) {
			c, err := d.find(ctx, tx, id)
			if err != nil {
				return nil, err
			}

			return d.look(ctx, tx, c, sent)
		}
	}
	if d.run == nil { // It changes nothing, and d.find already asks whether the person sees the values.
		one.Permission = read
	} else {
		one.Run = func(ctx context.Context, tx sdk.Tx, id string, sent sdk.Values) (*sdk.Goes, error) {
			c, err := lock(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			if !d.allowed(c) {
				return nil, sdk.ErrNotFound
			}
			if err := stale(sent, c.Revision); err != nil {
				return nil, err
			}

			return d.run(ctx, tx, &c, sent)
		}
	}

	return one
}

// The conditions of each decision. The page offers what they allow.
func (c contract) maySign() bool { return c.State == draft }
func (c contract) mayUnsign() bool {
	return c.inForce() && len(c.Terms) == 0 && c.Draft == nil && len(c.Refused) == 0
}

// mayVoid is for what somebody told the system. The tab of the signatures takes back the others, one by one.
func (c contract) mayVoid() bool   { return c.mayUnsign() && c.Round.Version == 0 }
func (c contract) mayAdjust() bool { return c.inForce() && c.Adjust != "" && !c.held() }
func (c contract) mayRenew() bool {
	return c.inForce() && c.End != "" && c.Stops == "" && c.AtEnd != endsOpen && !c.held()
}
func (c contract) mayStop() bool    { return c.inForce() && c.End != "" && c.goesOn() }
func (c contract) mayClose() bool   { return c.inForce() }
func (c contract) mayReopen() bool  { return c.counts() && c.ClosedWhy != "" }
func (c contract) mayAddenda() bool { return c.inForce() && c.Draft == nil }
func (c contract) mayUndo() bool {
	if !c.inForce() || len(c.Terms) == 0 || c.held() {
		return false
	}
	t := c.Terms[len(c.Terms)-1]

	return t.ByHand && t.Kind != termAddendum
}

// mayResume needs a last day that did not pass: after it, the contract ended.
func (c contract) mayResume(today string) bool {
	return c.inForce() && c.Stops != "" && c.End >= today
}

func asks() []sdk.Ask {
	resume := func(c contract) bool { return c.inForce() && c.Stops != "" }
	all := []sdk.Ask{}
	for _, one := range []decision{
		{name: "sign", allowed: contract.maySign, form: signContractForm, run: signContract},
		{name: "void", danger: true, allowed: contract.mayVoid, form: voidContractForm, run: voidContract},
		{name: "adjust", allowed: contract.mayAdjust, form: adjustForm, look: adjustLook, run: adjust},
		{name: "skip", allowed: contract.maySkip, form: skipForm, run: skipRise},
		{name: "unskip", allowed: contract.mayUnskip, form: unskipForm, run: unskip},
		{name: "renew", allowed: contract.mayRenew, form: renewForm, look: renewLook, run: renew},
		{name: "stop", allowed: contract.mayStop, form: stopForm, run: stop},
		{name: "resume", allowed: resume, form: resumeForm, run: resumeRenewal},
		{name: "close", danger: true, allowed: contract.mayClose, form: closeForm, look: closeLook, run: closeContract},
		{name: "reopen", allowed: contract.mayReopen, form: reopenForm, run: reopen},
		{name: "undo", danger: true, allowed: contract.mayUndo, form: undoForm, run: undo},
		{name: "project_new", allowed: contract.inForce, form: projectForm, run: createProjects},
		{name: "project_link", allowed: contract.inForce, form: linkForm, run: linkProject},
		{name: "project_unlink", allowed: contract.inForce, form: unlinkForm, run: unlinkProject},
		{name: "task_new", allowed: always, form: newTaskForm, run: createTask},
		{name: "task_link", allowed: always, form: linkTaskForm, run: linkTask},
		{name: "task_unlink", allowed: always, form: unlinkTaskForm, run: unlinkTasks},
		{name: "worth", allowed: contract.counts, form: worthForm, look: worthLook},
	} {
		all = append(all, one.ask())
	}

	return all
}

// dated is a text with a date in it.
func dated(tx sdk.Tx, key, day string) (sdk.Notice, error) {
	text, err := tx.Date(day)

	return sdk.Notice{Key: key, Values: map[string]any{"date": text}}, err
}

func warning(tx sdk.Tx, key, day string) (sdk.Note, error) {
	notice, err := dated(tx, key, day)

	return sdk.Note{Notice: notice, Tone: sdk.ToneWarning}, err
}

// Signed somewhere else.

func signContractForm(ctx context.Context, tx sdk.Tx, c contract) (*sdk.AskForm, error) {
	about := []sdk.Notice{{Key: "contracts.sign.after"}}
	known, err := tx.ClientsByID(ctx, c.ClientID)
	if err != nil {
		return nil, err
	}
	if known[c.ClientID].Lead {
		about = append(about, sdk.Notice{Key: "contracts.sign.lead", Values: map[string]any{"name": known[c.ClientID].Name}})
	}
	asked, err := signForm(ctx, tx, kind, c.ID, stamp(c.Revision), about...)
	if err == nil {
		asked.Fields = asked.Fields[1:] // decision.ask adds it.
	}

	return asked, err
}

func signContract(ctx context.Context, tx sdk.Tx, c *contract, sent sdk.Values) (*sdk.Goes, error) {
	if err := sign(ctx, tx, c.ID, "", sent); err != nil {
		return nil, err
	}

	return nil, c.begin(ctx, tx, sent.Get("signed_on"), "signed")
}

func voidContractForm(context.Context, sdk.Tx, contract) (*sdk.AskForm, error) {
	asked := voidForm(sdk.Field{}, "contracts.void.about")
	asked.Fields = asked.Fields[1:]

	return asked, nil
}

func voidContract(ctx context.Context, tx sdk.Tx, c *contract, sent sdk.Values) (*sdk.Goes, error) {
	if err := void(ctx, tx, c.ID, "", sent.Get("why")); err != nil {
		return nil, err
	}
	c.State, c.Stops, c.StopsNote = draft, "", ""
	if err := c.settle(ctx, tx); err != nil {
		return nil, err
	}

	return nil, changes{{action: "voided"}}.log(ctx, tx, c.ID)
}

// Adjustment of the amounts, which the signed text already allows.

// openings are the first days of the periods where an amount may change, after the last change.
func (c contract) openings(today string) []string {
	until := sdk.AddMonths(today, 15, 0)
	if c.End != "" {
		until = c.End
	}
	days := c.Periods(cmp.Or(c.last().Start, c.Start), until)

	return slices.DeleteFunc(days, func(day string) bool { return day <= c.Start })
}

// opening is the first of them on a day or after it, or the last one.
func opening(days []string, day string) string {
	if len(days) == 0 {
		return ""
	}
	for _, one := range days {
		if one >= day {
			return one
		}
	}

	return days[len(days)-1]
}

// rule says in words how the amounts rise.
func (c contract) rule(tx sdk.Tx) (string, error) {
	values := map[string]any{"name": c.AdjustName, "percent": tx.Percent(c.AdjustRate), "count": c.AdjustMonths}

	return tx.Text("contracts.adjust.rule_"+c.Adjust, values)
}

func adjustForm(ctx context.Context, tx sdk.Tx, c contract) (*sdk.AskForm, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	rule, err := c.rule(tx)
	if err != nil {
		return nil, err
	}
	asked := &sdk.AskForm{About: []sdk.Notice{{Key: "contracts.adjust.about", Values: map[string]any{"rule": rule}}}, Fields: []sdk.Field{}}
	days := c.openings(today)
	if len(days) == 0 {
		asked.About = append(asked.About, sdk.Notice{Key: "contracts.adjust.no_period"})

		return asked, nil
	}
	starts := []sdk.Option{}
	for _, day := range days {
		text, err := tx.Date(day)
		if err != nil {
			return nil, err
		}
		starts = append(starts, sdk.Option{Value: day, Text: text})
	}
	lines, chosen := []sdk.Option{}, []string{}
	for i, line := range standing(c.last().Lines) {
		if line.Price == 0 && line.Least == 0 {
			continue
		}
		option := sdk.Option{Value: strconv.Itoa(i), Text: line.Name}
		switch {
		case line.Bill == sdk.BillShare:
			option.Label = "contracts.adjust.least"
		case line.Money == sdk.MoneyOthers:
			option.Label = "contracts.adjust.others"
		default:
			chosen = append(chosen, option.Value)
		}
		lines = append(lines, option)
	}
	percent, source := "", ""
	if c.Adjust == "fixed" {
		percent = sdk.PercentText(c.AdjustRate)
	} else {
		source = c.AdjustName
	}
	if err := c.search(ctx, tx, asked); err != nil {
		return nil, err
	}
	asked.Fields = append(asked.Fields,
		sdk.Field{Name: "percent", Kind: sdk.FieldDecimal, Label: "contracts.adjust.percent", Required: true, Decimals: 2, Unit: "%", Value: []string{percent}, Half: true},
		sdk.Field{Name: "start", Kind: sdk.FieldSelect, Label: "contracts.adjust.start", Required: true, Options: starts, Value: []string{opening(days, cmp.Or(c.nextRise(), today))}, Half: true},
		sdk.Field{Name: "source", Kind: sdk.FieldText, Label: "contracts.adjust.source", Hint: "contracts.adjust.source_help", Max: maxTitle, Value: []string{source}},
		sdk.Field{Name: "lines", Kind: sdk.FieldChoices, Label: "contracts.adjust.lines", Required: true, Options: lines, Value: chosen},
	)
	if c.shown() {
		if sees, err := tx.InPortal(ctx, portal().Area); err != nil {
			return nil, err
		} else if sees {
			asked.Fields = append(asked.Fields, sdk.Field{Name: "tell", Kind: sdk.FieldCheck, Label: "contracts.adjust.tell", Hint: "contracts.adjust.tell_help", Value: []string{""}})
		}
	}

	return asked, nil
}

// adjusted is the contract from a day on, with the new amounts.
func (c contract) adjusted(sent sdk.Values) (term, error) {
	t := term{Kind: termAdjust, ByHand: true, Deal: c.last(), Percent: sdk.ReadPercent(sent.Get("percent")), Source: sent.Get("source")}
	t.Start, t.End, t.Parts, t.Split, t.First, t.Later = sent.Get("start"), c.End, nil, 1, "", nil
	t.Lines = rises(standing(t.Lines), t.Percent, func(at int, _ sdk.DealLine) bool { return slices.Contains(sent["lines"], strconv.Itoa(at)) })

	return t, checkRise(t)
}

func checkRise(t term) error {
	switch {
	case t.Percent < -100_00 || t.Percent > 1000_00:
		return &sdk.FieldError{Field: "percent", Key: "contracts.errors.percent"}
	case !fits(t.Lines):
		return &sdk.FieldError{Field: "percent", Key: "core.deal.too_much", Values: map[string]any{"line": 0}}
	}

	return nil
}

// warnings about an amount that changes on a day.
func (c contract) warnings(ctx context.Context, tx sdk.Tx, t term) (notes []sdk.Note, err error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	say := func(key, day string) {
		if err == nil {
			var note sdk.Note
			note, err = warning(tx, key, day)
			notes = append(notes, note)
		}
	}
	if since := c.lastRise(); t.Percent != 0 {
		if key := tx.EarlyAdjustment(since, t.Start); key != "" {
			say(key, since)
		}
	}
	if t.Start < today {
		say("contracts.adjust.past", t.Start)
	}
	if c.Draft != nil {
		say("contracts.adjust.draft", c.Draft.Start)
	}

	return notes, err
}

func (c contract) monthly(now sdk.Deal, t term) sdk.Shift {
	return amounts("contracts.sum.month", now.Sum(sdk.BillMonthly, sdk.MoneyAgency), t.Sum(sdk.BillMonthly, sdk.MoneyAgency), c.Currency)
}

func amounts(label string, from, to int64, currency string) sdk.Shift {
	before, after := sdk.MoneyCell(from, currency), sdk.MoneyCell(to, currency)

	return sdk.Shift{Label: label, From: &before, To: &after, Strong: true}
}

func adjustLook(ctx context.Context, tx sdk.Tx, c contract, sent sdk.Values) (*sdk.Outlook, error) {
	if sent.Get("start") == "" || sent.Get("percent") == "" || sdk.ReadPercent(sent.Get("percent")) == 0 {
		return &sdk.Outlook{Empty: "contracts.adjust.wait", Blocked: true}, nil
	}
	t, err := c.adjusted(sent)
	if refused, ok := err.(*sdk.FieldError); ok { //nolint:errorlint // checkRise returns it as it is.
		return &sdk.Outlook{Blocked: true, Notes: []sdk.Note{{Notice: sdk.Notice{Key: refused.Key, Values: refused.Values}, Tone: sdk.ToneWarning}}}, nil
	}
	seen := &sdk.Outlook{Blocked: len(sent["lines"]) == 0}
	now := c.last()
	now.Lines = standing(now.Lines)
	for i, line := range now.Lines {
		if shift, changed := shiftOf(&line, &t.Lines[i], c.Currency); changed {
			seen.Shifts = append(seen.Shifts, shift)
		}
	}
	seen.Shifts = append(seen.Shifts, c.monthly(now, t))
	if seen.Notes, err = c.warnings(ctx, tx, t); err != nil {
		return nil, err
	}
	if t.Percent < 0 {
		seen.Confirm = "contracts.adjust.lower"
	}

	return seen, nil
}

func adjust(ctx context.Context, tx sdk.Tx, c *contract, sent sdk.Values) (*sdk.Goes, error) {
	if sdk.ReadPercent(sent.Get("percent")) == 0 {
		return nil, &sdk.FieldError{Field: "percent", Key: "contracts.errors.percent"}
	}
	if len(sent["lines"]) == 0 {
		return nil, &sdk.FieldError{Field: "lines", Key: "contracts.errors.no_line"}
	}
	t, err := c.adjusted(sent)
	if err != nil {
		return nil, err
	}
	if t.Percent < 0 && sent.Get(sdk.Confirmed) != "1" {
		return nil, &sdk.FieldError{Field: "percent", Key: "contracts.errors.lower"}
	}
	if err := c.found(ctx, tx, &t, sent.Get("found")); err != nil {
		return nil, err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}

	if err := c.rise(ctx, tx, today, t); err != nil {
		return nil, err
	}
	if sent.Get("tell") == "1" {
		err = tx.TellClient(ctx, kind, c.ID, sdk.NewsAmount)
	}

	return &sdk.Goes{ID: c.ID, Tab: tabTerm}, err
}

// rise puts an adjustment at the end of a contract, and in its history.
func (c *contract) rise(ctx context.Context, tx sdk.Tx, today string, t term) error {
	from := c.on(max(today, t.Start))
	if err := c.add(ctx, tx, t); err != nil {
		return err
	}

	return changes{{"adjusted", from.money(sdk.BillMonthly), c.on(t.Start).money(sdk.BillMonthly)}}.log(ctx, tx, c.ID)
}

// Renewal.

func renewForm(ctx context.Context, tx sdk.Tx, c contract) (*sdk.AskForm, error) {
	lasts, chosen := []sdk.Option{}, "12"
	for _, months := range sdk.DealMonths {
		value := strconv.Itoa(months)
		lasts = append(lasts, sdk.Option{Value: value, Label: "contracts.lasts.months_" + value})
		if monthsOf(c.Start, c.agreed()) == months {
			chosen = value
		}
	}
	about := "contracts.renew.addendum"
	if c.AtEnd == endsInRenewal {
		about = "contracts.renew.agreed"
	}
	percent, asked := "", &sdk.AskForm{About: []sdk.Notice{{Key: about}}}
	if rise := c.nextRise(); rise != "" && rise <= sdk.AddDays(c.End, 1) {
		if c.Adjust == "fixed" {
			percent = sdk.PercentText(c.AdjustRate)
		}
		if err := c.search(ctx, tx, asked); err != nil {
			return nil, err
		}
	}
	asked.Fields = append([]sdk.Field{
		{Name: "lasts", Kind: sdk.FieldSelect, Label: "contracts.renew.lasts", Required: true, Options: lasts, Value: []string{chosen}, Half: true},
	}, append(asked.Fields, []sdk.Field{
		{Name: "percent", Kind: sdk.FieldDecimal, Label: "contracts.renew.percent", Hint: "contracts.renew.percent_help", Decimals: 2, Unit: "%", Value: []string{percent}, Half: true},
		{Name: "source", Kind: sdk.FieldText, Label: "contracts.adjust.source", Max: maxTitle, Value: []string{""}},
	}...)...)
	if c.AtEnd != endsInRenewal && c.Draft != nil {
		notice, err := dated(tx, "contracts.renew.has_draft", c.Draft.Start)
		if err != nil {
			return nil, err
		}
		asked.About = append(asked.About, notice)
	}

	return asked, nil
}

func (c contract) renewedBy(sent sdk.Values) (term, error) {
	months, _ := strconv.Atoi(sent.Get("lasts")) // The Core checked it.
	t := c.renewed(months)
	t.ByHand, t.Percent, t.Source = true, sdk.ReadPercent(cmp.Or(sent.Get("percent"), "0")), sent.Get("source")
	t.Lines = rises(t.Lines, t.Percent, ofAgency)
	if t.End > sdk.AddMonths(c.Start, 12*sdk.MaxDealYears, 0) {
		return t, &sdk.FieldError{Field: "lasts", Key: "contracts.errors.too_long", Values: map[string]any{"years": sdk.MaxDealYears}}
	}

	return t, checkRise(t)
}

func renewLook(ctx context.Context, tx sdk.Tx, c contract, sent sdk.Values) (*sdk.Outlook, error) {
	if sent.Get("lasts") == "" {
		return &sdk.Outlook{Blocked: true}, nil
	}
	t, err := c.renewedBy(sent)
	if refused, ok := err.(*sdk.FieldError); ok { //nolint:errorlint // renewedBy returns it as it is.
		return &sdk.Outlook{Blocked: true, Notes: []sdk.Note{{Notice: sdk.Notice{Key: refused.Key, Values: refused.Values}, Tone: sdk.ToneWarning}}}, nil
	}
	period := sdk.PeriodCell(t.Start, t.End)
	seen := &sdk.Outlook{Shifts: []sdk.Shift{{Label: "contracts.renew.period", To: &period}, c.monthly(c.last(), t)}, Blocked: c.AtEnd != endsInRenewal && c.Draft != nil}
	if seen.Notes, err = c.warnings(ctx, tx, t); err != nil {
		return nil, err
	}
	if t.Percent < 0 {
		seen.Confirm = "contracts.adjust.lower"
	}

	return seen, nil
}

// renew makes the next period at once when the signed text allows it. Without that, both sides sign an addendum, and this only
// writes its draft.
func renew(ctx context.Context, tx sdk.Tx, c *contract, sent sdk.Values) (*sdk.Goes, error) {
	t, err := c.renewedBy(sent)
	if err != nil {
		return nil, err
	}
	if t.Percent < 0 && sent.Get(sdk.Confirmed) != "1" {
		return nil, &sdk.FieldError{Field: "percent", Key: "contracts.errors.lower"}
	}
	if err := c.found(ctx, tx, &t, sent.Get("found")); err != nil {
		return nil, err
	}
	if c.AtEnd != endsInRenewal {
		if c.Draft != nil {
			return nil, &sdk.FieldError{Field: "lasts", Key: "contracts.errors.has_draft"}
		}
		if t.Reason, err = tx.Text("contracts.renew.reason", nil); err != nil {
			return nil, err
		}
		if err := c.prepare(ctx, tx, &t); err != nil {
			return nil, err
		}
		tx.Say("contracts.renew.prepared", nil)

		return &sdk.Goes{Kind: kindAddendum, ID: t.ID}, nil
	}
	if err := c.add(ctx, tx, t); err != nil {
		return nil, err
	}
	until, err := tx.Date(t.End)
	if err != nil {
		return nil, err
	}
	tx.Say("contracts.contract.ask_renew_done", map[string]any{"date": until})

	return &sdk.Goes{ID: c.ID, Tab: tabTerm}, changes{{"renewed", "", t.End}}.log(ctx, tx, c.ID)
}

// noticeUntil is the last day to say that a contract does not go on, or empty without such a rule.
func (c contract) noticeUntil() string {
	if c.Notice == 0 || c.End == "" {
		return ""
	}

	return sdk.AddDays(c.End, -c.Notice)
}

func stopForm(ctx context.Context, tx sdk.Tx, c contract) (*sdk.AskForm, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	about, err := dated(tx, "contracts.stop.about", c.End)
	if err != nil {
		return nil, err
	}
	asked := &sdk.AskForm{About: []sdk.Notice{about}, Fields: []sdk.Field{
		{Name: "who", Kind: sdk.FieldSelect, Label: "contracts.stop.who", Required: true, Options: []sdk.Option{{Value: "client", Label: "contracts.stop.client"}, {Value: "agency", Label: "contracts.stop.agency"}}, Value: []string{"client"}},
		{Name: "note", Kind: sdk.FieldTextArea, Label: "contracts.stop.note", Hint: "contracts.stop.note_help", Max: maxNote, Value: []string{""}},
	}}
	if until := c.noticeUntil(); until != "" {
		key := "contracts.stop.notice"
		if until < today {
			key = "contracts.stop.notice_passed"
		}
		notice, err := dated(tx, key, until)
		if err != nil {
			return nil, err
		}
		asked.About = append(asked.About, notice)
	}

	return asked, nil
}

func stop(ctx context.Context, tx sdk.Tx, c *contract, sent sdk.Values) (*sdk.Goes, error) {
	c.Stops, c.StopsNote = sent.Get("who"), sent.Get("note")

	return nil, c.decided(ctx, tx, change{"stopped", "", c.End})
}

// decided keeps a decision that changes no amount, with its line in the history.
func (c *contract) decided(ctx context.Context, tx sdk.Tx, what change) error {
	if err := c.settle(ctx, tx); err != nil {
		return err
	}

	return changes{what}.log(ctx, tx, c.ID)
}

func resumeForm(ctx context.Context, tx sdk.Tx, c contract) (*sdk.AskForm, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	if !c.mayResume(today) {
		return nil, sdk.ErrNotFound
	}
	about, err := dated(tx, "contracts.stop.resume_"+c.AtEnd, c.End)

	return &sdk.AskForm{About: []sdk.Notice{about}, Fields: []sdk.Field{}}, err
}

func resumeRenewal(ctx context.Context, tx sdk.Tx, c *contract, _ sdk.Values) (*sdk.Goes, error) {
	c.Stops, c.StopsNote = "", ""

	return nil, c.decided(ctx, tx, change{action: "resumed"})
}

// The end of a contract.

var closings = []string{"term", "client", "agency", "both", "unpaid"}

func closeForm(ctx context.Context, tx sdk.Tx, c contract) (*sdk.AskForm, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	why, last := "client", max(sdk.AddDays(today, c.Notice), c.Start)
	if c.End != "" && last >= c.End || c.End != "" && c.End <= sdk.AddDays(today, soon) {
		why, last = "term", c.End
	}
	reasons := []sdk.Option{}
	for _, one := range closings {
		reasons = append(reasons, sdk.Option{Value: one, Label: "contracts.close.why_" + one})
	}

	return &sdk.AskForm{Fields: []sdk.Field{
		{Name: "asked_on", Kind: sdk.FieldDate, Label: "contracts.close.asked", Required: true, Value: []string{today}, Half: true},
		{Name: "last", Kind: sdk.FieldDate, Label: "contracts.close.last", Required: true, Value: []string{last}, Half: true},
		{Name: "why", Kind: sdk.FieldSelect, Label: "contracts.close.why", Required: true, Options: reasons, Value: []string{why}},
		{Name: "note", Kind: sdk.FieldTextArea, Label: "contracts.close.note", Hint: "contracts.close.note_help", Max: maxNote, Value: []string{""}},
		{Name: "penalty", Kind: sdk.FieldDecimal, Label: "contracts.close.penalty", Hint: "contracts.close.penalty_help", Decimals: sdk.CurrencyPlaces(c.Currency), Unit: c.Currency, Value: []string{""}},
	}}, nil
}

// closed is the contract with the end that somebody chose.
func (c contract) closed(today string, sent sdk.Values) (contract, error) {
	last := sent.Get("last")
	switch {
	case sent.Get("asked_on") > today:
		return c, &sdk.FieldError{Field: "asked_on", Key: "contracts.errors.not_yet"}
	case last < c.Start:
		return c, &sdk.FieldError{Field: "last", Key: "contracts.errors.end_before_start"}
	case c.End != "" && last > c.End:
		return c, &sdk.FieldError{Field: "last", Key: "contracts.errors.close_later"}
	}
	penalty, ok := minor(sent.Get("penalty"), sdk.CurrencyPlaces(c.Currency))
	if !ok {
		return c, &sdk.FieldError{Field: "penalty", Key: "core.deal.too_much", Values: map[string]any{"line": 0}}
	}
	c.EndedBefore, c.End, c.ClosedWhy, c.ClosedNote, c.AskedOn, c.Penalty = c.End, last, sent.Get("why"), sent.Get("note"), sent.Get("asked_on"), penalty

	return c, nil
}

// minor reads an amount such as 1500.50, which the Core has checked, in minor units.
func minor(text string, places int) (int64, bool) {
	whole, part, _ := strings.Cut(cmp.Or(text, "0"), ".")
	amount, err := strconv.ParseInt(whole+(part + strings.Repeat("0", places))[:places], 10, 64)

	return amount, err == nil && amount >= 0 && amount <= sdk.MaxDealAmount
}

func closeLook(ctx context.Context, tx sdk.Tx, c contract, sent sdk.Values) (*sdk.Outlook, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	if sent.Get("last") == "" || sent.Get("asked_on") == "" {
		return &sdk.Outlook{Blocked: true}, nil
	}
	now, err := c.closed(today, sent)
	if refused, ok := err.(*sdk.FieldError); ok { //nolint:errorlint // closed returns it as it is.
		return &sdk.Outlook{Blocked: true, Notes: []sdk.Note{{Notice: sdk.Notice{Key: refused.Key}, Tone: sdk.ToneWarning}}}, nil
	}
	seen, label := &sdk.Outlook{}, "contracts.close.gone"
	far := c.Deal
	if far.End == "" {
		far.End, label = sdk.AddDays(sdk.AddMonths(max(today, now.End), 12, 0), -1), "contracts.close.gone_year"
	}
	if all, left := far.Monthly(""), now.Monthly(""); len(all) > 0 {
		gone := sdk.NumberCell(int64(len(all) - len(left)))
		seen.Shifts = append(seen.Shifts, sdk.Shift{Label: label, To: &gone})
		if last := len(left) - 1; last >= 0 && left[last].Partial {
			amount := sdk.MoneyCell(left[last].Amount, c.Currency)
			seen.Shifts = append(seen.Shifts, sdk.Shift{Label: "contracts.close.last_charge", To: &amount})
		}
	}
	if now.Penalty > 0 {
		amount := sdk.MoneyCell(now.Penalty, c.Currency)
		seen.Shifts = append(seen.Shifts, sdk.Shift{Label: "contracts.close.penalty", To: &amount})
	}
	if until := sdk.AddDays(now.AskedOn, c.Notice); c.Notice > 0 && now.End < until && now.End != c.End {
		text, err := tx.Date(until)
		if err != nil {
			return nil, err
		}
		seen.Notes = append(seen.Notes, sdk.Note{Notice: sdk.Notice{Key: "contracts.close.notice", Values: map[string]any{"count": c.Notice, "date": text}}, Tone: sdk.ToneWarning})
	}
	var owed int64
	for _, one := range now.Once() {
		if one.Due > now.End {
			owed += one.Amount
		}
	}
	if owed > 0 {
		seen.Notes = append(seen.Notes, sdk.Note{Notice: sdk.Notice{Key: "contracts.close.owed", Values: map[string]any{"amount": tx.Amount(owed, c.Currency)}}, Tone: sdk.ToneWarning})
	}
	left, err := c.leftOpen(ctx, tx, today)
	seen.Notes = append(append(seen.Notes, left...), sdk.Note{Notice: sdk.Notice{Key: "contracts.close.rest"}})

	return seen, err
}

func closeContract(ctx context.Context, tx sdk.Tx, c *contract, sent sdk.Values) (*sdk.Goes, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	now, err := c.closed(today, sent)
	if err != nil {
		return nil, err
	}
	if now.End >= today {
		until, err := tx.Date(now.End)
		if err != nil {
			return nil, err
		}
		tx.Say("contracts.close.later", map[string]any{"date": until})
	}

	return &sdk.Goes{ID: c.ID, Tab: tabTerm}, now.decided(ctx, tx, change{"closed", "", now.End})
}

func reopenForm(_ context.Context, tx sdk.Tx, c contract) (*sdk.AskForm, error) {
	about := sdk.Notice{Key: "contracts.close.reopen_open"}
	if c.EndedBefore != "" {
		var err error
		if about, err = dated(tx, "contracts.close.reopen_until", c.EndedBefore); err != nil {
			return nil, err
		}
	}

	return &sdk.AskForm{About: []sdk.Notice{about}, Fields: []sdk.Field{}}, nil
}

func reopen(ctx context.Context, tx sdk.Tx, c *contract, _ sdk.Values) (*sdk.Goes, error) {
	c.End, c.EndedBefore, c.ClosedWhy, c.ClosedNote, c.AskedOn, c.Penalty = c.EndedBefore, "", "", "", "", 0

	return nil, c.decided(ctx, tx, change{action: "reopened"})
}

func undoForm(_ context.Context, _ sdk.Tx, c contract) (*sdk.AskForm, error) {
	return &sdk.AskForm{About: []sdk.Notice{{Key: "contracts.undo." + c.Terms[len(c.Terms)-1].Kind}}, Fields: []sdk.Field{}}, nil
}

func undo(ctx context.Context, tx sdk.Tx, c *contract, _ sdk.Values) (*sdk.Goes, error) {
	gone := c.Terms[len(c.Terms)-1]
	if _, err := tx.Exec(ctx, `DELETE FROM mod_contracts.terms WHERE id = $1`, gone.ID); err != nil {
		return nil, err
	}
	c.leave()

	return nil, c.decided(ctx, tx, change{action: "undone_" + gone.Kind})
}

// What it was worth on a day.

func worthForm(ctx context.Context, tx sdk.Tx, c contract) (*sdk.AskForm, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	day := max(today, c.Start)
	if c.End != "" {
		day = min(day, c.End)
	}

	return &sdk.AskForm{Fields: []sdk.Field{{Name: "on", Kind: sdk.FieldDate, Label: "contracts.ask.day", Required: true, Value: []string{day}}}}, nil
}

func worthLook(_ context.Context, tx sdk.Tx, c contract, sent sdk.Values) (*sdk.Outlook, error) {
	day := sent.Get("on")
	switch {
	case day == "":
		return &sdk.Outlook{Empty: "contracts.ask.choose_day"}, nil
	case day < c.Start:
		return &sdk.Outlook{Empty: "contracts.ask.before"}, nil
	case c.End != "" && day > c.End:
		return &sdk.Outlook{Empty: "contracts.ask.after"}, nil
	}
	of := term{Kind: "start"}
	for _, t := range c.Terms {
		if t.Start <= day {
			of = t
		}
	}
	now := c.On(day)
	month := sdk.MoneyCell(now.Sum(sdk.BillMonthly, sdk.MoneyAgency), c.Currency)
	seen := &sdk.Outlook{Shifts: []sdk.Shift{{Label: "contracts.sum.month", To: &month, Strong: true}}}
	for _, line := range standing(now.Lines) {
		shift, _ := shiftOf(nil, &line, c.Currency)
		seen.Shifts = append(seen.Shifts, shift)
	}
	name := of.name(tx)
	text, err := tx.Text(name.Label, name.Values)
	seen.Notes = []sdk.Note{{Notice: sdk.Notice{Key: "contracts.ask.said", Values: map[string]any{"name": text}}}}

	return seen, err
}
