package feature_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/tests"
)

const messagesPath = "/app/settings/messages"

type written struct {
	Locale  string `json:"locale"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

func (a *agencyTeam) write(template string, texts ...written) *webtest.Response {
	a.t.Helper()
	fields := url.Values{}
	for i, one := range texts {
		for name, value := range map[string]string{"locale": one.Locale, "subject": one.Subject, "body": one.Body} {
			fields.Set(fmt.Sprintf("texts[%d][%s]", i, name), value)
		}
	}
	path := a.url(messagesPath + "/" + template)

	return a.owner.From(path).Put(path, fields)
}

func (a *agencyTeam) try(template string, text written) *webtest.Response {
	return a.tryAs(a.owner, template, text)
}

func (a *agencyTeam) tryAs(who *laraveltest.Client, template string, text written) *webtest.Response {
	path := a.url(messagesPath + "/" + template)

	return who.From(path).Post(path+"/test", url.Values{"locale": {text.Locale}, "subject": {text.Subject}, "body": {text.Body}})
}

func (a *agencyTeam) turnMail(template, on string) *webtest.Response {
	path := a.url(messagesPath + "/" + template)

	return a.owner.From(path).Put(path+"/enabled", url.Values{"on": {on}})
}

func (a *agencyTeam) mailTemplates() (all map[string]messages.Listed) {
	a.t.Helper()
	all = map[string]messages.Listed{}
	for _, one := range a.open(a.owner, messagesPath).AssertInertia("SettingsMessages").Prop[[]messages.Listed]("templates") {
		all[one.ID] = one
	}

	return all
}

func (a *agencyTeam) run(statement string, args ...any) {
	a.t.Helper()
	if _, err := a.admin().Exec(statement, args...); err != nil {
		a.t.Fatal(err)
	}
}

func (a *agencyTeam) tenant() string { return tenantIn(a.t, tests.Shared(a.t), a.domain) }

// The proof of the delivery: hidden code never enters a template, in any e-mail, language, or part.
func TestATemplateWithHiddenCodeIsRefused(t *testing.T) {
	a := newTeam(t)
	for _, template := range messages.Templates {
		for _, locale := range i18n.Core().Locales() {
			for _, code := range []string{`<script>alert(1)</script>`, `<img src="https://x.test/a.png">`, `&#60;b&#62;`, "java\u200bscript:alert(1)", "{password}"} {
				a.write(template.ID, written{locale, "Olá " + code, "Oi"}).AssertInertia("SettingsMessage").AssertSee("subject." + locale)
				a.write(template.ID, written{locale, "Olá", "Oi " + code}).AssertSee("body." + locale)
			}
		}
	}
	// One that is right does not go in with one that is not.
	a.write("reset", written{"en", "Mine", "Mine"}, written{"pt-BR", "Meu", "<b>Meu</b>"}).AssertSee("body.pt-BR")
	a.write("reset", written{"en", "", "Mine"}).AssertSee("subject.en")
	a.write("reset", written{"xx", "Mine", "Mine"}).AssertNotFound()
	a.write("nothing", written{"en", "Mine", "Mine"}).AssertNotFound()
	a.try("reset", written{"en", "Mine", "<b>Mine</b>"}).AssertSee("body.en")
	a.emails.AssertNotSent[mails.Sample]()
	for id, one := range a.mailTemplates() {
		if len(one.Changed) != 0 {
			t.Errorf("%s changed: %v", id, one.Changed)
		}
	}
}

// The other proof: whatever happens to the template, the link of a new password arrives and works.
func TestTheLinkOfANewPasswordAlwaysArrives(t *testing.T) {
	a := newTeam(t)
	const original = "Choose a new password for Acme"
	arrives := func(why, subject string) string {
		t.Helper()
		askReset(a.client.NewBrowser(), a.domain, "owner@"+a.domain).AssertInertia("ForgotPassword")
		email, token := lastEmail(t, a.emails, "owner@"+a.domain)
		if email.Subject != subject {
			t.Errorf("%s: the subject is %q, want %q", why, email.Subject, subject)
		}
		if !strings.Contains(email.HTML, "#"+token+`"`) || !strings.Contains(email.Text, "60 minutes") {
			t.Errorf("%s: the button or its explanation is missing:\n%s", why, email.HTML)
		}
		openLink(a.client.NewBrowser(), a.domain, resetPath, token).AssertProp("valid", true)

		return email.HTML
	}
	arrives("nobody changed it", original)

	a.write("reset", written{"en", "{agency}: hello, {name}", "First line\nsecond & last\n\nAnother paragraph"}).AssertProp("status", "The template was saved. It applies to the next e-mails.")
	html := arrives("the agency changed it", "Acme: hello, Ana")
	if !strings.Contains(html, "First line<br>second &amp; last</p>") || !strings.Contains(html, ">Another paragraph</p>") {
		t.Errorf("got %s", html)
	}
	assertAudited(t, a.domain, "core.messages.changed")
	b := newTeam(t) // Another agency keeps its own.
	if len(b.mailTemplates()["reset"].Changed) != 0 {
		t.Error("another agency has the text")
	}

	// Nobody turns it off, not even in the database.
	for _, fixed := range []string{"reset", "invitation"} {
		a.turnMail(fixed, "0").AssertNotFound()
		if _, err := a.admin().Exec(`UPDATE core.tenants SET mails_off = ARRAY[$2] WHERE id = $1`, a.tenant(), fixed); err == nil {
			t.Errorf("the database turned off %s", fixed)
		}
	}

	set := func(subject, body string) {
		t.Helper()
		admin := a.admin()
		admin.SetMaxOpenConns(1)
		if _, err := admin.Exec(`UPDATE core.mail_templates SET subject = $2, body = $3 WHERE tenant_id = $1`, a.tenant(), subject, body); err != nil {
			t.Fatal(err)
		}
	}
	for why, broken := range map[string][2]string{
		"a field that does not exist any more": {"{gone}", "Hello"}, "code in the database": {"Hello", "<b>Hello</b>"}, "a broken brace": {"Hello", "{name"}, "only spaces": {" ", "Hello"},
	} {
		set(broken[0], broken[1])
		arrives(why, original)
	}

	// The table itself fails, only for this agency.
	a.run(`CREATE POLICY test_broken ON core.mail_templates AS RESTRICTIVE FOR SELECT TO erp_app USING (CASE WHEN tenant_id = '` + a.tenant() + `' THEN 1 / (CHAR_LENGTH(subject) - CHAR_LENGTH(subject)) = 1 ELSE true END)`)
	defer a.run(`DROP POLICY test_broken ON core.mail_templates`)
	arrives("the database fails", original)
}

func TestTheTemplatesOfTheAgency(t *testing.T) {
	a := newTeam(t)
	for id, one := range a.mailTemplates() {
		if one.On == (id == messages.ClientEnding) || len(one.Changed) != 0 { // The end of a document starts off.
			t.Errorf("%s starts with %+v", id, one)
		}
	}
	a.write("invitation", written{"en", "Come, says {person}", "Come to {agency}"}, written{"pt-BR", "{pessoa} chamou", "Venha para {agência}"}).AssertPropMissing("errors.form")
	page := a.open(a.owner, messagesPath+"/invitation").AssertInertia("SettingsMessage").Prop[messages.Page]("template")
	if !slices.Equal(page.Changed, []string{"en", "pt-BR"}) || page.Versions[1].Own.Subject != "{pessoa} chamou" || page.Versions[1].Original.Subject != "Convite para a equipe {agência}" {
		t.Errorf("got %+v", page)
	}
	a.join("bia", "Administrator")
	if email := a.emails.Sent[mails.Invitation]()[0].Email; email.Subject != "Come, says Ana" || !strings.Contains(email.Text, "Come to Acme") {
		t.Errorf("got %q\n%s", email.Subject, email.Text)
	}

	// Back to the original, one language at a time, or by writing it again.
	path := a.url(messagesPath + "/invitation")
	a.owner.From(path).Delete(path+"/en").AssertProp("status", "The original text is back.")
	if got := a.mailTemplates()["invitation"].Changed; !slices.Equal(got, []string{"pt-BR"}) {
		t.Errorf("got %v", got)
	}
	original := page.Versions[1].Original
	a.write("invitation", written{"pt-BR", original.Subject, original.Body})
	if got := a.mailTemplates()["invitation"].Changed; len(got) != 0 {
		t.Errorf("got %v", got)
	}
	a.owner.From(path).Delete(path + "/xx").AssertNotFound()

	a.turnMail("morning", "0").AssertProp("status", "This e-mail is off. Nobody receives it.")
	a.turnMail("morning", "0")
	if a.mailTemplates()["morning"].On || !a.mailTemplates()["mention"].On {
		t.Error("it turned off another one")
	}
	assertAudited(t, a.domain, "core.messages.turned_off")
	a.turnMail("nothing", "0").AssertNotFound()

	bia := a.limited("caio", "all")
	a.open(bia, messagesPath).AssertForbidden()
	bia.From(path).Put(path, url.Values{}).AssertForbidden()
	bia.From(path).Post(path+"/test", url.Values{}).AssertForbidden()
}

func TestATestGoesOnlyToWhoAsks(t *testing.T) {
	a := newTeam(t)
	// Two people try them, because all of them are more than one person may send in an hour.
	browsers := map[string]*laraveltest.Client{"owner": a.owner, "bia": a.joinAndSignIn("bia", "Owner")}
	count := len(a.emails.Emails())
	for _, template := range messages.Templates {
		for _, locale := range i18n.Core().Locales() {
			who := "owner"
			if locale != "en" {
				who = "bia"
			}
			original := template.Shown(locale, template.Original(locale))
			a.tryAs(browsers[who], template.ID, written{locale, original.Subject, original.Body + "\n\nMine"}).
				AssertProp("status", "The test is on its way to "+who+"@"+a.domain+", with the text that is on the screen.")
			sent := a.emails.Emails()
			email := sent[len(sent)-1]
			if count++; len(sent) != count || !email.HasTo(who+"@"+a.domain) || len(email.To) != 1 {
				t.Fatalf("%s: %d e-mails, the last one to %v", template.ID, len(sent), email.To)
			}
			if all := email.Subject + email.HTML + email.Text; strings.Contains(all, "core.") && strings.Contains(all, "core.m") || strings.ContainsAny(email.Subject+email.Text, "{}") || !strings.Contains(email.Text, "Mine") {
				t.Errorf("%s in %s: %q\n%s", template.ID, locale, email.Subject, email.Text)
			}
		}
	}
	if len(a.mailTemplates()["reset"].Changed) != 0 {
		t.Error("a test saved the text")
	}
	reset := messages.Text{Subject: "A", Body: "B"}
	for range 30 {
		a.try("reset", written{"en", reset.Subject, reset.Body})
	}
	// Thirty in an hour, with those above.
	if got := len(a.emails.Emails()); got != count+30-len(messages.Templates) {
		t.Errorf("got %d e-mails after the limit", got-count)
	}
}

// letters returns the e-mails about notices that leave at a moment, which the server of e-mail answers with answer.
func (a *agencyTeam) letters(now time.Time, answer error) (sent []notices.Letter) {
	a.t.Helper()
	err := notices.Letters(a.t.Context(), a.app(), registry(), now, func(_ context.Context, one notices.Letter) error {
		if strings.HasSuffix(one.Email, a.domain) {
			sent = append(sent, one)

			return answer
		}

		return nil
	})
	if (err != nil) != (answer != nil && len(sent) > 0) {
		a.t.Errorf("got %v", err)
	}

	return sent
}

func (a *agencyTeam) wantsMail(browser *laraveltest.Client, kinds ...string) {
	a.t.Helper()
	fields := url.Values{"repeat": {"1"}, "status": {"1"}, "due": {"1"}, "done": {"1"}, "reply": {"1"}, "comment": {"1"}, "morning": {"1"}, "hour": {"8"}, "days": {"7"}}
	for _, kind := range kinds {
		fields.Set("mail_"+kind, "1")
	}
	browser.From(a.url(preferencesPath)).Put(a.url(preferencesPath), fields).AssertValid()
}

func items(letter notices.Letter) (texts []string) {
	for _, one := range letter.Items {
		texts = append(texts, one.Text)
	}

	return texts
}

func TestTheEmailOfATask(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	me := url.Values{"people": {a.member("bia")}}
	soon, later := time.Now(), time.Now().Add(6*time.Minute)

	// Everyone starts without e-mails.
	a.newTask(a.owner, "Antes", me)
	a.relay()
	if sent := a.letters(later, nil); len(sent) != 0 {
		t.Fatalf("sent %+v", sent)
	}

	a.wantsMail(bia, "assigned")
	one := a.newTask(a.owner, "Texto", url.Values{"people": me["people"], "due": {"2030-02-07"}})
	a.newTask(a.owner, "Arte", me)
	a.relay()
	if sent := a.letters(soon, nil); len(sent) != 0 {
		t.Fatalf("sent before the 5 minutes: %+v", sent)
	}
	// It tries again when the server of e-mail refuses it, and then never more.
	if sent := a.letters(later, errors.New("no")); len(sent) != 1 {
		t.Fatalf("sent %+v", sent)
	}
	if sent := a.letters(later.Add(time.Minute), nil); len(sent) != 0 {
		t.Errorf("tried again too soon: %+v", sent)
	}
	sent := a.letters(later.Add(6*time.Minute), nil)
	if len(sent) != 1 || sent[0].Email != a.email("bia") || sent[0].Summary != "2 new tasks" || sent[0].Path != tasksPath || sent[0].Items[0].Path != one ||
		!slices.Equal(items(sent[0]), []string{"Texto, due on 2030-02-07 · from Ana", "Arte · from Ana"}) {
		t.Errorf("sent %+v", sent)
	}
	if sent := a.letters(later.Add(24*time.Hour), nil); len(sent) != 0 {
		t.Errorf("sent again: %+v", sent)
	}

	// Many from one change have no names in the notice, so the e-mail counts them.
	again := func(titles ...string) {
		t.Helper()
		for _, title := range titles {
			a.newTask(a.owner, title, me)
		}
		a.relay()
	}
	again("Lida")
	a.clear(bia)
	if sent := a.letters(later, nil); len(sent) != 0 {
		t.Errorf("sent what they had read: %+v", sent)
	}

	// Who does not see the task any more does not hear of it, and neither who changed their mind.
	again("Some", "Fica")
	hidden := ""
	for _, row := range a.open(a.owner, tasksPath+"?status=&tab=all&search=Some").Prop[[]taskRow]("list.rows") {
		hidden = tasksPath + "/" + row.ID
	}
	a.owner.From(a.url(tasksPath)).Delete(a.url(hidden)).AssertPropMissing("errors.form")
	if sent := a.letters(later, nil); len(sent) != 1 || !slices.Equal(items(sent[0]), []string{"Fica · from Ana"}) || sent[0].Summary != "1 new task" {
		t.Errorf("sent %+v", sent)
	}
	again("Mudou de ideia")
	a.wantsMail(bia)
	if sent := a.letters(later, nil); len(sent) != 0 {
		t.Errorf("sent %+v", sent)
	}
	a.wantsMail(bia, "assigned")
	if sent := a.letters(later.Add(time.Hour), nil); len(sent) != 0 {
		t.Errorf("sent an old one: %+v", sent)
	}

	// The agency turns it off for everyone.
	a.turnMail("assigned", "0")
	if off := a.open(bia, preferencesPath).Prop[[]string]("mailsOff"); !slices.Contains(off, "assigned") {
		t.Errorf("got %v", off)
	}
	again("Desligado")
	if sent := a.letters(later, nil); len(sent) != 0 {
		t.Errorf("sent %+v", sent)
	}
	a.turnMail("assigned", "1")

	// The words of the agency, and the real e-mail.
	a.write("assigned", written{"en", "{summary}!", "Hi, {name}."})
	again("Com <b>código</b> no nome")
	a.run(`UPDATE core.notifications SET mail_at = NOW() WHERE tenant_id = $1 AND mail_at IS NOT NULL`, a.tenant())
	if err := a.client.Tick(jobs.MailsTick); err != nil {
		t.Fatal(err)
	}
	all := a.emails.Emails()
	email := all[len(all)-1]
	if email.Subject != "1 new task!" || !email.HasTo(a.email("bia")) || email.From.Name != "Acme" || !strings.Contains(email.HTML, ">Com &lt;b&gt;código&lt;/b&gt; no nome · from Ana</a>") ||
		!strings.Contains(email.HTML, "http://"+a.domain) || !strings.Contains(email.Text, "Hi, bia.") || !strings.Contains(email.Text, "turn it off there") {
		t.Errorf("got %q\n%s", email.Subject, email.HTML)
	}
}

func TestTheEmailOfAMention(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	a.wantsMail(bia, "mention")
	task := a.newTask(a.owner, "Texto", url.Values{"people": {a.member("bia")}})
	later := time.Now().Add(6 * time.Minute)
	last := a.wrote(a.owner, ofTask, task, "", call(a.member("bia"))+" o segredo")
	a.relay()
	sent := a.letters(later, nil)
	if len(sent) != 1 || sent[0].Summary != "Ana mentioned you" || sent[0].Path != task+"?comment="+last.ID || !strings.HasPrefix(sent[0].Items[0].Text, "Texto · Ana, at ") {
		t.Fatalf("sent %+v", sent)
	}
	if raw, _ := json.Marshal(sent); strings.Contains(string(raw), "segredo") {
		t.Errorf("the comment is in the e-mail: %s", raw)
	}
	// Two in 5 minutes are one e-mail, and one about a deleted comment does not go.
	a.wrote(a.owner, ofTask, task, "", call(a.member("bia"))+" um")
	a.wrote(a.owner, ofTask, task, "", call(a.member("bia"))+" dois")
	a.relay()
	if sent := a.letters(later, nil); len(sent) != 1 || len(sent[0].Items) != 2 || sent[0].Path != noticesPath {
		t.Errorf("sent %+v", sent)
	}
	gone := a.wrote(a.owner, ofTask, task, "", call(a.member("bia"))+" apagado")
	a.relay()
	a.owner.From(a.url(task)).Delete(a.url(commentsPath + "/" + gone.ID)).AssertPropMissing("errors.form")
	if sent := a.letters(later, nil); len(sent) != 0 {
		t.Errorf("sent %+v", sent)
	}
}

func TestTheEmailOfTheMorning(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	for title, due := range map[string]string{"Atrasada": "2030-02-07", "De hoje": "2030-02-11"} {
		a.newTask(a.owner, title, url.Values{"people": {a.member("bia")}, "due": {due}})
	}
	a.relay()
	a.wantsMail(bia, "morning")
	now := moment("2030-02-11", "08:01")
	a.agenda(now)
	sent := a.letters(now, nil)
	if len(sent) != 1 || sent[0].Summary != "1 task is due today and 1 is late" || !slices.Equal(items(sent[0]), []string{"Atrasada, late since February 7", "De hoje, due today"}) {
		t.Errorf("sent %+v", sent)
	}
	a.agenda(now)
	if sent := a.letters(now.Add(time.Hour), nil); len(sent) != 0 {
		t.Errorf("sent again: %+v", sent)
	}
	a.turnMail("morning", "0")
	a.agenda(moment("2030-02-12", "08:01"))
	if sent := a.letters(moment("2030-02-12", "08:02"), nil); len(sent) != 0 {
		t.Errorf("sent %+v", sent)
	}
}

func TestTheAgencyTurnsOffTheEmailOfReminders(t *testing.T) {
	a := newProjectTeam(t)
	a.remind(a.owner, url.Values{"day": {"2030-02-08"}, "by_mail": {"1"}})
	a.turnMail("reminder", "0")
	a.agenda(moment("2030-02-08", "09:01"))
	sent := 0
	if err := notices.Mails(t.Context(), a.app(), registry(), moment("2030-02-08", "09:02"), func(context.Context, notices.Mail) error {
		sent++

		return nil
	}); err != nil || sent != 0 {
		t.Errorf("sent %d, %v", sent, err)
	}
	a.assertNotices(a.owner, "reminder") // The bell still tells.
}
