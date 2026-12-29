package feature_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/comments"
	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/reviews"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/tests"
)

const (
	piecesPath = "/app/approvals"
	ofPiece    = "approvals.piece"
	someVideo  = "https://youtu.be/dQw4w9WgXcQ"
)

// newPieceTeam is an agency that turned the pieces on, whose team members read and write them.
func newPieceTeam(t *testing.T, with ...laraveltest.Option) *agencyTeam {
	t.Helper()
	a := newProjectTeam(t, append(with, tests.NewDisk(t).Env())...)
	activation(a.owner, a.domain, "approvals", true)
	a.allowMembers("core.parties.read", "projects.read", "projects.write", "approvals.read", "approvals.write")

	return a
}

type contents map[string]any

// version is what a person sends. An item is the ID of a file or the address of a video.
func version(caption string, seen int, items ...string) contents {
	list := []map[string]string{}
	for _, one := range items {
		name := "file"
		if strings.HasPrefix(one, "http") {
			name = "url"
		}
		list = append(list, map[string]string{name: one})
	}

	return contents{"items": list, "caption": caption, "send": true, "seen": seen}
}

func (a *agencyTeam) createPiece(browser *laraveltest.Client, client, name string, first contents, more url.Values) *webtest.Response {
	a.t.Helper()
	values := url.Values{"name": {name}, "client": {idIn(client)}}
	for field, value := range more {
		values[field] = value
	}

	return a.sendJSON(browser, http.MethodPost, piecesPath, map[string]any{"values": values, "contents": first})
}

func (a *agencyTeam) newPiece(browser *laraveltest.Client, client, name string, first contents, more url.Values) string {
	a.t.Helper()

	return piecesPath + "/" + a.createPiece(browser, client, name, first, more).AssertInertia("Record").AssertProp("record.title", name).Prop[string]("id")
}

func (a *agencyTeam) sendVersion(browser *laraveltest.Client, piece string, next contents) *webtest.Response {
	a.t.Helper()

	return a.sendFrom(browser, piece, http.MethodPost, piece+"/versions", map[string]any{"contents": next})
}

func (a *agencyTeam) decide(browser *laraveltest.Client, piece, decision string, seen int, more map[string]any) *webtest.Response {
	a.t.Helper()
	body := map[string]any{"decision": decision, "seen": seen}
	for name, value := range more {
		body[name] = value
	}

	return a.sendFrom(browser, piece, http.MethodPost, piece+"/decisions", body)
}

func (a *agencyTeam) review(browser *laraveltest.Client, piece string) reviews.Page {
	a.t.Helper()

	return a.open(browser, piece).AssertInertia("Record").Prop[reviews.Page]("review")
}

// assertRefused says that a form came back with an error in a field.
func (a *agencyTeam) assertRefused(field string, answer *webtest.Response) {
	a.t.Helper()
	if errors := answer.Prop[map[string]any]("errors"); errors[field] == nil {
		a.t.Errorf("got the errors %v, want one of %s", errors, field)
	}
}

// trayed sends a file for a version that nobody created yet.
func (a *agencyTeam) trayed(browser *laraveltest.Client, name, body string) string {
	a.t.Helper()
	tray := a.open(browser, piecesPath+"?new=1").Prop[reviews.Tray]("tray")
	id := a.upload(browser, tray.Key, "/"+tray.ID, name, body)
	a.scan()

	return id
}

// note comments on a place of a version.
func (a *agencyTeam) note(browser *laraveltest.Client, piece, text string, at any) *webtest.Response {
	a.t.Helper()

	return a.sendFrom(browser, piece, http.MethodPost, commentsPath, map[string]any{"key": ofPiece, "id": idIn(piece), "text": "<p>" + text + "</p>", "at": at})
}

// The proof of the delivery: a version that somebody sent never changes, and a new one does not delete the one before.
func TestAVersionNeverChanges(t *testing.T) {
	a := newPieceTeam(t)
	client := a.newClient(a.owner, "Aurora")
	me := a.member("owner")
	first := a.trayed(a.owner, "post.png", picture(t))
	piece := a.newPiece(a.owner, client, "Post", version("Hot bread", 0, first, someVideo), url.Values{"reviewers": {me}})
	one := a.review(a.owner, piece)
	if one.State != "review" || one.Version != 1 || len(one.Versions[0].Items) != 2 || one.Versions[0].Items[0].Name != "post.png" || !one.Decides {
		t.Fatalf("got %+v", one)
	}

	// Nothing of it goes away, not even the file by itself.
	at := filesPath + "/" + first
	a.owner.From(a.url("/app")).Delete(a.url(at)).AssertNotFound()
	a.owner.From(a.url("/app")).Put(a.url(at), url.Values{"name": {"b.png"}}).AssertNotFound()
	a.startFile(a.owner, ofPiece, piece, "a.png", 5).AssertNotFound()
	a.sendVersion(a.owner, piece, version("Hot bread", 1, first, someVideo)).AssertProp("errors.contents", "Nothing changed since version 1. Change a file or the text.")

	second := a.trayed(a.owner, "post 2.png", picture(t))
	a.assertRefused("conflict", a.sendVersion(a.owner, piece, version("Hot bread at seven", 0, second))) // It saw no version.
	a.sendVersion(a.owner, piece, version("Hot bread at seven", 1, second)).AssertProp("status", "Version 2 sent. Whoever reviews it gets a notice.")
	two := a.review(a.owner, piece)
	if len(two.Versions) != 2 || two.Version != 2 {
		t.Fatalf("got %+v", two)
	}
	old := two.Versions[slices.IndexFunc(two.Versions, func(v reviews.Version) bool { return v.Number == 1 })]
	if old.Caption != "Hot bread" || len(old.Items) != 2 || old.Items[0].ID != first || old.Items[0].State != "ready" || old.At != one.Versions[0].At {
		t.Errorf("the first version is now %+v", old)
	}
	a.open(a.owner, at+"/open").AssertStatus(http.StatusFound)

	// Not even the Core changes one, nor a decision.
	a.assertRefused("conflict", a.decide(a.owner, piece, "approve", 1, nil))
	a.decide(a.owner, piece, "approve", 2, nil).AssertProp("status", "You approved version 2.")
	mark := a.review(a.owner, piece).Decisions[0].Fingerprint
	for _, attempt := range []string{
		`UPDATE core.review_versions SET caption = 'Other'`, `UPDATE core.review_versions SET sent_at = NULL`, `DELETE FROM core.review_items`,
		`UPDATE core.review_items SET name = 'other'`, `UPDATE core.review_decisions SET decision = 'change'`, `DELETE FROM core.review_decisions`,
		`INSERT INTO core.review_items (tenant_id, version_id, position, url, name) SELECT tenant_id, id, 9, 'https://youtu.be/x', 'x' FROM core.review_versions`,
	} {
		var changed int64
		err := rls.WithSystemTx(t.Context(), a.app(), a.tenant(), nil, func(ctx context.Context, tx *sql.Tx) error {
			result, err := tx.ExecContext(ctx, attempt)
			if err != nil {
				return err
			}
			changed, err = result.RowsAffected()

			return err
		})
		if err == nil && changed > 0 {
			t.Errorf("%s changed %d rows", attempt, changed)
		}
	}

	// It is locked until somebody reopens it, and a piece with a decision never goes away.
	a.sendVersion(a.owner, piece, version("Cold bread", 2)).AssertProp("errors.contents", "The team approved this version. Reopen the review before you send another one.")
	a.owner.From(a.url(piece)).Delete(a.url(piece))
	a.decide(a.owner, piece, "reopen", 2, nil).AssertProp("status", "The review is open again.")
	a.decide(a.owner, piece, "approve", 2, nil).AssertProp("status", "You approved version 2.")
	last := a.review(a.owner, piece)
	if len(last.Decisions) != 3 || last.State != "approved" {
		t.Errorf("got %+v", last.Decisions)
	}
	for _, one := range last.Decisions {
		if one.Fingerprint != mark {
			t.Errorf("the mark of the same version is %s, and was %s", one.Fingerprint, mark)
		}
	}
}

func TestWhoDoesNotSeeThePieceReachesNothingOfIt(t *testing.T) {
	a := newPieceTeam(t)
	davi, eva := a.limited("davi", "assigned_accounts"), a.limited("eva", "assigned_records")
	client := a.newClient(a.owner, "Aurora")
	image := a.trayed(a.owner, "post.png", picture(t))
	piece := a.newPiece(a.owner, client, "Secret post", version("Hot bread", 0, image), url.Values{"reviewers": {a.member("eva"), a.member("owner")}})
	a.note(a.owner, piece, "Darker", map[string]any{"version": 1, "place": map[string]any{"slide": 0, "x": 10, "y": 10}}).AssertValid()
	comment := a.talk(a.owner, piece).Comments[0]

	other := newPieceTeam(t)
	for name, one := range map[string]struct {
		team    *agencyTeam
		browser *laraveltest.Client
	}{"davi": {a, davi}, "the owner of another agency": {other, other.owner}} {
		team, browser := one.team, one.browser
		for what, answer := range map[string]*webtest.Response{
			"open":         team.open(browser, piece),
			"send":         team.sendVersion(browser, piece, version("Mine", 1)),
			"approve":      team.decide(browser, piece, "approve", 1, nil),
			"ask":          team.decide(browser, piece, "change", 1, map[string]any{"reasons": []string{"text"}, "message": "No"}),
			"reopen":       team.decide(browser, piece, "reopen", 1, nil),
			"comment":      team.note(browser, piece, "Hi", map[string]any{"version": 1}),
			"resolve":      team.sendJSON(browser, http.MethodPut, commentsPath+"/"+comment.ID+"/resolved", map[string]any{"resolved": true}),
			"open a file":  team.open(browser, filesPath+"/"+image+"/open"),
			"copy a file":  team.script(browser, filesPath+"/"+image+"/copies", map[string]any{}),
			"take a file":  team.createPiece(browser, client, "Mine", version("", 0, image), url.Values{"reviewers": {team.member("owner")}}),
			"another kind": team.sendVersion(browser, "/app/projects-tasks/"+idIn(piece), version("Mine", 0)),
		} {
			if what == "take a file" && answer.Status == http.StatusOK { // The client is not theirs either.
				answer.AssertInertia("RecordList")

				continue
			}
			if answer.Status != http.StatusNotFound {
				t.Errorf("%s: %s answered %d", name, what, answer.Status)
			}
		}
		if body := team.open(browser, piecesPath+"?tab=all").Body; strings.Contains(body, "Secret post") {
			t.Errorf("%s finds the piece in the list", name)
		}
	}
	if got := a.review(a.owner, piece); len(got.Versions) != 1 || len(got.Decisions) != 0 {
		t.Errorf("somebody changed the piece: %+v", got)
	}

	// Who reviews sees the piece, and nothing else of the client.
	if got := a.review(eva, piece); !got.Decides || got.Waiting != 0 {
		t.Errorf("got %+v", got)
	}
	a.open(eva, client).AssertNotFound()
	a.open(eva, filesPath+"/"+image+"/open").AssertStatus(http.StatusFound)
}

func TestWhoDecides(t *testing.T) {
	a := newPieceTeam(t)
	bia, caio := a.limited("bia", "all"), a.limited("caio", "all")
	client := a.newClient(a.owner, "Aurora")
	piece := a.newPiece(bia, client, "Post", version("Hot bread", 0, someVideo), url.Values{"reviewers": {a.member("owner"), a.member("caio")}, "needs_all": {"1"}})
	a.relay()
	a.assertNotices(caio, "assigned Post")
	a.assertNotices(bia)

	// Who does not review does not decide, whatever they may change.
	a.decide(bia, piece, "approve", 1, nil).AssertNotFound()
	if got := a.review(bia, piece); got.Decides || !got.Sends {
		t.Errorf("got %+v", got)
	}
	a.decide(caio, piece, "change", 1, map[string]any{"message": "No"}).AssertProp("errors.reasons", "Choose at least one reason.")
	a.decide(caio, piece, "change", 1, map[string]any{"reasons": []string{"text"}}).AssertProp("errors.message", "Say what has to change, here or in a comment.")
	a.note(caio, piece, "Seven, not eight", map[string]any{"version": 1, "place": map[string]any{"caption": true}}).AssertValid()
	a.decide(caio, piece, "change", 1, map[string]any{"reasons": []string{"text", "invented"}}).AssertProp("status", "Request sent. Whoever made it gets a notice.")
	a.relay()
	if got := a.received(bia); len(got) != 2 && len(got) != 1 {
		t.Errorf("the author has the notices %+v", got)
	}
	got := a.review(bia, piece)
	if got.State != "changes" || !slices.Equal(got.Decisions[0].Reasons, []string{"Text"}) {
		t.Errorf("got %+v", got)
	}

	// The new version starts the decisions again, and needs everyone. What somebody resolved stays with its name.
	comment := a.talk(bia, piece).Comments[0]
	next := version("Hot bread at seven", 1, someVideo)
	next["resolves"] = []string{comment.ID}
	a.sendVersion(bia, piece, next).AssertValid()
	if got := a.talk(bia, piece).Comments[0]; got.Resolved == "" || got.ResolvedBy != "Bia" && got.ResolvedBy != "bia" {
		t.Errorf("got %+v", got)
	}
	a.decide(caio, piece, "approve", 2, nil).AssertProp("status", "You approved version 2.")
	a.assertRefused("conflict", a.decide(caio, piece, "approve", 2, nil))
	if got := a.review(caio, piece); got.State != "review" || got.Decides {
		t.Errorf("one approval was enough: %+v", got)
	}
	a.decide(a.owner, piece, "approve", 2, nil).AssertValid()
	if got := a.review(caio, piece); got.State != "approved" || !got.Reopens || got.Sends {
		t.Errorf("got %+v", got)
	}

	// The agency may ask for a second person.
	own := a.newPiece(a.owner, client, "Mine", version("Bread", 0), url.Values{"reviewers": {a.member("owner")}})
	reasons := piecesPath + "/reasons"
	list := a.open(a.owner, reasons).Prop[[]sdk.ListItem]("list")
	a.sendFrom(a.owner, reasons, http.MethodPut, reasons, map[string]any{"seen": list, "items": list, "switches": []sdk.Switch{{Name: "own_work"}}}).AssertValid()
	a.assertRefused("contents", a.decide(a.owner, own, "approve", 1, nil))
	if got := a.review(a.owner, own); !got.OwnWork || got.State != "review" {
		t.Errorf("got %+v", got)
	}
	a.allowMembers("core.parties.read", "approvals.read")
	a.sendJSON(bia, http.MethodPut, reasons, map[string]any{"seen": list, "items": list, "switches": []sdk.Switch{{Name: "own_work", On: true}}}).AssertNotFound()

	// Who only reads pieces still decides about those that they review, and sends nothing.
	last := a.newPiece(a.owner, client, "For Caio", version("Bread", 0), url.Values{"reviewers": {a.member("caio")}})
	a.sendVersion(caio, last, version("Cake", 1)).AssertNotFound()
	a.decide(caio, last, "approve", 1, nil).AssertProp("status", "You approved version 1.")
}

func TestADraftIsOnlyOfWhoWrites(t *testing.T) {
	a := newPieceTeam(t)
	bia := a.limited("bia", "all")
	client := a.newClient(a.owner, "Aurora")
	draft := version("Unfinished", 0)
	draft["send"] = false
	piece := a.newPiece(a.owner, client, "Post", draft, nil)
	if got := a.review(a.owner, piece); got.State != "draft" || got.Version != 0 || !got.Versions[0].Draft || got.Versions[0].Caption != "Unfinished" {
		t.Fatalf("got %+v", got)
	}
	a.allowMembers("core.parties.read", "approvals.read")
	if page := a.open(bia, piece); strings.Contains(page.Body, "Unfinished") {
		t.Error("who only reads finds the draft")
	}
	a.assertRefused("reviewers", a.sendVersion(a.owner, piece, version("Finished", 0)))

	// A file that only an old draft had goes away, and one that a version has does not.
	kept, left := a.trayed(a.owner, "kept.png", picture(t)), a.trayed(a.owner, "left.png", picture(t))
	with := version("Two", 0, kept, left)
	with["send"] = false
	a.sendVersion(a.owner, piece, with).AssertValid()
	a.patch(a.owner, piece, url.Values{"reviewers": {a.member("owner")}})
	a.sendVersion(a.owner, piece, version("One", 0, kept)).AssertProp("status", "Version 1 sent. Whoever reviews it gets a notice.")
	a.open(a.owner, filesPath+"/"+kept+"/open").AssertStatus(http.StatusFound)
	a.open(a.owner, filesPath+"/"+left+"/open").AssertNotFound()
}

func TestWhereACommentPoints(t *testing.T) {
	a := newPieceTeam(t)
	client := a.newClient(a.owner, "Aurora")
	image := a.trayed(a.owner, "post.png", picture(t))
	piece := a.newPiece(a.owner, client, "Post", version("", 0, image, someVideo), url.Values{"reviewers": {a.member("owner")}})
	at := func(place map[string]any) map[string]any { return map[string]any{"version": 1, "place": place} }
	for name, wrong := range map[string]map[string]any{
		"outside":                     at(map[string]any{"slide": 0, "x": 120, "y": 10}),
		"no such file":                at(map[string]any{"slide": 7}),
		"half a point":                at(map[string]any{"slide": 0, "x": 10}),
		"a caption that is not there": at(map[string]any{"caption": true}),
		"another version":             {"version": 4},
		"another line":                at(map[string]any{"slide": 0, "x": 1, "y": 1, "marks": []any{map[string]any{"is": "script", "at": [][2]float64{{1, 1}}}}}),
	} {
		if errors := a.note(a.owner, piece, "Hi", wrong).Prop[map[string]any]("errors"); len(errors) == 0 {
			t.Errorf("%s: it was accepted", name)
		}
	}
	a.note(a.owner, piece, "All of it", at(nil)).AssertValid()
	a.note(a.owner, piece, "Here", at(map[string]any{"slide": 0, "x": 10, "y": 20, "marks": []any{map[string]any{"is": "arrow", "at": [][2]float64{{50, 50}, {10, 20}}}}})).AssertValid()
	talk := a.talk(a.owner, piece)
	if len(talk.Comments) != 2 {
		t.Fatalf("got %+v", talk.Comments)
	}
	slices.SortFunc(talk.Comments, func(x, y comments.Comment) int { return x.Number - y.Number })
	second := talk.Comments[1]
	if second.Number != 2 || second.Version != 1 || second.Place == nil || len(second.Place.Marks) != 1 || *second.Place.X != 10 {
		t.Errorf("got %+v", second)
	}
	path := commentsPath + "/" + second.ID + "/resolved"
	for _, on := range []bool{true, false} {
		a.sendFrom(a.owner, piece, http.MethodPut, path, map[string]any{"resolved": on}).AssertValid()
		for _, one := range a.talk(a.owner, piece).Comments {
			if one.ID == second.ID && (one.Resolved != "") != on {
				t.Errorf("resolved %v: got %+v", on, one)
			}
		}
	}
}

func TestAPieceFromATask(t *testing.T) {
	a := newPieceTeam(t)
	client := a.newClient(a.owner, "Aurora")
	task := a.newTask(a.owner, "Draw", url.Values{"relation": {"client:" + idIn(client)}})
	image := a.upload(a.owner, ofTask, task, "art.png", picture(t))
	a.scan()
	copied := a.script(a.owner, filesPath+"/"+image+"/copies", map[string]any{}).AssertOK().JSON[files.File]()
	if copied.ID == image || copied.Name != "art.png" {
		t.Fatalf("got %+v", copied)
	}
	piece := a.newPiece(a.owner, client, "Post", version("", 0, copied.ID), url.Values{"reviewers": {a.member("owner")}, "task": {idIn(task)}})

	// The task shows it, and losing the file of the task takes nothing from the version.
	if body := a.open(a.owner, task).Body; !strings.Contains(body, idIn(piece)) {
		t.Error("the task does not show its piece")
	}
	a.owner.From(a.url("/app")).Delete(a.url(filesPath + "/" + image))
	a.scan() // The copy is checked again, as any other file.
	a.open(a.owner, filesPath+"/"+copied.ID+"/open").AssertStatus(http.StatusFound)

	// Who sees the task and not the pieces learns nothing of them.
	bia := a.limited("bia", "all")
	a.allowMembers("core.parties.read", "projects.read")
	if body := a.open(bia, task).AssertOK().Body; strings.Contains(body, idIn(piece)) {
		t.Error("the task shows a piece to who may not see pieces")
	}
	activation(a.owner, a.domain, "approvals", false)
	a.open(a.owner, piece).AssertNotFound()
	a.sendVersion(a.owner, piece, version("Off", 1)).AssertNotFound()
	a.decide(a.owner, piece, "approve", 1, nil).AssertNotFound()
	if body := a.open(a.owner, task).AssertOK().Body; strings.Contains(body, idIn(piece)) {
		t.Error("the task shows the pieces of a module that is off")
	}
}
