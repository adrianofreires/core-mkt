package feature_test

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/bootstrap"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/tests"
)

const (
	vaultPath = settingsPath + "/accesses"
	trigo     = "exemplo-Trigo-41-manha"
	forno     = "exemplo-Forno-88-lenha"
	milho     = "exemplo-Milho-19-verde"
)

type accessOf struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Way      string   `json:"way"`
	URL      string   `json:"url"`
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Username string   `json:"username"`
	Holder   string   `json:"holder"`
	OnlySome bool     `json:"onlySome"`
	People   []listed `json:"people"`
	Since    string   `json:"since"`
	Kept     []string `json:"kept"`
	Exposed  []string `json:"exposed"`
}

type accessLine struct {
	Person string `json:"person"`
	Deed   string `json:"deed"`
	Access string `json:"access"`
	Gone   bool   `json:"gone"`
}

type opened struct {
	Password string `json:"password"`
	Note     string `json:"note"`
	Fields   []struct{ Name, Value string }
}

func vaultOn() laraveltest.Option {
	return laraveltest.Env(map[string]string{"CLIENT_VAULT": "true"})
}

func (a *agencyTeam) accesses(browser *laraveltest.Client, client string) []accessOf {
	a.t.Helper()

	return a.open(browser, client+"/accesses").AssertInertia("Client").Prop[[]accessOf]("accesses")
}

// keepAccess sends the form of an access, which starts as one with a password.
func (a *agencyTeam) keepAccess(browser *laraveltest.Client, method, path string, more map[string]any) *webtest.Response {
	a.t.Helper()
	body := map[string]any{"name": "Instagram", "kind": "social", "way": "password", "secrets": map[string]string{"password": trigo}}
	maps.Copy(body, more)

	return a.sendJSON(browser, method, path, body)
}

func (a *agencyTeam) newAccess(browser *laraveltest.Client, client, name string, more map[string]any) string {
	a.t.Helper()
	body := map[string]any{"name": name}
	maps.Copy(body, more)
	for _, one := range a.keepAccess(browser, http.MethodPost, client+"/accesses", body).AssertProp("status", "The account was saved.").Prop[[]accessOf]("accesses") {
		if one.Name == name {
			return client + "/accesses/" + one.ID
		}
	}
	a.t.Fatalf("there is no access %q", name)

	return ""
}

func (a *agencyTeam) reveal(browser *laraveltest.Client, access string, copied bool) *webtest.Response {
	a.t.Helper()

	return a.json(browser, access+"/reveal", map[string]bool{"copy": copied})
}

func (a *agencyTeam) see(browser *laraveltest.Client, access string) (shown opened) {
	a.t.Helper()
	res := a.reveal(browser, access, false).AssertOK().AssertHeader("Cache-Control", "no-store")
	if err := json.Unmarshal([]byte(res.Body), &shown); err != nil {
		a.t.Fatal(err)
	}

	return shown
}

func (a *agencyTeam) record(query string) (all []string) {
	a.t.Helper()
	for _, line := range a.open(a.owner, vaultPath+query).AssertInertia("SettingsAccesses").Prop[[]accessLine]("lines") {
		all = append(all, line.Person+" "+line.Deed+" "+line.Access)
	}

	return all
}

func (a *agencyTeam) expect(what string, got, want []string) {
	a.t.Helper()
	if !slices.Equal(got, want) {
		a.t.Errorf("%s: got %q, want %q", what, got, want)
	}
}

// custodian joins with a role that sees passwords.
func (a *agencyTeam) custodian(name string, permissions ...string) *laraveltest.Client {
	a.t.Helper()
	role := "Role of " + name
	a.owner.From(a.url(rolesPath)).Post(a.url(rolesPath), url.Values{
		"name": {role}, "dataScope": {"all"}, "permissions[]": append([]string{"core.parties.read"}, permissions...),
	}).AssertPropMissing("errors.form").AssertPropMissing("errors.name")

	return a.joinAndSignIn(name, role)
}

func TestTheVaultStaysOffUntilTheServerTurnsItOn(t *testing.T) {
	a := newTeam(t)
	client := a.newClient(a.owner, "Aurora")

	if slices.Contains(a.tabs(a.owner, client), "accesses") {
		t.Error("the page of a client has the tab")
	}
	a.open(a.owner, client+"/accesses").AssertNotFound()
	a.open(a.owner, client+"/accesses/new").AssertNotFound()
	a.keepAccess(a.owner, http.MethodPost, client+"/accesses", nil).AssertNotFound()
	if n := countRows(t, a.domain, `SELECT count(*) FROM core.client_accesses`); n != 0 {
		t.Errorf("the vault keeps %d accesses", n)
	}
	a.open(a.owner, vaultPath).AssertInertia("SettingsAccesses").AssertProp("on", false).AssertPropMissing("lines")
	for _, register := range a.open(a.owner, fieldsPath).Prop[[]struct{ Key string }]("registers") {
		if register.Key == custom.SecretKey {
			t.Error("there are custom fields for accesses")
		}
	}
	a.open(a.owner, rolesPath+"/new").AssertInertia("Role").AssertDontSee("core.accesses.read")
}

func TestAnAccessOfAClient(t *testing.T) {
	a := newTeamOn(t, tests.New(t, vaultOn()))
	client := a.newClient(a.owner, "Aurora")
	list := client + "/accesses"

	page := a.keepAccess(a.owner, http.MethodPost, list, map[string]any{
		"name": " ", "kind": "invented", "url": "https://ana:pass@example.com", "host": "ftp example", "port": "70000", "onlySome": true, "secrets": map[string]string{},
	})
	for field, want := range map[string]string{
		"name": "Fill in this field.", "kind": "Choose one of the options.", "port": "From 1 to 65535.", "host": "A server has no spaces.",
		"url": "Enter an address that starts with https://, without a user or a password in it.", "people": "Choose at least one person.",
	} {
		page.AssertProp("errors."+field, want)
	}
	if got := page.Prop[map[string]string]("errors")["secrets.password"]; got != "Fill in this field." {
		t.Errorf("a missing password says %q", got)
	}

	access := a.newAccess(a.owner, client, "Hosting", map[string]any{
		"kind": "hosting", "url": "painel.example.com", "host": "ftp.example.com", "port": "21", "username": "aurora", "secondFactor": "Ana has the phone",
		"secrets": map[string]string{"password": trigo, "note": "The dog is Rex"},
	})
	one := a.accesses(a.owner, client)[0]
	if one.URL != "https://painel.example.com" || one.Host != "ftp.example.com" || one.Port != 21 || one.Username != "aurora" || !slices.Equal(one.Kept, []string{"note", "password"}) {
		t.Errorf("got %+v", one)
	}
	if shown := a.see(a.owner, access); shown.Password != trigo || shown.Note != "The dog is Rex" {
		t.Errorf("the vault opened %+v", shown)
	}
	if res := a.reveal(a.owner, access, true).AssertOK(); !strings.Contains(res.Body, trigo) || strings.Contains(res.Body, "Rex") {
		t.Errorf("copying answers %s", res.Body)
	}

	// An empty password keeps the one that is there, and so does its day.
	change := func(more map[string]any) *webtest.Response {
		t.Helper()
		body := map[string]any{"name": "Hosting", "kind": "hosting", "secrets": map[string]string{}}
		maps.Copy(body, more)

		return a.keepAccess(a.owner, http.MethodPut, access, body).AssertProp("status", "The account was saved.")
	}
	change(nil)
	if now := a.accesses(a.owner, client)[0]; now.Since != one.Since || now.Host != "" {
		t.Errorf("got %+v", now)
	}
	change(map[string]any{"erase": []string{"note", "password"}, "secrets": map[string]string{"password": forno}})
	if shown := a.see(a.owner, access); shown.Password != forno || shown.Note != "" {
		t.Errorf("the vault opened %+v", shown)
	}

	// An invitation leaves nothing behind.
	change(map[string]any{"way": "invitation", "holder": "The agency", "username": "aurora", "secrets": map[string]string{"password": trigo}})
	if now := a.accesses(a.owner, client)[0]; now.Holder != "The agency" || now.Username != "" || now.Since != "" || len(now.Kept) != 0 {
		t.Errorf("got %+v", now)
	}
	a.reveal(a.owner, access, false).AssertNotFound()

	a.remove(a.owner, access).AssertProp("status", "The account was deleted.").AssertPropCount("accesses", 0)
	a.remove(a.owner, access).AssertNotFound()
	owner := a.open(a.owner, "/app").Prop[string]("user.name")
	want := []string{}
	for _, deed := range []string{"deleted", "changed", "seen", "password_changed", "changed", "copied", "seen", "stored"} {
		want = append(want, owner+" "+deed+" Hosting")
	}
	a.expect("the record", a.record(""), want)
	a.expect("another client", a.record("?client="+idIn(a.newClient(a.owner, "Sul"))), nil)
	a.open(a.owner, vaultPath+"?client=invented").AssertNotFound()
	a.open(a.owner, client+"/history").AssertProp("history.changes.0.deed", "access_deleted").AssertProp("history.changes.0.names.0", "Hosting").AssertDontSee("access_seen")
}

// What this delivery promises: only whoever may see an access knows that it exists.
func TestOnlySomePeopleSeeAnAccess(t *testing.T) {
	a := newTeamOn(t, tests.New(t, vaultOn()))
	client := a.newClient(a.owner, "Aurora")
	bia := a.custodian("bia", "core.accesses.read")
	caio := a.custodian("caio", "core.accesses.read", "core.accesses.write")
	dora := a.limited("dora", "all") // Without the permission.
	open := a.newAccess(a.owner, client, "Open", nil)
	closed := a.newAccess(a.owner, client, "Closed", map[string]any{"onlySome": true, "people": []string{a.member("bia")}})

	names := func(browser *laraveltest.Client) (all []string) {
		for _, one := range a.accesses(browser, client) {
			all = append(all, one.Name)
		}

		return all
	}
	a.expect("the owner", names(a.owner), []string{"Closed", "Open"})
	a.expect("bia", names(bia), []string{"Closed", "Open"})
	a.expect("caio", names(caio), []string{"Open"})
	if shown := a.see(bia, closed); shown.Password != trigo {
		t.Errorf("bia sees %+v", shown)
	}
	a.reveal(caio, closed, false).AssertNotFound()
	a.open(caio, closed).AssertNotFound()
	a.open(caio, closed+"/log").AssertNotFound()
	a.keepAccess(caio, http.MethodPut, closed, nil).AssertNotFound()
	a.remove(caio, closed).AssertNotFound()
	a.open(caio, vaultPath).AssertDontSee("Closed")
	a.open(caio, client+"/history").AssertDontSee("Closed")
	a.open(bia, client+"/history").AssertSee("Closed")
	for _, tab := range a.open(caio, client).Prop[[]struct {
		Name  string
		Count int
	}]("tabs") {
		if tab.Name == "accesses" && tab.Count != 1 {
			t.Errorf("caio counts %d accesses", tab.Count)
		}
	}

	// Seeing is not keeping.
	a.open(bia, open).AssertNotFound()
	a.open(bia, client+"/accesses/new").AssertNotFound()
	a.keepAccess(bia, http.MethodPost, client+"/accesses", nil).AssertNotFound()
	a.remove(bia, open).AssertNotFound()
	a.open(bia, vaultPath).AssertStatus(http.StatusForbidden)

	// Without the permission, there is no tab, no address, and no word of it.
	if slices.Contains(a.tabs(dora, client), "accesses") {
		t.Error("dora has the tab")
	}
	a.open(dora, client+"/accesses").AssertNotFound()
	a.reveal(dora, open, false).AssertNotFound()
	a.open(dora, client+"/history").AssertDontSee("access_stored").AssertDontSee("Closed")

	// The access of another client is not this one's, and whoever does not see the client sees nothing.
	other := a.newClient(a.owner, "Sul")
	a.reveal(a.owner, other+"/accesses/"+idIn(open), false).AssertNotFound()
	a.giveAccess(a.owner, a.member("bia"), a.role("Role of bia"), "assigned_accounts").AssertPropMissing("errors.role")
	a.reveal(bia, open, false).AssertNotFound()

	// Whoever closes an access does not lock themselves out.
	a.keepAccess(caio, http.MethodPut, open, map[string]any{"name": "Open", "onlySome": true, "people": []string{}, "secrets": map[string]string{}}).
		AssertProp("status", "The account was saved.")
	a.expect("caio, after closing it", names(caio), []string{"Open"})
	a.remove(a.owner, closed).AssertProp("status", "The account was deleted.")
	a.open(caio, vaultPath).AssertDontSee("Closed")
}

func TestThePasswordsOfWhoeverLeft(t *testing.T) {
	a := newTeamOn(t, tests.New(t, vaultOn()))
	client := a.newClient(a.owner, "Aurora")
	bia := a.custodian("bia", "core.accesses.read")
	access := a.newAccess(a.owner, client, "Instagram", nil)
	a.see(bia, access)
	member := a.member("bia")

	a.open(a.owner, teamPath+"/"+member+"/open-work").AssertSee(`"count":1`).AssertSee("Instagram").AssertSee("Aurora")
	a.open(a.owner, vaultPath).AssertPropCount("exposed", 0)
	a.post(a.owner, teamPath+"/"+member+"/suspension", nil).AssertPropMissing("errors.form")
	if got := a.accesses(a.owner, client)[0].Exposed; !slices.Equal(got, []string{"bia"}) {
		t.Errorf("the access warns about %q", got)
	}
	a.open(a.owner, vaultPath).AssertPropCount("exposed", 1).AssertProp("exposed.0.people", []string{"bia"}).AssertProp("lines.0.gone", true)
	a.open(a.owner, teamPath+"/"+member).AssertProp("exposed.count", 1).AssertProp("exposed.path", vaultPath)

	// A new password ends it.
	a.keepAccess(a.owner, http.MethodPut, access, map[string]any{"secrets": map[string]string{"password": forno}}).AssertPropMissing("errors.form")
	a.open(a.owner, vaultPath).AssertPropCount("exposed", 0)
	a.open(a.owner, teamPath+"/"+member).AssertPropMissing("exposed")
}

func TestPasswordsAskWhoIsThere(t *testing.T) {
	a := newTeamOn(t, tests.New(t, vaultOn()))
	client := a.newClient(a.owner, "Aurora")
	access := a.newAccess(a.owner, client, "Instagram", nil)
	asSystem(t, a.domain, forgetIdentity)

	const needed = "Confirm that it is you to go on"
	a.reveal(a.owner, access, false).AssertStatus(http.StatusUnprocessableEntity).AssertSee(needed).AssertDontSee(trigo)
	for name, res := range map[string]*webtest.Response{
		"new": a.keepAccess(a.owner, http.MethodPost, client+"/accesses", nil), "save": a.keepAccess(a.owner, http.MethodPut, access, nil), "delete": a.remove(a.owner, access),
	} {
		if got := res.Prop[string]("errors.identity"); got != needed {
			t.Errorf("%s: got %q", name, got)
		}
	}
	a.open(a.owner, client+"/accesses").AssertPropCount("accesses", 1)
}

func TestNobodyCollectsEveryPassword(t *testing.T) {
	a := newTeamOn(t, tests.New(t, vaultOn()))
	access := a.newAccess(a.owner, a.newClient(a.owner, "Aurora"), "Instagram", nil)
	for range 20 {
		a.reveal(a.owner, access, true).AssertOK()
	}
	// The limit gives one more every three seconds, so a slow computer may get some before the refusal.
	refused := a.reveal(a.owner, access, true)
	for range 10 {
		if refused.Status != http.StatusOK {
			break
		}
		refused = a.reveal(a.owner, access, true)
	}
	refused.AssertStatus(http.StatusUnprocessableEntity).AssertDontSee(trigo)
}

func TestASecretFieldOfAnAccess(t *testing.T) {
	a := newTeamOn(t, tests.New(t, vaultOn()))
	client := a.newClient(a.owner, "Aurora")
	secret := func(f *custom.Field) { f.Secret = true }
	pin := a.newField(custom.SecretKey, "Support PIN", custom.Text, secret)
	plan := a.newField(custom.SecretKey, "Plan", custom.Text, nil)
	a.saveField(http.MethodPost, fieldsPath, custom.Field{Key: "core.client", Name: "PIN", Kind: custom.Text, Width: 6, Secret: true}).
		AssertProp("errors.kind", "Choose one of the options.")
	a.saveField(http.MethodPost, fieldsPath, custom.Field{Key: custom.SecretKey, Name: "Password", Kind: custom.Text, Width: 6}).
		AssertProp("errors.name", "There is a field with this name already.")

	access := a.newAccess(a.owner, client, "Hosting", map[string]any{
		"secrets": map[string]string{"password": trigo, pin.ID: "9071-pin"}, "custom": map[string][]string{plan.Input(): {"Gold"}},
	})
	a.open(a.owner, client+"/accesses").AssertSee("Gold").AssertDontSee("9071-pin")
	a.open(a.owner, access).AssertSee("Support PIN").AssertDontSee("9071-pin")
	if shown := a.see(a.owner, access); len(shown.Fields) != 1 || shown.Fields[0].Name != "Support PIN" || shown.Fields[0].Value != "9071-pin" {
		t.Errorf("the vault opened %+v", shown)
	}
	if n := countRows(t, a.domain, `SELECT count(*) FROM core.custom_values WHERE record_key = 'core.access'`); n != 1 {
		t.Errorf("there are %d open values, want only that of the plan", n)
	}

	// Once it has a value, it is what it is.
	was := pin.Field
	was.Secret = false
	a.saveField(http.MethodPut, fieldsPath+"/"+pin.ID, was).AssertSee("it cannot change between secret and open")
	a.sendField(http.MethodPut, fieldsPath+"/"+pin.ID+"/enabled", `{"enabled": false}`)
	if shown := a.see(a.owner, access); len(shown.Fields) != 0 || shown.Password != trigo {
		t.Errorf("with the field off, the vault opened %+v", shown)
	}
	a.owner.Delete(a.url(fieldsPath + "/" + pin.ID))
	if kept := a.accesses(a.owner, client)[0].Kept; !slices.Equal(kept, []string{"password"}) {
		t.Errorf("after deleting the field, the access keeps %q", kept)
	}
}

// TestAPasswordIsNowhereElse is the proof that the milestone asks for: after a password goes through everything that the
// system has, it is only in the answer to whoever asked for it.
func TestAPasswordIsNowhereElse(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(web.LogHandler(slog.NewJSONHandler(&logs, nil))))
	t.Cleanup(func() { slog.SetDefault(previous) })
	a := newTeamOn(t, tests.New(t, vaultOn()))
	client := a.newClient(a.owner, "Aurora")
	pin := a.newField(custom.SecretKey, "Support PIN", custom.Text, func(f *custom.Field) { f.Secret = true })
	secrets := []string{trigo, forno, "exemplo-Nota-73", "exemplo-Pin-52"}
	body := map[string]any{"secrets": map[string]string{"password": trigo, "note": "exemplo-Nota-73", pin.ID: "exemplo-Pin-52"}}
	access := a.newAccess(a.owner, client, "Hosting", body)
	a.see(a.owner, access)
	body["port"] = "0" // A form with a mistake comes back, and the session keeps what was in it.
	a.keepAccess(a.owner, http.MethodPost, client+"/accesses", body).AssertProp("errors.port", "From 1 to 65535.")
	a.keepAccess(a.owner, http.MethodPut, access, map[string]any{"name": "Hosting", "secrets": map[string]string{"password": forno}})

	hides := func(where, text string) {
		t.Helper()
		for _, secret := range secrets {
			if strings.Contains(text, secret) {
				t.Errorf("%s has %q", where, secret)
			}
		}
	}
	for _, path := range []string{
		client, client + "/accesses", access, access + "/log", client + "/accesses/new", client + "/history", vaultPath, fieldsPath + "?of=" + custom.SecretKey,
		"/app/clients", "/app", teamPath,
	} {
		hides(path, a.open(a.owner, path).AssertOK().Body)
	}
	for _, secret := range secrets {
		for _, path := range []string{"/app/search?q=", "/app/search?in=texts&q=", "/app/clients?q="} {
			if res := a.open(a.owner, path+url.QueryEscape(secret)); strings.Contains(res.Body, "Hosting") {
				t.Errorf("%s finds the access by its secret", path)
			}
		}
	}
	hides("the export", exported(a, a.owner, clientsPath, idIn(client)))
	hides("the log of the server", logs.String())
	assertInNoTable(t, secrets)
	// The session is encrypted, so the tables would not tell.
	if !slices.Contains(bootstrap.Options().Errors.DontFlash, "secrets") {
		t.Error("a form with a mistake leaves its passwords in the session")
	}
}

// assertInNoTable looks for secrets in the whole database.
func assertInNoTable(t *testing.T, secrets []string) {
	t.Helper()
	// Neither as text nor as bytes, in any table, as whoever steals a backup would see.
	db := openAs(t, tests.Shared(t).AdminURL)
	rows, err := db.Query(`SELECT format('%I.%I', schemaname, tablename) FROM pg_tables WHERE schemaname NOT IN ('pg_catalog', 'information_schema')`)
	tables, err := sdk.Collect(rows, err, func(row sdk.Scanner, name *string) error { return row.Scan(name) })
	if err != nil || !slices.Contains(tables, "core.client_access_secrets") {
		t.Fatalf("got the tables %q, %v", tables, err)
	}
	for _, table := range tables {
		for _, secret := range secrets {
			var found int
			if err := db.QueryRow("SELECT count(*) FROM "+table+" x WHERE POSITION($1 IN x::text) > 0 OR POSITION($2 IN x::text) > 0", secret, hex.EncodeToString([]byte(secret))).Scan(&found); err != nil {
				t.Fatal(err)
			}
			if found > 0 {
				t.Errorf("%s has %q", table, secret)
			}
		}
	}
}
