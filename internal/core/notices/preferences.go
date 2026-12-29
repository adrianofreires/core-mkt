package notices

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Preferences are what a person chose to receive.
type Preferences struct {
	Repeat bool `json:"repeat"`
	Status bool `json:"status"`
	Due    bool `json:"due"`
	Done   bool `json:"done"`
	// Reply and Comment are about comments. Nobody turns off one that calls them.
	Reply   bool `json:"reply"`
	Comment bool `json:"comment"`
	// Morning also covers the end of projects.
	Morning  bool `json:"morning"`
	Hour     int  `json:"hour"`
	EveryDay bool `json:"every_day"`
	Tomorrow bool `json:"tomorrow"`
	// Days before the end of a project that the person answers for.
	Days int `json:"days"`
	// Those that also go by e-mail (EM-79).
	MailAssigned bool `json:"mail_assigned"`
	MailMention  bool `json:"mail_mention"`
	MailMorning  bool `json:"mail_morning"`
	// MailAnnouncement is about what the agency announces, when whoever wrote it also wanted an e-mail (EM-95).
	MailAnnouncement bool `json:"mail_announcement"`
}

// Hours and Days are the choices of the screen, which the database also checks.
var (
	Hours = []int{6, 7, 8, 9, 10}
	Days  = []int{0, 3, 7, 15, 30}
)

var usual = Preferences{Repeat: true, Status: true, Due: true, Done: true, Reply: true, Comment: true, Morning: true, Hour: 8, Days: 7, MailAnnouncement: true}

func (p Preferences) wants(kind sdk.NoticeKind) bool {
	switch kind {
	case sdk.NoticeRepeat:
		return p.Repeat
	case sdk.NoticeStatus:
		return p.Status
	case sdk.NoticeDue:
		return p.Due
	case sdk.NoticeDone:
		return p.Done
	case Reply:
		return p.Reply
	case Comment:
		return p.Comment
	default:
		return true
	}
}

// mails reports whether a notice also goes by e-mail.
func (p Preferences) mails(kind string) bool {
	switch kind {
	case string(sdk.NoticeAssigned):
		return p.MailAssigned
	case Mention:
		return p.MailMention
	case Morning:
		return p.MailMorning
	default:
		return false
	}
}

func preferences(ctx context.Context, tx *sql.Tx, p *auth.Principal) (found Preferences, err error) {
	err = tx.QueryRowContext(ctx, `
		SELECT on_repeat, on_status, on_due, on_done, on_reply, on_comment, morning, morning_hour, every_day, with_tomorrow, deadline_days,
			mail_assigned, mail_mention, mail_morning, mail_announcement
		FROM core.notification_preferences WHERE tenant_id = $1 AND membership_id = $2`, p.TenantID, p.MembershipID).
		Scan(&found.Repeat, &found.Status, &found.Due, &found.Done, &found.Reply, &found.Comment, &found.Morning, &found.Hour, &found.EveryDay, &found.Tomorrow, &found.Days,
			&found.MailAssigned, &found.MailMention, &found.MailMorning, &found.MailAnnouncement)
	if errors.Is(err, sql.ErrNoRows) {
		return usual, nil
	}

	return found, err
}

// MailsAnnouncements reports whether a person receives announcements by e-mail. tx is of the system.
func MailsAnnouncements(ctx context.Context, tx *sql.Tx, p *auth.Principal) (bool, error) {
	chosen, err := preferences(ctx, tx, p)

	return chosen.MailAnnouncement, err
}

// ReadPreferences returns those of the person.
func ReadPreferences(ctx context.Context, db *sql.DB, p *auth.Principal) (found Preferences, err error) {
	err = as(ctx, db, p, true, func(ctx context.Context, tx *sql.Tx) error {
		found, err = preferences(ctx, tx, p)

		return err
	})

	return found, err
}

// SavePreferences keeps what the person chose.
func SavePreferences(ctx context.Context, db *sql.DB, p *auth.Principal, chosen Preferences) error {
	if !slices.Contains(Hours, chosen.Hour) || !slices.Contains(Days, chosen.Days) {
		return sdk.ErrNotFound
	}

	return as(ctx, db, p, false, func(ctx context.Context, tx *sql.Tx) error { return savePreferences(ctx, tx, p, chosen) })
}

func savePreferences(ctx context.Context, tx *sql.Tx, p *auth.Principal, chosen Preferences) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO core.notification_preferences (tenant_id, membership_id, on_repeat, on_status, on_due, on_done, morning, morning_hour, every_day, with_tomorrow, deadline_days, on_reply, on_comment,
			mail_assigned, mail_mention, mail_morning, mail_announcement)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
		ON CONFLICT (tenant_id, membership_id) DO UPDATE SET on_repeat = $3, on_status = $4, on_due = $5, on_done = $6, morning = $7,
			morning_hour = $8, every_day = $9, with_tomorrow = $10, deadline_days = $11, on_reply = $12, on_comment = $13,
			mail_assigned = $14, mail_mention = $15, mail_morning = $16, mail_announcement = $17`,
		p.TenantID, p.MembershipID, chosen.Repeat, chosen.Status, chosen.Due, chosen.Done, chosen.Morning, chosen.Hour, chosen.EveryDay, chosen.Tomorrow, chosen.Days, chosen.Reply, chosen.Comment,
		chosen.MailAssigned, chosen.MailMention, chosen.MailMorning, chosen.MailAnnouncement)

	return err
}

// TurnOff stops one kind of notice for the person.
func TurnOff(ctx context.Context, db *sql.DB, p *auth.Principal, kind string) error {
	return as(ctx, db, p, false, func(ctx context.Context, tx *sql.Tx) error {
		chosen, err := preferences(ctx, tx, p)
		if err != nil {
			return err
		}
		switch kind {
		case string(sdk.NoticeRepeat):
			chosen.Repeat = false
		case string(sdk.NoticeStatus):
			chosen.Status = false
		case string(sdk.NoticeDue):
			chosen.Due = false
		case string(sdk.NoticeDone):
			chosen.Done = false
		case Reply:
			chosen.Reply = false
		case Comment:
			chosen.Comment = false
		case Morning, string(sdk.NoticeDeadline):
			chosen.Morning = false
		default:
			return sdk.ErrNotFound
		}

		return savePreferences(ctx, tx, p, chosen)
	})
}

// as opens a transaction with the policies of the person who asks.
func as(ctx context.Context, db *sql.DB, p *auth.Principal, readOnly bool, fn rls.TxFunc) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), db, &sql.TxOptions{ReadOnly: readOnly}, fn)
}
