package feature_test

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

// An invoice without any work brings back what the agency spent for a client, and never counts for the profit.
func TestAnInvoiceOfOnlyTheMoneyOfTheClient(t *testing.T) {
	a := newFinanceTeam(t)
	itau, _ := a.newAccount("Itaú", "1000 BRL"), a.newAccount("Abroad", "0 USD")
	sol := a.newClient(a.owner, "Sol")
	page := moneyPath + "/" + idIn(sol)
	a.newEntry(a.owner, sentBy(sol, itau, "100"))
	a.newEntry(a.owner, spent(itau, "Anúncios", "250", "client-ads", url.Values{"client": {idIn(sol)}}))

	charges := func() *sdk.Turn {
		t.Helper()
		for _, banner := range a.open(a.owner, page).Prop[[]sdk.Banner]("record.banners") {
			for _, turn := range banner.Turns {
				return &turn
			}
		}

		return nil
	}
	if turn := charges(); turn == nil || turn.Href != invoicesPath+"/new?charges=client&client="+idIn(sol) {
		t.Fatalf("the page offers %+v", turn)
	}

	// The form comes filled in with what is missing, in the account where it left.
	sent := url.Values{}
	for _, field := range a.open(a.owner, invoicesPath+"/new?charges=client&client="+idIn(sol)).AssertOK().Prop[[]sdk.Field]("fields") {
		if field.When == "" || field.When == "charges" && slices.Contains(field.Is, "client") {
			sent[field.Name] = field.Value
		}
	}
	if sent.Get("only") != "150.00" || sent.Get("account") != idIn(itau) || sent.Get("title") == "" || sent.Has("category") {
		t.Fatalf("the form has %v", sent)
	}
	sent.Set("due_on", inDays(5))
	invoice := a.newInvoice(a.owner, sent)
	if charges() != nil {
		t.Error("the page offers to charge twice")
	}
	assertText(t, "what it waits for", a.bannersOf(a.owner, page), "client_money.is_ours_coming")
	assertText(t, "the turns", a.turnsOf(a.owner, invoice), "receive due repeat fiscal void")

	// Somebody changes the amount, and no field asks about work.
	edit := url.Values{"client": {idIn(sol)}, "title": {"Anúncios"}, "account": {idIn(itau)}, "only": {"160"}, "only_category": {"client-ads"}}
	for _, field := range a.open(a.owner, invoice+"/edit").AssertOK().Prop[[]sdk.Field]("fields") {
		if slices.Contains([]string{"charges", "amount", "category", "belongs", "theirs", "withheld", "discount"}, field.Name) {
			t.Errorf("the form asks for %s", field.Name)
		}
	}
	a.form(a.owner, "PUT", invoice, edit).AssertPropCount("errors", 0)
	edit.Set("only", "150")
	a.form(a.owner, "PUT", invoice, edit).AssertPropCount("errors", 0)

	a.getsPaid(invoice, inDays(0), "150", nil)
	assertText(t, "the clients", a.entrusted(a.owner), "even Sol 25000BRL 25000BRL 0BRL")
	a.assertBalances("Abroad 0 USD, Itaú 100000 BRL")
	if says := sumLines(a.finances(a.owner, nil).Statements[0]); !strings.HasSuffix(says, " 0") || !strings.HasPrefix(says, "revenue 0,") {
		t.Errorf("the profit has %q", says)
	}

	// In parts, and with no amount.
	sent.Set("only", "0.01")
	sent.Set("parts", "2")
	a.form(a.owner, "POST", invoicesPath, sent).AssertPropCount("errors", 1)
	sent.Set("only", "")
	a.form(a.owner, "POST", invoicesPath, sent).AssertPropCount("errors", 1)
	sent.Set("only", "101")
	a.newInvoice(a.owner, sent)
	assertText(t, "the parts", a.invoices(a.owner, "?tab=open"), "Expenses that the agency paid for you, 1 of 2 5050 is_open, Expenses that the agency paid for you, 2 of 2 5050 is_open")
}

// A contract may have a month of ads alone.
func TestAContractThatChargesOnlyTheMoneyOfTheClient(t *testing.T) {
	a := newFinanceTeam(t)
	a.newAccount("Itaú", "0 BRL")
	client := a.newClient(a.owner, "Sol")
	ads := monthlyLine("Ads budget", 1000_00)
	ads.Money = sdk.MoneyOthers
	_, _, now := a.signedContract(client, "Ads", url.Values{"deal": {dealOf(nil, ads)}})
	page := a.prepared(now[:8] + "01")
	if len(page.Items) != 1 || page.Items[0].Blocked != nil || len(page.Items[0].Fields) != 3 {
		t.Fatalf("got %+v", page.Items)
	}
	assertText(t, "the lines", readyLines(page.Items[0]), "from only_theirs")
	a.confirm(a.owner, page.Month, sdk.ReadyMake, page.Items, nil).AssertOK()
	if all := a.invoices(a.owner, "?tab=all"); !strings.Contains(all, " 100000 is_") {
		t.Errorf("the invoices are %q", all)
	}
	if says := sumLines(a.finances(a.owner, nil).Statements[0]); !strings.HasPrefix(says, "revenue 0,") {
		t.Errorf("the profit has %q", says)
	}
}
