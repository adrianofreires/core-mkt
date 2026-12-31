package feature_test

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/internal/core/clients"
)

type onShelf struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	By     string `json:"by"`
	Of     string `json:"of"`
	Page   string `json:"page"`
	Open   string `json:"open"`
	Source string `json:"source"`
	Mark   string `json:"mark"`
}

// shelf is what the page of the files shows, by name.
func (a *agencyTeam) shelf(browser *laraveltest.Client, query string) (found []onShelf) {
	a.t.Helper()

	return a.open(browser, portalFiles+query).AssertOK().AssertInertia("PortalAllFiles").Prop[[]onShelf]("files.list")
}

func (a *agencyTeam) assertShelf(browser *laraveltest.Client, query string, want ...string) {
	a.t.Helper()
	got := []string{}
	for _, one := range a.shelf(browser, query) {
		got = append(got, one.Name)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		a.t.Errorf("the files%s are %q, want %q", query, got, want)
	}
}

// The proof of the delivery (EM-116): the page has only what the contact already reaches in another one, and nothing of what is
// internal, of another client, or of an area that is not theirs.
func TestTheFilesOfAClientOnOnePage(t *testing.T) {
	a := newClientReview(t)
	for _, area := range []string{"projects", "brand"} {
		a.sendJSON(a.owner, http.MethodPut, portalSettings+"/areas/"+area, map[string]any{"on": true}).AssertPropMissing("errors.form")
	}
	ours, theirs := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	show := func(file string, on bool) {
		t.Helper()
		a.sendJSON(a.owner, http.MethodPut, filesPath+"/"+file+"/shown", map[string]any{"shown": on}).AssertPropMissing("errors.form")
	}
	inTask := func(client, title, name string, shown bool) (task, file string) {
		t.Helper()
		task = a.newTask(a.owner, title, url.Values{"relation": {"client:" + idIn(client)}, "people": {a.member("owner")}})
		file = a.upload(a.owner, taskKey, task, name, picture(t))
		a.scan()
		a.shows(task)
		if shown {
			show(file, true)
		}

		return task, file
	}
	carousel, front := inTask(ours, "Carousel", "front.png", true)
	_, draft := inTask(ours, "Internal draft", "hidden-draft.png", false)
	gone, _ := inTask(ours, "Gone", "hidden-gone.png", true)
	a.turns(a.owner, gone, false)
	_, foreign := inTask(theirs, "Of Boreal", "hidden-boreal.png", true)

	// The brand: the logo that the page shows, and one that nothing uses.
	logo := a.upload(a.owner, clients.BrandKey, ours, "aurora.svg", drawing)
	loose := a.upload(a.owner, clients.BrandKey, ours, "hidden-loose.png", picture(t))
	a.scan()
	a.saveBrand(ours, "logos", []any{logoOf(logo)}).AssertPropMissing("errors.form")

	// The approvals: a version that went, and one that did not.
	image, video := a.trayed(a.owner, "post-one.png", picture(t)), "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
	marina, contact := a.answersIn(ours, "Marina")
	sent := a.ready(ours, "Post", image, video)
	a.ready(ours, "Hidden piece", a.trayed(a.owner, "hidden-piece.png", picture(t)))
	a.sendsOut(sent, 1, nil, contact).AssertPropMissing("errors.form")

	// Whoever only approves has only the files of the approvals.
	a.assertShelf(marina, "", "post-one.png")
	a.open(marina, portalFiles).AssertPropCount("files.sources", 1).AssertProp("sending", nil)
	a.open(marina, portalFiles+"?from=tasks").AssertNotFound().AssertInertia("PortalMissing")
	if one := a.shelf(marina, "")[0]; one.Mark != "turn" || one.Page != inPieces(sent) || one.By != "" || one.Of != "Post" {
		t.Errorf("got %+v", one)
	}

	a.sendJSON(a.owner, http.MethodPut, contact+"/portal", map[string]any{"areas": []string{"approvals", "projects", "brand"}}).AssertPropMissing("errors.areas")
	preview := a.previews(a.owner, ours, idIn(contact))
	for _, browser := range []*laraveltest.Client{marina, preview} {
		a.assertShelf(browser, "", "front.png", "aurora.svg", "post-one.png")
		a.assertShelf(browser, "?from=tasks", "front.png")
		a.assertShelf(browser, "?from=brand", "aurora.svg")
		a.assertShelf(browser, "?from=approvals", "post-one.png")
		a.assertShelf(browser, "?kind=image", "front.png", "aurora.svg", "post-one.png")
		a.assertShelf(browser, "?kind=pdf")
		a.assertShelf(browser, "?by=client")
		a.assertShelf(browser, "?search=CARÓUSEL", "front.png")
		a.assertShelf(browser, "?search=hidden")
		a.assertShelf(browser, "?after="+draft)
		a.open(browser, portalFiles).AssertDontSee("hidden").AssertDontSee("Boreal").AssertDontSee(a.member("owner"))
		a.open(browser, portalPath).AssertPropCount("files.list", 3).AssertDontSee("hidden")
		// Each address is the one of its own page, and works.
		for _, one := range a.shelf(browser, "") {
			at := a.open(browser, one.Open).AssertStatus(http.StatusFound).Header.Get("Location")
			if !strings.Contains(at, "attachment") {
				t.Errorf("%s opens in the page: %s", one.Name, at)
			}
			a.open(browser, one.Page).AssertOK()
		}
		for _, file := range []string{draft, foreign, loose} {
			a.open(browser, portalFiles+"/"+file+"/open").AssertNotFound()
		}
		for _, wrong := range []string{"?from=contracts", "?kind=program", "?by=bia", "?after=x"} {
			a.open(browser, portalFiles+wrong).AssertNotFound()
		}
	}

	// One page after another, without losing or repeating a file.
	list := a.shelf(marina, "")
	a.assertShelf(marina, "?after="+list[0].ID, list[1].Name, list[2].Name)
	a.assertShelf(marina, "?after="+list[2].ID)

	// What the client sends waits for the check, and only they see it until then.
	a.open(marina, portalFiles).AssertPropCount("sending.to", 1).AssertProp("sending.to.0.key", "tasks").AssertPropCount("sending.to.0.items", 2)
	body := picture(t)
	sending := a.script(marina, portalFiles, map[string]any{"key": "tasks", "id": idIn(carousel), "name": "shop.png", "size": len(body)}).AssertOK().JSON[struct {
		ID     string `json:"id"`
		Upload struct {
			URL string `json:"url"`
		} `json:"upload"`
	}]()
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, sending.Upload.URL, strings.NewReader(body))
	answer, err := http.DefaultClient.Do(request)
	if err != nil || answer.StatusCode != http.StatusOK {
		t.Fatal(answer, err)
	}
	_ = answer.Body.Close()
	a.script(marina, portalFiles+"/"+sending.ID+"/sent", map[string]any{}).AssertStatus(http.StatusNoContent)
	a.open(marina, portalFiles).AssertPropCount("files.pending", 1).AssertProp("files.pending.0.name", "shop.png").AssertPropCount("files.list", 3)
	a.open(preview, portalFiles).AssertPropCount("files.pending", 0)
	a.scan()
	a.open(marina, portalFiles).AssertPropCount("files.pending", 0).AssertProp("files.both", true)
	a.assertShelf(marina, "?by=client", "shop.png")
	a.assertShelf(marina, "?by=agency", "front.png", "aurora.svg", "post-one.png")

	// A newer version leaves the other one as an earlier one, and an answer changes the mark.
	a.replies(marina, inPieces(sent), "change", map[string]any{"reasons": []string{a.reasonOf("")}, "message": "Another color"}).AssertPropMissing("errors.message")
	if one := a.shelf(marina, "?from=approvals"); one[0].Mark != "changes" {
		t.Errorf("after the answer: %+v", one)
	}
	a.sendVersion(a.owner, sent, version("Second", 1, a.trayed(a.owner, "post-two.png", picture(t)))).AssertPropMissing("errors.contents")
	a.assertShelf(marina, "?from=approvals", "post-one.png")
	a.decide(a.owner, sent, "approve", 2, nil).AssertProp("review.state", "approved")
	a.sendsOut(sent, 2, nil, contact).AssertPropMissing("errors.form")
	marks := map[string]string{}
	for _, one := range a.shelf(marina, "?from=approvals") {
		marks[one.Name] = one.Mark
	}
	if len(marks) != 2 || marks["post-one.png"] != "old" || marks["post-two.png"] != "turn" {
		t.Errorf("the versions are %v", marks)
	}

	// Whatever becomes internal leaves at once, and so does a whole area.
	show(front, false)
	a.assertShelf(marina, "?from=tasks", "shop.png")
	a.turns(a.owner, carousel, false)
	a.assertShelf(marina, "", "aurora.svg", "post-one.png", "post-two.png")
	a.sendJSON(a.owner, http.MethodPut, contact+"/portal", map[string]any{"areas": []string{}})
	a.open(marina, portalFiles).AssertNotFound()
	a.open(marina, portalPath).AssertPropCount("files.list", 0)
}
