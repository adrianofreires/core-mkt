package feature_test

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

// explained is what the page of an account says of its difference: each panel, with its lines and what each one offers.
func (a *agencyTeam) explained(account string) string {
	a.t.Helper()
	all := []string{}
	for _, panel := range a.open(a.owner, account+"?tab=checks").AssertOK().Prop[[]sdk.Panel]("record.panels") {
		name := strings.TrimPrefix(panel.Label, "finance.account.")
		if name == "checks" {
			continue
		}
		if panel.Outlook != nil {
			for _, shift := range panel.Outlook.Shifts {
				name += fmt.Sprint(" ", shift.To.Number)
			}
			for _, note := range panel.Outlook.Notes {
				name += " " + strings.TrimPrefix(note.Key, "finance.account.")
			}
		} else {
			for _, row := range panel.Table.Rows {
				name += fmt.Sprint(" ", row.Cells[0].Text, " ", row.Cells[len(row.Cells)-1].Number)
			}
		}
		all = append(all, name)
	}

	return strings.Join(all, "; ")
}

// presses does what a button of a line does, with fields that the person fills in.
func (a *agencyTeam) presses(account, title, label string, more url.Values) {
	a.t.Helper()
	for _, panel := range a.open(a.owner, account+"?tab=checks").AssertOK().Prop[[]sdk.Panel]("record.panels") {
		if panel.Table == nil {
			continue
		}
		for _, row := range panel.Table.Rows {
			at := slices.IndexFunc(row.Turns, func(turn sdk.Turn) bool { return turn.Label == "finance.account."+label })
			if row.Cells[0].Text != title || at < 0 {
				continue
			}
			turn := row.Turns[at]
			values := url.Values{}
			for name, value := range turn.With {
				values.Set(name, value)
			}
			for name, value := range more {
				values[name] = value
			}
			a.resolve(a.owner, turn.Other.Address, turn.Ask, values).AssertPropCount("errors", 0)

			return
		}
	}
	a.t.Fatalf("no button %s for %s", label, title)
}

func TestWhereADifferenceComesFrom(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	other := a.newAccount("Outro banco", "0 BRL")
	for title, amount := range map[string]string{"Aluguel": "300", "Internet": "40", "Curso": "60"} {
		a.newEntry(a.owner, spent(itau, title, amount, "rent", url.Values{"paid_on": {monthBack(1, map[string]int{"Aluguel": 10, "Internet": 11, "Curso": 12}[title])}}))
	}
	a.compareWith(itau, monthBack(1, 15), "650")
	assertText(t, "all of them", a.explained(itau), "explain 60000 65000 5000 hint_less; only_here Curso -6000 Internet -4000 Aluguel -30000")

	// What the bank shows leaves the list, and what it shows later leaves the difference.
	a.presses(itau, "Aluguel", "mark_seen", nil)
	a.presses(itau, "Internet", "mark_later", nil)
	assertText(t, "after two answers", a.explained(itau), "explain 60000 65000 -4000 1000 hint_less; only_here Curso -6000; waits Internet -4000")
	a.presses(itau, "Internet", "mark_none", nil)
	a.presses(itau, "Curso", "fix", url.Values{"what": {"moved"}, "account": {idIn(other)}})
	assertText(t, "in another account", a.explained(itau), "explain 66000 65000 1000 hint_more; only_here Internet -4000")
	a.newEntry(a.owner, spent(itau, "Tarifa", "10", "bank-fees", url.Values{"paid_on": {monthBack(1, 13)}}))
	assertText(t, "with what was missing", a.checked(itau), "finance.account.check_same")
	assertText(t, "nothing else to say", a.explained(itau), "")

	// The next check starts after this one.
	a.newEntry(a.owner, spent(itau, "Luz", "20", "rent", url.Values{"paid_on": {monthBack(1, 17)}}))
	a.compareWith(itau, monthBack(1, 18), "650")
	assertText(t, "only what came later", a.explained(itau), "explain 63000 65000 2000 hint_here; only_here Luz -2000")
	a.presses(itau, "Luz", "fix", url.Values{"what": {"undone"}})
	assertText(t, "it never happened", a.checked(itau), "finance.account.check_same")
}

func TestWhatSomebodyWaitsFor(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	a.newEntry(a.owner, spent(itau, "Cheque", "100", "rent", url.Values{"paid_on": {monthBack(1, 10)}}))
	a.compareWith(itau, monthBack(1, 15), "1000")
	a.presses(itau, "Cheque", "mark_later", nil)
	assertText(t, "while it waits", a.checked(itau), "finance.account.check_same")
	assertText(t, "the page says so", a.explained(itau), "waits Cheque -10000")
	// It still asks about it on the next check.
	a.compareWith(itau, monthBack(1, 20), "1000")
	assertText(t, "later", a.explained(itau), "explain 90000 100000 10000 hint_here; only_here Cheque -10000")
	a.compareWith(itau, monthBack(1, 21), "900")
	assertText(t, "once the bank shows it", a.checked(itau), "finance.account.check_same")
}

func TestWhatTheBankHasAndTheAgencyHasNot(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	file := moved(itau, monthBack(1, 10)+" -5000 Tarifa", monthBack(1, 11)+" -1000 Outra")
	file.BalanceOn, file.Balance = monthBack(1, 12), 94000
	a.brought(a.owner, file, map[int]string{0: "category:bank-fees", 1: "skip"})
	assertText(t, "one was left out", a.explained(itau), "explain 95000 94000 1000 hint_bank; only_bank Outra -1000")
	line := a.asked(a.owner, itau, "bring").Fields[0].Options[0].Value
	a.resolve(a.owner, itau, "bring", url.Values{"line": {line}, "answer_0": {"category:bank-fees"}}).AssertPropCount("errors", 0)
	assertText(t, "then", a.checked(itau), "finance.account.check_same")
	a.open(a.owner, itau+"/asks/bring").AssertNotFound()
}

func TestWhatChangedAfterACheck(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	rent := a.newEntry(a.owner, spent(itau, "Aluguel", "300", "rent", url.Values{"paid_on": {monthBack(1, 10)}}))
	a.compareWith(itau, monthBack(1, 15), "700")
	edit := func(amount string) {
		a.form(a.owner, "PUT", rent, spent(itau, "Aluguel", amount, "rent", url.Values{"paid_on": {monthBack(1, 10)}}))
	}
	edit("350")
	edit("320")
	assertText(t, "the amount", a.explained(itau), "explain 68000 70000 2000; changed Aluguel -32000")
	a.presses(itau, "Aluguel", "revert", nil)
	assertText(t, "back", a.checked(itau), "finance.account.check_same")

	// A new one of that time, which is right: the difference is somewhere else.
	a.newEntry(a.owner, spent(itau, "Esquecida", "20", "rent", url.Values{"paid_on": {monthBack(1, 9)}}))
	assertText(t, "a new one", a.explained(itau), "explain 68000 70000 2000; changed Esquecida -2000")
	a.resolve(a.owner, itau, "accept", url.Values{}).AssertPropCount("errors", 0)
	assertText(t, "accepted", a.explained(itau), "explain 68000 70000 2000 hint_here; only_here Aluguel -30000 Esquecida -2000")
	a.open(a.owner, itau+"/asks/accept").AssertNotFound()
}

func TestWhoReadsWhereADifferenceComesFrom(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	pay := a.newEntry(a.owner, spent(itau, "Salário da Bia", "500", "salaries", url.Values{"paid_on": {monthBack(1, 10)}}))
	a.compareWith(itau, monthBack(1, 15), "900")
	bia := a.limited("bia", "all")
	a.allow("Team member", "finance.read", "finance.write", "finance.results")
	page := a.open(bia, itau+"?tab=checks").AssertOK()
	if panels := page.Prop[[]sdk.Panel]("record.panels"); len(panels) != 1 {
		t.Errorf("who may not see salaries reads %d panels", len(panels))
	}
	for _, path := range []string{itau + "/asks/bring", itau + "/asks/accept", pay + "/asks/mark", pay + "/asks/fix", pay + "/asks/revert"} {
		a.open(bia, path).AssertNotFound()
	}
}
