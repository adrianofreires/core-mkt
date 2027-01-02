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

	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/sdk"
)

// automatic is the part of Asaas with the authorizations of the automatic Pix.
func (s *asaas) automatic(r *http.Request, parts []string, sent map[string]any, say func(int, any) (*http.Response, error)) (*http.Response, error) {
	if parts[2] == "paymentInstructions" {
		said := []map[string]any{}
		if state := s.says[r.URL.Query().Get("paymentId")]; state != "" {
			said = append(said, map[string]any{"status": state})
		}

		return say(http.StatusOK, map[string]any{"data": said})
	}
	if r.Method == http.MethodPost {
		if s.young {
			return say(http.StatusBadRequest, nil)
		}
		id := sdk.NewID()
		sent["id"], sent["status"], sent["payload"], sent["encodedImage"] = id, "CREATED", "allow-"+id, "cG5n"
		s.allowed[id] = sent

		return say(http.StatusOK, sent)
	}
	one := s.allowed[parts[3]]
	if one == nil {
		return say(http.StatusNotFound, nil)
	}
	if r.Method == http.MethodDelete {
		one["status"] = "CANCELLED"
	}

	return say(http.StatusOK, one)
}

// permit is the last authorization.
func (s *asaas) permit() map[string]any {
	s.t.Helper()
	last := ""
	for id := range s.allowed {
		last = max(last, id)
	}
	if last == "" {
		s.t.Fatal("nobody asked for an authorization")
	}

	return s.allowed[last]
}

// scans is the client who pays the code of an authorization, before their bank says anything about the next ones.
func (s *asaas) scans(permit map[string]any) map[string]any {
	id := "pay_" + sdk.NewID()
	one := map[string]any{"id": id, "customer": permit["customerId"]}
	s.payments[id], s.order = one, append(s.order, id)
	s.pays(one, "RECEIVED", "PIX", permit["immediateQrCode"].(map[string]any)["originalValue"].(float64))

	return one
}

func (m *automatic) asaas() *asaas { return m.service.other }

// allows asks for the code that pays and allows the next ones.
func (m *automatic) allows(browser *laraveltest.Client) map[string]any {
	m.t.Helper()
	offer := m.offered(browser)
	if offer.Keep == nil || offer.Keep.UpTo != 100_00 || !slices.Equal(offer.Keep.Ways, []string{"pix"}) {
		m.t.Fatalf("the page offers %+v", offer.Keep)
	}
	shown := m.json(browser, paylinks.Path+"/pay", map[string]any{"way": "pix", "keep": true, "upTo": offer.Keep.UpTo, "email": "sol@example.com"}).AssertOK()
	permit := m.asaas().permit()
	if !strings.Contains(shown.Body, "allow-"+permit["id"].(string)) {
		m.t.Errorf("the page shows %s", shown.Body)
	}

	return permit
}

// asks is what the worker does about the charges that are open.
func (m *automatic) asks() {
	m.t.Helper()
	m.run(`UPDATE core.gateway_charges SET next_at = NOW() - INTERVAL '1 minute' WHERE tenant_id = $1 AND next_at IS NOT NULL`, m.tenant())
	m.asaas().works(m.agencyTeam, 0)
}

// newPix is an agency with an invoice of every month, and its page.
func newPix(t *testing.T) (*automatic, *laraveltest.Client) {
	t.Helper()
	a, service, account := newAsaas(t)
	m := &automatic{agencyTeam: a, service: &stripe{other: service}}
	hour := time.Now().UTC().Hour() // It charges only by day, and this test may run at any time.
	a.run(`UPDATE core.tenants SET default_timezone = $2 WHERE id = $1`, a.tenant(), fmt.Sprintf("Etc/GMT%+d", hour-min(max(hour, 9), 18)))
	a.connects(account, "pix", "boleto").AssertPropCount("errors", 0)
	service.works(a, 2)
	m.first = a.newInvoice(a.owner, billed(a.withDocument("Padaria Sol"), account, "Social", "100", url.Values{"due_on": {inDays(0)}, "repeat": {"month"}}))
	link, _ := a.copiesPay(m.first)

	return m, a.payer(link)
}

// newAutomaticPix is the same after the client paid, and their bank allowed the next ones.
func newAutomaticPix(t *testing.T) (*automatic, map[string]any) {
	t.Helper()
	m, browser := newPix(t)
	permit := m.allows(browser)
	m.asaas().warns(m.agencyTeam, m.asaas().scans(permit), "")
	permit["status"] = "ACTIVE"
	m.asaas().warns(m.agencyTeam, permit, "")
	m.asaas().works(m.agencyTeam, 0)
	if got := m.state(); got != "on " {
		t.Fatalf("the agreement is %q", got)
	}
	m.run(`UPDATE core.gateway_agreements SET agreed_at = NOW() - INTERVAL '40 days' WHERE tenant_id = $1`, m.tenant())
	m.agenda(time.Now())

	return m, permit
}

func TestTheFirstPixAllowsTheNextOnes(t *testing.T) {
	m, browser := newPix(t)
	m.choosesWay(browser, "pix").AssertOK().AssertSee("pix-of-")
	plain := m.asaas().last()
	permit := m.allows(browser)
	if plain["deleted"] != true {
		t.Error("the client has two codes to pay")
	}
	if code := permit["immediateQrCode"].(map[string]any); code["originalValue"] != 100.0 || permit["minLimitValue"] != 100.0 || permit["frequency"] != "MONTHLY" ||
		len(permit["contractId"].(string)) != 32 || permit["description"] != "Social" || permit["value"] != nil {
		t.Errorf("it asks for %v", permit)
	}

	// Back to the common code, and again.
	m.choosesWay(browser, "pix").AssertOK().AssertSee("pix-of-")
	if permit["status"] != "CANCELLED" || !slices.Contains(m.asaas().gone, permit["customerId"].(string)) {
		t.Errorf("the service still has %v", permit)
	}
	permit = m.allows(browser)

	// They paid, and the bank says later whether it allows the next ones.
	m.asaas().warns(m.agencyTeam, m.asaas().scans(permit), "")
	m.asaas().works(m.agencyTeam, 0)
	if page := m.paysAt(browser); page.State != sdk.PayPaid || !strings.HasSuffix(m.state(), "waiting ") {
		t.Errorf("got %q, and the agreement is %q", page.State, m.state())
	}
	permit["status"] = "ACTIVE"
	m.asaas().warns(m.agencyTeam, permit, "")
	m.asaas().works(m.agencyTeam, 0)
	if offer := m.offered(browser); offer.Automatic == nil || offer.Automatic.Way != "pix" || offer.Automatic.UpTo != 100_00 {
		t.Errorf("the page shows %+v", offer.Automatic)
	}
	if got := m.ask(`SELECT COUNT(*)::text FROM core.gateway_payments`); got != "1" {
		t.Errorf("the payment counts %s times", got)
	}
}

func TestABankThatDoesNotAllowTheNextOnes(t *testing.T) {
	m, browser := newPix(t)
	permit := m.allows(browser)
	m.asaas().warns(m.agencyTeam, m.asaas().scans(permit), "")
	m.asaas().works(m.agencyTeam, 0)
	permit["status"] = "REFUSED"
	m.asks()
	if got := m.state(); !strings.HasPrefix(got, "off service") || m.paysAt(browser).State != sdk.PayPaid {
		t.Errorf("the agreement is %q", got)
	}
	m.works()
	if len(m.asaas().gone) != 0 {
		t.Error("a customer who paid is gone")
	}
}

func TestAnAccountWithoutAutomaticPix(t *testing.T) {
	m, browser := newPix(t)
	m.asaas().young = true
	m.json(browser, paylinks.Path+"/pay", map[string]any{"way": "pix", "keep": true, "upTo": 100_00, "email": "sol@example.com"}).AssertStatus(http.StatusUnprocessableEntity).AssertSee("not available")
	if offer := m.offered(browser); offer.Keep != nil || len(m.asaas().gone) != 1 {
		t.Errorf("the page still offers %+v", offer.Keep)
	}
	if one := m.gateways().Connected[0]; !one.KeepsOff {
		t.Error("the agency does not read why")
	}
	m.choosesWay(browser, "pix").AssertOK()
}

func TestPixThatPaysTheNextOnes(t *testing.T) {
	m, permit := newAutomaticPix(t)
	next, before := m.next(), len(m.asaas().order)
	m.due(next, 9)
	sent := m.works()
	if len(sent) != 1 || sent[0].Auto != paylinks.AutoTakes || sent[0].Way != "pix" {
		t.Fatalf("got %+v", sent)
	}
	m.aDayLater()
	if m.works(); len(m.asaas().order) != before {
		t.Error("too early for the bank")
	}
	m.due(next, 8)
	m.works()
	m.works()
	one := m.asaas().last()
	if len(m.asaas().order) != before+1 || one["pixAutomaticAuthorizationId"] != permit["id"] || one["customer"] != permit["customerId"] || one["value"] != 100.0 || one["billingType"] != "PIX" {
		t.Fatalf("it charged %v", one)
	}

	// The bank has the order, so nobody pays it twice, and nothing changes while it waits.
	m.asaas().says[one["id"].(string)] = "SCHEDULED"
	browser := m.payer(sent[0].Path)
	if offer := m.offered(browser); !offer.Scheduled || len(offer.Ways) != 0 || offer.Automatic.What != paylinks.AutoTakes {
		t.Errorf("the page shows %+v", offer)
	}
	m.choosesWay(browser, "pix").AssertStatus(http.StatusConflict)
	m.asks()
	if sent := m.works(); one["deleted"] == true || len(sent) != 0 {
		t.Errorf("it is %v, and wrote %+v", one, sent)
	}
	m.asaas().pays(one, "RECEIVED", "PIX", 100)
	m.asaas().warns(m.agencyTeam, one, "")
	m.asaas().works(m.agencyTeam, 0)
	m.open(m.owner, next).AssertSee("finance.invoice.is_paid")
	if m.works(); len(m.asaas().order) != before+1 {
		t.Error("it charged twice")
	}
}

// There is no time for the bank, so the client pays it.
func TestPixWithoutTimeForTheBank(t *testing.T) {
	m, _ := newAutomaticPix(t)
	before := len(m.asaas().order)
	m.due(m.next(), 6)
	if sent := m.works(); len(sent) != 1 || sent[0].Auto != paylinks.AutoLate {
		t.Errorf("got %+v", sent)
	}
	m.aDayLater()
	if m.works(); len(m.asaas().order) != before {
		t.Error("it asked the bank too late")
	}
}

// scheduled is the next invoice after the bank got the order, and its page.
func (m *automatic) scheduled() (string, map[string]any, *laraveltest.Client) {
	m.t.Helper()
	next, before := m.next(), len(m.asaas().order)
	m.due(next, 8)
	sent := m.works()
	m.aDayLater()
	if m.works(); len(m.asaas().order) != before+1 {
		m.t.Fatal("nobody asked the bank")
	}
	one := m.asaas().last()
	m.asaas().says[one["id"].(string)] = "SCHEDULED"

	return next, one, m.payer(sent[0].Path)
}

func (m *automatic) read() string {
	m.t.Helper()

	return m.ask(`SELECT STRING_AGG(auto, ' ' ORDER BY created_at) FROM core.pay_mails WHERE auto <> ''`)
}

func TestPixThatTheBankRefuses(t *testing.T) {
	m, _ := newAutomaticPix(t)
	_, one, browser := m.scheduled()
	m.asaas().says[one["id"].(string)] = "REFUSED"
	m.asks()
	m.works()
	if one["deleted"] != true || m.read() != "takes refused" {
		t.Errorf("it is %v, and the client read %q", one, m.read())
	}
	if offer := m.offered(browser); offer.Scheduled || len(offer.Ways) == 0 || offer.Automatic.What != paylinks.AutoRefused {
		t.Errorf("the page shows %+v", offer)
	}
	m.choosesWay(browser, "pix").AssertOK()
}

// The bank may say nothing, and the day goes by without the money.
func TestPixThatNeverComes(t *testing.T) {
	m, _ := newAutomaticPix(t)
	_, one, _ := m.scheduled()
	one["status"] = "OVERDUE"
	m.run(`UPDATE core.gateway_charges SET due_on = CURRENT_DATE - 3 WHERE tenant_id = $1 AND agreement_id IS NOT NULL`, m.tenant())
	m.asks()
	m.works()
	if one["deleted"] != true || m.read() != "takes refused" {
		t.Errorf("it is %v, and the client read %q", one, m.read())
	}
}

func TestStoppingPixThatTheBankHas(t *testing.T) {
	m, permit := newAutomaticPix(t)
	next, one, browser := m.scheduled()
	m.sendFrom(browser, paylinks.Path, http.MethodPost, paylinks.Path+"/automatic/stop", nil)
	m.works()
	if permit["status"] != "CANCELLED" || m.state() != "off client forgotten" {
		t.Errorf("the bank still has %v, and the agreement is %q", permit["status"], m.state())
	}
	m.choosesWay(browser, "pix").AssertOK()
	if one["deleted"] != true {
		t.Error("the client may pay twice")
	}
	m.open(m.owner, next+"?tab=activity").AssertSee("finance.activity.auto_off")
}

// The client may also end it in their bank, without a word to the agency.
func TestEndingPixInTheBank(t *testing.T) {
	m, permit := newAutomaticPix(t)
	_, one, _ := m.scheduled()
	permit["status"] = "CANCELLED"
	m.asaas().warns(m.agencyTeam, permit, "")
	m.asaas().works(m.agencyTeam, 0)
	if got := m.state(); !strings.HasPrefix(got, "off service") {
		t.Errorf("the agreement is %q", got)
	}
	m.asks()
	m.works()
	if one["deleted"] != true || m.read() != "takes off" {
		t.Errorf("it is %v, and the client read %q", one, m.read())
	}
}

// The answer to the order got lost, and the same charge goes only once.
func TestPixWhoseAnswerGotLost(t *testing.T) {
	m, _ := newAutomaticPix(t)
	_, one, _ := m.scheduled()
	m.run(`UPDATE core.gateway_charges SET state = 'making', external_id = NULL, next_at = NOW() WHERE tenant_id = $1 AND agreement_id IS NOT NULL`, m.tenant())
	before := len(m.asaas().order)
	m.asaas().works(m.agencyTeam, 0)
	if got := m.ask(`SELECT external_id FROM core.gateway_charges WHERE agreement_id IS NOT NULL`); got != one["id"] || len(m.asaas().order) != before {
		t.Errorf("got %q, with %d charges more", got, len(m.asaas().order)-before)
	}
}
