package modules

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/workdays"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the holidays that Country Packs bring (EM-96). Nothing is copied to core.holidays: they are calculated
// each time, and core.tenant_modules has only what the agency chose. So they reach whoever already uses the module, leave
// with it, come back as they were, and never touch what somebody typed.

// How many years a calendar has before and after this one. A date further away has no holidays of a pack, unless the
// caller asks for its year.
const (
	yearsBefore = 1
	yearsAfter  = 5
)

var holidayKeyRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// checkHolidays returns the texts that the holidays need.
func (p *Pack) checkHolidays() (texts []string, err error) {
	if len(p.Holidays) == 0 {
		return nil, nil
	}
	texts = []string{p.key("holidays_about"), p.key("optional_holidays"), p.key("optional_holiday")}
	seen := map[string]bool{}
	for _, one := range p.Holidays {
		if !holidayKeyRe.MatchString(one.ID) || seen[one.ID] || one.Days == nil {
			return nil, fmt.Errorf("the holiday %q needs an ID of its own and its days", one.ID)
		}
		seen[one.ID], texts = true, append(texts, p.holidayText(one.ID))
		for year := 2020; year < 2040; year++ {
			before := time.Time{}
			for _, date := range one.Days(year) {
				day, err := time.Parse(time.DateOnly, date)
				if err != nil || day.Year() != year || !before.IsZero() && !day.Equal(before.AddDate(0, 0, 1)) {
					return nil, fmt.Errorf("the days of the holiday %q in %d are not dates of that year in a row", one.ID, year)
				}
				before = day
			}
		}
	}

	return texts, nil
}

func (p *Pack) holidayText(key string) string { return p.ID + ".holiday." + key }

func inYear(key string, year int) string { return key + ":" + strconv.Itoa(year) }

// rests reports whether the agency takes a holiday of a year off.
func (c packConfig) rests(one sdk.PublicHoliday, year int) bool {
	return (!one.Optional || slices.Contains(c.DaysOn, one.ID)) && !slices.Contains(c.DaysOff, one.ID) &&
		!slices.Contains(c.DaysOff, inYear(one.ID, year))
}

// Calendar returns the days on which an agency works, with the holidays that somebody typed and those of the Country
// Packs that it turned on, whose names are in the language of locale. The transaction may be that of anyone in the
// agency. It knows the years around this one, and also those of the dates of around.
func (r *Registry) Calendar(ctx context.Context, tx *sql.Tx, tenant, locale string, around ...string) (c sdk.WorkCalendar, err error) {
	var added []sdk.Holiday
	if slices.ContainsFunc(r.packs, func(pack *Pack) bool { return len(pack.Holidays) > 0 }) {
		enabled, err := r.enabled(ctx, tx, tenant)
		if err != nil {
			return c, fmt.Errorf("modules: read the packs: %w", err)
		}
		for _, pack := range r.packs {
			if !slices.Contains(enabled, pack.ID) || len(pack.Holidays) == 0 {
				continue
			}
			config, err := pack.config(ctx, tx, tenant)
			if err != nil {
				return c, fmt.Errorf("modules: read the holidays of %s: %w", pack.ID, err)
			}
			for _, one := range pack.Holidays {
				name, err := r.texts.Translate(locale, pack.holidayText(one.ID), nil)
				if err != nil {
					return c, err
				}
				for _, year := range yearsOf(time.Now().UTC().Year(), around) {
					if days := one.Days(year); len(days) > 0 && config.rests(one, year) {
						added = append(added, sdk.Holiday{Name: name, From: days[0], To: days[len(days)-1]})
					}
				}
			}
		}
	}

	return workdays.Of(ctx, tx, tenant, added)
}

// yearsOf are those of a calendar. The days next to a date may be of another year, so its neighbors enter too.
func yearsOf(now int, around []string) (years []int) {
	for year := now - yearsBefore; year <= now+yearsAfter; year++ {
		years = append(years, year)
	}
	for _, date := range around {
		if day, err := time.Parse(time.DateOnly, date); err == nil {
			years = append(years, day.Year()-1, day.Year(), day.Year()+1)
		}
	}
	slices.Sort(years)

	return slices.Compact(years)
}

// PackHolidays is what the page of the holidays shows of a Country Pack.
type PackHolidays struct {
	Module string `json:"module"`
	// Days are those from this year on that the agency takes off.
	Days []PackDay `json:"days"`
	// Optional are those that it decides on, with the next time that each one happens.
	Optional []OptionalDay `json:"optional"`
	// Working are the holidays on which it works.
	Working []WorkingDay `json:"working"`
}

// PackDay is a holiday in one year.
type PackDay struct {
	Key      string `json:"key"`
	From     string `json:"from"`
	To       string `json:"to"`
	Optional bool   `json:"optional"`
}

// OptionalDay is a day off that the agency decides on.
type OptionalDay struct {
	Key  string `json:"key"`
	From string `json:"from"`
	To   string `json:"to"`
	On   bool   `json:"on"`
	// About reports whether it has a hint.
	About bool `json:"about"`
}

// WorkingDay is a holiday on which the agency works, in one year or, with zero, in all of them.
type WorkingDay struct {
	Key  string `json:"key"`
	Year int    `json:"year"`
}

// shownYears is how many years the page of the holidays has, with this one.
const shownYears = 3

// PublicHolidays returns the holidays of each Country Pack that the agency turned on.
func PublicHolidays(ctx context.Context, tx sdk.Tx) ([]PackHolidays, error) {
	r := tx.(*request)
	today, err := r.Today(ctx)
	if err != nil {
		return nil, err
	}
	now, err := strconv.Atoi(today[:4])
	if err != nil {
		return nil, err
	}
	all := []PackHolidays{}
	for _, pack := range r.reg.Packs(r.who.Principal) {
		if len(pack.Holidays) == 0 {
			continue
		}
		config, err := pack.config(ctx, r.tx, r.tenant())
		if err != nil {
			return nil, err
		}
		shown := PackHolidays{Module: pack.ID, Days: []PackDay{}, Optional: []OptionalDay{}, Working: []WorkingDay{}}
		for _, one := range pack.Holidays {
			next := OptionalDay{Key: one.ID, On: slices.Contains(config.DaysOn, one.ID), About: r.reg.texts.Has(pack.holidayText(one.ID) + "_about")}
			if slices.Contains(config.DaysOff, one.ID) {
				shown.Working = append(shown.Working, WorkingDay{Key: one.ID})
			}
			for year := now; year < now+shownYears; year++ {
				days := one.Days(year)
				if len(days) == 0 {
					continue
				}
				from, to := days[0], days[len(days)-1]
				if next.From == "" && to >= today {
					next.From, next.To = from, to
				}
				if config.rests(one, year) {
					shown.Days = append(shown.Days, PackDay{one.ID, from, to, one.Optional})
				}
				if slices.Contains(config.DaysOff, inYear(one.ID, year)) {
					shown.Working = append(shown.Working, WorkingDay{one.ID, year})
				}
			}
			if one.Optional && next.From != "" {
				shown.Optional = append(shown.Optional, next)
			}
		}
		all = append(all, shown)
	}

	return all, nil
}

// SaveHoliday chooses whether the agency rests on a holiday of a pack: in one year or, with zero, in all of them. It
// returns auth.ErrNotFound for a module that is off and for a holiday that it does not have, and auth.ErrForbidden.
func (r *Registry) SaveHoliday(ctx context.Context, db *sql.DB, p *auth.Principal, id, key string, year int, rests bool, ip string) error {
	at := slices.IndexFunc(r.Packs(p), func(pack *Pack) bool { return pack.ID == id })
	if at < 0 {
		return auth.ErrNotFound
	}
	pack := r.Packs(p)[at]
	which := slices.IndexFunc(pack.Holidays, func(one sdk.PublicHoliday) bool { return one.ID == key })
	if now := time.Now().UTC().Year(); which < 0 || year != 0 && (year < now-1 || year > now+shownYears) {
		return auth.ErrNotFound
	}

	return r.change(ctx, db, p, id, func(ctx context.Context, tx *sql.Tx, _ module, enabled []string) error {
		if !slices.Contains(enabled, id) {
			return auth.ErrNotFound
		}
		before, err := pack.config(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		after := before.choose(pack.Holidays[which], year, rests)
		if slices.Equal(before.DaysOn, after.DaysOn) && slices.Equal(before.DaysOff, after.DaysOff) {
			return nil
		}
		on, errOn := json.Marshal(append([]string{}, after.DaysOn...))
		off, errOff := json.Marshal(append([]string{}, after.DaysOff...))
		if err := errors.Join(errOn, errOff); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.tenant_modules SET config = config || jsonb_build_object('holidays_on', $3::jsonb, 'holidays_off', $4::jsonb), updated_at = NOW()
			WHERE tenant_id = $1 AND module_id = $2`, p.TenantID, id, string(on), string(off)); err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, "core.modules.holidays_changed", "module", "", ip, map[string]any{
			"module": id, "on": auth.Change{From: before.DaysOn, To: after.DaysOn}, "off": auth.Change{From: before.DaysOff, To: after.DaysOff},
		})
	})
}

// choose returns what the agency chose with one more choice. An optional holiday is off in every year when it is not
// on, and turning it on or off forgets its years.
func (c packConfig) choose(one sdk.PublicHoliday, year int, rests bool) packConfig {
	entry, list := one.ID, &c.DaysOff
	if year != 0 {
		entry = inYear(one.ID, year)
	} else if one.Optional {
		c.DaysOff = slices.DeleteFunc(slices.Clone(c.DaysOff), func(other string) bool { return strings.HasPrefix(other, one.ID+":") })
		list = &c.DaysOn
	}
	*list = slices.DeleteFunc(slices.Clone(*list), func(other string) bool { return other == entry })
	if rests == (list == &c.DaysOn) {
		*list = append(*list, entry)
	}

	return c
}
