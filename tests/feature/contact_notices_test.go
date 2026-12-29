package feature_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/heard"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
)

const (
	portalNotices = heard.NoticesPath
	mailsPath     = heard.MailsPath
)

func (a *agencyTeam) heard() *heard.Store {
	return &heard.Store{DB: a.app(), Reg: registry(), Door: portal.Door{Mode: portal.Open, Mails: true}}
}

// toClients returns the e-mails to the contacts that leave at a moment, which the server of e-mail answers with answer.
func (a *agencyTeam) toClients(now time.Time, answer error) (sent []heard.Letter) {
	a.t.Helper()
	err := a.heard().Work(a.t.Context(), now, func(_ context.Context, one heard.Letter) error {
		if one.Tenant != a.tenant() {
			return nil
		}
		sent = append(sent, one)

		return answer
	})
	if (err != nil) != (answer != nil && len(sent) > 0) {
		a.t.Errorf("got %v", err)
	}

	return sent
}

// soon is after the wait of an e-mail.
func soon() time.Time { return time.Now().Add(portal.LetterWait + time.Minute) }

func (a *agencyTeam) assertNoMail(what string) {
	a.t.Helper()
	if sent := a.toClients(soon(), nil); len(sent) > 0 {
		a.t.Errorf("%s, and an e-mail went to %s: %+v", what, sent[0].Email, sent[0].Items)
	}
}

// told is what the bell of a contact says, the newest first.
func (a *agencyTeam) told(browser *laraveltest.Client) (said []string) {
	a.t.Helper()
	for _, one := range a.open(browser, portalNotices).AssertInertia("PortalNotices").Prop[[]heard.Row]("notices") {
		said = append(said, one.Says+" "+one.Title)
	}

	return said
}

func (a *agencyTeam) assertTold(browser *laraveltest.Client, want ...string) {
	a.t.Helper()
	if got := a.told(browser); !slices.Equal(got, want) {
		a.t.Errorf("the bell says %q, want %q", got, want)
	}
}

func (a *agencyTeam) mailOf(contact string, kind portal.Kind, on bool) *webtest.Response {
	a.t.Helper()

	return a.sendJSON(a.owner, http.MethodPut, contact+"/mails", map[string]any{"kind": string(kind), "on": on})
}

func (a *agencyTeam) receives(client, contact string) portal.Receives {
	a.t.Helper()

	return a.open(a.owner, client+"/contacts").Prop[map[string]portal.Receives]("portal.receiving")[idsOf([]string{contact})[0]]
}

func stateOf(choices []portal.Choice, kind portal.Kind) portal.MailState {
	for _, one := range choices {
		if one.Kind == kind {
			return one.State
		}
	}

	return ""
}

// The proof of the delivery: whoever loses the access, in any way, stops receiving at once, also what was about to go.
func TestWhoLosesTheAccessStopsReceivingAtOnce(t *testing.T) {
	a := newClientReview(t)
	client := a.newClient(a.owner, "Aurora")
	_, marina := a.answersIn(client, "Marina")
	rafael := a.contactOf(client, "Rafael", "rafael@client-"+a.domain)
	a.approver(rafael, true)
	a.allowsLinks(client, true)
	other := a.newClient(a.owner, "Boreal")

	for name, one := range map[string]struct {
		lose, back func(piece string)
		left       []string
	}{
		"suspended": {
			func(string) { a.sendJSON(a.owner, http.MethodPost, marina+"/portal/suspension", nil) },
			func(string) { a.remove(a.owner, marina+"/portal/suspension") }, []string{"rafael"},
		},
		"no longer approves": {
			func(string) { a.approver(marina, false) }, func(string) { a.approver(marina, true) }, []string{"rafael"},
		},
		"the links are off": {
			func(string) { a.allowsLinks(client, false) }, func(string) { a.allowsLinks(client, true) }, []string{"marina"},
		},
		"the client is archived": {
			func(string) { a.post(a.owner, client+"/archive", nil) }, func(string) { a.remove(a.owner, client+"/archive") }, nil,
		},
		"the area is closed": {
			func(string) {
				a.sendJSON(a.owner, http.MethodPut, portalSettings+"/areas/approvals", map[string]any{"on": false})
			},
			func(string) {
				a.sendJSON(a.owner, http.MethodPut, portalSettings+"/areas/approvals", map[string]any{"on": true})
			}, nil,
		},
		"taken back": {
			func(piece string) { a.sendFrom(a.owner, piece, http.MethodDelete, piece+"/client", nil) }, func(string) {}, nil,
		},
		"the piece is of another client": {
			func(piece string) {
				a.sendFrom(a.owner, piece, http.MethodDelete, piece+"/client", nil)
				a.sendJSON(a.owner, http.MethodPut, piece, map[string]any{"client": idIn(other)})
			}, func(string) {}, nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			piece := a.ready(client, "Post")
			a.sendsOut(piece, 1, nil, marina, rafael).AssertPropMissing("errors.form")
			one.lose(piece)
			got := []string{}
			for _, letter := range a.toClients(soon(), nil) {
				who, _, _ := strings.Cut(letter.Email, "@")
				got = append(got, who)
			}
			slices.Sort(got)
			if !slices.Equal(got, append([]string{}, one.left...)) {
				t.Errorf("an e-mail went to %q, want %q", got, one.left)
			}
			one.back(piece)
			a.assertNoMail("the access came back") // What did not go does not go later.
		})
	}
}

// Somebody suspended who may approve does not get a link in place of the account.
func TestASuspendedContactGetsNoLink(t *testing.T) {
	a := newClientReview(t)
	client := a.newClient(a.owner, "Aurora")
	marina, contact := a.answersIn(client, "Marina")
	a.allowsLinks(client, true)
	piece := a.ready(client, "Post")
	a.sendJSON(a.owner, http.MethodPost, contact+"/portal/suspension", nil)
	if approvers := a.review(a.owner, piece).Client.Approvers; len(approvers) != 1 || approvers[0].Way != "" || approvers[0].Why != "suspended" {
		t.Errorf("got %+v", approvers)
	}
	a.assertRefused("to", a.sendsOut(piece, 1, nil, contact))
	if one := a.receives(client, contact); !one.Suspended || len(one.Choices) != 0 {
		t.Errorf("got %+v", one)
	}
	a.remove(a.owner, contact+"/portal/suspension")
	a.signInPortal(marina, "marina@client-"+a.domain, newPassword)
	a.sendsOut(piece, 1, nil, contact).AssertPropMissing("errors.to")
	a.sendJSON(a.owner, http.MethodPost, contact+"/portal/suspension", nil)
	if one := a.review(a.owner, piece).Client.Missing[0]; one.Heard != "suspended" || one.Link {
		t.Errorf("got %+v", one)
	}
}

func TestAContactHearsOfAPiece(t *testing.T) {
	a := newClientReview(t)
	client := a.newClient(a.owner, "Aurora")
	marina, contact := a.answersIn(client, "Marina")
	theirs := a.newClient(a.owner, "Boreal")
	julia, _ := a.answersIn(theirs, "Julia")
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/welcome", map[string]any{"message": "", "email": "hello@acme.test", "phone": ""})
	first, second := a.ready(client, "Post"), a.ready(client, "Reel")
	a.assertTold(marina)

	a.sendsOut(first, 1, map[string]any{"due": "2099-01-05"}, contact).AssertProp("status", "Version 1 sent to Marina. The e-mail goes in 5 minutes, with everything that you send until then.").
		AssertProp("review.client.missing.0.heard", "soon").AssertProp("review.client.reminds", false)
	a.sendsOut(second, 1, nil, contact)
	a.assertTold(marina, "sent Reel", "sent Post")
	a.open(marina, portalPath).AssertProp("unread", float64(2))
	a.assertTold(julia)
	a.open(julia, portalPath).AssertProp("unread", float64(0))
	// A preview shows what the client sees, and not what is of the person.
	viewer := a.previews(a.owner, client, idsOf([]string{contact})[0])
	a.open(viewer, portalPath).AssertProp("unread", float64(0))
	a.open(viewer, portalNotices).AssertNotFound()

	// Nothing goes before its time, and then both go in one.
	if early := a.toClients(time.Now(), nil); len(early) != 0 {
		t.Errorf("%d e-mails went at once", len(early))
	}
	sent := a.toClients(soon(), nil)
	if len(sent) != 1 || sent[0].Email != "marina@client-"+a.domain || sent[0].Summary != "2 pieces are waiting for your approval" || sent[0].ReplyTo != "hello@acme.test" || sent[0].ByLink || sent[0].Path != portalNotices || sent[0].Choose != portalPath+"/account" {
		t.Fatalf("got %+v", sent)
	}
	if items := sent[0].Items; len(items) != 2 || items[0].Text != "Post · answer by 2099-01-05" || items[0].Path != inPieces(first) || items[1].Text != "Reel" {
		t.Errorf("got %+v", items)
	}
	a.assertNoMail("it went already")
	a.open(a.owner, first).AssertProp("review.client.missing.0.heard", "sent").AssertProp("review.client.reminds", true)

	// The page of the piece reads its notice, and one that waits does not go by e-mail any more.
	a.sheet(marina, inPieces(first))
	a.open(marina, portalPath).AssertProp("unread", float64(1))
	third := a.ready(client, "Story")
	a.sendsOut(third, 1, nil, contact)
	a.sheet(marina, inPieces(third))
	a.assertNoMail("the person has seen it")

	// The bell goes there, says when it is answered, and forgets what the team took back.
	row := a.open(marina, portalNotices).Prop[[]heard.Row]("notices")[1]
	if at := a.inPortal(marina, http.MethodPost, portalNotices+"/"+row.ID+"/open", nil); at.Prop[map[string]any]("sheet") == nil {
		t.Error("the notice opened something else")
	}
	a.inPortal(julia, http.MethodPost, portalNotices+"/"+row.ID+"/open", nil).AssertNotFound()
	a.replies(marina, inPieces(first), "approve", nil)
	a.assertTold(marina, "sent Story", "sent Reel", "answered Post")
	a.sendFrom(a.owner, second, http.MethodDelete, second+"/client", nil)
	a.assertTold(marina, "sent Story", "answered Post")
	a.inPortal(marina, http.MethodPost, portalNotices+"/read", nil)
	a.open(marina, portalPath).AssertProp("unread", float64(0))
}

func TestTheEMailWithoutAnAccountHasTheLink(t *testing.T) {
	a := newClientReview(t)
	client := a.newClient(a.owner, "Aurora")
	email := "rafael@client-" + a.domain
	contact := a.contactOf(client, "Rafael", email)
	a.approver(contact, true)
	a.allowsLinks(client, true)
	piece := a.ready(client, "Post")
	a.sendsOut(piece, 1, nil, contact)
	sent := a.toClients(soon(), nil)
	if len(sent) != 1 || !sent[0].ByLink || sent[0].Email != email || !strings.HasPrefix(sent[0].Path, guestPath+"#") || !strings.HasPrefix(sent[0].Choose, mailsPath+"#") {
		t.Fatalf("got %+v", sent)
	}
	_, token, _ := strings.Cut(sent[0].Path, "#")
	browser := a.comesByLink(token, email) // The link of the e-mail still needs the code.
	a.replies(browser, guestPath+"/approvals/"+idIn(piece), "approve", nil).AssertProp("sheet.answers.0.via", "link")

	// The end of the e-mail opens only the choice, and opening it changes nothing.
	_, stop, _ := strings.Cut(sent[0].Choose, "#")
	stranger := a.client.NewBrowser()
	a.open(stranger, mailsPath).AssertInertia("GuestMails").AssertProp("mails", nil)
	openLink(stranger, a.domain, mailsPath, "wrong").AssertProp("mails", nil)
	page := openLink(stranger, a.domain, mailsPath, stop).AssertInertia("GuestMails").AssertProp("hint", "r•••••@client-"+a.domain).AssertPropCount("mails", 2).
		AssertDontSee("Rafael").AssertDontSee("Aurora").AssertDontSee(email)
	if stateOf(page.Prop[[]portal.Choice]("mails"), portal.Pieces) != portal.MailOn {
		t.Error("opening the link changed something")
	}
	a.open(stranger, guestPath+"/approvals/"+idIn(piece)).AssertInertia("GuestLink")
	put := func(kind string, on bool) *webtest.Response {
		return a.sendFrom(stranger, mailsPath, http.MethodPut, mailsPath, map[string]any{"kind": kind, "on": on})
	}
	put("", false).AssertProp("status", "You do not get these e-mails any more.")
	if one := a.receives(client, contact); stateOf(one.Choices, portal.Pieces) != portal.MailRefused || stateOf(one.Choices, portal.Reminder) != portal.MailRefused {
		t.Errorf("got %+v", one)
	}
	a.assertRefused("form", a.mailOf(contact, portal.Pieces, true))
	second := a.ready(client, "Reel")
	a.sendsOut(second, 1, nil, contact).AssertProp("status", "Version 1 sent to Rafael.").AssertProp("review.client.missing.0.heard", "unwanted").AssertProp("review.client.missing.0.link", true)
	a.assertNoMail("they refused it")
	put("pieces", true).AssertProp("status", "You get this e-mail from now on.")
	third := a.ready(client, "Story")
	a.sendsOut(third, 1, nil, contact)
	if again := a.toClients(soon(), nil); len(again) != 1 || len(again[0].Items) != 1 {
		t.Errorf("they want it again, and got %+v", again)
	}
	// Of another agency, the link is worth nothing.
	b := newClientReview(t)
	openLink(b.client.NewBrowser(), b.domain, mailsPath, stop).AssertProp("mails", nil)
}

func TestWhatEachContactReceives(t *testing.T) {
	a := newClientReview(t)
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/areas/projects", map[string]any{"on": true})
	client := a.newClient(a.owner, "Aurora")
	marina, contact := a.answersIn(client, "Marina")
	nobody := a.contactOf(client, "Julia", "julia@client-"+a.domain)
	if one := a.receives(client, nobody); one.Account || len(one.Choices) != 0 {
		t.Errorf("who neither enters nor approves receives %+v", one)
	}
	mine := a.receives(client, contact)
	want := map[portal.Kind]portal.MailState{portal.Pieces: "on", portal.Reminder: "on", portal.Talk: "on", portal.News: "off"}
	for kind, state := range want {
		if got := stateOf(mine.Choices, kind); got != state {
			t.Errorf("%s starts %q, want %q", kind, got, state)
		}
	}
	a.mailOf(contact, portal.Pieces, false).AssertProp("status", "The choice was saved.")
	a.mailOf(contact, "salaries", true).AssertNotFound()
	choose := func(kind string, on bool) *webtest.Response {
		return a.inPortal(marina, http.MethodPut, portalPath+"/account/mails", map[string]any{"kind": kind, "on": on})
	}
	choose("pieces", true).AssertProp("status", "You get this e-mail from now on.")
	choose("talk", false).AssertProp("status", "Done. This e-mail does not come any more.")
	choose("salaries", true).AssertNotFound()
	a.open(a.owner, client+"/history").AssertSee("portal_mails")
	a.assertRefused("form", a.mailOf(contact, portal.Talk, true))
	a.assertRefused("form", a.mailOf(contact, portal.Talk, false)) // Or it would become a choice of the agency, which it may take back.
	a.sendJSON(a.limited("bia", "all"), http.MethodPut, contact+"/mails", map[string]any{"kind": "news", "on": true})
	if stateOf(a.receives(client, contact).Choices, portal.News) != portal.MailOff {
		t.Error("whoever may not invite contacts chose for one")
	}

	// The agency turns one off for everybody, and the bell goes on.
	a.sendJSON(a.owner, http.MethodPut, "/app/settings/messages/client_pieces/enabled", map[string]any{"on": false, "list": true}).
		AssertProp("status", "No client gets this e-mail any more. The notices in the portal go on.")
	piece := a.ready(client, "Post")
	a.sendsOut(piece, 1, nil, contact).AssertProp("review.client.missing.0.heard", "off")
	a.assertNoMail("the agency turned it off")
	a.assertTold(marina, "sent Post")
}

func TestTheReminderGoesOnce(t *testing.T) {
	a := newClientReview(t)
	zone, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	a.put(a.owner, "/app/settings/agency", url.Values{
		"name": {"Acme"}, "country": {"BR"}, "timeZone": {zone.String()}, "locale": {"en"}, "currency": {"BRL"}, "workDays[]": {"1", "2", "3", "4", "5"}, "longDay": {"12"},
	}).AssertProp("agency.timeZone", zone.String())
	client := a.newClient(a.owner, "Aurora")
	marina, contact := a.answersIn(client, "Marina")
	_, other := a.answersIn(client, "Rafael")
	today := time.Now().In(zone)
	at := func(days, hour int) time.Time {
		return time.Date(today.Year(), today.Month(), today.Day()+days, hour, 1, 0, 0, zone)
	}
	due := map[string]any{"due": at(3, 0).Format(time.DateOnly), "all": true}
	piece, answered, back := a.ready(client, "Post"), a.ready(client, "Reel"), a.ready(client, "Story")
	for _, one := range []string{piece, answered, back} {
		a.sendsOut(one, 1, due, contact, other).AssertPropMissing("errors.form")
	}
	a.replies(marina, inPieces(answered), "approve", nil)
	a.sendFrom(a.owner, back, http.MethodDelete, back+"/client", nil)
	a.toClients(soon(), nil)

	for _, early := range []time.Time{at(1, 12), at(2, 8)} {
		if sent := a.toClients(early, nil); len(sent) != 0 {
			t.Errorf("at %s went %+v", early, sent)
		}
	}
	sent := a.toClients(at(2, 9), nil)
	if len(sent) != 2 {
		t.Fatalf("got %+v", sent)
	}
	for _, one := range sent {
		want := 1 // Marina answered about the second one.
		if strings.HasPrefix(one.Email, "rafael") {
			want = 2
		}
		if len(one.Items) != want || one.Template != "client_reminder" || !strings.HasPrefix(one.Summary, "Tomorrow is the last day to answer") {
			t.Errorf("%s got %+v", one.Email, one)
		}
	}
	for _, later := range []time.Time{at(2, 10), at(2, 18), at(3, 9), at(4, 9)} {
		if again := a.toClients(later, nil); len(again) != 0 {
			t.Errorf("another one went at %s", later)
		}
	}
	a.assertTold(marina, "waits Post", "answered Reel", "sent Post")
}

func TestRemindingNowAndTryingAgain(t *testing.T) {
	a := newClientReview(t)
	client := a.newClient(a.owner, "Aurora")
	marina, contact := a.answersIn(client, "Marina")
	piece := a.ready(client, "Post")
	a.sendsOut(piece, 1, nil, contact)
	remind := func(browser *laraveltest.Client) *webtest.Response {
		return a.sendFrom(browser, piece, http.MethodPost, piece+"/client/reminder", nil)
	}
	a.assertRefused("form", remind(a.owner)) // The first e-mail has not gone.

	// A server that is away is asked again, later each time, and at the end the page says so.
	now, away := soon(), errors.New("the server is away")
	if sent := a.toClients(now, away); len(sent) != 1 {
		t.Fatalf("got %+v", sent)
	}
	a.open(a.owner, piece).AssertProp("review.client.missing.0.heard", "late")
	tries := 1
	for range 20 {
		now = now.Add(time.Hour)
		tries += len(a.toClients(now, away))
	}
	a.open(a.owner, piece).AssertProp("review.client.missing.0.heard", "failed")
	if tries != 5 {
		t.Errorf("it was tried %d times", tries)
	}
	again := func() *webtest.Response {
		return a.sendFrom(a.owner, piece, http.MethodPost, piece+"/client/mails/"+idsOf([]string{contact})[0], nil)
	}
	again().AssertProp("status", "The e-mail will go again. If it fails once more, check the address in the record.").AssertProp("review.client.missing.0.heard", "soon")
	a.toClients(time.Now().Add(time.Second), refusedForGood{})
	a.open(a.owner, piece).AssertProp("review.client.missing.0.heard", "refused")
	again()
	if sent := a.toClients(time.Now().Add(time.Second), nil); len(sent) != 1 {
		t.Errorf("got %+v", sent)
	}
	again().AssertNotFound()

	bia := a.limited("bia", "all")
	remind(bia).AssertNotFound()
	remind(a.owner).AssertProp("status", "Reminder sent to Marina.").AssertProp("review.client.reminds", false)
	a.assertRefused("form", remind(a.owner))
	if sent := a.toClients(time.Now().Add(time.Second), nil); len(sent) != 1 || sent[0].Summary != "A piece is still waiting for your answer" {
		t.Errorf("got %+v", sent)
	}
	a.assertTold(marina, "waits Post", "sent Post")
	a.replies(marina, inPieces(piece), "approve", nil)
	a.assertTold(marina, "answered Post")
	a.assertRefused("conflict", remind(a.owner))
}

// refusedForGood is the answer about an address that does not exist.
type refusedForGood struct{}

func (refusedForGood) Error() string   { return "550 no such user" }
func (refusedForGood) Permanent() bool { return true }

// Only who wrote hears of an answer, and no e-mail has what somebody wrote.
func TestTheNewsOfTheWork(t *testing.T) {
	a := newWorkTeam(t)
	client := a.newClient(a.owner, "Aurora")
	marina, contact := a.works(client, "Marina")
	project := a.newProject(a.owner, "Summer", url.Values{"client": {idIn(client)}})
	task := a.newTask(a.owner, "Photos", url.Values{"relation": {"project:" + idIn(project)}})
	internal := a.newTask(a.owner, "Internal", url.Values{"relation": {"project:" + idIn(project)}})
	a.assertTold(marina)
	a.shows(project, task)
	a.assertTold(marina, "shown Photos", "shown Summer")
	a.assertNoMail("the news start off")

	a.mailOf(contact, portal.News, true)
	a.tells(a.owner, task, "The secret price is 100")
	a.assertTold(marina, "wrote Photos", "shown Photos", "shown Summer")
	a.put(a.owner, task+"/status", url.Values{"status": {"done"}})
	a.put(a.owner, internal+"/status", url.Values{"status": {"done"}})
	sent := a.toClients(soon(), nil)
	if len(sent) != 1 || sent[0].Template != "client_news" {
		t.Fatalf("got %+v", sent)
	}
	texts := []string{}
	for _, item := range sent[0].Items {
		texts = append(texts, item.Text)
		if strings.Contains(item.Text, "secret") || strings.Contains(item.Text, "Internal") {
			t.Errorf("the e-mail says %q", item.Text)
		}
	}
	if !slices.Contains(texts, "Photos · the agency wrote") || !slices.Contains(texts, "Photos · delivered") {
		t.Errorf("got %q", texts)
	}

	// What becomes internal again leaves the bell, and the e-mail that waits.
	a.tells(a.owner, task, "One more")
	a.turns(a.owner, task, false)
	a.assertNoMail("the task is internal")
	a.assertTold(marina, "shown Summer")
	if n := countRows(t, a.domain, `SELECT COUNT(*) FROM core.contact_notices WHERE record_id = '`+idIn(internal)+`'`); n != 0 {
		t.Errorf("an internal task left %d notices", n)
	}
}

func TestOldNoticesGoAway(t *testing.T) {
	a := newWorkTeam(t)
	client := a.newClient(a.owner, "Aurora")
	marina, _ := a.works(client, "Marina")
	project := a.newProject(a.owner, "Summer", url.Values{"client": {idIn(client)}})
	a.shows(project)
	a.assertTold(marina, "shown Summer")
	if err := a.heard().Tidy(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	a.assertTold(marina, "shown Summer")
	if n := countRows(t, a.domain, `SELECT COUNT(*) FROM core.contact_notices WHERE happened_at > NOW() - INTERVAL '90 days'`); n != 1 {
		t.Errorf("got %d", n)
	}
}
