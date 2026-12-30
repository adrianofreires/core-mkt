package contracts

import (
	"context"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// exports are the parts of a contract that may leave. The charges stay for who does not see the values.
var exports = []sdk.Option{
	{Value: "contract", Label: "contracts.export.contract"},
	{Value: "services", Label: "contracts.contract.services"},
	{Value: "charges", Label: "contracts.tabs.charges"},
	{Value: "changes", Label: "contracts.term.title"},
}

func export(ctx context.Context, tx sdk.Tx, id string, parts []string) (string, []sdk.Table, error) {
	c, err := find(ctx, tx, id)
	if err != nil {
		return "", nil, err
	}
	l, err := lookUp(ctx, tx, c)
	if err != nil {
		return "", nil, err
	}
	tables := []sdk.Table{}
	for _, part := range parts {
		switch part {
		case "contract":
			table, err := l.table(tx, c)
			if err != nil {
				return "", nil, err
			}
			tables = append(tables, table)
		case "services":
			tables = append(tables, l.lines(c))
		case "charges":
			if !l.sees {
				continue
			}
			today, err := tx.Today(ctx)
			if err != nil {
				return "", nil, err
			}
			table := sdk.Table{Name: "charges", Columns: []string{"due", "from", "to", "installment", "of", "amount", "currency"}, Rows: [][]string{}}
			for _, one := range c.Charges(sdk.AddMonths(max(today, c.Start), 12, 0)) {
				table.Rows = append(table.Rows, []string{one.Due, one.From, one.To, count(one.Number), count(one.Of), sdk.AmountText(one.Amount, c.Currency), c.Currency})
			}
			tables = append(tables, table)
		}
		if part == "changes" && l.sees {
			table, err := changesTable(tx, c)
			if err != nil {
				return "", nil, err
			}
			tables = append(tables, table)
		}
	}
	if len(tables) == 0 {
		return "", nil, sdk.ErrNotFound
	}

	return c.Code, tables, nil
}

// changesTable has what the contract said in each period, with all that it charged every month.
func changesTable(tx sdk.Tx, c contract) (sdk.Table, error) {
	table := sdk.Table{Name: "changes", Columns: []string{"change", "from", "until", "percent", "source", "per_month", "currency"}, Rows: [][]string{}}
	for _, one := range c.periods() {
		name := one.name(tx)
		text, err := tx.Text(name.Label, name.Values)
		if err != nil {
			return table, err
		}
		table.Rows = append(table.Rows, []string{text, one.Start, one.until, plain(one.Percent, sdk.PercentText(one.Percent)), one.Source, sdk.AmountText(one.Sum(sdk.BillMonthly, sdk.MoneyAgency), c.Currency), c.Currency})
	}

	return table, nil
}

func count(number int) string { return plain(int64(number), strconv.Itoa(number)) }

func exportMany(ctx context.Context, tx sdk.Tx, ids []string, paper bool) (*sdk.Exported, error) {
	found, err := some(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	if err := load(ctx, tx, found, sees(tx)); err != nil {
		return nil, err
	}
	l, err := lookUp(ctx, tx, found...)
	if err != nil || len(found) == 0 {
		return &sdk.Exported{}, err
	}
	if paper {
		document, err := l.document(tx, found)

		return &sdk.Exported{Document: document}, err
	}
	table, err := l.table(tx, found...)

	return &sdk.Exported{Tables: []sdk.Table{table, l.lines(found...)}}, err
}

// table has one line for each contract. Whoever does not see the values does not even get their columns.
func (l lookup) table(tx sdk.Tx, all ...contract) (sdk.Table, error) {
	table := sdk.Table{Name: "contracts", Columns: []string{"code", "title", "client", "type", "situation", "signed_on", "company", "owner", "start", "end", "at_end"}, Rows: [][]string{}}
	if l.sees {
		table.Columns = append(table.Columns, "currency", "per_month", "once", "total", "next_adjustment", "payer", "fine_percent", "interest_percent", "grace_days", "discount_percent")
	}
	for _, c := range all {
		words, err := l.words(tx, c)
		if err != nil {
			return table, err
		}
		row := []string{c.Code, c.Title, l.clients[c.ClientID].Name, words["type"], words["situation"], c.SignedOn, l.company(c.CompanyID), l.people[c.OwnerID].Name, c.Start, c.End, words["at_end"]}
		if l.sees {
			total, now := "", c.on(l.today)
			if sum, ends := c.Total(); ends {
				total = sdk.AmountText(sum, c.Currency)
			}
			row = append(row, c.Currency, sdk.AmountText(now.Sum(sdk.BillMonthly, sdk.MoneyAgency), c.Currency), sdk.AmountText(now.Sum(sdk.BillOnce, sdk.MoneyAgency), c.Currency), total, c.AdjustOn,
				l.clients[c.PayerID].Name, sdk.PercentText(c.Fine), sdk.PercentText(c.Interest), strconv.Itoa(c.Grace), sdk.PercentText(c.Discount))
		}
		table.IDs, table.Rows = append(table.IDs, c.ID), append(table.Rows, row)
	}

	return table, nil
}

// words translates what a contract has as a code.
func (l lookup) words(tx sdk.Tx, c contract) (words map[string]string, err error) {
	words = map[string]string{}
	if words["situation"], err = tx.Text("contracts.situation."+c.situation(l.today), nil); err != nil {
		return nil, err
	}
	if c.End != "" {
		if words["at_end"], err = tx.Text("contracts.at_end."+c.AtEnd, nil); err != nil {
			return nil, err
		}
	}
	if t := l.types.find(c.TypeID); t != nil {
		words["type"], err = t.called(tx)
	}

	return words, err
}

func (l lookup) lines(all ...contract) sdk.Table {
	table := sdk.Table{Name: "services", Columns: []string{"contract", "service", "charged", "quantity", "includes", "excludes", "deadline", "needs", "pieces"}, Rows: [][]string{}}
	if l.sees {
		table.Columns = append(table.Columns, "price", "amount", "currency", "whose_money", "percent", "percent_of", "least_per_month")
	}
	for _, c := range all {
		for _, line := range c.on(l.today).Lines {
			row := []string{c.Code, line.Name, line.Bill, strconv.FormatInt(line.Quantity, 10), line.Includes, line.Excludes, line.Term, line.Needs, l.said(line.Pieces)}
			if l.sees {
				row = append(row, sdk.AmountText(line.Price, c.Currency), sdk.AmountText(line.Amount(), c.Currency), c.Currency, line.Money, sdk.PercentText(line.Percent), line.Base, sdk.AmountText(line.Least, c.Currency))
			}
			table.Rows = append(table.Rows, row)
		}
	}

	return table
}

// document lists the contracts on paper, each one with its services. It is not the text of a contract.
func (l lookup) document(tx sdk.Tx, all []contract) (*sdk.Document, error) {
	title, err := tx.Text("contracts.contract.title", nil)
	if err != nil {
		return nil, err
	}
	paper := &sdk.Document{Title: title}
	for _, c := range all {
		part := sdk.DocumentPart{ID: c.ID, Title: c.Code + " " + c.Title}
		fact := func(key, value string) {
			if value == "" || err != nil {
				return
			}
			var name string
			if name, err = tx.Text("contracts.contract."+key, nil); err == nil {
				part.Facts = append(part.Facts, sdk.DocumentFact{Name: name, Value: value})
			}
		}
		words, wrong := l.words(tx, c)
		if wrong != nil {
			return nil, wrong
		}
		days := []string{}
		for _, day := range []string{c.Start, c.End} {
			if day == "" {
				continue
			}
			text, err := tx.Date(day)
			if err != nil {
				return nil, err
			}
			days = append(days, text)
		}
		fact("client", l.clients[c.ClientID].Name)
		fact("situation", words["situation"])
		fact("type", words["type"])
		fact("company", l.company(c.CompanyID))
		fact("term", strings.Join(days, " - "))
		fact("at_end", words["at_end"])
		fact("owner", l.people[c.OwnerID].Name)
		if l.sees {
			worth := []string{}
			for _, one := range c.worth(l.today) {
				text, wrong := tx.Text(one.Label, map[string]any{"amount": tx.Amount(one.Amount, one.Currency), "percent": strings.TrimSuffix(tx.Percent(one.Percent), "%")})
				if wrong != nil {
					return nil, wrong
				}
				worth = append(worth, text)
			}
			fact("value", strings.Join(worth, ", "))
			if total, ends := c.Total(); ends && total > 0 {
				fact("total", tx.Amount(total, c.Currency))
			}
		}
		if err != nil {
			return nil, err
		}
		for _, line := range c.on(l.today).Lines {
			detail, wrong := tx.Text(l.billed(line).Label, nil)
			if wrong != nil {
				return nil, wrong
			}
			if l.sees && line.Bill != sdk.BillShare {
				detail += ", " + tx.Amount(line.Amount(), c.Currency)
			}
			if l.sees && line.Bill == sdk.BillShare {
				detail += ", " + tx.Percent(line.Percent)
			}
			part.Entries = append(part.Entries, sdk.DocumentEntry{Title: line.Name, Detail: detail})
		}
		paper.Parts = append(paper.Parts, part)
	}

	return paper, nil
}
