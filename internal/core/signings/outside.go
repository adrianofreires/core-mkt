package signings

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/guest"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/showing"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has who signs by a link, without an account (EM-111). They reach only the version that they were sent: everything
// starts with [Store.find], which asks on every request whether the link still works.

// The states of the page of a link.
const (
	// StateSign is when the person may sign, and StateTurn when somebody else signs before.
	StateSign = "sign"
	StateTurn = "turn"
	// StatePaused is while the team looks at what somebody else asked for. Nothing says who.
	StatePaused = "paused"
	// StateAsked and StateRefused are what the person themselves said, and StateSigned that they signed.
	StateAsked   = "asked"
	StateRefused = "refused"
	StateSigned  = "signed"
	// The others say nothing about the document: another version took its place, or the last day is over.
	StateOld  = "old"
	StateLate = "late"
	// StateDone is of a signature whose link is over too. The person has their copy.
	StateDone = "done"
)

const (
	codeTries   = 5
	codesAnHour = 5
	// CodeTTL is for how long a code works.
	CodeTTL = messages.CodeMinutes * time.Minute
	// A page says every few seconds that it is on the screen. Whoever is quiet for longer comes again, and nobody stays for
	// longer than this between two of them.
	visitGap  = 5 * time.Minute
	visitStep = 30 * time.Second
	// nowFor is after how long without a word a page is not on the screen anymore.
	nowFor = time.Minute
)

// link is a recipient with everything about what they sign.
type link struct {
	tenant, key, record string
	id, email           string
	place               int
	sending             *sending
	now                 *papers.Signing
	// newest says that the record has no later version.
	newest  bool
	stopped bool
	day     string
	page    modules.PaperPage
}

func (l *link) person() papers.Person { return l.now.People[l.place] }

func (l *link) of() papers.Of { return papers.Of{Tenant: l.tenant, Key: l.key, ID: l.record} }

// find reads the link that a condition chooses, or answers sdk.ErrNotFound. tx is of the system.
func (s *Store) find(ctx context.Context, tx *sql.Tx, tenant, condition, value string) (*link, error) {
	l := &link{tenant: tenant}
	var signing, sendingID string
	err := tx.QueryRowContext(ctx, `
		SELECT r.id::text, r.email, r.person, r.stopped_at IS NOT NULL, r.sending_id::text, s.id::text, s.record_key, s.record_id::text
		FROM core.sign_recipients r JOIN core.sign_sendings d ON d.tenant_id = r.tenant_id AND d.id = r.sending_id
		JOIN core.signings s ON s.tenant_id = d.tenant_id AND s.id = d.signing_id
		WHERE r.tenant_id = $1 AND `+condition, tenant, value).
		Scan(&l.id, &l.email, &l.place, &l.stopped, &sendingID, &signing, &l.key, &l.record)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, sdk.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("signings: find a link: %w", err)
	}
	if l.sending, err = sent(ctx, tx, tenant, signing); err != nil {
		return nil, err
	}
	l.stopped = l.stopped || l.sending.id != sendingID

	return l, s.load(ctx, tx, l, signing)
}

// load reads the version of a link, and the page that it was drawn from.
func (s *Store) load(ctx context.Context, tx *sql.Tx, l *link, signing string) error {
	all, err := l.of().Signings(ctx, tx)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(all, func(one papers.Signing) bool { return one.ID == signing })
	l.now, l.newest = &all[at], at == len(all)-1
	if l.day, err = today(ctx, tx, l.tenant); err != nil {
		return err
	}
	kept, err := l.of().Page(ctx, tx, l.now.Version)
	if err != nil {
		return err
	}

	return json.Unmarshal(kept, &l.page)
}

// state says what the page of a link shows. It is calculated each time, so nothing has to stop a link on time.
func (l *link) state() string {
	// Whoever had this link by mistake learns nothing after the right person signs by another one.
	signed := l.now.Standing(l.place)
	switch {
	case signed != nil && (signed.Recipient == l.id || !l.stopped):
		if l.sending.until < l.day {
			return StateDone
		}

		return StateSigned
	case l.stopped, l.now.Reopened, !l.newest:
		return StateOld
	}
	if refusal := l.now.Refusal(); refusal != nil {
		if refusal.Person == l.place {
			return StateRefused
		}

		return StatePaused
	}
	switch ask := l.now.Asks(); {
	case l.sending.closed:
		return StateOld
	case ask != nil && ask.Person == l.place:
		return StateAsked
	case ask != nil:
		return StatePaused
	case l.sending.until < l.day:
		return StateLate
	case !l.sending.turn(l.now, l.place):
		return StateTurn
	}

	return StateSign
}

// Came is a browser with a link.
type Came struct {
	Tenant, Token, IP, Agent string
	// Proved says that the browser typed the code that opens the document. It is about the link in ID.
	Proved string
	// Recipient is the link of a contact who is signed in to the portal, as Member, and has no token: see [Store.AsContact].
	Recipient, Member string
}

// Guest is the page of a link.
type Guest struct {
	ID    string `json:"-"`
	State string `json:"state"`
	// Locked asks for a code before the document, and Hint is where it goes.
	Locked bool   `json:"locked"`
	Hint   string `json:"hint,omitempty"`
	Until  string `json:"until,omitempty"`
	// The rest is there only when the person may read the document.
	Name string `json:"name,omitempty"`
	Job  string `json:"job,omitempty"`
	For  string `json:"for,omitempty"`
	// Document is the key of the name of a document that the person has to write as it is in the text, or empty.
	Document string `json:"document,omitempty"`
	Code     bool   `json:"code"`
	Phrase   string `json:"phrase,omitempty"`
	Visits   bool   `json:"visits"`
	On       string `json:"on,omitempty"`
	// IP and Browser are those that the proof of their signature has.
	IP      string      `json:"ip,omitempty"`
	Browser string      `json:"browser,omitempty"`
	Alone   bool        `json:"alone"`
	All     bool        `json:"all"`
	Copy    bool        `json:"copy"`
	Paper   *GuestPaper `json:"paper,omitempty"`
	// Talk is the conversation with the agency, or nil for who does not take part.
	Talk *showing.Talk `json:"talk,omitempty"`
}

// GuestPaper is the text of a version, with nothing about who else is in it beyond what it says.
type GuestPaper struct {
	Title   string           `json:"title"`
	Code    string           `json:"code"`
	Body    string           `json:"body"`
	Version int              `json:"version"`
	Locale  string           `json:"locale"`
	Agency  string           `json:"agency"`
	Clause  string           `json:"clause"`
	Fields  []sdk.PaperField `json:"fields"`
	Look    papers.Look      `json:"look"`
}

func (s *Store) byToken(ctx context.Context, tx *sql.Tx, came Came) (*link, papers.SignSettings, error) {
	settings, err := papers.SignSettingsOf(ctx, tx, came.Tenant)
	if err != nil {
		return nil, settings, err
	}
	var l *link
	if came.Recipient != "" {
		l, err = s.find(ctx, tx, came.Tenant, `r.id = $2::uuid`, came.Recipient)
	} else {
		l, err = s.find(ctx, tx, came.Tenant, `r.id = (SELECT k.recipient_id FROM core.sign_tokens k WHERE k.tenant_id = $1 AND k.token_hash = $2)`, auth.HashToken(came.Token))
	}
	if err == nil && (!settings.Enabled || !s.Door.Lets(l.email)) {
		err = sdk.ErrNotFound
	}

	return l, settings, err
}

// Read returns the page of a link, or sdk.ErrNotFound for one that never was. It changes nothing.
func (s *Store) Read(ctx context.Context, came Came) (g *Guest, err error) {
	err = rls.WithSystemTx(ctx, s.DB, came.Tenant, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		l, settings, err := s.byToken(ctx, tx, came)
		if err != nil {
			return err
		}
		g = &Guest{ID: l.id, State: l.state()}
		if g.State == StateOld || g.State == StateDone {
			return nil
		}
		if g.State == StateLate {
			g.Until = l.sending.until

			return nil
		}
		g.Hint = guest.Masked(l.email)
		if g.Locked = settings.Open && came.Proved != l.id; g.Locked {
			return nil
		}
		if err := l.fill(ctx, tx, g, settings); err != nil {
			return err
		}

		return s.withTalk(ctx, tx, l, came, g)
	})

	return g, err
}

func (l *link) fill(ctx context.Context, tx *sql.Tx, g *Guest, settings papers.SignSettings) error {
	who := l.person()
	g.Name, g.Job, g.For, g.Until = who.Name, who.Job, who.For, l.sending.until
	g.Code, g.Phrase, g.Visits, g.Alone, g.All = l.sending.code, l.sending.phrase, settings.Visits, len(l.now.People) == 1, l.now.Complete()
	if sdk.NumberKey(who.Document) != "" {
		g.Document = cmp.Or(l.page.Signers.Document, "core.companies.person_document")
	}
	if signed := l.now.Standing(l.place); signed != nil {
		g.On = signed.At.UTC().Format(time.RFC3339)
		if signed.Proof != nil {
			g.IP, g.Browser = signed.Proof.IP, signed.Proof.Browser
		}
	}
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM core.signed_copies WHERE tenant_id = $1 AND signing_id = $2)`, l.tenant, l.now.ID).Scan(&g.Copy); err != nil {
		return err
	}
	g.Copy = g.Copy && g.All
	var err error
	g.Paper, err = drawn(ctx, tx, l.tenant, l.page, l.now.Version)

	return err
}

// drawn is the text of a version for who does not work at the agency. The caller changes the address of the logo to theirs.
func drawn(ctx context.Context, tx *sql.Tx, tenant string, page modules.PaperPage, version int) (*GuestPaper, error) {
	look, err := papers.LookOf(ctx, tx, tenant)
	if err != nil {
		return nil, err
	}
	p := &GuestPaper{Title: page.Title, Code: page.Code, Body: page.Body, Version: version, Locale: page.Locale, Agency: page.Agency, Clause: page.Clause, Fields: []sdk.PaperField{}, Look: page.Look}
	p.Look.Keep, p.Look.Logo = 0, ""
	if look.Logo != "" {
		p.Look.Logo = Path + "/logo"
	}
	used := sdk.PaperFields(p.Body)
	for _, field := range page.Fields {
		if slices.Contains(used, field.Name) {
			p.Fields = append(p.Fields, field)
		}
	}

	return p, nil
}

// reading returns the link of a browser that may read the document.
func (s *Store) reading(ctx context.Context, tx *sql.Tx, came Came) (*link, papers.SignSettings, error) {
	l, settings, err := s.byToken(ctx, tx, came)
	if err == nil && (settings.Open && came.Proved != l.id || slices.Contains([]string{StateOld, StateLate, StateDone}, l.state())) {
		err = sdk.ErrNotFound
	}

	return l, settings, err
}

// File returns the PDF of a link: the one that people sign, or the copy with the signatures once everyone did.
func (s *Store) File(ctx context.Context, came Came) (name string, file []byte, err error) {
	err = rls.WithSystemTx(ctx, s.DB, came.Tenant, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		l, _, err := s.reading(ctx, tx, came)
		if err != nil {
			return err
		}
		name = l.page.Code + "-v" + fmt.Sprint(l.now.Version) + ".pdf"
		if l.now.Complete() {
			if file, _, err = copyOf(ctx, tx, l.tenant, l.now.ID); err != nil || file != nil {
				return err
			}
		}
		file, err = l.of().File(ctx, tx, l.now.Version)

		return err
	})

	return name, file, err
}

// Logo returns that of the documents, for whoever reads one.
func (s *Store) Logo(ctx context.Context, came Came) (drawn []byte, err error) {
	err = rls.WithSystemTx(ctx, s.DB, came.Tenant, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		if _, _, err := s.reading(ctx, tx, came); err != nil {
			return err
		}
		if drawn, _, err = papers.Images(ctx, tx, came.Tenant); err == nil && drawn == nil {
			err = sdk.ErrNotFound
		}

		return err
	})

	return drawn, err
}

// Visit keeps that the page is on the screen of the person, who is at some percentage of the text. The time is that of the
// server, and the browser only says that it is still there.
func (s *Store) Visit(ctx context.Context, came Came, percent int) error {
	return s.system(ctx, came.Tenant, func(ctx context.Context, tx *sql.Tx) error {
		l, settings, err := s.reading(ctx, tx, came)
		if err != nil || !settings.Visits {
			return ignore(err)
		}
		if state := l.state(); state != StateSign && state != StateTurn && state != StatePaused {
			return nil
		}
		if err := lockRecipient(ctx, tx, l.id); err != nil {
			return err
		}
		percent, browser := min(max(percent, 0), 100), browserOf(came.Agent)
		again, err := tx.ExecContext(ctx, `
			UPDATE core.sign_visits SET seconds = seconds + LEAST(EXTRACT(EPOCH FROM CLOCK_TIMESTAMP() - seen_at)::int, $5), seen_at = CLOCK_TIMESTAMP(), percent = $4
			WHERE id = (SELECT id FROM core.sign_visits WHERE tenant_id = $1 AND recipient_id = $2 AND browser = $3 ORDER BY id DESC LIMIT 1)
				AND seen_at > CLOCK_TIMESTAMP() - MAKE_INTERVAL(secs => $6)`, l.tenant, l.id, browser, percent, int(visitStep.Seconds()), visitGap.Seconds())
		if err != nil {
			return err
		}
		if n, err := again.RowsAffected(); err != nil || n > 0 {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO core.sign_visits (id, tenant_id, recipient_id, percent, ip_address, browser) VALUES ($1, $2, $3, $4, NULLIF($5, '')::inet, $6)`,
			sdk.NewID(), l.tenant, l.id, percent, came.IP, browser); err != nil {
			return err
		}
		module, _, _ := strings.Cut(l.key, ".")

		return live.Tell(ctx, tx, l.tenant, module)
	})
}

func lockRecipient(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `SELECT 1 FROM core.sign_recipients WHERE id = $1 FOR UPDATE`, id)

	return err
}

// AskCode counts one more code for a link, and returns its ID for the worker, which makes the code: no queue ever has one. It
// returns guest.ErrTooManyCodes after some in one hour.
func (s *Store) AskCode(ctx context.Context, came Came) (recipient string, err error) {
	err = s.system(ctx, came.Tenant, func(ctx context.Context, tx *sql.Tx) error {
		l, settings, err := s.byToken(ctx, tx, came)
		if err != nil {
			return err
		}
		state := l.state()
		if slices.Contains([]string{StateOld, StateLate, StateDone}, state) || !settings.Open && (state != StateSign || !l.sending.code) {
			return sdk.ErrNotFound
		}
		counted, err := tx.ExecContext(ctx, `
			UPDATE core.sign_recipients SET codes_sent = CASE WHEN codes_since > NOW() - INTERVAL '1 hour' THEN codes_sent + 1 ELSE 1 END,
				codes_since = CASE WHEN codes_since > NOW() - INTERVAL '1 hour' THEN codes_since ELSE NOW() END
			WHERE tenant_id = $1 AND id = $2 AND NOT (codes_since IS NOT NULL AND codes_since > NOW() - INTERVAL '1 hour' AND codes_sent >= $3)`, l.tenant, l.id, codesAnHour)
		if err != nil {
			return err
		}
		if n, err := counted.RowsAffected(); err != nil || n == 0 {
			return cmp.Or(err, guest.ErrTooManyCodes)
		}
		recipient = l.id

		return nil
	})

	return recipient, err
}

// NewCode makes the code of a recipient, in place of the one before. It returns sdk.ErrNotFound for a link that stopped.
func (s *Store) NewCode(ctx context.Context, tenant, recipient string) (c guest.Code, err error) {
	number, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return c, err
	}
	c.Code = fmt.Sprintf("%06d", number)
	err = s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
		l, err := s.find(ctx, tx, tenant, `r.id = $2::uuid`, recipient)
		if err != nil {
			return err
		}
		if slices.Contains([]string{StateOld, StateLate, StateDone}, l.state()) || !s.Door.Lets(l.email) {
			return sdk.ErrNotFound
		}
		c.Email, c.Name, c.Agency, c.Locale = l.email, l.person().Name, l.page.Agency, l.page.Locale
		_, err = tx.ExecContext(ctx, `UPDATE core.sign_recipients SET code_hash = $3, code_until = NOW() + MAKE_INTERVAL(secs => $4), code_tries = 0 WHERE tenant_id = $1 AND id = $2`,
			tenant, recipient, codeHash(recipient, c.Code), CodeTTL.Seconds())

		return err
	})

	return c, err
}

func codeHash(recipient, code string) string {
	sum := sha256.Sum256([]byte(recipient + ":" + strings.TrimSpace(code)))

	return hex.EncodeToString(sum[:])
}

// try counts an attempt with a code, in a transaction of its own: a wrong one stays counted, whatever fails later.
func (s *Store) try(ctx context.Context, tenant, recipient, code string) error {
	var right, over bool
	if err := s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
		var hash string
		var tries int
		err := tx.QueryRowContext(ctx, `
			UPDATE core.sign_recipients SET code_tries = code_tries + 1 WHERE tenant_id = $1 AND id = $2 AND code_hash IS NOT NULL AND code_until > NOW() RETURNING code_hash, code_tries`,
			tenant, recipient).Scan(&hash, &tries)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		over = tries > codeTries
		right = !over && subtle.ConstantTimeCompare([]byte(hash), []byte(codeHash(recipient, code))) == 1

		return err
	}); err != nil {
		return err
	}
	switch {
	case over:
		return refuse("code", "core.guest.locked", nil)
	case !right:
		return refuse("code", "core.guest.wrong_code", nil)
	}

	return nil
}

// spend takes a code that [Store.try] found right. It works once.
func spend(ctx context.Context, tx *sql.Tx, tenant, recipient, code string) error {
	taken, err := tx.ExecContext(ctx, `
		UPDATE core.sign_recipients SET code_hash = NULL, code_until = NULL WHERE tenant_id = $1 AND id = $2 AND code_hash = $3 AND code_until > NOW()`, tenant, recipient, codeHash(recipient, code))
	if err != nil {
		return err
	}
	if n, err := taken.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, refuse("code", "core.guest.wrong_code", nil))
	}

	return nil
}

// Prove opens the document of a link with a code, and returns the ID that the browser keeps.
func (s *Store) Prove(ctx context.Context, came Came, code string) (recipient string, err error) {
	if err := s.system(ctx, came.Tenant, func(ctx context.Context, tx *sql.Tx) error {
		l, _, err := s.byToken(ctx, tx, came)
		if err == nil {
			recipient = l.id
		}

		return err
	}); err != nil {
		return "", err
	}
	if err := s.try(ctx, came.Tenant, recipient, code); err != nil {
		return "", err
	}

	return recipient, s.system(ctx, came.Tenant, func(ctx context.Context, tx *sql.Tx) error { return spend(ctx, tx, came.Tenant, recipient, code) })
}

// Word is what somebody says by their link.
type Word struct {
	// Kind is [sdk.SignPerson], [sdk.SignAsk], or [sdk.SignRefuse].
	Kind string
	// Name and Document are what they wrote to sign, and Agrees that they accepted the phrase.
	Name, Document string
	Agrees         bool
	Code           string
	Why            string
}

// Say keeps what somebody signs, asks for, or refuses.
func (s *Store) Say(ctx context.Context, came Came, word Word) error {
	if !slices.Contains([]string{sdk.SignPerson, sdk.SignAsk, sdk.SignRefuse}, word.Kind) {
		return sdk.ErrNotFound
	}
	word.Why = strings.TrimSpace(word.Why)
	if word.Kind != sdk.SignPerson {
		if word.Why == "" {
			return refuse("why", "core.form.required", nil)
		}
		if utf8.RuneCountInString(word.Why) > MaxWhy {
			return refuse("why", "core.form.too_long", map[string]any{"max": MaxWhy})
		}
	}
	var first *link
	if err := rls.WithSystemTx(ctx, s.DB, came.Tenant, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) (err error) {
		if first, _, err = s.reading(ctx, tx, came); err != nil {
			return err
		}

		return first.hears(word)
	}); err != nil {
		return err
	}
	if word.Kind == sdk.SignPerson && first.sending.code {
		if err := s.try(ctx, came.Tenant, first.id, word.Code); err != nil {
			return err
		}
	}

	return s.system(ctx, came.Tenant, func(ctx context.Context, tx *sql.Tx) error {
		return s.asSigner(ctx, tx, first, came.IP, word.Kind, func(as sdk.Tx) (*link, error) {
			// Everything again, now that nobody else changes it.
			l, _, err := s.reading(ctx, tx, came)
			if err != nil {
				return nil, err
			}
			if err := l.hears(word); err != nil {
				return nil, err
			}
			event := papers.Event{Person: l.place, Recipient: l.id, Why: word.Why}
			switch word.Kind {
			case sdk.SignAsk:
				event.Kind = papers.Asked
				if err := s.keep(ctx, tx, l, came.Member, showing.MarkAsks, word.Why); err != nil {
					return nil, err
				}
			case sdk.SignRefuse:
				event.Kind = papers.Refused
			default:
				if l.sending.code {
					if err := spend(ctx, tx, l.tenant, l.id, word.Code); err != nil {
						return nil, err
					}
				}
				event.Kind, event.On, event.Place = papers.Signed, l.day, papers.ByLink
				event.Proof = &papers.Proof{Name: strings.Join(strings.Fields(word.Name), " "), Document: l.person().Document, Email: l.email, Code: l.sending.code, Portal: came.Recipient != "", IP: came.IP, Browser: browserOf(came.Agent)}
				if came.Recipient == "" {
					if err := tx.QueryRowContext(ctx, `SELECT copied FROM core.sign_tokens WHERE tenant_id = $1 AND token_hash = $2`, l.tenant, auth.HashToken(came.Token)).Scan(&event.Proof.Copied); err != nil {
						return nil, err
					}
				}
				if err := l.prove(ctx, tx, event.Proof); err != nil {
					return nil, err
				}
			}

			return l, l.of().Happen(ctx, tx, &auth.Principal{TenantID: l.tenant}, l.now.ID, event)
		})
	})
}

// hears checks whether a person may say something now, and what they wrote.
func (l *link) hears(word Word) error {
	if l.state() != StateSign {
		return refuse("signing", "core.sign.changed", nil)
	}
	if word.Kind == sdk.SignAsk && !l.converses() {
		return sdk.ErrNotFound
	}
	if word.Kind != sdk.SignPerson {
		return nil
	}
	who := l.person()
	switch {
	case custom.Fold(word.Name) != custom.Fold(who.Name):
		return refuse("name", "core.sign.name_wrong", map[string]any{"name": who.Name})
	case sdk.NumberKey(who.Document) != "" && sdk.NumberKey(word.Document) != sdk.NumberKey(who.Document):
		return refuse("document", "core.sign.document_wrong", nil)
	case !word.Agrees:
		return refuse("agrees", "core.sign.must_agree", nil)
	}

	return nil
}

// prove completes a proof with the clock of the server, and with the fingerprint of the file as it is there.
func (l *link) prove(ctx context.Context, tx *sql.Tx, proof *papers.Proof) error {
	proof.Phrase, proof.Sum = l.sending.phrase, l.now.Sum
	var err error
	proof.At, err = clock(ctx, tx, l.tenant)

	return err
}

// clock is the time of now with the zone of the agency, such as 2026-12-30T14:32:08-03:00.
func clock(ctx context.Context, tx *sql.Tx, tenant string) (at string, err error) {
	var zone string
	var now time.Time
	if err := tx.QueryRowContext(ctx, `SELECT default_timezone, CLOCK_TIMESTAMP() FROM core.tenants WHERE id = $1`, tenant).Scan(&zone, &now); err != nil {
		return "", err
	}
	where, err := time.LoadLocation(zone)
	if err != nil {
		return "", err
	}

	return now.In(where).Format(time.RFC3339), nil
}

// asSigner runs what a person does by themselves, as the agency: the module takes the step, and its people hear of it.
func (s *Store) asSigner(ctx context.Context, tx *sql.Tx, l *link, ip, step string, fn func(tx sdk.Tx) (*link, error)) error {
	res := s.Reg.Find(l.key)
	if res == nil || res.Paper == nil || res.Paper.Signing == nil || res.Paper.Signing.Send == "" {
		return sdk.ErrNotFound
	}
	signing := res.Paper.Signing

	return s.Reg.AfterSigner(ctx, tx, l.tenant, l.sending.author, ip, res, func(as sdk.Tx) error {
		if err := signing.Lock(ctx, as, l.record); err != nil {
			return err
		}
		may, err := signing.Steps(ctx, as, l.record)
		if err != nil {
			return err
		}
		if !slices.Contains(may, step) {
			return refuse("signing", "core.sign.changed", nil)
		}
		var now *link
		if err := rls.AsSystem(ctx, tx, func() (err error) {
			if err = lockSigning(ctx, tx, l.now.ID); err == nil {
				now, err = fn(as)
			}

			return err
		}); err != nil {
			return err
		}
		if err := rls.AsSystem(ctx, tx, func() error {
			if err := s.hear(ctx, tx, now, step); err != nil || now.id == "" {
				return err
			}

			// By a link, and not of the team.
			return auth.AuditGuest(ctx, tx, l.tenant, res.Module+"."+res.Kind+".link_"+step, res.Kind, l.record, ip)
		}); err != nil {
			return err
		}

		return s.finish(ctx, as, res, l.record, l.of(), sdk.Signed{Step: step, Who: now.person().Name, ByLink: true})
	})
}

// hear tells who follows a record what a person did by their link. tx is of the system.
func (s *Store) hear(ctx context.Context, tx *sql.Tx, l *link, what string) error {
	res := s.Reg.Find(l.key)
	if res == nil || res.Paper == nil || res.Paper.Signing == nil || res.Paper.Signing.Hears == nil {
		return nil
	}
	var to []string
	if err := s.Reg.AfterSigner(ctx, tx, l.tenant, l.sending.author, "", res, func(as sdk.Tx) (err error) {
		to, err = res.Paper.Signing.Hears(ctx, as, l.record)

		return err
	}); err != nil {
		return ignore(err)
	}

	return s.tell(ctx, tx, l.tenant, res, l.record, what, l.person().Name, to)
}
