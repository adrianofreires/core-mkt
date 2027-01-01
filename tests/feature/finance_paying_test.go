package feature_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/sdk"
)

var openDoor = portal.Door{Mode: portal.Open, Mails: true}

// toPayers returns the e-mails about invoices that leave at a moment, which the server of e-mail answers with answer.
func (a *agencyTeam) toPayers(door portal.Door, now time.Time, answer error) (sent []paylinks.Letter) {
	a.t.Helper()
	store := &paylinks.Store{DB: a.app(), Reg: registry().Behind(door), Door: door}
	err := store.Work(a.t.Context(), now, func(_ context.Context, one paylinks.Letter) error {
		if one.Tenant != a.tenant() {
			return nil
		}
		sent = append(sent, one)

		return answer
	})
	if (err != nil) != (answer != nil && len(sent) > 0) {
		a.t.Errorf("got %v", err)
	}

	return sent
}

// paymail sends an invoice, and returns the e-mail that leaves.
func (a *agencyTeam) paymail(invoice, email, message string) paylinks.Letter {
	a.t.Helper()
	a.sendFrom(a.owner, invoice, http.MethodPost, invoice+"/paying", map[string]any{"email": email, "message": message}).
		AssertPropCount("errors", 0).AssertProp("status", "The e-mail to "+strings.ToLower(email)+" is on its way.")
	sent := a.toPayers(openDoor, time.Now(), nil)
	if len(sent) != 1 {
		a.t.Fatalf("want one e-mail, and got %+v", sent)
	}

	return sent[0]
}

// payer is a browser that opened the link.
func (a *agencyTeam) payer(link string) *laraveltest.Client {
	a.t.Helper()
	browser := a.client.NewBrowser()
	openLink(browser, a.domain, paylinks.Path, tokenOf(link))

	return browser
}

func (a *agencyTeam) paysAt(browser *laraveltest.Client) sdk.PayPage {
	a.t.Helper()

	return a.open(browser, paylinks.Path).AssertInertia("GuestInvoice").AssertProp("step", "").Prop[sdk.PayPage]("page")
}

func (a *agencyTeam) payDesk(browser *laraveltest.Client, invoice string) *modules.PayDesk {
	a.t.Helper()

	return a.open(browser, invoice).AssertOK().Prop[*modules.PayDesk]("paying")
}

func (a *agencyTeam) copiesPay(invoice string) (string, *webtest.Response) {
	a.t.Helper()
	answer := a.sendFrom(a.owner, invoice, http.MethodPost, invoice+"/paying/link", nil)
	var said struct{ Link string }
	_ = json.Unmarshal([]byte(answer.Body), &said)

	return said.Link, answer
}

func linesToPay(page sdk.PayPage) string {
	all := []string{}
	for _, line := range page.Lines {
		all = append(all, line.Name+"="+sdk.PointText(line.Amount, 2))
	}

	return strings.Join(all, "; ")
}

func TestAClientReadsAnInvoiceByALink(t *testing.T) {
	a := newFinanceTeam(t, portalIn("on"))
	itau := a.newAccount("Itaú", "0 BRL")
	a.run(`UPDATE mod_finance.accounts SET how_to_pay = 'Pix: 123' WHERE tenant_id = $1`, a.tenant())
	sol := a.newClient(a.owner, "Padaria Sol")
	a.run(`UPDATE core.parties SET locale = 'pt-BR', primary_email = 'Sol@Example.com' WHERE tenant_id = $1 AND id = $2`, a.tenant(), idIn(sol))
	a.newCompany("Aurora Ltda", map[string]any{"document": "123.456"})
	invoice := a.newInvoice(a.owner, billed(sol, itau, "Site", "1000", url.Values{"fine": {"2"}, "note": {"Bad payer"}}))

	desk := a.payDesk(a.owner, invoice)
	if !desk.Asks || !desk.Sends || !desk.Mails || !desk.Copies || desk.Closed || desk.Email != "sol@example.com" || desk.Locale != "pt-BR" || len(desk.Sent) > 0 {
		t.Errorf("got %+v", desk)
	}
	one := a.paymail(invoice, "Ana@Example.com", "Hi, Ana")
	if one.Email != "ana@example.com" || one.Locale != "pt-BR" || one.Client != "Padaria Sol" || one.Number != "Fatura 1" || one.Title != "Site" ||
		!strings.Contains(one.Amount, "1.020,00") || one.Said != "Hi, Ana" || !strings.HasPrefix(one.Path, "/g/invoice#") {
		t.Errorf("got %+v", one)
	}

	// The client reads it in their own language, with what they owe today, and nothing of the team.
	ana := a.payer(one.Path)
	shown := a.open(ana, paylinks.Path).AssertOK()
	page := a.paysAt(ana)
	if page.Number != "Fatura 1" || page.To != "Padaria Sol" || page.State != sdk.PayLate || page.Pay != 1020_00 || page.Currency != "BRL" || page.How != "Pix: 123" ||
		page.From != "Aurora Ltda" || page.Document != "123.456" {
		t.Errorf("got %+v", page)
	}
	assertText(t, "the lines", linesToPay(page), "Site=1000.00; Total=1000.00; Multa e juros até hoje=20.00; Para pagar hoje=1020.00")
	for _, part := range []string{"Bad payer", "retainers", "Itaú", idIn(sol), idIn(invoice)} {
		if strings.Contains(shown.Body, part) {
			t.Errorf("the page has %q", part)
		}
	}
	assertText(t, "who keeps it", shown.Header.Get("Cache-Control"), "no-store")
	file := a.open(ana, paylinks.Path+"/file").AssertOK()
	if !strings.HasPrefix(file.Body, "%PDF-") || !strings.Contains(file.Header.Get("Content-Disposition"), "fatura-1.pdf") {
		t.Errorf("got %q", file.Header.Get("Content-Disposition"))
	}

	// Only the page on a screen counts as open.
	if desk = a.payDesk(a.owner, invoice); len(desk.Sent) != 1 || desk.Sent[0].Email != "ana@example.com" || desk.Sent[0].At == "" || desk.Sent[0].Opened != "" || desk.Email != "ana@example.com" {
		t.Errorf("got %+v", desk)
	}
	ana.Post(a.url(paylinks.Path+"/visits"), nil).AssertStatus(http.StatusNoContent)
	if desk = a.payDesk(a.owner, invoice); desk.Sent[0].Opened == "" {
		t.Error("the team does not learn that the page was open")
	}

	// The same link says what happened after.
	day := inDays(0)
	a.resolve(a.owner, invoice, "receive", url.Values{"day": {day}, "amount": {"500"}, "rest": {"open"}}).AssertPropCount("errors", 0)
	page = a.paysAt(ana)
	if page.State != sdk.PayLate || len(page.Receipts) != 1 || page.Receipts[0] != (sdk.PayReceipt{Day: day, Amount: 500_00}) || page.Pay >= 1020_00 || page.Pay < 500_00 {
		t.Errorf("got %+v", page)
	}
	another := a.newInvoice(a.owner, billed(sol, itau, "Blog", "200", nil))
	assertText(t, "the next address", a.payDesk(a.owner, another).Email, "ana@example.com")

	// Another tab of the team stops it, and then it says nothing.
	a.sendFrom(a.owner, invoice, http.MethodPost, invoice+"/paying/stop", nil).AssertProp("status", "The links no longer work.")
	a.open(ana, paylinks.Path).AssertProp("step", "dead").AssertPropMissing("page")
	a.open(ana, paylinks.Path+"/file").AssertNotFound()
	a.open(a.payer(one.Path), paylinks.Path).AssertProp("step", "dead")
	a.open(a.client.NewBrowser(), paylinks.Path).AssertProp("step", "again")
}

func TestHowAnInvoiceEndsForTheClient(t *testing.T) {
	a := newFinanceTeam(t, portalIn("on"))
	itau := a.newAccount("Itaú", "0 BRL")
	sol := a.newClient(a.owner, "Padaria Sol")
	ahead := url.Values{"due_on": {monthBack(-1, 20)}, "discount": {"10"}, "withheld": {"1.5"}}
	open := func(title string, more url.Values) (string, *laraveltest.Client) {
		invoice := a.newInvoice(a.owner, billed(sol, itau, title, "1000", more))
		link, _ := a.copiesPay(invoice)

		return invoice, a.payer(link)
	}

	early, browser := open("Early", ahead)
	page := a.paysAt(browser)
	if page.State != sdk.PayOpen || !strings.Contains(linesToPay(page), "To pay today=") || !strings.Contains(linesToPay(page), "Tax to withhold, 1.5%=-") {
		t.Errorf("got %+v", page)
	}
	// What the page asks for is what the payment expects.
	a.refuses(a.resolve(a.owner, early, "receive", url.Values{"day": {inDays(0)}, "amount": {sdk.PointText(page.Pay-1, 2)}, "rest": {""}}), "rest", "")
	a.resolve(a.owner, early, "receive", url.Values{"day": {inDays(0)}, "amount": {sdk.PointText(page.Pay, 2)}, "rest": {"early"}}).AssertPropCount("errors", 0)
	page = a.paysAt(browser)
	if page.State != sdk.PayPaid || page.Pay != 0 || page.How != "" {
		t.Errorf("got %+v", page)
	}
	if desk := a.payDesk(a.owner, early); desk.Asks || desk.Sends || !desk.Stops || len(desk.Sent) != 1 || desk.Sent[0].Email != "" {
		t.Errorf("got %+v", desk)
	}
	if link, _ := a.copiesPay(early); link != "" {
		t.Error("a paid invoice has a new link")
	}

	given, browser := open("Given", nil)
	a.resolve(a.owner, given, "receive", url.Values{"day": {inDays(-1)}, "amount": {"1000"}}).AssertPropCount("errors", 0)
	a.resolve(a.owner, given, "refund", url.Values{"day": {inDays(0)}, "amount": {"400"}, "reason": {"Secret"}}).AssertPropCount("errors", 0)
	if page = a.paysAt(browser); page.State != sdk.PayReturnedPartly {
		t.Errorf("got %+v", page)
	}
	a.resolve(a.owner, given, "refund", url.Values{"day": {inDays(0)}, "amount": {"600"}, "reason": {"Secret"}}).AssertPropCount("errors", 0)
	if page = a.paysAt(browser); page.State != sdk.PayReturned || strings.Contains(a.open(browser, paylinks.Path).Body, "Secret") {
		t.Errorf("got %+v", page)
	}

	void, browser := open("Void", nil)
	a.resolve(a.owner, void, "void", url.Values{"reason": {"Secret"}}).AssertPropCount("errors", 0)
	page = a.paysAt(browser)
	if page.State != sdk.PayVoid || len(page.Lines) > 0 || page.Pay != 0 || strings.Contains(a.open(browser, paylinks.Path).Body, "Secret") {
		t.Errorf("got %+v", page)
	}
	a.open(browser, paylinks.Path+"/file").AssertNotFound()
}

func TestWhoSendsAnInvoice(t *testing.T) {
	a := newFinanceTeam(t, portalIn("on"))
	itau := a.newAccount("Itaú", "0 BRL")
	sol, lua := a.newClient(a.owner, "Padaria Sol"), a.newClient(a.owner, "Oficina Lua")
	a.newContact(a.owner, sol, "Ana Sol") // contact@example.com
	site, blog, logo := a.newInvoice(a.owner, billed(sol, itau, "Site", "1000", nil)), a.newInvoice(a.owner, billed(sol, itau, "Blog", "10", nil)), a.newInvoice(a.owner, billed(lua, itau, "Logo", "300", nil))
	send := func(browser *laraveltest.Client, email string) *webtest.Response {
		return a.sendFrom(browser, site, http.MethodPost, site+"/paying", map[string]any{"email": email, "message": ""})
	}
	a.refuses(send(a.owner, "ana"), "email", "")
	a.refuses(a.sendFrom(a.owner, site, http.MethodPost, site+"/paying", map[string]any{"email": "ana@example.com", "message": strings.Repeat("a", 501)}), "message", "500")

	// Who only reads the finances sees the page, and who does not see the client finds nothing.
	a.allow("Team member", "core.parties.read", "finance.read")
	bia := a.limited("bia", "all")
	if desk := a.payDesk(bia, site); desk.Sends || desk.Stops {
		t.Errorf("got %+v", desk)
	}
	a.open(bia, site+"/paying").AssertInertia("GuestInvoice").AssertProp("back", site)
	a.open(bia, site)
	if answer := send(bia, "ana@example.com"); answer.Status != http.StatusForbidden && answer.Status != http.StatusNotFound {
		t.Errorf("got %d", answer.Status)
	}
	leo := a.limited("leo", "assigned_accounts")
	a.open(leo, site+"/paying").AssertNotFound()

	// Many at once: each one to its own client, and who has no address stays out.
	a.bulk(a.owner, invoicesPath, "send", []string{site, blog, logo}, nil, nil)
	sent := a.toPayers(openDoor, time.Now(), nil)
	titles := []string{}
	for _, one := range sent {
		titles = append(titles, one.Title+" "+one.Email)
	}
	slices.Sort(titles)
	assertText(t, "who received", strings.Join(titles, ", "), "Blog contact@example.com, Site contact@example.com")

	// The same address receives five in a day, and never two at once.
	for range 4 {
		a.paymail(site, "contact@example.com", "")
	}
	a.refuses(send(a.owner, "contact@example.com"), "pay", "5 e-mails")
	send(a.owner, "ana@example.com").AssertPropCount("errors", 0)
	a.refuses(send(a.owner, "ana@example.com"), "pay", "on its way")

	// The server of e-mail fails, and the card says so after the last try.
	for now := time.Now(); ; now = now.Add(200 * time.Hour) {
		if len(a.toPayers(openDoor, now, errors.New("down"))) == 0 {
			break
		}
	}
	for _, one := range a.payDesk(a.owner, site).Sent {
		if one.Email == "ana@example.com" && one.Failed != "failed" {
			t.Errorf("got %+v", one)
		}
	}

	// An e-mail that waits says nothing once nothing is owed.
	send(a.owner, "paid@example.com").AssertPropCount("errors", 0)
	a.resolve(a.owner, site, "void", url.Values{"reason": {"Twice"}}).AssertPropCount("errors", 0)
	if sent := a.toPayers(openDoor, time.Now(), nil); len(sent) > 0 {
		t.Errorf("got %+v", sent)
	}
	a.refuses(send(a.owner, "ana@example.com"), "pay", "Nothing is left")
}

func TestAnInvoiceWaitsForTheDoorOfTheClients(t *testing.T) {
	closed := newFinanceTeam(t)
	itau := closed.newAccount("Itaú", "0 BRL")
	invoice := closed.newInvoice(closed.owner, billed(closed.newClient(closed.owner, "Padaria Sol"), itau, "Site", "1000", nil))
	if desk := closed.payDesk(closed.owner, invoice); !desk.Closed || desk.Sends {
		t.Errorf("got %+v", desk)
	}
	closed.open(closed.owner, invoice+"/paying").AssertInertia("GuestInvoice") // The team sees it before anybody else.
	closed.refuses(closed.sendFrom(closed.owner, invoice, http.MethodPost, invoice+"/paying", map[string]any{"email": "ana@example.com"}), "pay", "closed")
	closed.open(closed.client.NewBrowser(), paylinks.Path).AssertNotFound()
	for _, one := range closed.open(closed.owner, invoicesPath).Prop[[]sdk.Bulk]("bulk") {
		if one.Name == "send" {
			t.Error("the list offers to send what nobody can open")
		}
	}

	a := newFinanceTeam(t, portalIn("test", "ana@example.com"))
	itau = a.newAccount("Itaú", "0 BRL")
	invoice = a.newInvoice(a.owner, billed(a.newClient(a.owner, "Padaria Sol"), itau, "Site", "1000", nil))
	if desk := a.payDesk(a.owner, invoice); !desk.Sends || desk.Copies {
		t.Errorf("got %+v", desk)
	}
	a.refuses(a.sendFrom(a.owner, invoice, http.MethodPost, invoice+"/paying", map[string]any{"email": "leo@example.com"}), "email", "list")
	if link, _ := a.copiesPay(invoice); link != "" {
		t.Error("a link that nobody can check left during the test")
	}
	a.sendFrom(a.owner, invoice, http.MethodPost, invoice+"/paying", map[string]any{"email": "ana@example.com"}).AssertPropCount("errors", 0)
}
