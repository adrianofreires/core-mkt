package feature_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/tests"
)

const (
	groupsPath = settingsPath + "/client-groups"
	rulesPath  = settingsPath + "/clients"
)

// tabs are the parts of the page of a client, as a person sees them.
func (a *agencyTeam) tabs(browser *laraveltest.Client, client string) (names []string) {
	a.t.Helper()
	for _, tab := range a.open(browser, client).AssertInertia("Client").Prop[[]struct {
		Name string `json:"name"`
	}]("tabs") {
		names = append(names, tab.Name)
	}

	return names
}

func (a *agencyTeam) newGroup(name string) string {
	a.t.Helper()
	for _, group := range a.post(a.owner, groupsPath, url.Values{"name": {name}}).AssertProp("status", "The group was created.").Prop[[]listed]("groups") {
		if group.Name == name {
			return group.ID
		}
	}
	a.t.Fatalf("there is no group %q", name)

	return ""
}

// clientWith creates a client with these fields and returns its page.
func (a *agencyTeam) clientWith(browser *laraveltest.Client, name string, more url.Values) string {
	a.t.Helper()
	fields := url.Values{"kind": {"organization"}, "name": {name}}
	maps.Copy(fields, more)

	return clientsPath + "/" + a.post(browser, clientsPath, fields).AssertInertia("Client").Prop[string]("client.id")
}

// sendJSON sends a form with an image inside, as the browser does.
func (a *agencyTeam) sendJSON(browser *laraveltest.Client, method, path string, body map[string]any) *webtest.Response {
	a.t.Helper()

	return a.sendFrom(browser, clientsPath, method, path, body)
}

// sendFrom sends it from a page, where the answer comes back to.
func (a *agencyTeam) sendFrom(browser *laraveltest.Client, page, method, path string, body map[string]any) *webtest.Response {
	a.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		a.t.Fatal(err)
	}
	request := httptest.NewRequest(method, a.url(path), strings.NewReader(string(raw)))
	request.Header.Set("Content-Type", "application/json")

	return browser.From(a.url(page)).Do(request)
}

func tinyPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var file bytes.Buffer
	if err := png.Encode(&file, image.NewNRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}

	return file.Bytes()
}

// What this delivery promises: a tab is only for whoever may see it, and its address does not exist for anyone else.
func TestEachTabOfAClientIsOnlyForWhoeverMaySeeIt(t *testing.T) {
	a := newProjectTeam(t, vaultOn())
	mine, other := a.newClient(a.owner, "Mine"), a.newClient(a.owner, "Other")
	a.newProject(a.owner, "Website", url.Values{"client": {idIn(mine)}})
	a.newProject(a.owner, "Secret", url.Values{"client": {idIn(other)}})
	bia := a.limited("bia", "assigned_accounts")
	a.put(a.owner, mine+"/team", url.Values{"team[]": {a.member("bia")}}).AssertPropMissing("errors.form")

	all := []string{"", "contacts", "brand", "channels", "contracts", "projects", "projects-tasks", "files", "comments", "notes", "accesses", "history"}
	without := func(tab string) []string {
		return slices.DeleteFunc(slices.Clone(all), func(one string) bool { return one == tab })
	}
	check := func(who string, browser *laraveltest.Client, client string, want []string) {
		t.Helper()
		if len(want) > 0 {
			if got := a.tabs(browser, client); !slices.Equal(got, want) {
				t.Errorf("%s sees the tabs %q, want %q", who, got, want)
			}
		}
		for _, tab := range all[1:] {
			res := a.open(browser, client+"/"+tab)
			if slices.Contains(want, tab) {
				res.AssertInertia("Client").AssertProp("tab", tab)
			} else if res.Status != http.StatusNotFound {
				t.Errorf("%s gets %d at %s, want 404", who, res.Status, tab)
			}
		}
	}
	check("the owner", a.owner, mine, all)
	// Contracts start with the owner alone.
	check("a member", bia, mine, slices.DeleteFunc(without("accesses"), func(tab string) bool { return tab == "contracts" }))
	check("a member, at the client of someone else", bia, other, nil)

	a.allowMembers("core.parties.read")
	check("someone without projects", bia, mine, []string{"", "contacts", "brand", "channels", "files", "comments", "notes", "history"})
	a.open(bia, mine).AssertDontSee("Website")
	a.allowMembers("projects.read")
	for _, tab := range all {
		if res := a.open(bia, mine+"/"+tab); res.Status != http.StatusForbidden && res.Status != http.StatusNotFound {
			t.Errorf("someone without clients gets %d at %q", res.Status, tab)
		}
	}
	for _, tab := range []string{"invented", "passwords", "clients", "contacts/x", "archive"} {
		if res := a.open(a.owner, mine+"/"+tab); res.Status != http.StatusNotFound && res.Status != http.StatusMethodNotAllowed {
			t.Errorf("the address %q answers %d", tab, res.Status)
		}
	}
}

func TestTheTabsShowTheRecordsOfTheClient(t *testing.T) {
	a := newProjectTeam(t)
	bakery, studio := a.newClient(a.owner, "Bakery"), a.newClient(a.owner, "Studio")
	site := a.newProject(a.owner, "Website", url.Values{"client": {idIn(bakery)}})
	a.newProject(a.owner, "Film", url.Values{"client": {idIn(studio)}})
	a.newProject(a.owner, "Internal", nil)
	a.newTask(a.owner, "Photos", url.Values{"relation": {"project:" + idIn(site)}})
	a.newTask(a.owner, "Call", url.Values{"relation": {"client:" + idIn(bakery)}})
	a.newTask(a.owner, "Film the shop", url.Values{"relation": {"client:" + idIn(studio)}})
	titles := func(address string) (names []string) {
		for _, row := range a.open(a.owner, address).AssertInertia("Client").Prop[[]taskRow]("children.list.rows") {
			names = append(names, row.Title)
		}
		slices.Sort(names)

		return names
	}
	for address, want := range map[string][]string{
		bakery + "/projects":                          {"Website"},
		bakery + "/projects?client=" + idIn(studio):   {},
		bakery + "/projects-tasks":                    {"Call", "Photos"},
		bakery + "/projects-tasks?search=film":        {},
		studio + "/projects-tasks?tab=all&status=":    {"Film the shop"},
		studio + "/projects-tasks?search=film+the":    {"Film the shop"},
		studio + "/projects?search=website&status=":   {},
		bakery + "/projects-tasks?tab=all&view=board": {},
	} {
		if got := titles(address); len(want)+len(got) > 0 && !slices.Equal(got, want) {
			t.Errorf("%s lists %q, want %q", address, got, want)
		}
	}
	a.open(a.owner, bakery+"/projects-tasks?tab=all&view=board").AssertSee("Photos").AssertDontSee("Film the shop")
	counts := map[string]int{}
	for _, tab := range a.open(a.owner, bakery).Prop[[]struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}]("tabs") {
		counts[tab.Name] = tab.Count
	}
	if counts["projects"] != 1 || counts["projects-tasks"] != 2 {
		t.Errorf("the tabs count %v", counts)
	}

	// A new record starts with the client of the page, and never with one that the person does not see.
	client := func(browser *laraveltest.Client, address, prop, field string) string {
		t.Helper()
		for _, one := range a.open(browser, address).Prop[[]named](prop) {
			if one.Name == field && len(one.Value) > 0 {
				return one.Value[0]
			}
		}

		return ""
	}
	if got := client(a.owner, projectsPath+"/new?client="+idIn(bakery), "fields", "client"); got != idIn(bakery) {
		t.Errorf("the new project starts with the client %q", got)
	}
	if got := client(a.owner, bakery+"/projects-tasks?new=1", "children.form", "relation"); got != "client:"+idIn(bakery) {
		t.Errorf("the new task starts with %q", got)
	}
	bia := a.limited("bia", "assigned_accounts")
	for _, id := range []string{idIn(bakery), "invented"} {
		if got := client(bia, projectsPath+"/new?client="+id, "fields", "client"); got != "" {
			t.Errorf("a client out of reach comes chosen: %q", got)
		}
	}
}

func TestTheGroupsOfClients(t *testing.T) {
	a := newTeam(t)
	monthly, partners := a.newGroup("Mensalistas"), a.newGroup("Parceiros")
	a.post(a.owner, groupsPath, url.Values{"name": {"MENSALISTAS"}}).AssertProp("errors.name", "There is already a group with this name.")
	for _, name := range []string{" ", strings.Repeat("x", 61)} {
		if message := a.post(a.owner, groupsPath, url.Values{"name": {name}}).Prop[string]("errors.name"); message == "" {
			t.Errorf("a group accepts the name %q", name)
		}
	}
	bakery := a.clientWith(a.owner, "Bakery", url.Values{"groups[]": {monthly, partners}})
	studio, shop := a.clientWith(a.owner, "Studio", url.Values{"groups[]": {partners}}), a.newClient(a.owner, "Shop")
	a.open(a.owner, bakery).AssertProp("client.groupNames.0", "Mensalistas").AssertProp("client.groupNames.1", "Parceiros")
	a.assertList(a.owner, "?group="+monthly, "Bakery")
	a.assertList(a.owner, "?group="+monthly+"&group="+partners, "Bakery", "Studio")
	a.assertList(a.owner, "?group=none", "Shop")
	a.open(a.owner, groupsPath).AssertInertia("SettingsClientGroups").AssertProp("groups.0.clients", 1).AssertProp("groups.1.clients", 2)

	// Many at once: the other groups of each one stay.
	assertChanged(t, a.change(a.owner, clientsPath, "groups", []string{bakery, studio, shop}, url.Values{"mode": {"add"}, "added": {monthly}}), 2, "Already like that: Bakery")
	a.assertList(a.owner, "?group="+monthly, "Bakery", "Shop", "Studio")
	a.assertList(a.owner, "?group="+partners, "Bakery", "Studio")
	assertChanged(t, a.change(a.owner, clientsPath, "groups", []string{bakery, shop}, url.Values{"mode": {"remove"}, "removed": {monthly}}), 2, "")
	a.assertList(a.owner, "?group="+monthly, "Studio")

	// A file has the names, and brings them back.
	if file := exported(a, a.owner, clientsPath, idIn(studio)); !strings.Contains(file, "Mensalistas") || !strings.Contains(file, "Parceiros") {
		t.Errorf("the file has %s", file)
	}
	got, _ := a.bring(a.owner, clientsPath, nil, importRow{Values: sdk.Values{"name": {"From a file"}, "groups": {partners}, "city": {"Curitiba"}, "website": {"https://file.test"}}})
	assertCounts(t, got, "core.client. 1")
	a.assertList(a.owner, "?group="+partners, "Bakery", "From a file", "Studio")

	// Only who runs the agency changes the list. The team chooses among them, and only in its clients.
	a.allowMembers("core.parties.read", "core.parties.write")
	bia := a.limited("bia", "assigned_accounts")
	for _, res := range []*webtest.Response{
		a.open(bia, groupsPath), a.post(bia, groupsPath, url.Values{"name": {"x"}}), a.put(bia, groupsPath+"/"+monthly, url.Values{"name": {"x"}}),
		a.remove(bia, groupsPath+"/"+monthly), a.open(bia, rulesPath), a.put(bia, rulesPath, nil),
	} {
		res.AssertForbidden()
	}
	own := a.clientWith(bia, "Own", url.Values{"groups[]": {monthly}})
	a.open(bia, own).AssertProp("client.groupNames.0", "Mensalistas")
	if message := a.post(bia, clientsPath, url.Values{"kind": {"person"}, "name": {"x"}, "groups[]": {sdk.NewID()}}).Prop[string]("errors.groups"); message == "" {
		t.Error("a client accepts a group that does not exist")
	}

	a.put(a.owner, groupsPath+"/"+monthly, url.Values{"name": {"Contrato mensal"}}).AssertProp("status", "The group was renamed.")
	a.put(a.owner, groupsPath+"/"+monthly, url.Values{"name": {"parceiros"}}).AssertProp("errors.name", "There is already a group with this name.")
	a.remove(a.owner, groupsPath+"/"+monthly).AssertProp("status", "The group was deleted.").AssertPropCount("groups", 1)
	a.open(a.owner, own).AssertPropCount("client.groups", 0)
	a.remove(a.owner, groupsPath+"/"+monthly).AssertNotFound()
	b := newTeam(t)
	b.put(b.owner, groupsPath+"/"+partners, url.Values{"name": {"x"}}).AssertNotFound()
	b.remove(b.owner, groupsPath+"/"+partners).AssertNotFound()
}

func TestTheMainContact(t *testing.T) {
	a := newTeam(t)
	client := a.newClient(a.owner, "Bakery")
	a.open(a.owner, client).AssertProp("main", nil)
	ana := a.newContact(a.owner, client, "Ana")
	bruno, caio := a.newContact(a.owner, client, "Bruno"), a.newContact(a.owner, client, "Caio")
	names := func() (all []string) {
		for _, one := range a.open(a.owner, client+"/contacts").Prop[[]struct {
			Name string `json:"name"`
			Main bool   `json:"main"`
		}]("contacts") {
			if one.Main {
				one.Name += "*"
			}
			all = append(all, one.Name)
		}

		return all
	}
	assert := func(want ...string) {
		t.Helper()
		if got := names(); !slices.Equal(got, want) {
			t.Errorf("the contacts are %q, want %q", got, want)
		}
	}
	assert("Ana*", "Bruno", "Caio")
	a.post(a.owner, caio+"/main", nil).AssertProp("status", "The main contact was changed.").AssertProp("main.name", "Caio")
	assert("Caio*", "Ana", "Bruno")
	// The form cannot leave a client without one.
	a.put(a.owner, caio, url.Values{"name": {"Caio"}, "main": {"false"}})
	assert("Caio*", "Ana", "Bruno")
	a.put(a.owner, bruno, url.Values{"name": {"Bruno"}, "main": {"true"}})
	assert("Bruno*", "Ana", "Caio")
	a.remove(a.owner, bruno+"?next="+idIn(caio))
	assert("Caio*", "Ana")
	a.remove(a.owner, caio)
	assert("Ana*")
	a.remove(a.owner, ana+"?next=invented").AssertNotFound()
	a.assertList(a.owner, "?search=ana", "Bakery")

	other := a.newContact(a.owner, a.newClient(a.owner, "Studio"), "Olga")
	a.post(a.owner, client+"/contacts/"+idIn(other)+"/main", nil).AssertNotFound()
}

func TestThePhotoOfAContact(t *testing.T) {
	a := newTeam(t)
	client := a.newClient(a.owner, "Bakery")
	contact := a.newContact(a.owner, client, "Ana")
	sent := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG(t, 300, 200))
	page := a.sendJSON(a.owner, http.MethodPut, contact, map[string]any{"name": "Ana", "photo": sent}).AssertProp("status", "The contact was saved.")
	photo := page.Prop[string]("contacts.0.photo")
	a.open(a.owner, photo).AssertOK().AssertHeader("Content-Type", "image/png")
	a.open(a.owner, client).AssertProp("main.photo", photo)
	for _, wrong := range []string{"data:image/png;base64,eHh4", "hello", "data:image/svg+xml;base64,PHN2Zy8+", "data:image/png;base64,***"} {
		a.sendJSON(a.owner, http.MethodPut, contact, map[string]any{"name": "Taken", "photo": wrong}).AssertProp("errors.photo", "Choose a PNG or JPEG image of up to 2 MB and 40 megapixels.")
	}
	// A change to the rest keeps it.
	a.put(a.owner, contact, url.Values{"name": {"Ana"}, "locale": {"pt-BR"}}).AssertProp("contacts.0.photo", photo).AssertProp("contacts.0.locale", "pt-BR")

	bia := a.limited("bia", "assigned_accounts")
	a.open(bia, photo).AssertNotFound()
	a.put(a.owner, client+"/team", url.Values{"team[]": {a.member("bia")}})
	a.open(bia, photo).AssertOK()
	a.put(a.owner, client+"/team", nil)
	a.open(bia, photo).AssertNotFound()
	a.client.NewBrowser().Do(tests.Request(a.domain, photo)).AssertInertia("SignIn")
	a.put(a.owner, contact, url.Values{"name": {"Ana"}, "locale": {"pt-BR"}, "removePhoto": {"true"}}).AssertProp("contacts.0.photo", "")
	a.assertHistory(a.owner, client, "photo_removed Ana", "unassigned bia", "assigned bia",
		"contact_changed Ana; locale >pt-BR", "contact_changed Ana; email contact@example.com>", "photo_changed Ana", "contact_created Ana", "created")
}

func TestTheNotesAreOfWhoWroteThem(t *testing.T) {
	a := newTeam(t)
	client := a.newClient(a.owner, "Bakery")
	bia := a.limited("bia", "all")
	a.post(bia, client+"/notes", url.Values{"body": {" Pays late.\nCall Ana. "}}).AssertProp("status", "The note was kept.").
		AssertProp("notes.0.body", "Pays late.\nCall Ana.")
	id := a.open(bia, client+"/notes").Prop[string]("notes.0.id")
	a.open(a.owner, client+"/notes").AssertPropCount("notes", 0).AssertDontSee("Pays late")
	a.remove(a.owner, client+"/notes/"+id).AssertNotFound()
	for _, body := range []string{" ", strings.Repeat("x", 5001)} {
		if message := a.post(bia, client+"/notes", url.Values{"body": {body}}).Prop[string]("errors.body"); message == "" {
			t.Errorf("a note of %d letters passes", len(body))
		}
	}
	// Not even the audit trail has what it says.
	if n := countSeen(t, a.domain, `SELECT count(*) FROM core.audit_logs WHERE diff_redacted::text LIKE '%Pays late%'`); n != 0 {
		t.Error("the audit trail has the note")
	}
	a.remove(bia, client+"/notes/"+id).AssertProp("status", "The note was deleted.").AssertPropCount("notes", 0)

	a.put(a.owner, client+"/team", nil)
	hidden := a.limited("caio", "assigned_accounts")
	a.post(hidden, client+"/notes", url.Values{"body": {"Hi"}}).AssertNotFound()
}

func TestWhatANewClientNeeds(t *testing.T) {
	a := newTeam(t)
	old := a.newClient(a.owner, "Old")
	a.open(a.owner, rulesPath).AssertInertia("SettingsClients").AssertProp("lacking.document", 1).AssertProp("lacking.address", 1).AssertProp("grouped", false)
	a.put(a.owner, rulesPath, url.Values{"kind": {"person"}, "country": {"PT"}, "required[]": {"document", "address"}}).
		AssertProp("status", "The change to client records was saved.").AssertPropCount("rules.required", 2)
	a.open(a.owner, clientsPath+"/new").AssertProp("start.kind", "person").AssertProp("start.country", "PT").AssertPropCount("required", 2)

	// Everything that is missing at once, also the custom ones.
	field := a.newField("core.client", "Segment", custom.Text, func(f *custom.Field) { f.Required = true })
	refused := a.post(a.owner, clientsPath, url.Values{"kind": {"organization"}, "name": {"New"}, "city": {"Porto"}})
	for _, name := range []string{"document", "street", field.Input()} {
		if refused.Prop[string]("errors."+name) == "" {
			t.Errorf("a new client passes without %s", name)
		}
	}
	refused.AssertPropMissing("errors.city")
	good := url.Values{"document": {"1"}, "street": {"Rua A"}, "city": {"Porto"}, "custom[" + field.Input() + "][]": {"x"}}
	created := a.clientWith(a.owner, "New", good)
	a.open(a.owner, created).AssertPropCount("missing", 0)

	// Nothing stops for one from before, until it has the data.
	a.open(a.owner, old).AssertPropCount("missing", 3).AssertSee("Tax document")
	a.put(a.owner, old, url.Values{"kind": {"organization"}, "name": {"Older"}}).AssertProp("client.name", "Older")
	a.put(a.owner, created, url.Values{"kind": {"organization"}, "name": {"New"}, "street": {"Rua A"}, "city": {"Porto"}, "custom[" + field.Input() + "][]": {"x"}}).
		AssertProp("errors.document", "Fill in this field.")
	for _, wrong := range []url.Values{{"required[]": {"shoes"}}, {"kind": {"robot"}}, {"country": {"XX"}}} {
		if a.put(a.owner, rulesPath, wrong).Prop[any]("errors") == nil {
			t.Errorf("the rules accept %v", wrong)
		}
	}
}

func TestAClientFromAnotherCountry(t *testing.T) {
	a := newTeam(t)
	client := a.clientWith(a.owner, "Hudson", url.Values{
		"country": {"US"}, "website": {"hudson.example.com"}, "street": {"100 Example Avenue"}, "extra": {"Suite 4"}, "city": {"New York"},
		"region": {"NY"}, "postalCode": {"10001"}, "locale": {"en"}, "currency": {"USD"}, "timeZone": {"America/New_York"},
	})
	a.open(a.owner, client).AssertProp("client.website", "https://hudson.example.com").AssertProp("client.address.region", "NY").
		AssertProp("client.locale", "en").AssertProp("client.currency", "USD").AssertProp("client.timeZone", "America/New_York")
	for field, value := range map[string]string{
		"website": "javascript:alert(1)", "locale": "xx", "currency": "ZZZ", "timeZone": "Mars/One", "street": strings.Repeat("x", 161),
	} {
		if message := a.post(a.owner, clientsPath, url.Values{"kind": {"person"}, "name": {"x"}, field: {value}}).Prop[string]("errors." + field); message == "" {
			t.Errorf("%s accepts %q", field, value)
		}
	}
	a.put(a.owner, client, url.Values{"kind": {"organization"}, "name": {"Hudson"}, "country": {"US"}, "city": {"Boston"}, "website": {"https://hudson.example.com"}}).
		AssertProp("client.address.city", "Boston").AssertProp("client.address.street", "").AssertProp("client.currency", "")
	a.put(a.owner, client, url.Values{"kind": {"organization"}, "name": {"Hudson"}}).AssertProp("client.address.city", "").AssertProp("client.website", "")
	if n := countRows(t, a.domain, `SELECT count(*) FROM core.party_addresses`); n != 0 {
		t.Errorf("%d empty addresses are left", n)
	}
}
