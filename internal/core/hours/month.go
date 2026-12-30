package hours

import (
	"cmp"
	"context"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/timesheet"
	"github.com/adrianofreires/core-mkt/sdk"
)

// latest is how many entries the month of a person shows. The sheet of hours has the others.
const latest = 10

// Month is what someone of the team logged in a month, as far as whoever looks sees it.
type Month struct {
	// First is the first day, and Last the last one. Next is empty in the month of today.
	First    string `json:"first"`
	Last     string `json:"last"`
	Previous string `json:"previous"`
	Next     string `json:"next"`
	Minutes  int64  `json:"minutes"`
	// Goal is what the person works until today, without the holidays.
	Goal    int64       `json:"goal"`
	Worth   []sdk.Money `json:"worth,omitzero"` // One total for each currency.
	Clients []Total     `json:"clients"`
	Entries []Entry     `json:"entries"`
	// Hidden reports that there are entries in records that whoever looks does not see.
	Hidden bool `json:"hidden"`
}

// Month returns the month of a day, or the one of today. Whoever looks manages the team and sees the time of others.
func (s *Store) Month(ctx context.Context, who modules.Who, member, day string) (month *Month, err error) {
	if !seesTeam(who.Principal) {
		return nil, sdk.ErrNotFound
	}
	err = s.open(ctx, who, true, func(ctx context.Context, d *desk) error {
		if err := d.system(ctx, func() error { return d.ofTeam(ctx, member) }); err != nil {
			return err
		}
		today, err := d.today(ctx)
		if err != nil {
			return err
		}
		if !isDay(day) || day > today {
			day = today
		}
		at, _ := time.Parse(time.DateOnly, day) // isDay has read it.
		first := at.AddDate(0, 0, 1-at.Day())
		month = &Month{
			First: first.Format(time.DateOnly), Last: first.AddDate(0, 1, -1).Format(time.DateOnly), Previous: first.AddDate(0, -1, 0).Format(time.DateOnly),
		}
		if month.Last < today {
			month.Next = first.AddDate(0, 1, 0).Format(time.DateOnly)
		}

		where := sdk.NewWhere(d.tenant())
		where.And(`e.membership_id = ?::uuid AND e.day BETWEEN ?::date AND ?::date`, member, month.First, month.Last)
		found, err := d.entries(ctx, where)
		if err != nil {
			return err
		}
		calendar, err := d.reg.Calendar(ctx, d.tx, d.tenant(), d.who.Locale, day)
		if err != nil {
			return err
		}
		if err := d.system(ctx, func() error {
			terms, err := timesheet.TermsOf(ctx, d.tx, d.tenant(), member)
			if err != nil {
				return err
			}
			month.Goal = terms[member].Week * int64(len(calendar.Days(month.First, min(month.Last, today), 31))) / int64(calendar.WeekDays())
			var all int

			err = d.tx.QueryRowContext(ctx, `
				SELECT count(*) FROM core.time_entries WHERE tenant_id = $1 AND membership_id = $2 AND day BETWEEN $3 AND $4 AND deleted_at IS NULL`,
				d.tenant(), member, month.First, month.Last).Scan(&all)
			month.Hidden = all > len(found)

			return err
		}); err != nil {
			return err
		}

		texts := s.Reg.Texts()
		inside, err := texts.Translate(who.Locale, "core.hours.internal", nil)
		if err != nil {
			return err
		}
		unseen, err := texts.Translate(who.Locale, "core.hours.unseen", nil)
		if err != nil {
			return err
		}
		for _, e := range found {
			month.Minutes += e.Minutes
		}
		if month.Worth, err = d.worth(ctx, found); err != nil {
			return err
		}
		if month.Clients, err = d.totals(ctx, found, func(e entry) (string, string, string) {
			if !e.seen {
				return "unseen", unseen, ""
			}

			return clientOf(e), cmp.Or(e.record.ClientTitle, inside), ""
		}); err != nil {
			return err
		}
		month.Entries, err = d.present(ctx, found[:min(latest, len(found))])

		return err
	})

	return month, err
}
