package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

func TestMoneyThatGoesBackToAClient(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	sol := a.newClient(a.owner, "Padaria Sol")
	month := monthBack(1, 1)[:7]
	site := a.newInvoice(a.owner, billed(sol, itau, "Site", "1000", url.Values{"theirs": {"500"}}))
	a.open(a.owner, site+"/asks/refund").AssertNotFound() // Nothing came yet.
	a.getsPaid(site, monthBack(1, 9), "1470", url.Values{"rest": {"kept"}, "who": {"fee"}})
	back := func(amount, part string) url.Values {
		return url.Values{"day": {monthBack(1, 20)}, "amount": {amount}, "part": {part}, "reason": {"Two posts less"}}
	}

	// The client paid 1000 for the work, also what the bank kept of it, and 500 that were never revenue.
	a.refuses(a.resolve(a.owner, site, "refund", back("100", "")), "part", "Choose one")
	a.refuses(a.resolve(a.owner, site, "refund", back("1000.01", "work")), "amount", "cannot be larger")
	a.refuses(a.resolve(a.owner, site, "refund", back("500.01", "theirs")), "amount", "cannot be larger")
	a.resolve(a.owner, site, "refund", back("200", "work")).AssertPropCount("errors", 0)
	a.resolve(a.owner, site, "refund", back("50", "theirs")).AssertPropCount("errors", 0)
	a.refuses(a.resolve(a.owner, site, "refund", back("800.01", "work")), "amount", "cannot be larger")

	a.assertBalances("Itaú 122000 BRL")
	if got := a.profit(month); got != 100000-3000-20000 {
		t.Errorf("the profit is %d", got)
	}
	a.finances(a.owner, url.Values{"month": {month}, "by": {"money"}}) // Every sum closes there too.
	assertText(t, "the account of the invoice", a.foot(site), "total 150000, received 147000, fee_kept 3000, given_back -25000")
	assertText(t, "it owes nothing again", a.invoices(a.owner, "?tab=paid"), "Site 150000 is_returned_partly")
	flow := ""
	for _, one := range a.finances(a.owner, url.Values{"month": {month}}).Statements {
		flow += sumLines(one)
	}
	if !strings.Contains(flow, "flow_back 20000") {
		t.Errorf("what went out is %q", flow)
	}

	// The category and the month of the invoice are also those of what went back.
	a.form(a.owner, "PUT", site, url.Values{"title": {"Blog"}, "account": {idIn(itau)}, "category": {"projects"}, "theirs_category": {"client-ads"}, "belongs": {monthBack(2, 1)}, "due_on": {monthBack(1, 10)}}).AssertPropCount("errors", 0)
	if before, now := a.profit(monthBack(2, 1)[:7]), a.profit(month); before != 77000 || now != 0 {
		t.Errorf("the profits are %d and %d", before, now)
	}

	// A payment stays while the agency gave it back. Then everything can be undone.
	undo := func(at int) url.Values {
		for _, field := range a.asked(a.owner, site, "unreceive").Fields {
			if field.Name == "receipt" {
				return url.Values{"receipt": {field.Options[at].Value}}
			}
		}

		return nil
	}
	a.refuses(a.resolve(a.owner, site, "unreceive", undo(2)), "receipt", "Undo the refund first")
	a.resolve(a.owner, site, "unreceive", undo(0)).AssertPropCount("errors", 0)
	a.resolve(a.owner, site, "unreceive", undo(0)).AssertPropCount("errors", 0)
	a.assertBalances("Itaú 147000 BRL")
	a.resolve(a.owner, site, "unreceive", undo(0)).AssertPropCount("errors", 0)
	a.assertBalances("Itaú 0 BRL")
	assertText(t, "at the end", a.invoices(a.owner, "?tab=late"), "Blog 150000 is_late")
}

func TestARefundInTheStatement(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	sol := a.newClient(a.owner, "Padaria Sol")
	site := a.newInvoice(a.owner, billed(sol, itau, "Site", "1000", nil))
	file := moved(itau, monthBack(1, 9)+" 100000 PIX PADARIA SOL")
	reading, _ := a.compared(a.owner, file)
	id, _ := a.brought(a.owner, file, map[int]string{0: reading.Lines[0].Answer})
	a.resolve(a.owner, site, "refund", url.Values{"day": {monthBack(1, 20)}, "amount": {"100"}, "reason": {"Two posts less"}}).AssertPropCount("errors", 0)

	// What left the bank is the refund that somebody registered.
	if _, says := a.compared(a.owner, moved(itau, monthBack(1, 20)+" -10000 PIX ENVIADO")); !strings.HasPrefix(says, "there ") {
		t.Errorf("the line is %q", says)
	}
	// The statement does not take back a payment that went back to the client.
	if said := a.json(a.owner, statementPath+"/undo", map[string]any{"id": id}).AssertStatus(http.StatusUnprocessableEntity).Body; !strings.Contains(fmt.Sprint(said), "Invoice 1 has a refund") {
		t.Errorf("it says %v", said)
	}
	a.assertBalances("Itaú 90000 BRL")
}

func TestWhoOwesTheAgency(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	sol, lua := a.newClient(a.owner, "Padaria Sol"), a.newClient(a.owner, "Oficina Lua")
	a.newInvoice(a.owner, billed(sol, itau, "Site", "100", nil))
	a.newInvoice(a.owner, billed(lua, itau, "Logo", "500", url.Values{"due_on": {monthBack(1, 12)}}))
	a.newInvoice(a.owner, billed(sol, itau, "Blog", "200", nil))

	var late *sdk.Statement
	for _, one := range a.finances(a.owner, nil).Statements {
		if one.Label.Key == "finance.sums.debtors" {
			late = &one
		}
	}
	if late == nil || len(late.Lines) != 3 || late.Lines[0].Text != "Oficina Lua" || late.Lines[1].Amount != 30000 || late.Lines[2].Amount != 80000 {
		t.Fatalf("who owes is %+v", late)
	}
	rows := a.open(a.owner, late.Lines[1].Go.Href).AssertOK().Prop[[]sdk.Row]("list.rows")
	if len(rows) != 2 {
		t.Errorf("the list of who owes two has %d", len(rows))
	}
}
