package feature_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/sdk"
)

const channelsPath = tasksPath + "/channels"

func (a *agencyTeam) channels() []sdk.ListItem {
	a.t.Helper()

	return a.open(a.owner, channelsPath).AssertInertia("RecordNames").Prop[[]sdk.ListItem]("list")
}

func (a *agencyTeam) saveChannels(browser *laraveltest.Client, seen, items []sdk.ListItem) *webtest.Response {
	a.t.Helper()
	body, err := json.Marshal(map[string]any{"seen": seen, "items": items})
	if err != nil {
		a.t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPut, a.url(channelsPath), bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")

	return browser.From(a.url(channelsPath)).Do(request)
}

// pieces is such as "instagram", "4", "blog", "1" as the values of the field.
func pieces(pairs ...string) (rows []string) {
	for pair := range slices.Chunk(pairs, 2) {
		rows = append(rows, sdk.EncodeRow(pair...))
	}

	return rows
}

// published is where the work of a task goes, and when.
func (a *agencyTeam) published(task string) string {
	a.t.Helper()

	return strings.Join(append(a.field(a.owner, task, "pieces").Value, a.field(a.owner, task, "airs").Value...), " ")
}

func (a *agencyTeam) fact(browser *laraveltest.Client, record, label string) sdk.Cell {
	a.t.Helper()
	for _, fact := range a.open(browser, record).Prop[[]sdk.Fact]("record.facts") {
		if fact.Label == label {
			return fact.Cell
		}
	}

	return sdk.Cell{}
}

func TestTheChannelsOfATask(t *testing.T) {
	a := newProjectTeam(t)
	project := a.newProject(a.owner, "Site", nil)
	in := "project:" + idIn(project)
	task := a.newTask(a.owner, "Carrossel", url.Values{"relation": {in}, "due": {"2030-01-10"}, "pieces": pieces("instagram", "4", "blog", "1"), "airs": {"2030-01-12T09:00"}})
	if got, want := a.published(task), `["instagram","4"] ["blog","1"] 2030-01-12T09:00`; got != want {
		t.Errorf("the task has %s, want %s", got, want)
	}

	for name, wrong := range map[string]url.Values{
		"no channel": {"pieces": pieces("orkut", "1")}, "none": {"pieces": pieces("blog", "0")}, "many": {"pieces": pieces("blog", "1000")},
		"twice": {"pieces": pieces("blog", "1", "blog", "2")}, "half": {"pieces": pieces("blog", "1.5")}, "a day": {"airs": {"2030-01-12"}},
		"a wrong day": {"airs": {"2030-02-31T09:00"}},
	} {
		if errors := a.patch(a.owner, task, wrong).Prop[map[string]string]("errors"); len(errors) == 0 {
			t.Errorf("%s: no error", name)
		}
	}

	// It goes live before it is ready.
	if a.field(a.owner, task, "airs").Below != nil {
		t.Error("the page warns without a reason")
	}
	a.patch(a.owner, task, url.Values{"airs": {"2030-01-09T18:30"}})
	if below := a.field(a.owner, task, "airs").Below; below == nil || below.Key != "projects.task.airs_early" {
		t.Errorf("got %+v", below)
	}

	// Someone else changed the pieces meanwhile.
	send := func(now, seen []string) map[string]string {
		body, _ := json.Marshal(map[string]any{"values": url.Values{"pieces": now}, "seen": url.Values{"pieces": seen}})
		request := httptest.NewRequest(http.MethodPatch, a.url(task), bytes.NewReader(body))
		request.Header.Set("Content-Type", "application/json")

		return a.owner.From(a.url(task)).Do(request).AssertInertia("Record").Prop[map[string]string]("errors")
	}
	if errors := send(pieces("instagram", "5"), pieces("instagram", "4", "blog", "1")); len(errors) != 0 {
		t.Errorf("got %v", errors)
	}
	if errors := send(pieces("blog", "9"), pieces("instagram", "4", "blog", "1")); errors["conflict"] == "" {
		t.Errorf("got %v", errors)
	}

	// The project adds up what goes live.
	a.newTask(a.owner, "Post", url.Values{"relation": {in}, "pieces": pieces("tiktok", "7", "instagram", "1"), "airs": {"2030-01-20T09:00"}})
	a.newTask(a.owner, "Rascunho", url.Values{"relation": {in}, "pieces": pieces("blog", "50")})
	sum := []string{}
	for _, amount := range a.fact(a.owner, project, "projects.project.pieces").Amounts {
		sum = append(sum, amount.Label+" "+strconv.Itoa(amount.Count))
	}
	if want := []string{"projects.channel.tiktok 7", "projects.channel.instagram 6"}; !slices.Equal(sum, want) {
		t.Errorf("the project has %q, want %q", sum, want)
	}
	a.assertTasks(a.owner, "?tab=all&channel=tiktok", "Post")
	a.assertTasks(a.owner, "?tab=all&channel=blog", "Rascunho")

	// The export says it too, and so does the history.
	body := a.open(a.owner, project+"/export?format=json&parts=tasks").Body
	for _, want := range []string{`"TikTok: 7, Instagram: 1"`, `"2030-01-20T09:00"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the export has no %s", want)
		}
	}
	var seen []string
	for _, panel := range a.open(a.owner, task).Prop[[]sdk.Panel]("record.panels") {
		for _, entry := range panel.Entries {
			if entry.Label == "projects.activity.changed_pieces" {
				seen = append(seen, entry.From.Text+" > "+entry.To.Text)
			}
		}
	}
	if want := []string{"Instagram: 4, Blog: 1 > Instagram: 5"}; !slices.Equal(seen, want) {
		t.Errorf("the history has %q, want %q", seen, want)
	}

	// Whoever only reads sees both, and changes neither.
	a.newTask(a.owner, "Aberta", url.Values{"everyone": {"1"}, "pieces": pieces("blog", "2"), "airs": {"2030-01-20T09:00"}})
	caio := a.limited("caio", "assigned_accounts")
	a.allowMembers("projects.read")
	open := a.find(caio, "Aberta")
	if cell := a.fact(caio, open, "projects.task.pieces"); len(cell.Amounts) != 1 || cell.Amounts[0].Count != 2 || cell.Amounts[0].Icon == "" {
		t.Errorf("got %+v", cell)
	}
	if cell := a.fact(caio, open, "projects.task.airs"); cell.Text != "2030-01-20T09:00" {
		t.Errorf("got %+v", cell)
	}
	a.patch(caio, open, url.Values{"pieces": pieces("blog", "3")}).AssertNotFound()
}

func TestASubtaskIsNotPublished(t *testing.T) {
	a := newProjectTeam(t)
	whole, other := a.newTask(a.owner, "Campanha", nil), a.newTask(a.owner, "Post", url.Values{"pieces": pieces("blog", "1")})
	a.act(a.owner, whole, sdk.PartAdd, url.Values{"titles": {"Parte"}})
	part := a.part(a.owner, whole, "Parte")
	if a.field(a.owner, part, "pieces") != nil || a.field(a.owner, part, "airs") != nil {
		t.Error("a subtask has the fields")
	}
	// Nobody loses the pieces without knowing.
	if message := a.act(a.owner, other, sdk.PartInto, url.Values{"whole": {idIn(whole)}}).Prop[string]("errors.whole"); !strings.Contains(message, "pieces") {
		t.Errorf("got %q", message)
	}
	a.patch(a.owner, other, url.Values{"pieces": {}})
	a.act(a.owner, other, sdk.PartInto, url.Values{"whole": {idIn(whole)}})
	a.assertParts(a.owner, whole, "Parte", "Post")
}

func TestTheAgencyChoosesItsChannels(t *testing.T) {
	a := newProjectTeam(t)
	first := a.channels()
	if len(first) != 11 || first[0].Name != "Instagram" || first[10].Name != "Print" {
		t.Fatalf("got %+v", first)
	}
	task := a.newTask(a.owner, "Post", url.Values{"pieces": pieces("facebook", "2")})
	first = a.channels()
	for _, one := range first {
		if one.Icon != sdk.ChannelIcon(one.Value, one.Name) {
			t.Errorf("%s has the icon %q in the settings", one.Name, one.Icon)
		}
	}
	if first[1].Used != 1 || first[0].Used != 0 {
		t.Errorf("got %+v", first)
	}

	refused := func(why string, seen, items []sdk.ListItem) {
		t.Helper()
		if a.saveChannels(a.owner, seen, items).Prop[string]("errors.items") == "" {
			t.Errorf("%s: no error", why)
		}
	}
	twin, unnamed := slices.Clone(first), slices.Clone(first)
	twin[2].Name, unnamed[2].Name = " instagram", " "
	off := slices.Clone(first)
	for i := range off {
		off[i].Off = true
	}
	refused("two with one name", first, twin)
	refused("no name", first, unnamed)
	refused("none in use", first, off)
	refused("nothing", first, nil)
	refused("one that a task uses goes away", first, slices.Delete(slices.Clone(first), 1, 2))
	refused("someone changed them", first[1:], first)

	// Facebook stops, TikTok goes away, Blog has another name, and there is a new one.
	next := slices.Delete(slices.Clone(first), 2, 3)
	next[1].Off = true
	at := slices.IndexFunc(next, func(one sdk.ListItem) bool { return one.Value == "blog" })
	next[at].Name = "Blog da casa"
	next = append(next, sdk.ListItem{Value: "new-1", Name: "Outdoor"})
	a.saveChannels(a.owner, first, next).AssertProp("status", "List saved.")
	now := a.channels()
	if len(now) != 11 || !now[1].Off || now[at].Name != "Blog da casa" || now[10].Name != "Outdoor" || now[10].Value == "new-1" {
		t.Fatalf("got %+v", now)
	}

	// The task keeps its channel, and a new one does not get it.
	if got := a.published(task); got != `["facebook","2"] ` {
		t.Errorf("the task has %s", got)
	}
	a.patch(a.owner, task, url.Values{"pieces": pieces("facebook", "3", now[10].Value, "1")})
	if got := a.published(task); !strings.HasPrefix(got, `["facebook","3"] [`) {
		t.Errorf("the task has %s", got)
	}
	other := a.newTask(a.owner, "Outro", nil)
	for _, gone := range []string{"facebook", "tiktok"} {
		if len(a.patch(a.owner, other, url.Values{"pieces": pieces(gone, "1")}).Prop[map[string]string]("errors")) == 0 {
			t.Errorf("a new task gets %s", gone)
		}
	}
	a.assertTasks(a.owner, "?tab=all&channel=facebook", "Post")

	// It has a permission of its own, and another agency has its own channels.
	caio := a.limited("caio", "assigned_accounts")
	a.open(caio, channelsPath).AssertNotFound()
	a.saveChannels(caio, now, first).AssertNotFound()
	b := newProjectTeam(t)
	if list := b.channels(); len(list) != 11 || list[2].Name != "TikTok" || list[1].Off {
		t.Errorf("another agency has %+v", list)
	}
}

func TestCopiesAndRepetitionsMoveTheAirDate(t *testing.T) {
	a := newProjectTeam(t)
	project := a.newProject(a.owner, "Mensal January", url.Values{"start": {"2030-01-01"}, "due": {"2030-01-31"}})
	more := url.Values{"relation": {"project:" + idIn(project)}, "due": {"2030-01-09"}, "pieces": pieces("blog", "2"), "airs": {"2030-01-11T18:30"}}
	a.newTask(a.owner, "Mapa", more)
	task := a.newTask(a.owner, "Sozinha", url.Values{"due": {"2030-01-09"}, "pieces": pieces("blog", "2"), "airs": {"2030-01-11T18:30"}})

	a.act(a.owner, project, sdk.RepeatSet, every(sdk.RepeatMonth, "Mensal {month}", nil)).AssertProp("status", "The repetition is saved.")
	a.act(a.owner, task, sdk.RepeatSet, every(sdk.RepeatMonth, "Sozinha", nil)).AssertProp("status", "The repetition is saved.")
	a.agenda(moment("2030-02-01", "00:01"))
	a.agenda(moment("2030-02-09", "00:01"))
	for _, title := range []string{"Mapa", "Sozinha"} {
		pages := a.titled(a.owner, title)
		if len(pages) != 2 {
			t.Fatalf("there are %d tasks %s", len(pages), title)
		}
		if got, want := a.published(pages[1]), `["blog","2"] 2030-02-11T18:30`; got != want {
			t.Errorf("the next %s has %s, want %s", title, got, want)
		}
	}

	// In the copy of a project, it keeps its distance from the due date that the person chose.
	fields := url.Values{}
	for _, field := range a.open(a.owner, project+"/copy").Prop[[]sdk.Field]("fields") {
		fields[field.Name] = field.Value
	}
	var row []string
	if err := json.Unmarshal([]byte(fields["tasks"][0]), &row); err != nil {
		t.Fatal(err)
	}
	row[2] = "2031-05-01"
	fields["tasks"] = []string{sdk.EncodeRow(row...)}
	fields["start"], fields["due"] = []string{"2031-01-01"}, []string{"2031-12-31"}
	a.form(a.owner, http.MethodPost, project+"/copy", fields).AssertInertia("Record")
	copied := a.titled(a.owner, "Mapa")
	if got, want := a.published(copied[len(copied)-1]), `["blog","2"] 2031-05-03T18:30`; got != want {
		t.Errorf("the copy has %s, want %s", got, want)
	}

	// The tasks of a stage take it with them.
	plan := a.newStage(project, "Planejar", url.Values{"due": {"2030-01-10"}})
	first := a.titled(a.owner, "Mapa")[0]
	a.patch(a.owner, first, url.Values{"stage": {plan}})
	res := a.act(a.owner, project, sdk.StageSave, url.Values{"id": {plan}, "name": {"Planejar"}, "color": {"#7C3AED"}, "due": {"2030-01-13"}})
	a.accept(a.owner, res)
	if got, want := a.published(first), `["blog","2"] 2030-01-14T18:30`; got != want {
		t.Errorf("the task has %s, want %s", got, want)
	}
}

func TestImportingChannels(t *testing.T) {
	a := newProjectTeam(t)
	got, _ := a.bring(a.owner, tasksPath, nil, importRow{Values: sdk.Values{"title": {"Post"}, "pieces": pieces("instagram", "3")}})
	assertCounts(t, got, "projects.task. 1")
	if got := a.published(a.find(a.owner, "Post")); got != `["instagram","3"] ` {
		t.Errorf("the task has %s", got)
	}
	got, _ = a.bring(a.owner, tasksPath, nil, importRow{Values: sdk.Values{"title": {"Outro"}, "pieces": pieces("orkut", "3")}})
	if len(got.Errors) != 1 || got.Errors[0].Field != "pieces" {
		t.Errorf("got %+v", got)
	}
}
