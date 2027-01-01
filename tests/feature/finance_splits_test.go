package feature_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

func inParts(count string, more url.Values) url.Values {
	fields := url.Values{"repeat": {"parts"}, "splits": {count}}
	for name, value := range more {
		fields[name] = value
	}

	return fields
}

func TestAnExpenseInParts(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	first := a.newEntry(a.owner, waits(itau, "Câmera", "100", "equipment", "2090-01-31", inParts("3", url.Values{"supplier": {"Loja Sol"}, "belongs": {monthBack(0, 1)}, "note": {"<p>Só na primeira</p>"}})))
	paths, says := a.times(a.owner, "Câmera")
	assertText(t, "the parts", says, "2090-01-31 -3334 open_out, 2090-02-28 -3333 open_out, 2090-03-31 -3333 open_out")
	if paths[0] != first {
		t.Errorf("the form leads to %s and not to the first part", first)
	}
	if cell := a.fact(a.owner, paths[1], "finance.entry.split"); cell.Text != "2 of 3, R$\u00a0100.00 in all" {
		t.Errorf("the second part says %+v", cell)
	}
	if strings.Contains(a.open(a.owner, paths[1]).Body, "Só na primeira") {
		t.Error("the note went to every part")
	}
	// All of it counts for the profit in the month of the work, and nothing of it has left the account.
	sums := a.finances(a.owner, nil)
	if got := sums.Totals[2].Amount; got != 10000 {
		t.Errorf("the agency has %d to pay", got)
	}

	// One tax invoice is for all of them.
	assertText(t, "without a tax invoice", a.dues(a.owner, "?tab=receipt"), "Câmera (1 of 3) 3334 BRL*")
	a.resolve(a.owner, paths[2], "receipt", url.Values{"supplier_receipt": {"77"}}).AssertPropCount("errors", 0)
	assertText(t, "with one", a.dues(a.owner, "?tab=receipt"), "")
	if cell := a.fact(a.owner, paths[1], "finance.entry.supplier_receipt"); cell.Text != "77" {
		t.Errorf("the second part has the tax invoice %+v", cell)
	}

	// So does the one that somebody writes in the form of a part.
	a.form(a.owner, http.MethodPut, paths[2], waits(itau, "Câmera (3 of 3)", "33.33", "equipment", "2090-03-31", url.Values{"supplier": {"Loja Sol"}, "supplier_receipt": {"88"}})).AssertPropCount("errors", 0)
	if cell := a.fact(a.owner, paths[0], "finance.entry.supplier_receipt"); cell.Text != "88" {
		t.Errorf("the first part has the tax invoice %+v", cell)
	}

	// A part of a part is still of the whole, and does not repeat.
	a.pays(a.owner, paths[0], url.Values{"account": {idIn(itau)}, "amount": {"30"}, "less": {"part"}, "rest_due": {"2090-02-10"}})
	if cell := a.fact(a.owner, paths[1], "finance.entry.split"); cell.Text != "2 of 3, R$\u00a0100.00 in all" {
		t.Errorf("after a payment it says %+v", cell)
	}
	for _, field := range a.open(a.owner, paths[1]+"/edit").AssertOK().Prop[[]sdk.Field]("fields") {
		if field.Name == "repeat" || field.Name == "splits" {
			t.Errorf("a part asks for %s", field.Name)
		}
	}
	a.agenda(moment("2090-03-01", "12:00"))
	if paths, _ := a.times(a.owner, "Câmera"); len(paths) != 4 {
		t.Errorf("there are %d", len(paths))
	}
	a.remove(a.owner, paths[2])
	a.finances(a.owner, nil)
}

// The first part may be the one that the agency paid when it bought.
func TestTheFirstPartIsPaid(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	a.newEntry(a.owner, spent(itau, "Curso", "90", "other-fixed", inParts("3", url.Values{"paid_on": {monthBack(1, 15)}})))
	_, says := a.times(a.owner, "Curso")
	assertText(t, "the parts", says, monthBack(1, 15)+" -3000 paid_out, "+monthBack(0, 15)+" -3000 open_out, "+monthBack(-1, 15)+" -3000 open_out")
	sums := a.finances(a.owner, url.Values{"month": {monthBack(1, 1)}})
	if len(sums.Statements) == 0 {
		t.Error("the month has no statement")
	}

	for name, one := range map[string]struct {
		field  string
		fields url.Values
	}{
		"one part":   {"splits", inParts("1", nil)},
		"too many":   {"splits", inParts("61", nil)},
		"too little": {"splits", inParts("3", url.Values{"amount": {"0.02"}})},
	} {
		res := a.form(a.owner, http.MethodPost, financePath, spent(itau, "x", "90", "other-fixed", one.fields))
		if wrong := res.Prop[map[string]any]("errors"); wrong[one.field] == nil {
			t.Errorf("%s: %v", name, wrong)
		}
	}
}
