// Package notices tells people what happened, and reminds them of what they asked for (EM-63). The change of
// a record leaves its events in core.outbox_events, and a worker delivers them with [Relay]. Each step is one
// transaction that also marks what it did, so that a crash in the middle neither loses nor repeats a notice.
package notices

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// The kinds that no module tells.
const (
	Morning  = "morning"
	Reminder = "reminder"
	// ForgottenTimer is about a timer that ran for too long.
	ForgottenTimer = "timer"
	// Automation is what a rule of the agency found: see [TellRule].
	Automation = "automation"

	// Those of a comment: it calls the person by name, or everyone; it answers a conversation that they are
	// in; or it is about something that they work on.
	Mention  = "mention"
	Everyone = "everyone"
	Reply    = "reply"
	Comment  = "comment"

	// What a contact of a client did in the portal (EM-90).
	ClientWrote = "client_wrote"
	ClientSent  = "client_sent"

	// The client gave, changed, or took back an access. The notice is about the client, and never names the account (EM-94).
	AccessSent    = "access_sent"
	AccessChanged = "access_changed"
	AccessErased  = "access_erased"

	// The client asked to correct the data of the company (EM-117).
	CompanyAsked = "company_asked"

	// The client wrote, changed, or deleted a channel (EM-143).
	ChannelsChanged = "channels_changed"
)

// commentKinds go from the most important one. Someone receives only the first that they have.
var commentKinds = []sdk.NoticeKind{Mention, Everyone, Reply, Comment}

const (
	// many of the same kind, from one change, become one notice.
	many = 4
	// shownLines are the changes that a notice keeps, the last ones.
	shownLines = 3
	// keptDays is how long a notice lasts.
	keptDays = 90
)

// Details are what a notice has besides its record. They hold IDs and never the name of a record.
type Details struct {
	// Actors are memberships, whoever changed it last first. Nobody for what the Core does.
	Actors []string `json:"actors,omitempty"`
	Lines  []Line   `json:"lines,omitempty"`
	// Changes counts what joined in this notice, also what Lines no longer has.
	Changes int `json:"changes,omitempty"`
	// Records counts those of a notice about many.
	Records int    `json:"records,omitempty"`
	Due     string `json:"due,omitempty"`
	// On is the civil date of a deadline or of a summary.
	On   string `json:"on,omitempty"`
	Work []Work `json:"work,omitempty"`
	Text string `json:"text,omitempty"`
	// Comments are those that the notice is about, the latest last. Their text is never here.
	Comments []string `json:"comments,omitempty"`
	// Hours is for how long a forgotten timer ran, at least.
	Hours int       `json:"hours,omitempty"`
	Rule  *RuleNote `json:"rule,omitempty"`
}

// Line is one change.
type Line struct {
	Actor string `json:"actor,omitempty"`
	sdk.Change
}

// Work is one kind of record in the summary of the morning. Items are the first ones.
type Work struct {
	Key      string        `json:"key"`
	Late     int           `json:"late,omitempty"`
	Today    int           `json:"today,omitempty"`
	Tomorrow int           `json:"tomorrow,omitempty"`
	Items    []sdk.DayItem `json:"items"`
}

// Relay delivers the events that wait, of every agency. More than one worker may do it at the same time.
func Relay(ctx context.Context, db *sql.DB, reg *modules.Registry) error {
	var waiting []string
	if err := rls.WithSchedulerTx(ctx, db, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT DISTINCT o.tenant_id::text FROM core.outbox_events o JOIN core.tenants t ON t.id = o.tenant_id
			WHERE o.status = 'pending' AND o.available_at <= NOW() AND o.event_name = $1`, modules.EventName)
		waiting, err = sdk.Collect(rows, err, scanText)

		return err
	}); err != nil {
		return fmt.Errorf("notices: find the events: %w", err)
	}
	var failed error
	for _, tenant := range waiting {
		for range 200 { // The other agencies wait too.
			more, err := relayOne(ctx, db, reg, tenant)
			failed = errors.Join(failed, err)
			if !more || ctx.Err() != nil {
				break
			}
		}
	}

	return failed
}

func scanText(row sdk.Scanner, text *string) error { return row.Scan(text) }

// relayOne delivers the oldest change that waits. One that fails goes to the end of the line, and gives up
// after a day.
func relayOne(ctx context.Context, db *sql.DB, reg *modules.Registry, tenant string) (more bool, err error) {
	var id string
	err = rls.WithSystemTx(ctx, db, tenant, nil, func(ctx context.Context, tx *sql.Tx) error {
		var payload []byte
		var at time.Time
		if err := tx.QueryRowContext(ctx, `
			SELECT id::text, payload, created_at FROM core.outbox_events
			WHERE tenant_id = $1 AND status = 'pending' AND available_at <= NOW() AND event_name = $2
			ORDER BY created_at, id LIMIT 1 FOR UPDATE SKIP LOCKED`, tenant, modules.EventName).Scan(&id, &payload, &at); err != nil {
			return err
		}
		var told modules.Told
		if err := json.Unmarshal(payload, &told); err != nil {
			return err
		}
		if err := deliver(ctx, tx, reg, tenant, told, at); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			UPDATE core.outbox_events SET status = 'dispatched', attempts = attempts + 1, processed_at = NOW() WHERE tenant_id = $1 AND id = $2`, tenant, id)

		return err
	})
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, sql.ErrNoRows) && id == "":
		return false, nil
	case id == "" || ctx.Err() != nil:
		return false, err
	}
	why := err
	err = rls.WithSystemTx(ctx, db, tenant, nil, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE core.outbox_events SET attempts = attempts + 1, last_error = LEFT($3, 500),
				available_at = NOW() + LEAST(INTERVAL '2 hours', INTERVAL '10 seconds' * POWER(3, attempts)),
				status = CASE WHEN attempts >= 14 THEN 'dead_letter' ELSE 'pending' END
			WHERE tenant_id = $1 AND id = $2 AND status = 'pending'`, tenant, id, why.Error())

		return err
	})

	return err == nil, errors.Join(fmt.Errorf("notices: deliver %s: %w", id, why), err)
}

// one is a notice before it is written.
type one struct {
	Kind    string
	Key, ID string
	Details Details
	// MailAt is when it also goes by e-mail, or nil.
	MailAt *time.Time
}

func deliver(ctx context.Context, tx *sql.Tx, reg *modules.Registry, tenant string, told modules.Told, at time.Time) error {
	to := []string{}
	for _, event := range told.Events {
		to = append(to, event.To...)
	}
	if len(to) == 0 {
		return nil
	}
	if id := told.Events[0].Comment; id != "" {
		if there, err := isThere(ctx, tx, tenant, id); err != nil || !there {
			return err
		}
	}
	people, err := auth.Members(ctx, tx, tenant, to...)
	if err != nil {
		return err
	}
	// Always in the same order, so that two workers never wait for each other.
	ids := slices.Sorted(func(yield func(string) bool) {
		for id := range people {
			if id != told.Actor && !yield(id) {
				return
			}
		}
	})
	for _, id := range ids {
		if err := tellOne(ctx, tx, reg, people[id], told, at); err != nil {
			return err
		}
	}

	return nil
}

func tellOne(ctx context.Context, tx *sql.Tx, reg *modules.Registry, p *auth.Principal, told modules.Told, at time.Time) error {
	if err := lock(ctx, tx, p.MembershipID); err != nil {
		return err
	}
	wants, err := preferences(ctx, tx, p)
	if err != nil {
		return err
	}
	mine := []modules.Event{}
	for _, event := range told.Events {
		if slices.Contains(event.To, p.MembershipID) && (wants.wants(event.Notice) || answered(event.Change)) {
			mine = append(mine, event)
		}
	}
	if mine, err = visible(ctx, tx, reg, p, mine); err != nil {
		return err
	}
	written := false
	for _, notice := range group(mine, told.Actor) {
		if wants.mails(notice.Kind) {
			after := at.Add(letterWait)
			notice.MailAt = &after
		}
		if err := write(ctx, tx, p, notice, at); err != nil {
			return err
		}
		written = true
	}
	if !written {
		return nil
	}

	return live.Tell(ctx, tx, p.TenantID, live.ToMember(p.MembershipID))
}

// lock makes the notices of one person wait for each other, because a change joins the one before.
func lock(ctx context.Context, tx *sql.Tx, member string) error {
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(HASHTEXTEXTENDED('core.notices ' || $1, 0))`, member)

	return err
}

// visible leaves out what the person does not see, and what they silenced.
func visible(ctx context.Context, tx *sql.Tx, reg *modules.Registry, p *auth.Principal, events []modules.Event) ([]modules.Event, error) {
	ids := map[string][]string{}
	for _, event := range events {
		ids[event.Key()] = append(ids[event.Key()], event.ID)
	}
	seen, muted := map[string]map[string]sdk.Brief{}, map[string][]string{}
	for key, some := range ids {
		var err error
		if seen[key], err = briefsAs(ctx, tx, reg, p, key, some); err != nil {
			return nil, err
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT record_id::text FROM core.notification_mutes
			WHERE tenant_id = $1 AND membership_id = $2 AND record_key = $3 AND record_id = ANY($4::uuid[])`, p.TenantID, p.MembershipID, key, some)
		if muted[key], err = sdk.Collect(rows, err, scanText); err != nil {
			return nil, err
		}
	}

	return slices.DeleteFunc(events, func(event modules.Event) bool {
		_, sees := seen[event.Key()][event.ID]

		return !sees || event.Notice != sdk.NoticeAssigned && event.Notice != Mention && slices.Contains(muted[event.Key()], event.ID)
	}), nil
}

// briefsAs names records with the eyes of someone of the team. tx is of the system.
func briefsAs(ctx context.Context, tx *sql.Tx, reg *modules.Registry, p *auth.Principal, key string, ids []string) (found map[string]sdk.Brief, err error) {
	err = rls.AsPerson(ctx, tx, p.ToTenantContext(), func() error {
		found, err = reg.Briefs(ctx, tx, who(p), key, ids)

		return err
	})

	return found, err
}

func who(p *auth.Principal) modules.Who { return modules.Who{Principal: p, Locale: p.Locale} }

// fromClients are those that count how many times the client did it.
var fromClients = []string{ClientWrote, ClientSent, AccessSent, AccessChanged, AccessErased, CompanyAsked, ChannelsChanged}

// group makes the notices of one person from the events of one change.
func group(events []modules.Event, actor string) (notices []one) {
	if len(events) > 0 && events[0].Comment != "" { // A comment is a change of its own.
		first := slices.MinFunc(events, func(a, b modules.Event) int {
			return slices.Index(commentKinds, a.Notice) - slices.Index(commentKinds, b.Notice)
		})

		return []one{{Kind: string(first.Notice), Key: first.Key(), ID: first.ID, Details: Details{Actors: []string{actor}, Comments: []string{first.Comment}}}}
	}
	// Someone who has just received a task, or whose task is done, does not need its other changes.
	covered := map[string]bool{}
	for _, event := range events {
		if event.Notice != sdk.NoticeStatus && event.Notice != sdk.NoticeDue {
			covered[event.Key()+event.ID] = true
		}
	}
	events = slices.DeleteFunc(events, func(event modules.Event) bool {
		return covered[event.Key()+event.ID] && (event.Notice == sdk.NoticeStatus || event.Notice == sdk.NoticeDue)
	})
	type kind struct {
		notice sdk.NoticeKind
		key    string
	}
	count, done := map[kind]map[string]bool{}, map[string]bool{}
	for _, event := range events {
		of := kind{event.Notice, event.Key()}
		if count[of] == nil {
			count[of] = map[string]bool{}
		}
		count[of][event.ID] = true
	}
	for _, event := range events {
		of := kind{event.Notice, event.Key()}
		notice := one{Kind: string(event.Notice), Key: of.key, ID: event.ID}
		if actor != "" {
			notice.Details.Actors = []string{actor}
		}
		if slices.Contains(fromClients, string(event.Notice)) {
			notice.Details.Changes = 1
		}
		if len(count[of]) >= many {
			notice.ID, notice.Details.Records = "", len(count[of])
		} else if event.Change != nil {
			notice.Details.Lines, notice.Details.Changes = []Line{{actor, *event.Change}}, 1
		}
		same := notice.Kind + notice.Key + notice.ID
		if done[same] && event.Change == nil || done[same] && notice.ID == "" {
			continue
		}
		done[same] = true
		notices = append(notices, notice)
	}

	return notices
}

// write joins a change to the notice about the same record that the person has not read, or adds one.
func write(ctx context.Context, tx *sql.Tx, p *auth.Principal, notice one, at time.Time) error {
	if len(notice.Details.Comments) > 0 { // One that somebody deleted and brought back may come twice.
		var had bool
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM core.notifications
				WHERE tenant_id = $1 AND membership_id = $2 AND record_key = $3 AND record_id = $4 AND kind = $5 AND details->'comments' ? $6)`,
			p.TenantID, p.MembershipID, notice.Key, notice.ID, notice.Kind, notice.Details.Comments[0]).Scan(&had); err != nil || had {
			return err
		}
	}
	if with := joins(notice); with != nil {
		var id string
		var raw []byte
		err := tx.QueryRowContext(ctx, `
			SELECT id::text, details FROM core.notifications
			WHERE tenant_id = $1 AND membership_id = $2 AND read_at IS NULL AND kind = ANY($5) AND record_key = $3 AND record_id = $4
			ORDER BY happened_at DESC LIMIT 1 FOR UPDATE`, p.TenantID, p.MembershipID, notice.Key, notice.ID, with).Scan(&id, &raw)
		if err == nil {
			var before Details
			if err := json.Unmarshal(raw, &before); err != nil {
				return err
			}
			for _, actor := range before.Actors {
				if !slices.Contains(notice.Details.Actors, actor) {
					notice.Details.Actors = append(notice.Details.Actors, actor)
				}
			}
			notice.Details.Changes += before.Changes
			notice.Details.Comments = append(before.Comments, notice.Details.Comments...)
			notice.Details.Lines = append(before.Lines, notice.Details.Lines...)
			notice.Details.Lines = notice.Details.Lines[max(0, len(notice.Details.Lines)-shownLines):]
			details, err := json.Marshal(notice.Details)
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `
				UPDATE core.notifications SET kind = $3, details = $4, happened_at = GREATEST(happened_at, $5) WHERE tenant_id = $1 AND id = $2`,
				p.TenantID, id, notice.Kind, string(details), at)
			if err != nil {
				return err
			}

			return enqueue(ctx, tx, p, notice, id, at)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	details, err := json.Marshal(notice.Details)
	if err != nil {
		return err
	}
	id := sdk.NewID()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO core.notifications (id, tenant_id, membership_id, kind, record_key, record_id, details, happened_at, mail_at)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($6, '')::uuid, $7, $8, $9)`,
		id, p.TenantID, p.MembershipID, notice.Kind, notice.Key, notice.ID, string(details), at, notice.MailAt); err != nil {
		return err
	}

	return enqueue(ctx, tx, p, notice, id, at)
}

// joins returns the kinds that a notice becomes one with, or nil.
func joins(notice one) []string {
	changes := []string{string(sdk.NoticeStatus), string(sdk.NoticeDue)}
	switch {
	case notice.ID == "":
	case slices.Contains(changes, notice.Kind):
		return changes
	case notice.Kind == Comment, slices.Contains(fromClients, notice.Kind):
		return []string{notice.Kind}
	}

	return nil
}
