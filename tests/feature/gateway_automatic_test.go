package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/internal/core/gateways"
	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/sdk"
)

// automatic is an agency with an invoice of every month, which a client paid with a card that they left for the next ones (EM-154).
type automatic struct {
	*agencyTeam
	service *stripe
	first   string
}

// keeps pays an invoice as a client who allows the next ones.
func (m *automatic) keeps(browser *laraveltest.Client) {
	m.t.Helper()
	offer := m.offered(browser)
	if offer.Keep == nil || offer.Keep.UpTo != 100_00 || !offer.Keep.Asks || !slices.Equal(offer.Keep.Ways, []string{"card"}) {
		m.t.Fatalf("the page offers %+v", offer.Keep)
	}
	yes := map[string]any{"way": "card", "keep": true, "upTo": offer.Keep.UpTo, "email": "Sol@Example.com"}
	m.json(browser, paylinks.Path+"/pay", yes).AssertOK()
	m.service.pays(m.service.last(), true)
	m.json(browser, paylinks.Path+"/pay", yes).AssertStatus(http.StatusConflict)
}

// works is what the worker does now, with every agreement and every charge due to be looked at, and returns the e-mails that leave.
func (m *automatic) works() []paylinks.Letter {
	m.t.Helper()
	m.run(`UPDATE core.gateway_agreements SET next_at = NOW() - INTERVAL '1 minute' WHERE tenant_id = $1 AND next_at IS NOT NULL AND state <> 'waiting'`, m.tenant())
	if err := m.service.other.store.Agency(m.t.Context(), m.tenant(), time.Now()); err != nil {
		m.t.Errorf("the worker: %v", err)
	}

	return m.toPayers(openDoor, time.Now(), nil)
}

// due changes the day of an invoice, and the day before its e-mails left.
func (m *automatic) due(invoice string, days int) {
	m.t.Helper()
	day := m.ask(fmt.Sprintf(`SELECT ((NOW() AT TIME ZONE default_timezone)::date + %d)::text FROM core.tenants LIMIT 1`, days))
	m.run(`UPDATE mod_finance.entries SET due_on = $3 WHERE tenant_id = $1 AND invoice_id = $2`, m.tenant(), idIn(invoice), day)
	m.run(`UPDATE mod_finance.invoices SET due_on = $3 WHERE tenant_id = $1 AND id = $2`, m.tenant(), idIn(invoice), day)
}

func (m *automatic) aDayLater() {
	m.t.Helper()
	m.run(`UPDATE core.pay_mails SET mailed_at = mailed_at - INTERVAL '1 day' WHERE tenant_id = $1`, m.tenant())
}

func (m *automatic) state() string {
	m.t.Helper()

	return m.ask(`SELECT COALESCE(STRING_AGG(state || ' ' || ended_by || CASE WHEN forgotten_at IS NULL THEN '' ELSE ' forgotten' END, ', ' ORDER BY said_at), '') FROM core.gateway_agreements`)
}

// next is the last invoice of the repetition.
func (m *automatic) next() string {
	m.t.Helper()
	paths, _ := m.each(m.owner, "Social")

	return paths[len(paths)-1]
}

func newAutomatic(t *testing.T) *automatic {
	t.Helper()
	a, service, reals := newStripe(t)
	m := &automatic{agencyTeam: a, service: service}
	// It charges only by day, and this test may run at any time.
	hour := time.Now().UTC().Hour()
	a.run(`UPDATE core.tenants SET default_timezone = $2 WHERE id = $1`, a.tenant(), fmt.Sprintf("Etc/GMT%+d", hour-min(max(hour, 9), 18)))
	service.connects(reals, stripeKey, stripePublic).AssertPropCount("errors", 0)
	service.other.works(a, 2)
	if len(service.customers) != 0 {
		t.Error("trying the key leaves a customer")
	}
	m.first = a.newInvoice(a.owner, billed(a.newClient(a.owner, "Padaria Sol"), reals, "Social", "100", url.Values{"due_on": {inDays(0)}, "repeat": {"month"}}))
	link, _ := a.copiesPay(m.first)
	browser := a.payer(link)

	// A yes to another amount, or without an address for the notices, is none.
	for _, wrong := range []struct {
		upTo   int
		email  string
		status int
	}{{200_00, "sol@example.com", http.StatusConflict}, {100_00, "nobody", http.StatusUnprocessableEntity}, {100_00, "", http.StatusUnprocessableEntity}} {
		if got := a.json(browser, paylinks.Path+"/pay", map[string]any{"way": "card", "keep": true, "upTo": wrong.upTo, "email": wrong.email}).Status; got != wrong.status {
			t.Errorf("%+v answers %d", wrong, got)
		}
	}
	m.keeps(browser)
	if got := m.state(); got != "on " {
		t.Fatalf("the agreement is %q", got)
	}
	offer := a.offered(browser)
	if offer.Automatic == nil || offer.Automatic.Label != "Visa 4242" || offer.Automatic.UpTo != 100_00 || offer.Automatic.Email != "" || offer.Keep != nil {
		t.Errorf("the page shows %+v and %+v", offer.Automatic, offer.Keep)
	}
	if desk := a.payDesk(a.owner, m.first); desk.Automatic == nil || desk.Automatic.Email != "sol@example.com" {
		t.Errorf("the team reads %+v", desk.Automatic)
	}
	a.open(a.owner, m.first+"?tab=activity").AssertSee("finance.activity.auto_on")
	a.run(`UPDATE core.gateway_agreements SET agreed_at = NOW() - INTERVAL '40 days' WHERE tenant_id = $1`, a.tenant())
	a.agenda(time.Now())
	if m.next() == m.first {
		t.Fatal("there is no next one")
	}

	return m
}

func (m *automatic) charged() int { return len(m.service.order) }

func TestACardThatPaysTheNextOnes(t *testing.T) {
	m := newAutomatic(t)
	next, before := m.next(), m.charged()
	m.due(next, 12)
	if sent := m.works(); len(sent) != 0 {
		t.Fatalf("too early: %+v", sent)
	}
	m.due(next, 5)
	sent := m.works()
	if len(sent) != 1 || sent[0].Auto != paylinks.AutoTakes || sent[0].Card != "Visa 4242" || sent[0].Email != "sol@example.com" {
		t.Fatalf("got %+v", sent)
	}
	browser := m.payer(sent[0].Path)
	if offer := m.offered(browser); offer.Automatic == nil || offer.Automatic.What != paylinks.AutoTakes || offer.Keep != nil {
		t.Errorf("the page shows %+v", offer.Automatic)
	}
	if sent := m.works(); len(sent) != 0 || m.charged() != before {
		t.Errorf("it wrote again, or charged before the day: %+v", sent)
	}

	// On the day, but the client heard of it only now.
	m.due(next, 0)
	if m.works(); m.charged() != before {
		t.Error("it charged without telling the day before")
	}
	m.aDayLater()
	// The answer got lost, and the same request goes again.
	m.service.down = true
	if err := m.service.other.store.Agency(t.Context(), m.tenant(), time.Now()); err != nil {
		t.Error(err)
	}
	m.run(`UPDATE core.gateway_agreements SET next_at = NOW() WHERE tenant_id = $1`, m.tenant())
	if err := m.service.other.store.Agency(t.Context(), m.tenant(), time.Now()); err == nil {
		t.Error("the service is down, and nobody knows")
	}
	m.choosesWay(browser, "card").AssertStatus(http.StatusConflict) // Nobody pays twice.
	m.service.down = false
	m.service.other.works(m.agencyTeam, 1)
	if m.charged() != before+1 || m.service.last()["amount"] != 100_00 {
		t.Fatalf("%d charges, the last one %v", m.charged()-before, m.service.last())
	}
	m.open(m.owner, next).AssertSee("finance.invoice.is_paid")
	m.works()
	if m.works(); m.charged() != before+1 {
		t.Error("it charged twice")
	}
}

func TestACardThatTheBankRefuses(t *testing.T) {
	m := newAutomatic(t)
	next, before := m.next(), m.charged()
	m.due(next, 3)
	m.works()
	m.aDayLater()
	m.due(next, 0)
	m.service.denies = true
	m.works()
	sent := m.works()
	m.works()
	if m.charged() != before+1 || m.service.last()["status"] != "canceled" {
		t.Errorf("%d tries, and the last one is %v", m.charged()-before, m.service.last()["status"])
	}
	if len(sent) == 0 {
		sent = m.toPayers(openDoor, time.Now(), nil)
	}
	if got := m.ask(`SELECT STRING_AGG(auto, ' ' ORDER BY created_at) FROM core.pay_mails WHERE auto <> ''`); got != "takes refused" {
		t.Errorf("the client read %q", got)
	}
	m.relay()
	if heard := m.received(m.owner); len(heard) != 1 || !strings.Contains(fmt.Sprintf("%+v", heard[0]), "finance.invoice.auto_missed") {
		t.Errorf("the team heard %+v", heard)
	}
	// They pay with another card, which takes the place of the first one.
	m.service.denies = false
	link, _ := m.copiesPay(next)
	m.keeps(m.payer(link))
	if got := m.state(); got != "off other, on " {
		t.Errorf("the agreements are %q", got)
	}
	if m.works(); m.state() != "off other forgotten, on " || len(m.service.customers) != 1 {
		t.Errorf("the agreements are %q, and the service has %v", m.state(), m.service.customers)
	}
}

func TestAnAmountThatTheClientDidNotAllow(t *testing.T) {
	m := newAutomatic(t)
	next, before := m.next(), m.charged()
	m.due(next, 3)
	m.run(`UPDATE core.gateway_agreements SET amount = 9999 WHERE tenant_id = $1`, m.tenant())
	sent := m.works()
	if len(sent) != 1 || sent[0].Auto != paylinks.AutoMore {
		t.Fatalf("got %+v", sent)
	}
	m.aDayLater()
	m.due(next, 0)
	if m.works(); m.charged() != before {
		t.Error("it charged more than the client allowed")
	}
	if offer := m.offered(m.payer(sent[0].Path)); offer.Keep == nil || offer.Keep.Asks || offer.Automatic.What != paylinks.AutoMore {
		t.Errorf("the client cannot allow the new amount: %+v", offer)
	}
}

func TestStoppingAnAutomaticPayment(t *testing.T) {
	m := newAutomatic(t)
	next, before := m.next(), m.charged()
	m.due(next, 3)
	sent := m.works()
	browser := m.payer(sent[0].Path)
	m.sendFrom(browser, paylinks.Path, http.MethodPost, paylinks.Path+"/automatic/stop", nil)
	if offer := m.offered(browser); offer.Automatic != nil || offer.Keep == nil {
		t.Errorf("the page shows %+v", offer)
	}
	sent = m.works()
	if len(sent) != 1 || sent[0].Auto != paylinks.AutoOff || m.state() != "off client forgotten" || len(m.service.customers) != 0 {
		t.Errorf("got %+v, %q, %v", sent, m.state(), m.service.customers)
	}
	m.aDayLater()
	m.due(next, 0)
	if m.works(); m.charged() != before {
		t.Error("it charged who left")
	}
	m.open(m.owner, next+"?tab=activity").AssertSee("finance.activity.auto_off")
}

func TestTheTeamStopsAnAutomaticPayment(t *testing.T) {
	m := newAutomatic(t)
	m.join("bia", "Team member")
	reader := m.client.NewBrowser()
	signIn(reader, m.domain, m.email("bia"), newPassword).AssertInertia("Home")
	m.allowMembers("core.parties.read", "finance.read")
	m.sendFrom(reader, m.next(), http.MethodPost, m.next()+"/paying/automatic/stop", nil)
	if got := m.state(); got != "on " {
		t.Errorf("who only reads stopped it: %q", got)
	}
	m.sendFrom(m.owner, m.next(), http.MethodPost, m.next()+"/paying/automatic/stop", nil).AssertPropCount("errors", 0)
	if got := m.state(); got != "off team" {
		t.Errorf("got %q", got)
	}
}

func TestDisconnectingForgetsTheCards(t *testing.T) {
	m := newAutomatic(t)
	id := m.gateways().Connected[0].ID
	m.sendFrom(m.owner, paymentsPath, http.MethodDelete, paymentsPath+"/"+id, nil).AssertPropCount("errors", 0)
	m.works()
	if m.state() != "off service forgotten" || len(m.service.customers) != 0 {
		t.Errorf("got %q and %v", m.state(), m.service.customers)
	}
}

// Who leaves while the service does not answer is not charged when it is back.
func TestStoppingWhileTheServiceIsDown(t *testing.T) {
	m := newAutomatic(t)
	next, before := m.next(), m.charged()
	m.due(next, 3)
	browser := m.payer(m.works()[0].Path)
	m.aDayLater()
	m.due(next, 0)
	m.service.down = true
	m.run(`UPDATE core.gateway_agreements SET next_at = NOW() WHERE tenant_id = $1`, m.tenant())
	if err := m.service.other.store.Agency(t.Context(), m.tenant(), time.Now()); err == nil {
		t.Error("nobody knows that the service is down")
	}
	m.sendFrom(browser, paylinks.Path, http.MethodPost, paylinks.Path+"/automatic/stop", nil)
	m.service.down = false
	m.service.other.works(m.agencyTeam, 1)
	if m.charged() != before || m.ask(`SELECT COUNT(*)::text FROM core.gateway_charges WHERE state = 'making'`) != "0" {
		t.Errorf("%d charges", m.charged()-before)
	}
	m.choosesWay(browser, "card").AssertOK()
}

// When nothing comes back anymore, or the client contests a charge, nobody is charged again.
func TestAnAutomaticPaymentThatEnds(t *testing.T) {
	m := newAutomatic(t)
	m.service.last()["latest_charge"].(map[string]any)["disputed"] = true
	m.service.last()["disputes"] = []any{map[string]any{"id": "dp_1", "status": "needs_response", "amount": 100_00}}
	m.service.warns(m.service.last(), m.service.hook["secret"].(string))
	m.works()
	m.works()
	if got := m.state(); got != "off service forgotten" {
		t.Errorf("after a dispute: %q", got)
	}

	m = newAutomatic(t)
	m.resolve(m.owner, m.next(), "repeat", url.Values{"repeat": {""}}).AssertPropCount("errors", 0)
	m.resolve(m.owner, m.next(), "void", url.Values{"reason": {"They left"}}).AssertPropCount("errors", 0)
	m.works()
	if m.works(); m.state() != "off over forgotten" {
		t.Errorf("after the repetition: %q", m.state())
	}
	// An invoice that does not repeat offers nothing to allow.
	_, browser := m.billsBy(m.newClient(m.owner, "Lua"), m.newAccountOf(), "Logo", "500", nil)
	if offer := m.offered(browser); offer.Keep != nil {
		t.Errorf("got %+v", offer.Keep)
	}
}

// newAccountOf is the account that Stripe already has.
func (m *automatic) newAccountOf() string {
	return m.ask(`SELECT place_id::text FROM core.gateways WHERE closed_at IS NULL`)
}

// The monthly charges of a contract are one thing that repeats, and what it charges once is not.
func TestTheChargesOfAContractMayBeAutomatic(t *testing.T) {
	a, service, reals := newStripe(t)
	service.connects(reals, stripeKey, stripePublic).AssertPropCount("errors", 0)
	service.other.works(a, 2)
	sol := a.newClient(a.owner, "Padaria Sol")
	offers := func(title, line string) *gateways.Keep {
		t.Helper()
		month := time.Now().UTC().Format("2006-01") + "-01"
		more := url.Values{"deal": {dealOf(nil, monthlyLine("Posts", 500_00))}}
		if line == sdk.BillOnce {
			more = url.Values{"deal": {dealOf(nil, onceLine("Setup", 500_00))}, "start": {month}}
		}
		_, _, today := a.signedContract(sol, title, more)
		a.confirm(a.owner, month, sdk.ReadyMake, a.prepared(month).Items, url.Values{"account": {idIn(reals)}, "due_on": {today}}).AssertOK().AssertDontSee("refused").AssertSee(`"made":1`)
		link, _ := a.copiesPay(invoicesPath + "/" + a.ask(`SELECT id::text FROM mod_finance.invoices ORDER BY number DESC LIMIT 1`))

		return a.offered(a.payer(link)).Keep
	}
	if got := offers("Social media", sdk.BillMonthly); got == nil || got.UpTo != 500_00 {
		t.Errorf("a monthly charge offers %+v", got)
	}
	if got := offers("Site", sdk.BillOnce); got != nil {
		t.Errorf("a charge of one time offers %+v", got)
	}
}
