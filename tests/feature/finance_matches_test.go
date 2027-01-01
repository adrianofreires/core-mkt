package feature_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

// choicesOf are the answers of a line about invoices, such as "owing 5000, fee 5000".
func choicesOf(line sdk.StatementMatch) string {
	all := []string{}
	for _, option := range line.Options {
		kind, rest, _ := strings.Cut(option.Value, ":")
		_, missing, _ := strings.Cut(rest, "@")
		all = append(all, kind+" "+missing)
	}

	return strings.Join(all, ", ")
}

func TestTheStatementFindsTheInvoices(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	sol, lua := a.newClient(a.owner, "Padaria Sol"), a.newClient(a.owner, "Oficina Lua")
	month := monthBack(1, 1)[:7]
	due := url.Values{"due_on": {monthBack(1, 10)}}
	site := a.newInvoice(a.owner, billed(sol, itau, "Site", "1000", due))
	held := a.newInvoice(a.owner, billed(sol, itau, "Social", "2000", url.Values{"withheld": {"1.5"}}))
	ads := a.newInvoice(a.owner, billed(lua, itau, "Ads", "500", due))
	done := a.newInvoice(a.owner, billed(lua, itau, "Logo", "300", due))
	a.getsPaid(done, monthBack(1, 9), "290", url.Values{"rest": {"kept"}, "who": {"fee"}})
	profit := a.profit(month)

	file := moved(itau, monthBack(1, 9)+" 29000 PIX OFICINA LUA", monthBack(1, 10)+" 100000 PIX RECEBIDO 81", monthBack(1, 11)+" 197000 TED PADARIA SOL LTDA",
		monthBack(1, 12)+" 47500 PIX LUA OFICINA", monthBack(1, 12)+" 12345 PIX DE OUTRA PESSOA")
	reading, says := a.compared(a.owner, file)
	exact := func(invoice, missing string) string { return "invoice:" + idIn(invoice) + "@" + missing }
	if !strings.HasPrefix(says, "there receipt:") || !strings.HasSuffix(says, fmt.Sprintf(", new %s why_invoice, new %s why_invoice_tax, new why_owes, new", exact(site, "0"), exact(held, "3000"))) {
		t.Fatalf("the lines are %q", says)
	}
	assertText(t, "less than what was due", choicesOf(reading.Lines[3]), "owing 2500, fee 2500, tax 2500, forgiven 2500")
	assertText(t, "a stranger", choicesOf(reading.Lines[4]), "")

	answers := map[int]string{0: reading.Lines[0].Answer, 1: reading.Lines[1].Answer, 2: reading.Lines[2].Answer, 3: "fee:" + idIn(ads) + "@2500"}
	id, said := a.brought(a.owner, file, answers)
	assertText(t, "what it did", said, "paid 3, linked 1")
	a.assertBalances("Itaú 373500 BRL") // 290 + 1000 + 1970 + 475.
	if got := a.profit(month); got != profit-2500 {
		t.Errorf("the profit went from %d to %d, and only the fee is new", profit, got)
	}
	assertText(t, "what nobody paid", a.invoices(a.owner, "?tab=late"), "")
	assertText(t, "with the fee", a.foot(ads), "total 50000, received 47500, fee_kept 2500")
	_, says = a.compared(a.owner, file)
	assertText(t, "the same file", says, "known, known, known, known, new")

	// Back to what there was. The payment that somebody registered by hand stays.
	if left := a.statement(a.owner, "/undo", map[string]any{"id": id}).Left; len(left) != 0 {
		t.Errorf("it left %+v", left)
	}
	a.assertBalances("Itaú 29000 BRL")
	if got := a.profit(month); got != profit {
		t.Errorf("the profit is %d and not %d", got, profit)
	}
	_, again := a.compared(a.owner, file)
	if !strings.HasPrefix(again, "there receipt:") || strings.Count(again, "invoice:") != 2 {
		t.Errorf("after the undo it says %q", again)
	}
}

func TestTheStatementNeverGuessesAnInvoice(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	sol, lua := a.newClient(a.owner, "Padaria Sol"), a.newClient(a.owner, "Oficina Lua")
	late := url.Values{"fine": {"2"}, "due_on": {monthBack(1, 10)}}
	first := a.newInvoice(a.owner, billed(sol, itau, "Site", "1000", late))
	a.newInvoice(a.owner, billed(lua, itau, "Loja", "1000", late))

	// Two clients owe the same, and the text names nobody. With a name, there is one answer.
	file := moved(itau, monthBack(1, 9)+" 100000 PIX RECEBIDO")
	reading, says := a.compared(a.owner, file)
	assertText(t, "of whom it is", says, "new why_which")
	assertText(t, "both", choicesOf(reading.Lines[0]), "invoice 0, invoice 0")
	_, says = a.compared(a.owner, moved(itau, monthBack(1, 9)+" 100000 PIX PADARIA SOL"))
	assertText(t, "with a name", says, "new invoice:"+idIn(first)+"@0 why_invoice")

	// Late, without the fine: somebody says whether the client still owes it.
	file = moved(itau, monthBack(1, 15)+" 100000 PIX PADARIA SOL")
	reading, says = a.compared(a.owner, file)
	assertText(t, "without the fine", says, "new why_owes")
	assertText(t, "about the fine", choicesOf(reading.Lines[0]), "owing 2000, forgiven 2000, owing 2000, forgiven 2000")

	// Somebody registers it on the page before the person confirms.
	a.getsPaid(first, monthBack(1, 15), "1000", url.Values{"rest": {"forgiven"}})
	refused := a.statement(a.owner, "", map[string]any{"id": sdk.NewID(), "file": file, "answers": map[int]string{0: "forgiven:" + idIn(first) + "@2000"}}).Refused
	if refused.Message == "" {
		t.Error("the same money entered twice")
	}
	a.assertBalances("Itaú 100000 BRL")

	// Whoever writes money of this client by hand hears that an invoice waits.
	page := a.form(a.owner, "POST", financePath, spent(itau, "PIX da Lua", "1000", "", url.Values{"kind": {"in"}, "category_in": {"projects"}, "client": {idIn(lua)}})).AssertPropCount("errors", 0)
	if !strings.Contains(page.Body, "has not paid Invoice 2 yet") {
		t.Error("nobody said that the client has an open invoice")
	}
}
