package feature_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

// checked is how the list says that the accounts are beside their banks.
func (a *agencyTeam) checked(account string) string {
	a.t.Helper()
	for _, row := range a.open(a.owner, accountsPath).AssertOK().Prop[[]sdk.Row]("list.rows") {
		if row.ID == idIn(account) {
			return row.Cells[1].Label + row.Cells[1].Text
		}
	}

	return "no row"
}

func (a *agencyTeam) compareWith(account, day, bank string) {
	a.t.Helper()
	a.resolve(a.owner, account, "check", url.Values{"day": {day}, "bank": {bank + " BRL"}}).AssertPropCount("errors", 0)
}

func TestUntilWhenAnAccountIsChecked(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	day := monthBack(1, 15)
	assertText(t, "at first", a.checked(itau), "finance.account.check_never")
	rent := a.newEntry(a.owner, spent(itau, "Aluguel", "300", "rent", url.Values{"paid_on": {monthBack(1, 10)}}))

	// The bank has less, until somebody finds what was missing.
	a.compareWith(itau, day, "650")
	assertText(t, "with a difference", a.checked(itau), "finance.account.check_apart")
	fee := a.newEntry(a.owner, spent(itau, "Tarifa", "50", "bank-fees", url.Values{"paid_on": {monthBack(1, 12)}}))
	assertText(t, "once it is here", a.checked(itau), "finance.account.check_same")
	a.form(a.owner, http.MethodDelete, fee, nil)
	assertText(t, "and apart again", a.checked(itau), "finance.account.check_apart")

	// Equal, and then somebody changes what was checked.
	a.compareWith(itau, day, "700")
	assertText(t, "the same", a.checked(itau), "finance.account.check_same")
	a.newEntry(a.owner, spent(itau, "Depois", "10", "bank-fees", url.Values{"paid_on": {monthBack(1, 16)}}))
	assertText(t, "a later day", a.checked(itau), "finance.account.check_same")
	a.form(a.owner, http.MethodDelete, rent, nil)
	assertText(t, "an older day", a.checked(itau), "finance.account.check_changed")
	if page := a.open(a.owner, itau+"?tab=checks").AssertOK(); len(page.Prop[[]sdk.Banner]("record.banners")) != 1 || len(page.Prop[[]sdk.GridLine]("record.panels.2.table.rows")) != 2 {
		t.Error("the page of the account does not say it")
	}

	// A day that is not over: what moves later on it is no mistake, and a change before it is.
	a.compareWith(itau, inDays(0), "990")
	a.newEntry(a.owner, spent(itau, "Café", "5", "bank-fees", url.Values{"paid_on": {inDays(0)}}))
	assertText(t, "later today", a.checked(itau), "finance.account.check_same")
	a.newEntry(a.owner, spent(itau, "Esquecido", "5", "bank-fees", url.Values{"paid_on": {monthBack(1, 20)}}))
	assertText(t, "before today", a.checked(itau), "finance.account.check_changed")

	a.refuses(a.resolve(a.owner, itau, "check", url.Values{"day": {inDays(1)}, "bank": {"1 BRL"}}), "day", "")
	for _, wrong := range []url.Values{{"day": {inDays(1)}, "bank": {"1 BRL"}}, {"day": {"2001-01-01"}, "bank": {"1 BRL"}}, {"day": {day}, "bank": {"1 USD"}}, {"day": {day}}} {
		if got := a.resolve(a.owner, itau, "check", wrong).Prop[map[string]string]("errors"); len(got) == 0 {
			t.Errorf("it took %v", wrong)
		}
	}
}

func TestAStatementChecksItsAccount(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	day := monthBack(1, 12)
	file := moved(itau, monthBack(1, 10)+" -5000 Tarifa", monthBack(1, 11)+" -1000 Outra")
	file.BalanceOn, file.Balance = day, 94000
	id, said := a.brought(a.owner, file, map[int]string{0: "category:bank-fees"})
	assertText(t, "what it did", said, "made 1, apart <nil>")
	assertText(t, "one is missing", a.checked(itau), "finance.account.check_apart")
	_, said = a.brought(a.owner, file, map[int]string{1: "category:bank-fees"})
	assertText(t, "then", said, "made 1, same <nil>")
	assertText(t, "all of it", a.checked(itau), "finance.account.check_same")
	a.undone(id)
	assertText(t, "without the first", a.checked(itau), "finance.account.check_changed")
}

func TestWhoMayCheckAnAccount(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	a.compareWith(itau, monthBack(1, 15), "900")
	bia := a.limited("bia", "all")
	a.allow("Team member", "finance.read", "finance.results")
	page := a.open(bia, itau).AssertOK()
	page.AssertPropMissing("record.turns")
	a.open(bia, itau+"/asks/check").AssertNotFound()
	// With a part of the agency, the balance would be wrong, and so would be a difference.
	a.allow("Team member", "finance.read", "finance.write", "finance.results")
	a.giveAccess(a.owner, a.member("bia"), a.role("Team member"), "assigned_accounts")
	a.open(bia, itau).AssertNotFound()
}
