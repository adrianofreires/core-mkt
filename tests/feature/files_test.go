package feature_test

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/tests"
)

const filesPath = "/app/files"

// script sends a request as the script of the page does.
func (a *agencyTeam) script(browser *laraveltest.Client, path string, body any) *webtest.Response {
	a.t.Helper()

	return browser.From(a.url("/app")).PostJSON(a.url(path), body)
}

func (a *agencyTeam) startFile(browser *laraveltest.Client, key, page, name string, size int) *webtest.Response {
	a.t.Helper()

	return a.script(browser, filesPath, map[string]any{"key": key, "id": idIn(page), "name": name, "size": size})
}

// upload sends a file until the storage has it, and returns its ID.
func (a *agencyTeam) upload(browser *laraveltest.Client, key, page, name, body string) string {
	a.t.Helper()
	sending := a.startFile(browser, key, page, name, len(body)).AssertOK().JSON[files.Sending]()
	request, err := http.NewRequestWithContext(a.t.Context(), http.MethodPut, sending.Upload.URL, strings.NewReader(body))
	if err != nil {
		a.t.Fatal(err)
	}
	answer, err := http.DefaultClient.Do(request)
	if err != nil || answer.StatusCode != http.StatusOK {
		a.t.Fatal(answer, err)
	}
	_ = answer.Body.Close()
	a.script(browser, filesPath+"/"+sending.ID+"/sent", map[string]any{}).AssertStatus(http.StatusNoContent)

	return sending.ID
}

// scan is what the worker does.
func (a *agencyTeam) scan() {
	a.t.Helper()
	if err := a.client.Tick(jobs.FilesTick); err != nil {
		a.t.Fatal(err)
	}
}

func (a *agencyTeam) folder(browser *laraveltest.Client, key, page string) files.Folder {
	a.t.Helper()
	switch key {
	case "projects.project":
		page += "?tab=files"
	case "core.client":
		page += "/files"
	}

	return a.open(browser, page).AssertOK().Prop[files.Folder]("files")
}

func namesOf(folder files.Folder) []string {
	names := []string{}
	for _, one := range folder.Files {
		names = append(names, one.Name)
	}
	slices.Sort(names)

	return names
}

func picture(t *testing.T) string {
	t.Helper()
	var file bytes.Buffer
	if err := png.Encode(&file, image.NewNRGBA(image.Rect(0, 0, 20, 10))); err != nil {
		t.Fatal(err)
	}

	return file.String()
}

// The proof of the delivery: a file is only for who sees its record, by any address, and on any page.
func TestWhoDoesNotSeeTheRecordReachesNoFile(t *testing.T) {
	disk := tests.NewDisk(t)
	a := newProjectTeam(t, disk.Env())
	bia, davi := a.limited("bia", "assigned_accounts"), a.limited("davi", "assigned_accounts")
	client := a.newClient(a.owner, "Aurora")
	project := a.newProject(a.owner, "Site", url.Values{"team": {a.member("bia")}, "client": {idIn(client)}})
	task := a.newTask(a.owner, "Texto", url.Values{"people": {a.member("bia")}, "relation": {"project:" + idIn(project)}})
	hidden := a.newTask(a.owner, "Segredo", url.Values{"relation": {"client:" + idIn(client)}})
	ids := map[string]string{}
	for key, page := range map[string]string{ofTask: task, "projects.project": project, "core.client": client} {
		ids[key] = a.upload(a.owner, key, page, key+".pdf", "%PDF-1.7 "+key)
	}
	secret := a.upload(a.owner, ofTask, hidden, "secret.pdf", "%PDF-1.7")
	a.scan()

	// The page of the client has those of its projects and tasks, and that of the project has those of its tasks.
	if got := namesOf(a.folder(a.owner, "core.client", client)); !slices.Equal(got, []string{"core.client.pdf", "projects.project.pdf", "projects.task.pdf", "secret.pdf"}) {
		t.Errorf("the client has %q", got)
	}
	for _, browser := range []*laraveltest.Client{a.owner, bia} {
		if got := namesOf(a.folder(browser, "projects.project", project)); !slices.Equal(got, []string{"projects.project.pdf", "projects.task.pdf"}) {
			t.Errorf("the project has %q", got)
		}
	}
	// Who works on the project does not see the client, nor the task of someone else.
	a.open(bia, client+"/files").AssertNotFound()
	a.open(bia, filesPath+"/"+ids["core.client"]+"/open").AssertNotFound()
	a.open(bia, filesPath+"/"+secret+"/open").AssertNotFound()
	a.open(bia, filesPath+"/"+ids[ofTask]+"/open").AssertStatus(http.StatusFound)

	for key, page := range map[string]string{ofTask: task, "projects.project": project, "core.client": client} {
		at := filesPath + "/" + ids[key]
		a.startFile(davi, key, page, "a.pdf", 5).AssertNotFound()
		a.script(davi, at+"/sent", map[string]any{}).AssertNotFound()
		a.open(davi, at+"/open").AssertNotFound()
		a.open(davi, at+"/open?save").AssertNotFound()
		davi.From(a.url("/app")).Put(a.url(at), url.Values{"name": {"b.pdf"}}).AssertNotFound()
		davi.From(a.url("/app")).Delete(a.url(at)).AssertNotFound()
		davi.From(a.url("/app")).Post(a.url(filesPath+"/links"), url.Values{"key": {key}, "id": {idIn(page)}, "url": {"https://example.com"}}).AssertNotFound()
		a.owner.From(a.url("/app")).Delete(a.url(at))
		davi.From(a.url("/app")).Post(a.url(at+"/restore"), nil).AssertNotFound()
	}

	// Another agency reaches nothing, not even its owner.
	other := newProjectTeam(t, disk.Env())
	other.open(other.owner, filesPath+"/"+secret+"/open").AssertNotFound()
	other.startFile(other.owner, ofTask, hidden, "a.pdf", 5).AssertNotFound()
}

func TestWhoOnlyReadsARecordOpensItsFilesAndChangesNone(t *testing.T) {
	a := newProjectTeam(t, tests.NewDisk(t).Env())
	bia := a.limited("bia", "assigned_accounts")
	project := a.newProject(a.owner, "Site", url.Values{"team": {a.member("bia")}})
	id := a.upload(a.owner, "projects.project", project, "brief.pdf", "%PDF-1.7")
	a.scan()
	a.allowMembers("projects.read")

	folder := a.folder(bia, "projects.project", project)
	if folder.Keeps || len(folder.Files) != 1 || folder.Files[0].Keeps || !folder.Files[0].Shows {
		t.Errorf("got %+v", folder)
	}
	at := filesPath + "/" + id
	a.open(bia, at+"/open").AssertStatus(http.StatusFound)
	a.startFile(bia, "projects.project", project, "a.pdf", 5).AssertNotFound()
	bia.From(a.url("/app")).Put(a.url(at), url.Values{"name": {"b.pdf"}}).AssertNotFound()
	bia.From(a.url("/app")).Delete(a.url(at)).AssertNotFound()
	bia.From(a.url("/app")).Post(a.url(filesPath+"/links"), url.Values{"key": {"projects.project"}, "id": {idIn(project)}, "url": {"https://example.com"}}).AssertNotFound()
}

func TestNobodyOpensAFileBeforeTheAntivirusEnds(t *testing.T) {
	disk := tests.NewDisk(t)
	a := newProjectTeam(t, disk.Env())
	task := a.newTask(a.owner, "Texto", nil)
	image := a.upload(a.owner, ofTask, task, "cover.png", picture(t))
	virus := a.upload(a.owner, ofTask, task, "bill.pdf", "%PDF-1.7 "+tests.Virus)
	program := a.upload(a.owner, ofTask, task, "photo.jpg", "MZ and the rest of a program")
	page := a.upload(a.owner, ofTask, task, "logo.svg", "<svg><script>alert(1)</script></svg>")
	liar := a.upload(a.owner, ofTask, task, "other.png", "<html><script>alert(1)</script></html>")

	disk.TurnAntivirus(false)
	if err := a.client.Tick(jobs.FilesTick); err == nil {
		t.Error("a check without the antivirus did not fail")
	}
	for _, id := range []string{image, virus} {
		a.open(a.owner, filesPath+"/"+id+"/open").AssertNotFound()
	}
	disk.TurnAntivirus(true)
	a.now(`UPDATE core.attachments SET next_at = NOW() WHERE next_at IS NOT NULL`)
	a.scan()

	state := map[string]files.File{}
	for _, one := range a.folder(a.owner, ofTask, task).Files {
		state[one.ID] = one
	}
	if one := state[image]; one.State != "ready" || !one.Shows || one.Thumbnail == "" {
		t.Errorf("the image is %+v", one)
	}
	if one := state[virus]; one.State != "refused" || one.Why != "virus" {
		t.Errorf("the virus is %+v", one)
	}
	if one := state[program]; one.State != "refused" || one.Why != "type" {
		t.Errorf("the program is %+v", one)
	}
	// These may only be saved: the browser never runs what is inside them.
	for _, id := range []string{page, liar} {
		if one := state[id]; one.State != "ready" || one.Shows {
			t.Errorf("got %+v", one)
		}
		address, _ := url.Parse(a.open(a.owner, filesPath+"/"+id+"/open").AssertStatus(http.StatusFound).Header.Get("Location"))
		if q := address.Query(); q.Get("response-content-type") != "application/octet-stream" || !strings.HasPrefix(q.Get("response-content-disposition"), "attachment;") {
			t.Errorf("it opens as %v", q)
		}
	}
	for _, id := range []string{virus, program} {
		a.open(a.owner, filesPath+"/"+id+"/open").AssertNotFound()
		if slices.ContainsFunc(disk.Keys(), func(key string) bool { return strings.HasSuffix(key, id) }) {
			t.Error("the storage still has a refused file")
		}
	}
}

func TestADeletedFileComesBackFor30Days(t *testing.T) {
	disk := tests.NewDisk(t)
	a := newProjectTeam(t, disk.Env())
	task := a.newTask(a.owner, "Texto", nil)
	id := a.upload(a.owner, ofTask, task, "brief.pdf", "%PDF-1.7")
	a.scan()
	at := filesPath + "/" + id
	has := func(prefix string) bool {
		return slices.ContainsFunc(disk.Keys(), func(key string) bool { return strings.HasPrefix(key, prefix) && strings.HasSuffix(key, id) })
	}
	if !has("files/files/") || !has("copies/files/") || has("files/incoming/") {
		t.Errorf("the storage has %q", disk.Keys())
	}

	a.owner.From(a.url(task)).Delete(a.url(at)).AssertValid()
	a.open(a.owner, at+"/open").AssertNotFound()
	if gone := a.open(a.owner, "/app/settings/files").AssertInertia("SettingsFiles").Prop[[]files.Gone]("deleted"); len(gone) != 1 || gone[0].From.Name != "Texto" {
		t.Errorf("got %+v", gone)
	}
	a.scan()
	a.owner.From(a.url(task)).Post(a.url(at+"/restore"), nil).AssertValid()
	a.open(a.owner, at+"/open").AssertStatus(http.StatusFound)

	// The storage lost it, and the second one has it.
	disk.Lose("files/files/")
	a.client.Command("files:check").AssertFailed()
	a.client.CommandArgs([]string{"files:check", "--restore"}).AssertOutputContains("Brought back: 1.") // Other tests have files too.
	if !has("files/files/") {
		t.Error("the file did not come back from the second storage")
	}

	a.owner.From(a.url(task)).Delete(a.url(at)).AssertValid()
	a.now(`UPDATE core.attachments SET purge_at = NOW() WHERE deleted_at IS NOT NULL`)
	a.owner.From(a.url(task)).Post(a.url(at+"/restore"), nil).AssertNotFound()
	a.scan()
	if has("files/") || has("copies/") {
		t.Errorf("the storage still has %q", disk.Keys())
	}
}

// A task that goes for good takes its files, but a backup of the database may still name them for a while.
func TestTheFilesOfADeletedRecordGoLater(t *testing.T) {
	disk := tests.NewDisk(t)
	a := newProjectTeam(t, disk.Env())
	task := a.newTask(a.owner, "Texto", nil)
	id := a.upload(a.owner, ofTask, task, "brief.pdf", "%PDF-1.7")
	a.scan()
	a.form(a.owner, http.MethodDelete, task, nil)
	a.open(a.owner, task).AssertNotFound()
	a.open(a.owner, filesPath+"/"+id+"/open").AssertNotFound()
	a.owner.From(a.url("/app")).Post(a.url(filesPath+"/"+id+"/restore"), nil).AssertNotFound()
	a.scan()
	var days int
	if err := a.admin().QueryRowContext(t.Context(), `SELECT ROUND(EXTRACT(EPOCH FROM purge_at - NOW()) / 86400) FROM core.attachments WHERE id = $1`, id).Scan(&days); err != nil || days != 30 {
		t.Errorf("it goes in %d days, %v", days, err)
	}
}

func TestWhatAnAgencyDoesNotTake(t *testing.T) {
	disk := tests.NewDisk(t)
	a := newProjectTeam(t, disk.Env())
	task := a.newTask(a.owner, "Texto", nil)
	refused := func(name string, size int, says string) {
		t.Helper()
		a.startFile(a.owner, ofTask, task, name, size).AssertStatus(http.StatusUnprocessableEntity).AssertSee(says)
	}
	refused("setup.exe", 5, "type of file")
	refused("page.html", 5, "type of file")
	refused("photo.png\u202egpj.exe", 5, "type of file")
	refused("noending", 5, "type of file")
	refused("a.pdf", 0, "empty")
	refused("a.pdf", 501<<20, "larger")
	a.owner.From(a.url("/app")).PutJSON(a.url("/app/settings/files"), map[string]any{"mb": 1024, "off": []string{"archive"}}).AssertValid()
	refused("a.zip", 5, "type of file")
	a.startFile(a.owner, ofTask, task, "a.pdf", 600<<20).AssertOK()
	refused("b.pdf", 600<<20, "space") // The first one has the place, although it did not arrive.

	for _, wrong := range []map[string]any{{"mb": 7}, {"mb": 100, "off": []string{"everything"}}, {"mb": 100, "off": files.Groups}} {
		a.owner.From(a.url("/app")).PutJSON(a.url("/app/settings/files"), wrong).AssertInvalid("off")
	}
	bia := a.limited("bia", "assigned_accounts")
	a.open(bia, "/app/settings/files").AssertForbidden()

	// Without an antivirus, only images, and the system opens each one.
	simple := newProjectTeam(t, disk.Env("CLAMAV_ADDRESS"))
	task = simple.newTask(simple.owner, "Texto", nil)
	simple.startFile(simple.owner, ofTask, task, "a.pdf", 5).AssertStatus(http.StatusUnprocessableEntity).AssertSee("images")
	simple.upload(simple.owner, ofTask, task, "good.png", picture(t))
	simple.upload(simple.owner, ofTask, task, "bad.png", "\x89PNG\r\n\x1a\nnothing")
	simple.scan()
	for _, one := range simple.folder(simple.owner, ofTask, task).Files {
		if want := map[string]string{"good.png": "ready", "bad.png": "refused"}[one.Name]; one.State != want {
			t.Errorf("%s is %s, want %s", one.Name, one.State, want)
		}
	}
}

func TestLinksWorkWithoutAStorage(t *testing.T) {
	a := newProjectTeam(t)
	client := a.newClient(a.owner, "Aurora")
	link := func(address, name string) *webtest.Response {
		return a.owner.From(a.url(client+"/files")).Post(a.url(filesPath+"/links"), url.Values{"key": {"core.client"}, "id": {idIn(client)}, "url": {address}, "name": {name}})
	}
	for _, wrong := range []string{"", "http://example.com", "javascript:alert(1)", "https://user:password@example.com/", "https://nowhere", "data:text/html,hi"} {
		link(wrong, "x").AssertInvalid("url")
	}
	link("https://drive.google.com/drive/folders/abc", "").AssertValid()
	folder := a.folder(a.owner, "core.client", client)
	if folder.Stored || len(folder.Files) != 1 || folder.Files[0].Name != "drive.google.com" || folder.Files[0].Kind != "link" {
		t.Errorf("got %+v", folder)
	}
	a.startFile(a.owner, "core.client", client, "a.png", 5).AssertStatus(http.StatusUnprocessableEntity)
	a.open(a.owner, filesPath+"/"+folder.Files[0].ID+"/open").AssertNotFound()
	a.owner.From(a.url(client + "/files")).Delete(a.url(filesPath + "/" + folder.Files[0].ID)).AssertValid()
	a.open(a.owner, client+"/history").AssertSee("file_added").AssertSee("file_deleted")
}

func TestRenamingKeepsWhatTheFileIs(t *testing.T) {
	a := newProjectTeam(t, tests.NewDisk(t).Env())
	task := a.newTask(a.owner, "Texto", nil)
	id := a.upload(a.owner, ofTask, task, "brief.pdf", "%PDF-1.7")
	a.scan()
	rename := func(name string) *webtest.Response {
		return a.owner.From(a.url(task)).Put(a.url(filesPath+"/"+id), url.Values{"name": {name}})
	}
	rename("brief.exe").AssertInvalid("name")
	rename("brief").AssertInvalid("name")
	rename("").AssertInvalid("name")
	rename("../final \u202e brief.pdf").AssertValid()
	if got := namesOf(a.folder(a.owner, ofTask, task)); !slices.Equal(got, []string{"..-final brief.pdf"}) {
		t.Errorf("got %q", got)
	}
}

func TestThePageMayOnlyReachItsStorage(t *testing.T) {
	disk := tests.NewDisk(t)
	with := newProjectTeam(t, disk.Env())
	policy := with.open(with.owner, "/app").Header.Get("Content-Security-Policy")
	for _, part := range []string{"connect-src 'self' http://127.0.0.1:", "frame-src 'self' http://127.0.0.1:"} {
		if !strings.Contains(policy, part) {
			t.Errorf("%q has no %q", policy, part)
		}
	}
	without := newProjectTeam(t)
	// Without a storage, only the sites of videos enter a frame (EM-88).
	if policy := without.open(without.owner, "/app").Header.Get("Content-Security-Policy"); !strings.Contains(policy, "frame-src 'self' https://www.youtube-nocookie.com https://player.vimeo.com;") {
		t.Errorf("the policy is %q", policy)
	}
	if policy := without.open(without.owner, "/app").Header.Get("Content-Security-Policy"); !strings.Contains(policy, "connect-src 'self';") {
		t.Errorf("got %q", policy)
	}
}

// now changes the attachments of the test as time would.
func (a *agencyTeam) now(query string) {
	a.t.Helper()
	if _, err := a.admin().ExecContext(a.t.Context(), query+fmt.Sprintf(" AND tenant_id = (SELECT tenant_id FROM core.tenant_domains WHERE hostname = '%s')", a.domain)); err != nil {
		a.t.Fatal(err)
	}
}
