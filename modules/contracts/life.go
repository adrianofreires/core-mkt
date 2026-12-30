package contracts

import (
	"context"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// name says what a change is. A percentage is only there for who sees the values.
func (t term) name(tx sdk.Tx) sdk.Cell {
	switch t.Kind {
	case termAdjust:
		if t.Percent != 0 {
			return sdk.Cell{Kind: "text", Label: "contracts.term.adjust_by", Values: map[string]any{"percent": tx.Percent(t.Percent)}}
		}
	case termAddendum:
		return sdk.Cell{Kind: "text", Label: "contracts.addendum.name", Values: map[string]any{"number": t.Number}}
	}

	return sdk.LabelCell("contracts.term." + t.Kind)
}

// period is a change with the last day on which it was what counted, or empty while it goes on.
type period struct {
	term
	until string
}

// periods are the first text of a contract and each change to it.
func (c contract) periods() []period {
	all := []period{{term: term{Kind: "start", Deal: c.Deal}}}
	for _, t := range c.Terms {
		all = append(all, period{term: t})
	}
	for i := range all {
		if all[i].until = c.End; i+1 < len(all) {
			all[i].until = sdk.AddDays(all[i+1].Start, -1)
		}
	}

	return all
}

// turns are what a person may start now.
func (c contract) turns() (all []sdk.Turn) {
	if c.maySign() {
		return []sdk.Turn{
			{Kind: kind, ID: c.ID, Tab: tabSigning, Label: "contracts.signing.turn", About: "contracts.signing.turn_about"},
			{Ask: "sign", Label: "contracts.contract.ask_sign", About: "contracts.sign.turn"},
		}
	}
	if !c.inForce() {
		return nil
	}
	if c.mayAddenda() {
		all = append(all, sdk.Turn{Label: "contracts.addendum.turn", About: "contracts.addendum.turn_about", Kind: kindAddendum, With: map[string]string{kind: c.ID}})
	} else {
		all = append(all, sdk.Turn{Label: "contracts.addendum.open", About: "contracts.addendum.open_about", Kind: kindAddendum, ID: c.Draft.ID})
	}
	if c.mayAdjust() {
		all = append(all, sdk.Turn{Ask: "adjust", Label: "contracts.contract.ask_adjust", About: "contracts.adjust.turn"})
	}
	if c.mayRenew() {
		all = append(all, sdk.Turn{Ask: "renew", Label: "contracts.contract.ask_renew", About: "contracts.renew.turn_" + c.AtEnd})
	}

	return append(all, sdk.Turn{Ask: "close", Label: "contracts.contract.ask_close", About: "contracts.close.turn"})
}

// banners are what waits for somebody. Only who sees the values gets them.
func (l lookup) banners(ctx context.Context, tx sdk.Tx, c contract) (all []sdk.Banner, err error) {
	if !c.counts() {
		return nil, nil
	}
	say := func(key, day string, tone sdk.Tone, turns ...sdk.Turn) {
		if err != nil {
			return
		}
		var notice sdk.Notice
		notice, err = dated(tx, key, day)
		if !tx.Can(write) {
			turns = nil
		}
		all = append(all, sdk.Banner{Note: sdk.Note{Notice: notice, Tone: tone}, Turns: turns})
	}
	turn := func(ask string) sdk.Turn { return sdk.Turn{Ask: ask, Label: "contracts.contract.ask_" + ask} }
	if c.inForce() {
		l.about(c, say, turn)
	}
	if err != nil {
		return nil, err
	}
	signed := 1
	for _, t := range c.Terms {
		if t.Kind == termAddendum {
			signed++
		}
	}
	has, err := tx.CountFiles(ctx, kind, "application/pdf", c.ID)
	if err == nil && has[c.ID] < signed {
		all = append(all, sdk.Banner{Note: sdk.Note{Notice: sdk.Notice{Key: "contracts.sign.no_pdf", Values: map[string]any{"count": signed - has[c.ID]}}}})
	}

	return all, err
}

// about says what comes next for a contract in force.
func (l lookup) about(c contract, say func(key, day string, tone sdk.Tone, turns ...sdk.Turn), turn func(string) sdk.Turn) {
	near := func(day string, days int) bool { return day != "" && day <= sdk.AddDays(l.today, days) }
	switch {
	case c.Stops != "" && c.End < l.today:
		say("contracts.banner.over", c.End, sdk.ToneWarning, turn("close"))
	case c.Stops != "":
		say("contracts.banner.stops", c.End, sdk.ToneNeutral, turn("resume"))
	case c.End == "" || !near(c.End, sooner):
	case c.AtEnd == endsWithWarning && c.End < l.today:
		say("contracts.banner.over", c.End, sdk.ToneWarning, turn("renew"), turn("close"))
	case c.AtEnd == endsWithWarning && near(c.End, soon):
		say("contracts.banner.ends", c.End, sdk.ToneWarning, turn("renew"), turn("close"))
	case c.AtEnd == endsInRenewal && c.End >= l.today:
		say("contracts.banner.renews", sdk.AddDays(c.End, 1), sdk.ToneNeutral, turn("stop"))
		if until := c.noticeUntil(); until >= l.today {
			say("contracts.banner.notice", until, sdk.ToneNeutral)
		}
	case c.AtEnd == endsOpen && c.End >= l.today:
		say("contracts.banner.goes_on", c.End, sdk.ToneNeutral, turn("stop"))
	}
	if rise := c.nextRise(); near(rise, soon) {
		// One that falls after the last day enters with the renewal.
		ask := "adjust"
		if c.End != "" && rise > c.End && c.mayRenew() {
			ask = "renew"
		}
		say("contracts.banner.adjust", rise, sdk.ToneNeutral, turn(ask), turn("skip"))
	}
	if c.Draft != nil {
		key, tab := "contracts.banner.draft", ""
		if c.Draft.State != draft {
			key, tab = "contracts.banner."+c.Draft.State, tabSigning
		}
		say(key, c.Draft.Start, sdk.ToneNeutral, sdk.Turn{Label: "contracts.addendum.open", Kind: kindAddendum, ID: c.Draft.ID, Tab: tab})
	}
}

// life has what the contract said in each period, and its signatures.
func (l lookup) life(ctx context.Context, tx sdk.Tx, c contract) ([]sdk.Panel, error) {
	panel := sdk.Panel{Kind: sdk.PanelTable, Label: "contracts.term.title", Table: &sdk.Grid{Columns: []sdk.Column{{Label: "contracts.term.change"}, {Label: "contracts.term.period"}}, Rows: []sdk.GridLine{}}}
	if l.sees {
		panel.Table.Columns = append(panel.Table.Columns, sdk.Column{Label: "contracts.sum.month"})
	}
	if c.ClosedWhy != "" {
		row := sdk.GridLine{Cells: []sdk.Cell{sdk.LabelCell("contracts.term.closed"), sdk.DateCell(c.End)}}
		if l.sees {
			row.Cells = append(row.Cells, sdk.TextCell(""))
			row.Details = []sdk.Fact{{Label: "contracts.close.why", Cell: sdk.LabelCell("contracts.close.why_" + c.ClosedWhy)}, {Label: "contracts.close.asked", Cell: sdk.DateCell(c.AskedOn)}}
			if c.ClosedNote != "" {
				row.Details = append(row.Details, sdk.Fact{Label: "contracts.close.note", Cell: sdk.TextCell(c.ClosedNote)})
			}
			if c.Penalty > 0 {
				row.Details = append(row.Details, sdk.Fact{Label: "contracts.close.penalty", Cell: sdk.MoneyCell(c.Penalty, c.Currency)})
			}
		}
		panel.Table.Rows = append(panel.Table.Rows, row)
	}
	all := c.periods()
	for i, one := range slices.Backward(all) {
		name := one.name(tx)
		switch {
		case one.Start > l.today:
			name.Mark = &sdk.Mark{Label: "contracts.term.later"}
		case one.until == "" || one.until >= l.today:
			name.Mark = &sdk.Mark{Label: "contracts.term.now"}
		}
		when := sdk.PeriodCell(one.Start, one.until)
		if one.until != "" && one.until < one.Start { // Another change began on the same day.
			when, name.Mark = sdk.DateCell(one.Start), &sdk.Mark{Label: "contracts.term.replaced"}
		}
		row := sdk.GridLine{Cells: []sdk.Cell{name, when}}
		if l.sees {
			month := sdk.NoValue("contracts.contract.no_value")
			if sum := one.Sum(sdk.BillMonthly, sdk.MoneyAgency); sum > 0 {
				month = sdk.MoneyCell(sum, c.Currency)
			}
			row.Cells = append(row.Cells, month)
			for _, fact := range []struct{ label, text string }{{"contracts.adjust.source", one.Source}, {"contracts.adjust.months", one.months(tx)}, {"contracts.addendum.reason", one.Reason}} {
				if fact.text != "" {
					row.Details = append(row.Details, sdk.Fact{Label: fact.label, Cell: sdk.TextCell(fact.text)})
				}
			}
			if i > 0 {
				row.Shifts = shifts(standing(all[i-1].Lines), one.Lines, c.Currency)
			}
		}
		panel.Table.Rows = append(panel.Table.Rows, row)
	}
	if !l.sees {
		return []sdk.Panel{panel}, nil
	}
	if c.Stops != "" && c.StopsNote != "" {
		panel.Table.Foot = append(panel.Table.Foot, sdk.Fact{Label: "contracts.stop.note", Cell: sdk.TextCell(c.StopsNote)})
	}
	if tx.Can(write) {
		if c.mayUndo() {
			panel.Turns = append(panel.Turns, sdk.Turn{Ask: "undo", Label: "contracts.undo.turn_" + c.Terms[len(c.Terms)-1].Kind})
		}
		if c.mayReopen() {
			panel.Turns = append(panel.Turns, sdk.Turn{Ask: "reopen", Label: "contracts.contract.ask_reopen"})
		}
	}
	panels := []sdk.Panel{}
	if c.counts() {
		panels = append(panels, sdk.Panel{Kind: sdk.PanelAsk, Label: "contracts.contract.ask_worth", Add: "worth"})
	}

	panels = append(panels, panel)
	if len(c.Skips) > 0 {
		passed, err := skipsPanel(ctx, tx, c)
		if err != nil {
			return nil, err
		}
		panels = append(panels, passed)
	}

	return panels, nil
}

// told has the signatures that the Core knows nothing about, and those of the addenda.
func (l lookup) told(ctx context.Context, tx sdk.Tx, c contract) ([]sdk.Panel, error) {
	if !l.sees {
		return nil, nil
	}
	all, err := signaturesOf(ctx, tx, c.ID)
	if err != nil {
		return nil, err
	}
	if all = slices.DeleteFunc(all, func(s signature) bool { return s.signing > 0 && s.term == "" }); len(all) == 0 {
		return nil, nil
	}
	panel, err := signaturesPanel(tx, c, all)
	if tx.Can(write) && c.mayVoid() {
		panel.Turns = []sdk.Turn{{Ask: "void", Label: "contracts.contract.ask_void"}}
	}

	return []sdk.Panel{panel}, err
}

// signaturesPanel lists them, also those that were a mistake.
func signaturesPanel(tx sdk.Tx, c contract, all []signature) (sdk.Panel, error) {
	panel := sdk.Panel{Kind: sdk.PanelTable, Label: "contracts.sign.title", Empty: "contracts.sign.none", Hint: "contracts.sign.told", Table: &sdk.Grid{
		Columns: []sdk.Column{{Label: "contracts.sign.of"}, {Label: "contracts.sign.place"}, {Label: "contracts.sign.on"}}, Rows: []sdk.GridLine{},
	}}
	for _, one := range all {
		of := sdk.LabelCell("contracts.contract.one")
		if t := c.addendum(one.term); one.term != "" && t != nil {
			of = t.name(tx)
		}
		row := sdk.GridLine{Cells: []sdk.Cell{of, sdk.LabelCell(tx.SignPlace(one.place)), sdk.DateCell(one.on)}}
		row.Details = []sdk.Fact{{Label: "contracts.sign.who", Cell: sdk.TextCell(strings.Join(one.names, "\n"))}}
		if one.why != "" {
			row.Cells[0].Mark = &sdk.Mark{Label: "contracts.void.mark"}
			row.Details = append(row.Details, sdk.Fact{Label: "contracts.void.why", Cell: sdk.TextCell(one.why)})
		}
		panel.Table.Rows = append(panel.Table.Rows, row)
	}

	return panel, nil
}
