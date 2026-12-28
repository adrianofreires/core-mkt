// Package settings changes what is of the whole agency: its details and its brand.
package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"golang.org/x/text/currency"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/branding"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/picture"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Currencies are those that an agency may work with: the ISO 4217 codes of money in use.
var Currencies = strings.Fields(`
	AED AFN ALL AMD AOA ARS AUD AWG AZN BAM BBD BDT BHD BIF BMD BND BOB BRL BSD BTN BWP BYN BZD CAD CDF
	CHF CLP CNY COP CRC CUP CVE CZK DJF DKK DOP DZD EGP ERN ETB EUR FJD FKP GBP GEL GHS GIP GMD GNF GTQ
	GYD HKD HNL HTG HUF IDR ILS INR IQD IRR ISK JMD JOD JPY KES KGS KHR KMF KPW KRW KWD KYD KZT LAK LBP
	LKR LRD LSL LYD MAD MDL MGA MKD MMK MNT MOP MRU MUR MVR MWK MXN MYR MZN NAD NGN NIO NOK NPR NZD OMR
	PAB PEN PGK PHP PKR PLN PYG QAR RON RSD RUB RWF SAR SBD SCR SDG SEK SGD SHP SOS SRD SSP STN SYP SZL
	THB TJS TMT TND TOP TRY TTD TWD TZS UAH UGX USD UYU UZS VES VND VUV WST XAF XCD XOF XPF YER ZAR ZMW`)

// Agency is what an agency says of itself.
type Agency struct {
	Name string `json:"name"`
	// Country is ISO 3166-1 alpha-2, or empty.
	Country  string `json:"country"`
	TimeZone string `json:"timeZone"`
	// Locale is the language of whoever has not chosen one.
	Locale   string `json:"locale"`
	Currency string `json:"currency"`
	// WorkDays are the days of the week with work, from 0 on Monday to 6 on Sunday.
	WorkDays []int `json:"workDays"`
	// LongDay is after how many hours in one day the screen asks whether they are right, or 0 to never ask.
	LongDay int `json:"longDay"`
}

// ShortestLongDay and LongestLongDay are between which hours an agency chooses.
const (
	ShortestLongDay = 8
	LongestLongDay  = 16
)

func (a Agency) same(b Agency) bool {
	return a.Name == b.Name && a.Country == b.Country && a.TimeZone == b.TimeZone && a.Locale == b.Locale && a.Currency == b.Currency &&
		slices.Equal(a.WorkDays, b.WorkDays) && a.LongDay == b.LongDay
}

// Store reads and changes the settings of an agency. The caller checks CanManageAgency.
type Store struct{ db *sql.DB }

// NewStore returns a store that logs in as erp_app.
func NewStore(db *sql.DB) *Store { return &Store{db} }

func (s *Store) asMember(ctx context.Context, p *auth.Principal, fn rls.TxFunc) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), s.db, nil, fn)
}

// Agency returns the details of the agency.
func (s *Store) Agency(ctx context.Context, p *auth.Principal) (a Agency, err error) {
	err = s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) error { return a.read(ctx, tx, p) })

	return a, err
}

func (a *Agency) read(ctx context.Context, tx *sql.Tx, p *auth.Principal) error {
	var week string
	if err := tx.QueryRowContext(ctx, `
		SELECT display_name, COALESCE(country_code, ''), default_timezone, default_locale, default_currency, to_json(work_days)::text, long_day_hours
		FROM core.tenants WHERE id = $1`, p.TenantID).Scan(&a.Name, &a.Country, &a.TimeZone, &a.Locale, &a.Currency, &week, &a.LongDay); err != nil {
		return err
	}

	return json.Unmarshal([]byte(week), &a.WorkDays)
}

func (a *Agency) check(ctx context.Context, tx *sql.Tx, before Agency) error {
	refuse := func(field, key string) error { return &sdk.FieldError{Field: field, Key: key} }
	switch _, err := currency.ParseISO(a.Currency); {
	case a.Name == "":
		return refuse("name", "core.form.required")
	case a.Country != "" && !slices.Contains(clients.Countries, a.Country):
		return refuse("country", "core.form.choose")
	case !slices.Contains(i18n.Core().Locales(), a.Locale):
		return refuse("locale", "core.form.choose")
	// An operator may have created the agency with another one.
	case a.Currency != before.Currency && (err != nil || !slices.Contains(Currencies, a.Currency)):
		return refuse("currency", "core.form.choose")
	case len(a.WorkDays) == 0:
		return refuse("workDays", "core.settings.work_days_missing")
	case a.WorkDays[0] < 0 || a.WorkDays[len(a.WorkDays)-1] > 6:
		return refuse("workDays", "core.form.choose")
	case a.LongDay != before.LongDay && a.LongDay != 0 && (a.LongDay < ShortestLongDay || a.LongDay > LongestLongDay):
		return refuse("longDay", "core.form.choose")
	case a.TimeZone != before.TimeZone:
		return auth.CheckTimeZone(ctx, tx, a.TimeZone)
	}

	return nil
}

// SaveAgency changes the details of the agency. It returns a [sdk.FieldError] for a value that it does not
// take, and auth.ErrForbidden when p may no longer do it.
func (s *Store) SaveAgency(ctx context.Context, p *auth.Principal, a Agency, ip string) error {
	a.Name = strings.TrimSpace(a.Name)
	a.WorkDays = slices.Compact(slices.Sorted(slices.Values(a.WorkDays)))

	return s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := auth.LockSettings(ctx, tx, p); err != nil {
			return err
		}
		var before Agency
		if err := before.read(ctx, tx, p); err != nil {
			return err
		}
		if err := a.check(ctx, tx, before); err != nil || a.same(before) {
			return err
		}
		week, err := json.Marshal(a.WorkDays)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.tenants SET display_name = $2, country_code = NULLIF($3, ''), default_timezone = $4, default_locale = $5,
				default_currency = $6, work_days = ARRAY(SELECT jsonb_array_elements_text($7::jsonb)::smallint), long_day_hours = $8, updated_at = NOW()
			WHERE id = $1`, p.TenantID, a.Name, a.Country, a.TimeZone, a.Locale, a.Currency, string(week), a.LongDay); err != nil {
			return err
		}
		changes := map[string]any{}
		for _, one := range []struct{ field, from, to string }{
			{"name", before.Name, a.Name}, {"country", before.Country, a.Country}, {"time_zone", before.TimeZone, a.TimeZone},
			{"locale", before.Locale, a.Locale}, {"currency", before.Currency, a.Currency},
		} {
			if one.from != one.to {
				changes[one.field] = auth.Change{From: one.from, To: one.to}
			}
		}
		if !slices.Equal(before.WorkDays, a.WorkDays) {
			changes["work_days"] = map[string]any{"from": before.WorkDays, "to": a.WorkDays}
		}
		if before.LongDay != a.LongDay {
			changes["long_day_hours"] = map[string]any{"from": before.LongDay, "to": a.LongDay}
		}

		return auth.AuditChange(ctx, tx, p, "core.agency.changed", "tenant", p.TenantID, ip, changes)
	})
}

// BrandChange is what someone chose for the brand.
type BrandChange struct {
	// Color is a color such as #0F6B5C, or empty for the neutral one.
	Color string
	// Logo is the file of a new symbol, or nil to keep the one that is there. RemoveLogo takes it away.
	Logo       io.Reader
	RemoveLogo bool
}

// SaveBrand changes the brand of the agency. It returns a [sdk.FieldError] for a color that is not one,
// picture.ErrInvalid for a file that is not an image, and auth.ErrForbidden.
func (s *Store) SaveBrand(ctx context.Context, p *auth.Principal, change BrandChange, ip string) error {
	var color string
	if change.Color != "" {
		palette, err := branding.DeriveAccent(change.Color)
		if err != nil {
			return &sdk.FieldError{Field: "color", Key: "core.brand.color_invalid"}
		}
		color = palette.InputHex
	}
	var drawn []byte
	var checksum string
	if change.Logo != nil {
		var err error
		if drawn, checksum, err = picture.Draw(change.Logo); err != nil {
			return err
		}
	}

	return s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := auth.LockSettings(ctx, tx, p); err != nil {
			return err
		}
		var stored []byte
		if err := tx.QueryRowContext(ctx, `SELECT branding FROM core.tenants WHERE id = $1`, p.TenantID).Scan(&stored); err != nil {
			return err
		}
		before := branding.Parse(stored)
		after := branding.Brand{Color: color, Logo: before.Logo}
		switch {
		case drawn != nil:
			after.Logo = checksum
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO core.tenant_logos (tenant_id, image, checksum, updated_by) VALUES ($1, $2, $3, $4)
				ON CONFLICT (tenant_id) DO UPDATE SET image = $2, checksum = $3, updated_by = $4, updated_at = NOW()`,
				p.TenantID, drawn, checksum, p.UserID); err != nil {
				return fmt.Errorf("settings: save the symbol: %w", err)
			}
		case change.RemoveLogo:
			after.Logo = ""
			if _, err := tx.ExecContext(ctx, `DELETE FROM core.tenant_logos WHERE tenant_id = $1`, p.TenantID); err != nil {
				return fmt.Errorf("settings: remove the symbol: %w", err)
			}
		}
		if after == before {
			return nil
		}
		text, err := json.Marshal(after)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE core.tenants SET branding = $2, updated_at = NOW() WHERE id = $1`, p.TenantID, string(text)); err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, "core.brand.changed", "tenant", p.TenantID, ip, map[string]any{
			"color": auth.Change{From: before.Color, To: after.Color}, "logo": auth.Change{From: before.Logo, To: after.Logo},
		})
	})
}

// Logo returns the symbol of an agency as a PNG, or auth.ErrNotFound. Anyone who opens the sign-in page sees
// it, so nobody is asking.
func (s *Store) Logo(ctx context.Context, tenantID, checksum string) (drawn []byte, err error) {
	err = rls.WithSystemTx(ctx, s.db, tenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			SELECT image FROM core.tenant_logos WHERE tenant_id = $1 AND checksum = $2`, tenantID, checksum).Scan(&drawn)
		if errors.Is(err, sql.ErrNoRows) {
			return auth.ErrNotFound
		}

		return err
	})

	return drawn, err
}
