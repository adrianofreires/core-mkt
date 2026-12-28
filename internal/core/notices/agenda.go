package notices

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/timesheet"
	"github.com/adrianofreires/core-mkt/internal/core/workdays"
	"github.com/adrianofreires/core-mkt/sdk"
)

// agency is one whose clock the worker looks at.
type agency struct{ ID, Locale, Today string }

// Agenda does what the clock asks for in every agency: the chores of the modules, the reminders, and the
// summary of the morning. More than one worker may do it at the same time.
func Agenda(ctx context.Context, db *sql.DB, reg *modules.Registry, now time.Time) error {
	var agencies []agency
	if err := rls.WithSchedulerTx(ctx, db, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, default_locale, ($1::timestamptz AT TIME ZONE default_timezone)::date::text FROM core.tenants ORDER BY id`, now)
		agencies, err = sdk.Collect(rows, err, func(row sdk.Scanner, a *agency) error { return row.Scan(&a.ID, &a.Locale, &a.Today) })

		return err
	}); err != nil {
		return fmt.Errorf("notices: find the agencies: %w", err)
	}
	var failed error
	for _, a := range agencies {
		if ctx.Err() != nil {
			break
		}
		// What fails in one does not stop the others.
		failed = errors.Join(failed, chores(ctx, db, reg, a), remind(ctx, db, reg, a, now), timers(ctx, db, reg, a, now), mornings(ctx, db, reg, a, now))
	}

	return failed
}

func chores(ctx context.Context, db *sql.DB, reg *modules.Registry, a agency) error {
	var due []modules.Chore
	if err := rls.WithSystemTx(ctx, db, a.ID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) (err error) {
		due, err = reg.Chores(ctx, tx, modules.Who{Principal: &auth.Principal{TenantID: a.ID}, Locale: a.Locale}, a.Today)

		return err
	}); err != nil {
		return fmt.Errorf("notices: find the chores: %w", err)
	}
	var failed error
	for _, chore := range due {
		if err := rls.WithSystemTx(ctx, db, a.ID, nil, func(ctx context.Context, tx *sql.Tx) error {
			// Whoever set it up may have left since, and the work of the agency goes on.
			p := &auth.Principal{TenantID: a.ID, MembershipID: chore.By, ActorType: sdk.ActorAgencyMember, DataScope: auth.DataScope(sdk.DataScopeAll)}
			if err := tx.QueryRowContext(ctx, `SELECT user_id::text FROM core.memberships WHERE tenant_id = $1 AND id = $2`, a.ID, chore.By).Scan(&p.UserID); err != nil {
				return err
			}

			return rls.InNameOf(ctx, tx, p.ToTenantContext(), func() error {
				return reg.RunChore(ctx, tx, modules.Who{Principal: p, Locale: a.Locale}, a.Today, chore)
			})
		}); err != nil {
			failed = errors.Join(failed, fmt.Errorf("notices: the chore %s of %s: %w", chore.ID, chore.Module, err))
		}
	}

	return failed
}

func remind(ctx context.Context, db *sql.DB, reg *modules.Registry, a agency, now time.Time) error {
	for ctx.Err() == nil {
		if err := remindOne(ctx, db, reg, a, now); errors.Is(err, sql.ErrNoRows) {
			return nil
		} else if err != nil {
			return fmt.Errorf("notices: remind: %w", err)
		}
	}

	return ctx.Err()
}

func remindOne(ctx context.Context, db *sql.DB, reg *modules.Registry, a agency, now time.Time) error {
	return rls.WithSystemTx(ctx, db, a.ID, nil, func(ctx context.Context, tx *sql.Tx) error {
		var id, author, member string
		var notice one
		var mail bool
		if err := tx.QueryRowContext(ctx, `
			SELECT r.id::text, r.author_id::text, r.membership_id::text, COALESCE(r.record_key, ''), COALESCE(r.record_id::text, ''), r.text, r.by_email
			FROM core.reminders r JOIN core.tenants t ON t.id = r.tenant_id
			WHERE r.tenant_id = $1 AND r.sent_at IS NULL AND r.day <= $2::date AND (r.day + r.clock) AT TIME ZONE t.default_timezone <= $3
			ORDER BY r.day, r.clock, r.id LIMIT 1 FOR UPDATE OF r SKIP LOCKED`, a.ID, a.Today, now).
			Scan(&id, &author, &member, &notice.Key, &notice.ID, &notice.Details.Text, &mail); err != nil {
			return err
		}
		people, err := auth.Members(ctx, tx, a.ID, member)
		if err != nil {
			return err
		}
		p := people[member]
		reaches := p != nil
		if reaches && notice.ID != "" {
			found, err := briefsAs(ctx, tx, reg, p, notice.Key, []string{notice.ID})
			if err != nil {
				return err
			}
			_, reaches = found[notice.ID]
		}
		if reaches {
			notice.Kind = Reminder
			if author != member {
				notice.Details.Actors = []string{author}
			}
			if err := write(ctx, tx, p, notice, now); err != nil {
				return err
			}
			if err := live.Tell(ctx, tx, a.ID, live.ToMember(member)); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE core.reminders SET sent_at = $3, mail_at = CASE WHEN $4::boolean THEN $3::timestamptz END WHERE tenant_id = $1 AND id = $2`,
			a.ID, id, now, reaches && mail)

		return err
	})
}

// timers tells whoever has a timer that runs for too long.
func timers(ctx context.Context, db *sql.DB, reg *modules.Registry, a agency, now time.Time) error {
	if err := timesheet.Forgotten(ctx, db, a.ID, now, func(ctx context.Context, tx *sql.Tx, member, key, record string) error {
		people, err := auth.Members(ctx, tx, a.ID, member)
		if err != nil || people[member] == nil {
			return err
		}
		if err := write(ctx, tx, people[member], one{Kind: ForgottenTimer, Key: key, ID: record}, now); err != nil {
			return err
		}

		return live.Tell(ctx, tx, a.ID, live.ToMember(member))
	}); err != nil {
		return fmt.Errorf("notices: find the forgotten timers: %w", err)
	}

	return nil
}

// lateHours is until when a summary is still of the morning, if no worker ran at its hour.
const lateHours = 4

func mornings(ctx context.Context, db *sql.DB, reg *modules.Registry, a agency, now time.Time) error {
	var waiting []string
	var calendar sdk.WorkCalendar
	if err := rls.WithSystemTx(ctx, db, a.ID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) (err error) {
		if calendar, err = workdays.Of(ctx, tx, a.ID); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT m.id::text
			FROM core.memberships m
			JOIN core.tenants t ON t.id = m.tenant_id
			LEFT JOIN core.notification_preferences n ON n.tenant_id = m.tenant_id AND n.membership_id = m.id
			CROSS JOIN LATERAL (SELECT $2::timestamptz AT TIME ZONE t.default_timezone AS at) c
			WHERE m.tenant_id = $1 AND m.actor_type = 'agency_member' AND m.status = 'active' AND m.deleted_at IS NULL
			  AND n.morning_on IS DISTINCT FROM c.at::date
			  AND EXTRACT(HOUR FROM c.at) >= COALESCE(n.morning_hour, $3) AND EXTRACT(HOUR FROM c.at) < COALESCE(n.morning_hour, $3) + $4
			  AND (COALESCE(n.every_day, false) OR $5)
			ORDER BY m.id`, a.ID, now, usual.Hour, lateHours, calendar.Works(a.Today))
		waiting, err = sdk.Collect(rows, err, scanText)

		return err
	}); err != nil {
		return fmt.Errorf("notices: find the mornings: %w", err)
	}
	var failed error
	for _, member := range waiting {
		if err := rls.WithSystemTx(ctx, db, a.ID, nil, func(ctx context.Context, tx *sql.Tx) error {
			return morning(ctx, tx, reg, a, calendar, member, now)
		}); err != nil {
			failed = errors.Join(failed, fmt.Errorf("notices: the morning of %s: %w", member, err))
		}
	}

	return failed
}

func morning(ctx context.Context, tx *sql.Tx, reg *modules.Registry, a agency, calendar sdk.WorkCalendar, member string, now time.Time) error {
	// Only one worker gets past this line, and a crash gives it back.
	claimed, err := tx.ExecContext(ctx, `
		INSERT INTO core.notification_preferences AS n (tenant_id, membership_id, morning_on) VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id, membership_id) DO UPDATE SET morning_on = $3 WHERE n.morning_on IS DISTINCT FROM $3::date`, a.ID, member, a.Today)
	if err != nil {
		return err
	}
	if n, err := claimed.RowsAffected(); err != nil || n == 0 {
		return err
	}
	if err := tidy(ctx, tx, a.ID, member, now); err != nil {
		return err
	}
	people, err := auth.Members(ctx, tx, a.ID, member)
	p := people[member]
	if err != nil || p == nil {
		return err
	}
	if err := lock(ctx, tx, member); err != nil {
		return err
	}
	wants, err := preferences(ctx, tx, p)
	if err != nil || !wants.Morning {
		return err
	}

	var works []modules.DayWork
	if err := rls.AsPerson(ctx, tx, p.ToTenantContext(), func() (err error) {
		works, err = reg.Day(ctx, tx, who(p), sdk.DayQuery{Today: a.Today, Deadlines: deadlines(a.Today, wants, calendar)})

		return err
	}); err != nil {
		return err
	}
	summary, told := one{Kind: Morning, Details: Details{On: a.Today}}, false
	for _, day := range works {
		if work := sum(day, a.Today, wants.Tomorrow); len(work.Items) > 0 {
			summary.Details.Work = append(summary.Details.Work, work)
		}
		for _, item := range day.Deadlines {
			if err := write(ctx, tx, p, one{Kind: string(sdk.NoticeDeadline), Key: day.Key, ID: item.ID, Details: Details{Due: item.Due, On: a.Today}}, now); err != nil {
				return err
			}
			told = true
		}
	}
	// The summary of yesterday is not true any more.
	old, err := tx.ExecContext(ctx, `DELETE FROM core.notifications WHERE tenant_id = $1 AND membership_id = $2 AND kind = $3`, a.ID, member, Morning)
	if err != nil {
		return err
	}
	if gone, err := old.RowsAffected(); err != nil {
		return err
	} else if gone > 0 {
		told = true
	}
	if len(summary.Details.Work) > 0 {
		if err := write(ctx, tx, p, summary, now); err != nil {
			return err
		}
		told = true
	}
	if !told {
		return nil
	}

	return live.Tell(ctx, tx, a.ID, live.ToMember(member))
}

// farthest is how many days without work in a row still count for whoever rests on them.
const farthest = 60

// deadlines are the dates that the person hears of today. Whoever rests on the days without work hears of them
// on the last day before.
func deadlines(today string, wants Preferences, calendar sdk.WorkCalendar) (dates []string) {
	day, _ := time.Parse(time.DateOnly, today) // PostgreSQL wrote it.
	for more := 0; more <= farthest; more++ {
		if more > 0 && (wants.EveryDay || calendar.Works(day.AddDate(0, 0, more).Format(time.DateOnly))) {
			break
		}
		dates = append(dates, day.AddDate(0, 0, more).Format(time.DateOnly))
		if wants.Days > 0 {
			dates = append(dates, day.AddDate(0, 0, wants.Days+more).Format(time.DateOnly))
		}
	}

	return dates
}

func sum(day modules.DayWork, today string, tomorrow bool) Work {
	work := Work{Key: day.Key}
	for _, item := range day.Items {
		switch {
		case item.Due < today:
			work.Late++
		case item.Due == today:
			work.Today++
		case tomorrow:
			work.Tomorrow++
		default:
			continue
		}
		if len(work.Items) < shownLines {
			work.Items = append(work.Items, item)
		}
	}

	return work
}

// tidy deletes what nobody needs any more.
func tidy(ctx context.Context, tx *sql.Tx, tenant, member string, now time.Time) error {
	old := now.AddDate(0, 0, -keptDays)
	if _, err := tx.ExecContext(ctx, `DELETE FROM core.notifications WHERE tenant_id = $1 AND membership_id = $2 AND happened_at < $3`, tenant, member, old); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM core.reminders WHERE tenant_id = $1 AND membership_id = $2 AND sent_at < $3 AND mail_at IS NULL`, tenant, member, old); err != nil {
		return err
	}
	if err := tidyComments(ctx, tx, tenant, now.AddDate(0, 0, -1)); err != nil {
		return err
	}
	if err := timesheet.Tidy(ctx, tx, tenant, now.AddDate(0, 0, -1)); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `
		DELETE FROM core.outbox_events WHERE tenant_id = $1 AND event_name = $2 AND status = 'dispatched' AND created_at < $3`,
		tenant, modules.EventName, now.AddDate(0, 0, -7))

	return err
}

// Mail is a reminder that also goes by e-mail.
type Mail struct {
	Tenant, ID     string
	Email, Locale  string
	Agency, Domain string
	Text, From     string // From is who wrote it, when it was someone else.
	Title, Path    string // Of the record, or empty.
}

const maxMailTries = 5

// Mails sends the e-mails of reminders that are due. Each one is taken before it goes, and tried again some
// minutes later when send fails. Only a crash between the answer of the server of e-mail and the next line
// would send it twice, which nobody can rule out with e-mail.
func Mails(ctx context.Context, db *sql.DB, reg *modules.Registry, now time.Time, send func(context.Context, Mail) error) error {
	var agencies []string
	if err := rls.WithSchedulerTx(ctx, db, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id::text FROM core.tenants ORDER BY id`)
		agencies, err = sdk.Collect(rows, err, scanText)

		return err
	}); err != nil {
		return err
	}
	var failed error
	for _, tenant := range agencies {
		for range 100 {
			mail, err := takeMail(ctx, db, reg, tenant, now)
			if errors.Is(err, sql.ErrNoRows) {
				break
			}
			if err != nil {
				failed = errors.Join(failed, fmt.Errorf("notices: take an e-mail: %w", err))

				break
			}
			if mail.Email != "" {
				if err := send(ctx, mail); err != nil {
					failed = errors.Join(failed, fmt.Errorf("notices: send the reminder %s: %w", mail.ID, err))

					continue
				}
			}
			failed = errors.Join(failed, rls.WithSystemTx(ctx, db, tenant, nil, func(ctx context.Context, tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, `UPDATE core.reminders SET mail_at = NULL WHERE tenant_id = $1 AND id = $2`, tenant, mail.ID)

				return err
			}))
		}
	}

	return failed
}

func takeMail(ctx context.Context, db *sql.DB, reg *modules.Registry, tenant string, now time.Time) (mail Mail, err error) {
	err = rls.WithSystemTx(ctx, db, tenant, nil, func(ctx context.Context, tx *sql.Tx) error {
		var author, member, key, record string
		if err := tx.QueryRowContext(ctx, `
			UPDATE core.reminders SET mail_tries = mail_tries + 1,
				mail_at = CASE WHEN mail_tries + 1 < $3 THEN $2::timestamptz + INTERVAL '5 minutes' * POWER(3, mail_tries) END
			WHERE tenant_id = $1 AND id = (
				SELECT id FROM core.reminders WHERE tenant_id = $1 AND mail_at <= $2 ORDER BY mail_at, id LIMIT 1 FOR UPDATE SKIP LOCKED)
			RETURNING id::text, author_id::text, membership_id::text, COALESCE(record_key, ''), COALESCE(record_id::text, ''), text`,
			tenant, now, maxMailTries).Scan(&mail.ID, &author, &member, &key, &record, &mail.Text); err != nil {
			return err
		}
		mail.Tenant = tenant
		people, err := auth.Members(ctx, tx, tenant, member)
		if err != nil || people[member] == nil {
			return err
		}
		p := people[member]
		if record != "" {
			found, err := briefsAs(ctx, tx, reg, p, key, []string{record})
			if err != nil {
				return err
			}
			brief, sees := found[record]
			if !sees {
				return nil
			}
			mail.Title, mail.Path = brief.Title, pathOf(reg, key, record)
		}
		if err := tx.QueryRowContext(ctx, `
			SELECT t.display_name, t.default_locale, COALESCE(d.hostname, '')
			FROM core.tenants t LEFT JOIN core.tenant_domains d ON d.tenant_id = t.id AND d.id = t.primary_agency_domain_id
			WHERE t.id = $1`, tenant).Scan(&mail.Agency, &mail.Locale, &mail.Domain); err != nil {
			return err
		}
		if author != member {
			if err := tx.QueryRowContext(ctx, `
				SELECT u.full_name FROM core.memberships m JOIN core.users u ON u.id = m.user_id WHERE m.tenant_id = $1 AND m.id = $2`, tenant, author).Scan(&mail.From); err != nil {
				return err
			}
		}
		mail.Email = p.Email
		if p.Locale != "" {
			mail.Locale = p.Locale
		}

		return nil
	})

	return mail, err
}

func pathOf(reg *modules.Registry, key, id string) string {
	if res := reg.Find(key); res != nil && id != "" {
		return "/app/" + res.Path + "/" + id
	}

	return ""
}

func decode(raw []byte) (details Details, err error) {
	err = json.Unmarshal(raw, &details)

	return details, err
}
