package contracts

import (
	"context"

	"github.com/adrianofreires/core-mkt/sdk"
)

// An adjustment that the contract allows, and that the agency lets pass (EM-106). It changes no amount: the reminder goes to
// the next period, and the contract keeps who decided and why. What was left behind is never added to the next one.

const maxSkipNote = 500

// skipReasons are why somebody lets one pass. The last one needs words.
var skipReasons = []string{"client", "keep", "index", "other"}

type skip struct{ ID, Day, Why, Note, AuthorID, At string }

// loadSkips says to who does not see the values that one passed, and not why.
func loadSkips(ctx context.Context, tx sdk.Tx, at map[string]*contract, ids []string, full bool) error {
	type row struct {
		of string
		skip
	}
	rows, err := tx.Query(ctx, `
		SELECT contract_id::text, id::text, day::text, why, note, author_id::text, to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		FROM mod_contracts.skips WHERE contract_id = ANY($1::uuid[]) AND $2 ORDER BY contract_id, day`, ids, full)
	found, err := sdk.Collect(rows, err, func(s sdk.Scanner, r *row) error {
		return s.Scan(&r.of, &r.ID, &r.Day, &r.Why, &r.Note, &r.AuthorID, &r.At)
	})
	for _, one := range found {
		at[one.of].Skips = append(at[one.of].Skips, one.skip)
	}

	return err
}

// riseBase is the day from which the next adjustment counts: the last one, or the last one that the agency let pass.
func (c contract) riseBase() string {
	day := c.lastRise()
	if len(c.Skips) > 0 {
		day = max(day, c.Skips[len(c.Skips)-1].Day)
	}

	return day
}

func (c contract) maySkip() bool { return c.nextRise() != "" }

// mayUnskip is only for the last one, while no adjustment came after it.
func (c contract) mayUnskip() bool {
	return c.inForce() && len(c.Skips) > 0 && c.Skips[len(c.Skips)-1].Day > c.lastRise()
}

func skipForm(_ context.Context, tx sdk.Tx, c contract) (*sdk.AskForm, error) {
	day := c.nextRise()
	stays, err := dated(tx, "contracts.skip.stays", day)
	if err != nil {
		return nil, err
	}
	stays.Values["amount"] = tx.Amount(c.on(day).Sum(sdk.BillMonthly, sdk.MoneyAgency), c.Currency)
	asked := &sdk.AskForm{About: []sdk.Notice{stays}}
	if c.Adjust == "fixed" {
		lines := standing(c.last().Lines)
		var more int64
		for i, line := range rises(lines, c.AdjustRate, ofAgency) {
			more += line.Amount() - lines[i].Amount()
		}
		if more > 0 {
			asked.About = append(asked.About, sdk.Notice{Key: "contracts.skip.gives_up", Values: map[string]any{
				"percent": tx.Percent(c.AdjustRate), "amount": tx.Amount(more, c.Currency), "count": c.AdjustMonths, "total": tx.Amount(more*int64(c.AdjustMonths), c.Currency),
			}})
		}
	}
	after := c
	after.Skips = append(after.Skips, skip{Day: day})
	next := sdk.Notice{Key: "contracts.skip.no_next"}
	if day := after.nextRise(); day != "" {
		if next, err = dated(tx, "contracts.skip.next", day); err != nil {
			return nil, err
		}
	}
	asked.About = append(asked.About, next, sdk.Notice{Key: "contracts.skip.only"})
	why := []sdk.Option{{Label: "contracts.skip.choose"}}
	for _, one := range skipReasons {
		why = append(why, sdk.Option{Value: one, Label: "contracts.skip.why_" + one})
	}
	last := len(skipReasons) - 1
	asked.Fields = []sdk.Field{
		{Name: "why", Kind: sdk.FieldSelect, Label: "contracts.skip.why", Required: true, Options: why, Value: []string{""}},
		{Name: "note", Kind: sdk.FieldTextArea, Label: "contracts.skip.note", Hint: "contracts.skip.note_help", Max: maxSkipNote, Value: []string{""}, When: "why", Is: skipReasons[:last]},
		{Name: "reason", Kind: sdk.FieldTextArea, Label: "contracts.skip.note", Hint: "contracts.skip.note_help", Required: true, Max: maxSkipNote, Value: []string{""}, When: "why", Is: skipReasons[last:]},
	}

	return asked, nil
}

func skipRise(ctx context.Context, tx sdk.Tx, c *contract, sent sdk.Values) (*sdk.Goes, error) {
	who := tx.Person()
	one := skip{ID: sdk.NewID(), Day: c.nextRise(), Why: sent.Get("why"), Note: sent.Get("note") + sent.Get("reason")}
	if _, err := tx.Exec(ctx, `INSERT INTO mod_contracts.skips (id, tenant_id, contract_id, day, why, note, author_id) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		one.ID, who.TenantID, c.ID, one.Day, one.Why, one.Note, who.MembershipID); err != nil {
		return nil, err
	}
	c.Skips = append(c.Skips, one)
	if day := c.nextRise(); day != "" {
		next, err := tx.Date(day)
		if err != nil {
			return nil, err
		}
		tx.Say("contracts.skip.done_until", map[string]any{"date": next})
	}

	return &sdk.Goes{ID: c.ID, Tab: tabTerm}, c.decided(ctx, tx, change{"skipped", "", one.Day})
}

func unskipForm(_ context.Context, tx sdk.Tx, c contract) (*sdk.AskForm, error) {
	about, err := dated(tx, "contracts.skip.undo_about", c.Skips[len(c.Skips)-1].Day)

	return &sdk.AskForm{About: []sdk.Notice{about}, Fields: []sdk.Field{}}, err
}

func unskip(ctx context.Context, tx sdk.Tx, c *contract, _ sdk.Values) (*sdk.Goes, error) {
	gone := c.Skips[len(c.Skips)-1]
	if _, err := tx.Exec(ctx, `DELETE FROM mod_contracts.skips WHERE id = $1`, gone.ID); err != nil {
		return nil, err
	}
	c.Skips = c.Skips[:len(c.Skips)-1]

	return nil, c.decided(ctx, tx, change{"unskipped", "", gone.Day})
}

// skipsPanel lists the adjustments that the agency let pass, for who sees the values.
func skipsPanel(ctx context.Context, tx sdk.Tx, c contract) (panel sdk.Panel, err error) {
	ids := []string{}
	for _, one := range c.Skips {
		ids = append(ids, one.AuthorID)
	}
	people, err := tx.People(ctx, ids...)
	panel = sdk.Panel{Kind: sdk.PanelTable, Label: "contracts.skip.title", Hint: "contracts.skip.hint", Table: &sdk.Grid{
		Columns: []sdk.Column{{Label: "contracts.skip.day"}, {Label: "contracts.skip.why"}, {Label: "contracts.skip.who"}}, Rows: []sdk.GridLine{},
	}}
	for i := len(c.Skips) - 1; i >= 0; i-- {
		one := c.Skips[i]
		row := sdk.GridLine{Cells: []sdk.Cell{sdk.DateCell(one.Day), sdk.LabelCell("contracts.skip.why_" + one.Why), sdk.PersonCell(people[one.AuthorID])}}
		if one.Note != "" {
			row.Details = []sdk.Fact{{Label: "contracts.skip.note", Cell: sdk.TextCell(one.Note)}}
		}
		panel.Table.Rows = append(panel.Table.Rows, row)
	}
	if tx.Can(write) && c.mayUnskip() {
		panel.Turns = []sdk.Turn{{Ask: "unskip", Label: "contracts.contract.ask_unskip"}}
	}

	return panel, err
}
