package feature_test

import (
	"encoding/base64"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/tests"
)

// allow gives a role of the agency these permissions, and no other one.
func (a *agencyTeam) allow(role string, permissions ...string) {
	a.t.Helper()
	path := a.url(rolesPath + "/" + a.role(role))
	a.owner.From(path).Put(path, url.Values{"name": {role}, "dataScope": {"all"}, "permissions[]": permissions}).AssertPropCount("errors", 0)
}

// memberTabs are the parts of the page of a person, as someone sees them.
func (a *agencyTeam) memberTabs(browser *laraveltest.Client, member string) (names []string) {
	a.t.Helper()
	for _, tab := range a.open(browser, teamPath+"/"+member).AssertInertia("Member").Prop[[]struct {
		Name string `json:"name"`
	}]("tabs") {
		names = append(names, tab.Name)
	}

	return names
}

// Nobody gives someone else a permission that they lack, also by copying the role of who has it.
func TestDuplicatingARoleNeverGivesMoreThanOneHas(t *testing.T) {
	a := newTeam(t)
	admin := a.joinAndSignIn("bia", "Administrator")
	a.join("caio", "Team member")
	caio, ana := a.member("caio"), a.member("owner")
	ownerRole, memberRole := a.role("Owner"), a.role("Team member")
	roles := func() int { return countRows(t, a.domain, `SELECT count(*) FROM core.roles WHERE deleted_at IS NULL`) }

	// The copy of the role of the owner leaves out what the administrator lacks, and says it.
	page := a.open(admin, rolesPath+"/new?from="+ownerRole+"&member="+caio).AssertInertia("Role").
		AssertProp("copied.name", "Owner").AssertProp("copied.member.name", "caio")
	mine := a.open(admin, rolesPath+"/"+a.role("Administrator")).Prop[[]string]("role.permissions")
	all := a.open(a.owner, rolesPath+"/"+ownerRole).Prop[[]string]("role.permissions")
	copied := page.Prop[[]string]("copied.permissions")
	for _, key := range copied {
		if !slices.Contains(mine, key) {
			t.Errorf("the copy offers %s, which the administrator lacks", key)
		}
	}
	if len(copied) == 0 || len(copied) >= len(all) || len(page.Prop[[]string]("copied.left")) == 0 {
		t.Errorf("the copy has %d of %d permissions, and leaves out %v", len(copied), len(all), page.Prop[[]string]("copied.left"))
	}

	create := func(browser *laraveltest.Client, name, member string, permissions ...string) map[string]string {
		path := a.url(rolesPath + "/new")

		return browser.From(path).Post(a.url(rolesPath), url.Values{"name": {name}, "dataScope": {"all"}, "member": {member}, "permissions[]": permissions}).
			Prop[map[string]string]("errors")
	}
	before := roles()
	// The browser does not decide: each permission that the administrator lacks is refused, alone and among the others.
	for _, key := range all {
		if slices.Contains(mine, key) {
			continue
		}
		for _, sent := range [][]string{{key}, append(slices.Clone(copied), key)} {
			if got := create(admin, "Copy", caio, sent...); got["form"] != roleOutOfReach {
				t.Errorf("with %s: got %v", key, got)
			}
		}
	}
	// A good role does not reach whoever is out of reach, nor oneself. Then the role does not stay either.
	for _, member := range []string{ana, a.member("bia")} {
		if got := create(admin, "Copy", member, copied...); len(got) == 0 {
			t.Error("the role went to someone out of reach")
		}
	}
	for _, member := range []string{"0198c2a5-0000-7000-8000-000000000000", "x"} {
		admin.Post(a.url(rolesPath), url.Values{"name": {"Copy"}, "dataScope": {"all"}, "member": {member}, "permissions[]": copied}).AssertNotFound()
	}
	if after := roles(); after != before {
		t.Errorf("there are %d roles, want %d", after, before)
	}
	for member, role := range map[string]string{caio: memberRole, ana: ownerRole} {
		a.access(member).AssertProp("member.roleId", role)
	}

	// What they have, they give, and the person keeps the clients that they saw.
	if got := create(admin, "Copy", caio, copied...); len(got) > 0 {
		t.Errorf("got %v", got)
	}
	a.access(caio).AssertProp("member.role", "Copy").AssertProp("member.dataScope", "assigned_accounts")
	if got := create(admin, "Copy", "", copied...); got["name"] != "Another role already has this name" {
		t.Errorf("got %v", got)
	}
	// Someone who manages roles, but not the team, gives the role to nobody.
	a.allow("Copy", "core.roles.manage", "core.parties.read")
	a.giveAccess(a.owner, caio, a.role("Copy"), "all")
	manager := tests.SignInAs(t, a.client, a.domain, a.email("caio"), newPassword)
	a.join("davi", "Team member")
	manager.Post(a.url(rolesPath), url.Values{"name": {"Other"}, "dataScope": {"all"}, "member": {a.member("davi")}, "permissions[]": {"core.parties.read"}})
	a.access(a.member("davi")).AssertProp("member.role", "Team member")
	a.open(manager, rolesPath+"/new?from="+memberRole+"&member="+a.member("davi")).AssertInertia("Role").AssertProp("copied.member", nil)
	a.open(admin, rolesPath+"/new?from=x").AssertNotFound()
	assertAudited(t, a.domain, "core.roles.created")
}

func TestThePageOfAPerson(t *testing.T) {
	a := newProjectTeam(t)
	admin := a.joinAndSignIn("bia", "Administrator")
	a.join("caio", "Team member")
	caio, ana := a.member("caio"), a.member("owner")
	path := teamPath + "/" + caio

	if got := a.memberTabs(a.owner, caio); !slices.Equal(got, []string{"", "access", "projects", "projects-tasks", "hours", "notes"}) {
		t.Errorf("got the tabs %v", got)
	}
	// A tab that one may not see does not exist, nor does its address.
	a.allow("Administrator", "core.memberships.manage", "core.parties.read")
	if got := a.memberTabs(admin, caio); !slices.Equal(got, []string{"", "access", "notes"}) {
		t.Errorf("got the tabs %v", got)
	}
	for _, tab := range []string{"projects", "projects-tasks", "hours", "history", "x"} {
		a.open(admin, path+"/"+tab).AssertNotFound()
	}
	a.open(admin, path).AssertPropMissing("profile.rate")
	a.open(admin, path+"/access").AssertProp("canDuplicate", false)

	// Notes are of whoever wrote them, also for the owner.
	a.post(admin, path+"/notes", url.Values{"body": {"Wants to learn motion"}}).AssertPropCount("errors", 0)
	note := a.open(admin, path+"/notes").AssertPropCount("notes", 1).Prop[string]("notes.0.id")
	a.open(a.owner, path+"/notes").AssertPropCount("notes", 0)
	a.owner.From(a.url(path + "/notes")).Delete(a.url(path + "/notes/" + note)).AssertNotFound()
	a.post(admin, path+"/notes", url.Values{"body": {" "}}).AssertProp("errors.body", "Fill in this field.")

	// The work of the person, as far as whoever looks sees it.
	project := a.forClient(url.Values{"lead": {caio}, "team": {caio}})
	a.newTask(a.owner, "Escrever", url.Values{"people": {caio}})
	a.open(a.owner, path+"/projects").AssertPropCount("children.list.rows", 1).AssertProp("children.list.rows.0.id", idIn(project))
	a.open(a.owner, path+"/projects-tasks").AssertPropCount("children.list.rows", 1).AssertPropMissing("children.list.tabs")
	a.open(a.owner, teamPath+"/"+ana+"/projects-tasks").AssertPropCount("children.list.rows", 0)
	if work := a.open(a.owner, path+"/open-work").Body; strings.Count(work, `"count":1`) != 2 {
		t.Errorf("got the open work %s", work)
	}
	a.open(admin, path+"/open-work").AssertOK()

	month := a.open(a.owner, path+"/hours").AssertProp("month.minutes", 0).AssertProp("month.next", "").Prop[string]("month.previous")
	a.open(a.owner, path+"/hours?day="+month).AssertProp("month.first", month)
	a.open(a.owner, path+"/hours?day=2199-01-01").AssertProp("month.next", "")
}

func TestTheProfileOfAPerson(t *testing.T) {
	a := newTeam(t)
	admin := a.joinAndSignIn("bia", "Administrator")
	a.join("caio", "Team member")
	caio, ana := a.member("caio"), a.member("owner")
	path := teamPath + "/" + caio
	a.saveField(http.MethodPost, fieldsPath, custom.Field{Key: "core.member", Name: "Contract", Kind: custom.Text, Width: 6}).AssertProp("status", "The field was created.")
	field := a.open(a.owner, path+"/edit").AssertInertia("MemberForm").Prop[string]("customFields.0.name")

	photo := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG(t, 300, 200))
	save := func(browser *laraveltest.Client, member string, more map[string]any) map[string]string {
		body := map[string]any{"jobTitle": "Designer", "phone": "+55 11 98888-7766", "links": []string{"linkedin.com/in/caio", ""}, "signature": "Caio", "week": 2400}
		for name, value := range more {
			body[name] = value
		}

		return a.sendJSON(browser, http.MethodPut, teamPath+"/"+member+"/profile", body).Prop[map[string]string]("errors")
	}
	if errs := save(admin, caio, map[string]any{"photo": photo, "custom": map[string][]string{field: {"CLT"}}}); len(errs) > 0 {
		t.Fatal(errs)
	}
	page := a.open(a.owner, path).AssertProp("member.jobTitle", "Designer").AssertProp("member.links.0", "https://linkedin.com/in/caio").
		AssertPropCount("member.links", 1).AssertProp("custom.0.cell.text", "CLT")
	image := page.Prop[string]("member.photo")

	// Nothing stays when one part is wrong.
	for name, wrong := range map[string]any{
		"photo": "data:image/png;base64,eHh4", "links": []string{"javascript:alert(1)"}, "phone": strings.Repeat("1", 41), "week": 4801,
	} {
		if errs := save(admin, caio, map[string]any{"jobTitle": "Taken", name: wrong}); errs[name] == "" {
			t.Errorf("%s: got %v", name, errs)
		}
	}
	// Whoever is out of reach stays as they are. Whoever looks may change what is theirs.
	a.open(admin, teamPath+"/"+ana+"/edit").AssertNotFound()
	if errs := save(admin, ana, nil); errs["form"] != outOfReach {
		t.Errorf("got %v", errs)
	}
	if errs := save(admin, a.member("bia"), nil); len(errs) > 0 {
		t.Errorf("got %v", errs)
	}
	a.open(a.owner, teamPath+"/"+ana).AssertProp("member.jobTitle", "")
	a.open(a.owner, path).AssertProp("member.jobTitle", "Designer")

	// The photo is for the whole team, beside the name, and the custom fields only for whoever manages it.
	browser := a.client.NewBrowser()
	signIn(browser, a.domain, a.email("caio"), newPassword)
	a.join("davi", "Team member")
	davi := a.client.NewBrowser()
	signIn(davi, a.domain, a.email("davi"), newPassword)
	a.open(admin, image).AssertOK().AssertHeader("Content-Type", "image/png")
	a.open(browser, image).AssertOK()
	a.open(davi, image).AssertOK()
	a.open(browser, "/app").AssertProp("faces.own", image)
	if faces := a.open(davi, "/app").AssertProp("faces.own", "").Prop[map[string]string]("faces.team"); len(faces) != 1 || !slices.Contains(slices.Collect(maps.Values(faces)), image) {
		t.Errorf("got the photos %v", faces)
	}
	// Two people with the same name: nobody could say whose photo it is.
	a.sendJSON(davi, http.MethodPut, "/app/account/profile", map[string]any{
		"name": a.open(browser, "/app").Prop[string]("user.name"), "locale": "en", "timeZone": "UTC", "own": map[string]any{"jobTitle": "", "phone": "", "links": nil, "signature": ""},
	})
	a.open(browser, "/app").AssertProp("faces.own", image).AssertPropCount("faces.team", 0)
	if own := a.open(browser, "/app/account/profile").AssertInertia("Account").AssertProp("own.jobTitle", "Designer").Body; strings.Contains(own, "CLT") {
		t.Error("the person sees a custom field about them")
	}
	a.sendJSON(browser, http.MethodPut, "/app/account/profile", map[string]any{
		"name": "Caio", "locale": "en", "timeZone": "UTC", "own": map[string]any{"jobTitle": "Lead", "phone": "", "links": nil, "signature": "", "removePhoto": true},
	})
	a.open(a.owner, path).AssertProp("member.name", "Caio").AssertProp("member.jobTitle", "Lead").AssertProp("member.photo", "").AssertProp("custom.0.cell.text", "CLT")

	// The audit trail has the names of what changed, and nothing that somebody wrote.
	if diff := auditDiff(t, a.domain, "core.team.profile_changed"); strings.Contains(diff, "Lead") || strings.Contains(diff, "Designer") {
		t.Errorf("the audit trail has %s", diff)
	}

	// What was about the person leaves with them.
	a.post(a.owner, path+"/notes", url.Values{"body": {"Private"}})
	a.owner.Delete(a.url(path)).AssertInertia("RecordList")
	for table, query := range map[string]string{
		"profiles": `SELECT count(*) FROM core.member_profiles WHERE phone <> '' OR job_title = 'Lead'`, "notes": `SELECT count(*) FROM core.member_notes`,
		"custom fields": `SELECT count(*) FROM core.custom_values WHERE record_id = '` + caio + `'`,
	} {
		want := 0
		if table == "profiles" {
			want = 1 // That of whoever changed their own.
		}
		if got := countRows(t, a.domain, query); got != want {
			t.Errorf("%d %s are left, want %d", got, table, want)
		}
	}
}

func TestTheListOfTheTeam(t *testing.T) {
	a := newTeam(t)
	a.join("bia", "Team member")
	a.join("caio", "Administrator")
	a.sendJSON(a.owner, http.MethodPut, teamPath+"/"+a.member("bia")+"/profile", map[string]any{"jobTitle": "Redação", "phone": "+55 (11) 98888-7766", "week": 2400}).
		AssertPropCount("errors", 0)

	for query, want := range map[string]int{
		"": 3, "?search=redacao": 1, "?search=bia%40": 1, "?search=8888-7766": 1, "?search=777": 0, "?search=bia+redacao": 1, "?search=nobody": 0,
		"?role=" + a.role("Administrator"): 1, "?status=suspended": 0, "?status=suspended&status=active": 3,
	} {
		if got := len(a.people(a.owner, query)); got != want {
			t.Errorf("%q finds %d people, want %d", query, got, want)
		}
	}

	ids := a.open(a.owner, teamPath+"/ids").Body
	if strings.Count(ids, "-") != 3*4 {
		t.Errorf("got %s", ids)
	}
	file := a.owner.From(a.url(teamPath)).Post(a.url(teamPath+"/bulk-export"), url.Values{"ids": {a.member("bia") + "," + a.member("caio")}, "format": {"csv"}}).Body
	for _, part := range []string{"job_title", "Redação", a.email("bia"), "Administrator"} {
		if !strings.Contains(file, part) {
			t.Errorf("the file has no %q: %s", part, file)
		}
	}
	bia := a.client.NewBrowser()
	signIn(bia, a.domain, a.email("bia"), newPassword)
	a.open(bia, teamPath+"/ids").AssertNotFound()
	bia.From(a.url("/app")).Post(a.url(teamPath+"/bulk-export"), url.Values{"ids": {a.member("caio")}, "format": {"csv"}}).AssertNotFound()
}
