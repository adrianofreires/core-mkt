package feature_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/gateways"
)

// payRoutes is who receives each way to pay, as the settings show it.
func (a *agencyTeam) payRoutes() string {
	a.t.Helper()
	desk, said := a.gateways(), []string{}
	for _, one := range desk.Routes {
		who := "nobody"
		for _, c := range desk.Connected {
			if c.ID == one.Gateway {
				who = c.Provider
			}
		}
		said = append(said, fmt.Sprintf("%s %s %s", one.Way, strings.Join(one.Currencies, "+"), who))
	}

	return strings.Join(said, ", ")
}

// routes answers the questions of the settings again, with other services for some of them, such as "card BRL".
func (a *agencyTeam) routes(wanted map[string]string) *webtest.Response {
	a.t.Helper()
	desk, answers := a.gateways(), []gateways.Answer{}
	for _, one := range desk.Routes {
		answer := gateways.Answer{Way: one.Way, Currencies: one.Currencies, Gateway: one.Gateway}
		if who, ok := wanted[one.Way+" "+strings.Join(one.Currencies, "+")]; ok {
			answer.Gateway = who
			for _, c := range desk.Connected {
				if c.Provider == who {
					answer.Gateway = c.ID
				}
			}
		}
		answers = append(answers, answer)
	}

	return a.chooses(desk.Routes[0].Company, answers)
}

func (a *agencyTeam) chooses(company string, answers []gateways.Answer) *webtest.Response {
	a.t.Helper()

	return a.sendFrom(a.owner, paymentsPath, http.MethodPut, paymentsPath+"/routes", map[string]any{"company": company, "routes": answers})
}

func (a *agencyTeam) assertReceives(want string) {
	a.t.Helper()
	if got := a.payRoutes(); got != want {
		a.t.Errorf("got %q, want %q", got, want)
	}
}

func TestWhoReceivesEachWay(t *testing.T) {
	a, service, reals := newStripe(t)
	sol := a.withDocument("Padaria Sol")
	a.connects(a.newAccount("Asaas 2", "0 BRL"), "pix", "card").AssertPropCount("errors", 0)
	a.assertReceives("pix BRL asaas, boleto BRL nobody, card BRL asaas")

	// Who says that the clients pay by card in another service takes the card from the first one.
	service.connects(reals, stripeKey, stripePublic).AssertPropCount("errors", 0)
	a.assertReceives("pix BRL asaas, boleto BRL nobody, card BRL stripe, card USD stripe")
	service.other.works(a, 2)
	_, browser := a.billsBy(sol, reals, "Site", "1000", nil)
	offers := func(ways string, inside bool) {
		t.Helper()
		if got := a.offered(browser); strings.Join(got.Ways, " ") != ways || (got.Form != nil) != inside {
			t.Errorf("the page offers %+v", got)
		}
	}
	offers("pix card", true)
}

func TestChoosingWhoReceives(t *testing.T) {
	a, service, reals := newStripe(t)
	sol := a.withDocument("Padaria Sol")
	lua := a.newClient(a.owner, "Oficina Lua") // It has no number, without which Asaas does not charge.
	a.connects(a.newAccount("Asaas 2", "0 BRL"), "pix", "card").AssertPropCount("errors", 0)
	service.connects(reals, stripeKey, stripePublic).AssertPropCount("errors", 0)
	service.other.works(a, 2)
	_, browser := a.billsBy(sol, reals, "Site", "1000", nil)
	_, nameless := a.billsBy(lua, reals, "Logo", "300", nil)
	a.choosesWay(browser, "card").AssertOK()
	if len(service.order) != 1 {
		t.Fatalf("Stripe has %d charges", len(service.order))
	}

	// An agency of before this choice has no answer, and the service for fewer currencies goes first.
	a.run(`DELETE FROM core.gateway_routes WHERE tenant_id = $1`, a.tenant())
	a.assertReceives("pix BRL asaas, boleto BRL nobody, card BRL asaas, card USD stripe")
	if got := a.offered(nameless); !slices.Equal(got.Ways, []string{"card"}) || got.Form == nil {
		t.Errorf("a client without a number has %+v", got)
	}

	// The card of reais goes to one service, and that of dollars stays in the other.
	a.routes(map[string]string{"card BRL": "asaas", "boleto BRL": "asaas"}).AssertPropCount("errors", 0)
	a.assertReceives("pix BRL asaas, boleto BRL asaas, card BRL asaas, card USD stripe")
	if got := a.offered(browser); !slices.Equal(got.Ways, []string{"pix", "boleto", "card"}) || got.Form != nil {
		t.Errorf("the page offers %+v", got)
	}
	if got := a.offered(nameless); len(got.Ways) > 0 {
		t.Errorf("a service that nobody chose charges: %+v", got)
	}
	a.choosesWay(browser, "card").AssertOK() // The charge of before ends, so that nobody pays twice.
	if got := service.last()["status"]; got != "canceled" {
		t.Errorf("the other charge is %v", got)
	}

	// Nobody receives.
	a.routes(map[string]string{"card BRL": "", "card USD": ""}).AssertPropCount("errors", 0)
	a.assertReceives("pix BRL asaas, boleto BRL asaas, card BRL nobody, card USD nobody")
	a.choosesWay(browser, "card").AssertNotFound()
	a.routes(map[string]string{"card BRL": "stripe", "card USD": "stripe"}).AssertPropCount("errors", 0)
	a.assertReceives("pix BRL asaas, boleto BRL asaas, card BRL stripe, card USD stripe")

	// A service says what is missing before it receives, beside the question.
	a.routes(map[string]string{"pix BRL": ""}).AssertPropCount("errors", 0)
	service.other.keyless = true
	a.refuses(a.routes(map[string]string{"pix BRL": "asaas"}), "pix_BRL", "no Pix key yet")
	service.other.keyless = false
	a.routes(map[string]string{"pix BRL": "asaas"}).AssertPropCount("errors", 0)

	// What is no answer to these questions changes nothing.
	desk := a.gateways()
	company, asks := desk.Routes[0].Company, desk.Routes[0].Gateway
	for _, one := range []gateways.Answer{
		{Way: "card", Currencies: []string{"USD"}, Gateway: asks},
		{Way: "gold", Currencies: []string{"BRL"}}, {Way: "pix", Currencies: []string{"BRL"}, Gateway: a.tenant()}, {Way: "pix", Gateway: asks},
	} {
		a.refuses(a.chooses(company, []gateways.Answer{one}), "routes", "changed")
	}
	a.refuses(a.chooses(a.tenant(), []gateways.Answer{{Way: "pix", Currencies: []string{"BRL"}}}), "routes", "changed")
	a.allow("Team member", "core.parties.read", "finance.read", "finance.write")
	if res := a.sendFrom(a.limited("bia", "all"), paymentsPath, http.MethodPut, paymentsPath+"/routes", map[string]any{"company": company, "routes": []any{}}); res.Status != http.StatusForbidden && res.Status != http.StatusNotFound {
		t.Errorf("a colleague gets %d", res.Status)
	}

	// Whoever disconnects one gives its ways back to who started with them.
	for _, one := range desk.Connected {
		if one.Provider == "stripe" {
			a.sendFrom(a.owner, paymentsPath, http.MethodDelete, paymentsPath+"/"+one.ID, nil).AssertPropCount("errors", 0)
		}
	}
	a.assertReceives("pix BRL asaas, boleto BRL asaas, card BRL asaas")
}

// Who allowed the next payments at one service stays there, also when the agency chose another one since then.
func TestAnAutomaticPaymentStaysWhereItStarted(t *testing.T) {
	m := newAutomatic(t)
	next, before := m.next(), m.charged()
	m.connects(m.newAccount("Asaas 2", "0 BRL"), "card").AssertPropCount("errors", 0)
	m.due(next, 3)
	m.works()
	m.aDayLater()
	m.due(next, 0)
	m.works()
	if m.charged() != before+1 || m.state() != "on " {
		t.Errorf("%d charges, and the agreement is %q", m.charged()-before, m.state())
	}
}
