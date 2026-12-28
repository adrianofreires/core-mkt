package feature_test

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
)

type pastRow struct {
	Person string   `json:"person"`
	Deed   string   `json:"deed"`
	Names  []string `json:"names"`
	Fields []struct {
		Field string   `json:"field"`
		From  []string `json:"from"`
		To    []string `json:"to"`
	} `json:"fields"`
}

// String is what a row says, such as "changed: phone 1>2".
func (p pastRow) String() string {
	text := p.Deed
	if len(p.Names) > 0 {
		text += " " + strings.Join(p.Names, "+")
	}
	for _, field := range p.Fields {
		text += "; " + field.Field + " " + strings.Join(field.From, "+") + ">" + strings.Join(field.To, "+")
	}

	return text
}

// assertHistory compares the history of a client, the newest change first.
func (a *agencyTeam) assertHistory(browser *laraveltest.Client, client string, want ...string) {
	a.t.Helper()
	got := []string{}
	for _, row := range a.open(browser, client+"/history").AssertInertia("Client").Prop[[]pastRow]("history.changes") {
		if row.Person == "" {
			a.t.Errorf("nobody did %q", row)
		}
		got = append(got, row.String())
	}
	if !slices.Equal(got, want) {
		a.t.Errorf("the history is\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestTheHistoryOfAClient(t *testing.T) {
	a := newTeam(t)
	acme := a.newClient(a.owner, "Acme")
	a.assertHistory(a.owner, acme, "created")
	a.join("bia", "Team member")
	bia := a.member("bia")

	a.put(a.owner, acme, url.Values{"kind": {"person"}, "name": {"Acme"}, "country": {"BR"}, "tags[]": {"Food", "Retail"}}).AssertPropMissing("errors.name")
	zoe := a.newContact(a.owner, acme, "Zoé")
	a.put(a.owner, zoe, url.Values{"name": {"Zoé M."}, "jobTitle": {"CEO"}, "email": {"contact@example.com"}})
	a.put(a.owner, acme+"/team", url.Values{"team[]": {bia}})
	a.put(a.owner, acme+"/team", nil)
	a.post(a.owner, acme+"/archive", nil)
	a.remove(a.owner, acme+"/archive")
	gone := a.newContact(a.owner, acme, "Max")
	a.put(a.owner, gone, url.Values{"name": {"Max"}, "phone": {"555"}})
	a.remove(a.owner, gone)

	a.assertHistory(a.owner, acme,
		"contact_removed", "contact_created", // Max left with their name and their phone.
		"restored", "archived", "unassigned bia", "assigned bia",
		"contact_changed Zoé M.; name Zoé>Zoé M.; job_title >CEO", "contact_created Zoé M.",
		"changed; kind organization>person; tags >Food+Retail; country >BR", "created",
	)
	a.assertHistory(a.owner, a.newClient(a.owner, "Other"), "created")
}

func TestTheHistoryShowsOnlyWhatThePersonSees(t *testing.T) {
	a := newTeam(t)
	acme := a.newClient(a.owner, "Acme")
	contact := a.newContact(a.owner, acme, "Zoé")
	bia := a.limited("bia", "assigned_accounts")
	a.open(bia, acme).AssertNotFound()
	a.put(a.owner, acme+"/team", url.Values{"team[]": {a.member("bia")}})

	// They do not choose who works with the client, so the history does not tell them.
	a.assertHistory(bia, acme, "contact_created Zoé", "created")

	// Of a contact of two clients, the job title at the other one stays there.
	other := a.newClient(a.owner, "Other")
	id := idIn(contact)
	asSystem(t, a.domain, `INSERT INTO core.party_relationships (tenant_id, source_party_id, target_party_id, relation_type)
		VALUES ($1, $2, $3, 'contact_of')`, tenantOf(t, a.domain), id, idIn(other))
	a.put(a.owner, other+"/contacts/"+id, url.Values{"name": {"Zoé"}, "jobTitle": {"Secret"}, "phone": {"555"}, "email": {"contact@example.com"}})
	a.put(a.owner, other+"/contacts/"+id, url.Values{"name": {"Zoé"}, "jobTitle": {"Hidden"}, "phone": {"555"}, "email": {"contact@example.com"}})
	a.assertHistory(bia, acme, "contact_changed Zoé; phone >555", "contact_created Zoé", "created")

	// Whoever only sees what they created does not learn of the contacts of others.
	caio := a.limited("caio", "own_only")
	own := a.newClient(caio, "Own")
	mine := a.newContact(caio, own, "Mine")
	a.newContact(a.owner, own, "Theirs")
	brief := a.newContact(a.owner, own, "Brief")
	a.remove(a.owner, brief)
	a.remove(caio, mine)
	a.assertHistory(caio, own, "contact_removed", "contact_created", "created")
	a.assertHistory(a.owner, own, "contact_removed", "contact_removed", "contact_created", "contact_created Theirs", "contact_created", "created")
}

func TestTheHistoryKeepsTheNewestChanges(t *testing.T) {
	a := newTeam(t)
	acme := a.newClient(a.owner, "Acme")
	for i := range 101 {
		a.put(a.owner, acme, url.Values{"kind": {"organization"}, "name": {"Acme"}, "phone": {strconv.Itoa(i)}})
	}
	page := a.open(a.owner, acme+"/history").AssertPropCount("history.changes", 100).AssertProp("history.older", true)
	if first := page.Prop[pastRow]("history.changes.0"); first.String() != "changed; phone 99>100" {
		t.Errorf("the newest is %q", first)
	}
}
