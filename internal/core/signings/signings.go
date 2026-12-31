// Package signings closes the text of a record for people to sign, and keeps what the team says about who signed it (EM-108).
//
// Everything here first asks the module, as the person, and only then reads or writes as the system. The database refuses to
// change a file that somebody signed, or anything that happened to it, so a mistake is another row.
package signings

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/paper"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// MaxWhy is the longest reason, in characters.
const MaxWhy = 1000

// maxWait is for how many years the team may say that it waits.
const maxWait = 2

// Step is what somebody does. The Kind is one of the SDK, such as [sdk.SignPrepare].
type Step struct {
	Kind string
	// Stamp is what the person read before they closed the text, and Seen how many things had happened to the version that they
	// saw, for every other step.
	Stamp string
	Seen  int
	// Until is optional.
	Until string
	// People are places in the version: those who signed, or the one who refused.
	People    []int
	On, Place string
	// Event is the signature that was a mistake.
	Event, Why string
	// File is one of the tray of the person.
	File string
	// Sending is what [sdk.SignSend] sends, and Email the new one of a person, for [sdk.SignMove].
	Sending *Sending
	Email   string
}

func refuse(field, key string, values map[string]any) error {
	return &sdk.FieldError{Field: field, Key: key, Values: values}
}

// changed is for whoever decided over something else than what the record has now.
func changed() error { return refuse("signing", "core.signing.changed", nil) }

func ofRecord(tx sdk.Tx, res *modules.Resource, id string) papers.Of {
	_, who := modules.Core(tx)

	return papers.Of{Tenant: who.Principal.TenantID, Key: res.ListKey(), ID: id}
}

// Do takes a step of the team, and tells the module.
func (s *Store) Do(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string, step Step) error {
	raw, _, who := modules.Inside(tx)
	if res.Paper == nil || res.Paper.Signing == nil || !tx.Can(res.Write) || !res.Paper.Sees(tx) || who.Principal.IsPreview {
		return sdk.ErrNotFound
	}
	signing := res.Paper.Signing
	if slices.Contains(sdk.SignSteps, step.Kind) && (step.Kind == sdk.SignAsk || !s.sends(tx, res)) {
		return sdk.ErrNotFound
	}
	if err := signing.Lock(ctx, tx, id); err != nil {
		return err
	}
	may, err := signing.Steps(ctx, tx, id)
	if err != nil {
		return err
	}
	if !slices.Contains(may, step.Kind) {
		return changed()
	}
	of := ofRecord(tx, res, id)
	all, err := of.Signings(ctx, raw)
	if err != nil {
		return err
	}
	now := current(all)
	if step.Kind == sdk.SignPrepare {
		if now != nil {
			return changed()
		}
		if err := prepare(ctx, tx, res, id, of, len(all)+1, step); err != nil {
			return err
		}
	} else if step.Seen != seen(now) || now == nil && step.Kind != sdk.SignFile {
		return changed()
	}
	after := sdk.Signed{Step: step.Kind, Why: step.Why}
	switch step.Kind {
	case sdk.SignPrepare:
	case sdk.SignFile:
		if step.File == "" {
			return refuse("file", "core.signing.choose_file", nil)
		}
		if now != nil && now.Count() == 0 {
			return changed()
		}
	case sdk.SignSend, sdk.SignMove, sdk.SignRemind, sdk.SignAnswer:
		if after.Who, err = s.links(ctx, tx, of, now, &step); err != nil {
			return err
		}
	default:
		events, name, err := happen(ctx, tx, now, &step)
		if err != nil {
			return err
		}
		if err := of.Happen(ctx, raw, who.Principal, now.ID, events...); err != nil {
			return err
		}
		after.Who = name
	}
	if step.File != "" && (step.Kind == sdk.SignFile || step.Kind == sdk.SignPerson) {
		if err := keepFile(ctx, tx, res, id, of, step.File); err != nil {
			return err
		}
	}

	return s.finish(ctx, tx, res, id, of, after)
}

// finish tells the module what a step did, and does what comes next: the copy with the signatures, for everybody, or the turn
// of who signs now.
func (s *Store) finish(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string, of papers.Of, after sdk.Signed) error {
	raw, _ := modules.Core(tx)
	all, err := of.Signings(ctx, raw)
	if err != nil {
		return err
	}
	describe(&after, all)
	if len(all) > 0 {
		if err := s.follow(ctx, tx, res, id, of, &all[len(all)-1]); err != nil {
			return err
		}
	}

	return res.Paper.Signing.Done(ctx, tx, id, after)
}

// current is the version that people sign or signed, or nil when somebody took the text back.
func current(all []papers.Signing) *papers.Signing {
	if last := len(all) - 1; last >= 0 && !all[last].Reopened {
		return &all[last]
	}

	return nil
}

func isDate(day string) bool {
	_, err := time.Parse(time.DateOnly, day)

	return err == nil
}

func seen(now *papers.Signing) int {
	if now == nil {
		return 0
	}

	return len(now.Events)
}

func stateOf(now *papers.Signing) string {
	switch {
	case now == nil:
		return sdk.SignDraft
	case now.Complete():
		return sdk.SignComplete
	case now.Refusal() != nil:
		return sdk.SignRefused
	}

	return sdk.SignWaiting
}

func describe(after *sdk.Signed, all []papers.Signing) {
	now := current(all)
	if after.State = stateOf(now); now == nil {
		return
	}
	after.Version, after.Count, after.People, after.Until = now.Version, now.Count(), len(now.People), now.Until
	for i, one := range now.People {
		event := now.Standing(i)
		if event == nil {
			continue
		}
		after.On, after.Names = max(after.On, event.On), append(after.Names, one.Name)
		if after.Place == "" {
			after.Place = event.Place
		} else if after.Place != event.Place {
			after.Place = sdk.SignSeveral
		}
	}
}

// Missing is what stops a text from being closed.
type Missing struct {
	Text   bool             `json:"text"`
	Fields []sdk.PaperField `json:"fields"`
	Agency bool             `json:"agency"`
	Client bool             `json:"client"`
	// Witness is only for an agency that has them, while nobody chose who signs.
	Witness bool `json:"witness"`
}

func (m Missing) any() bool { return m.Text || m.Agency || m.Client || m.Witness || len(m.Fields) > 0 }

func missing(page *modules.PaperPage, people []papers.Person) Missing {
	nobody := func(side string) bool {
		return !slices.ContainsFunc(people, func(one papers.Person) bool { return one.Side == side && one.Name != "" })
	}
	lacks := Missing{Text: strings.TrimSpace(page.Body) == "", Fields: []sdk.PaperField{}, Client: nobody(papers.Client), Witness: page.Signers.Wants && nobody(papers.Witness)}
	// The agency only signs when it chose to, and then somebody has to answer for it.
	lacks.Agency = page.Signers.AgencySigns && nobody(papers.Agency)
	used := sdk.PaperFields(page.Body)
	for _, field := range page.Fields {
		if slices.Contains(used, field.Name) && field.Lacks() {
			lacks.Fields = append(lacks.Fields, field)
		}
	}
	known := func(name string) bool {
		return slices.ContainsFunc(page.Fields, func(field sdk.PaperField) bool { return field.Name == name })
	}
	for _, name := range used { // Of something that is gone, such as a custom field.
		if !known(name) {
			lacks.Fields = append(lacks.Fields, sdk.PaperField{Name: name, Label: "core.paper.field_gone"})
		}
	}

	return lacks
}

// stamp says whether a text, or somebody in it, is still what a person read.
func stamp(page *modules.PaperPage, people []papers.Person) (string, error) {
	all, err := json.Marshal([]any{page.Title, page.Body, page.Fields, page.Look, people})
	sum := sha256.Sum256(all)

	return hex.EncodeToString(sum[:8]), err
}

func prepare(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string, of papers.Of, number int, step Step) error {
	page, err := modules.PaperOf(ctx, tx, res, id)
	if err != nil {
		return err
	}
	people, err := modules.PeopleOf(ctx, tx, res, id)
	if err != nil {
		return err
	}
	read, err := stamp(page, people)
	if err != nil {
		return err
	}
	if read != step.Stamp {
		return changed()
	}
	if missing(page, people).any() {
		return refuse("signing", "core.signing.lacks", nil)
	}
	if step.Until != "" {
		today, err := tx.Today(ctx)
		if err != nil {
			return err
		}
		if !isDate(step.Until) || step.Until < today || step.Until > sdk.AddMonths(today, 12*maxWait, 0) {
			return refuse("until", "core.signing.until_wrong", map[string]any{"years": maxWait})
		}
	}
	letter, err := modules.LetterOf(ctx, tx, page)
	if err != nil {
		return err
	}
	if letter.State, err = modules.InLanguage(tx, page.Locale, "core.signing.version", map[string]any{"number": number}); err != nil {
		return err
	}
	file, err := paper.DrawText(*letter)
	if err != nil {
		return fmt.Errorf("signings: draw: %w", err)
	}
	kept, err := page.Keep()
	if err != nil {
		return err
	}
	raw, who := modules.Core(tx)
	made, err := of.Close(ctx, raw, who.Principal, file, kept, people, step.Until)
	if err == nil && made != number {
		return changed()
	}

	return err
}

// happen checks a step about a version, and returns what the database will keep, and about whom it is.
func happen(ctx context.Context, tx sdk.Tx, now *papers.Signing, step *Step) (events []papers.Event, name string, err error) {
	step.Why = strings.TrimSpace(step.Why)
	if utf8.RuneCountInString(step.Why) > MaxWhy {
		return nil, "", refuse("why", "core.form.too_long", map[string]any{"max": MaxWhy})
	}
	if step.Why == "" && slices.Contains([]string{sdk.SignRefuse, sdk.SignVoid, sdk.SignReopen}, step.Kind) {
		return nil, "", refuse("why", "core.form.required", nil)
	}
	names := []string{}
	for _, at := range step.People {
		if at < 0 || at >= len(now.People) || now.Standing(at) != nil {
			return nil, "", changed()
		}
		names = append(names, now.People[at].Name)
	}
	refused := now.Refusal() != nil
	switch step.Kind {
	case sdk.SignPerson:
		if refused || now.Asks() != nil {
			return nil, "", changed()
		}
		if len(step.People) == 0 {
			return nil, "", refuse("people", "core.signing.choose_people", nil)
		}
		today, err := tx.Today(ctx)
		if err != nil {
			return nil, "", err
		}
		switch {
		case !isDate(step.On):
			return nil, "", refuse("on", "core.form.required", nil)
		case step.On > today:
			return nil, "", refuse("on", "core.signing.not_yet", nil)
		case step.On < now.MadeOn: // Nobody signed a file that did not exist.
			return nil, "", refuse("on", "core.signing.too_early", nil)
		case !slices.ContainsFunc(tx.SignPlaces(), func(one sdk.Option) bool { return one.Value == step.Place }):
			return nil, "", refuse("place", "core.form.choose", nil)
		}
		for _, at := range slices.Compact(slices.Sorted(slices.Values(step.People))) {
			events = append(events, papers.Event{Kind: papers.Signed, Person: at, On: step.On, Place: step.Place})
		}
	case sdk.SignRefuse:
		if refused || len(step.People) != 1 {
			return nil, "", changed()
		}
		events = append(events, papers.Event{Kind: papers.Refused, Person: step.People[0], Why: step.Why})
	case sdk.SignWait:
		if !refused {
			return nil, "", changed()
		}
		names, events = []string{now.People[now.Refusal().Person].Name}, append(events, papers.Event{Kind: papers.Waiting})
	case sdk.SignReopen:
		if now.Count() > 0 {
			return nil, "", refuse("signing", "core.signing.signed_stays", nil)
		}
		events = append(events, papers.Event{Kind: papers.Reopened, Why: step.Why})
	case sdk.SignVoid:
		at := slices.IndexFunc(now.Events, func(one papers.Event) bool { return one.ID == step.Event && one.Kind == papers.Signed })
		if at < 0 || cmp.Or(now.Standing(now.Events[at].Person), &papers.Event{}).ID != step.Event {
			return nil, "", changed()
		}
		if now.Events[at].Proof != nil { // The person did it, so nobody else takes it back.
			return nil, "", refuse("signing", "core.signing.proof_stays", nil)
		}
		names, events = []string{now.People[now.Events[at].Person].Name}, append(events, papers.Event{Kind: papers.Voided, Voids: step.Event, Why: step.Why})
	default:
		return nil, "", sdk.ErrNotFound
	}

	return events, strings.Join(names, ", "), nil
}

// keepFile moves a PDF from the tray of the person to the record, where nobody deletes it anymore.
func keepFile(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string, of papers.Of, file string) error {
	raw, _, who := modules.Inside(tx)
	key, record := res.ListKey(), id
	if ask := res.Paper.Signing.Files; ask != nil {
		kind, other, err := ask(ctx, tx, id)
		if err != nil {
			return err
		}
		key, record = res.Module+"."+kind, other
	}

	return rls.AsSystem(ctx, raw, func() error {
		names, err := files.Take(ctx, raw, who, key, record, []string{file})
		if refused, ok := err.(*files.Refused); ok { //nolint:errorlint // Take returns it as it is.
			return refuse("file", refused.Key, refused.Values)
		}
		if err != nil {
			return err
		}
		if !strings.EqualFold(path.Ext(names[file]), ".pdf") {
			return refuse("file", "core.signing.only_pdf", nil)
		}
		had, err := of.SignedFiles(ctx, raw)
		if err != nil || slices.Contains(had, file) {
			return err
		}

		return of.KeepFile(ctx, raw, who.Principal, file)
	})
}
