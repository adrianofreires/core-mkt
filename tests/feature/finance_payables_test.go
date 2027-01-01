package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/sdk"
)

const payablesPath = financePath + "/payables"

// inDays is a civil date some days from today, on the clock that the tests give to the agency.
func inDays(days int) string { return sdk.AddDays(monthBack(0, 1), days+time.Now().UTC().Day()-1) }

// dues are the lines of what the agency pays, such as "late Aluguel 10000 BRL", with a "*" for those whose tax invoice is missing.
func (a *agencyTeam) dues(browser *laraveltest.Client, query string) string {
	a.t.Helper()
	all := []string{}
	for _, row := range a.open(browser, payablesPath+query).AssertOK().Prop[[]sdk.Row]("list.rows") {
		text := strings.TrimSpace(fmt.Sprintf("%s %s %d %s", row.Group, row.Title, row.Cells[0].Number, row.Cells[0].Text))
		if len(row.Marks) > 0 {
			text += "*"
		}
		all = append(all, text)
	}

	return strings.Join(all, ", ")
}

// dueSums are the sums of the page and its notes, such as "late 100 BRL (1); covered".
func (a *agencyTeam) dueSums(browser *laraveltest.Client) string {
	a.t.Helper()
	page := a.open(browser, payablesPath).AssertOK().Prop[sdk.List]("list")
	all := []string{}
	for _, sum := range page.Sums {
		amounts := []string{}
		for _, one := range sum.Amounts {
			amounts = append(amounts, fmt.Sprintf("%d %s", one.AmountMinor, one.Currency))
		}
		all = append(all, fmt.Sprintf("%s %s (%v)", strings.TrimPrefix(sum.Label, "finance.payables."), strings.Join(amounts, " + "), sum.About.Values["count"]))
	}
	for _, note := range page.Notes {
		all = append(all, strings.TrimSpace(fmt.Sprint(strings.TrimPrefix(note.Key, "finance.payables."), " ", note.Values["currency"])))
	}

	return strings.Join(all, "; ")
}

func unpaid(account, title, amount, category string, days int, more url.Values) url.Values {
	fields := waits(account, title, amount, category, inDays(days), url.Values{"repeat": {""}})
	for name, value := range more {
		fields[name] = value
	}

	return fields
}

func TestWhatTheAgencyHasToPay(t *testing.T) {
	a := newFinanceTeam(t)
	itau, wise := a.newAccount("Itaú", "1000 BRL"), a.newAccount("Wise", "50 USD")
	if got := a.dues(a.owner, "") + a.dueSums(a.owner); got != "" {
		t.Errorf("an empty list says %q", got)
	}
	sol := a.newClient(a.owner, "Padaria Sol")
	late := a.newEntry(a.owner, unpaid(itau, "Edição", "100", "software", -3, url.Values{"supplier": {"  Estúdio   Pixel "}}))
	a.newEntry(a.owner, unpaid(itau, "Aluguel", "300", "rent", 7, url.Values{"supplier": {"Imobiliária"}}))
	a.newEntry(a.owner, unpaid(itau, "Câmera", "400", "equipment", 8, nil))
	a.newEntry(a.owner, unpaid(wise, "Banco de imagens", "60", "software", 0, nil))
	a.newEntry(a.owner, unpaid(itau, "Vai receber", "999", "", 5, url.Values{"kind": {"in"}, "category_in": {"projects"}}))
	a.newInvoice(a.owner, billed(sol, itau, "Site", "500", url.Values{"withheld": {"10"}}))

	page := a.open(a.owner, payablesPath).AssertInertia("RecordList").AssertProp("side", "payables").AssertPropMissing("statement").AssertProp("list.total", 4)
	page.AssertProp("list.groups.0.count", 1).AssertProp("list.groups.1.count", 2).AssertProp("list.groups.2.count", 1).AssertProp("list.rows.0.within", "Estúdio Pixel")
	assertText(t, "the list", a.dues(a.owner, ""), "late Edição 10000 BRL*, soon Banco de imagens 6000 USD, soon Aluguel 30000 BRL, later Câmera 40000 BRL")
	assertText(t, "the late ones", a.dues(a.owner, "?tab=late"), "Edição 10000 BRL*")
	assertText(t, "without a tax invoice", a.dues(a.owner, "?tab=receipt"), "Edição 10000 BRL*")
	assertText(t, "the search by supplier", a.dues(a.owner, "?search=pixel"), "late Edição 10000 BRL*")
	assertText(t, "the sums", a.dueSums(a.owner), "late 10000 BRL (1); soon 6000 USD + 30000 BRL (2); all 6000 USD + 80000 BRL (4); short USD; covered BRL")
	if ids := a.open(a.owner, financePath+"/ids?list=payables").AssertOK().Body; strings.Count(ids, "-") != 4*4 {
		t.Errorf("select all finds %s", ids)
	}
	if sums := a.finances(a.owner, nil); sums.Totals[2].Go == nil || sums.Totals[2].Go.Href != payablesPath {
		t.Errorf("the summary leads to %+v", sums.Totals[2].Go)
	}

	// The form of a new one starts unpaid, and suggests who was there.
	for _, field := range a.open(a.owner, financePath+"/new?list=payables").AssertOK().Prop[[]sdk.Field]("fields") {
		if field.Name == "paid" && field.Value[0] != "no" {
			t.Error("a new one starts as paid")
		}
		if field.Name == "supplier" && (len(field.Options) != 2 || field.Options[0].Text != "Imobiliária") {
			t.Errorf("the form suggests %+v", field.Options)
		}
	}

	// The tax invoice arrives, or somebody says that there is none.
	a.resolve(a.owner, late, "receipt", url.Values{"supplier_receipt": {""}, "no_receipt": {"1"}}).AssertPropCount("errors", 0)
	assertText(t, "one that has none", a.dues(a.owner, "?tab=receipt"), "")
	a.resolve(a.owner, late, "receipt", url.Values{"supplier_receipt": {" 1182 "}, "no_receipt": {"1"}}).AssertPropCount("errors", 0)
	if cell := a.fact(a.owner, late, "finance.entry.supplier_receipt"); cell.Text != "1182" {
		t.Errorf("the tax invoice is %+v", cell)
	}

	a.resolve(a.owner, late, "settle", url.Values{"paid_on": {inDays(0)}, "account": {idIn(itau)}}).AssertPropCount("errors", 0)
	assertText(t, "the paid ones", a.dues(a.owner, "?tab=paid"), "Edição 10000 BRL")
	a.open(a.owner, payablesPath).AssertProp("list.total", 3)
}

// Money that clients sent pays only what the agency spends in the name of each one.
func TestTheMoneyOfTheClientsPaysNothingOfTheAgency(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "100 BRL")
	sol, lua := a.newClient(a.owner, "Padaria Sol"), a.newClient(a.owner, "Oficina Lua")
	a.newEntry(a.owner, spent(itau, "Verba do Sol", "500", "", url.Values{"kind": {"in"}, "category_in": {"client-ads"}, "client": {idIn(sol)}}))
	a.newEntry(a.owner, unpaid(itau, "Aluguel", "100", "rent", 3, nil))
	assertText(t, "what is of the agency", a.dueSums(a.owner), "late  (0); soon 10000 BRL (1); all 10000 BRL (1); covered_theirs BRL")
	a.newEntry(a.owner, unpaid(itau, "Anúncios do Sol", "500", "client-ads", 3, url.Values{"client": {idIn(sol)}}))
	assertText(t, "what the client sent", a.dueSums(a.owner), "late  (0); soon 60000 BRL (2); all 60000 BRL (2); covered_theirs BRL")
	a.newEntry(a.owner, unpaid(itau, "Anúncios da Lua", "1", "client-ads", 3, url.Values{"client": {idIn(lua)}}))
	assertText(t, "another client", a.dueSums(a.owner), "late  (0); soon 60100 BRL (3); all 60100 BRL (3); short_theirs BRL")
}

func TestABillIsWhatTheAgencyPays(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	card := a.newCard("Cartão", itau)
	fields := bought(card, "Câmera", "300", "3", monthBack(0, 1), "equipment")
	fields.Set("supplier", "Loja Sol")
	a.newEntry(a.owner, fields)
	if got := a.dues(a.owner, ""); strings.Count(got, "10000 BRL") != 3 || strings.Contains(got, "Câmera") {
		t.Errorf("the agency pays %q", got)
	}
	assertText(t, "the purchase without a tax invoice", a.dues(a.owner, "?tab=receipt"), "Câmera 30000 BRL*")
	assertText(t, "nothing was paid", a.dues(a.owner, "?tab=paid"), "")
}

func TestWhoSeesWhatTheAgencyPays(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	a.newEntry(a.owner, unpaid(itau, "Pagamento da Bia", "4321", "salaries", 2, url.Values{"supplier": {"Beatriz Ramos"}}))
	rent := a.newEntry(a.owner, unpaid(itau, "Aluguel", "300", "rent", 2, nil))
	bia := a.limited("bia", "all")
	a.allow("Team member", "finance.read", "finance.results")
	// A sum that leaves something out is there, and never the sentence that says whether the money is enough.
	assertText(t, "without the salaries", a.dueSums(bia), "late  (0); soon 30000 BRL (1); all 30000 BRL (1)")
	for _, path := range []string{payablesPath, payablesPath + "?search=Beatriz", payablesPath + "?tab=receipt", financePath + "/ids?list=payables"} {
		for _, secret := range []string{"Pagamento da", "4321", "Beatriz Ramos\""} {
			if strings.Contains(a.open(bia, path).AssertOK().Body, secret) {
				t.Errorf("%s says %q", path, secret)
			}
		}
	}
	a.open(bia, payablesPath).AssertPropMissing("list.rows.0.turn")
	a.open(bia, rent+"/asks/receipt").AssertNotFound()
	a.allow("Team member", "finance.read", "finance.write")
	if body := a.open(bia, financePath+"/new").AssertOK().Body; strings.Contains(body, "Beatriz") {
		t.Error("the form suggests who receives a salary")
	}
	a.form(bia, http.MethodPost, rent+"/asks/receipt", url.Values{"supplier_receipt": {"7"}}).AssertPropCount("errors", 0)
	a.allow("Team member")
	a.open(bia, payablesPath).AssertNotFound()
}
