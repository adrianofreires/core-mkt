package finance

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// change is what somebody did, with what there was before and after. Clients, companies, accounts, areas, and categories are IDs.
type change struct{ action, from, to string }

type changes []change

func (c *changes) add(action, from, to string) {
	if from != to {
		*c = append(*c, change{action, from, to})
	}
}

// log keeps the changes of a record. Column is entry_id, account_id, or invoice_id.
func (c changes) log(ctx context.Context, tx sdk.Tx, column, id string) error {
	who := tx.Person()
	for _, one := range c {
		if _, err := tx.Exec(ctx, `INSERT INTO mod_finance.activity (id, tenant_id, `+column+`, actor_id, action, before, after) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			sdk.NewID(), who.TenantID, id, who.MembershipID, one.action, one.from, one.to); err != nil {
			return err
		}
	}

	return nil
}

// history shows what happened to a record that the person has just seen.
func history(ctx context.Context, tx sdk.Tx, column, id string) (sdk.Panel, error) {
	panel := sdk.Panel{Kind: sdk.PanelEvents, Label: "finance.activity.title"}
	type event struct {
		id, person, at string
		change
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, actor_id::text, to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), action, before, after
		FROM mod_finance.activity WHERE `+column+` = $1 ORDER BY id DESC LIMIT $2`, id, recent+1)
	events, err := sdk.Collect(rows, err, func(row sdk.Scanner, e *event) error {
		return row.Scan(&e.id, &e.person, &e.at, &e.action, &e.from, &e.to)
	})
	if err != nil {
		return panel, err
	}
	if len(events) > recent {
		events, panel.Hint = events[:recent], "finance.activity.recent"
	}
	people, clients := []string{}, []string{}
	for _, e := range events {
		people = append(people, e.person)
		if e.action == "client" {
			clients = append(clients, e.from, e.to)
		}
	}
	var n names
	if n.people, err = tx.People(ctx, people...); err != nil {
		return panel, err
	}
	if n.clients, err = tx.ClientsByID(ctx, slices.DeleteFunc(clients, func(id string) bool { return id == "" })...); err != nil {
		return panel, err
	}
	if n.companies, err = tx.Companies(ctx); err != nil {
		return panel, err
	}
	if n.accounts, err = accountsOf(ctx, tx); err != nil {
		return panel, err
	}
	if n.categories, err = categoriesOf(ctx, tx); err != nil {
		return panel, err
	}
	if n.areas, err = areasOf(ctx, tx); err != nil {
		return panel, err
	}
	for _, e := range events {
		entry := sdk.Entry{ID: e.id, Person: n.people[e.person].Name, Label: "finance.activity." + e.action, At: e.at, Mine: e.person == tx.Person().MembershipID}
		if slices.Contains([]string{"received_alone", "refunded_alone", "coming", "disputed", "auto_on", "auto_missed"}, e.action) { // By a service that somebody connected, who had no part in it.
			entry.Person, entry.Mine = "", false
		}
		if e.from != e.to {
			entry.From, entry.To = n.cell(tx, e.action, e.from), n.cell(tx, e.action, e.to)
		}
		panel.Entries = append(panel.Entries, entry)
	}

	return panel, nil
}

type names struct {
	people     map[string]sdk.Person
	clients    map[string]sdk.Client
	companies  []sdk.Company
	accounts   accountSet
	categories categorySet
	areas      areaSet
}

func (n names) cell(tx sdk.Tx, action, value string) *sdk.Cell {
	cell := sdk.TextCell(value)
	switch action {
	case "due", "coming", "paid", "opened_on", "bill", "repeat_until":
		cell = sdk.DateCell(value)
	case "belongs":
		cell = sdk.TextCell(monthName(tx, value))
	case "amount", "arrived", "opening", "theirs", "credited", "received", "received_alone", "unreceived", "left", "refunded", "refunded_alone", "unrefunded":
		number, currency, _ := strings.Cut(value, " ")
		amount, _ := strconv.ParseInt(number, 10, 64) // amountText wrote it.
		cell = sdk.MoneyCell(amount, currency)
	case "account", "to", "pays_from":
		cell = sdk.TextCell(n.accounts.find(value).Name)
	case "client":
		cell = sdk.TextCell(n.clients[value].Name)
	case "company":
		if at := slices.IndexFunc(n.companies, func(c sdk.Company) bool { return c.ID == value }); at >= 0 {
			cell = sdk.TextCell(n.companies[at].Name)
		}
	case "fine", "interest", "withheld":
		rate, _ := strconv.ParseInt(value, 10, 64) // percentText wrote it.
		cell = sdk.TextCell(tx.Percent(rate))
	case "disputed":
		cell = sdk.LabelCell("finance.activity.disputed_" + value)
	case "kind":
		cell = sdk.LabelCell("finance.account.kind_" + value)
	case "repeat":
		cell = sdk.LabelCell("finance.entry.repeat_" + cmp.Or(value, "no"))
	case "receipt_on":
		cell = sdk.LabelCell(receiptNames[value])
	case "area":
		a, _ := n.areas.find(value)
		cell = sdk.TextCell(a.name)
	case "category", "theirs_category":
		if c, known := n.categories.find(value); known {
			cell = c.cell()
		}
	}
	if value == "" && action != "repeat" {
		cell = sdk.NoValue("finance.activity.nothing")
	}

	return &cell
}

// monthName writes the month of a civil date, such as March 2027.
func monthName(tx sdk.Tx, day string) string {
	if len(day) < len("2027-03") {
		return ""
	}
	month, err := tx.Text("finance.month."+day[5:7], nil)
	if err != nil {
		return day[:7]
	}
	text, err := tx.Text("finance.month.of", map[string]any{"month": month, "year": day[:4]})
	if err != nil {
		return day[:7]
	}

	return text
}
