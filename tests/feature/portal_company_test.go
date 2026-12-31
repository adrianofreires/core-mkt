package feature_test

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/corrections"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/sdk"
)

const portalCompany = corrections.Path

func newCompanyTeam(t *testing.T) *agencyTeam {
	t.Helper()
	a := newPortalTeam(t)
	a.opens("company", true)

	return a
}

// checks invites someone who sees the data of the company.
func (a *agencyTeam) checks(client, name string) (browser *laraveltest.Client, contact string) {
	a.t.Helper()
	email := strings.ToLower(name) + "@client-" + a.domain
	contact = a.contactOf(client, name, email)

	return a.enters(a.invited(contact, email, map[string]any{"areas": []string{"company"}})), contact
}

// corrects asks for a correction, and returns the page after it.
func (a *agencyTeam) corrects(browser *laraveltest.Client, text map[string]string, filled map[string][]string, note string) *webtest.Response {
	a.t.Helper()
	a.open(browser, portalCompany).AssertInertia("PortalCompany")

	return a.sendFrom(browser, portalCompany, http.MethodPost, portalCompany+"/corrections", map[string]any{"text": text, "custom": filled, "note": note})
}

func (a *agencyTeam) company(browser *laraveltest.Client) corrections.Page {
	a.t.Helper()

	return a.open(browser, portalCompany).AssertInertia("PortalCompany").Prop[corrections.Page]("company")
}

// decides answers what waits.
func (a *agencyTeam) decides(browser *laraveltest.Client, client string, pick, why map[string]string) *webtest.Response {
	a.t.Helper()
	id := a.open(a.owner, client).Prop[corrections.Review]("correction").ID

	return a.sendFrom(browser, client, http.MethodPost, client+"/corrections/"+id, map[string]any{"pick": pick, "why": why})
}

func fieldOf(fields []corrections.Field, name string) corrections.Field {
	at := slices.IndexFunc(fields, func(one corrections.Field) bool { return one.Name == name })
	if at < 0 {
		return corrections.Field{}
	}

	return fields[at]
}

// A contact asks, somebody of the team decides about each field, and only then something changes.
func TestTheClientAsksForACorrection(t *testing.T) {
	a := newCompanyTeam(t)
	activation(a.owner, a.domain, "brazil", true)
	shown := a.newField("core.client", "Opening hours", custom.Text, nil)
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/fields/"+shown.ID, map[string]any{"on": true}).AssertPropMissing("errors.form")
	hidden := a.newField("core.client", "Margin", custom.Text, nil)
	client := clientsPath + "/" + a.post(a.owner, clientsPath, func() url.Values {
		sent := brazilian("organization", "Aurora", "11.222.333/0001-81", "legalName", "Aurora Ltda", "email", "old@example.com", "phone", "+55 11 5555-0100", "street", "Rua Um")
		sent["custom["+shown.Input()+"][]"], sent["custom["+hidden.Input()+"][]"] = []string{"9 to 5"}, []string{"Secret 40"}

		return sent
	}()).AssertInertia("Client").Prop[string]("client.id")
	bia := a.limited("bia", "assigned_accounts")
	a.allowMembers("core.parties.read", "core.parties.write")
	a.put(a.owner, client+"/team", url.Values{"team[]": {a.member("bia")}}).AssertPropMissing("errors.form")
	marina, _ := a.checks(client, "Marina")
	hours := shown.Input()

	page := a.open(marina, portalCompany).AssertDontSee("Margin").AssertDontSee("Secret 40").AssertDontSee(hidden.ID).Prop[corrections.Page]("company")
	names := []string{}
	for _, field := range page.Fields {
		names = append(names, field.Name)
	}
	if want := []string{"name", "legalName", "document", "email", "phone", "website", "address", hours}; !slices.Equal(names, want) {
		t.Fatalf("the client reads %q, want %q", names, want)
	}
	if page.Asked != nil || page.Answer != nil || page.Checked != nil || page.Form.Pack == nil || fieldOf(page.Fields, hours).Cell.Text != "9 to 5" || page.Form.Values["street"] != "Rua Um" {
		t.Errorf("the page is %+v, with the form %+v", page, page.Form)
	}

	// What is wrong stops there, and an unknown field changes nothing.
	for field, value := range map[string]string{"document": "11.222.333/0001-82", "email": "not an e-mail", "website": "javascript:alert(1)", "name": " "} {
		if page := a.corrects(marina, map[string]string{field: value}, nil, "").AssertProp("status", nil); page.Prop[map[string]string]("errors")[field] == "" {
			t.Errorf("%s: %q says nothing: %v", field, value, page.Prop[map[string]string]("errors"))
		}
	}
	a.corrects(marina, map[string]string{"phone": strings.Repeat("1", 41)}, nil, "").AssertProp("errors.phone", "Use at most 40 characters.")
	a.corrects(marina, nil, nil, strings.Repeat("a", 1001)).AssertProp("errors.note", "Use at most 1000 characters.")
	a.corrects(marina, map[string]string{"name": " Aurora ", "country": "US", "kind": "person"}, map[string][]string{hidden.Input(): {"1"}}, " ").
		AssertProp("errors.form", "Change something or write what is wrong.")

	a.relay()
	a.clear(a.owner)
	a.clear(bia)
	a.corrects(marina, map[string]string{"email": "new@example.com", "phone": "+55 11 5555-0199", "street": "Rua Dois", "number": "20"}, map[string][]string{hours: {"8 to 6"}}, "We moved.").
		AssertPropMissing("errors.form").AssertProp("status", "The request was sent. The agency will check it.")
	a.corrects(marina, map[string]string{"email": "other@example.com"}, nil, "").AssertProp("errors.form", "This request changed meanwhile. Look at it again.")
	page = a.company(marina)
	if page.Asked == nil || !page.Asked.Yours || page.Asked.By != "Marina" || page.Asked.Count != 4 || page.Asked.Note != "We moved." {
		t.Fatalf("the request is %+v", page.Asked)
	}
	if one := fieldOf(page.Fields, "email"); one.Cell.Text != "old@example.com" || one.Wanted == nil || one.Wanted.Text != "new@example.com" {
		t.Errorf("the e-mail is %+v", one)
	}
	a.open(a.owner, client).AssertProp("client.email", "old@example.com") // Nothing changed.

	// Whoever takes care of the client hears of it, and not the owner.
	a.relay()
	if got := a.received(bia); len(got) != 1 || got[0].Kind != notices.CompanyAsked || got[0].Title != "Aurora" {
		t.Errorf("the team hears %+v", got)
	}
	a.assertNotices(a.owner)

	// Whoever may not edit the client neither reads the request nor answers it.
	a.allowMembers("core.parties.read")
	a.open(bia, client).AssertProp("correction", nil)
	a.decides(bia, client, map[string]string{"email": "new"}, nil).AssertStatus(http.StatusForbidden)
	a.allowMembers("core.parties.read", "core.parties.write")

	review := a.open(bia, client).Prop[corrections.Review]("correction")
	if review.By != "Marina" || review.Note != "We moved." || len(review.Fields) != 4 || fieldOf(review.Fields, "address").Wanted == nil {
		t.Errorf("the team reads %+v", review)
	}
	a.decides(bia, client, map[string]string{"email": "new", "phone": "maybe"}, nil).AssertProp("errors.phone", "Choose one of the two.").AssertProp("errors.address", "Choose one of the two.")
	a.open(a.owner, client).AssertProp("client.email", "old@example.com")
	a.decides(bia, client, map[string]string{"email": "new", "phone": "old", "address": "new", hours: "new"}, map[string]string{"phone": "This one is right."}).
		AssertPropMissing("errors.form").AssertProp("status", "Done. The client reads the answer in the portal.").
		AssertProp("client.email", "new@example.com").AssertProp("client.phone", "+55 11 5555-0100").AssertProp("client.address.street", "Rua Dois").
		AssertProp("client.address.number", "20").AssertProp("client.document", "11.222.333/0001-81").AssertProp("correction", nil)
	a.open(a.owner, client).AssertSee("8 to 6").AssertSee("Secret 40")
	a.sendFrom(bia, client, http.MethodPost, client+"/corrections/"+review.ID, map[string]any{"pick": map[string]string{"email": "old"}}).
		AssertProp("errors.form", "This request changed meanwhile. Look at it again.")

	// The e-mail does not go once they have read the answer.
	if sent := a.toClients(soon(), nil); len(sent) != 1 || len(sent[0].Items) != 1 {
		t.Errorf("the e-mails are %+v", sent)
	}
	page = a.company(marina)
	if page.Asked != nil || page.Answer == nil || !slices.Equal(page.Answer.Took, []string{"email", "address", hours}) || !slices.Equal(page.Answer.Kept, []corrections.Kept{{Name: "phone", Why: "This one is right."}}) {
		t.Errorf("the answer is %+v", page.Answer)
	}
	if n := countRows(t, a.domain, `SELECT count(*) FROM core.client_corrections WHERE wants = '{}' AND note = ''`); n != 1 {
		t.Error("what the client asked for is still kept")
	}
	a.relay()
	a.assertTold(marina, "checked Aurora")
	a.open(a.owner, client+"/history").AssertSee("company_asked").AssertSee("company_answered").AssertSee("new@example.com").AssertDontSee("We moved.")
}

// Confirming says who read the data as it is, and stops counting once something changes.
func TestTheClientConfirmsTheData(t *testing.T) {
	a := newCompanyTeam(t)
	client := a.newClient(a.owner, "Aurora")
	marina, _ := a.checks(client, "Marina")
	confirm := func(seen string) *webtest.Response {
		return a.sendFrom(marina, portalCompany, http.MethodPost, portalCompany+"/confirm", map[string]any{"seen": seen})
	}
	first := a.company(marina)
	confirm("x").AssertProp("errors.form", "The data changed while you were reading. Check it again.")
	confirm(first.Seen).AssertProp("status", "Thank you. The agency knows that everything is right.").AssertProp("company.checked.by", "Marina")
	a.open(a.owner, client).AssertProp("checked.by", "Marina")
	a.open(a.owner, client+"/history").AssertSee("company_confirmed")

	a.put(a.owner, client, url.Values{"kind": {"organization"}, "name": {"Aurora Café"}}).AssertPropMissing("errors.name")
	a.open(a.owner, client).AssertProp("checked", nil)
	if page := a.company(marina); page.Checked != nil || page.Seen == first.Seen {
		t.Errorf("the page is %+v", page)
	}
	confirm(first.Seen).AssertProp("errors.form", "The data changed while you were reading. Check it again.")

	// A message alone is a request too. Another contact of the company sees it, and may take it back.
	a.corrects(marina, nil, nil, "Is the address right?").AssertProp("company.asked.count", 0)
	confirm(a.company(marina).Seen).AssertProp("errors.form", "This request changed meanwhile. Look at it again.")
	paulo, _ := a.checks(client, "Paulo")
	page := a.company(paulo)
	if page.Asked == nil || page.Asked.Yours || page.Asked.By != "Marina" {
		t.Fatalf("the request is %+v", page.Asked)
	}
	cancel := func(id string) *webtest.Response {
		return a.sendFrom(paulo, portalCompany, http.MethodDelete, portalCompany+"/corrections/"+id, nil)
	}
	cancel(sdk.NewID()).AssertProp("errors.form", "This request changed meanwhile. Look at it again.")
	cancel(page.Asked.ID).AssertProp("status", "The request was canceled.").AssertProp("company.asked", nil)
	a.open(a.owner, client).AssertProp("correction", nil)

	a.corrects(marina, nil, nil, "Hello").AssertPropMissing("errors.form")
	a.decides(a.owner, client, nil, nil).AssertProp("correction", nil)
	if answer := a.company(marina).Answer; answer == nil || len(answer.Took)+len(answer.Kept) != 0 {
		t.Errorf("the answer is %+v", answer)
	}
	// Somebody changed it by hand meanwhile, so there is nothing to choose.
	a.corrects(marina, map[string]string{"phone": "123"}, nil, "").AssertPropMissing("errors.form")
	a.put(a.owner, client, url.Values{"kind": {"organization"}, "name": {"Aurora Café"}, "phone": {"123"}}).AssertPropMissing("errors.name")
	a.decides(a.owner, client, nil, nil).AssertPropMissing("errors.form").AssertProp("client.phone", "123")
	if answer := a.company(marina).Answer; answer == nil || !slices.Equal(answer.Took, []string{"phone"}) {
		t.Errorf("the answer is %+v", answer)
	}
}

func TestWhoReachesTheDataOfTheCompany(t *testing.T) {
	a := newCompanyTeam(t)
	ours, theirs := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	marina, contact := a.checks(ours, "Marina")
	rafael, _ := a.checks(theirs, "Rafael")
	outsider, _ := a.contact(ours, "Olga") // Only the brand.
	waits := a.corrects(rafael, map[string]string{"name": "Boreal Two"}, nil, "").Prop[corrections.Page]("company").Asked.ID

	a.open(marina, portalCompany).AssertDontSee("Boreal")
	a.sendFrom(marina, portalCompany, http.MethodDelete, portalCompany+"/corrections/"+waits, nil).AssertProp("errors.form", "This request changed meanwhile. Look at it again.")
	// The request of a client is not one of another, nor for the address of another.
	a.sendFrom(a.owner, ours, http.MethodPost, ours+"/corrections/"+waits, map[string]any{"pick": map[string]string{"name": "new"}}).AssertProp("errors.form", "This request changed meanwhile. Look at it again.")
	a.open(a.owner, theirs).AssertProp("client.name", "Boreal").AssertProp("correction.by", "Rafael")
	bia := a.limited("bia", "assigned_accounts")
	a.allowMembers("core.parties.read", "core.parties.write")
	a.sendJSON(bia, http.MethodPost, theirs+"/corrections/"+waits, map[string]any{"pick": map[string]string{"name": "new"}}).AssertNotFound()

	closed := func(who string, browser *laraveltest.Client) {
		t.Helper()
		if page := a.open(browser, portalCompany); page.Status != http.StatusNotFound {
			t.Errorf("%s: the page answers %d", who, page.Status)
		}
		for path, method := range map[string]string{"/corrections": http.MethodPost, "/corrections/" + waits: http.MethodDelete, "/confirm": http.MethodPost} {
			if got := a.inPortal(browser, method, portalCompany+path, map[string]any{"text": map[string]string{"name": "X"}, "seen": "x"}); got.Status != http.StatusNotFound {
				t.Errorf("%s: %s answers %d", who, path, got.Status)
			}
		}
	}
	closed("without the area", outsider)

	viewer := a.previews(a.owner, ours, idIn(contact))
	seen := a.company(viewer).Seen
	a.inPortal(viewer, http.MethodPost, portalCompany+"/confirm", map[string]any{"seen": seen})
	a.inPortal(viewer, http.MethodPost, portalCompany+"/corrections", map[string]any{"text": map[string]string{"name": "X"}})
	if n := countRows(t, a.domain, `SELECT count(*) FROM core.client_corrections`) + countRows(t, a.domain, `SELECT count(*) FROM core.client_confirmations`); n != 1 {
		t.Errorf("a preview left something: %d rows", n)
	}

	a.opens("company", false)
	closed("the area is off", marina)
	a.opens("company", true)
	a.post(a.owner, theirs+"/archive", nil)
	a.assertOut("client archived", rafael)
}
