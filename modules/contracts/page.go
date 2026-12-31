package contracts

import (
	"context"
	"slices"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	tabCharges = "charges"
	tabTerm    = "term"
	tabHistory = "activity"
)

func show(ctx context.Context, tx sdk.Tx, id, tab string) (*sdk.Record, error) {
	c, err := find(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	l, err := lookUp(ctx, tx, c)
	if err != nil {
		return nil, err
	}
	record := &sdk.Record{Title: c.Title, Code: c.Code, Tabs: []sdk.Tab{{Name: "overview", Label: "contracts.tabs.overview"}}, Facts: l.facts(c), Panels: []sdk.Panel{}}
	if l.sees {
		if tx.Can(configure) {
			record.Keeping = &sdk.Keeping{About: sdk.Notice{Key: "contracts.template.keep_about"}}
		}
		record.Tabs = append(record.Tabs, sdk.Tab{Name: tabText, Label: "contracts.tabs.text"}, sdk.Tab{Name: tabTerm, Label: "contracts.tabs.term"}, sdk.Tab{Name: tabCharges, Label: "contracts.tabs.charges"}, sdk.Tab{Name: "files", Label: "contracts.tabs.files"})
	} else {
		record.Note, record.Withheld = "contracts.contract.hidden_values", []string{"charges", "changes"}
		if c.counts() {
			record.Tabs = append(record.Tabs, sdk.Tab{Name: tabTerm, Label: "contracts.tabs.term"})
		}
	}
	if hasWorks(tx) {
		record.Tabs = append(record.Tabs, sdk.Tab{Name: tabWorks, Label: "contracts.tabs.projects"})
	}
	if hasTasks(tx) {
		record.Tabs = append(record.Tabs, sdk.Tab{Name: tabTasks, Label: "contracts.tabs.tasks"})
	}
	record.Tabs = append(record.Tabs, sdk.Tab{Name: tabChecklist, Label: "contracts.tabs.checklist"}, sdk.Tab{Name: "comments", Label: "contracts.tabs.comments"}, sdk.Tab{Name: tabNotes, Label: "contracts.tabs.notes"}, sdk.Tab{Name: tabHistory, Label: "contracts.tabs.activity"})
	if l.sees && tx.Can(write) {
		record.Turns = c.turns()
	}
	if l.sees {
		if record.Banners, err = l.banners(ctx, tx, c); err != nil {
			return nil, err
		}
	}
	record.Stays = c.stays() != ""
	if c.Kept {
		may, err := tx.MayRelease(ctx, c.ended(l.today))
		if err != nil {
			return nil, err
		}
		record.Stays = !may
	}
	for i := range record.Tabs {
		if record.Tabs[i].Count, err = countOf(ctx, tx, c, record.Tabs[i].Name); err != nil {
			return nil, err
		}
	}
	record.Tab = "overview"
	if slices.ContainsFunc(record.Tabs, func(t sdk.Tab) bool { return t.Name == tab }) {
		record.Tab = tab
	}

	switch record.Tab {
	case "overview":
		now := c.on(l.today)
		record.Panels = append(record.Panels, l.services(now))
		if all := sdk.PiecesOf(standing(now.Lines)); len(all) > 0 {
			record.Panels = append(record.Panels, l.pieces(all))
		}
	case tabTerm:
		panels, err := l.life(ctx, tx, c)
		if err != nil {
			return nil, err
		}
		record.Panels = append(record.Panels, panels...)
	case tabText:
		panels, err := l.told(ctx, tx, c)
		if err != nil {
			return nil, err
		}
		record.Panels = append(record.Panels, panels...)
	case tabWorks:
		panels, err := l.deliveries(ctx, tx, c)
		if err != nil {
			return nil, err
		}
		record.Panels = append(record.Panels, panels...)
	case tabCharges:
		panel, err := charges(ctx, tx, c)
		if err != nil {
			return nil, err
		}
		record.Panels = append(record.Panels, panel, l.late(c))
	case tabTasks:
		panel, err := l.tasks(ctx, tx, c)
		if err != nil {
			return nil, err
		}
		record.Panels = append(record.Panels, panel)
	case tabChecklist:
		panel, err := checklistsOf(ctx, tx, c)
		if err != nil {
			return nil, err
		}
		record.Panels = append(record.Panels, panel)
	case tabNotes:
		panel, err := notesOf(ctx, tx, c)
		if err != nil {
			return nil, err
		}
		record.Panels = append(record.Panels, panel)
	case tabHistory:
		panel, err := history(ctx, tx, c)
		if err != nil {
			return nil, err
		}
		record.Panels = append(record.Panels, panel)
	}

	return record, nil
}

func (l lookup) facts(c contract) []sdk.Fact {
	facts := []sdk.Fact{{Label: "contracts.contract.situation", Cell: sdk.LabelCell("contracts.situation." + c.situation(l.today))}}
	if c.State != draft {
		facts = append(facts, sdk.Fact{Label: "contracts.contract.signature", Cell: signatureCell(c.State, c.Round)})
	}
	if c.counts() {
		facts = append(facts, sdk.Fact{Label: "contracts.sign.on", Cell: sdk.DateCell(c.SignedOn)})
	}
	if l.sees {
		if worth := c.worth(l.today); len(worth) > 0 {
			facts = append(facts, sdk.Fact{Label: "contracts.contract.value", Cell: sdk.WorthCell(worth)})
		}
		if total, ends := c.Total(); ends && total > 0 {
			facts = append(facts, sdk.Fact{Label: "contracts.contract.total", Cell: sdk.MoneyCell(total, c.Currency)})
		}
	}
	facts = append(facts, sdk.Fact{Label: "contracts.contract.client", Cell: sdk.ClientCell(l.clients[c.ClientID])})
	if c.PayerID != "" {
		facts = append(facts, sdk.Fact{Label: "contracts.contract.payer", Cell: sdk.ClientCell(l.clients[c.PayerID])})
	}
	if name := l.company(c.CompanyID); name != "" && len(l.companies) > 1 {
		facts = append(facts, sdk.Fact{Label: "contracts.contract.company", Cell: sdk.TextCell(name)})
	}
	facts = append(facts,
		sdk.Fact{Label: "contracts.contract.type", Cell: l.types.cell(c.TypeID)},
		sdk.Fact{Label: "contracts.contract.term", Cell: sdk.PeriodCell(c.Start, c.End)},
	)
	if l.sees && c.AdjustOn != "" {
		facts = append(facts, sdk.Fact{Label: "contracts.contract.adjust_on", Cell: sdk.DateCell(c.AdjustOn)})
	}
	if c.End != "" && c.Stops == "" && c.ClosedWhy == "" {
		facts = append(facts, sdk.Fact{Label: "contracts.contract.at_end", Cell: sdk.LabelCell("contracts.at_end." + c.AtEnd)})
	}

	return append(facts, sdk.Fact{Label: "contracts.contract.owner", Cell: sdk.PersonCell(l.people[c.OwnerID])})
}

// billed says how a line is charged. Without the values, a commission loses its percentage.
func (l lookup) billed(line sdk.DealLine) sdk.Cell {
	if line.Money == sdk.MoneyOthers {
		return sdk.LabelCell("contracts.bill.others_" + line.Bill)
	}

	return sdk.LabelCell("contracts.bill." + line.Bill)
}

func (l lookup) services(c contract) sdk.Panel {
	grid := &sdk.Grid{Columns: []sdk.Column{{Label: "contracts.contract.service"}, {Label: "contracts.contract.billing"}, {Label: "contracts.contract.quantity", Wide: true}}, Rows: []sdk.GridLine{}}
	if l.sees {
		grid.Columns = append(grid.Columns, sdk.Column{Label: "contracts.contract.amount"})
	}
	for _, line := range c.Lines {
		quantity := sdk.NumberCell(line.Quantity)
		if line.Bill == sdk.BillShare {
			quantity = sdk.TextCell("")
		}
		row := sdk.GridLine{Cells: []sdk.Cell{sdk.TextCell(line.Name), l.billed(line), quantity}}
		if l.sees {
			amount := sdk.MoneyCell(line.Amount(), c.Currency)
			if line.Bill == sdk.BillShare {
				amount = sdk.Cell{Kind: "decimal", Text: sdk.PercentText(line.Percent), Label: "contracts.worth.percent"}
			} else if line.Amount() == 0 {
				amount = sdk.NoValue("contracts.contract.no_value")
			}
			row.Cells = append(row.Cells, amount)
		}
		detail := func(label string, cell sdk.Cell) {
			row.Details = append(row.Details, sdk.Fact{Label: "contracts.scope." + label, Cell: cell})
		}
		row.Details = scopeOf(line, l.channels)
		if line.Base != "" {
			detail("base", sdk.TextCell(line.Base))
		}
		if l.sees && line.Quantity > 1 {
			detail("price", sdk.MoneyCell(line.Price, c.Currency))
		}
		if line.Least > 0 {
			detail("least", sdk.MoneyCell(line.Least, c.Currency))
		}
		grid.Rows = append(grid.Rows, row)
	}
	if l.sees {
		for _, sum := range []struct{ label, bill, money string }{
			{"month", sdk.BillMonthly, sdk.MoneyAgency}, {"once", sdk.BillOnce, sdk.MoneyAgency},
			{"others_month", sdk.BillMonthly, sdk.MoneyOthers}, {"others_once", sdk.BillOnce, sdk.MoneyOthers},
		} {
			if amount := c.Sum(sum.bill, sum.money); amount > 0 {
				grid.Foot = append(grid.Foot, sdk.Fact{Label: "contracts.sum." + sum.label, Cell: sdk.MoneyCell(amount, c.Currency)})
			}
		}
	}

	return sdk.Panel{Kind: sdk.PanelTable, Label: "contracts.contract.services", Empty: "contracts.contract.no_services", Table: grid}
}

// charges lists what the client pays, and when. A contract without an end has those of the next 12 months.
func charges(ctx context.Context, tx sdk.Tx, c contract) (sdk.Panel, error) {
	panel := sdk.Panel{Kind: sdk.PanelTable, Label: "contracts.tabs.charges", Empty: "contracts.charge.none", Table: &sdk.Grid{
		Columns: []sdk.Column{{Label: "contracts.charge.due"}, {Label: "contracts.charge.for"}, {Label: "contracts.contract.amount"}}, Rows: []sdk.GridLine{},
	}}
	today, err := tx.Today(ctx)
	if err != nil {
		return panel, err
	}
	all := c.Charges(sdk.AddMonths(max(today, c.Start), 12, 0))
	if c.End == "" {
		panel.Hint = "contracts.charge.next"
		all = slices.DeleteFunc(all, func(one sdk.Charge) bool { return one.Due < today })
	} else if len(c.Shares()) > 0 {
		panel.Hint = "contracts.charge.shares"
	}
	for _, one := range all {
		what := sdk.PeriodCell(one.From, one.To)
		if one.Of > 0 {
			what = sdk.Cell{Kind: "text", Label: "contracts.charge.once", Values: map[string]any{"number": one.Number, "of": one.Of}}
		}
		if one.Mixed {
			what.Mark = &sdk.Mark{Label: "contracts.charge.mixed"}
		} else if one.Partial {
			what.Mark = &sdk.Mark{Label: "contracts.charge.partial"}
		}
		panel.Table.Rows = append(panel.Table.Rows, sdk.GridLine{Cells: []sdk.Cell{sdk.DateCell(one.Due), what, sdk.MoneyCell(one.Amount, c.Currency)}})
	}
	if total, ends := c.Total(); ends && len(all) > 1 {
		panel.Table.Foot = []sdk.Fact{{Label: "contracts.contract.total", Cell: sdk.MoneyCell(total, c.Currency)}}
	}

	return panel, nil
}

// late has what happens when the client pays late, or on time.
func (l lookup) late(c contract) sdk.Panel {
	grid := &sdk.Grid{Columns: []sdk.Column{{Label: "contracts.late.rule"}, {Label: "contracts.late.value"}}, Rows: []sdk.GridLine{}}
	for _, one := range []struct {
		label string
		rate  int64
	}{{"fine", c.Fine}, {"interest", c.Interest}, {"discount", c.Discount}} {
		if one.rate > 0 {
			grid.Rows = append(grid.Rows, sdk.GridLine{Cells: []sdk.Cell{sdk.LabelCell("contracts.contract." + one.label), {Kind: "decimal", Text: sdk.PercentText(one.rate), Label: "contracts.worth.percent"}}})
		}
	}
	if c.Grace > 0 {
		grid.Rows = append(grid.Rows, sdk.GridLine{Cells: []sdk.Cell{sdk.LabelCell("contracts.contract.grace"), sdk.NumberCell(int64(c.Grace))}})
	}

	return sdk.Panel{Kind: sdk.PanelTable, Label: "contracts.late.title", Empty: "contracts.late.none", Table: grid}
}
