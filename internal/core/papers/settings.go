package papers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has how an agency gets its documents signed (EM-111): whether people sign by a link, who else signs besides the
// client, and where somebody types a code from their e-mail.

// MaxPhrase is the longest phrase that a person accepts, in characters.
const MaxPhrase = 500

// The choices of [Signing].
var (
	RemindEvery = []int{0, 3, 7}
	SignDays    = []int{7, 15, 30}
)

// SignSettings is how an agency gets its documents signed.
type SignSettings struct {
	// Enabled lets the team send links. Until an agency turns it on, nobody signs here.
	Enabled bool `json:"enabled"`
	// Agency and Witness say who else signs a document in which nobody chose it.
	Agency  bool `json:"agency"`
	Witness bool `json:"witness"`
	// Phrase is what a person accepts, or empty for the usual one.
	Phrase string `json:"phrase"`
	// Remind is after how many days an e-mail goes again, or zero for never, and Days for how long a link works.
	Remind int `json:"remind"`
	Days   int `json:"days"`
	// Visits keeps when the page of a link was open, and Opens puts an image in the e-mails, which says that somebody saw them.
	Visits bool `json:"visits"`
	Opens  bool `json:"opens"`
	Codes
}

// Codes are where somebody without an account types a code from their e-mail.
type Codes struct {
	Open  bool `json:"codeOpen"`
	Sign  bool `json:"codeSign"`
	Piece bool `json:"codePiece"`
}

func usualSigning() SignSettings {
	return SignSettings{Remind: 3, Days: 15, Visits: true, Opens: true, Codes: Codes{Piece: true}}
}

// SignSettingsOf returns the choices of an agency.
func SignSettingsOf(ctx context.Context, tx *sql.Tx, tenant string) (s SignSettings, err error) {
	s = usualSigning()
	err = rls.AsSystem(ctx, tx, func() error {
		err := tx.QueryRowContext(ctx, `
			SELECT enabled, agency, witness, phrase, remind_every, days, visits, opens, code_open, code_sign, code_piece FROM core.sign_settings WHERE tenant_id = $1`, tenant).
			Scan(&s.Enabled, &s.Agency, &s.Witness, &s.Phrase, &s.Remind, &s.Days, &s.Visits, &s.Opens, &s.Open, &s.Sign, &s.Piece)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}

		return err
	})

	return s, err
}

// SignSettings returns the choices of the agency of a person.
func (s Store) SignSettings(ctx context.Context, p *auth.Principal) (now SignSettings, err error) {
	err = rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), s.DB, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		now, err = SignSettingsOf(ctx, tx, p.TenantID)

		return err
	})

	return now, err
}

// SaveSignSettings changes the choices of an agency, for who manages it. change receives those of now.
func (s Store) SaveSignSettings(ctx context.Context, p *auth.Principal, ip string, change func(now *SignSettings)) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), s.DB, nil, func(ctx context.Context, tx *sql.Tx) error {
		if err := auth.LockSettings(ctx, tx, p); err != nil {
			return err
		}
		before, err := SignSettingsOf(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		now := before
		change(&now)
		now.Phrase = strings.TrimSpace(now.Phrase)
		switch {
		case utf8.RuneCountInString(now.Phrase) > MaxPhrase:
			return &sdk.FieldError{Field: "phrase", Key: "core.form.too_long", Values: map[string]any{"max": MaxPhrase}}
		case !slices.Contains(RemindEvery, now.Remind):
			return &sdk.FieldError{Field: "remind", Key: "core.form.choose"}
		case !slices.Contains(SignDays, now.Days):
			return &sdk.FieldError{Field: "days", Key: "core.form.choose"}
		case now == before:
			return nil
		}
		if err := rls.AsSystem(ctx, tx, func() error {
			_, err := tx.ExecContext(ctx, `
				INSERT INTO core.sign_settings (tenant_id, enabled, agency, witness, phrase, remind_every, days, visits, opens, code_open, code_sign, code_piece, updated_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
				ON CONFLICT (tenant_id) DO UPDATE SET enabled = $2, agency = $3, witness = $4, phrase = $5, remind_every = $6, days = $7, visits = $8, opens = $9,
					code_open = $10, code_sign = $11, code_piece = $12, updated_by = $13, updated_at = NOW()`,
				p.TenantID, now.Enabled, now.Agency, now.Witness, now.Phrase, now.Remind, now.Days, now.Visits, now.Opens, now.Open, now.Sign, now.Piece, p.UserID)

			return err
		}); err != nil {
			return fmt.Errorf("papers: save how people sign: %w", err)
		}
		from, err := json.Marshal(before)
		if err != nil {
			return err
		}
		to, err := json.Marshal(now)
		if err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, "core.sign.settings_changed", "tenant", p.TenantID, ip, map[string]any{"signing": auth.Change{From: string(from), To: string(to)}})
	})
}

// Sides says whether somebody chose who signs a record, and then whether the agency does.
func (o Of) Sides(ctx context.Context, tx *sql.Tx) (chosen, agency bool, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		err := tx.QueryRowContext(ctx, `SELECT agency FROM core.paper_sides WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3`, o.Tenant, o.Key, o.ID).Scan(&agency)
		if chosen = err == nil; errors.Is(err, sql.ErrNoRows) {
			return nil
		}

		return err
	})

	return chosen, agency, err
}
