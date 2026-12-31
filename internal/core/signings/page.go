package signings

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Page is the signing of a record, for who may read its text.
type Page struct {
	State string `json:"state"`
	// Steps are those that the person may take, and Seen what they send with them.
	Steps []string `json:"steps"`
	Seen  int      `json:"seen"`
	Stamp string   `json:"stamp,omitempty"`
	// People are who will sign a text that nobody closed yet, and Missing what stops it.
	People  []Person `json:"people"`
	Missing *Missing `json:"missing,omitempty"`
	// Unsaid are the keys of what a Country Pack does not find in that text. It only warns.
	Unsaid []string `json:"unsaid,omitempty"`
	Now    *Version `json:"now"`
	// Past are all versions, for a kind of record without a tab that has them: see [Store.VersionsOf].
	Past   []Version    `json:"past,omitempty"`
	Places []sdk.Option `json:"places"`
	Today  string       `json:"today"`
	// Keep is for how many years after the end the agency keeps a signed record, or zero for always.
	Keep  int          `json:"keep"`
	Files []SignedFile `json:"files"`
	// Links is how the version is on its way by links, or nil while nobody sent it.
	Links *Links `json:"links,omitempty"`
	// Send is what it takes to send it, for who may.
	Send *Send `json:"send,omitempty"`
	// Document is the key of the name of the document of a person, for the proof of a signature.
	Document string `json:"document,omitempty"`
	// Tray says how the browser sends a PDF, for who may keep one.
	Tray *Tray `json:"tray,omitempty"`
}

// Links are those of the version of now.
type Links struct {
	At    string `json:"at"`
	Until string `json:"until"`
	Order string `json:"order"`
	Code  bool   `json:"code"`
	// Open says that the links still work: nobody took them back, and the last day is not over.
	Open bool `json:"open"`
	Late bool `json:"late,omitzero"`
	// Visits and Opens say what the agency chose to know.
	Visits bool `json:"visits"`
	Opens  bool `json:"opens"`
	// Ask is a change that somebody asked for, and that waits for an answer.
	Ask *Happened `json:"ask,omitempty"`
	// AskOf is the place of that person.
	AskOf int `json:"askOf"`
}

// Send is what the form that sends a version starts with. Emails has one for each person of the version.
type Send struct {
	Emails []string `json:"emails"`
	// Here says who signs in the system itself, with their own account.
	Here  []bool `json:"here"`
	Until string `json:"until"`
	Last  string `json:"last"`
	Code  bool   `json:"code"`
	Max   int    `json:"max"`
	// Mail is the e-mail with the link. {until} is in the place of the day, which the person has not chosen yet.
	Mail Preview `json:"mail"`
}

// Preview is how an e-mail reads.
type Preview struct {
	Subject  string `json:"subject"`
	Body     string `json:"body"`
	Action   string `json:"action"`
	Footnote string `json:"footnote"`
}

// Track is what is known of somebody who signs by a link.
type Track struct {
	Email string `json:"email"`
	Mails []Mail `json:"mails"`
	Count int    `json:"count"`
	// Seconds is for how long the page was on their screen, and Percent how far down the text they are now.
	Seconds int    `json:"seconds"`
	Percent int    `json:"percent"`
	First   string `json:"first,omitempty"`
	Last    string `json:"last,omitempty"`
	Now     bool   `json:"now,omitzero"`
	// Quiet says that some days went by and nobody opened the link.
	Quiet bool `json:"quiet,omitzero"`
}

// Mail is an e-mail to who signs. The state sent only says that the server took it: nobody knows whether it arrived.
type Mail struct {
	Kind  string `json:"kind"`
	State string `json:"state"`
	At    string `json:"at"`
	// Seen is when its image loaded, which is only a sign.
	Seen string `json:"seen,omitempty"`
}

// Person is somebody who signs. On is empty until they do.
type Person struct {
	Side string `json:"side"`
	Name string `json:"name"`
	Job  string `json:"job,omitempty"`
	For  string `json:"for,omitempty"`
	On   string `json:"on,omitempty"`
	// Place is the key of its name, and Event the ID of the signature.
	Place string `json:"place,omitempty"`
	Event string `json:"event,omitempty"`
	// Voided are the signatures of the person that were a mistake.
	Voided  []Happened `json:"voided,omitempty"`
	Refused bool       `json:"refused,omitzero"`
	// Proof is how the system knows the signature, when it happened here.
	Proof *papers.Proof `json:"proof,omitempty"`
	// Track is of who signs by a link. Turn says that it is their time, and Mine that it is the person who looks.
	Track *Track `json:"track,omitempty"`
	Turn  bool   `json:"turn,omitzero"`
	Here  bool   `json:"here,omitzero"`
	Mine  bool   `json:"mine,omitzero"`
}

// Happened is a line of what happened to a version.
type Happened struct {
	Kind string `json:"kind"`
	// Name is the person that it is about, and By who said so.
	Name string `json:"name,omitempty"`
	By   string `json:"by,omitempty"`
	// Link says that the person did it by their own link, or signed in.
	Link  bool   `json:"link,omitzero"`
	At    string `json:"at"`
	On    string `json:"on,omitempty"`
	Place string `json:"place,omitempty"`
	Why   string `json:"why,omitempty"`
}

// Version is a text that somebody closed.
type Version struct {
	Number  int        `json:"number"`
	Sum     string     `json:"sum,omitempty"`
	Until   string     `json:"until,omitempty"`
	Late    bool       `json:"late,omitzero"`
	By      string     `json:"by,omitempty"`
	At      string     `json:"at"`
	MadeOn  string     `json:"madeOn"`
	Count   int        `json:"count"`
	People  []Person   `json:"people"`
	Refusal *Happened  `json:"refusal,omitempty"`
	Log     []Happened `json:"log"`
	// Copy says that there is a file with the page of the signatures.
	Copy bool `json:"copy,omitzero"`
	// Current says that the record has this version, and that nobody took it back.
	Current bool `json:"current,omitzero"`
}

// SignedFile is a PDF with the signatures.
type SignedFile struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	By    string `json:"by"`
	At    string `json:"at"`
	State string `json:"state"`
}

// Tray says how the browser sends a file: see [files.Tray].
type Tray struct {
	Key     string   `json:"key"`
	ID      string   `json:"id"`
	Limit   int64    `json:"limit"`
	Accepts []string `json:"accepts"`
	Stored  bool     `json:"stored"`
	Scanned bool     `json:"scanned"`
}

// PageOf returns the signing of a record that the person sees: the page of the record has asked the module.
func (s *Store) PageOf(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string) (*Page, error) {
	raw, _, who := modules.Inside(tx)
	page := &Page{Steps: []string{}, People: []Person{}, Places: []sdk.Option{}, Files: []SignedFile{}}
	of := ofRecord(tx, res, id)
	all, err := of.Signings(ctx, raw)
	if err != nil {
		return nil, err
	}
	if page.Today, err = tx.Today(ctx); err != nil {
		return nil, err
	}
	shown, err := versionsOf(ctx, tx, all)
	if err != nil {
		return nil, err
	}
	now := current(all)
	page.State, page.Seen = stateOf(now), seen(now)
	if now != nil {
		page.Now = &shown[0]
		page.Now.Late = page.State == sdk.SignWaiting && now.Until != "" && now.Until < page.Today
	}
	if res.Paper.Signing.History == "" {
		page.Past = shown
	}
	look, err := papers.LookOf(ctx, raw, who.Principal.TenantID)
	if err != nil {
		return nil, err
	}
	page.Keep = look.Keep
	if tx.Can(res.Write) && !who.Principal.IsPreview {
		steps, err := res.Paper.Signing.Steps(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		page.Steps, page.Places = append(page.Steps, steps...), tx.SignPlaces()
	}
	// Only what the team told may be a mistake of the team.
	if page.Now != nil && !slices.ContainsFunc(page.Now.People, func(one Person) bool { return one.On != "" && one.Proof == nil }) {
		page.Steps = slices.DeleteFunc(page.Steps, func(step string) bool { return step == sdk.SignVoid })
	}
	if err := s.withLinks(ctx, tx, res, id, page, now); err != nil {
		return nil, err
	}
	if err := page.withCopies(ctx, tx, all); err != nil {
		return nil, err
	}
	if err := page.withFiles(ctx, tx, of, s.Files); err != nil || !slices.Contains(page.Steps, sdk.SignPrepare) {
		return page, err
	}

	return page, page.before(ctx, tx, res, id)
}

// VersionsOf returns every version of a record that the person sees, the newest first, with what happened to each one.
func (s *Store) VersionsOf(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string) ([]Version, error) {
	raw, _ := modules.Core(tx)
	all, err := ofRecord(tx, res, id).Signings(ctx, raw)
	if err != nil {
		return nil, err
	}

	return versionsOf(ctx, tx, all)
}

func versionsOf(ctx context.Context, tx sdk.Tx, all []papers.Signing) ([]Version, error) {
	raw, who := modules.Core(tx)
	authors := []string{}
	for _, one := range all {
		authors = append(authors, one.Author)
		for _, event := range one.Events {
			authors = append(authors, event.Author)
		}
	}
	names := map[string]string{}
	if err := rls.AsSystem(ctx, raw, func() (err error) {
		names, err = notices.NamesOf(ctx, raw, who.Principal.TenantID, slices.DeleteFunc(authors, func(id string) bool { return id == "" }))

		return err
	}); err != nil {
		return nil, err
	}
	shown := make([]Version, 0, len(all))
	for _, one := range slices.Backward(all) {
		shown = append(shown, present(tx, &one, names))
	}

	return shown, nil
}

// before has who will sign a text that nobody closed.
func (page *Page) before(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string) error {
	people, err := modules.PeopleOf(ctx, tx, res, id)
	if err != nil {
		return err
	}
	for _, one := range people {
		page.People = append(page.People, Person{Side: one.Side, Name: one.Name, Job: one.Job, For: one.For})
	}
	text, err := modules.PaperOf(ctx, tx, res, id)
	if err != nil {
		return err
	}
	lacks := missing(text, people)
	if !lacks.Text {
		page.Unsaid = modules.Unsaid(tx, text.Body)
	}
	page.Missing = &lacks
	page.Stamp, err = stamp(text, people)

	return err
}

func (page *Page) withFiles(ctx context.Context, tx sdk.Tx, of papers.Of, store *files.Store) error {
	raw, who := modules.Core(tx)

	return rls.AsSystem(ctx, raw, func() error {
		ids, err := of.SignedFiles(ctx, raw)
		if err != nil {
			return err
		}
		found, err := store.Look(ctx, raw, who, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if one, ok := found[id]; ok {
				page.Files = append(page.Files, SignedFile{ID: id, Name: one.Name, By: one.By, At: one.At, State: one.State})
			}
		}
		if len(page.Steps) == 0 {
			return nil
		}
		limit, _, err := store.Limits(ctx, raw, who)
		page.Tray = &Tray{Key: files.Tray, ID: who.Principal.MembershipID, Limit: limit, Accepts: []string{"pdf"}, Stored: store.Disk.Files != nil, Scanned: store.Disk.Antivirus != nil}

		return err
	})
}

func present(tx sdk.Tx, s *papers.Signing, names map[string]string) Version {
	at := func(when time.Time) string { return when.UTC().Format(time.RFC3339) }
	v := Version{Number: s.Version, At: at(s.At), MadeOn: s.MadeOn, Count: s.Count(), People: []Person{}, Log: []Happened{}, Sum: s.Sum, Until: s.Until, By: names[s.Author], Current: !s.Reopened}
	voided := map[string]papers.Event{}
	for _, event := range s.Events {
		if event.Voids != "" {
			voided[event.Voids] = event
		}
	}
	refusal := s.Refusal()
	for i, one := range s.People {
		person := Person{Side: one.Side, Name: one.Name, Job: one.Job, For: one.For, Refused: refusal != nil && refusal.Person == i}
		if event := s.Standing(i); event != nil {
			person.On, person.Place, person.Event, person.Proof = event.On, tx.SignPlace(event.Place), event.ID, event.Proof
		}
		for _, event := range s.Events {
			if void, gone := voided[event.ID]; gone && event.Person == i {
				person.Voided = append(person.Voided, Happened{Kind: papers.Voided, By: names[void.Author], At: at(void.At), On: event.On, Place: tx.SignPlace(event.Place), Why: void.Why})
			}
		}
		v.People = append(v.People, person)
	}
	about := map[string]int{}
	for _, event := range s.Events {
		one := Happened{Kind: event.Kind, By: names[event.Author], Link: event.Recipient != "" || event.Proof != nil, At: at(event.At), On: event.On, Why: event.Why}
		person := event.Person
		if event.Voids != "" {
			person = about[event.Voids]
		}
		about[event.ID] = person
		if person >= 0 {
			one.Name = s.People[person].Name
		}
		if event.Place != "" {
			one.Place = tx.SignPlace(event.Place)
		}
		v.Log = append(v.Log, one)
		if refusal != nil && refusal.ID == event.ID {
			v.Refusal = &one
		}
	}

	return v
}

// withLinks says what is known of the links of the version of now, and leaves the steps that the person may take with them.
func (s *Store) withLinks(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string, page *Page, now *papers.Signing) error {
	raw, _, who := modules.Inside(tx)
	page.Steps = slices.DeleteFunc(page.Steps, func(step string) bool { return step == sdk.SignAsk })
	none := func() {
		page.Steps = slices.DeleteFunc(page.Steps, func(step string) bool { return slices.Contains(sdk.SignSteps, step) })
	}
	if now == nil || res.Paper.Signing.Send == "" {
		none()

		return nil
	}

	return rls.AsSystem(ctx, raw, func() error {
		tenant := who.Principal.TenantID
		settings, err := papers.SignSettingsOf(ctx, raw, tenant)
		if err != nil {
			return err
		}
		d, err := sent(ctx, raw, tenant, now.ID)
		if err != nil {
			return err
		}
		waits := page.State == sdk.SignWaiting
		if !settings.Enabled || !waits || len(page.Steps) == 0 || !s.sends(tx, res) {
			none()
		} else {
			page.Send = &Send{Until: now.Until, Last: sdk.AddMonths(page.Today, 12*maxWait, 0), Code: settings.Sign, Max: MaxMessage}
			if page.Send.Until < page.Today {
				day, err := time.Parse(time.DateOnly, page.Today)
				if err != nil {
					return err
				}
				page.Send.Until = day.AddDate(0, 0, settings.Days).Format(time.DateOnly)
			}
			for i, one := range now.People {
				email := one.Email
				if to := d.to(i); to != nil {
					email = to.email
				}
				page.Send.Emails, page.Send.Here = append(page.Send.Emails, email), append(page.Send.Here, inHere(one))
			}
			if page.Send.Mail, err = s.preview(ctx, tx, ofRecord(tx, res, id), now); err != nil {
				return err
			}
		}
		if d == nil {
			page.Steps = slices.DeleteFunc(page.Steps, func(step string) bool { return step != sdk.SignSend && slices.Contains(sdk.SignSteps, step) })

			return nil
		}
		links := &Links{At: d.at.UTC().Format(time.RFC3339), Until: d.until, Order: d.order, Code: d.code, Visits: settings.Visits, Opens: settings.Opens, AskOf: -1}
		links.Late = waits && d.until < page.Today
		links.Open = waits && settings.Enabled && s.Open() && !d.closed && !links.Late
		if ask := now.Asks(); waits && ask != nil {
			links.AskOf, links.Ask = ask.Person, &Happened{Kind: ask.Kind, Name: now.People[ask.Person].Name, Link: true, At: ask.At.UTC().Format(time.RFC3339), Why: ask.Why}
		}
		page.Links = links
		kept, err := keptPage(ctx, raw, ofRecord(tx, res, id), now)
		if err != nil {
			return err
		}
		page.Document = cmp.Or(kept.Signers.Document, "core.companies.person_document")
		for i, one := range now.People {
			person := &page.Now.People[i]
			person.Here, person.Turn = inHere(one), waits && !d.closed && links.Ask == nil && now.Standing(i) == nil && d.turn(now, i)
			person.Mine = person.Here && person.Turn && one.Member == who.Principal.MembershipID && settings.Enabled && s.Open()
			if to := d.to(i); to != nil {
				person.Track = to.track(settings, links.Open && person.Turn)
			}
		}

		return nil
	})
}

func (r *recipient) track(settings papers.SignSettings, waits bool) *Track {
	at := func(when sql.NullTime) string {
		if !when.Valid {
			return ""
		}

		return when.Time.UTC().Format(time.RFC3339)
	}
	t := &Track{Email: r.email, Mails: []Mail{}}
	for _, one := range r.mails {
		mail := Mail{Kind: one.kind, State: one.state, At: one.at.UTC().Format(time.RFC3339)}
		if one.sent.Valid {
			mail.At = at(one.sent)
		}
		if settings.Opens {
			mail.Seen = at(one.seen)
		}
		if one.state != "dropped" {
			t.Mails = append(t.Mails, mail)
		}
	}
	if !settings.Visits {
		return t
	}
	t.Count, t.Seconds, t.Percent, t.First, t.Last = r.visits.count, r.visits.seconds, r.visits.percent, at(r.visits.first), at(r.visits.last)
	t.Now = r.visits.last.Valid && time.Since(r.visits.last.Time) < nowFor
	t.Quiet = waits && t.Count == 0 && slices.ContainsFunc(r.mails, func(one letter) bool {
		return one.sent.Valid && time.Since(one.sent.Time) > quietDays*24*time.Hour
	})

	return t
}

// withCopies marks the versions that have a file with the signatures.
func (page *Page) withCopies(ctx context.Context, tx sdk.Tx, all []papers.Signing) error {
	raw, _, who := modules.Inside(tx)
	ids := make([]string, len(all))
	for i, one := range all {
		ids[i] = one.ID
	}

	return rls.AsSystem(ctx, raw, func() error {
		rows, err := raw.QueryContext(ctx, `SELECT DISTINCT signing_id::text FROM core.signed_copies WHERE tenant_id = $1 AND signing_id = ANY($2::uuid[])`, who.Principal.TenantID, ids)
		have, err := sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
		for i, one := range all {
			// A signature that was a mistake takes the page of the signatures with it.
			if page.Now != nil && page.Now.Number == one.Version {
				page.Now.Copy = slices.Contains(have, all[i].ID) && all[i].Complete()
			}
		}

		return err
	})
}

// keptPage is the page that a version was drawn from. tx is of the system.
func keptPage(ctx context.Context, tx *sql.Tx, of papers.Of, now *papers.Signing) (page modules.PaperPage, err error) {
	kept, err := of.Page(ctx, tx, now.Version)
	if err != nil {
		return page, err
	}

	return page, json.Unmarshal(kept, &page)
}

// preview writes the e-mail with the link as the first client of a version receives it. tx is of the system.
func (s *Store) preview(ctx context.Context, tx sdk.Tx, of papers.Of, now *papers.Signing) (p Preview, err error) {
	raw, _ := modules.Core(tx)
	page, err := keptPage(ctx, raw, of, now)
	if err != nil {
		return p, err
	}
	var locale string
	if err := raw.QueryRowContext(ctx, `SELECT default_locale FROM core.tenants WHERE id = $1`, of.Tenant).Scan(&locale); err != nil {
		return p, err
	}
	locale = s.Reg.Texts().Match(locale)
	name := now.People[max(0, slices.IndexFunc(now.People, func(one papers.Person) bool { return one.Side == papers.Client }))].Name
	values := map[string]any{"name": name, "document": page.Title, "agency": page.Agency, "until": "{until}"}
	template, _ := messages.Find(messages.SignInvite)
	own, err := messages.Of(ctx, raw, of.Tenant, template.ID, locale)
	if err != nil {
		return p, err
	}
	text, ok := template.Write(own, values)
	if !ok {
		text, _ = template.Write(template.Original(locale), values)
	}
	p.Subject, p.Body = text.Subject, text.Body
	if p.Action, err = s.Reg.Texts().Translate(locale, "core.mail."+template.ID+"_action", values); err != nil {
		return p, err
	}
	p.Footnote, err = s.Reg.Texts().Translate(locale, "core.mail."+template.ID+"_footnote", values)

	return p, err
}
