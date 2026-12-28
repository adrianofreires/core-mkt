package feature_test

import (
	"fmt"
	"net/url"
	"path"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"
)

const (
	clientsPath  = "/app/clients"
	contactsPath = "/app/contacts"
)

func (a *agencyTeam) list(browser *laraveltest.Client, query string) []string {
	a.t.Helper()
	names := []string{}
	for _, client := range a.open(browser, clientsPath+query).AssertInertia("RecordList").Prop[[]taskRow]("list.rows") {
		names = append(names, client.Title)
	}

	return names
}

func (a *agencyTeam) assertList(browser *laraveltest.Client, query string, want ...string) {
	a.t.Helper()
	if got := a.list(browser, query); strings.Join(got, "|") != strings.Join(want, "|") {
		a.t.Errorf("%q lists %q, want %q", query, got, want)
	}
}

// post, put, and remove act from the list of clients, where a refused form goes back to.
func (a *agencyTeam) post(browser *laraveltest.Client, path string, fields url.Values) *webtest.Response {
	return browser.From(a.url(clientsPath)).Post(a.url(path), fields)
}

func (a *agencyTeam) put(browser *laraveltest.Client, path string, fields url.Values) *webtest.Response {
	return browser.From(a.url(clientsPath)).Put(a.url(path), fields)
}

func (a *agencyTeam) remove(browser *laraveltest.Client, path string) *webtest.Response {
	return browser.From(a.url(clientsPath)).Delete(a.url(path))
}

// newClient creates a client and returns the path of its page.
func (a *agencyTeam) newClient(browser *laraveltest.Client, name string) string {
	a.t.Helper()

	return clientsPath + "/" + a.post(browser, clientsPath, url.Values{"kind": {"organization"}, "name": {name}}).
		AssertInertia("Client").AssertProp("client.name", name).Prop[string]("client.id")
}

// newContact adds a contact to a client and returns the path of its form.
func (a *agencyTeam) newContact(browser *laraveltest.Client, client, name string) string {
	a.t.Helper()
	contacts := a.post(browser, client+"/contacts", url.Values{"name": {name}, "email": {"contact@example.com"}}).
		AssertInertia("Client").Prop[[]listed]("contacts")
	for _, contact := range contacts {
		if contact.Name == name {
			return client + "/contacts/" + contact.ID
		}
	}
	a.t.Fatalf("%s is not a contact of the client", name)

	return ""
}

// limited joins with the role of team members and a data scope, and signs in.
func (a *agencyTeam) limited(name, scope string) *laraveltest.Client {
	a.t.Helper()
	a.join(name, "Team member")
	a.giveAccess(a.owner, a.member(name), a.role("Team member"), scope).AssertPropMissing("errors.role")
	browser := a.client.NewBrowser()
	signIn(browser, a.domain, a.email(name), newPassword).AssertInertia("Home")

	return browser
}

func TestTheClientsOfTheAgency(t *testing.T) {
	a := newTeam(t)
	a.assertList(a.owner, "")
	page := a.post(a.owner, clientsPath, url.Values{
		"kind": {"organization"}, "name": {" Padaria São João "}, "legalName": {"São João Pães Ltda"}, "country": {"BR"},
		"document": {"11.222.333/0001-81"}, "email": {"oi@example.com"}, "phone": {"+55 11 5555-0100"},
	}).AssertInertia("Client").AssertProp("status", "The client was created.").
		AssertProp("client.name", "Padaria São João").AssertProp("client.legalName", "São João Pães Ltda").AssertProp("client.country", "BR").
		AssertProp("client.document", "11.222.333/0001-81").AssertProp("client.email", "oi@example.com").AssertProp("client.phone", "+55 11 5555-0100")
	bakery := clientsPath + "/" + page.Prop[string]("client.id")
	acme := a.newClient(a.owner, "acme")
	contact := a.newContact(a.owner, acme, "Zoé Müller")

	a.assertList(a.owner, "", "acme", "Padaria São João")
	for query, want := range map[string]string{
		"sao joao":        "Padaria São João",
		"PÃES":            "Padaria São João",
		"oi@example":      "Padaria São João",
		"11222333":        "Padaria São João",
		"11.222.333/0001": "Padaria São João",
		"zoe":             "acme",
		"contact@":        "acme",
	} {
		a.assertList(a.owner, "?search="+url.QueryEscape(query), want)
	}
	a.assertList(a.owner, "?search=nobody")
	a.assertList(a.owner, "?search="+url.QueryEscape("%"))

	// Another country starts without the kind that belonged to the old one.
	a.put(a.owner, bakery, url.Values{"kind": {"organization"}, "name": {"Padaria"}, "country": {"PT"}, "document": {"PT 999 999 990"}}).
		AssertProp("status", "The client was saved.").AssertProp("client.name", "Padaria").AssertProp("client.country", "PT").
		AssertProp("client.document", "PT 999 999 990").AssertProp("client.legalName", "").AssertProp("client.phone", "")
	if n := countRows(t, a.domain, `SELECT count(*) FROM core.legal_identifiers`); n != 1 {
		t.Errorf("the client has %d documents, want 1", n)
	}
	a.put(a.owner, bakery, url.Values{"kind": {"person"}, "name": {"João"}, "legalName": {"ignored"}}).
		AssertProp("client.kind", "person").AssertProp("client.document", "").AssertProp("client.legalName", "")

	a.post(a.owner, acme+"/archive", nil).AssertProp("client.archived", true).AssertProp("status", "The client was archived.")
	a.assertList(a.owner, "", "João")
	a.assertList(a.owner, "?status=inactive", "acme")
	a.remove(a.owner, acme+"/archive").AssertProp("client.archived", false)

	a.put(a.owner, contact, url.Values{"name": {"Zoé"}, "jobTitle": {"CEO"}, "phone": {"555"}}).AssertProp("status", "The contact was saved.").
		AssertProp("contacts.0.name", "Zoé").AssertProp("contacts.0.jobTitle", "CEO").AssertProp("contacts.0.email", "").AssertProp("contacts.0.phone", "555")
	if n := countSeen(t, a.domain, `SELECT count(*) FROM core.party_changes WHERE client_id = '`+path.Base(acme)+`'
		AND changes->'job_title' = '{"from": "", "to": "CEO"}'`); n != 1 {
		t.Errorf("the change of the contact is there %d times", n)
	}
	a.remove(a.owner, contact).AssertProp("status", "The contact was deleted.").AssertPropCount("contacts", 0)
	a.open(a.owner, contact).AssertNotFound()
	if n := countRows(t, a.domain, `SELECT count(*) FROM core.parties`); n != 2 {
		t.Errorf("%d parties are left, want the two clients", n)
	}

	for _, action := range []string{
		"clients.created", "clients.changed", "clients.archived", "clients.restored",
		"contacts.created", "contacts.changed", "contacts.removed",
	} {
		assertAudited(t, a.domain, "core."+action)
	}
	// The audit trail outlives a deleted contact, so it does not repeat personal data.
	if diff := auditDiff(t, a.domain, "core.contacts.changed"); strings.Contains(diff, "Zoé") || !strings.Contains(diff, `"job_title"`) {
		t.Errorf("the audit trail has %s", diff)
	}
	// The values are apart from it: those of the client are there, and those of the contact left with them.
	if n := countSeen(t, a.domain, `SELECT count(*) FROM core.party_changes`); n != 2 {
		t.Errorf("%d changes are left, want the two of the client", n)
	}
	if n := countSeen(t, a.domain, `SELECT count(*) FROM core.party_changes WHERE party_id = '`+path.Base(bakery)+`' AND created_by IS NOT NULL
		AND changes->'name' = '{"from": "Padaria São João", "to": "Padaria"}' AND changes->'phone' = '{"from": "+55 11 5555-0100", "to": ""}'
		AND NOT changes ? 'kind'`); n != 1 {
		t.Errorf("the change of the client is there %d times", n)
	}
}

func TestClientFormsRefuseBadValues(t *testing.T) {
	a := newTeam(t)
	good := func(field, value string) url.Values {
		fields := url.Values{"kind": {"organization"}, "name": {"Acme"}}
		fields.Set(field, value)

		return fields
	}
	for field, value := range map[string]string{
		"kind": "robot", "name": " ", "legalName": strings.Repeat("a", 161), "country": "XX", "document": strings.Repeat("1", 41),
		"email": "not an address", "phone": strings.Repeat("1", 41),
	} {
		if message := a.post(a.owner, clientsPath, good(field, value)).AssertInertia("RecordList").Prop[string]("errors." + field); message == "" {
			t.Errorf("%s accepts %q", field, value)
		}
	}
	a.assertList(a.owner, "")

	client := a.newClient(a.owner, "Acme")
	for _, id := range []string{"invented", "00000000-0000-0000-0000-000000000000"} {
		a.open(a.owner, clientsPath+"/"+id).AssertNotFound()
		a.open(a.owner, client+"/contacts/"+id).AssertNotFound()
		a.open(a.owner, clientsPath+"/"+id+"/contacts/new").AssertNotFound()
		a.post(a.owner, clientsPath+"/"+id+"/contacts", url.Values{"name": {"Zoé"}}).AssertNotFound()
	}
	a.assertList(a.owner, "?after=invented", "Acme")
}

// What this delivery promises: neither a list, nor a search, nor an address shows someone a client
// that is not theirs, or its contacts.
func TestOnlyTheAssignedClientsExist(t *testing.T) {
	a := newTeam(t)
	mine, other := a.newClient(a.owner, "Mine"), a.newClient(a.owner, "Other")
	myContact, otherContact := a.newContact(a.owner, mine, "Mia"), a.newContact(a.owner, other, "Oscar")
	bia := a.limited("bia", "assigned_accounts")
	id := a.member("bia")

	a.assertList(bia, "")
	a.put(a.owner, mine+"/team", url.Values{"team[]": {id}}).AssertProp("status", "The change is already in effect.").
		AssertProp("team.1.assigned", true).AssertProp("team.0.assigned", false)

	a.assertList(bia, "", "Mine")
	a.assertList(bia, "?search=mia", "Mine")
	a.assertList(bia, "?search=oscar")
	a.assertList(bia, "?search=other")
	a.assertList(bia, "?after="+idIn(other))
	a.open(bia, mine).AssertInertia("Client").AssertPropMissing("team")
	a.open(bia, mine+"/contacts").AssertPropCount("contacts", 1)

	fields := url.Values{"kind": {"organization"}, "name": {"Taken"}}
	refused := func(when, client, contact string) {
		t.Helper()
		// A contact of another client does not appear below an own client either.
		borrowed := mine + strings.TrimPrefix(contact, client)
		for name, res := range map[string]*webtest.Response{
			"open": a.open(bia, client), "edit": a.open(bia, client+"/edit"), "save": a.put(bia, client, fields),
			"archive": a.post(bia, client+"/archive", nil), "restore": a.remove(bia, client+"/archive"),
			"new contact": a.open(bia, client+"/contacts/new"), "add contact": a.post(bia, client+"/contacts", fields),
			"open contact": a.open(bia, contact), "save contact": a.put(bia, contact, fields), "delete contact": a.remove(bia, contact),
			"open borrowed": a.open(bia, borrowed), "save borrowed": a.put(bia, borrowed, fields), "delete borrowed": a.remove(bia, borrowed),
		} {
			if res.Status != 404 {
				t.Errorf("%s, %s answers %d, want 404", when, name, res.Status)
			}
		}
	}
	refused("never assigned", other, otherContact)

	// They work normally with what is theirs, but do not choose who else does.
	a.put(bia, mine, url.Values{"kind": {"organization"}, "name": {"Mine too"}}).AssertProp("client.name", "Mine too")
	a.put(bia, myContact, url.Values{"name": {"Mia"}, "jobTitle": {"CEO"}}).AssertProp("contacts.0.jobTitle", "CEO")
	added := a.newContact(bia, mine, "Max")
	a.remove(bia, added).AssertPropCount("contacts", 1)
	a.put(bia, mine+"/team", url.Values{"team[]": {id}}).AssertForbidden()
	a.put(bia, other+"/team", url.Values{"team[]": {id}}).AssertForbidden()

	// The change is in effect at once.
	a.put(a.owner, mine+"/team", nil).AssertProp("team.1.assigned", false)
	a.assertList(bia, "")
	refused("no longer assigned", mine, myContact)
	a.open(a.owner, other+"/contacts").AssertProp("client.name", "Other").AssertProp("contacts.0.name", "Oscar")
	a.open(a.owner, mine+"/contacts").AssertProp("client.name", "Mine too").AssertProp("client.archived", false).AssertProp("contacts.0.name", "Mia")
	assertAudited(t, a.domain, "core.clients.assigned")
}

func TestWhoeverCreatesAClientSeesIt(t *testing.T) {
	a := newTeam(t)
	hidden := a.newClient(a.owner, "Hidden")
	for _, scope := range []string{"assigned_accounts", "assigned_records", "own_only"} {
		t.Run(scope, func(t *testing.T) {
			name := strings.ReplaceAll(scope, "_", "")
			browser := a.limited(name, scope)
			a.assertList(browser, "")
			client := a.post(browser, clientsPath, url.Values{"kind": {"person"}, "name": {scope}, "country": {"BR"}, "document": {"1"}}).
				AssertProp("client.name", scope).AssertProp("client.document", "1").Prop[string]("client.id")
			contact := a.newContact(browser, clientsPath+"/"+client, "Zoé")
			a.put(browser, contact, url.Values{"name": {"Zoé"}, "jobTitle": {"CEO"}}).AssertProp("contacts.0.jobTitle", "CEO")
			a.assertList(browser, "", scope)
			a.open(browser, hidden).AssertNotFound()
		})
	}
	// Whoever sees everything does not need the assignment.
	if n := countRows(t, a.domain, `SELECT count(*) FROM core.party_assignments a JOIN core.parties p ON p.id = a.party_id WHERE p.display_name = 'Hidden'`); n != 0 {
		t.Error("the owner was assigned")
	}
}

func TestClientsNeedPermission(t *testing.T) {
	a := newTeam(t)
	client := a.newClient(a.owner, "Acme")
	contact := a.newContact(a.owner, client, "Zoé")
	bia := a.limited("bia", "all")
	allow := func(permissions ...string) {
		a.owner.From(a.url(rolesPath)).Put(a.url(rolesPath+"/"+a.role("Team member")), url.Values{"name": {"Team member"}, "dataScope": {"all"}, "permissions[]": permissions}).
			AssertPropMissing("errors.form")
	}
	fields := url.Values{"kind": {"organization"}, "name": {"Taken"}}
	changes := func() []*webtest.Response {
		return []*webtest.Response{
			a.open(bia, clientsPath+"/new"), a.post(bia, clientsPath, fields), a.open(bia, client+"/edit"), a.put(bia, client, fields),
			a.post(bia, client+"/archive", nil), a.remove(bia, client+"/archive"), a.put(bia, client+"/team", nil),
			a.open(bia, client+"/contacts/new"), a.post(bia, client+"/contacts", fields),
			a.open(bia, contact), a.put(bia, contact, fields), a.remove(bia, contact),
		}
	}

	allow("core.parties.read")
	a.open(bia, client).AssertProp("canEdit", false).AssertPropMissing("team").AssertProp("user.canSeeClients", true)
	for _, res := range changes() {
		res.AssertForbidden()
	}
	allow("core.parties.write")
	a.open(bia, "/app").AssertProp("user.canSeeClients", false)
	for _, res := range append(changes(), a.open(bia, client)) {
		res.AssertForbidden()
	}
	a.open(bia, clientsPath).AssertNotFound()
	a.open(bia, contactsPath).AssertNotFound()
}

func TestTheClientsOfAnotherAgencyDoNotExist(t *testing.T) {
	a, b := newTeam(t), newTeam(t)
	client := a.newClient(a.owner, "Acme")
	contact := a.newContact(a.owner, client, "Zoé")

	b.assertList(b.owner, "")
	for _, res := range []*webtest.Response{
		b.open(b.owner, client), b.open(b.owner, contact), b.post(b.owner, client+"/archive", nil), b.remove(b.owner, contact),
		b.put(b.owner, client+"/team", nil),
	} {
		res.AssertNotFound()
	}
	// Nor do its people.
	own := b.newClient(b.owner, "Own")
	b.put(b.owner, own+"/team", url.Values{"team[]": {a.member("owner"), "invented"}}).AssertProp("team.0.assigned", false)
}

func TestTheListOfClientsHasPages(t *testing.T) {
	a := newTeam(t)
	// The same name twice at the end of the first page: neither of them may be lost.
	asSystem(t, a.domain, `WITH p AS (
			INSERT INTO core.parties (id, tenant_id, kind, display_name)
			SELECT gen_random_uuid(), $1, 'organization', 'Client ' || LPAD(LEAST(i, 50)::text, 2, '0') FROM generate_series(1, 51) i RETURNING id)
		INSERT INTO core.party_roles (tenant_id, party_id, role_type) SELECT $1, id, 'client' FROM p`, tenantOf(t, a.domain))
	first := a.open(a.owner, clientsPath).AssertPropCount("list.rows", 50).AssertProp("list.more", true).AssertProp("list.total", 51).AssertProp("laterPage", false)
	last := first.Prop[[]taskRow]("list.rows")[49]
	second := a.open(a.owner, clientsPath+"?after="+last.ID).AssertPropCount("list.rows", 1).AssertProp("list.more", false).AssertProp("laterPage", true)
	if next := second.Prop[taskRow]("list.rows.0"); next.Title != last.Title || next.ID == last.ID {
		t.Errorf("the second page starts with %+v after %+v", next, last)
	}
}

// Someone may speak for two clients. The screens do not create that yet, but the database allows it.
func TestDeletingAContactKeepsThemAtAnotherClient(t *testing.T) {
	a := newTeam(t)
	acme, bakery := a.newClient(a.owner, "Acme"), a.newClient(a.owner, "Bakery")
	contact := a.newContact(a.owner, acme, "Zoé")
	id := contact[strings.LastIndex(contact, "/")+1:]
	asSystem(t, a.domain, fmt.Sprintf(`INSERT INTO core.party_relationships (tenant_id, source_party_id, target_party_id, relation_type)
		VALUES ('%s', '%s', '%s', 'contact_of')`, tenantOf(t, a.domain), id, strings.TrimPrefix(bakery, clientsPath+"/")))

	a.remove(a.owner, contact).AssertPropCount("contacts", 0)
	a.open(a.owner, bakery+"/contacts").AssertProp("contacts.0.name", "Zoé")
	a.remove(a.owner, bakery+"/contacts/"+id).AssertPropCount("contacts", 0)
	if n := countRows(t, a.domain, `SELECT count(*) FROM core.parties WHERE kind = 'person'`); n != 0 {
		t.Error("the contact was not deleted")
	}
}
