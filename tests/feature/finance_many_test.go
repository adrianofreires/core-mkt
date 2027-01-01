package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

// pooled are the parts that a movement may have, by the start of their names.
func (a *agencyTeam) pooled(file sdk.StatementFile) map[string]sdk.StatementPart {
	a.t.Helper()
	answer := a.statement(a.owner, "/pool", map[string]any{"file": file})
	if answer.Pool == nil {
		a.t.Fatalf("there is no pool: %+v", answer.Refused)
	}
	all := map[string]sdk.StatementPart{}
	for _, one := range answer.Pool.Parts {
		all[one.Text] = one
	}

	return all
}

func severalOf(s sdk.StatementSeveral, parts ...sdk.StatementPart) string {
	for _, one := range parts {
		s.Parts = append(s.Parts, one.Value)
	}

	return s.Answer()
}

// undone takes a statement back, and nothing stays.
func (a *agencyTeam) undone(id string) {
	a.t.Helper()
	if left := a.statement(a.owner, "/undo", map[string]any{"id": id}).Left; len(left) != 0 {
		a.t.Errorf("it left %+v", left)
	}
}

func (a *agencyTeam) refusedStatement(file sdk.StatementFile, answers map[int]string) {
	a.t.Helper()
	if got := a.statement(a.owner, "", map[string]any{"id": sdk.NewID(), "file": file, "answers": answers}); got.ID != "" || got.Refused.Message == "" {
		a.t.Errorf("it took %v", answers)
	}
}

func TestOneMovementPaysManyInvoices(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	sol, lua := a.newClient(a.owner, "Padaria Sol"), a.newClient(a.owner, "Oficina Lua")
	month := monthBack(1, 1)[:7]
	due := url.Values{"due_on": {monthBack(1, 10)}}
	site := a.newInvoice(a.owner, billed(sol, itau, "Site", "1000", due))
	held := a.newInvoice(a.owner, billed(sol, itau, "Social", "2000", url.Values{"withheld": {"1.5"}, "due_on": {monthBack(1, 10)}}))
	a.newInvoice(a.owner, billed(sol, itau, "Ads", "500", due))
	a.newInvoice(a.owner, billed(lua, itau, "Loja", "700", due))
	profit := a.profit(month)

	// The name in the text and a sum that closes in one way: 1000 + 1970.
	file := moved(itau, monthBack(1, 10)+" 297000 TED PADARIA SOL LTDA")
	reading, says := a.compared(a.owner, file)
	assertText(t, "the suggestion", says, fmt.Sprintf("new many:invoice:%s@100000,invoice:%s@197000 why_many", idIn(site), idIn(held)))
	if len(reading.Lines[0].Parts) != 2 {
		t.Errorf("the parts are %+v", reading.Lines[0].Parts)
	}
	id, said := a.brought(a.owner, file, map[int]string{0: reading.Lines[0].Answer})
	assertText(t, "what it did", said, "paid 2")
	a.assertBalances("Itaú 297000 BRL")
	if got := a.profit(month); got != profit {
		t.Errorf("the profit went from %d to %d", profit, got)
	}
	assertText(t, "the tax", a.foot(held), "total 200000, received 197000, tax_held 3000")
	_, says = a.compared(a.owner, file)
	assertText(t, "the same file", says, "known")
	a.undone(id)
	a.assertBalances("Itaú 0 BRL")

	// Many clients in one payment, and the payment service kept a part. Each one loses what is fair.
	file = moved(itau, monthBack(1, 10)+" 359000 PAGAMENTOS")
	_, says = a.compared(a.owner, file)
	assertText(t, "nobody is named", says, "new")
	pool := a.pooled(file)
	part := func(name string) sdk.StatementPart {
		t.Helper()
		for text, one := range pool {
			if strings.HasPrefix(text, name) {
				return one
			}
		}
		t.Fatalf("%q is not in %v", name, pool)

		return sdk.StatementPart{}
	}
	all := []sdk.StatementPart{part("Invoice 1,"), part("Invoice 2,"), part("Invoice 4,")}
	a.refusedStatement(file, map[int]string{0: severalOf(sdk.StatementSeveral{}, all...)})
	a.refusedStatement(file, map[int]string{0: severalOf(sdk.StatementSeveral{Less: "late"}, all...)})
	a.refusedStatement(file, map[int]string{0: severalOf(sdk.StatementSeveral{Less: "open", Which: part("Invoice 3,").Value}, all...)})
	a.refusedStatement(file, map[int]string{0: severalOf(sdk.StatementSeveral{Less: "fee"}, all[0], all[0], all[1], all[2])})
	id, _ = a.brought(a.owner, file, map[int]string{0: severalOf(sdk.StatementSeveral{Less: "fee"}, all...)})
	a.assertBalances("Itaú 359000 BRL")
	if got := a.profit(month); got != profit-8000 {
		t.Errorf("the profit went from %d to %d, and only the fee is new", profit, got)
	}
	a.undone(id)

	// The client still owes a part of one, and sent something else with the payment of another.
	open := severalOf(sdk.StatementSeveral{Less: "open", Which: all[1].Value}, all...)
	id, _ = a.brought(a.owner, file, map[int]string{0: open})
	assertText(t, "who owes", a.foot(held), "total 200000, received 189000, left 11000, will_hold -3000, to_come 8000")
	a.undone(id)
	id, said = a.brought(a.owner, file, map[int]string{0: severalOf(sdk.StatementSeveral{More: "category:other-revenue"}, all[0], all[1])})
	assertText(t, "with a new one", said, "made 1, paid 2")
	a.assertBalances("Itaú 359000 BRL")
	a.undone(id)
	a.assertBalances("Itaú 0 BRL")
	if got := a.profit(month); got != profit {
		t.Errorf("the profit is %d and not %d", got, profit)
	}
}

func TestManyMovementsPayOneInvoice(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	sol := a.newClient(a.owner, "Padaria Sol")
	site := a.newInvoice(a.owner, billed(sol, itau, "Site", "1000", url.Values{"due_on": {monthBack(1, 20)}}))
	file := moved(itau, monthBack(1, 15)+" 50000 PIX PADARIA SOL", monthBack(1, 10)+" 50000 PIX PADARIA SOL")
	reading, says := a.compared(a.owner, file)
	half := "new owing:" + idIn(site) + "@50000 why_halves"
	assertText(t, "the two halves", says, half+", "+half)
	id, said := a.brought(a.owner, file, map[int]string{0: reading.Lines[0].Answer, 1: reading.Lines[1].Answer})
	assertText(t, "what it did", said, "paid 2")
	assertText(t, "the invoice", a.foot(site), "total 100000, received 100000")
	a.undone(id)

	// More than the invoice is never a payment of it.
	file = moved(itau, monthBack(1, 10)+" 60000 PIX PADARIA SOL", monthBack(1, 15)+" 50000 PIX PADARIA SOL")
	_, says = a.compared(a.owner, file)
	assertText(t, "too much", says, "new why_owes, new why_owes")
	a.refusedStatement(file, map[int]string{0: "owing:" + idIn(site) + "@40000", 1: "owing:" + idIn(site) + "@50000"})
}

func TestOneMovementPaysManyExpenses(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "5000 BRL")
	owed := func(title, amount string) string {
		return a.newEntry(a.owner, unpaid(itau, title, amount, "software", 0, url.Values{"belongs": {monthBack(1, 1)}, "due_on": {monthBack(1, 10)}}))
	}
	hosting, design := owed("Hosting", "300"), owed("Design", "200")
	month := monthBack(1, 1)[:7]
	profit := a.profit(month)
	file := moved(itau, monthBack(1, 10)+" -45000 PAGAMENTO LOTE")
	_, says := a.compared(a.owner, file)
	assertText(t, "an open expense is never guessed", says, "new")
	pool := a.pooled(file)
	id, said := a.brought(a.owner, file, map[int]string{0: severalOf(sdk.StatementSeveral{Less: "open", Which: pool["Design"].Value}, pool["Hosting"], pool["Design"])})
	assertText(t, "what it did", said, "paid 2")
	a.assertBalances("Itaú 455000 BRL")
	if got := a.profit(month); got != profit {
		t.Errorf("the profit went from %d to %d", profit, got)
	}
	a.undone(id)
	a.assertBalances("Itaú 500000 BRL")
	if got := a.pooled(file); len(got) != 2 || got["Design"].Amount != 20000 {
		t.Errorf("after the undo there are %+v", got)
	}

	// Registered by hand on the same day: nothing is paid twice, and deleting one asks about the movement again.
	a.pays(a.owner, hosting, url.Values{"paid_on": {monthBack(1, 10)}})
	a.pays(a.owner, design, url.Values{"paid_on": {monthBack(1, 10)}})
	file = moved(itau, monthBack(1, 10)+" -50000 PAGAMENTO LOTE")
	reading, says := a.compared(a.owner, file)
	if !strings.HasPrefix(says, "new many:paid:") || !strings.HasSuffix(says, " why_many_recorded") {
		t.Fatalf("the line is %q", says)
	}
	_, said = a.brought(a.owner, file, map[int]string{0: reading.Lines[0].Answer})
	assertText(t, "what it did", said, "linked 2")
	a.assertBalances("Itaú 450000 BRL")
	a.form(a.owner, http.MethodDelete, hosting, nil)
	_, says = a.compared(a.owner, file)
	assertText(t, "without one of them", says, "new")
}

func TestTheReasonsOfManyInvoices(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	sol := a.newClient(a.owner, "Padaria Sol")
	late := url.Values{"due_on": {monthBack(1, 5)}, "fine": {"2"}}
	first := a.newInvoice(a.owner, billed(sol, itau, "Site", "1000", late))
	second := a.newInvoice(a.owner, billed(sol, itau, "Ads", "500", late))
	// Nobody paid the fine of 30, and the clients owe nothing more.
	file := moved(itau, monthBack(1, 8)+" 150000 PIX")
	value := func(invoice, amount string) string { return "invoice:" + idIn(invoice) + "@" + amount }
	both := []string{value(first, "102000"), value(second, "51000")}
	id, _ := a.brought(a.owner, file, map[int]string{0: sdk.StatementSeveral{Parts: both, Less: "late"}.Answer()})
	assertText(t, "without the fine", a.foot(first), "total 100000, received 100000")
	a.undone(id)
	a.refusedStatement(file, map[int]string{0: sdk.StatementSeveral{Parts: both, Less: "early"}.Answer()})
	a.refusedStatement(file, map[int]string{0: sdk.StatementSeveral{Parts: []string{value(first, "100000"), both[1]}, Less: "fee"}.Answer()})

	// The discount of both, for who pays on time.
	early := url.Values{"due_on": {monthBack(1, 20)}, "discount": {"10"}}
	third := a.newInvoice(a.owner, billed(sol, itau, "Logo", "300", early))
	fourth := a.newInvoice(a.owner, billed(sol, itau, "Post", "200", early))
	file = moved(itau, monthBack(1, 15)+" 45000 PIX")
	a.brought(a.owner, file, map[int]string{0: sdk.StatementSeveral{Parts: []string{value(third, "30000"), value(fourth, "20000")}, Less: "early"}.Answer()})
	assertText(t, "on time", a.foot(third), "total 30000, received 27000, discounted 3000")
}

func TestWhatOneMovementPaidStaysTogether(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	owed := func(title, amount string) string {
		return a.newEntry(a.owner, unpaid(itau, title, amount, "software", 0, url.Values{"due_on": {monthBack(1, 10)}}))
	}
	owed("Hosting", "300")
	owed("Design", "200")
	file := moved(itau, monthBack(1, 10)+" -45000 LOTE")
	pool := a.pooled(file)
	id, _ := a.brought(a.owner, file, map[int]string{0: severalOf(sdk.StatementSeveral{Less: "open", Which: pool["Design"].Value}, pool["Hosting"], pool["Design"])})
	// Somebody pays the rest, so the whole movement stays.
	for _, row := range a.open(a.owner, payablesPath).AssertOK().Prop[[]sdk.Row]("list.rows") {
		a.pays(a.owner, financePath+"/"+row.ID, url.Values{"paid_on": {monthBack(1, 12)}})
	}
	a.assertBalances("Itaú 50000 BRL")
	left := a.statement(a.owner, "/undo", map[string]any{"id": id}).Left
	if len(left) != 1 || len(left[0].Names) != 2 {
		t.Errorf("it left %+v", left)
	}
	a.assertBalances("Itaú 50000 BRL")
	_, says := a.compared(a.owner, file)
	assertText(t, "the movement", says, "known")
}
