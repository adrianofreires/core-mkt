package auth

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Profile is what a person chose for themselves. It is the same in every agency that they work with.
type Profile struct {
	Name     string `json:"name"`
	Locale   string `json:"locale"`
	TimeZone string `json:"timeZone"`
}

// SaveProfile changes the profile of p, and of nobody else. It returns a [sdk.FieldError] for a value that
// it does not take. also saves the rest of the form, in the same transaction of the system, or is nil.
func (s *SessionStore) SaveProfile(ctx context.Context, p *Principal, profile Profile, ip string, also rls.TxFunc) error {
	profile.Name = strings.TrimSpace(profile.Name)
	switch {
	case !p.isMember():
		return ErrForbidden
	case profile.Name == "":
		return &sdk.FieldError{Field: "name", Key: "core.form.required"}
	case !slices.Contains(i18n.Core().Locales(), profile.Locale):
		return &sdk.FieldError{Field: "locale", Key: "core.form.choose"}
	}

	// The policies let only the system change a user, who may also be of other agencies.
	return rls.WithSystemTx(ctx, s.db, p.TenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		if profile.TimeZone != p.Timezone {
			if err := CheckTimeZone(ctx, tx, profile.TimeZone); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.users SET full_name = $2, preferred_locale = $3, preferred_timezone = $4, updated_at = NOW() WHERE id = $1`,
			p.UserID, profile.Name, profile.Locale, profile.TimeZone); err != nil {
			return fmt.Errorf("auth: save the profile: %w", err)
		}
		if also != nil {
			if err := also(ctx, tx); err != nil {
				return err
			}
		}

		return AuditChange(ctx, tx, p, "core.account.changed", "user", p.UserID, ip, map[string]any{
			"name": Change{p.FullName, profile.Name}, "locale": Change{p.Locale, profile.Locale}, "time_zone": Change{p.Timezone, profile.TimeZone},
		})
	})
}

// ThemeOfDevice follows the light or the dark theme of the device, whichever it has at the time.
const ThemeOfDevice = "system"

// Themes are how a person may see the system. Everyone starts with the first one.
var Themes = []string{"light", "dark", ThemeOfDevice}

// SaveTheme changes how p sees the system, on every device and in every agency.
func (s *SessionStore) SaveTheme(ctx context.Context, p *Principal, theme, ip string) error {
	switch {
	case !p.isMember():
		return ErrForbidden
	case !slices.Contains(Themes, theme):
		return &sdk.FieldError{Field: "theme", Key: "core.form.choose"}
	}

	// The policies let only the system change a user, who may also be of other agencies.
	return rls.WithSystemTx(ctx, s.db, p.TenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE core.users SET preferred_theme = $2, updated_at = NOW() WHERE id = $1`, p.UserID, theme); err != nil {
			return fmt.Errorf("auth: save the theme: %w", err)
		}

		return AuditChange(ctx, tx, p, "core.account.changed", "user", p.UserID, ip, map[string]any{"theme": Change{p.Theme, theme}})
	})
}

// CheckTimeZone refuses a time zone that the database does not know, because the queries about dates use it.
func CheckTimeZone(ctx context.Context, tx *sql.Tx, zone string) error {
	var known bool
	// Names such as "posixrules" or "Factory" are of the system, not of a place.
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM pg_timezone_names WHERE name = $1 AND (name LIKE '%/%' OR name = 'UTC') AND name NOT LIKE 'posix/%')`, zone).Scan(&known); err != nil {
		return err
	}
	if !known {
		return &sdk.FieldError{Field: "timeZone", Key: "core.form.choose"}
	}

	return nil
}
