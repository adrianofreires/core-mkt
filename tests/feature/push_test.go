package feature_test

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/bootstrap"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/push"
	"github.com/adrianofreires/core-mkt/internal/core/vault"
	"github.com/adrianofreires/core-mkt/services"
	"github.com/adrianofreires/core-mkt/tests"
)

const (
	teamPush   = "/app/push"
	portalPush = portalPath + "/push"
)

// phones stands for the service of the browsers, and for the browsers, which are the only ones that open a message.
type phones struct {
	t      *testing.T
	a      *agencyTeam
	keys   map[string]*ecdh.PrivateKey
	answer map[string]int
	got    map[string][]push.Message
	raw    map[string]string // the last message, as text
}

var secretOfPhones = []byte("0123456789abcdef")

func newPhones(a *agencyTeam) *phones {
	return &phones{a.t, a, map[string]*ecdh.PrivateKey{}, map[string]int{}, map[string][]push.Message{}, map[string]string{}}
}

func (p *phones) endpoint(name string) string {
	return "https://fcm.googleapis.com/fcm/send/" + name + "." + p.a.domain
}

func (p *phones) subscription(name string) map[string]any {
	p.t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		p.t.Fatal(err)
	}
	p.keys[p.endpoint(name)] = key

	return map[string]any{"endpoint": p.endpoint(name), "p256dh": base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), "auth": base64.RawURLEncoding.EncodeToString(secretOfPhones)}
}

// on turns the notifications on in a browser, and returns its ID.
func (p *phones) on(browser *laraveltest.Client, base, name string) string {
	p.t.Helper()

	return p.a.sendJSON(browser, http.MethodPost, base+"/devices", p.subscription(name)).AssertOK().JSON[map[string]string]()["id"]
}

func (p *phones) here(browser *laraveltest.Client, base, name string) string {
	p.t.Helper()

	return p.a.sendJSON(browser, http.MethodPost, base+"/here", map[string]any{"endpoint": p.endpoint(name)}).AssertOK().JSON[map[string]string]()["id"]
}

func (p *phones) RoundTrip(r *http.Request) (*http.Response, error) {
	address, status := r.URL.String(), http.StatusCreated
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	if code := p.answer[address]; code != 0 {
		status = code
	} else if key := p.keys[address]; key != nil { // Another agency of these tests is not of this one.
		opened := p.unseal(key, body)
		var message push.Message
		if err := json.Unmarshal(opened, &message); err != nil {
			p.t.Errorf("the message is %q: %v", opened, err)
		}
		p.got[address], p.raw[address] = append(p.got[address], message), string(opened)
	}

	return &http.Response{StatusCode: status, Header: http.Header{}, Body: http.NoBody, Request: r}, nil
}

// unseal is what the browser does, by RFC 8291.
func (p *phones) unseal(key *ecdh.PrivateKey, body []byte) []byte {
	p.t.Helper()
	fail := func(err error) {
		if err != nil {
			p.t.Fatal(err)
		}
	}
	salt, theirs, sealed := body[:16], body[21:86], body[86:]
	sender, err := ecdh.P256().NewPublicKey(theirs)
	fail(err)
	shared, err := key.ECDH(sender)
	fail(err)
	secret, err := hkdf.Key(sha256.New, shared, secretOfPhones, "WebPush: info\x00"+string(key.PublicKey().Bytes())+string(theirs), 32)
	fail(err)
	contentKey, err := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: aes128gcm\x00", 16)
	fail(err)
	nonce, err := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: nonce\x00", 12)
	fail(err)
	block, err := aes.NewCipher(contentKey)
	fail(err)
	gcm, err := cipher.NewGCM(block)
	fail(err)
	plain, err := gcm.Open(nil, nonce, sealed, nil)
	fail(err)

	return []byte(strings.TrimSuffix(strings.TrimRight(string(plain), "\x00"), "\x02"))
}

func (p *phones) store() *push.Store {
	p.t.Helper()
	ring, err := vault.ParseKeyRing("test:"+strings.Repeat("A", 43)+"=", "")
	if err != nil {
		p.t.Fatal(err)
	}

	return &push.Store{DB: p.a.app(), Keys: ring}
}

// send is what the worker does when it is now.
func (p *phones) send(now time.Time) error {
	all := &services.Services{Modules: registry(), Push: &push.Client{Transport: p}, Portal: portal.Door{Mode: portal.Open, Mails: true}}

	return p.store().Work(p.t.Context(), now, all.PushSender(p.a.app(), "http://localhost"))
}

// afterAWhile delivers what happened, after the moment that a person has to read the bell, and compares the kinds that
// each browser gets.
func (p *phones) afterAWhile(what string, want map[string][]string) {
	p.t.Helper()
	p.a.relay()
	p.at(what, time.Now().Add(push.Wait+time.Second), want)
}

func (p *phones) at(what string, now time.Time, want map[string][]string) {
	p.t.Helper()
	clear(p.got)
	if err := p.send(now); err != nil {
		p.t.Errorf("%s: %v", what, err)
	}
	for address := range p.keys {
		name, _, _ := strings.Cut(strings.TrimPrefix(address, "https://fcm.googleapis.com/fcm/send/"), ".")
		got := []string{}
		for _, one := range p.got[address] {
			got = append(got, one.Tag)
		}
		slices.Sort(got)
		if !slices.Equal(got, append([]string{}, want[name]...)) {
			p.t.Errorf("%s: %s gets %q, want %q", what, name, got, want[name])
		}
	}
}

func (p *phones) last(name string) (push.Message, string) {
	p.t.Helper()
	all := p.got[p.endpoint(name)]
	if len(all) == 0 {
		p.t.Fatalf("%s got nothing", name)
	}

	return all[len(all)-1], p.raw[p.endpoint(name)]
}

func (a *agencyTeam) assigns(title, member string) string {
	a.t.Helper()

	return a.newTask(a.owner, title, url.Values{"people": {member}})
}

func (a *agencyTeam) entersAs(name string) *laraveltest.Client {
	a.t.Helper()
	browser := a.client.NewBrowser()
	signIn(browser, a.domain, a.email(name), newPassword).AssertInertia("Home")

	return browser
}

func (a *agencyTeam) joinsAndEnters(name string) *laraveltest.Client {
	a.t.Helper()
	a.join(name, "Team member")

	return a.entersAs(name)
}

func from(kinds ...string) map[string][]string { return map[string][]string{"bia": kinds} }

// The first half of the proof: they arrive with the ERP closed, and show nothing of what is inside.
func TestANotificationSaysNothingOfWhatIsInside(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.joinsAndEnters("bia")
	member, phone := a.member("bia"), newPhones(a)
	phone.on(bia, teamPush, "bia")

	task := a.assigns("Salaries of the board", member)
	a.relay()
	phone.at("at once", time.Now(), from()) // Whoever is at the computer reads the bell first.
	phone.afterAWhile("a minute later", from("team-assigned"))
	message, raw := phone.last("bia")
	if message.Title != "Acme" || message.Body != "You received a new task." || message.Count != 1 {
		t.Errorf("got %+v", message)
	}
	for _, inside := range []string{"Salaries", "board", "owner", "bia", idIn(task), a.domain} {
		if strings.Contains(raw, inside) {
			t.Errorf("the message has %q: %s", inside, raw)
		}
	}
	// A click opens it, and it is read.
	a.open(bia, message.URL).AssertInertia("Record").AssertProp("record.title", "Salaries of the board")
	a.open(bia, "/app").AssertProp("unread", float64(0))
	phone.afterAWhile("it came already", from())

	// Many alike are one, which opens the list.
	a.assigns("One", member)
	a.assigns("Two", member)
	phone.afterAWhile("two", from("team-assigned"))
	if two, _ := phone.last("bia"); two.Count != 2 || two.URL != noticesPath || !strings.Contains(two.Same, "{count}") {
		t.Errorf("got %+v", two)
	}

	// What they read, or no longer see, stays.
	a.assigns("Three", member)
	a.relay()
	a.clear(bia)
	phone.afterAWhile("read in the bell", from())
	gone := a.assigns("Four", member)
	a.relay()
	a.remove(a.owner, gone)
	phone.afterAWhile("deleted", from())
	other := a.assigns("Five", member)
	a.relay()
	a.form(a.owner, http.MethodPatch, other, url.Values{"people": {a.member("owner")}})
	phone.afterAWhile("of somebody else now", from())
	a.newTask(a.owner, "Not hers", nil)
	phone.afterAWhile("not hers", from())
}

// The other half: they stop when the person leaves, in any way.
func TestNotificationsStopWhenThePersonLeaves(t *testing.T) {
	a := newProjectTeam(t)
	a.join("bia", "Team member")
	member, phone := a.member("bia"), newPhones(a)
	page := a.owner.From(a.url(teamPath))
	for name, leave := range map[string]func(bia *laraveltest.Client){
		"signs out": func(bia *laraveltest.Client) { bia.Post(a.url("/auth/agency/logout"), nil) },
		"ended from another": func(*laraveltest.Client) {
			a.remove(a.entersAs("bia"), "/app/sessions")
		},
		"suspended": func(*laraveltest.Client) {
			page.Post(a.url(teamPath+"/"+member+"/suspension"), nil)
		},
		"a session for a day": nil,
	} {
		t.Run(name, func(t *testing.T) {
			bia := a.entersAs("bia")
			phone.on(bia, teamPush, "bia")
			a.assigns("Task", member)
			a.relay()
			if leave == nil { // The time of a session ends, but nobody left. Tomorrow they enter again.
				a.run(`UPDATE core.user_sessions SET created_at = created_at - INTERVAL '30 days', last_active_at = NOW() - INTERVAL '20 days', expires_at = NOW() - INTERVAL '10 days' WHERE tenant_id = $1 AND user_id = (SELECT user_id FROM core.memberships WHERE id = $2)`, a.tenant(), member)
				phone.afterAWhile(name, from("team-assigned"))
			} else {
				leave(bia)
				phone.afterAWhile(name, from())
				if count := a.browsers(); count != 0 {
					t.Errorf("the database still has %d browsers", count)
				}
			}
			page.Delete(a.url(teamPath + "/" + member + "/suspension"))
			// Entering again turns nothing on by itself.
			again := a.entersAs("bia")
			a.assigns("Another", member)
			phone.afterAWhile("back", map[bool]map[string][]string{true: from("team-assigned"), false: from()}[leave == nil])
			if id := phone.here(again, teamPush, "bia"); (id != "") != (leave == nil) {
				t.Errorf("on for them: %q", id)
			}
			a.sendJSON(again, http.MethodPost, teamPush+"/off", map[string]any{"endpoint": phone.endpoint("bia")}).AssertOK()
		})
	}

	// Leaving the agency, or its Core MKT being closed.
	bia := a.entersAs("bia")
	phone.on(bia, teamPush, "bia")
	a.assigns("Last", member)
	a.relay()
	page.Delete(a.url(teamPath + "/" + member))
	phone.afterAWhile("removed", from())
	if count := a.browsers(); count != 0 {
		t.Errorf("the database still has %d browsers", count)
	}
}

// browsers counts what the database has.
func (a *agencyTeam) browsers() (count int) {
	a.t.Helper()
	if err := a.admin().QueryRow(`SELECT COUNT(*) FROM core.push_devices WHERE tenant_id = $1`, a.tenant()).Scan(&count); err != nil {
		a.t.Fatal(err)
	}

	return count
}

func TestANewPasswordStopsTheNotifications(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.joinsAndEnters("bia")
	phone := newPhones(a)
	phone.on(bia, teamPush, "bia")
	askReset(a.client.NewBrowser(), a.domain, a.email("bia"))
	_, token := lastEmail(t, a.emails, a.email("bia"))
	browser := a.client.NewBrowser()
	openLink(browser, a.domain, resetPath, token)
	submit(browser, a.domain, resetPath, url.Values{"password": {"another long password"}}).AssertInertia("SignIn")
	if count := a.browsers(); count != 0 {
		t.Errorf("the database still has %d browsers", count)
	}
}

// A browser is of who is in it now.
func TestTwoPeopleInOneBrowser(t *testing.T) {
	a := newProjectTeam(t)
	bia, caio := a.joinsAndEnters("bia"), a.joinsAndEnters("caio")
	phone := newPhones(a)
	id := phone.on(bia, teamPush, "bia")
	if got := phone.here(bia, teamPush, "bia"); got != id {
		t.Errorf("her own browser is %q, want %q", got, id)
	}
	// Somebody else can neither try, stop, nor turn off the browser of another person.
	for _, path := range []string{"/devices/" + id + "/test", "/devices/" + id + "/stop", "/devices/x/stop"} {
		a.sendJSON(caio, http.MethodPost, teamPush+path, nil).AssertNotFound()
	}
	a.sendJSON(caio, http.MethodPost, teamPush+"/off", map[string]any{"endpoint": phone.endpoint("bia")}).AssertOK()
	if count := a.browsers(); count != 1 {
		t.Errorf("there are %d browsers", count)
	}
	// Only who is in that browser knows its address. Now it is him, without having signed her out.
	if got := phone.here(caio, teamPush, "bia"); got != "" {
		t.Errorf("it is on for him: %q", got)
	}
	a.assigns("Hers", a.member("bia"))
	phone.afterAWhile("he is there", from())
	phone.on(caio, teamPush, "bia")
	a.assigns("His", a.member("caio"))
	phone.afterAWhile("he turned them on", from("team-assigned"))
	a.assigns("Hers again", a.member("bia"))
	phone.afterAWhile("hers", from())
}

func TestWhatAndWhenSomebodyWants(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.joinsAndEnters("bia")
	member, phone := a.member("bia"), newPhones(a)
	phone.on(bia, teamPush, "bia")
	wants := func(kind string, on bool) {
		a.sendJSON(bia, http.MethodPut, teamPush+"/kinds", map[string]any{"kind": kind, "on": on}).AssertOK()
	}
	usual := []string{"assigned", "mention", "client", "reminder"}
	if got := a.open(bia, preferencesPath).Prop[[]string]("push.kinds"); !slices.Equal(got, usual) {
		t.Errorf("usually %q", got)
	}
	wants("assigned", false)
	a.assigns("Off", member)
	phone.afterAWhile("off", from())
	wants("assigned", true)
	a.assigns("On", member)
	phone.afterAWhile("on", from("team-assigned"))
	// Turning a kind of notices off stops them everywhere.
	for _, kind := range []string{"pieces", "news", "", "x"} { // Those are of the portal.
		a.sendJSON(bia, http.MethodPut, teamPush+"/kinds", map[string]any{"kind": kind, "on": true}).AssertNotFound()
	}

	hours := func(on bool, from, until int) *webtest.Response {
		return a.sendJSON(bia, http.MethodPut, teamPush+"/hours", map[string]any{"in_hours": on, "from": from, "until": until})
	}
	hours(true, 18, 8).AssertNotFound()
	hours(true, 9, 25).AssertNotFound()
	hours(true, 9, 17).AssertOK()
	a.run(`UPDATE core.tenants SET default_timezone = 'America/Sao_Paulo' WHERE id = $1`, a.tenant())
	for at, comes := range map[string]bool{ // On the clock of the agency, three hours behind.
		"2099-01-06T11:59:00Z": false, "2099-01-06T12:00:00Z": true, "2099-01-06T19:59:00Z": true, "2099-01-06T20:00:00Z": false,
		"2099-01-10T15:00:00Z": false, // Saturday
	} {
		now, err := time.Parse(time.RFC3339, at)
		if err != nil {
			t.Fatal(err)
		}
		a.run(`UPDATE core.push_devices SET used_at = $2 WHERE tenant_id = $1`, a.tenant(), now)
		a.assigns("At "+at, member)
		a.relay()
		want := from()
		if comes {
			want = from("team-assigned")
		}
		phone.at(at, now, want)
		phone.at("later, at an hour that they want", now.Add(20*time.Hour), from()) // What did not go does not go later: the bell has it.
	}
	a.run(`UPDATE core.push_devices SET used_at = NOW() - INTERVAL '91 days' WHERE tenant_id = $1`, a.tenant())
	hours(false, 9, 17)
	a.assigns("Long ago", member)
	phone.afterAWhile("nobody entered there for long", from())
	if err := phone.store().Tidy(t.Context(), time.Now()); err != nil || a.browsers() != 0 {
		t.Errorf("there are %d browsers: %v", a.browsers(), err)
	}
}

// Whatever the service answers, a message is tried a few times and never repeated.
func TestWhenTheServiceOfABrowserFails(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.joinsAndEnters("bia")
	member, phone := a.member("bia"), newPhones(a)
	phone.on(bia, teamPush, "bia")
	phone.on(bia, teamPush, "tablet")
	both := map[string][]string{"bia": {"team-assigned"}, "tablet": {"team-assigned"}}
	a.assigns("One", member)
	phone.afterAWhile("both", both)

	phone.answer[phone.endpoint("tablet")] = http.StatusGone
	a.assigns("Two", member)
	phone.afterAWhile("one is gone", from("team-assigned"))
	if count := a.browsers(); count != 1 {
		t.Errorf("there are %d browsers", count)
	}

	phone.answer[phone.endpoint("bia")] = http.StatusBadGateway
	a.assigns("Three", member)
	a.relay()
	now := time.Now().Add(2 * time.Minute)
	if err := phone.send(now); err == nil || strings.Contains(err.Error(), "fcm/send") {
		t.Errorf("got %v", err) // The address of a browser never goes to a log.
	}
	phone.at("before its time", now.Add(time.Minute), from())
	delete(phone.answer, phone.endpoint("bia"))
	phone.at("the second try", now.Add(6*time.Minute), from("team-assigned"))
	phone.at("only once", now.Add(time.Hour), from())

	phone.answer[phone.endpoint("bia")] = http.StatusBadGateway
	a.assigns("Four", member)
	a.relay()
	failed := 0
	for _, passed := range []time.Duration{2, 10, 30, 120, 600} {
		if phone.send(time.Now().Add(passed*time.Minute)) != nil {
			failed++
		}
	}
	if failed != 3 {
		t.Errorf("tried %d times, want 3", failed)
	}
}

func TestTheAddressesOfTheNotifications(t *testing.T) {
	options := bootstrap.Options()
	build, phone := options.Services, &phones{}
	options.Services = func(env *config.Env, app *laravel.App) any {
		all := build(env, app).(*services.Services)
		all.Push.Transport = phone

		return all
	}
	a := newTeamOn(t, tests.NewFrom(t, options, tests.Shared(t)))
	*phone = *newPhones(a)
	offer := func() any { return a.open(a.owner, noticesPath+"/latest").AssertOK().JSON[map[string]any]()["offer"] }
	if offer() != true {
		t.Error("the bell does not offer them")
	}
	a.sendJSON(a.owner, http.MethodPost, teamPush+"/dismiss", nil).AssertOK()
	if offer() != false {
		t.Error("the bell offers them again")
	}

	key := a.open(a.owner, teamPush+"/key").AssertOK().JSON[map[string]string]()["key"]
	if again := a.open(a.owner, teamPush+"/key").JSON[map[string]string]()["key"]; len(key) != 87 || again != key {
		t.Errorf("the key is %q, and then %q", key, again)
	}
	id := phone.on(a.owner, teamPush, "owner")
	a.sendJSON(a.owner, http.MethodPost, teamPush+"/devices/"+id+"/test", nil).AssertOK()
	if message, _ := phone.last("owner"); message.Title != "Acme" || message.URL != preferencesPath {
		t.Errorf("got %+v", message)
	}
	devices := func() []map[string]any {
		return a.open(a.owner, preferencesPath).Prop[[]map[string]any]("push.devices")
	}
	if all := devices(); len(all) != 1 || all[0]["id"] != id {
		t.Errorf("the browsers are %v", all)
	}
	a.post(a.owner, teamPush+"/devices/"+id+"/stop", nil)
	if all := devices(); len(all) != 0 {
		t.Errorf("the browsers are %v", all)
	}
	a.sendJSON(a.owner, http.MethodPost, teamPush+"/devices/"+id+"/test", nil).AssertNotFound()
	a.post(a.owner, teamPush+"/devices/"+id+"/stop/undo", nil)
	if all := devices(); len(all) != 1 {
		t.Errorf("the browsers are %v", all)
	}
	phone.answer[phone.endpoint("owner")] = http.StatusServiceUnavailable
	a.sendJSON(a.owner, http.MethodPost, teamPush+"/devices/"+id+"/test", nil).AssertProp("errors.form", "The service of this browser did not take the test. Try again in a moment.")
	phone.answer[phone.endpoint("owner")] = http.StatusGone
	a.sendJSON(a.owner, http.MethodPost, teamPush+"/devices/"+id+"/test", nil).AssertNotFound()

	// The server never asks an address that is not of a browser.
	for _, bad := range []string{"https://127.0.0.1/x", "http://fcm.googleapis.com/x", "https://example.com/x", ""} {
		sub := phone.subscription("owner")
		sub["endpoint"] = bad
		a.sendJSON(a.owner, http.MethodPost, teamPush+"/devices", sub).AssertDontSee(`"id":"` + id)
		if a.browsers() != 0 {
			t.Errorf("%q is a browser", bad)
		}
	}

	// Without a session there is only what the browser keeps, and nothing of anybody.
	nobody := a.client.NewBrowser()
	if a.open(nobody, teamPush+"/key").Status == http.StatusOK && !strings.Contains(a.open(nobody, teamPush+"/key").Body, "SignIn") {
		t.Error("the key goes to anyone")
	}
	a.open(nobody, "/push.js").AssertOK().AssertHeader("Content-Type", "text/javascript; charset=utf-8")
	manifest := a.open(nobody, "/app/manifest.webmanifest").AssertOK().JSON[map[string]any]()
	if manifest["name"] != "Acme" || manifest["start_url"] != "/app" {
		t.Errorf("got %v", manifest)
	}
	icon := a.open(nobody, "/icon/192").AssertOK()
	if drawn, err := png.Decode(strings.NewReader(icon.Body)); err != nil || drawn.Bounds().Dx() != 192 {
		t.Errorf("the icon is not one: %v", err)
	}
	a.open(nobody, "/icon/193").AssertNotFound()
	// The tab of the browser shows the agency too, and never the framework.
	for _, path := range []string{"/icon/tab", "/favicon.ico"} {
		if drawn, err := png.Decode(strings.NewReader(a.open(nobody, path).AssertOK().Body)); err != nil || drawn.Bounds().Dx() != 64 {
			t.Errorf("%s is not an icon: %v", path, err)
		}
	}
	a.open(nobody, "/portal/manifest.webmanifest").AssertNotFound() // The portal is closed.
}

// The proof with a contact: only what is of them, nothing inside it, and nothing after they lose the access.
func TestTheNotificationsOfAContact(t *testing.T) {
	a := newClientReview(t)
	client, other := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	marina, contact := a.answersIn(client, "Marina")
	julia, _ := a.answersIn(other, "Julia")
	phone := newPhones(a)
	phone.on(marina, portalPush, "marina")
	phone.on(julia, portalPush, "julia")
	hers := map[string][]string{"marina": {"client-pieces"}}

	piece := a.ready(client, "Black Friday")
	phone.afterAWhile("inside the agency", nil)
	a.sendsOut(piece, 1, nil, contact).AssertPropMissing("errors.form")
	phone.afterAWhile("sent", hers)
	message, raw := phone.last("marina")
	for _, inside := range []string{"Black", "Aurora", "Marina", "owner", idIn(piece), idIn(client)} {
		if strings.Contains(raw, inside) {
			t.Errorf("the message has %q: %s", inside, raw)
		}
	}
	if message.Title != "Acme" || message.Body == "" || strings.Contains(message.Body, "core.") {
		t.Errorf("got %+v", message)
	}
	a.open(julia, message.URL).AssertNotFound()
	a.open(marina, message.URL).AssertInertia("PortalApproval")

	// The answer reaches who sent it.
	phone.on(a.owner, teamPush, "owner")
	a.replies(marina, inPieces(piece), "approve", nil)
	phone.afterAWhile("answered", map[string][]string{"owner": {"team-client"}})

	for name, one := range map[string]struct{ lose, back func(piece string) }{
		"suspended": {func(string) { a.sendJSON(a.owner, http.MethodPost, contact+"/portal/suspension", nil) }, func(string) {
			a.remove(a.owner, contact+"/portal/suspension")
			a.signInPortal(marina, "marina@client-"+a.domain, newPassword)
			phone.on(marina, portalPush, "marina")
		}},
		"no longer approves": {func(string) { a.approver(contact, false) }, func(string) { a.approver(contact, true) }},
		"taken back":         {func(piece string) { a.sendFrom(a.owner, piece, http.MethodDelete, piece+"/client", nil) }, func(string) {}},
	} {
		piece := a.ready(client, "Post "+name)
		a.sendsOut(piece, 1, nil, contact).AssertPropMissing("errors.form")
		one.lose(piece)
		phone.afterAWhile(name, nil)
		one.back(piece)
		phone.afterAWhile("back", nil)
	}
	marina.Post(a.url("/auth/portal/logout"), nil)
	a.sendsOut(a.ready(client, "Reel"), 1, nil, contact)
	phone.afterAWhile("signed out", nil)

	// Somebody of the agency who looks as a client changes nothing.
	viewer := a.previews(a.owner, client, idsOf([]string{contact})[0])
	before := a.browsers()
	for _, path := range []string{"/devices", "/here", "/off", "/dismiss"} {
		if got := a.sendJSON(viewer, http.MethodPost, portalPush+path, phone.subscription("viewer")); got.Status < 400 {
			t.Errorf("%s answers a preview with %d", path, got.Status)
		}
	}
	if a.browsers() != before {
		t.Error("a preview turned something on")
	}
	// The session of one side turns on nothing of the other.
	if got := a.sendJSON(julia, http.MethodPost, teamPush+"/devices", phone.subscription("x")); strings.Contains(got.Body, `"id"`) || a.browsers() != before {
		t.Errorf("got %d %.200s", got.Status, got.Body)
	}
}

// Who enters for many clients hears of all of them, and a click opens the right one.
func TestANotificationOfAnotherClient(t *testing.T) {
	a := newClientReview(t)
	first, second := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	marina, one := a.answersIn(first, "Marina")
	email := "marina@client-" + a.domain
	two := a.contactOf(second, "Marina C.", email)
	link := a.client.NewBrowser()
	openLink(link, a.domain, portalInvitation, a.invited(two, email, map[string]any{"areas": []string{"approvals"}}))
	submit(link, a.domain, portalInvitation, url.Values{"password": {newPassword}})
	a.approver(two, true).AssertPropMissing("errors.form")
	phone := newPhones(a)
	phone.on(marina, portalPush, "marina")
	hers := map[string][]string{"marina": {"client-pieces"}}

	piece := a.ready(second, "Post")
	a.sendsOut(piece, 1, nil, two).AssertPropMissing("errors.form")
	phone.afterAWhile("of the other client", hers)
	message, _ := phone.last("marina")
	a.open(marina, portalPath).AssertProp("portal.client", "Aurora")
	a.open(marina, message.URL).AssertInertia("PortalApproval").AssertProp("portal.client", "Boreal")
	// It goes on in the new session, and stops with it.
	a.sendsOut(a.ready(first, "Reel"), 1, nil, one).AssertPropMissing("errors.form")
	phone.afterAWhile("after the change of client", hers)
	marina.Post(a.url("/auth/portal/logout"), nil)
	if count := a.browsers(); count != 0 {
		t.Errorf("the database still has %d browsers", count)
	}
}

func TestAnAnnouncementInTheBrowser(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.joinsAndEnters("bia")
	phone := newPhones(a)
	phone.on(bia, teamPush, "bia")
	tell := func(title string) {
		id := a.announces(title, map[string]any{"team": everybody()})
		a.moved(id, "-10 minutes", "")
		a.mailed(time.Now())
	}
	tell("Usual")
	phone.afterAWhile("nobody asked", from())
	a.sendJSON(bia, http.MethodPut, teamPush+"/kinds", map[string]any{"kind": "announcement", "on": true}).AssertOK()
	tell("Bonus of December")
	phone.afterAWhile("asked", from("team-announcement"))
	if _, raw := phone.last("bia"); strings.Contains(raw, "Bonus") {
		t.Errorf("the message is %s", raw)
	}
	a.mailed(time.Now())
	phone.afterAWhile("once", from())
}
