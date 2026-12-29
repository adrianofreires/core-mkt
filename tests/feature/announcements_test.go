package feature_test

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/announcements"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/heard"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
)

const (
	announcementsPath = announcements.Path
	allAnnouncements  = announcementsPath + "/all"
)

func (a *agencyTeam) showsAnnouncements(on bool) *webtest.Response {
	a.t.Helper()

	return a.sendJSON(a.owner, http.MethodPut, portalSettings+"/announcements", map[string]any{"on": on}).AssertPropMissing("errors.form")
}

type to = map[string]any

func everybody() to                    { return to{"by": "all", "ids": []string{}} }
func some(by string, ids ...string) to { return to{"by": by, "ids": ids} }

func (a *agencyTeam) writes(browser *laraveltest.Client, id string, more map[string]any) *webtest.Response {
	a.t.Helper()
	body := map[string]any{"title": "News", "html": "<p>Read this.</p>", "team": nil, "clients": nil, "from": "", "until": "", "loud": false, "confirms": false,
		"byMail": false, "draft": false, "again": false, "revision": 1, "custom": map[string]any{}}
	maps.Copy(body, more)
	if id != "" {
		return a.sendFrom(browser, allAnnouncements, http.MethodPut, announcementsPath+"/"+id, body)
	}

	return a.sendFrom(browser, allAnnouncements, http.MethodPost, announcementsPath, body)
}

// announces publishes one with this title, and returns its ID.
func (a *agencyTeam) announces(title string, more map[string]any) string {
	a.t.Helper()
	body := map[string]any{"title": title}
	maps.Copy(body, more)
	a.writes(a.owner, "", body).AssertInertia("AnnouncementsAll")

	return a.announcement(title).ID
}

func (a *agencyTeam) announcement(title string) announcements.Row {
	a.t.Helper()
	for _, one := range a.open(a.owner, allAnnouncements).AssertInertia("AnnouncementsAll").Prop[[]announcements.Row]("all") {
		if one.Title == title {
			return one
		}
	}
	a.t.Fatalf("there is no announcement %q", title)

	return announcements.Row{}
}

// reads are the titles that a person has, on their first page and on that of the announcements.
func (a *agencyTeam) reads(browser *laraveltest.Client, base string) (titles []string) {
	a.t.Helper()
	page, home := "Announcements", "/app"
	if base == announcements.PortalPath {
		page, home = "PortalAnnouncements", portalPath
	}
	answer := a.open(browser, base)
	atHome := a.open(browser, home).Prop[[]announcements.Item]("announcements")
	if answer.Status == http.StatusNotFound {
		if len(atHome) > 0 {
			a.t.Errorf("the first page has %d that the other does not", len(atHome))
		}

		return nil
	}
	for i, one := range answer.AssertInertia(page).Prop[[]announcements.Item]("mine") {
		titles = append(titles, one.Title)
		if i >= len(atHome) || atHome[i].ID != one.ID {
			a.t.Errorf("the first page does not have %s", one.Title)
		}
	}
	slices.Sort(titles)

	return titles
}

func (a *agencyTeam) assertReads(who string, browser *laraveltest.Client, base string, want ...string) {
	a.t.Helper()
	if got := a.reads(browser, base); !slices.Equal(got, want) {
		a.t.Errorf("%s reads %q, want %q", who, got, want)
	}
}

func (a *agencyTeam) announcer(door portal.Door) *announcements.Store {
	return &announcements.Store{DB: a.app(), Reg: registry(), Door: door}
}

// mailed is to whom the e-mails go at a moment, as the start of the address and the subject.
func (a *agencyTeam) mailed(now time.Time) (sent []string) {
	a.t.Helper()
	add := func(email, summary string) {
		if name, domain, _ := strings.Cut(email, "@"); strings.HasSuffix(domain, a.domain) {
			sent = append(sent, name+": "+summary)
		}
	}
	if err := a.announcer(portal.Door{Mode: portal.Open, Mails: true}).Work(a.t.Context(), now, announcements.Senders{
		Team: func(_ context.Context, one notices.Letter) error {
			add(one.Email, one.Summary)

			return nil
		},
		Client: func(_ context.Context, one heard.Letter) error {
			add(one.Email, one.Summary)

			return nil
		},
	}); err != nil {
		a.t.Error(err)
	}
	slices.Sort(sent)

	return sent
}

func (a *agencyTeam) assertMailed(what string, now time.Time, want ...string) {
	a.t.Helper()
	if got := a.mailed(now); !slices.Equal(got, want) {
		a.t.Errorf("%s: the e-mails go to %q, want %q", what, got, want)
	}
}

// moved changes when one starts and ends, as if time had passed.
func (a *agencyTeam) moved(id, starts, ends string) {
	a.t.Helper()
	asSystem(a.t, a.domain, `UPDATE core.announcements SET starts_at = NOW() + $2::interval, ends_at = NOW() + NULLIF($3, '')::interval WHERE id = $1`, id, starts, ends)
}

// The proof of EM-95: each person sees only what is for them, and only while it is on.
func TestEachPersonReadsOnlyWhatIsForThem(t *testing.T) {
	a := newPortalTeam(t)
	a.showsAnnouncements(true)
	bia := a.limited("bia", "assigned_accounts")
	leo := a.joinAndSignIn("leo", "Administrator")
	monthly := a.newGroup("Monthly")
	aurora, boreal := a.clientWith(a.owner, "Aurora", url.Values{"groups[]": {monthly}}), a.newClient(a.owner, "Boreal")
	marina, contact := a.contact(aurora, "Marina")
	rafael, _ := a.contact(boreal, "Rafael")
	const team, theirs = announcementsPath, announcements.PortalPath

	mail := map[string]any{"byMail": true}
	with := func(more map[string]any) map[string]any {
		maps.Copy(more, mail)

		return more
	}
	a.announces("To the team", with(map[string]any{"team": everybody()}))
	a.announces("To the members", with(map[string]any{"team": some("roles", a.role("Team member"))}))
	a.announces("To Leo", with(map[string]any{"team": some("people", a.member("leo"))}))
	a.announces("To clients", with(map[string]any{"clients": everybody()}))
	a.announces("To the monthly", with(map[string]any{"clients": some("groups", monthly)}))
	a.announces("To Boreal", with(map[string]any{"clients": some("clients", idIn(boreal))}))
	a.announces("Draft", with(map[string]any{"team": everybody(), "clients": everybody(), "draft": true}))
	later := a.announces("Later", with(map[string]any{"team": everybody(), "clients": everybody(), "from": time.Now().UTC().AddDate(0, 0, 3).Format("2006-01-02T15:04")}))
	over := a.announces("Over", with(map[string]any{"team": everybody(), "clients": everybody()}))
	a.moved(over, "-3 days", "-1 minute")
	ended := a.announces("Ended", with(map[string]any{"team": everybody(), "clients": everybody()}))
	a.sendFrom(a.owner, allAnnouncements, http.MethodPost, announcementsPath+"/"+ended+"/end", nil).AssertProp("status", "It ended. Nobody else sees it.")

	check := func() {
		t.Helper()
		a.assertReads("bia", bia, team, "To the members", "To the team")
		a.assertReads("leo", leo, team, "To Leo", "To the team")
		a.assertReads("marina", marina, theirs, "To clients", "To the monthly")
		a.assertReads("rafael", rafael, theirs, "To Boreal", "To clients")
	}
	check()
	// Who only looks at the portal sees what the client does.
	a.assertReads("the preview", a.previews(a.owner, aurora, idsOf([]string{contact})[0]), theirs, "To clients", "To the monthly")

	// Nobody opens one of the others by its address, nor what only those who take care of them have.
	for _, title := range []string{"To Leo", "To clients", "Draft", "Later", "Over", "Ended"} {
		id := a.announcement(title).ID
		a.sendJSON(bia, http.MethodPost, team+"/"+id+"/read", nil).AssertNotFound()
	}
	for _, title := range []string{"To the team", "To Boreal", "Draft", "Later", "Over", "Ended"} {
		a.inPortal(marina, http.MethodPost, theirs+"/"+a.announcement(title).ID+"/read", nil).AssertNotFound()
	}
	for _, path := range []string{allAnnouncements, team + "/new", team + "/" + later + "/edit", team + "/" + later + "/readers"} {
		a.open(bia, path).AssertNotFound()
	}
	a.writes(bia, "", map[string]any{"team": everybody()}).AssertNotFound()
	a.sendJSON(bia, http.MethodDelete, team+"/"+later, nil).AssertNotFound()

	// The e-mails follow the same rule. Whoever wrote it receives none.
	a.assertMailed("before the wait", time.Now())
	a.assertMailed("after it", soon(), "bia: To the members", "bia: To the team", "leo: To Leo", "leo: To the team",
		"marina: To clients", "marina: To the monthly", "rafael: To Boreal", "rafael: To clients")
	a.assertMailed("only once", soon())

	// On its day the scheduled one shows, to who has it then.
	a.moved(later, "-1 minute", "")
	a.assertReads("bia", bia, team, "Later", "To the members", "To the team")
	a.assertReads("rafael", rafael, theirs, "Later", "To Boreal", "To clients")
	a.moved(later, "-2 days", "-1 second")
	check()

	// A client that leaves the group stops at once.
	asSystem(t, a.domain, `DELETE FROM core.client_group_links WHERE group_id = $1`, monthly)
	a.assertReads("marina", marina, theirs, "To clients")

	a.showsAnnouncements(false)
	for name, browser := range map[string]*laraveltest.Client{"marina": marina, "rafael": rafael} {
		a.open(browser, theirs).AssertNotFound().AssertInertia("PortalMissing")
		a.assertReads(name, browser, theirs)
		a.open(browser, portalPath+"/brand").AssertProp("announcement", nil)
	}
}

// Between the announcement and its e-mail, a person may have left, or read it.
func TestTheEmailOfAnAnnouncementChecksAgain(t *testing.T) {
	a := newPortalTeam(t)
	a.showsAnnouncements(true)
	client := a.newClient(a.owner, "Aurora")
	_, contact := a.contact(client, "Marina")
	bia := a.limited("bia", "assigned_accounts")
	both := map[string]any{"team": everybody(), "clients": everybody(), "byMail": true}
	for name, one := range map[string]struct {
		lose, back func(id string)
		left       []string
	}{
		"read": {func(id string) {
			a.sendJSON(bia, http.MethodPost, announcementsPath+"/"+id+"/read", nil)
			marina := a.client.NewBrowser() // A suspension ends the sessions.
			a.signInPortal(marina, "marina@client-"+a.domain, newPassword)
			a.inPortal(marina, http.MethodPost, announcements.PortalPath+"/"+id+"/read", nil).AssertInertia("PortalAccount")
		}, func(string) {}, nil},
		"suspended": {func(string) { a.sendJSON(a.owner, http.MethodPost, contact+"/portal/suspension", nil) },
			func(string) { a.remove(a.owner, contact+"/portal/suspension") }, []string{"bia"}},
		"archived":          {func(string) { a.post(a.owner, client+"/archive", nil) }, func(string) { a.remove(a.owner, client+"/archive") }, []string{"bia"}},
		"off in the portal": {func(string) { a.showsAnnouncements(false) }, func(string) { a.showsAnnouncements(true) }, []string{"bia"}},
		"ended":             {func(id string) { a.sendJSON(a.owner, http.MethodPost, announcementsPath+"/"+id+"/end", nil) }, func(string) {}, nil},
		"deleted":           {func(id string) { a.sendJSON(a.owner, http.MethodDelete, announcementsPath+"/"+id, nil) }, func(string) {}, nil},
		"refused": {func(string) {
			a.sendJSON(a.owner, http.MethodPut, contact+"/mails", map[string]any{"kind": "announcement", "on": false})
			a.wantsMail(bia)
		}, func(string) {
			a.sendJSON(a.owner, http.MethodPut, contact+"/mails", map[string]any{"kind": "announcement", "on": true})
			a.wantsMail(bia, "announcement")
		}, nil},
		"the agency turned them off": {func(string) { a.turnMail("announcement", ""); a.turnMail("client_announcement", "") },
			func(string) { a.turnMail("announcement", "1"); a.turnMail("client_announcement", "1") }, nil},
		"nothing": {func(string) {}, func(string) {}, []string{"bia", "marina"}},
	} {
		t.Run(name, func(t *testing.T) {
			id := a.announces(name, both)
			one.lose(id)
			want := []string{}
			for _, who := range one.left {
				want = append(want, who+": "+name)
			}
			if got := append([]string{}, a.mailed(soon())...); !slices.Equal(got, want) {
				t.Errorf("the e-mails go to %q, want %q", got, want)
			}
			one.back(id)
			a.assertMailed("what did not go does not go later", soon())
		})
	}
}

func TestReadingAndConfirming(t *testing.T) {
	a := newPortalTeam(t)
	a.showsAnnouncements(true)
	marina, _ := a.contact(a.newClient(a.owner, "Aurora"), "Marina")
	bia := a.limited("bia", "assigned_accounts")
	plain := a.announces("Break", map[string]any{"team": everybody(), "clients": everybody(), "loud": true})
	a.moved(plain, "-1 hour", "")
	rules := a.announces("Rules", map[string]any{"team": everybody(), "loud": true, "confirms": true})

	a.open(bia, "/app/notices").AssertProp("announcement.title", "Rules").AssertProp("announcement.more", float64(1)).AssertProp("announcement.by", a.open(a.owner, "/app").Prop[string]("user.name"))
	// The client knows only that the agency wrote it.
	a.open(marina, portalPath+"/brand").AssertProp("announcement.title", "Break").AssertProp("announcement.by", "").AssertProp("announcement.more", float64(0))
	a.sendJSON(bia, http.MethodPost, announcementsPath+"/"+rules+"/read", nil)
	a.open(bia, "/app/notices").AssertProp("announcement.title", "Break")
	a.sendJSON(bia, http.MethodPost, announcementsPath+"/"+plain+"/read", nil)
	a.open(bia, "/app/notices").AssertProp("announcement", nil)
	a.sendJSON(bia, http.MethodPost, announcementsPath+"/"+plain+"/read/undo", nil)
	a.open(bia, "/app/notices").AssertProp("announcement.title", "Break")
	a.sendJSON(bia, http.MethodPost, announcementsPath+"/"+rules+"/read/undo", nil).AssertNotFound() // A confirmation stays.
	a.inPortal(marina, http.MethodPost, announcements.PortalPath+"/"+plain+"/read", nil)
	a.open(marina, portalPath).AssertProp("announcement", nil)

	if one := a.announcement("Rules"); one.Confirmed != 1 || one.Reached != 2 {
		t.Errorf("%d of %d confirmed", one.Confirmed, one.Reached)
	}
	readers := func() announcements.Readers {
		return a.open(a.owner, announcementsPath+"/"+rules+"/readers").AssertOK().JSON[announcements.Readers]()
	}
	if all := readers(); len(all.Missing) != 1 || all.Missing[0].About != "Owner" || len(all.Confirmed) != 1 || all.Confirmed[0].About != "Team member" || !all.Reminds {
		t.Errorf("the readers are %+v", all)
	}
	a.sendJSON(a.owner, http.MethodPost, announcementsPath+"/"+rules+"/remind", nil).AssertProp("status", "1 person receives the reminder.")
	a.sendJSON(a.owner, http.MethodPost, announcementsPath+"/"+rules+"/remind", nil).AssertProp("errors.form", "Somebody has already sent a reminder today.")
	if readers().Reminds {
		t.Error("it reminds twice in a day")
	}
	if got := a.mailed(soon()); len(got) != 1 || !strings.HasSuffix(got[0], ": Please confirm: Rules") {
		t.Errorf("the reminder is %q", got)
	}

	// Another text asks again, and only when the person who changed it wants so.
	row := a.announcement("Rules")
	a.writes(a.owner, rules, map[string]any{"title": "Rules", "team": everybody(), "confirms": true, "revision": row.Revision}).AssertProp("status", "The announcement is on.")
	a.writes(a.owner, rules, map[string]any{"title": "Rules", "team": everybody(), "revision": row.Revision}).
		AssertProp("errors.conflict", "Somebody changed this announcement while you were writing. Copy your text, reload the page, and write it again.")
	if one := a.announcement("Rules"); one.Confirmed != 1 {
		t.Errorf("%d confirmed", one.Confirmed)
	}
	a.writes(a.owner, rules, map[string]any{"title": "Rules", "team": everybody(), "confirms": true, "again": true, "revision": row.Revision + 1})
	if one := a.announcement("Rules"); one.Confirmed != 0 {
		t.Errorf("%d confirmed the new text", one.Confirmed)
	}
}

func TestWritingAnAnnouncement(t *testing.T) {
	a := newPortalTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	past, soonest := time.Now().UTC().Add(-time.Hour).Format("2006-01-02T15:04"), time.Now().UTC().AddDate(0, 0, 5).Format("2006-01-02T15:04")
	for name, one := range map[string]struct {
		more map[string]any
		want map[string]string
	}{
		"nothing":     {map[string]any{"title": " ", "html": "<p> </p>"}, map[string]string{"title": "Give it a title.", "html": "Write the announcement.", "whom": "Choose who will read it."}},
		"long":        {map[string]any{"title": strings.Repeat("a", 121), "team": everybody()}, map[string]string{"title": "Write at most 120 characters."}},
		"no role":     {map[string]any{"team": some("roles")}, map[string]string{"whom": "Mark at least one in each list."}},
		"a stranger":  {map[string]any{"team": some("people", "019b0000-0000-7000-8000-000000000000", "x")}, map[string]string{"whom": "Mark at least one in each list."}},
		"the portal":  {map[string]any{"clients": everybody()}, map[string]string{"whom": "Announcements for clients are off in Settings, Client portal."}},
		"past":        {map[string]any{"team": everybody(), "from": past}, map[string]string{"from": "This time has already passed."}},
		"ends before": {map[string]any{"team": everybody(), "from": soonest, "until": time.Now().UTC().Format(time.DateOnly)}, map[string]string{"until": "The end has to come after the start."}},
		"no date":     {map[string]any{"team": everybody(), "until": "2027-02-31"}, map[string]string{"until": "Write a date that exists."}},
	} {
		answer := a.writes(a.owner, "", one.more)
		for field, text := range one.want {
			if got := answer.Prop[map[string]string]("errors")[field]; got != text {
				t.Errorf("%s: %s says %q, want %q", name, field, got, text)
			}
		}
	}
	if all := a.open(a.owner, allAnnouncements).Prop[[]announcements.Row]("all"); len(all) != 0 {
		t.Fatalf("got %+v", all)
	}
	a.showsAnnouncements(true)
	a.writes(a.owner, "", map[string]any{"clients": everybody()}).AssertProp("errors.whom", "Nobody would read this announcement. Check whom you chose.")

	// What nobody should run does not enter, and the custom fields are only for who takes care of it.
	field := a.newField("core.announcement", "Subject", custom.Text, nil)
	id := a.announces("Break", map[string]any{"html": `<p onclick="x()">Hi <script>alert(1)</script><strong>all</strong></p>`, "team": everybody(), "until": "2099-01-05", "custom": map[string]any{field.Input(): []string{"Opening hours"}}})
	one := a.announcement("Break")
	if strings.Contains(one.HTML, "script") || strings.Contains(one.HTML, "onclick") || !strings.Contains(one.HTML, "<strong>all</strong>") || one.Until != "2099-01-05" || one.State != announcements.On {
		t.Errorf("got %+v", one)
	}
	if len(one.Custom) != 1 || one.Custom[0].Name != "Subject" {
		t.Errorf("the fields are %+v", one.Custom)
	}
	a.open(bia, announcementsPath).AssertSee("Break").AssertDontSee("Opening hours")

	a.sendFrom(a.owner, allAnnouncements, http.MethodPost, announcementsPath+"/"+id+"/end", nil).AssertProp("offer.address", announcementsPath+"/"+id+"/end/undo")
	a.assertReads("bia", bia, announcementsPath)
	a.open(a.owner, announcementsPath+"/"+id+"/edit").AssertNotFound()
	a.sendFrom(a.owner, allAnnouncements, http.MethodPost, announcementsPath+"/"+id+"/end/undo", nil)
	a.assertReads("bia", bia, announcementsPath, "Break")
	if got := a.open(a.owner, announcementsPath+"/new?from="+id).Prop[string]("writing.announcement.title"); got != "Break" {
		t.Errorf("the copy starts with %q", got)
	}
	a.sendFrom(a.owner, allAnnouncements, http.MethodDelete, announcementsPath+"/"+id, nil).AssertProp("status", "The announcement was deleted.")
	a.assertReads("bia", bia, announcementsPath)
	var left int
	if err := a.admin().QueryRow(`SELECT COUNT(*) FROM core.custom_values WHERE record_id = $1`, id).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d fields of the deleted one are still there: %v", left, err)
	}
}

// Whoever sees only some clients does not learn of what goes to them, nor writes to them.
func TestWhoSeesSomeClientsAnnouncesOnlyToTheTeam(t *testing.T) {
	a := newPortalTeam(t)
	a.showsAnnouncements(true)
	a.contact(a.newClient(a.owner, "Aurora"), "Marina")
	a.allowMembers("core.parties.read", "core.announcements.manage")
	bia := a.limited("bia", "assigned_accounts")
	id := a.announces("To clients", map[string]any{"clients": everybody()})
	page := a.open(bia, allAnnouncements).AssertInertia("AnnouncementsAll").AssertPropCount("all", 0).AssertProp("choices.toClients", "scope").AssertPropCount("choices.clients", 0)
	page.AssertDontSee("Aurora").AssertDontSee("To clients")
	a.open(bia, announcementsPath+"/"+id+"/edit").AssertNotFound()
	a.sendJSON(bia, http.MethodDelete, announcementsPath+"/"+id, nil).AssertNotFound()
	a.writes(bia, "", map[string]any{"clients": everybody()}).AssertNotFound()
	a.writes(bia, "", map[string]any{"title": "From Bia", "team": everybody()}).AssertProp("status", "The announcement is on.")
}

// Another agency has none of it.
func TestAnnouncementsStayInTheirAgency(t *testing.T) {
	a, b := newPortalTeam(t), newPortalTeam(t)
	id := a.announces("Ours", map[string]any{"team": everybody()})
	b.assertReads("another agency", b.owner, announcementsPath)
	b.open(b.owner, announcementsPath+"/"+id+"/edit").AssertNotFound()
	for _, act := range []string{"/read", "/end", "/remind"} {
		b.sendJSON(b.owner, http.MethodPost, announcementsPath+"/"+id+act, nil).AssertNotFound()
	}
	b.sendJSON(b.owner, http.MethodDelete, announcementsPath+"/"+id, nil).AssertNotFound()
	// Not even whom it has chosen.
	b.writes(b.owner, "", map[string]any{"team": some("roles", a.role("Owner"))}).AssertProp("errors.whom", "Mark at least one in each list.")
}
