package portal

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/guest"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/internal/core/push"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has what the contacts of the clients hear of (EM-92): who they are, what each one receives by e-mail, and the
// notices, which have only IDs. Package heard shows them and writes the e-mails.

// Kind is what a contact chooses about.
type Kind string

// The kinds, in the order of the screens.
const (
	Pieces   Kind = "pieces"   // Something waits for their answer.
	Reminder Kind = "reminder" // It still waits, and the day comes.
	Talk     Kind = "talk"     // The team answered.
	News     Kind = "news"     // Something is new in the work.
	Access   Kind = "access"   // The agency needs a password of theirs.
	// Announcement is what the agency announces to its clients (EM-95). It leaves no notice in the bell.
	Announcement Kind = "announcement"
	// These are about a document that they see (EM-113): it is there or waits for them, its value changed, or it ends soon.
	Document Kind = "document"
	Amount   Kind = "amount"
	Ending   Kind = "ending"
)

// Kinds are all of them.
var Kinds = []Kind{Pieces, Reminder, Talk, News, Access, Announcement, Document, Amount, Ending}

// What happened, in a notice.
const (
	EventSent    = "sent"
	EventWaits   = "waits"
	EventReplied = "replied"
	EventShown   = "shown"
	EventDone    = "done"
	EventFiles   = "files"
	EventAsked   = "asked"
	// EventSigns is a document that waits for the signature of the contact, who has the e-mail with the link too.
	EventSigns  = "signs"
	EventAmount = "amount"
	EventEnding = "ending"
	// EventChecked is the answer of the agency to a request about the data of the company.
	EventChecked = "checked"
)

// MailState is the choice about the e-mails of a kind.
type MailState string

// Refused is one that the person turned off, and only they turn it on again.
const (
	MailOn      MailState = "on"
	MailOff     MailState = "off"
	MailRefused MailState = "refused"
)

// Template is the e-mail of a kind. Those of the team and the news go in one.
func (k Kind) Template() string {
	return map[Kind]string{Pieces: messages.ClientPieces, Reminder: messages.ClientReminder, Talk: messages.ClientNews, News: messages.ClientNews, Access: messages.ClientAccess, Announcement: messages.ClientAnnouncement,
		Document: messages.ClientDocument, Amount: messages.ClientAmount, Ending: messages.ClientEnding}[k]
}

// joins says that the same about the same record is one notice until they read it. Those are of whoever has an account.
func (k Kind) joins() bool {
	return slices.Contains([]Kind{Talk, News, Access, Document, Amount, Ending}, k)
}

const (
	// LetterWait joins in one e-mail what the team does in a row, and lets them take it back.
	LetterWait = 5 * time.Minute
	// KeptDays is how long a notice lasts, and linkDays the link at the end of an e-mail.
	KeptDays = 90
	linkDays = 400
)

// Listener is a contact of a client, with how the agency reaches them now.
type Listener struct {
	ID, Name, JobTitle, Locale string
	// Email is where the e-mails go: that of the account, or that of the contact.
	Email string
	// Membership and User are of the account in the portal, and empty without one that works.
	Membership, User string
	Suspended        bool
	// Areas are what they see in the portal, of those that the agency opened.
	Areas []string
	// Approver says that they answer for the client, and Links that they may do it by a link.
	Approver, Links bool
	// Main is the one whom the agency talks to first.
	Main bool
	// announces says that the agency shows announcements to its clients.
	announces bool
	own       string
	opened    []string // Every area that the agency opened to this client, also for a link.
	states    map[Kind]MailState
	off       []string
}

// State is the choice about a kind, as somebody made it or as it starts.
func (l *Listener) State(kind Kind) MailState {
	if state := l.states[kind]; state != "" {
		return state
	}
	if kind == News {
		return MailOff
	}

	return MailOn
}

// Off reports that the agency sends this e-mail to nobody.
func (l *Listener) Off(kind Kind) bool { return slices.Contains(l.off, kind.Template()) }

// Mails reports that a kind goes by e-mail now.
func (l *Listener) Mails(kind Kind) bool { return l.State(kind) == MailOn && !l.Off(kind) }

// Sees reports whether an account sees an area.
func (l *Listener) Sees(area string) bool {
	return l.Membership != "" && slices.Contains(l.Areas, area)
}

// Kinds are those that may reach them, whatever they chose.
func (l *Listener) Kinds() []Kind {
	kinds := []Kind{}
	if l.Suspended {
		return kinds
	}
	if l.Approver {
		kinds = append(kinds, Pieces, Reminder)
	}
	if l.Membership != "" {
		kinds = append(kinds, Talk, News)
	}
	if l.Sees(auth.AreaAccesses) {
		kinds = append(kinds, Access)
	}
	if l.Sees(auth.AreaContracts) {
		kinds = append(kinds, Document, Amount, Ending)
	}
	if l.Membership != "" && l.announces {
		kinds = append(kinds, Announcement)
	}

	return kinds
}

// way is how they answer about something of an area, and why not. An account that somebody suspended is not replaced by a link.
func (d Door) way(l *Listener, area string) (way, why string) {
	switch {
	case l.Suspended:
		return "", "suspended"
	case l.Sees(area) && d.Lets(l.Email):
		return ByPortal, ""
	case !slices.Contains(l.opened, area):
		return "", "area_off"
	case !l.Links:
		return "", "links_off"
	case l.own == "":
		return "", "no_email"
	case !d.Lets(l.own):
		return "", "closed"
	}

	return ByLink, ""
}

// Way is how a contact answers about something of an area now: ByPortal, ByLink, or empty. Its e-mail is where that goes.
func (d Door) Way(l *Listener, area string) (way, email string) {
	way, _ = d.way(l, area)
	if way == ByLink {
		return way, l.own
	}

	return way, l.Email
}

// Listeners returns the contacts of a client, or only some of them, the main one first. tx is of the system.
func Listeners(ctx context.Context, tx *sql.Tx, tenant, client string, contacts ...string) ([]*Listener, error) {
	links, err := guest.PolicyEnabledTx(ctx, tx, tenant, client)
	if err != nil {
		return nil, err
	}
	off, err := messages.Off(ctx, tx, tenant)
	if err != nil {
		return nil, err
	}
	announces, err := ShowsAnnouncements(ctx, tx, tenant)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT k.id::text, k.display_name, COALESCE(r.job_title, ''), COALESCE(u.preferred_locale, k.locale, t.default_locale), COALESCE(k.primary_email, ''), COALESCE(u.email, ''),
			COALESCE(m.id::text, ''), COALESCE(m.user_id::text, ''), COALESCE(m.status = 'suspended', FALSE), r.is_primary,
			EXISTS (SELECT 1 FROM core.review_approvers v WHERE v.tenant_id = r.tenant_id AND v.party_id = c.id AND v.contact_id = k.id),
			ARRAY_TO_STRING(ARRAY(SELECT area FROM UNNEST(a.areas) area WHERE (
				SELECT v.enabled FROM core.portal_policy_values v
				WHERE v.tenant_id = r.tenant_id AND v.policy_key = 'core.portal.' || area AND (v.party_id = c.id OR v.party_id IS NULL)
				ORDER BY v.party_id IS NULL LIMIT 1)), ' '),
			ARRAY_TO_STRING(ARRAY(SELECT area FROM UNNEST($4::text[]) area WHERE (
				SELECT v.enabled FROM core.portal_policy_values v
				WHERE v.tenant_id = r.tenant_id AND v.policy_key = 'core.portal.' || area AND (v.party_id = c.id OR v.party_id IS NULL)
				ORDER BY v.party_id IS NULL LIMIT 1)), ' '),
			ARRAY_TO_STRING(ARRAY(SELECT s.kind || '=' || s.state FROM core.contact_mails s WHERE s.tenant_id = r.tenant_id AND s.contact_id = k.id), ' ')
		FROM core.party_relationships r
		JOIN core.tenants t ON t.id = r.tenant_id
		JOIN core.parties c ON c.tenant_id = r.tenant_id AND c.id = r.target_party_id AND c.deleted_at IS NULL AND c.status = 'active'
		JOIN core.parties k ON k.tenant_id = r.tenant_id AND k.id = r.source_party_id AND k.deleted_at IS NULL
		LEFT JOIN core.portal_accesses a ON a.tenant_id = r.tenant_id AND a.party_id = c.id AND a.contact_id = k.id
		LEFT JOIN core.memberships m ON m.tenant_id = a.tenant_id AND m.id = a.membership_id AND m.status IN ('active', 'suspended') AND m.deleted_at IS NULL
		LEFT JOIN core.users u ON u.id = m.user_id
		WHERE r.tenant_id = $1 AND r.target_party_id = $2 AND r.relation_type = 'contact_of' AND (CARDINALITY($3::uuid[]) = 0 OR k.id = ANY($3::uuid[]))
		ORDER BY r.is_primary DESC, LOWER(k.display_name), k.id`, tenant, client, append([]string{}, contacts...), auth.PortalAreas)

	return sdk.Collect(rows, err, func(row sdk.Scanner, one **Listener) error {
		l := &Listener{Links: links, off: off, announces: announces, states: map[Kind]MailState{}}
		*one = l
		var account, areas, opened, states string
		if err := row.Scan(&l.ID, &l.Name, &l.JobTitle, &l.Locale, &l.own, &account, &l.Membership, &l.User, &l.Suspended, &l.Main, &l.Approver, &areas, &opened, &states); err != nil {
			return err
		}
		l.Areas, l.opened, l.Email = strings.Fields(areas), strings.Fields(opened), cmp.Or(account, l.own)
		if l.Suspended {
			l.Membership, l.User, l.Areas = "", "", nil
		}
		for _, one := range strings.Fields(states) {
			kind, state, _ := strings.Cut(one, "=")
			l.states[Kind(kind)] = MailState(state)
		}

		return nil
	})
}

// Heard is something for the contacts of a client to hear of.
type Heard struct {
	Client      string
	Kind        Kind
	Event       string
	Key, Record string
	// To are the contacts, or nil for every one who sees Area in the portal.
	To   []string
	Area string
	// Sending is what waits for an answer, and Files what somebody showed.
	Sending string
	Files   []string
	// By is the membership of who asked for a reminder. It goes at once.
	By string
	// Quiet leaves it only in the bell.
	Quiet bool
}

// Tell leaves a notice for each contact, in the transaction of what happened. What it is about is read again, as them, when
// they look and when the e-mail goes, so that nobody hears of what somebody took back meanwhile.
func Tell(ctx context.Context, tx *sql.Tx, tenant string, h Heard) error {
	return rls.AsSystem(ctx, tx, func() error {
		all, err := Listeners(ctx, tx, tenant, h.Client, h.To...)
		if err != nil {
			return err
		}
		for _, l := range all {
			if !slices.Contains(l.Kinds(), h.Kind) || h.Kind.joins() && !l.Sees(h.Area) {
				continue
			}
			if err := tellOne(ctx, tx, tenant, l, h); err != nil {
				return err
			}
			if l.Membership != "" {
				if err := live.Tell(ctx, tx, tenant, live.ToMember(l.Membership)); err != nil {
					return err
				}
			}
		}

		return nil
	})
}

func tellOne(ctx context.Context, tx *sql.Tx, tenant string, l *Listener, h Heard) error {
	wait := LetterWait
	if h.Kind == Reminder {
		wait = 0
	}
	mails := l.Mails(h.Kind) && !h.Quiet
	if h.Kind.joins() { // The same about the same record is one notice until they read it.
		var id string
		err := tx.QueryRowContext(ctx, `
			UPDATE core.contact_notices SET happened_at = NOW(), files = files || $7::uuid[], mail_tries = 0, mail_failed = NULL,
				mail_at = CASE WHEN $8 THEN COALESCE(mail_at, NOW() + make_interval(secs => $9)) END
			WHERE id = (SELECT id FROM core.contact_notices
				WHERE tenant_id = $1 AND party_id = $2 AND contact_id = $3 AND event = $4 AND record_key = $5 AND record_id = $6 AND read_at IS NULL
				ORDER BY happened_at DESC LIMIT 1 FOR UPDATE)
			RETURNING id::text`,
			tenant, h.Client, l.ID, h.Event, h.Key, h.Record, append([]string{}, h.Files...), mails, wait.Seconds()).Scan(&id)
		if err == nil {
			return enqueue(ctx, tx, tenant, l, h.Kind, id)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	id := sdk.NewID()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO core.contact_notices (id, tenant_id, party_id, contact_id, kind, event, record_key, record_id, sending_id, files, asked_by, mail_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, '')::uuid, $10::uuid[], NULLIF($11, '')::uuid, CASE WHEN $12 THEN NOW() + make_interval(secs => $13) END)`,
		id, tenant, h.Client, l.ID, string(h.Kind), h.Event, h.Key, h.Record, h.Sending, append([]string{}, h.Files...), h.By, mails, wait.Seconds()); err != nil {
		return err
	}

	return enqueue(ctx, tx, tenant, l, h.Kind, id)
}

// enqueue leaves it for the browsers of who has an account. A kind has the same name there (EM-98).
func enqueue(ctx context.Context, tx *sql.Tx, tenant string, l *Listener, kind Kind, id string) error {
	return push.Enqueue(ctx, tx, tenant, l.Membership, string(kind), push.OfContact, id, time.Now().Add(push.Wait))
}

// Choice is what a page says about a kind for one contact.
type Choice struct {
	Kind  Kind      `json:"kind"`
	State MailState `json:"state"`
	// Off says that the agency sends it to nobody.
	Off bool `json:"off"`
}

// Choices are those of a contact.
func (l *Listener) Choices() []Choice {
	all := []Choice{}
	for _, kind := range l.Kinds() {
		all = append(all, Choice{kind, l.State(kind), l.Off(kind)})
	}

	return all
}

// Receives is what the tab of the contacts says about the e-mails of one.
type Receives struct {
	Email     string   `json:"email"`
	Suspended bool     `json:"suspended"`
	Account   bool     `json:"account"`
	Choices   []Choice `json:"choices"`
}

// Receiving returns that of every contact of a client that p sees, by their ID.
func (s *Store) Receiving(ctx context.Context, p *auth.Principal, client string) (all map[string]Receives, err error) {
	all = map[string]Receives{}
	err = s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if name, err := NameOf(ctx, tx, p, client); err != nil || name == "" {
			return errors.Join(err, missing(name))
		}

		return rls.AsSystem(ctx, tx, func() error {
			found, err := Listeners(ctx, tx, p.TenantID, client)
			for _, l := range found {
				all[l.ID] = Receives{l.Email, l.Suspended, l.Membership != "", l.Choices()}
			}

			return err
		})
	})

	return all, err
}

// SetMail chooses for a contact, as the agency. What the person turned off themselves stays off.
func (s *Store) SetMail(ctx context.Context, p *auth.Principal, client, contact string, kind Kind, on bool, ip string) error {
	if !slices.Contains(Kinds, kind) {
		return auth.ErrNotFound
	}

	return s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := clients.FindContact(ctx, tx, p, client, contact); err != nil {
			return err
		}

		return rls.AsSystem(ctx, tx, func() error {
			state := MailOff
			if on {
				state = MailOn
			}
			changed, err := tx.ExecContext(ctx, choose+` WHERE contact_mails.state <> 'refused'`, p.TenantID, contact, []string{string(kind)}, string(state))
			if err != nil {
				return err
			}
			if count, err := changed.RowsAffected(); err != nil || count == 0 {
				return errors.Join(err, wrong("form", "core.portal_access.mail_refused", nil))
			}

			return auth.AuditChange(ctx, tx, p, "core.portal.mail_chosen", "party", contact, ip, map[string]any{"client_id": client, "kind": string(kind), "on": on})
		})
	})
}

const choose = `
	INSERT INTO core.contact_mails (tenant_id, contact_id, kind, state) SELECT $1, $2, kind, $4 FROM UNNEST($3::text[]) kind
	ON CONFLICT (tenant_id, contact_id, kind) DO UPDATE SET state = EXCLUDED.state, updated_at = NOW()`

// chooseOwn is the choice of the person themselves, which wins over that of the agency. tx is of the system.
func chooseOwn(ctx context.Context, tx *sql.Tx, tenant, contact, ip string, on bool, kinds ...Kind) error {
	some := []string{}
	for _, kind := range kinds {
		if !slices.Contains(Kinds, kind) {
			return sdk.ErrNotFound
		}
		some = append(some, string(kind))
	}
	state := MailRefused
	if on {
		state = MailOn
	}
	if _, err := tx.ExecContext(ctx, choose, tenant, contact, some, string(state)); err != nil {
		return err
	}

	return auth.Audit(ctx, tx, tenant, "", "core.portal.own_mail_chosen", "party", contact, ip)
}

// Own returns the choices of a contact who is in the portal.
func (s *Store) Own(ctx context.Context, p *auth.Principal) (all []Choice, err error) {
	all = []Choice{}
	err = rls.WithSystemTx(ctx, s.DB, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		found, err := Listeners(ctx, tx, p.TenantID, p.PartyID, p.ContactID)
		if len(found) == 1 {
			all = found[0].Choices()
		}

		return err
	})

	return all, err
}

// ChooseOwn is what a contact in the portal chose about a kind.
func (s *Store) ChooseOwn(ctx context.Context, p *auth.Principal, kind Kind, on bool, ip string) error {
	if p.IsPreview || p.ActorType != sdk.ActorClientUser || p.ContactID == "" {
		return sdk.ErrNotFound
	}

	return rls.WithSystemTx(ctx, s.DB, p.TenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		return chooseOwn(ctx, tx, p.TenantID, p.ContactID, ip, on, kind)
	})
}

// MailLink makes the link that goes at the end of an e-mail, and returns its token, which the database does not have. tx is of
// the system.
func MailLink(ctx context.Context, tx *sql.Tx, tenant, contact string) (string, error) {
	raw, hash, err := auth.GenerateOpaqueToken(32)
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO core.contact_mail_links (token_hash, tenant_id, contact_id) VALUES ($1, $2, $3)`, hash, tenant, contact)

	return raw, err
}

// Reached is who a link of an e-mail is of. Hint is their address with most of it hidden.
type Reached struct {
	Hint    string
	Choices []Choice
	contact string
}

// Reached returns the choices that a link opens, or sdk.ErrNotFound. They are those of every client of the person. It changes nothing.
func (s *Store) Reached(ctx context.Context, tenant, token string) (one Reached, err error) {
	err = rls.WithSystemTx(ctx, s.DB, tenant, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		one, err = s.reached(ctx, tx, tenant, token)

		return err
	})

	return one, err
}

func (s *Store) reached(ctx context.Context, tx *sql.Tx, tenant, token string) (one Reached, err error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT l.contact_id::text, r.target_party_id::text FROM core.contact_mail_links l
		JOIN core.party_relationships r ON r.tenant_id = l.tenant_id AND r.source_party_id = l.contact_id AND r.relation_type = 'contact_of'
		WHERE l.tenant_id = $1 AND l.token_hash = $2 ORDER BY r.target_party_id`, tenant, auth.HashToken(token))
	type of struct{ contact, client string }
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, o *of) error { return row.Scan(&o.contact, &o.client) })
	if err != nil {
		return one, err
	}
	for _, o := range all {
		found, err := Listeners(ctx, tx, tenant, o.client, o.contact)
		if err != nil {
			return one, err
		}
		for _, l := range found {
			if !s.Door.Lets(l.Email) {
				continue
			}
			one.contact = l.ID
			if one.Hint == "" {
				one.Hint = guest.Masked(l.Email)
			}
			for _, choice := range l.Choices() {
				if !slices.ContainsFunc(one.Choices, func(c Choice) bool { return c.Kind == choice.Kind }) {
					one.Choices = append(one.Choices, choice)
				}
			}
		}
	}
	if len(one.Choices) == 0 {
		return Reached{}, sdk.ErrNotFound
	}
	slices.SortFunc(one.Choices, func(a, b Choice) int { return slices.Index(Kinds, a.Kind) - slices.Index(Kinds, b.Kind) })

	return one, nil
}

// ChooseByLink is what somebody with a link of an e-mail chose. Without a kind it is about all of them.
func (s *Store) ChooseByLink(ctx context.Context, tenant, token string, kind Kind, on bool, ip string) error {
	return rls.WithSystemTx(ctx, s.DB, tenant, nil, func(ctx context.Context, tx *sql.Tx) error {
		one, err := s.reached(ctx, tx, tenant, token)
		if err != nil {
			return err
		}
		kinds := []Kind{kind}
		if kind == "" {
			if on {
				return sdk.ErrNotFound
			}
			kinds = Kinds
		}

		return chooseOwn(ctx, tx, tenant, one.contact, ip, on, kinds...)
	})
}

// Midnight is when the day of a time started, on its own clock.
func Midnight(at time.Time) time.Time {
	return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, at.Location())
}

// TidyNotices deletes what is too old. tx is of the system.
func TidyNotices(ctx context.Context, tx *sql.Tx, tenant string, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM core.contact_notices WHERE tenant_id = $1 AND happened_at < $2`, tenant, now.AddDate(0, 0, -KeptDays)); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM core.contact_mail_links WHERE tenant_id = $1 AND created_at < $2`, tenant, now.AddDate(0, 0, -linkDays))

	return err
}

// Mailed is how the last e-mail about a sending reached somebody.
type Mailed struct {
	// State is soon, late, sent, refused, failed, or empty for one that did not have to go.
	State string
	// At is when it went.
	At time.Time
}

// The states of an e-mail about a sending.
const (
	MailSoon    = "soon"    // It waits for its time.
	MailLate    = "late"    // It failed, and the system tries again.
	MailSent    = "sent"    // The server of the provider took it. Nobody knows more.
	MailBounced = "refused" // The server does not take the address.
	MailFailed  = "failed"  // It failed too many times.
)

// Mailings are the e-mails about something that waits for an answer.
type Mailings struct {
	To map[string]Mailed
	// Reminded is when a reminder went last, asked by somebody or on its own, or zero.
	Reminded time.Time
}

// MailingsOf returns those of a sending, by the ID of the contact. tx is of the system.
func MailingsOf(ctx context.Context, tx *sql.Tx, tenant, sending string) (all Mailings, err error) {
	all.To = map[string]Mailed{}
	type letter struct {
		contact, kind, failed string
		at                    time.Time
		waits, mailed         sql.NullTime
		tries                 int
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT contact_id::text, kind, COALESCE(mail_failed, ''), happened_at, mail_at, mailed_at, mail_tries FROM core.contact_notices
		WHERE tenant_id = $1 AND sending_id = $2 ORDER BY happened_at, id`, tenant, sending)
	letters, err := sdk.Collect(rows, err, func(row sdk.Scanner, l *letter) error {
		return row.Scan(&l.contact, &l.kind, &l.failed, &l.at, &l.waits, &l.mailed, &l.tries)
	})
	for _, l := range letters {
		if l.kind == string(Reminder) {
			all.Reminded = l.at
		}
		switch {
		case l.failed != "":
			all.To[l.contact] = Mailed{State: l.failed}
		case l.waits.Valid && l.tries > 0:
			all.To[l.contact] = Mailed{State: MailLate}
		case l.waits.Valid:
			all.To[l.contact] = Mailed{State: MailSoon}
		case l.mailed.Valid:
			all.To[l.contact] = Mailed{MailSent, l.mailed.Time}
		}
	}

	return all, err
}

// SendAgain tries once more an e-mail that the server refused. tx is of the system.
func SendAgain(ctx context.Context, tx *sql.Tx, tenant, sending, contact string) error {
	changed, err := tx.ExecContext(ctx, `
		UPDATE core.contact_notices SET mail_at = NOW(), mail_tries = 0, mail_failed = NULL
		WHERE tenant_id = $1 AND sending_id = $2 AND contact_id = $3 AND mail_failed IS NOT NULL`, tenant, sending, contact)
	if err != nil {
		return err
	}
	if count, err := changed.RowsAffected(); err != nil || count > 0 {
		return err
	}

	return sdk.ErrNotFound
}
