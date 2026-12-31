package contracts

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// change is what somebody did, with what there was before and after. People, clients, and companies are IDs.
type change struct{ action, from, to string }

type changes []change

func (c *changes) add(action, from, to string) {
	if from != to {
		*c = append(*c, change{action, from, to})
	}
}

// ofValues are the changes that say an amount. Whoever does not see the values reads only that they changed.
var ofValues = []string{"adjusted", "monthly", "once", "shares", "billing", "late"}

// ofText are the changes to what only who sees the values knows that exists.
var ofText = []string{"text", "signers", "addendum_draft", "addendum_deleted", "addendum_text", "addendum_signers", "skipped", "unskipped",
	"addendum_sign_prepared", "addendum_sign_person", "addendum_sign_person_voided", "addendum_sign_refused", "addendum_sign_waiting", "addendum_sign_back", "addendum_sign_pdf",
	"addendum_sign_sent", "addendum_sign_moved", "addendum_sign_reminded", "addendum_sign_answered", "by_link_addendum_person", "by_link_addendum_refused", "by_link_addendum_asked"}

// withDate and withNumber have it in their text.
var (
	withDate   = []string{"signed", "signed_all", "addendum_signed_all", "renewed", "stopped", "closed", "addendum_signed", "skipped", "unskipped"}
	withNumber = []string{"addendum_draft", "addendum_deleted", "addendum_voided"}
)

// changesOf lists what differs between two versions of a contract.
func changesOf(from, to contract) (all changes) {
	all.add("title", from.Title, to.Title)
	all.add("client", from.ClientID, to.ClientID)
	all.add("payer", from.PayerID, to.PayerID)
	all.add("company", from.CompanyID, to.CompanyID)
	all.add("type", from.TypeID, to.TypeID)
	all.add("owner", from.OwnerID, to.OwnerID)
	all.add("start", from.Start, to.Start)
	all.add("end", from.End, to.End)
	if to.End != "" {
		all.add("at_end", from.AtEnd, to.AtEnd)
	}
	if from.exits() != to.exits() {
		all = append(all, change{action: "exits"})
	}
	all.add("services", from.names(), to.names())
	if from.scopes() != to.scopes() {
		all = append(all, change{action: "scope"})
	}
	before := len(all)
	all.add("monthly", from.money(sdk.BillMonthly), to.money(sdk.BillMonthly))
	all.add("once", from.money(sdk.BillOnce), to.money(sdk.BillOnce))
	all.add("shares", from.shares(), to.shares())
	sums := len(all) == before // Another sum already says that a price changed.
	if from.billing(sums) != to.billing(sums) {
		all = append(all, change{action: "billing"})
	}
	if fmt.Sprint(from.Fine, from.Interest, from.Discount, from.Grace) != fmt.Sprint(to.Fine, to.Interest, to.Discount, to.Grace) {
		all = append(all, change{action: "late"})
	}
	if from.pieces() != to.pieces() {
		all = append(all, change{action: "pieces"})
	}

	return all
}

// exits are the rules about how the price rises, and how somebody leaves.
func (c contract) exits() string {
	return fmt.Sprint(c.Adjust, "|", c.AdjustName, "|", c.AdjustRate, c.AdjustMonths, c.Notice)
}

func (c contract) names() string {
	names := []string{}
	for _, line := range c.Lines {
		names = append(names, line.Name)
	}

	return strings.Join(names, ", ")
}

func (c contract) scopes() string {
	all := []sdk.Scope{}
	for _, line := range c.Lines {
		all = append(all, line.Scope)
	}

	return fmt.Sprintf("%q", all)
}

// pieces are those of each service, to compare.
func (c contract) pieces() string {
	text := ""
	for _, line := range c.Lines {
		for _, one := range line.Pieces {
			text += fmt.Sprintf("%q %s %d ", line.Name, one.Channel, one.Count)
		}
	}

	return text
}

// money is a sum with its currency, as in "250000 BRL".
func (c contract) money(bill string) string {
	return strconv.FormatInt(c.Sum(bill, sdk.MoneyAgency), 10) + " " + c.Currency
}

func (c contract) shares() string {
	all := []string{}
	for _, line := range c.Shares() {
		all = append(all, sdk.PercentText(line.Percent)+"%")
	}

	return strings.Join(all, ", ")
}

// billing is how a contract is charged, to compare. With prices, it also has what each line costs.
func (c contract) billing(prices bool) string {
	text := fmt.Sprint(c.Every, c.Day, c.When, c.Part, c.Split, c.First)
	if prices {
		text += fmt.Sprint(c.Parts)
	}
	for _, line := range c.Lines {
		text += fmt.Sprintf(" %q %s %s %d %q", line.Name, line.Money, line.Bill, line.Least, line.Base)
		if prices {
			text += fmt.Sprint(" ", line.Quantity, line.Price, line.Percent)
		}
	}

	return text
}

// byLink starts the name of what a person did by a link of their own. The history shows it with their name.
const byLink = "by_link_"

// log says who did it: a person, or the system for what is due without anybody.
func (c changes) log(ctx context.Context, tx sdk.Tx, id string) error {
	who := tx.Person()
	for _, one := range c {
		if _, err := tx.Exec(ctx, `INSERT INTO mod_contracts.activity (id, tenant_id, contract_id, actor_id, action, before, after) VALUES ($1, $2, $3, CASE WHEN core.rls_actor() <> 'system' THEN $4::uuid END, $5, $6, $7)`,
			sdk.NewID(), who.TenantID, id, who.MembershipID, one.action, one.from, one.to); err != nil {
			return err
		}
	}

	return nil
}

func history(ctx context.Context, tx sdk.Tx, c contract) (sdk.Panel, error) {
	panel := sdk.Panel{Kind: sdk.PanelEvents, Label: "contracts.tabs.activity"}
	type event struct {
		id, person, at string
		change
	}
	// For who does not see the values, not even the query returns one.
	rows, err := tx.Query(ctx, `
		SELECT id::text, COALESCE(actor_id::text, ''), to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
			CASE WHEN h.hidden THEN 'values' ELSE action END, CASE WHEN h.hidden THEN '' ELSE before END, CASE WHEN h.hidden THEN '' ELSE after END
		FROM mod_contracts.activity, LATERAL (SELECT NOT $2 AND action = ANY($3::text[]) AS hidden) h
		WHERE contract_id = $1 AND ($2 OR NOT action = ANY($5::text[])) ORDER BY id DESC LIMIT $4`, c.ID, sees(tx), ofValues, recent+1, ofText)
	events, err := sdk.Collect(rows, err, func(row sdk.Scanner, e *event) error {
		return row.Scan(&e.id, &e.person, &e.at, &e.action, &e.from, &e.to)
	})
	if err != nil {
		return panel, err
	}
	if len(events) > recent {
		events, panel.Hint = events[:recent], "contracts.activity.recent"
	}
	people, clients, tasks := []string{}, []string{}, []string{}
	for _, e := range events {
		people = append(people, e.person)
		switch e.action {
		case "owner":
			people = append(people, e.from, e.to)
		case "client", "payer":
			clients = append(clients, e.from, e.to)
		}
		if aboutTask(e.action) {
			tasks = append(tasks, e.to)
		}
	}
	missing := func(id string) bool { return id == "" }
	var names lookup
	if names.people, err = tx.People(ctx, slices.DeleteFunc(people, missing)...); err != nil {
		return panel, err
	}
	if names.clients, err = tx.ClientsByID(ctx, slices.DeleteFunc(clients, missing)...); err != nil {
		return panel, err
	}
	if names.companies, err = tx.Companies(ctx); err != nil {
		return panel, err
	}
	if names.types, err = typesOf(ctx, tx); err != nil {
		return panel, err
	}
	known := map[string]sdk.WorkState{}
	if works := tx.Works(taskKey); works != nil {
		if known, err = works.States(ctx, tx, tasks); err != nil {
			return panel, err
		}
	}
	for i, e := range events {
		if e.action == "values" && i > 0 && events[i-1].action == "values" && events[i-1].at == e.at && events[i-1].person == e.person {
			continue // One change of somebody, which has more than one line here.
		}
		entry := sdk.Entry{ID: e.id, Person: names.people[e.person].Name, Label: "contracts.activity." + e.action, At: e.at, Mine: e.person == tx.Person().MembershipID}
		switch {
		case strings.HasPrefix(e.action, byLink): // They did it themselves, whoever sent it.
			entry.Person, entry.Mine, entry.Values = e.from, false, map[string]any{"number": e.to}
		case strings.Contains(e.action, "sign_"): // Who it was about, and the version or the addendum.
			entry.Values = map[string]any{"name": e.from, "number": e.to}
		case slices.Contains(withDate, e.action):
			day, err := tx.Date(e.to)
			if err != nil {
				return panel, err
			}
			entry.Values = map[string]any{"date": day}
		case aboutTask(e.action): // Its name, for who sees it.
			if state, seen := known[e.to]; seen {
				entry.Values = map[string]any{"name": state.Title}
			} else {
				entry.Label = "contracts.activity.hidden_" + e.action
			}
		case slices.Contains(withText, e.action):
			entry.Values = map[string]any{"text": e.to}
		case e.action == "items_add":
			count, _ := strconv.Atoi(e.to) // Checklists wrote it.
			entry.Values = map[string]any{"count": count}
		case slices.Contains(withNumber, e.action):
			entry.Values = map[string]any{"number": e.to}
		case e.from != e.to:
			entry.From, entry.To = names.cell(e.action, e.from), names.cell(e.action, e.to)
		}
		panel.Entries = append(panel.Entries, entry)
	}

	return panel, nil
}

func (l lookup) cell(action, value string) *sdk.Cell {
	cell := sdk.TextCell(value)
	switch {
	case value == "":
		cell = sdk.NoValue("contracts.activity.nothing")
	case action == "start", action == "end":
		cell = sdk.DateCell(value)
	case action == "at_end":
		cell = sdk.LabelCell("contracts.at_end." + value)
	case action == "type":
		cell = l.types.cell(value)
	case action == "owner":
		cell = sdk.TextCell(l.people[value].Name)
	case action == "client", action == "payer":
		cell = sdk.TextCell(l.clients[value].Name)
	case action == "company":
		cell = sdk.TextCell(l.company(value))
	case action == "monthly", action == "once", action == "adjusted":
		number, currency, _ := strings.Cut(value, " ")
		amount, _ := strconv.ParseInt(number, 10, 64) // money wrote it.
		cell = sdk.MoneyCell(amount, currency)
	}

	return &cell
}
