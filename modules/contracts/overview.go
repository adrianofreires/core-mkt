package contracts

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

// What the contracts add up to (EM-106): what was agreed, and never what was received, which is of the finances. Only who sees
// the values opens it, and it adds up only the contracts that they see. A commission and the money of others are in no sum.

const (
	// overviewMonths is how many months the page looks back and ahead, and endsSoon how many days before a last day it warns.
	overviewMonths = 12
	endsSoon       = 90
	// mostParts is how many clients have a line of their own, and dependsOn the percentage of the value from which the agency
	// depends on one of them.
	mostParts = 8
	dependsOn = 40
	// idleDays is how long a draft may wait before the page asks about it, as in the rule.
	idleDays = 15
	// mostWaiting is how many decisions the page shows.
	mostWaiting = 50
)

// monthlyOn is what the agency charges for each month on a day, or 0 while the contract does not run.
func (c contract) monthlyOn(day string) int64 {
	if !c.counts() || c.Start > day || c.End != "" && c.End < day && (c.ClosedWhy != "" || !c.goesOn()) {
		return 0
	}

	return c.on(day).Sum(sdk.BillMonthly, sdk.MoneyAgency)
}

// moved is why the value of a month changed between two days.
type moved struct{ started, addenda, rises, ended int64 }

// move adds what one contract did after a day and until another, so that all of it explains the whole difference.
func (m *moved) move(c contract, after, until string) {
	if !c.counts() || c.Start > until {
		return
	}
	now := c.monthlyOn(after)
	if c.Start > after {
		now = c.Sum(sdk.BillMonthly, sdk.MoneyAgency)
		m.started += now
	}
	for _, t := range c.Terms {
		if t.Start <= after || t.Start > until || c.End != "" && t.Start > c.End {
			continue
		}
		next := t.Sum(sdk.BillMonthly, sdk.MoneyAgency)
		if t.Kind == termAddendum {
			m.addenda += next - now
		} else { // A renewal changes the amount only by a percentage too.
			m.rises += next - now
		}
		now = next
	}
	m.ended += c.monthlyOn(until) - now
}

// monthEnds are the last days of the months before this one, and then today.
func monthEnds(today string) (days []string) {
	first := today[:8] + "01"
	for i := overviewMonths - 2; i >= 0; i-- {
		days = append(days, sdk.AddDays(sdk.AddMonths(first, -i, 0), -1))
	}

	return append(days, today)
}

func overview(ctx context.Context, tx sdk.Tx, currency string) (*sdk.Sums, error) {
	if !sees(tx) {
		return nil, sdk.ErrNotFound
	}
	rows, err := tx.Query(ctx, selectContracts+` AND `+isSigned+` ORDER BY c.id DESC`)
	all, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	if err := load(ctx, tx, all, true); err != nil {
		return nil, err
	}
	l, err := lookUp(ctx, tx, all...)
	if err != nil {
		return nil, err
	}
	money, err := tx.Terms(ctx)
	if err != nil {
		return nil, err
	}
	sums := &sdk.Sums{Currencies: currenciesOf(all, money.Currency)}
	if sums.Currency = currency; !slices.Contains(sums.Currencies, currency) {
		sums.Currency = sums.Currencies[0]
	}
	some := slices.DeleteFunc(slices.Clone(all), func(c contract) bool { return c.Currency != sums.Currency })
	addUp(sums, some, l)
	sums.Waiting, err = decisions(ctx, tx, all, l)

	return sums, err
}

// currenciesOf are those of the contracts, with that of the agency first, or only that one while there is none.
func currenciesOf(all []contract, home string) []string {
	found := []string{}
	for _, c := range all {
		if !slices.Contains(found, c.Currency) {
			found = append(found, c.Currency)
		}
	}
	if len(found) == 0 {
		return []string{home}
	}
	slices.SortFunc(found, func(a, b string) int {
		if (a == home) != (b == home) {
			if a == home {
				return -1
			}

			return 1
		}

		return strings.Compare(a, b)
	})

	return found
}

// addUp calculates everything about the amounts of the contracts of one currency.
func addUp(sums *sdk.Sums, some []contract, l lookup) {
	ends := monthEnds(l.today)
	points := make([]sdk.Point, len(ends))
	for i, day := range ends {
		points[i].Day = day
	}
	year, soon := sdk.AddMonths(l.today, overviewMonths, 0), sdk.AddDays(l.today, endsSoon)
	var ahead, ending int64
	var why moved
	running := 0
	clients, types := map[string]int64{}, map[string]int64{}
	for _, c := range some {
		for i, day := range ends {
			points[i].Amount += c.monthlyOn(day)
		}
		why.move(c, ends[0], l.today)
		if c.situation(l.today) != "over" {
			for _, charge := range c.Charges(year) {
				if charge.Due > l.today && charge.Due <= year {
					ahead += charge.Amount
				}
			}
		}
		now := c.monthlyOn(l.today)
		if now == 0 {
			continue
		}
		running++
		clients[c.ClientID] += now
		types[c.TypeID] += now
		if c.End != "" && c.End <= soon && (c.ClosedWhy != "" || !c.goesOn()) {
			ending += now
		}
	}
	total := points[len(points)-1].Amount
	percent := 0
	if total > 0 {
		percent = int((ending*200 + total) / (2 * total))
	}
	sums.Totals = []sdk.Total{
		{Label: "contracts.overview.now", Amount: total, About: sdk.Notice{Key: "contracts.contract.count", Values: map[string]any{"count": running}}},
		{Label: "contracts.overview.ahead", Amount: ahead, About: sdk.Notice{Key: "contracts.overview.ahead_help"}},
		{Label: "contracts.overview.ending", Amount: ending, About: sdk.Notice{Key: "contracts.overview.ending_help", Values: map[string]any{"percent": percent}}},
	}
	sums.Trend = &sdk.Trend{Label: "contracts.overview.trend", Points: points, Steps: []sdk.TrendStep{
		{Label: "contracts.overview.started", Amount: why.started}, {Label: "contracts.overview.addenda", Amount: why.addenda},
		{Label: "contracts.overview.rises", Amount: why.rises}, {Label: "contracts.overview.ended", Amount: why.ended},
	}}

	from := sdk.Shares{Label: "contracts.overview.clients", Parts: parts(clients, func(id string) sdk.Portion { return sdk.Portion{Text: l.clients[id].Name} })}
	if len(clients) > 1 && from.Parts[0].Percent >= dependsOn {
		from.Note = &sdk.Notice{Key: "contracts.overview.depends", Values: map[string]any{"name": from.Parts[0].Text, "percent": from.Parts[0].Percent}}
	}
	sums.Shares = []sdk.Shares{from, {Label: "contracts.overview.types", Parts: parts(types, func(id string) sdk.Portion {
		if t := l.types.find(id); t != nil {
			return sdk.Portion{Text: t.name, Label: t.label()}
		}

		return sdk.Portion{Label: "contracts.overview.no_type"}
	})}}
}

func parts(amounts map[string]int64, name func(id string) sdk.Portion) []sdk.Portion {
	all := []sdk.Portion{}
	for id, amount := range amounts {
		part := name(id)
		part.Amount = amount
		all = append(all, part)
	}
	slices.SortFunc(all, func(a, b sdk.Portion) int {
		return cmp.Or(cmp.Compare(b.Amount, a.Amount), strings.Compare(a.Text, b.Text), strings.Compare(a.Label, b.Label))
	})

	return sdk.PortionsOf(all, mostParts)
}

// decisions lists what needs a decision about the contracts, in every currency. What already ended goes first.
func decisions(ctx context.Context, tx sdk.Tx, all []contract, l lookup) ([]sdk.Waiting, error) {
	list, late := []sdk.Waiting{}, 0
	var err error
	put := func(c contract, name string, values map[string]any, to, tab string) *sdk.Waiting {
		list = append(list, sdk.Waiting{
			ID: c.ID, Title: c.Title, Of: l.clients[c.ClientID].Name, Why: sdk.Notice{Key: "contracts.overview.wait_" + name, Values: values}, To: "contracts.overview.to_" + to, Tab: tab,
		})

		return &list[len(list)-1]
	}
	ids := []string{}
	for _, c := range all {
		ids = append(ids, c.ID)
	}
	had, err := worksOf(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	missing, err := withoutPDF(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	for _, c := range all {
		situation := c.situation(l.today)
		if situation == "over" {
			day, err := tx.Date(c.End)
			if err != nil {
				return nil, err
			}
			put(c, "over", map[string]any{"date": day}, "decide", tabTerm).Tone = sdk.ToneWarning
			one := list[len(list)-1]
			list = slices.Insert(list[:len(list)-1], late, one)
			late++
		}
		if situation == "ending" && c.ClosedWhy == "" {
			put(c, "ending", map[string]any{"count": daysBetween(l.today, c.End)}, "decide", tabTerm)
		}
		if next := c.nextRise(); next != "" && situation != "over" && next <= sdk.AddDays(l.today, soon) {
			day, err := tx.Date(next)
			if err != nil {
				return nil, err
			}
			put(c, "rise", map[string]any{"date": day}, "adjust", tabTerm)
		}
		if hasWorks(tx) && c.inForce() && situation != "over" {
			if left := loose(c.jobs(l.today, had[c.ID])); len(left) > 0 {
				put(c, "project", map[string]any{"names": namesOf(left)}, "project", tabWorks)
			}
		}
		if slices.Contains(missing, c.ID) {
			put(c, "no_pdf", nil, "send", tabSigning)
		}
	}

	rows, err := tx.Query(ctx, selectContracts+` AND `+isWaiting+` ORDER BY c.waits_since, c.id`)
	asked, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	about, err := lookUp(ctx, tx, asked...)
	if err != nil {
		return nil, err
	}
	maps.Copy(l.clients, about.clients)
	signs := func(c contract, state string, r round, of, tab string) {
		one := put(c, of+state, map[string]any{"count": r.Count, "people": r.People}, "signing", tab)
		if state == refused || r.Until != "" && r.Until < l.today {
			one.Tone = sdk.ToneWarning
		}
	}
	for _, c := range asked {
		if !c.Kept || c.State == awaiting { // A refusal after a signature is the end, and asks nothing.
			signs(c, c.State, c.Round, "", tabSigning)
		}
	}
	for _, c := range all {
		if t := c.Draft; t != nil && t.State != draft && c.inForce() {
			signs(c, t.State, t.Round, "addendum_", "")
		}
	}
	idle, err := findIdle(ctx, tx, sdk.RuleQuery{Today: l.today, Day: sdk.AddDays(l.today, -idleDays)})
	if err != nil || len(idle) == 0 {
		return most(list), err
	}
	since, ids := map[string]string{}, []string{}
	for _, one := range idle {
		since[one.ID], ids = one.Due, append(ids, one.ID)
	}
	drafts, err := some(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	known, err := lookUp(ctx, tx, drafts...)
	if err != nil {
		return nil, err
	}
	l.clients = known.clients
	for _, c := range drafts {
		name, to, tab := "draft", "finish", ""
		if c.State != draft {
			name, tab = "addendum", tabTerm
		}
		put(c, name, map[string]any{"count": daysBetween(since[c.ID], l.today)}, to, tab)
	}

	return most(list), nil
}

func most(list []sdk.Waiting) []sdk.Waiting { return list[:min(len(list), mostWaiting)] }

func daysBetween(from, to string) int {
	a, _ := time.Parse(time.DateOnly, from) // Both are dates of the database.
	b, _ := time.Parse(time.DateOnly, to)

	return int(b.Sub(a).Hours() / 24)
}
