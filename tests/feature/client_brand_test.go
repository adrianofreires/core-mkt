package feature_test

import (
	"archive/zip"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/bootstrap"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/services"
	"github.com/adrianofreires/core-mkt/tests"
)

// seenBrand is the brand as the page has it.
type seenBrand struct {
	Sections struct {
		Logos  []map[string]any `json:"logos"`
		Colors []map[string]any `json:"colors"`
		Fonts  []map[string]any `json:"fonts"`
		Voice  struct {
			How   string   `json:"how"`
			Never []string `json:"never"`
			Good  []string `json:"good"`
		} `json:"voice"`
		More map[string]string `json:"more"`
	} `json:"sections"`
	Revisions map[string]int `json:"revisions"`
	Last      *struct {
		Section string `json:"section"`
		By      string `json:"by"`
	} `json:"last"`
	Client string       `json:"client"`
	Path   string       `json:"path"`
	Files  files.Folder `json:"files"`
	Custom []struct {
		Name string `json:"name"`
	} `json:"custom"`
	Fields []any `json:"fields"`
	Edits  bool  `json:"edits"`
}

func (a *agencyTeam) brand(browser *laraveltest.Client, client string) seenBrand {
	a.t.Helper()

	return a.open(browser, client+"/brand").AssertInertia("Client").Prop[seenBrand]("brand")
}

// saveBrand sends a part as the page does, over the revision that it has now.
func (a *agencyTeam) saveBrand(client, section string, content any) *webtest.Response {
	a.t.Helper()

	return a.sendJSON(a.owner, http.MethodPut, client+"/brand/"+section, map[string]any{
		"content": content, "revision": a.brand(a.owner, client).Revisions[section],
	})
}

func logoOf(ids ...string) map[string]any {
	return map[string]any{"version": "main", "on": "light", "note": "", "files": ids, "found": []string{"#4A2C1D"}}
}

func colorOf(name, hex string) map[string]any {
	return map[string]any{"name": name, "hex": hex, "role": "main"}
}

const drawing = `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script><path d="M0 0h9v9z"/></svg>`

// The proof of the delivery: the team finds the logo, the colors, and the fonts without leaving the client.
func TestTheBrandOfAClient(t *testing.T) {
	a := newProjectTeam(t, tests.NewDisk(t).Env())
	client := a.newClient(a.owner, "Aurora")
	if empty := a.brand(a.owner, client); empty.Last != nil || len(empty.Sections.Logos) != 0 || !empty.Edits || !empty.Files.Keeps {
		t.Errorf("a new client has %+v", empty)
	}
	svg := a.upload(a.owner, clients.BrandKey, client, "aurora.svg", drawing)
	image := a.upload(a.owner, clients.BrandKey, client, "aurora.png", picture(t))
	a.scan()
	a.saveBrand(client, "logos", []any{logoOf(svg, image)}).AssertInertia("Client").AssertProp("tab", "brand").AssertProp("status", "The logos were saved.")
	a.saveBrand(client, "colors", []any{colorOf("", "#4a2c1d"), colorOf("Milk", "#FBF4EA")}).AssertPropMissing("errors.form")
	a.saveBrand(client, "fonts", []any{map[string]any{"name": "Fraunces", "use": "titles", "from": "google", "weights": []int{700, 600, 650}}}).AssertPropMissing("errors.form")
	a.saveBrand(client, "voice", map[string]any{"how": "Short.\r\nWarm.", "never": []string{"The best price", " ", "The best price"}, "good": []string{"Good morning!\nThe oven is on."}}).AssertPropMissing("errors.form")

	got := a.brand(a.owner, client)
	if one := got.Sections.Logos; len(one) != 1 || fmt.Sprint(one[0]["files"]) != fmt.Sprint([]string{svg, image}) {
		t.Errorf("the logos are %v", one)
	}
	if one := got.Sections.Colors; len(one) != 2 || one[0]["hex"] != "#4A2C1D" || one[0]["name"] != "#4A2C1D" || one[1]["name"] != "Milk" {
		t.Errorf("the colors are %v", one)
	}
	if one := got.Sections.Fonts; len(one) != 1 || fmt.Sprint(one[0]["weights"]) != "[600 700]" {
		t.Errorf("the fonts are %v", one)
	}
	if one := got.Sections.Voice; one.How != "Short.\nWarm." || !slices.Equal(one.Never, []string{"The best price"}) || !slices.Equal(one.Good, []string{"Good morning!\nThe oven is on."}) {
		t.Errorf("the voice is %+v", one)
	}
	if got.Last == nil || got.Last.Section != "voice" || got.Last.By == "" {
		t.Errorf("the last change is %+v", got.Last)
	}
	// The tab of the files has what is not of the brand.
	if names := namesOf(a.folder(a.owner, "core.client", client)); len(names) != 0 {
		t.Errorf("the tab of the files has %q", names)
	}
	history := a.open(a.owner, client+"/history").AssertOK()
	for _, deed := range []string{"brand_logos", "brand_colors", "brand_fonts", "brand_voice"} {
		history.AssertSee(deed)
	}
	history.AssertDontSee("aurora.svg")

	a.open(a.owner, client+"/brand/files/"+svg+"/open?save").AssertStatus(http.StatusFound)
	shown := a.open(a.owner, client+"/brand/files/"+svg+"/picture").AssertOK()
	if policy := shown.Header.Get("Content-Security-Policy"); !strings.Contains(policy, "default-src 'none'") || !strings.Contains(policy, "sandbox") {
		t.Errorf("the drawing has the policy %q", policy)
	}
	if shown.Header.Get("Content-Type") != "image/svg+xml" || shown.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("the drawing has the headers %v", shown.Header)
	}
	a.open(a.owner, client+"/brand/files/"+image+"/picture").AssertNotFound()
}

func TestWhatABrandRefuses(t *testing.T) {
	a := newProjectTeam(t, tests.NewDisk(t).Env())
	client, other := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Norte")
	pdf := a.upload(a.owner, clients.BrandKey, client, "guide.pdf", "%PDF-1.7")
	foreign := a.upload(a.owner, clients.BrandKey, other, "norte.pdf", "%PDF-1.7")
	loose := a.upload(a.owner, "core.client", client, "loose.pdf", "%PDF-1.7")
	a.scan()
	for name, one := range map[string]struct {
		section, field string
		content        any
	}{
		"a logo without a file":              {"logos", "form", []any{logoOf()}},
		"a file of another client":           {"logos", "form", []any{logoOf(foreign)}},
		"a file of another tab":              {"logos", "form", []any{logoOf(loose)}},
		"an invented file":                   {"logos", "form", []any{logoOf("x")}},
		"a PDF as a photo":                   {"style", "form", map[string]any{"refs": []string{pdf}}},
		"a color that is not one":            {"colors", "hex", []any{colorOf("Red", "red")}},
		"a color that writes a style":        {"colors", "hex", []any{colorOf("Red", "#000000;x:url(//e)")}},
		"a role that does not exist":         {"colors", "role", []any{map[string]any{"hex": "#000000", "role": "x"}}},
		"a font that Google lacks":           {"fonts", "name", []any{map[string]any{"name": "Proxima Nova", "use": "texts", "from": "google"}}},
		"a link that runs a script":          {"style", "url", map[string]any{"links": []any{map[string]any{"url": "javascript:alert(1)"}}}},
		"a font whose link is not of a page": {"fonts", "url", []any{map[string]any{"name": "Nova", "use": "texts", "from": "other", "url": "http://a.example"}}},
		"something else":                     {"colors", "form", "text"},
		"more colors than fit":               {"colors", "form", slices.Repeat([]any{colorOf("a", "#000000")}, 41)},
	} {
		if message := a.saveBrand(client, one.section, one.content).Prop[string]("errors." + one.field); message == "" || strings.HasPrefix(message, "core.") {
			t.Errorf("%s says %q", name, message)
		}
	}
	a.sendJSON(a.owner, http.MethodPut, client+"/brand/invented", map[string]any{"content": 1}).AssertNotFound()
	// The sample of a font is only ever a picture that this server drew again.
	a.saveBrand(client, "fonts", []any{map[string]any{"name": "Nova", "use": "texts", "from": "other", "sample": "data:text/html,<b>"}}).AssertPropMissing("errors.form")
	if got := a.brand(a.owner, client).Sections.Fonts; len(got) != 1 || got[0]["sample"] != "" {
		t.Errorf("the font is %v", got)
	}
}

func TestTwoPeopleChangeTheSameBrand(t *testing.T) {
	a := newProjectTeam(t)
	client := a.newClient(a.owner, "Aurora")
	send := func(section string, revision int, content any) *webtest.Response {
		return a.sendJSON(a.owner, http.MethodPut, client+"/brand/"+section, map[string]any{"content": content, "revision": revision})
	}
	send("colors", 0, []any{colorOf("One", "#111111")}).AssertPropMissing("errors.form")
	// The other one opened the page before that. Another part is not in the way.
	if message := send("colors", 0, []any{colorOf("Two", "#222222")}).Prop[string]("errors.form"); !strings.Contains(message, "Someone changed") {
		t.Errorf("the second one hears %q", message)
	}
	send("rules", 0, map[string]any{"room": "Wide"}).AssertPropMissing("errors.form")
	if got := a.brand(a.owner, client); len(got.Sections.Colors) != 1 || got.Sections.Colors[0]["name"] != "One" || got.Revisions["colors"] != 1 {
		t.Errorf("the brand is %+v", got)
	}
}

func TestUndoingAChangeToABrand(t *testing.T) {
	disk := tests.NewDisk(t)
	a := newProjectTeam(t, disk.Env())
	client := a.newClient(a.owner, "Aurora")
	first := a.upload(a.owner, clients.BrandKey, client, "first.png", picture(t))
	a.scan()
	a.saveBrand(client, "logos", []any{logoOf(first)}).AssertPropMissing("errors.form")
	offer := func(answer *webtest.Response) string { return answer.Prop[string]("offer.address") }
	undo := offer(a.saveBrand(client, "logos", []any{}))
	if folder := a.brand(a.owner, client).Files; len(folder.Files) != 0 {
		t.Errorf("the logo left, and its files are %+v", folder.Files)
	}
	// Only the page of the brand brings it back.
	a.open(a.owner, "/app/settings/files").AssertOK().AssertDontSee("first.png")
	a.post(a.owner, undo, nil).AssertProp("status", "The change was undone.")
	if got := a.brand(a.owner, client); len(got.Sections.Logos) != 1 || len(got.Files.Files) != 1 {
		t.Errorf("after undoing, the brand is %+v", got)
	}
	// The same address does not undo what came later.
	if message := a.post(a.owner, undo, nil).Prop[string]("errors.form"); message == "" {
		t.Error("an old address undid a new change")
	}
	a.post(a.owner, client+"/brand/more/undo?of=1", nil).AssertNotFound()

	// What nobody uses a day after it came goes away with the next change.
	a.upload(a.owner, clients.BrandKey, client, "forgotten.png", picture(t))
	a.now(`UPDATE core.attachments SET created_at = NOW() - INTERVAL '2 days' WHERE name = 'forgotten.png'`)
	a.saveBrand(client, "colors", []any{colorOf("One", "#111111")}).AssertPropMissing("errors.form")
	if names := namesOf(a.brand(a.owner, client).Files); !slices.Equal(names, []string{"first.png"}) {
		t.Errorf("the brand has the files %q", names)
	}
}

// Who does a task finds the brand there, without the client, and nobody else reaches it.
func TestTheBrandFromATask(t *testing.T) {
	disk := tests.NewDisk(t)
	a := newProjectTeam(t, disk.Env())
	bia, davi := a.limited("bia", "assigned_records"), a.limited("davi", "assigned_accounts")
	a.allowMembers("projects.read", "core.parties.read")
	client, other := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Norte")
	project := a.newProject(a.owner, "Site", url.Values{"client": {idIn(client)}})
	task := a.newTask(a.owner, "Texto", url.Values{"people": {a.member("bia")}, "relation": {"client:" + idIn(client)}})
	loose := a.newTask(a.owner, "Loose", url.Values{"people": {a.member("bia")}})
	hidden := a.newTask(a.owner, "Segredo", url.Values{"relation": {"client:" + idIn(client)}})
	from := func(page string) string { return "/app/brand/" + ofTask + "/" + idIn(page) }

	a.open(bia, task).AssertProp("brand", "")
	svg := a.upload(a.owner, clients.BrandKey, client, "aurora.svg", drawing)
	secret := a.upload(a.owner, clients.BrandKey, other, "norte.svg", drawing)
	a.scan()
	a.saveBrand(client, "logos", []any{logoOf(svg)}).AssertPropMissing("errors.form")
	a.saveBrand(other, "logos", []any{logoOf(secret)}).AssertPropMissing("errors.form")
	slogan := a.newField(clients.BrandKey, "Slogan", custom.Text, nil)
	patent := a.newField(clients.BrandKey, "Patent", custom.Text, func(f *custom.Field) { f.Restricted = true })
	a.sendJSON(a.owner, http.MethodPut, client+"/brand/more", map[string]any{
		"content": map[string]any{"guide": ""}, "revision": 0,
		"custom": map[string][]string{slogan.Input(): {"Wake up with us"}, patent.Input(): {"2031"}},
	}).AssertPropMissing("errors.form")

	a.open(bia, task).AssertProp("brand", from(task))
	a.open(bia, loose).AssertProp("brand", "")
	a.open(a.owner, project).AssertProp("brand", "/app/brand/projects.project/"+idIn(project))
	a.open(bia, client+"/brand").AssertNotFound()
	got := a.open(bia, from(task)).AssertOK().JSON[seenBrand]()
	if got.Client != "Aurora" || len(got.Sections.Logos) != 1 || got.Edits || got.Fields != nil || got.Files.Keeps || got.Last != nil || got.Path != from(task) {
		t.Errorf("the person of the task sees %+v", got)
	}
	if len(got.Custom) != 1 || got.Custom[0].Name != "Slogan" {
		t.Errorf("the person of the task sees the fields %+v", got.Custom)
	}
	if mine := a.brand(a.owner, client); len(mine.Custom) != 2 || len(mine.Fields) != 2 {
		t.Errorf("the owner sees the fields %+v and the form %v", mine.Custom, mine.Fields)
	}
	a.open(bia, from(task)+"/files/"+svg+"/picture").AssertOK()
	a.open(bia, from(task)+"/files/"+svg+"/open").AssertStatus(http.StatusFound)
	a.open(bia, from(task)+"/files/"+secret+"/open").AssertNotFound()
	a.open(bia, from(task)+"/files/"+secret+"/picture").AssertNotFound()
	a.open(bia, filesPath+"/"+svg+"/open").AssertNotFound()
	for _, page := range []string{loose, hidden} {
		a.open(bia, from(page)).AssertNotFound()
	}
	for _, address := range []string{
		from(task), from(task) + "/files/" + svg + "/open", from(task) + "/files/" + svg + "/picture",
		client + "/brand", client + "/brand/files/" + svg + "/open", client + "/brand/files/" + svg + "/picture",
		"/app/brand/core.client/" + idIn(client), "/app/brand/" + clients.BrandKey + "/" + idIn(client), "/app/brand/projects.task/x",
	} {
		a.open(davi, address).AssertNotFound()
	}
	a.open(a.owner, "/app/brand/core.client/"+idIn(client)).AssertNotFound()
	davi.From(a.url("/app")).Put(a.url(client+"/brand/colors"), url.Values{}).AssertStatus(http.StatusForbidden)

	stranger := newProjectTeam(t, disk.Env())
	stranger.open(stranger.owner, from(task)).AssertNotFound()
	stranger.open(stranger.owner, client+"/brand").AssertNotFound()
	stranger.sendJSON(stranger.owner, http.MethodPut, client+"/brand/colors", map[string]any{"content": []any{}, "revision": 0}).AssertNotFound()
}

func TestWhoOnlyReadsClientsReadsTheirBrands(t *testing.T) {
	a := newProjectTeam(t, tests.NewDisk(t).Env())
	client := a.newClient(a.owner, "Aurora")
	a.saveBrand(client, "colors", []any{colorOf("One", "#111111")}).AssertPropMissing("errors.form")
	a.allowMembers("core.parties.read")
	reader := a.limited("rita", "all")
	if got := a.brand(reader, client); got.Edits || got.Files.Keeps || got.Fields != nil || len(got.Sections.Colors) != 1 {
		t.Errorf("the reader sees %+v", got)
	}
	a.sendJSON(reader, http.MethodPut, client+"/brand/colors", map[string]any{"content": []any{}, "revision": 1}).AssertStatus(http.StatusForbidden)
	a.post(reader, client+"/brand/colors/undo?of=1", nil).AssertStatus(http.StatusForbidden)
	a.startFile(reader, clients.BrandKey, client, "a.png", 5).AssertStatus(http.StatusNotFound)
}

// google answers as Google Fonts does.
type google struct{ asked []string }

func (g *google) RoundTrip(r *http.Request) (*http.Response, error) {
	g.asked = append(g.asked, r.URL.String())
	body := "\x00\x01\x00\x00 font"
	if r.URL.Host == "fonts.googleapis.com" {
		body = "@font-face { font-weight: 400; src: url(https://fonts.gstatic.com/s/a.ttf) format('truetype'); }"
	}

	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func TestTheFontsOfGoogleComeThroughTheServer(t *testing.T) {
	service := &google{}
	options := bootstrap.Options()
	build := options.Services
	options.Services = func(env *config.Env, app *laravel.App) any {
		all := build(env, app).(*services.Services)
		all.Fonts.Transport = service

		return all
	}
	a := newTeamOn(t, tests.NewFrom(t, options, tests.Shared(t)))
	found := a.open(a.owner, "/app/fonts?q=montserrat").AssertOK().JSON[struct {
		Fonts []struct {
			Name    string `json:"name"`
			Weights []int  `json:"weights"`
		} `json:"fonts"`
	}]().Fonts
	if len(found) == 0 || found[0].Name != "Montserrat" || !slices.Contains(found[0].Weights, 400) {
		t.Errorf("the search finds %+v", found)
	}
	if len(service.asked) != 0 {
		t.Errorf("a search asked %q", service.asked)
	}
	sample := a.open(a.owner, "/app/fonts/Montserrat/400").AssertOK()
	if body := []byte(sample.Body); binary.BigEndian.Uint32(body) != 0x00010000 || sample.Header.Get("Content-Type") != "font/ttf" {
		t.Errorf("the sample is %q, a %s", body, sample.Header.Get("Content-Type"))
	}
	archive := a.open(a.owner, "/app/fonts/Montserrat/download?weights=400").AssertOK().Body
	files, err := zip.NewReader(strings.NewReader(archive), int64(len(archive)))
	if err != nil || len(files.File) != 2 {
		t.Errorf("the archive has %v, %v", files, err)
	}
	a.open(a.owner, "/app/fonts/Invented/400").AssertNotFound()
	a.open(a.owner, "/app/fonts/Montserrat/x").AssertNotFound()
	for _, address := range service.asked {
		if strings.Contains(address, a.domain) {
			t.Errorf("Google learned who asks: %s", address)
		}
	}
	a.open(a.client.NewBrowser(), "/app/fonts?q=inter").AssertInertia("SignIn")
}
