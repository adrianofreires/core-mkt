package signings

import (
	"cmp"
	"context"
	"database/sql"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has what the team does with the links of a version: it sends them, changes an e-mail, sends one again, and answers
// who asked for another text (EM-111).

// MaxMessage is the longest message of who sends, in characters.
const MaxMessage = 500

// maxMails is how many e-mails the team asks for by hand, for each person in one day.
const maxMails = 5

// Sending is how a version goes to who signs it.
type Sending struct {
	To []To `json:"to"`
	// Order is when the agency signs, such as [AgencyLast].
	Order string `json:"order"`
	// Code asks each person for a code from their e-mail before they sign.
	Code    bool   `json:"code"`
	Until   string `json:"until"`
	Message string `json:"message"`
}

// To is somebody who signs by a link. Whoever is not in the list signs somewhere else.
type To struct {
	Person int    `json:"person"`
	Email  string `json:"email"`
}

// sends reports whether the person may send links of this kind of record. The agency may still have them off.
func (s *Store) sends(tx sdk.Tx, res *modules.Resource) bool {
	return s.Open() && res.Paper.Signing.Send != "" && tx.Can(res.Paper.Signing.Send)
}

// links takes a step about the links, and returns about whom it is.
func (s *Store) links(ctx context.Context, tx sdk.Tx, of papers.Of, now *papers.Signing, step *Step) (names string, err error) {
	raw, who := modules.Core(tx)
	step.Why = strings.TrimSpace(step.Why)

	return names, rls.AsSystem(ctx, raw, func() error {
		settings, err := papers.SignSettingsOf(ctx, raw, of.Tenant)
		if err != nil {
			return err
		}
		if !settings.Enabled {
			return refuse("signing", "core.sign.off", nil)
		}
		if err := lockSigning(ctx, raw, now.ID); err != nil {
			return err
		}
		if step.Kind == sdk.SignSend {
			names, err = s.send(ctx, tx, of, now, step, settings)

			return err
		}
		d, err := sent(ctx, raw, of.Tenant, now.ID)
		if err != nil {
			return err
		}
		if len(step.People) != 1 || step.People[0] < 0 || step.People[0] >= len(now.People) || d == nil || d.closed || now.Refusal() != nil {
			return changed()
		}
		person := step.People[0]
		to := d.to(person)
		if to == nil || now.Standing(person) != nil {
			return changed()
		}
		names = now.People[person].Name
		event := papers.Event{Person: person}
		switch step.Kind {
		case sdk.SignMove:
			email, err := s.address(step.Email)
			if err != nil {
				return refuse("email", err.Error(), nil)
			}
			if email == to.email {
				return refuse("email", "core.sign.same_email", nil)
			}
			if _, err := raw.ExecContext(ctx, `UPDATE core.sign_recipients SET stopped_at = NOW() WHERE tenant_id = $1 AND id = $2`, of.Tenant, to.id); err != nil {
				return err
			}
			event.Kind, event.Why = papers.Moved, to.email+" → "+email
			if err := s.add(ctx, raw, of.Tenant, d, now, To{person, email}, ""); err != nil {
				return err
			}
		case sdk.SignRemind:
			if now.Asks() != nil || !d.turn(now, person) {
				return changed()
			}

			return again(ctx, raw, of.Tenant, to.id, who.Principal.MembershipID)
		case sdk.SignAnswer:
			ask := now.Asks()
			if ask == nil || ask.Person != person {
				return changed()
			}
			if step.Why == "" {
				return refuse("why", "core.form.required", nil)
			}
			if utf8.RuneCountInString(step.Why) > MaxWhy {
				return refuse("why", "core.form.too_long", map[string]any{"max": MaxWhy})
			}
			event.Kind, event.Why = papers.Answered, step.Why
			if err := queue(ctx, raw, of.Tenant, to.id, mailAnswer, step.Why, "", ""); err != nil {
				return err
			}
			if err := s.answers(ctx, raw, of, who.Principal.MembershipID, step.Why); err != nil {
				return err
			}
		}

		return of.Happen(ctx, raw, who.Principal, now.ID, event)
	})
}

// address checks an e-mail, and returns the key of what is wrong as the error.
func (s *Store) address(email string) (string, error) {
	email = strings.TrimSpace(email)
	if at, err := mail.ParseAddress(email); err != nil || at.Address != email || len(email) > 254 {
		return "", problem("core.form.email")
	}
	if !s.Door.Lets(email) { // While the portal is a test.
		return "", problem("core.sign.not_let")
	}

	return email, nil
}

type problem string

func (p problem) Error() string { return string(p) }

// send starts the links of a version, in the place of those that it had.
func (s *Store) send(ctx context.Context, tx sdk.Tx, of papers.Of, now *papers.Signing, step *Step, settings papers.SignSettings) (names string, err error) {
	raw, who := modules.Core(tx)
	what := step.Sending
	if what == nil || now.Refusal() != nil {
		return "", changed()
	}
	day, err := today(ctx, raw, of.Tenant)
	if err != nil {
		return "", err
	}
	what.Message = strings.TrimSpace(what.Message)
	switch {
	case !slices.Contains([]string{AgencyLast, AgencyFirst, Together}, what.Order):
		return "", refuse("order", "core.form.choose", nil)
	case utf8.RuneCountInString(what.Message) > MaxMessage:
		return "", refuse("message", "core.form.too_long", map[string]any{"max": MaxMessage})
	case !isDate(what.Until) || what.Until < day || what.Until > sdk.AddMonths(day, 12*maxWait, 0):
		return "", refuse("until", "core.signing.until_wrong", map[string]any{"years": maxWait})
	}
	here := false // Whether somebody of the agency signs in the system.
	for i, one := range now.People {
		here = here || inHere(one) && now.Standing(i) == nil
	}
	if len(what.To) == 0 && !here {
		return "", refuse("to", "core.sign.nobody", nil)
	}
	said, to := map[int]bool{}, []string{}
	for i, one := range what.To {
		// Someone of the agency signs with their own account, or somewhere else, and never by a link that others may get.
		if one.Person < 0 || one.Person >= len(now.People) || now.Standing(one.Person) != nil || said[one.Person] || now.People[one.Person].Side == papers.Agency {
			return "", changed()
		}
		said[one.Person] = true
		if what.To[i].Email, err = s.address(one.Email); err != nil {
			return "", refuse("email."+strconv.Itoa(one.Person), err.Error(), nil)
		}
		to = append(to, now.People[one.Person].Name)
	}
	if err := closeSendings(ctx, raw, of.Tenant, now.ID); err != nil {
		return "", err
	}
	phrase := settings.Phrase
	if phrase == "" {
		if phrase, err = s.usualPhrase(ctx, raw, of.Tenant); err != nil {
			return "", err
		}
	}
	d := &sending{id: sdk.NewID(), author: who.Principal.MembershipID, order: what.Order}
	if _, err := raw.ExecContext(ctx, `
		INSERT INTO core.sign_sendings (id, tenant_id, signing_id, author_id, ordering, needs_code, phrase, message, expires_on) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		d.id, of.Tenant, now.ID, d.author, d.order, what.Code, phrase, what.Message, what.Until); err != nil {
		return "", err
	}
	if err := of.Happen(ctx, raw, who.Principal, now.ID, papers.Event{Kind: papers.Sent}); err != nil {
		return "", err
	}
	for _, one := range what.To {
		if err := s.add(ctx, raw, of.Tenant, d, now, one, what.Message); err != nil {
			return "", err
		}
	}

	return strings.Join(to, ", "), nil
}

func (s *Store) usualPhrase(ctx context.Context, tx *sql.Tx, tenant string) (string, error) {
	var locale string
	if err := tx.QueryRowContext(ctx, `SELECT default_locale FROM core.tenants WHERE id = $1`, tenant).Scan(&locale); err != nil {
		return "", err
	}

	return s.Reg.Texts().Translate(locale, "core.sign.phrase", nil)
}

// add gives somebody a link, and the e-mail with it when it is their turn.
func (s *Store) add(ctx context.Context, tx *sql.Tx, tenant string, d *sending, now *papers.Signing, to To, message string) error {
	id := sdk.NewID()
	if _, err := tx.ExecContext(ctx, `INSERT INTO core.sign_recipients (id, tenant_id, sending_id, person, email) VALUES ($1, $2, $3, $4, $5)`, id, tenant, d.id, to.Person, to.Email); err != nil {
		return err
	}
	if !d.turn(now, to.Person) || now.Asks() != nil {
		return nil // The e-mail goes when their turn comes.
	}

	return s.invite(ctx, tx, tenant, id, cmp.Or(message, d.message))
}

func closeSendings(ctx context.Context, tx *sql.Tx, tenant, signing string) error {
	_, err := tx.ExecContext(ctx, `UPDATE core.sign_sendings SET closed_at = NOW() WHERE tenant_id = $1 AND signing_id = $2 AND closed_at IS NULL`, tenant, signing)

	return err
}

// again sends the link of somebody once more, because a person of the team asked.
func again(ctx context.Context, tx *sql.Tx, tenant, recipient, member string) error {
	var count int
	var waiting bool
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FILTER (WHERE asked_by IS NOT NULL AND created_at > NOW() - INTERVAL '1 day'), COALESCE(BOOL_OR(mail_at IS NOT NULL), FALSE)
		FROM core.sign_mails WHERE tenant_id = $1 AND recipient_id = $2`, tenant, recipient).Scan(&count, &waiting); err != nil {
		return err
	}
	if waiting {
		return refuse("signing", "core.sign.on_its_way", nil)
	}
	if count >= maxMails {
		return refuse("signing", "core.sign.too_many", nil)
	}

	return queue(ctx, tx, tenant, recipient, mailReminder, "", "", member)
}

// Copy returns the end of a new link of somebody, for who sends it in another way. It is the only time that the link leaves
// the server for the team, and the audit trail says who asked.
func (s *Store) Copy(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string, person int) (path string, err error) {
	raw, _, who := modules.Inside(tx)
	if res.Paper == nil || res.Paper.Signing == nil || !tx.Can(res.Write) || !res.Paper.Sees(tx) || who.Principal.IsPreview || !s.sends(tx, res) {
		return "", sdk.ErrNotFound
	}
	if _, err := res.Paper.Signing.Steps(ctx, tx, id); err != nil { // Whether the person sees the record.
		return "", err
	}
	all, err := ofRecord(tx, res, id).Signings(ctx, raw)
	if err != nil {
		return "", err
	}
	now := current(all)
	if now == nil || person < 0 || person >= len(now.People) {
		return "", changed()
	}

	return path, rls.AsSystem(ctx, raw, func() error {
		d, err := sent(ctx, raw, who.Principal.TenantID, now.ID)
		if err != nil {
			return err
		}
		to := d.to(person)
		if to == nil || d.closed {
			return changed()
		}
		token, err := issue(ctx, raw, who.Principal.TenantID, to.id, true)
		path = Path + "#" + token

		return err
	})
}

// issue makes a link for a recipient. The database keeps only what it takes to know it again. copied
// says that a member of the agency receives it, and not only the e-mail of the person: the proof of the signature says so.
func issue(ctx context.Context, tx *sql.Tx, tenant, recipient string, copied bool) (string, error) {
	token, hash, err := auth.GenerateOpaqueToken(32)
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO core.sign_tokens (token_hash, tenant_id, recipient_id, copied) VALUES ($1, $2, $3, $4)`, hash, tenant, recipient, copied)

	return token, err
}

// follow does what comes after a step: closes the links of a version that is over, sends the copy with the signatures, or gives
// the next ones their turn.
func (s *Store) follow(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string, of papers.Of, last *papers.Signing) error {
	raw, who := modules.Core(tx)

	return rls.AsSystem(ctx, raw, func() error {
		d, err := sent(ctx, raw, of.Tenant, last.ID)
		if err != nil || d == nil || d.closed && !last.Complete() {
			return err
		}
		switch {
		case last.Reopened:
			return closeSendings(ctx, raw, of.Tenant, last.ID)
		case last.Complete():
			// One of the signatures may have been a mistake that somebody corrected, and then everyone receives another copy.
			var have bool
			if err := raw.QueryRowContext(ctx, `
				SELECT EXISTS (SELECT 1 FROM core.signed_copies c WHERE c.tenant_id = $1 AND c.signing_id = $2
					AND c.created_at >= (SELECT MAX(e.created_at) FROM core.signing_events e WHERE e.tenant_id = $1 AND e.signing_id = $2 AND e.kind = 'signed'))`, of.Tenant, last.ID).Scan(&have); err != nil {
				return err
			}
			if !have {
				if err := s.keepCopy(ctx, tx, of, last, d); err != nil {
					return err
				}
			}

			return closeSendings(ctx, raw, of.Tenant, last.ID)
		case last.Refusal() != nil || last.Asks() != nil:
			return nil
		}
		turns := []string{}
		for i, one := range last.People {
			if last.Standing(i) != nil || !d.turn(last, i) {
				continue
			}
			if to := d.to(i); to != nil && len(to.mails) == 0 {
				if err := s.invite(ctx, raw, of.Tenant, to.id, d.message); err != nil {
					return err
				}
			}
			if inHere(one) && one.Member != who.Principal.MembershipID {
				turns = append(turns, one.Member)
			}
		}
		if d.order != AgencyLast && len(last.Events) > 0 && last.Events[len(last.Events)-1].Kind != papers.Sent {
			turns = nil // They heard of it when it was sent.
		}
		if len(turns) == 0 {
			return nil
		}

		return s.tell(ctx, raw, of.Tenant, res, id, "turn", "", turns)
	})
}

// tell leaves a notice to the team. what is one of the texts core.sign.told_*.
func (s *Store) tell(ctx context.Context, tx *sql.Tx, tenant string, res *modules.Resource, id, what, name string, to []string) error {
	return modules.Leave(ctx, tx, tenant, res.Module, modules.Told{Events: []modules.Event{
		{Module: res.Module, Event: sdk.Event{Notice: sdk.NoticeStatus, Kind: res.Kind, ID: id, To: to, Change: &sdk.Change{Label: "core.sign.told_" + what, From: name}}},
	}})
}
