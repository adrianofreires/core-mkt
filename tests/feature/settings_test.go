package feature_test

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/tests"
)

const (
	settingsPath = "/app/settings"
	agencyPath   = settingsPath + "/agency"
	brandPath    = settingsPath + "/brand"
	tagsPath     = settingsPath + "/tags"
	accountPath  = "/app/account"
	profilePath  = accountPath + "/profile"
)

func TestEachPersonSeesTheirSections(t *testing.T) {
	a := newProjectTeam(t)
	sections := func(res *webtest.Response) string {
		var paths []string
		for _, section := range res.AssertOK().Prop[[]struct {
			Path string `json:"path"`
		}]("sections") {
			paths = append(paths, strings.TrimPrefix(section.Path, "/app/"))
		}

		return strings.Join(paths, " ")
	}
	const all = "settings/agency settings/companies settings/services settings/brand settings/papers settings/fields settings/tags settings/holidays settings/files settings/automations settings/messages modules roles settings/codes settings/client-groups settings/clients settings/portal settings/accesses settings/signing"
	if got := sections(a.open(a.owner, settingsPath).AssertInertia("Settings")); got != all+" contracts/types contracts-templates projects-templates projects-tasks/statuses projects-tasks/channels" {
		t.Errorf("the owner has %q", got)
	}
	a.open(a.owner, statusesPath).AssertInertia("RecordStatuses").AssertProp("address", statusesPath)

	admin := a.joinAndSignIn("bia", "Administrator")
	if got := sections(a.open(admin, settingsPath)); got != "roles settings/portal" {
		t.Errorf("an administrator has %q", got)
	}
	for _, path := range []string{agencyPath, brandPath, tagsPath} {
		a.open(admin, path).AssertForbidden()
	}
	a.put(admin, agencyPath, url.Values{"name": {"Outra"}}).AssertForbidden()
	a.post(admin, brandPath, url.Values{"color": {"#0F6B5C"}}).AssertForbidden()
	a.post(admin, tagsPath, url.Values{"name": {"VIP"}, "color": {"#0F6B5C"}}).AssertForbidden()

	// Who has no section has no settings, but always an account.
	caio := a.limited("caio", "own_only")
	a.open(caio, "/app").AssertProp("user.hasSettings", false)
	a.open(caio, settingsPath).AssertNotFound()
	a.open(caio, accountPath).AssertInertia("AccountMenu")
}

func TestTheDetailsOfTheAgency(t *testing.T) {
	a := newTeam(t)
	details := func(change url.Values) url.Values {
		fields := url.Values{"name": {"Agência Nova"}, "country": {"PT"}, "timeZone": {"Europe/Lisbon"}, "locale": {"pt-BR"}, "currency": {"EUR"}, "workDays[]": {"0", "1", "2", "3", "4"}, "longDay": {"12"}}
		for name, value := range change {
			fields[name] = value
		}

		return fields
	}
	for name, value := range map[string]string{
		"name": "  ", "country": "XX", "timeZone": "Mars/Base", "locale": "xx", "currency": "???",
	} {
		if a.put(a.owner, agencyPath, details(url.Values{name: {value}})).Prop[string]("errors."+name) == "" {
			t.Errorf("%s accepts %q", name, value)
		}
	}
	a.put(a.owner, agencyPath, details(nil)).AssertInertia("SettingsAgency").
		AssertProp("status", "The details of the agency were saved.").AssertProp("details.country", "PT").
		AssertProp("agency.name", "Agência Nova").AssertProp("agency.timeZone", "Europe/Lisbon").AssertProp("agency.currency", "EUR")
	// What was already there keeps its currency, and each person keeps their language.
	a.open(a.owner, "/app").AssertSee(`lang="en"`)
	a.client.Do(tests.Request(a.domain, "/auth/agency/login")).AssertProp("agency.name", "Agência Nova")
	if got := auditDiff(t, a.domain, "core.agency.changed"); !strings.Contains(got, "Agência Nova") {
		t.Errorf("the history has %s", got)
	}
}

func TestTheBrandOfTheAgency(t *testing.T) {
	a := newTeam(t)
	signInPage := func() *webtest.Response {
		return a.client.NewBrowser().Do(tests.Request(a.domain, "/auth/agency/login")).AssertOK()
	}
	save := func(fields url.Values, files ...webtest.File) *webtest.Response {
		return a.owner.From(a.url(brandPath)).Upload(a.url(brandPath), fields, files...)
	}
	icon := signInPage().AssertDontSee("--accent-solid").AssertProp("agency.logo", "").Prop[string]("agency.icon")

	save(url.Values{"color": {"red"}}).AssertProp("errors.color", "The code has # and 6 more letters or numbers, such as #0F6B5C.")
	const refused = "Use a PNG or JPG image of up to 2 MB and 40 megapixels."
	save(url.Values{"color": {""}}, webtest.FakeFile("logo", "logo.png", 100)).AssertProp("errors.logo", refused)

	page := save(url.Values{"color": {"#0F6B5C"}}, webtest.FakeImage("logo", "logo.png", 400, 200)).AssertInertia("SettingsBrand").
		AssertProp("color", "#0F6B5C")
	if css := page.Prop[string]("brandStyle"); !strings.Contains(css, "--accent-solid:#0F6B5C") {
		t.Errorf("the style is %q", css)
	}
	logo := page.Prop[string]("agency.logo")
	// Everyone sees both, also before signing in.
	signInPage().AssertSee("--accent-solid:#0F6B5C").AssertProp("agency.logo", logo)
	// Browsers keep the icon of the tab for long, so a new brand gives it another address.
	if now := page.Prop[string]("agency.icon"); now == icon {
		t.Errorf("the icon is still at %s", now)
	} else {
		signInPage().AssertSee(`<link rel="icon" type="image/png" href="` + now + `">`)
	}
	a.client.NewBrowser().Do(tests.Request(a.domain, logo)).AssertOK().AssertHeader("Content-Type", "image/png")
	a.client.NewBrowser().Do(tests.Request(a.domain, logo[:len(logo)-64]+strings.Repeat("0", 64))).AssertNotFound()
	b := newTeam(t)
	b.client.NewBrowser().Do(tests.Request(b.domain, logo)).AssertNotFound()
	b.open(b.owner, "/app").AssertDontSee("--accent-solid:#0F6B5C")

	// Each part stays while the other changes.
	save(url.Values{"color": {""}}).AssertProp("agency.logo", logo).AssertProp("color", "").AssertProp("brandStyle", "")
	save(url.Values{"color": {"#2563EB"}, "removeLogo": {"1"}}).AssertProp("agency.logo", "").AssertProp("color", "#2563EB")
	a.client.NewBrowser().Do(tests.Request(a.domain, logo)).AssertNotFound()
	assertAudited(t, a.domain, "core.brand.changed")

	// Two colors are a gradient, for everyone, and the same one twice is a color alone.
	const gradient = "linear-gradient(135deg,#67ED3F,#19EFC7)"
	save(url.Values{"color": {"#67ED3F"}, "color2": {"red;}"}}).AssertProp("errors.color2", "The code has # and 6 more letters or numbers, such as #0F6B5C.")
	signInPage().AssertDontSee("linear-gradient")
	save(url.Values{"color": {"#67ED3F"}, "color2": {"#19efc7"}}).AssertProp("color2", "#19EFC7")
	signInPage().AssertSee("--accent-fill:" + gradient)
	save(url.Values{"color": {"#67ED3F"}, "color2": {"#67ed3f"}}).AssertProp("color2", "")
	save(url.Values{"color": {""}, "color2": {"#19EFC7"}}).AssertProp("color2", "").AssertProp("brandStyle", "")
}

func (a *agencyTeam) tags() (tags []string, ids map[string]string) {
	a.t.Helper()
	ids = map[string]string{}
	for _, tag := range a.open(a.owner, tagsPath).AssertInertia("SettingsTags").Prop[[]struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Color   string `json:"color"`
		Records int    `json:"records"`
	}]("tags") {
		tags, ids[tag.Name] = append(tags, fmt.Sprintf("%s %s %d", tag.Name, tag.Color, tag.Records)), tag.ID
	}

	return tags, ids
}

func (a *agencyTeam) assertTags(want ...string) map[string]string {
	a.t.Helper()
	got, ids := a.tags()
	if !slices.Equal(got, want) {
		a.t.Errorf("the tags are %q, want %q", got, want)
	}

	return ids
}

func TestTheTagsOfTheAgency(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "own_only")
	a.newTask(bia, "Da Bia", url.Values{"tags": {"Urgent"}})
	both := a.newTask(a.owner, "As duas", url.Values{"tags": {"Urgent", "Rush"}})
	a.post(a.owner, tagsPath, url.Values{"name": {" Black   Friday "}, "color": {"#aa3377"}}).AssertProp("status", "The tag was created.")
	// The count has also what the person who looks does not see.
	ids := a.assertTags("Black Friday #AA3377 0", "Rush #737373 1", "Urgent #737373 2")

	a.post(a.owner, tagsPath, url.Values{"name": {"urgent"}, "color": {"#AA3377"}}).AssertProp("errors.name", "Another tag already has this name")
	a.post(a.owner, tagsPath, url.Values{"name": {"Blue"}, "color": {"blue"}}).AssertProp("errors.color", "The code has # and 6 more letters or numbers, such as #0F6B5C.")
	urgent := tagsPath + "/" + ids["Urgent"]
	a.put(a.owner, urgent, url.Values{"name": {"URGENT"}, "color": {"#E11D48"}}).AssertProp("status", "The tag was saved.")
	a.open(a.owner, tasksPath+"?tab=all&search=duas").AssertSee("#E11D48")

	// Joining keeps every record, once, and the filters that each person saved.
	key := a.open(bia, tasksPath).Prop[string]("listKey")
	a.post(bia, filtersPath, url.Values{"list": {key}, "name": {"Mine"}, "values[tag][]": {ids["Urgent"], ids["Rush"]}})
	a.put(a.owner, urgent, url.Values{"name": {"rush"}, "color": {"#E11D48"}}).AssertProp("errors.name", "Another tag already has this name")
	join := url.Values{"name": {"rush"}, "color": {"#E11D48"}}
	asSystem(t, a.domain, forgetIdentity)
	// Not even with what the other address takes, or without a recent confirmation.
	a.put(a.owner, urgent, url.Values{"name": {"rush"}, "color": {"#E11D48"}, "join": {"1"}}).AssertProp("errors.name", "Another tag already has this name")
	a.owner.From(a.url(tagsPath)).Post(a.url(urgent+"/join"), join).AssertProp("errors.identity", "Confirm that it is you to go on")
	a.owner.From(a.url(tagsPath)).Delete(a.url(urgent)).AssertProp("errors.identity", "Confirm that it is you to go on")
	a.owner.From(a.url(tagsPath)).Post(a.url(identityPath), url.Values{"code": {tests.RecoveryCode(t, a.domain, a.email("owner"))}}).AssertPropMissing("errors.code")
	a.owner.From(a.url(tagsPath)).Post(a.url(urgent+"/join"), join).AssertPropMissing("errors.name")
	a.assertTags("Black Friday #AA3377 0", "Rush #737373 2")
	a.open(a.owner, both).AssertSee("Rush").AssertDontSee("URGENT")
	a.open(bia, tasksPath).AssertPropCount("saved.0.values.tag", 1).AssertProp("saved.0.values.tag.0", ids["Rush"])

	// Another agency has nothing to do with it.
	b := newTeam(t)
	b.put(b.owner, tagsPath+"/"+ids["Rush"], url.Values{"name": {"Mine"}, "color": {"#E11D48"}}).AssertNotFound()
	b.remove(b.owner, tagsPath+"/"+ids["Rush"]).AssertNotFound()

	a.remove(a.owner, tagsPath+"/"+ids["Rush"]).AssertProp("status", "The tag was deleted.")
	a.assertTags("Black Friday #AA3377 0")
	// A filter that has nothing else would show everything under its name.
	a.open(bia, tasksPath).AssertPropCount("saved", 0)
	a.open(a.owner, both).AssertOK().AssertDontSee("Rush")
	for _, action := range []string{"created", "changed", "joined", "deleted"} {
		assertAudited(t, a.domain, "core.tags."+action)
	}
}

func TestTheProfile(t *testing.T) {
	a := newTeam(t)
	a.open(a.owner, profilePath).AssertInertia("Account").AssertProp("profile.name", "Ana")

	a.put(a.owner, profilePath, url.Values{"name": {" "}, "locale": {"en"}, "timeZone": {"UTC"}}).AssertProp("status", nil)
	for name, value := range map[string]string{"locale": "xx", "timeZone": "Factory"} {
		fields := url.Values{"name": {"Ana Lima"}, "locale": {"pt-BR"}, "timeZone": {"Europe/Lisbon"}}
		fields[name] = []string{value}
		if a.put(a.owner, profilePath, fields).Prop[string]("errors."+name) == "" {
			t.Errorf("%s accepts %q", name, value)
		}
	}
	// Nothing lets a person change the e-mail that they sign in with.
	a.put(a.owner, profilePath, url.Values{"name": {"Ana Lima"}, "locale": {"pt-BR"}, "timeZone": {"Europe/Lisbon"}, "email": {"eva@example.test"}}).
		AssertProp("user.name", "Ana Lima").AssertProp("user.email", a.email("owner")).
		AssertSee(`lang="pt-BR"`).AssertProp("user.timeZone", "Europe/Lisbon")
	assertAudited(t, a.domain, "core.account.changed")

	sent := len(a.emails.Emails())
	a.post(a.owner, accountPath+"/password", nil).AssertInertia("Account")
	if len(a.emails.Emails()) != sent+1 {
		t.Fatal("no link to change the password")
	}
	_, token := lastEmail(t, a.emails, a.email("owner"))
	openLink(a.client.NewBrowser(), a.domain, resetPath, token).AssertOK()
}

// A permission without a screen is not on the page, and saving the role does not take it away.
func TestARoleKeepsWhatItsPageDoesNotShow(t *testing.T) {
	a := newTeam(t)
	asSystem(t, a.domain, `INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope)
		SELECT tenant_id, id, 'core.audit_logs.read', 'agency' FROM core.roles WHERE slug = 'member' ON CONFLICT DO NOTHING`)
	path := rolesPath + "/" + a.role("Team member")
	page := a.open(a.owner, path).AssertDontSee(`"key":"core.audit_logs.read"`)
	permissions := page.Prop[[]string]("role.permissions")
	if !slices.Contains(permissions, "core.audit_logs.read") {
		t.Fatalf("the page has %q", permissions)
	}
	a.put(a.owner, path, url.Values{"name": {"Team member"}, "dataScope": {"all"}, "permissions[]": permissions}).AssertPropMissing("errors.form")
	if got := countRows(t, a.domain, `SELECT count(*) FROM core.role_permissions WHERE permission_key = 'core.audit_logs.read' AND role_id IN (SELECT id FROM core.roles WHERE slug = 'member')`); got != 1 {
		t.Error("the role lost a permission")
	}
}

func TestTheRolesSayWhoHasThem(t *testing.T) {
	a := newTeam(t)
	a.join("bia", "Team member")
	submit(a.owner, a.domain, invitationsPath, url.Values{"email": {a.email("caio")}, "role": {a.role("Administrator")}}).AssertInertia("Invitations")
	a.open(a.owner, rolesPath).AssertProp("roles.0.owner", true).AssertProp("roles.0.holders.0", "Ana").
		AssertProp("roles.1.invited.0", a.email("caio")).AssertProp("roles.2.holders.0", "bia")
}
