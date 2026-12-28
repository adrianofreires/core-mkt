package hours

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/timesheet"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Draft is what a person says of time that somebody worked.
type Draft struct {
	Key, Record string
	Member      string // Empty for the person.
	Day         string
	Minutes     int64
	Note        string
	Billable    bool
	// Sure answers yes to the question about a long day.
	Sure bool
}

// Saved says what changed, for the message.
type Saved struct {
	timesheet.Entry
	Title string
	// Name is who worked, when it was someone else.
	Name string
}

// check returns the draft as it is saved.
func (d *desk) check(ctx context.Context, draft Draft) (Draft, error) {
	draft.Note = strings.Join(strings.Fields(draft.Note), " ")
	today, err := d.today(ctx)
	switch {
	case err != nil:
		return draft, err
	case !isDay(draft.Day):
		return draft, &Refused{Field: "day", Key: "core.hours.day_missing"}
	case draft.Day > today:
		return draft, &Refused{Field: "day", Key: "core.hours.day_ahead"}
	case draft.Minutes < 1:
		return draft, &Refused{Field: "minutes", Key: "core.hours.time_missing"}
	case draft.Minutes > timesheet.DayMinutes:
		return draft, &Refused{Field: "minutes", Key: "core.hours.time_long"}
	case utf8.RuneCountInString(draft.Note) > timesheet.MaxNote:
		return draft, &Refused{"note", "core.hours.note_long", map[string]any{"max": timesheet.MaxNote}}
	}

	return draft, nil
}

// works returns a record on which someone may spend hours and that the person sees too.
func (d *desk) works(ctx context.Context, key, id, member string) (sdk.TimedRecord, *modules.Resource, string, error) {
	record, res, err := d.one(ctx, key, id)
	if errors.Is(err, sdk.ErrNotFound) {
		return record, nil, "", &Refused{Field: "record", Key: "core.hours.record_missing"}
	}
	if err != nil {
		return record, nil, "", err
	}
	name := ""
	if member != d.me() {
		person, err := d.member(ctx, member)
		if err != nil {
			return record, nil, "", err
		}
		name = person.FullName
		var theirs sdk.TimedRecord
		if err := d.as(ctx, person, func(other *desk) (err error) {
			theirs, _, err = other.one(ctx, key, id)

			return err
		}); err != nil && !errors.Is(err, sdk.ErrNotFound) {
			return record, nil, "", err
		}
		record.Can = theirs.Can
	}
	if !record.Can {
		return record, nil, "", &Refused{Field: "record", Key: "core.hours.record_closed"}
	}

	return record, res, name, nil
}

func (d *desk) rate(ctx context.Context, place timesheet.Place, member string) (rate timesheet.Rate, err error) {
	err = d.system(ctx, func() error {
		book, err := timesheet.Open(ctx, d.tx, d.tenant(), []timesheet.Place{place}, member)
		rate = book.Of(place, member)

		return err
	})

	return rate, err
}

func (d *desk) save(ctx context.Context, e *timesheet.Entry) error {
	err := d.system(ctx, func() error { return timesheet.Save(ctx, d.tx, d.tenant(), d.user(), e) })
	if day, ok := errors.AsType[*timesheet.FullDayError](err); ok {
		return full(day)
	}

	return err
}

// sure asks once about a day that gets longer than what the agency finds usual. It only asks whoever is logging:
// nobody is stopped, and nobody else hears of it.
func (d *desk) sure(ctx context.Context, draft Draft, before *timesheet.Entry, after timesheet.Entry) error {
	if draft.Sure {
		return nil
	}
	var limit, has int64
	if err := d.tx.QueryRowContext(ctx, `SELECT long_day_hours * 60 FROM core.tenants WHERE id = $1`, d.tenant()).Scan(&limit); err != nil {
		return err
	}
	if err := d.system(ctx, func() (err error) {
		has, err = timesheet.Others(ctx, d.tx, d.tenant(), after)

		return err
	}); err != nil {
		return err
	}
	total := has + after.Minutes
	switch {
	case limit == 0 || total <= limit || total > timesheet.DayMinutes: // The last one is refused, not asked about.
		return nil
	case before != nil && before.Day == after.Day && after.Minutes <= before.Minutes:
		return nil
	}
	key, values := "core.hours.long_day", map[string]any{"time": sdk.Clock(total), "has": sdk.Clock(has)}
	if after.Member != d.me() {
		names, err := d.names(ctx, []entry{{Entry: after}})
		if err != nil {
			return err
		}
		key, values["person"] = key+"_of", names[after.Member]
	}
	if has > 0 {
		key += "_more"
	}

	return &Refused{"long_day", key, values}
}

// Add logs time.
func (s *Store) Add(ctx context.Context, who modules.Who, draft Draft) (saved Saved, err error) {
	err = s.open(ctx, who, false, func(ctx context.Context, d *desk) error {
		member := cmp.Or(draft.Member, d.me())
		if member != d.me() && !manages(who.Principal) {
			return sdk.ErrNotFound
		}
		draft, err := d.check(ctx, draft)
		if err != nil {
			return err
		}
		record, res, name, err := d.works(ctx, draft.Key, draft.Record, member)
		if err != nil {
			return err
		}
		rate, err := d.rate(ctx, res.Place(record), member)
		if err != nil {
			return err
		}
		saved = Saved{Title: record.Title, Name: name, Entry: timesheet.Entry{
			Member: member, Key: draft.Key, Record: draft.Record, Day: draft.Day, Minutes: draft.Minutes, Note: draft.Note,
			Billable: rate.Billable && draft.Billable, Rate: rate.Minor, From: rate.From,
		}}
		if err := d.sure(ctx, draft, nil, saved.Entry); err != nil {
			return err
		}
		if err := d.save(ctx, &saved.Entry); err != nil {
			return err
		}
		if err := d.log(ctx, sdk.HoursAdded, nil, &saved.Entry); err != nil {
			return err
		}

		return d.tell(ctx, res, member)
	})

	return saved, err
}

// lock returns an entry that the person may change.
func (d *desk) lock(ctx context.Context, id string) (e entry, err error) {
	if !sdk.IsID(id) {
		return e, sdk.ErrNotFound
	}
	if err := d.system(ctx, func() (err error) {
		e.Entry, err = timesheet.Lock(ctx, d.tx, d.tenant(), id)

		return err
	}); err != nil {
		return e, err
	}

	return e, d.look(ctx, &e)
}

// look finds the record of an entry, and refuses one that the person may not change.
func (d *desk) look(ctx context.Context, e *entry) error {
	found, err := d.find(ctx, e.Key, e.Record)
	if err != nil {
		return err
	}
	e.record, e.seen = found[e.Record]
	if e.Member != d.me() && !(e.seen && seesTeam(d.who.Principal)) {
		return sdk.ErrNotFound
	}
	if !d.fixes(*e) {
		return sdk.ErrOutOfScope
	}

	return nil
}

// Edit changes an entry. Its rate stays, unless it goes to another record.
func (s *Store) Edit(ctx context.Context, who modules.Who, id string, draft Draft) (saved Saved, err error) {
	err = s.open(ctx, who, false, func(ctx context.Context, d *desk) error {
		before, err := d.lock(ctx, id)
		if err != nil {
			return err
		}
		if draft, err = d.check(ctx, draft); err != nil {
			return err
		}
		after := before.Entry
		after.Day, after.Minutes, after.Note = draft.Day, draft.Minutes, draft.Note
		record, res := before.record, d.reg.Find(before.Key)
		if draft.Key != before.Key || draft.Record != before.Record {
			if record, res, _, err = d.works(ctx, draft.Key, draft.Record, before.Member); err != nil {
				return err
			}
			rate, err := d.rate(ctx, res.Place(record), before.Member)
			if err != nil {
				return err
			}
			after.Key, after.Record, after.Rate, after.From = draft.Key, draft.Record, rate.Minor, rate.From
			after.Billable = rate.Billable && draft.Billable
		} else if after.Billable, err = d.charges(ctx, before, draft.Billable); err != nil {
			return err
		}
		if err := d.sure(ctx, draft, &before.Entry, after); err != nil {
			return err
		}
		if err := d.save(ctx, &after); err != nil {
			return err
		}
		if err := d.log(ctx, sdk.HoursChanged, &before.Entry, &after); err != nil {
			return err
		}
		saved = Saved{Entry: after, Title: record.Title}

		return d.tell(ctx, res, before.Member)
	})

	return saved, err
}

// charges returns whether an entry is billable after someone chose it. Where nobody pays, it stays as it is.
func (d *desk) charges(ctx context.Context, e entry, wanted bool) (bool, error) {
	if !e.seen {
		return e.Billable, nil
	}
	rate, err := d.rate(ctx, d.reg.Find(e.Key).Place(e.record), e.Member)
	if !rate.Billable {
		return e.Billable, err
	}

	return wanted, err
}

// Drop deletes an entry. The person may bring it back for a while.
func (s *Store) Drop(ctx context.Context, who modules.Who, id string) (saved Saved, err error) {
	err = s.open(ctx, who, false, func(ctx context.Context, d *desk) (err error) {
		saved, err = d.drop(ctx, id)

		return err
	})

	return saved, err
}

func (d *desk) drop(ctx context.Context, id string) (saved Saved, err error) {
	e, err := d.lock(ctx, id)
	saved = Saved{Entry: e.Entry, Title: e.record.Title}
	if err != nil {
		return saved, err
	}
	if err := d.system(ctx, func() error { return timesheet.Drop(ctx, d.tx, d.tenant(), d.user(), id) }); err != nil {
		return saved, err
	}
	res := d.reg.Find(e.Key)
	if err := d.log(ctx, sdk.HoursRemoved, &e.Entry, nil); err != nil {
		return saved, err
	}

	return saved, d.tell(ctx, res, e.Member)
}

// Restore brings back an entry that the person has just deleted.
func (s *Store) Restore(ctx context.Context, who modules.Who, id string) error {
	if !sdk.IsID(id) {
		return sdk.ErrNotFound
	}

	return s.open(ctx, who, false, func(ctx context.Context, d *desk) error {
		var e entry
		err := d.system(ctx, func() (err error) {
			e.Entry, err = timesheet.Restore(ctx, d.tx, d.tenant(), d.user(), id)

			return err
		})
		if day, ok := errors.AsType[*timesheet.FullDayError](err); ok {
			return full(day)
		}
		if err != nil {
			return err
		}
		if err := d.look(ctx, &e); err != nil {
			return err
		}
		res := d.reg.Find(e.Key)
		if err := d.log(ctx, sdk.HoursAdded, nil, &e.Entry); err != nil {
			return err
		}

		return d.tell(ctx, res, e.Member)
	})
}

// log leaves a change to the hours of someone else where the others see it: in the history of the record, and
// in the audit trail.
func (d *desk) log(ctx context.Context, action string, before, after *timesheet.Entry) error {
	one := cmp.Or(after, before)
	if one.Member == d.me() {
		return nil
	}
	write := func(action string, from, to *timesheet.Entry) error {
		e := cmp.Or(to, from)
		said := map[string]string{"person": e.Member, "day": e.Day}
		if from != nil {
			said["from"] = strconv.FormatInt(from.Minutes, 10)
		}
		if to != nil {
			said["to"] = strconv.FormatInt(to.Minutes, 10)
		}
		res := d.reg.Find(e.Key)

		return res.Timed.Log(ctx, d.reg.Inside(d.tx, d.who, res), e.Record, action, said)
	}
	audited := map[string]any{"person": one.Member, "record": one.Record}
	if before != nil {
		audited["from"] = map[string]any{"day": before.Day, "minutes": before.Minutes, "billable": before.Billable}
	}
	if after != nil {
		audited["to"] = map[string]any{"day": after.Day, "minutes": after.Minutes, "billable": after.Billable}
	}
	if err := auth.AuditChange(ctx, d.tx, d.who.Principal, "core.hours."+strings.TrimPrefix(action, "hours_"), "time_entry", one.ID, d.who.IP, audited); err != nil {
		return err
	}
	if before == nil || after == nil || before.Key+before.Record == after.Key+after.Record {
		return write(action, before, after)
	}
	if err := write(sdk.HoursRemoved, before, nil); err != nil {
		return err
	}

	return write(sdk.HoursAdded, nil, after)
}

// Found is a record in the search of the dialog.
type Found struct {
	Key string `json:"key"`
	sdk.TimedRecord
}

const shown = 20

// Search returns records on which someone may spend hours. Without a text, those of their latest entries come
// first.
func (s *Store) Search(ctx context.Context, who modules.Who, text, member string) (found []Found, err error) {
	found = []Found{}
	err = s.open(ctx, who, true, func(ctx context.Context, d *desk) error {
		p := who.Principal
		if member != "" && member != d.me() {
			if !manages(p) {
				return sdk.ErrNotFound
			}
			if p, err = d.member(ctx, member); err != nil {
				return err
			}
		}
		theirs := []Found{}
		search := func(other *desk) error {
			for _, res := range d.reg.Timed(other.who.Principal) {
				ids, err := res.Timed.Search(ctx, d.reg.Inside(d.tx, other.who, res), text, shown*3)
				if err != nil {
					return err
				}
				if text == "" {
					recent, err := other.recent(ctx, res.ListKey())
					if err != nil {
						return err
					}
					ids = slices.Concat(recent, ids)
				}
				records, err := other.find(ctx, res.ListKey(), ids...)
				if err != nil {
					return err
				}
				seen := map[string]bool{}
				for _, id := range ids {
					if record, ok := records[id]; ok && record.Can && !seen[id] {
						seen[id], theirs = true, append(theirs, Found{res.ListKey(), record})
					}
				}
			}

			return nil
		}
		if p == who.Principal {
			err = search(d)
		} else {
			err = d.as(ctx, p, search)
		}
		if err != nil {
			return err
		}
		for _, one := range theirs {
			records, err := d.find(ctx, one.Key, one.ID)
			if err != nil {
				return err
			}
			if mine, ok := records[one.ID]; ok && len(found) < shown {
				found = append(found, Found{one.Key, mine})
			}
		}

		return nil
	})

	return found, err
}

// recent are the records of the latest entries of the person, the latest first.
func (d *desk) recent(ctx context.Context, key string) (ids []string, err error) {
	err = d.system(ctx, func() error {
		rows, err := d.tx.QueryContext(ctx, `
			SELECT record_id::text FROM (
				SELECT record_id, id, day FROM core.time_entries
				WHERE tenant_id = $1 AND membership_id = $2 AND record_key = $3 AND deleted_at IS NULL ORDER BY day DESC, id DESC LIMIT 100) l
			GROUP BY record_id ORDER BY MAX(day) DESC, MAX(id::text) DESC LIMIT 5`, d.tenant(), d.me(), key)
		ids, err = sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })

		return err
	})

	return ids, err
}

// Offer is what the dialog needs to know of a record for one person.
type Offer struct {
	// People may spend hours on the record. It is empty for whoever only logs their own.
	People []Person `json:"people"`
	// Charged reports that the time may be billable.
	Charged bool `json:"charged"`
	// Rate is nil for whoever does not see values.
	Rate *timesheet.Rate `json:"rate,omitempty"`
}

// Person is someone of the team.
type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Offer returns it. Without a record it only has the people.
func (s *Store) Offer(ctx context.Context, who modules.Who, key, id, member string) (offer Offer, err error) {
	offer.People = []Person{}
	err = s.open(ctx, who, true, func(ctx context.Context, d *desk) error {
		member = cmp.Or(member, d.me())
		if member != d.me() && !manages(who.Principal) || !sdk.IsID(member) {
			return sdk.ErrNotFound
		}
		if id != "" {
			record, res, err := d.one(ctx, key, id)
			if err != nil {
				return err
			}
			rate, err := d.rate(ctx, res.Place(record), member)
			if err != nil {
				return err
			}
			if offer.Charged = rate.Billable; seesValues(who.Principal) {
				offer.Rate = &rate
			}
		}
		if !manages(who.Principal) {
			return nil
		}
		var team map[string]*auth.Principal
		if err := d.system(ctx, func() (err error) {
			team, err = auth.Members(ctx, d.tx, d.tenant())

			return err
		}); err != nil {
			return err
		}
		for _, one := range team {
			can := len(d.reg.Timed(one)) > 0
			if id != "" {
				if err := d.as(ctx, one, func(other *desk) error {
					found, err := other.find(ctx, key, id)
					can = found[id].Can

					return err
				}); err != nil {
					return err
				}
			}
			if can {
				offer.People = append(offer.People, Person{one.MembershipID, one.FullName})
			}
		}
		slices.SortFunc(offer.People, byName)

		return nil
	})

	return offer, err
}

func byName(a, b Person) int {
	return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
}

// Entry returns one that the person sees, as the screens show it.
func (s *Store) Entry(ctx context.Context, who modules.Who, id string) (shown *Entry, err error) {
	err = s.open(ctx, who, true, func(ctx context.Context, d *desk) error {
		where := sdk.NewWhere(d.tenant())
		where.And(`e.id = ?::uuid`, id)
		found, err := d.entries(ctx, where)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return sdk.ErrNotFound
		}
		all, err := d.present(ctx, found)
		if err == nil {
			shown = &all[0]
		}

		return err
	})

	return shown, err
}
