package signings

import (
	"context"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Page is the signing of a record. Whoever does not see the values has only Now, with the people and nothing that somebody
// wrote.
type Page struct {
	// Full says that the person may read the document.
	Full  bool   `json:"full"`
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
	// Sides are what it takes to change who signs.
	Sides  *Sides       `json:"sides,omitempty"`
	Now    *Version     `json:"now"`
	Old    []Version    `json:"old"`
	Places []sdk.Option `json:"places"`
	Today  string       `json:"today"`
	// Keep is for how many years after the end the agency keeps a signed record, or zero for always.
	Keep  int          `json:"keep"`
	Files []SignedFile `json:"files"`
	// Tray says how the browser sends a PDF, for who may keep one.
	Tray *Tray `json:"tray,omitempty"`
}

// Sides are who signs a text, and who else might: see [modules.PaperPage].
type Sides struct {
	Signers modules.PaperSigners `json:"signers"`
	Client  *modules.PaperParty  `json:"client"`
	Manages bool                 `json:"manages"`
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
}

// Happened is a line of what happened to a version.
type Happened struct {
	Kind string `json:"kind"`
	// Name is the person that it is about, and By who said so.
	Name  string `json:"name,omitempty"`
	By    string `json:"by,omitempty"`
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
func PageOf(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string, store *files.Store) (*Page, error) {
	raw, _, who := modules.Inside(tx)
	page := &Page{Full: res.Paper.Sees(tx), Steps: []string{}, People: []Person{}, Old: []Version{}, Places: []sdk.Option{}, Files: []SignedFile{}}
	of := ofRecord(tx, res, id)
	all, err := of.Signings(ctx, raw)
	if err != nil {
		return nil, err
	}
	if page.Today, err = tx.Today(ctx); err != nil {
		return nil, err
	}
	now := current(all)
	page.State, page.Seen = stateOf(now), seen(now)
	authors := []string{}
	for _, one := range all {
		authors = append(authors, one.Author)
		for _, event := range one.Events {
			authors = append(authors, event.Author)
		}
	}
	names := map[string]string{}
	if err := rls.AsSystem(ctx, raw, func() (err error) {
		names, err = notices.NamesOf(ctx, raw, who.Principal.TenantID, authors)

		return err
	}); err != nil {
		return nil, err
	}
	if now != nil {
		shown := present(tx, now, names, page.Full)
		shown.Late = page.State == sdk.SignWaiting && now.Until != "" && now.Until < page.Today
		page.Now = &shown
	}
	if !page.Full {
		return page, nil
	}
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Reopened {
			page.Old = append(page.Old, present(tx, &all[i], names, true))
		}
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
	if err := page.withFiles(ctx, tx, of, store); err != nil || !slices.Contains(page.Steps, sdk.SignPrepare) {
		return page, err
	}

	return page, page.before(ctx, tx, res, id)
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
	page.Missing, page.Sides = &lacks, &Sides{text.Signers, text.Client, text.Manages}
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

func present(tx sdk.Tx, s *papers.Signing, names map[string]string, full bool) Version {
	at := func(when time.Time) string { return when.UTC().Format(time.RFC3339) }
	v := Version{Number: s.Version, At: at(s.At), MadeOn: s.MadeOn, Count: s.Count(), People: []Person{}, Log: []Happened{}}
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
			person.On = event.On
			if full {
				person.Place, person.Event = tx.SignPlace(event.Place), event.ID
			}
		}
		for _, event := range s.Events {
			if void, gone := voided[event.ID]; full && gone && event.Person == i {
				person.Voided = append(person.Voided, Happened{Kind: papers.Voided, By: names[void.Author], At: at(void.At), On: event.On, Place: tx.SignPlace(event.Place), Why: void.Why})
			}
		}
		v.People = append(v.People, person)
	}
	if !full {
		return v
	}
	v.Sum, v.Until, v.By = s.Sum, s.Until, names[s.Author]
	about := map[string]int{}
	for _, event := range s.Events {
		one := Happened{Kind: event.Kind, By: names[event.Author], At: at(event.At), On: event.On, Why: event.Why}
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
