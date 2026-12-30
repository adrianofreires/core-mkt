package hours

import (
	"context"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/currencies"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/timesheet"
	"github.com/adrianofreires/core-mkt/sdk"
)

// reach tells which entries follow the value of a group: a record with a rate of its own does not, nor one
// that is not billable. It also returns that value. d is of the system.
func (d *desk) reach(ctx context.Context, res *modules.Resource, group string, records map[string]sdk.TimedRecord) (func(timesheet.Entry) bool, timesheet.Value, error) {
	places := []timesheet.Place{{GroupKey: res.GroupKey(), Group: group}}
	for _, record := range records {
		places = append(places, res.Place(record))
	}
	book, err := timesheet.Open(ctx, d.tx, d.tenant(), places)

	return func(e timesheet.Entry) bool {
		own := book.Own(res.Place(records[e.Record]))

		return own.Billable && own.Rate == (sdk.Money{})
	}, book.Group(places[0]), err
}

// SetValue decides what the hours of a record or of a group are worth. A rate of 0 is that of the next one up.
// Unless past is true, the hours that are there keep their value.
func (s *Store) SetValue(ctx context.Context, who modules.Who, key, id string, value timesheet.Value, past bool) error {
	if !seesValues(who.Principal) || !sdk.IsID(id) {
		return sdk.ErrNotFound
	}
	if !value.Billable {
		value.Rate = sdk.Money{}
	}

	return s.open(ctx, who, false, func(ctx context.Context, d *desk) error {
		res, records, before, err := d.valued(ctx, key, id)
		if err != nil {
			return err
		}
		if key == res.GroupKey() {
			value.Billable = true // Only a record says otherwise.
		}
		if value.Rate, err = d.newRate(ctx, value.Rate, before.Rate); err != nil {
			return err
		}
		if err := d.system(ctx, func() error {
			reach := func(timesheet.Entry) bool { return true }
			if key == res.GroupKey() {
				if reach, _, err = d.reach(ctx, res, id, records); err != nil {
					return err
				}
			}
			if err := timesheet.SetValue(ctx, d.tx, d.tenant(), d.user(), key, id, value); err != nil || !past {
				return err
			}

			return d.reprice(ctx, res, records, reach, value.Billable && !before.Billable)
		}); err != nil {
			return err
		}
		if err := auth.AuditChange(ctx, d.tx, who.Principal, "core.hours.value_changed", key, id, who.IP, map[string]any{
			"billable": auth.Change{From: before.Billable, To: value.Billable}, "rate": auth.Change{From: before.Rate, To: value.Rate}, "past": past,
		}); err != nil {
			return err
		}

		return d.tell(ctx, res)
	})
}

// newRate checks the value of an hour that somebody wrote. It is in a currency of the agency, or in the one that the value
// already has.
func (d *desk) newRate(ctx context.Context, now, before sdk.Money) (sdk.Money, error) {
	if now.AmountMinor < 0 || now.AmountMinor > timesheet.MaxRate {
		return now, &Refused{Field: "rate", Key: "core.hours.rate_invalid"}
	}
	if now.AmountMinor == 0 {
		return sdk.Money{}, nil
	}
	all, err := d.currencies(ctx)
	if err == nil && !slices.Contains(currencies.With(all, before.Currency), now.Currency) {
		err = &Refused{Field: "rate", Key: "core.form.choose"}
	}

	return now, err
}

// currencies are those of the agency, with the main one first.
func (d *desk) currencies(ctx context.Context) ([]string, error) {
	return currencies.Of(ctx, d.tx, d.tenant())
}

// valued returns the records that follow the value of a record or of a group, with that value. Someone has to
// pay for them.
func (d *desk) valued(ctx context.Context, key, id string) (res *modules.Resource, records map[string]sdk.TimedRecord, before timesheet.Value, err error) {
	ids, charged := []string{}, false
	if res = d.reg.TimedIn(key); res != nil && d.timed(res.ListKey()) != nil {
		within, err := res.Timed.Within(ctx, d.reg.Inside(d.tx, d.who, res), id)
		if err != nil {
			return nil, nil, before, err
		}
		ids, charged = within.Records, within.ClientID != ""
	} else {
		var record sdk.TimedRecord
		if record, res, err = d.one(ctx, key, id); err != nil {
			return nil, nil, before, err
		}
		ids, charged = append(record.Parts, id), record.ClientID != "" && record.Whole == ""
	}
	if !charged {
		return nil, nil, before, sdk.ErrNotFound
	}
	if records, err = d.find(ctx, res.ListKey(), ids...); err != nil {
		return nil, nil, before, err
	}
	err = d.system(ctx, func() error {
		values, err := timesheet.Values(ctx, d.tx, d.tenant(), key, id)
		var ok bool
		if before, ok = values[id]; !ok {
			before.Billable = true
		}

		return err
	})

	return res, records, before, err
}

// reprice gives the hours of these records the value that they would have today. An entry that someone made not
// billable stays so, unless all is true.
func (d *desk) reprice(ctx context.Context, res *modules.Resource, records map[string]sdk.TimedRecord, reach func(timesheet.Entry) bool, all bool) error {
	ids, places := []string{}, []timesheet.Place{}
	for id, record := range records {
		ids, places = append(ids, id), append(places, res.Place(record))
	}
	where := sdk.NewWhere(d.tenant())
	where.And(`e.record_key = ? AND e.record_id = ANY(?::uuid[])`, res.ListKey(), ids)
	entries, err := timesheet.Find(ctx, d.tx, where)
	if err != nil {
		return err
	}
	members := []string{}
	for _, e := range entries {
		members = append(members, e.Member)
	}
	book, err := timesheet.Open(ctx, d.tx, d.tenant(), places, members...)
	if err != nil {
		return err
	}
	changed := []timesheet.Entry{}
	for _, e := range entries {
		if !reach(e) {
			continue
		}
		rate, before := book.Of(res.Place(records[e.Record]), e.Member), e
		e.Rate, e.From, e.Billable = rate.Money, rate.From, rate.Billable && (e.Billable || all)
		if e != before {
			changed = append(changed, e)
		}
	}

	return timesheet.Reprice(ctx, d.tx, d.tenant(), d.user(), changed)
}

// Profile is what the agency agreed with someone of the team.
type Profile struct {
	Week int64 `json:"week"`
	// Rate is nil for whoever does not see values.
	Rate *sdk.Money `json:"rate,omitempty"`
	// Logged are the minutes that they logged at their own rate, and Blank those of them without a value.
	Logged int64 `json:"logged"`
	Blank  int64 `json:"blank"`
}

// ofTeam checks that a membership is of the team, also while it is suspended.
func (d *desk) ofTeam(ctx context.Context, member string) error {
	if !d.who.Principal.CanManageTeam() || !sdk.IsID(member) {
		return sdk.ErrNotFound
	}
	var there bool
	err := d.tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM core.memberships WHERE tenant_id = $1 AND id = $2 AND actor_type = 'agency_member' AND status IN ('active', 'suspended') AND deleted_at IS NULL)`,
		d.tenant(), member).Scan(&there)
	if err == nil && !there {
		err = sdk.ErrNotFound
	}

	return err
}

// Profile returns it for whoever manages the team.
func (s *Store) Profile(ctx context.Context, who modules.Who, member string) (profile Profile, err error) {
	err = s.open(ctx, who, true, func(ctx context.Context, d *desk) error {
		if err := d.system(ctx, func() error { return d.ofTeam(ctx, member) }); err != nil {
			return err
		}

		return d.system(ctx, func() error {
			terms, err := timesheet.TermsOf(ctx, d.tx, d.tenant(), member)
			if err != nil {
				return err
			}
			profile.Week = terms[member].Week
			if !seesValues(who.Principal) {
				return nil
			}
			rate := terms[member].Rate
			profile.Rate = &rate

			return d.tx.QueryRowContext(ctx, `
				SELECT COALESCE(SUM(minutes), 0), COALESCE(SUM(minutes) FILTER (WHERE rate = 0), 0) FROM core.time_entries
				WHERE tenant_id = $1 AND membership_id = $2 AND rate_from = 'person' AND billable AND deleted_at IS NULL`, d.tenant(), member).Scan(&profile.Logged, &profile.Blank)
		})
	})

	return profile, err
}

// SaveProfile saves the week of someone and, unless it is nil, their rate. With past, the hours that they logged at
// their own rate take the new one. The caller checks that the person of tx may change that one.
func SaveProfile(ctx context.Context, tx sdk.Tx, member string, week int64, rate *sdk.Money, past bool) error {
	d := deskOf(tx)
	if rate != nil && !seesValues(d.who.Principal) {
		return sdk.ErrNotFound
	}
	if week < 0 || week > timesheet.MaxWeek {
		return &Refused{"week", "core.hours.week_invalid", map[string]any{"max": timesheet.MaxWeek / 60}}
	}
	var before, after timesheet.Terms
	if err := d.system(ctx, func() error {
		if err := d.ofTeam(ctx, member); err != nil {
			return err
		}
		terms, err := timesheet.TermsOf(ctx, d.tx, d.tenant(), member)
		if err != nil {
			return err
		}
		before = terms[member]
		after = timesheet.Terms{Week: week, Rate: before.Rate}
		if rate != nil {
			if after.Rate, err = d.newRate(ctx, *rate, before.Rate); err != nil {
				return err
			}
		}
		if before == after && !past {
			return nil
		}
		if err := timesheet.SetTerms(ctx, d.tx, d.tenant(), d.user(), member, after); err != nil || !past || rate == nil {
			return err
		}

		return timesheet.RepricePerson(ctx, d.tx, d.tenant(), d.user(), member, after.Rate)
	}); err != nil || before == after && !past {
		return err
	}
	if err := auth.AuditChange(ctx, d.tx, d.who.Principal, "core.hours.terms_changed", "membership", member, d.who.IP, map[string]any{
		"week": auth.Change{From: before.Week, To: after.Week}, "rate": auth.Change{From: before.Rate, To: after.Rate}, "past": past,
	}); err != nil {
		return err
	}

	return d.tell(ctx, nil)
}
