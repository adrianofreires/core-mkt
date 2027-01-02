package feature_test

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/sdk"
)

// offersOf is what the form of an invoice asks about the ways to pay, or nil.
func (a *agencyTeam) offersOf(browser *laraveltest.Client, path string) *sdk.Field {
	a.t.Helper()
	fields := a.open(browser, path).AssertInertia("RecordForm").Prop[[]sdk.Field]("fields")
	at := slices.IndexFunc(fields, func(f sdk.Field) bool { return f.Kind == sdk.FieldPayWays })
	if at < 0 {
		return nil
	}

	return &fields[at]
}

func TestTheWaysToPayOneInvoice(t *testing.T) {
	a, service, reals := newStripe(t)
	sol, dollars := a.withDocument("Padaria Sol"), a.newAccount("Wise", "0 USD")
	form := invoicesPath + "/new?account="
	if a.offersOf(a.owner, form+idIn(reals)) != nil {
		t.Error("the form asks before there is a service")
	}
	asaas := a.newAccount("Asaas 2", "0 BRL")
	a.connects(asaas, "pix", "card").AssertPropCount("errors", 0)
	service.connects(reals, stripeKey, stripePublic).AssertPropCount("errors", 0)
	service.other.works(a, 2)

	field := a.offersOf(a.owner, form+idIn(reals))
	if field == nil || len(field.Pays) != 3 {
		t.Fatalf("the form asks %+v", field)
	}
	card, pix := field.Pays[2], field.Pays[0]
	if pix.Way != sdk.PayPix || len(pix.Options) != 1 || pix.Default != pix.Options[0].ID || pix.Options[0].Place != idIn(asaas) ||
		card.Way != sdk.PayCard || len(card.Options) != 2 || card.Default != card.Options[1].ID || card.Options[1].Name != "Stripe" || field.Pays[1].Default != "" {
		t.Errorf("the offers are %+v", field.Pays)
	}
	if some := a.offersOf(a.owner, form+idIn(dollars)); some == nil || len(some.Pays) != 1 || some.Pays[0].Way != sdk.PayCard {
		t.Errorf("in dollars it asks %+v", some)
	}

	byAsaas := "card:" + card.Options[0].ID
	offers := func(browser *laraveltest.Client, ways string, inside bool) {
		t.Helper()
		if got := a.offered(browser); strings.Join(got.Ways, " ") != ways || (got.Form != nil) != inside {
			t.Errorf("the page offers %+v, want %s", got, ways)
		}
	}
	// Each invoice has its own choice, and the others follow the settings.
	_, usual := a.billsBy(sol, reals, "Site", "1000", url.Values{"ways": {"pix,card"}})
	offers(usual, "pix card", true)
	_, onlyPix := a.billsBy(sol, reals, "Logo", "300", url.Values{"ways": {"pix"}})
	offers(onlyPix, "pix", false)
	a.choosesWay(onlyPix, "card").AssertNotFound()
	moved, browser := a.billsBy(sol, reals, "Ads", "500", url.Values{"ways": {"pix," + byAsaas}})
	offers(browser, "pix card", false)
	a.open(a.owner, moved).AssertSee("Pix, Card by Asaas")
	_, none := a.billsBy(sol, reals, "Print", "50", url.Values{"ways": {"none"}})
	offers(none, "", false)
	a.refuses(a.form(a.owner, http.MethodPost, invoicesPath, billed(sol, reals, "Wrong", "50", url.Values{"ways": {"card:" + a.tenant()}})), "ways", "changed while this page was open")
	a.refuses(a.form(a.owner, http.MethodPost, invoicesPath, billed(sol, reals, "Wrong", "50", url.Values{"ways": {"boleto"}})), "ways", "changed while this page was open")

	// The settings change only who did not choose.
	a.routes(map[string]string{"card BRL": ""}).AssertPropCount("errors", 0)
	offers(usual, "pix", false)
	offers(browser, "pix card", false)
	a.routes(map[string]string{"card BRL": "stripe"}).AssertPropCount("errors", 0)

	// A service that is gone gives its place to that of the settings, and an invoice that has it still saves.
	gone, lost := a.billsBy(sol, asaas, "Gone", "70", url.Values{"ways": {"card:" + card.Options[1].ID + ",pix"}})
	a.run(`UPDATE mod_finance.invoices SET pay_ways = $3 WHERE tenant_id = $1 AND id = $2`, a.tenant(), idIn(gone), "pix,card:"+a.tenant())
	offers(lost, "pix card", true)
	a.form(a.owner, http.MethodPut, gone, billed(sol, asaas, "Gone again", "70", url.Values{"ways": {"pix,card:" + a.tenant()}})).AssertPropCount("errors", 0)
}

func TestAnInvoiceThatChangesHowItIsPaid(t *testing.T) {
	a, service, reals := newStripe(t)
	sol := a.withDocument("Padaria Sol")
	a.connects(a.newAccount("Asaas 2", "0 BRL"), "pix", "card").AssertPropCount("errors", 0)
	service.connects(reals, stripeKey, stripePublic).AssertPropCount("errors", 0)
	service.other.works(a, 2)
	invoice, browser := a.billsBy(sol, reals, "Site", "1000", nil)
	a.choosesWay(browser, "card").AssertOK()
	service.other.works(a, 0)
	if got := service.last()["status"]; got == "canceled" {
		t.Fatal("the charge ended alone")
	}
	waits := func() string {
		return a.ask(`SELECT COALESCE(STRING_AGG((next_at > NOW())::text, ','), '') FROM core.gateway_charges WHERE state = 'open'`)
	}
	// What changes nothing for the client leaves the charge alone.
	a.run(`UPDATE core.gateway_charges SET next_at = NOW() + INTERVAL '1 hour' WHERE tenant_id = $1`, a.tenant())
	a.form(a.owner, http.MethodPut, invoice, billed(sol, reals, "Another name", "1000", nil)).AssertPropCount("errors", 0)
	if got := waits(); got != "true" {
		t.Errorf("the worker looks at it now: %q", got)
	}
	// Another way ends it in the next round of the worker, before any client comes.
	a.form(a.owner, http.MethodPut, invoice, billed(sol, reals, "Another name", "1000", url.Values{"ways": {"pix"}})).AssertPropCount("errors", 0)
	a.open(a.owner, invoice+"?tab=activity").AssertSee("finance.activity.ways")
	service.other.works(a, 0)
	if got := service.last()["status"]; got != "canceled" || waits() != "" {
		t.Errorf("the charge of before is %v, and %q wait", got, waits())
	}
	a.choosesWay(browser, "card").AssertNotFound()
	a.choosesWay(browser, "pix").AssertOK()
}

func TestTheWaysToPayOfWhatRepeats(t *testing.T) {
	m := newAutomatic(t)
	next, before := m.next(), m.charged()
	// The client allowed a card, and the agency wants this one in another way: nothing is charged, and the client hears why.
	m.run(`UPDATE mod_finance.invoices SET pay_ways = 'none' WHERE tenant_id = $1 AND id = $2`, m.tenant(), idIn(next))
	m.due(next, 3)
	sent := m.works()
	if len(sent) != 1 || sent[0].Auto != paylinks.AutoOther {
		t.Fatalf("got %+v", sent)
	}
	m.aDayLater()
	m.due(next, 0)
	m.works()
	if m.charged() != before || m.state() != "on " {
		t.Errorf("%d charges, and the agreement is %q", m.charged()-before, m.state())
	}
	if desk := m.payDesk(m.owner, next); desk.Automatic == nil || desk.Automatic.What != paylinks.AutoOther {
		t.Errorf("the team reads %+v", desk.Automatic)
	}
	// The one after it copies the choice.
	m.agenda(time.Now().AddDate(0, 1, 3))
	if after := m.next(); after == next || m.ask(`SELECT pay_ways FROM mod_finance.invoices WHERE id = '`+idIn(after)+`'`) != "none" {
		t.Errorf("the next one of %s is %s", next, after)
	}
}
