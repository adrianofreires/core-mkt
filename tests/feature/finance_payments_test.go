package feature_test

import (
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/sdk"
)

// pays answers the question about a payment.
func (a *agencyTeam) pays(browser *laraveltest.Client, page string, fields url.Values) {
	a.t.Helper()
	if !fields.Has("paid_on") {
		fields.Set("paid_on", inDays(0))
	}
	a.resolve(browser, page, "settle", fields).AssertPropCount("errors", 0)
}

func TestPayingAnotherAmount(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	bill := func(title string, days int) string {
		return a.newEntry(a.owner, unpaid(itau, title, "100", "freelancers", days, url.Values{"supplier": {"Estúdio Pixel"}}))
	}
	// Late, with a fine: the expense is the same, and the fine is another one, of today.
	late := bill("Edição", -3)
	a.pays(a.owner, late, url.Values{"account": {idIn(itau)}, "amount": {"103.5"}, "more": {"late"}})
	assertText(t, "the fine", a.dues(a.owner, "?tab=paid&search=Edi"), "Fine and interest: Edição 350 BRL, Edição 10000 BRL*")
	// On time, more money is a fee.
	fee := bill("Roteiro", 3)
	a.pays(a.owner, fee, url.Values{"account": {idIn(itau)}, "amount": {"101"}, "more": {"late"}})
	// It cost more, and it cost less.
	a.pays(a.owner, bill("Locução", 3), url.Values{"account": {idIn(itau)}, "amount": {"120"}, "more": {"up"}})
	a.pays(a.owner, bill("Trilha", 3), url.Values{"account": {idIn(itau)}, "amount": {"90"}, "less": {"off"}})
	// A part: the rest waits, with a day of its own.
	part := bill("Animação", 3)
	a.pays(a.owner, part, url.Values{"account": {idIn(itau)}, "amount": {"60"}, "less": {"part"}, "rest_due": {inDays(20)}})
	// The tax of the supplier waits for the government.
	a.pays(a.owner, bill("Fotos", 3), url.Values{"account": {idIn(itau)}, "amount": {"95"}, "less": {"tax"}, "tax_due": {inDays(25)}})
	assertText(t, "what is left", a.dues(a.owner, ""), "later The rest: Animação 4000 BRL*, later Withheld tax: Fotos 500 BRL")
	a.finances(a.owner, nil)
	if balance := a.fact(a.owner, itau, "finance.account.balance"); balance.Number != 100000-10350-10100-12000-9000-6000-9500 {
		t.Errorf("the account has %d", balance.Number)
	}
}

func TestADifferenceNeedsAReason(t *testing.T) {
	a := newFinanceTeam(t)
	itau, sol := a.newAccount("Itaú", "100 BRL"), a.newClient(a.owner, "Padaria Sol")
	ads := a.newEntry(a.owner, unpaid(itau, "Anúncios", "80", "client-ads", 3, url.Values{"client": {idIn(sol)}}))
	edit := a.newEntry(a.owner, unpaid(itau, "Edição", "80", "freelancers", 3, nil))
	base := url.Values{"paid_on": {inDays(0)}, "account": {idIn(itau)}}
	for name, one := range map[string]struct {
		page, field string
		fields      url.Values
	}{
		"more without a reason":       {edit, "more", url.Values{"amount": {"90"}}},
		"less without a reason":       {edit, "less", url.Values{"amount": {"70"}}},
		"the reason of the other way": {edit, "less", url.Values{"amount": {"70"}, "more": {"late"}}},
		"a rest without a day":        {edit, "rest_due", url.Values{"amount": {"70"}, "less": {"part"}}},
		"a tax without a day":         {edit, "tax_due", url.Values{"amount": {"70"}, "less": {"tax"}}},
		"the tax of a client's money": {ads, "less", url.Values{"amount": {"70"}, "less": {"tax"}, "tax_due": {inDays(9)}}},
		"nothing":                     {edit, "amount", url.Values{"amount": {"0"}, "less": {"off"}}},
		"another day":                 {edit, "paid_on", url.Values{"amount": {"80"}, "paid_on": {inDays(1)}}},
	} {
		fields := url.Values{}
		for _, some := range []url.Values{base, one.fields} {
			for key, value := range some {
				fields[key] = value
			}
		}
		res := a.resolve(a.owner, one.page, "settle", fields)
		if wrong := res.Prop[map[string]any]("errors"); wrong[one.field] == nil {
			t.Errorf("%s: %v", name, wrong)
		}
	}
	a.open(a.owner, payablesPath).AssertProp("list.total", 2)
}

// What a payment of a part, or the tax, leaves to pay is not a discount of the next month.
func TestTheNextTimeHasTheWholeAmount(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	first := a.newEntry(a.owner, waits(itau, "Social media", "100", "freelancers", "2090-01-31", nil))
	a.pays(a.owner, first, url.Values{"account": {idIn(itau)}, "amount": {"60"}, "less": {"part"}, "rest_due": {"2090-02-10"}})
	rest := ""
	for _, row := range a.open(a.owner, payablesPath+"?search=rest").Prop[[]sdk.Row]("list.rows") {
		rest = "/app/finance/" + row.ID
	}
	a.pays(a.owner, rest, url.Values{"account": {idIn(itau)}, "amount": {"30"}, "less": {"tax"}, "tax_due": {"2090-02-15"}})
	a.agenda(moment("2090-01-31", "12:00"))
	_, says := a.times(a.owner, "Social")
	assertText(t, "the next one", says, inDays(0)+" -6000 paid_out, "+inDays(0)+" -3000 paid_out, 2090-02-15 -1000 open_out, 2090-02-28 -10000 open_out")
}

func TestPayingManyAtOnce(t *testing.T) {
	a := newFinanceTeam(t)
	itau, inter, wise := a.newAccount("Itaú", "1000 BRL"), a.newAccount("Inter", "1000 BRL"), a.newAccount("Wise", "10 USD")
	one := a.newEntry(a.owner, unpaid(itau, "Edição", "100", "freelancers", 3, nil))
	two := a.newEntry(a.owner, unpaid(itau, "Roteiro", "50", "freelancers", 3, nil))
	other := a.newEntry(a.owner, unpaid(wise, "Banco de imagens", "5", "software", 3, nil))
	fields := a.json(a.owner, financePath+"/bulk", map[string]any{"action": "settle", "ids": []string{idIn(one), idIn(two)}, "values": map[string][]string{"paid_on": {inDays(0)}, "account": {idIn(inter)}}, "check": true}).AssertOK().Body
	if !strings.Contains(fields, `"number":15000`) || !strings.Contains(fields, "Inter") || strings.Contains(fields, "Wise") {
		t.Errorf("the form is %s", fields)
	}
	a.change(a.owner, financePath, "settle", []string{one, two}, url.Values{"paid_on": {inDays(0)}, "account": {idIn(inter)}})
	a.change(a.owner, financePath, "settle", []string{other}, url.Values{"paid_on": {inDays(0)}, "account": {idIn(inter)}})
	assertText(t, "what is left", a.dues(a.owner, ""), "soon Banco de imagens 500 USD")
	if balance := a.fact(a.owner, inter, "finance.account.balance"); balance.Number != 85000 {
		t.Errorf("the account has %d", balance.Number)
	}
}

func TestThePaymentSaysTheBalanceOnlyToWhoSeesIt(t *testing.T) {
	a := newFinanceTeam(t)
	itau, sol := a.newAccount("Itaú", "50 BRL"), a.newClient(a.owner, "Padaria Sol")
	a.newEntry(a.owner, spent(itau, "Verba do Sol", "70", "", url.Values{"kind": {"in"}, "category_in": {"client-ads"}, "client": {idIn(sol)}}))
	edit := a.newEntry(a.owner, unpaid(itau, "Edição", "80", "freelancers", 3, nil))
	bia := a.limited("bia", "all")
	a.allow("Team member", "finance.read", "finance.write")
	look := func(browser *laraveltest.Client, amount string) string {
		return a.json(browser, edit+"/asks/settle/look", map[string]any{"values": map[string][]string{"paid_on": {inDays(0)}, "account": {idIn(itau)}, "amount": {amount}, "more": {"up"}}}).AssertOK().Body
	}
	if body := look(a.owner, "80"); !strings.Contains(body, `"number":12000`) || !strings.Contains(body, "look_theirs") {
		t.Errorf("the owner reads %s", body)
	}
	if body := look(a.owner, "130"); !strings.Contains(body, "look_below") {
		t.Errorf("the owner reads %s", body)
	}
	for _, body := range []string{
		look(bia, "130"),
		a.json(bia, financePath+"/bulk", map[string]any{"action": "settle", "ids": []string{idIn(edit)}, "values": map[string][]string{"paid_on": {inDays(0)}}, "check": true}).AssertOK().Body,
	} {
		if strings.Contains(body, "12000") || strings.Contains(body, "look_below") || strings.Contains(body, "look_theirs") || !strings.Contains(body, `"strong":true`) {
			t.Errorf("Bia reads %s", body)
		}
	}
}
