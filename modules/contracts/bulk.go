package contracts

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// Changes to many contracts at once (EM-106). An adjustment applies only what each text already says, on the day that it says:
// whatever needs a decision about one contract is left for its page, and the person reads why.

func bulk() []sdk.Bulk {
	return []sdk.Bulk{
		{
			Name: "adjust", Label: "contracts.bulk.adjust", Title: "contracts.bulk.adjust_title", Help: "contracts.bulk.adjust_help", Button: "contracts.bulk.adjust_button",
			Icon: sdk.IconMoney, Permission: write, Fields: riseFields, Each: riseOne, Look: riseLook, Done: said("contracts.bulk.adjust_done"),
		},
		{
			Name: "owner", Label: "contracts.contract.owner", Title: "contracts.bulk.owner", Help: "contracts.bulk.organizes", Icon: sdk.IconPerson, Permission: write,
			Fields: func(ctx context.Context, tx sdk.Tx, _ []string) ([]sdk.Field, error) {
				people, err := ownerOptions(ctx, tx, lookup{}, "")

				return []sdk.Field{choice("owner", "contracts.bulk.new_owner", people)}, err
			},
			Each: arrange(func(c *contract, sent sdk.Values) { c.OwnerID = sent.Get("owner") }), Done: said("contracts.bulk.done"),
		},
		{
			Name: "type", Label: "contracts.contract.type", Title: "contracts.bulk.type", Help: "contracts.bulk.organizes", Icon: sdk.IconTag, Permission: write,
			Fields: func(ctx context.Context, tx sdk.Tx, _ []string) ([]sdk.Field, error) {
				types, err := typesOf(ctx, tx)
				if err != nil {
					return nil, err
				}

				return []sdk.Field{choice("type", "contracts.bulk.new_type", types.options("")[1:])}, nil
			},
			Each: arrange(func(c *contract, sent sdk.Values) { c.TypeID = sent.Get("type") }), Done: said("contracts.bulk.done"),
		},
		{
			Name: "delete", Label: "core.records.delete", Title: "contracts.bulk.delete", Help: "contracts.bulk.delete_help", Button: "core.bulk.delete",
			Icon: sdk.IconDelete, Permission: erase, Danger: true, Done: said("core.bulk.deleted"),
			Each: func(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) (string, error) {
				c, err := lock(ctx, tx, id)
				if err != nil {
					return "", err
				}
				if why := c.stays(); why != "" {
					return c.Title, &sdk.Refusal{Key: why}
				}
				_, _, err = remove(ctx, tx, id)

				return c.Title, err
			},
		},
	}
}

func said(key string) func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) {
	return func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) { return sdk.Notice{Key: key}, nil }
}

func choice(name, label string, options []sdk.Option) sdk.Field {
	return sdk.Field{
		Name: name, Kind: sdk.FieldSelect, Label: label, Required: true, Value: []string{""},
		Options: append([]sdk.Option{{Label: "core.bulk.choose"}}, options...),
	}
}

// arrange changes how the agency organizes a contract, also a signed one, and nothing of what both sides agreed.
func arrange(change func(*contract, sdk.Values)) func(context.Context, sdk.Tx, string, sdk.Values) (string, error) {
	return func(ctx context.Context, tx sdk.Tx, id string, sent sdk.Values) (string, error) {
		before, err := lock(ctx, tx, id)
		if err != nil {
			return "", err
		}
		after := before
		change(&after, sent)
		if len(changesOf(before, after)) == 0 {
			return before.Title, sdk.ErrUnchanged
		}
		_, err = saveSigned(ctx, tx, before, sdk.Values{"title": {after.Title}, "type": {after.TypeID}, "owner": {after.OwnerID}})

		return before.Title, err
	}
}

// riseDay is when the adjustment of a contract enters.
func (c contract) riseDay(today string) string {
	next := c.nextRise()
	if next == "" {
		return ""
	}
	if day := opening(c.openings(today), next); day >= next {
		return day
	}

	return ""
}

// noRise is why the adjustment of a contract cannot be one of many now, or nil.
func (c contract) noRise(tx sdk.Tx, today string) (*sdk.Refusal, error) {
	because := func(why string) (*sdk.Refusal, error) { return &sdk.Refusal{Key: "contracts.bulk." + why}, nil }
	last := c.last()
	switch situation := c.situation(today); {
	case situation == draft:
		return because("draft")
	case !c.counts():
		return because(c.State)
	case c.ClosedWhy != "":
		return because("closed")
	case situation == "over":
		return because("over")
	case last.Sum(sdk.BillMonthly, sdk.MoneyAgency) == 0:
		return because("nothing")
	case c.Adjust == "":
		return because("no_rule")
	case c.Draft != nil:
		return because("addendum")
	}
	day := c.riseDay(today)
	switch {
	case day == "":
		return because("no_period")
	case day > sdk.AddDays(today, soon):
		later, err := dated(tx, "contracts.bulk.later", day)

		return (*sdk.Refusal)(&later), err
	case tx.EarlyAdjustment(c.lastRise(), day) != "":
		return because("early")
	}

	return nil, nil //nolint:nilnil // There is no reason against it.
}

// indexField names the field of an index after its name, and never after its place: another contract may enter the list
// between the check and the change.
func indexField(name string) string {
	return fmt.Sprintf("percent_%x", strings.ToLower(strings.Join(strings.Fields(name), " ")))
}

// pricedOf reads some contracts with their values, for who sees them.
func pricedOf(ctx context.Context, tx sdk.Tx, ids []string) (all []contract, today string, err error) {
	if today, err = tx.Today(ctx); err != nil {
		return nil, "", err
	}
	if all, err = some(ctx, tx, ids); err != nil {
		return nil, "", err
	}

	return all, today, load(ctx, tx, all, true)
}

func riseFields(ctx context.Context, tx sdk.Tx, ids []string) ([]sdk.Field, error) {
	all, today, err := pricedOf(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	names, count := map[string]string{}, map[string]int{}
	searched, spans := map[string]bool{}, []sdk.IndexSpan{}
	for _, c := range all {
		why, err := c.noRise(tx, today)
		if err != nil {
			return nil, err
		}
		if why == nil && c.Adjust == "index" {
			field := indexField(c.AdjustName)
			names[field] = cmp.Or(names[field], c.AdjustName)
			count[field]++
			span, _, err := c.span(ctx, tx)
			if err != nil {
				return nil, err
			}
			if span != nil {
				searched[field] = true
				spans = append(spans, *span)
			}
		}
	}
	fields := []sdk.Field{}
	for field, name := range names {
		text, err := tx.Text("contracts.bulk.percent", map[string]any{"name": name, "count": count[field]})
		if err != nil {
			return nil, err
		}
		hint := "contracts.bulk.percent_help"
		if searched[field] {
			hint = "contracts.bulk.percent_over"
		}
		fields = append(fields, sdk.Field{Name: field, Kind: sdk.FieldDecimal, Text: text, Hint: hint, Decimals: 2, Value: []string{""}, Half: true})
	}
	slices.SortFunc(fields, func(a, b sdk.Field) int { return strings.Compare(a.Text, b.Text) })
	if len(spans) > 0 {
		fields = append([]sdk.Field{{Name: "found", Kind: sdk.FieldIndex, Spans: spans, Value: []string{""}}}, fields...)
	}
	if len(fields) > 0 {
		fields = append(fields, sdk.Field{Name: "source", Kind: sdk.FieldText, Label: "contracts.adjust.source", Max: maxTitle, Value: []string{""}})
	}

	return fields, nil
}

// raised is a contract after the adjustment that its text says.
func (c contract) raised(ctx context.Context, tx sdk.Tx, today string, sent sdk.Values) (term, error) {
	why, err := c.noRise(tx, today)
	if err != nil {
		return term{}, err
	}
	if why != nil {
		return term{}, why
	}
	percent, source, months := c.AdjustRate, "", []sdk.IndexMonth(nil)
	if c.Adjust == "index" {
		// What somebody typed counts for every contract with the index, also after a search.
		percent, source = sdk.ReadPercent(sent.Get(indexField(c.AdjustName))), cmp.Or(sent.Get("source"), c.AdjustName)
		if sent.Get(indexField(c.AdjustName)) == "" && sent.Get("found") != "" {
			run, err := c.ownRun(ctx, tx)
			if err != nil {
				return term{}, err
			}
			if run != nil {
				percent, source, months = run.Percent, run.Source, run.Months
			}
		}
	}
	switch {
	case percent == 0 && months != nil:
		return term{}, &sdk.Refusal{Key: "contracts.bulk.flat"}
	case percent < 0 && months != nil:
		return term{}, &sdk.Refusal{Key: "contracts.bulk.fell", Values: map[string]any{"percent": tx.Percent(percent)}}
	case percent == 0:
		return term{}, &sdk.Refusal{Key: "contracts.bulk.no_percent"}
	case percent < 0:
		return term{}, &sdk.Refusal{Key: "contracts.bulk.negative"}
	}
	t := term{Kind: termAdjust, ByHand: true, Deal: c.last(), Percent: percent, Source: source, Index: months}
	t.Start, t.End, t.Parts, t.Split, t.First, t.Later = c.riseDay(today), c.End, nil, 1, "", nil
	t.Lines = rises(standing(t.Lines), percent, ofAgency)

	return t, checkRise(t)
}

func riseOne(ctx context.Context, tx sdk.Tx, id string, sent sdk.Values) (string, error) {
	c, err := lock(ctx, tx, id)
	if err != nil {
		return "", err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return c.Title, err
	}
	t, err := c.raised(ctx, tx, today, sent)
	if err != nil {
		return c.Title, err
	}

	return c.Title, c.rise(ctx, tx, today, t)
}

func riseLook(ctx context.Context, tx sdk.Tx, ids []string, sent sdk.Values) (*sdk.Outlook, error) {
	all, today, err := pricedOf(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	l, err := lookUp(ctx, tx, all...)
	if err != nil {
		return nil, err
	}
	seen, past := &sdk.Outlook{}, 0
	for _, c := range all {
		t, err := c.raised(ctx, tx, today, sent)
		if err != nil {
			return nil, err // Those that refuse are not here.
		}
		day, err := tx.Date(t.Start)
		if err != nil {
			return nil, err
		}
		about, err := tx.Text("contracts.bulk.rise_"+c.Adjust, map[string]any{
			"client": l.clients[c.ClientID].Name, "date": day, "percent": tx.Percent(t.Percent), "name": c.AdjustName,
		})
		if err != nil {
			return nil, err
		}
		if t.Start < today {
			past++
		}
		shift := c.monthly(c.last(), t)
		shift.Label, shift.Text, shift.About, shift.Strong = "", c.Title, about, false
		seen.Shifts = append(seen.Shifts, shift)
	}
	if past > 0 {
		seen.Notes = append(seen.Notes, sdk.Note{Notice: sdk.Notice{Key: "contracts.bulk.past", Values: map[string]any{"count": past}}, Tone: sdk.ToneWarning})
	}

	return seen, nil
}
