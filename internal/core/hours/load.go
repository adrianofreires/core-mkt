package hours

import (
	"context"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/timesheet"
	"github.com/adrianofreires/core-mkt/internal/core/workdays"
	"github.com/adrianofreires/core-mkt/sdk"
)

// piece is a share of the work of a record that falls to someone on a day. Nobody has the empty membership.
type piece struct {
	Key, ID string
	Minutes int64
}

// Why a record is not in the plan.
const (
	noHours   = "hours"
	noDue     = "due"
	noneOfTwo = "both"
	overrun   = "over"
)

type leftOut struct {
	Key, ID, Why string
	Over         int64
	People       []string
}

type plan struct {
	days map[string]map[string][]piece // By membership and by day.
	out  []leftOut
	ids  map[string][]string // By kind of record.
}

// longest is until how far ahead the work of one record spreads, in work days.
const longest = 260

// planOf splits what is left of each record in equal parts, between the people who do it and the work days until
// it is due. What is late falls on the next work day.
func planOf(key string, open []sdk.OpenWork, spent map[string]int64, today string, c sdk.WorkCalendar, into *plan) {
	now := c.Workday(today)
	for _, work := range open {
		left := work.Planned - spent[work.ID]
		out := leftOut{Key: key, ID: work.ID, People: work.People}
		switch {
		case work.Planned == 0 && work.Due == "":
			out.Why = noneOfTwo
		case work.Planned == 0:
			out.Why = noHours
		case work.Due == "":
			out.Why = noDue
		case left <= 0:
			out.Why, out.Over = overrun, -left
		}
		if out.Why != "" {
			into.out = append(into.out, out)

			continue
		}
		days := c.Days(max(work.Start, now), work.Due, longest)
		if len(days) == 0 {
			days = []string{c.Workday(max(work.Due, now))}
		}
		people := work.People
		if len(people) == 0 {
			people = []string{""}
		}
		slots, slot := int64(len(people)*len(days)), int64(0)
		for _, person := range people {
			for _, day := range days {
				minutes := left / slots
				if slot < left%slots { // The minutes that are over go to the first ones.
					minutes++
				}
				slot++
				if minutes == 0 {
					continue
				}
				if into.days[person] == nil {
					into.days[person] = map[string][]piece{}
				}
				into.days[person][day] = append(into.days[person][day], piece{key, work.ID, minutes})
			}
		}
	}
}

// Load is the work that waits for the team in some days or weeks.
type Load struct {
	Today string `json:"today"`
	// First is the first Monday that it may show, and At the one that it does.
	First string `json:"first"`
	At    string `json:"at"`
	Weeks bool   `json:"weeks"`
	// Columns have the days of each one on which the agency works, also those that a holiday takes.
	Columns [][]string `json:"columns"`
	// Holidays has the names of those in the columns, by day.
	Holidays map[string]string `json:"holidays"`
	// Days is how many of a week have work, for what fits in one of them.
	Days int       `json:"days"`
	Rows []LoadRow `json:"rows"`
	Out  []LoadOut `json:"out"`
	Team bool      `json:"team"`
}

// LoadRow is a person, or the work of nobody, which has no ID.
type LoadRow struct {
	Person
	Week  int64      `json:"week"`
	Cells []LoadCell `json:"cells"`
}

// LoadCell is the work of a column. Hidden are the minutes of what the person who looks does not see.
type LoadCell struct {
	Minutes int64      `json:"minutes"`
	Hidden  int64      `json:"hidden"`
	Items   []LoadItem `json:"items"`
}

// LoadItem is a record in a cell.
type LoadItem struct {
	Title   string `json:"title"`
	Place   string `json:"place"`
	Path    string `json:"path"`
	Due     string `json:"due"`
	Minutes int64  `json:"minutes"`
}

// LoadOut is a record that is open and that nobody can plan. Why is hours, due, both, or over.
type LoadOut struct {
	Title string `json:"title"`
	Place string `json:"place"`
	Path  string `json:"path"`
	Why   string `json:"why"`
	Over  int64  `json:"over"`
}

// weeksAhead is how many the table has at once.
const weeksAhead = 5

// columnsFrom are the days of the week that begins on a Monday, or that week and the next ones.
func columnsFrom(c sdk.WorkCalendar, at string, weeks bool) (columns [][]string) {
	c.Holidays = nil // They stay in the table, with their names.
	if weeks {
		for i := range weeksAhead {
			columns = append(columns, c.Days(addDays(at, i*7), addDays(at, i*7+6), 7))
		}

		return columns
	}
	for _, day := range c.Days(at, addDays(at, 6), 7) {
		columns = append(columns, []string{day})
	}

	return columns
}

// Load returns the load of the team, or of the person alone without [Team]. at is a date of the first column.
func (s *Store) Load(ctx context.Context, who modules.Who, at string, weeks bool) (load *Load, err error) {
	if !Tracks(s.Reg, who.Principal) {
		return nil, sdk.ErrNotFound
	}
	err = s.open(ctx, who, true, func(ctx context.Context, d *desk) error {
		today, err := d.today(ctx)
		if err != nil {
			return err
		}
		calendar, err := workdays.Of(ctx, d.tx, d.tenant())
		if err != nil {
			return err
		}
		load = &Load{
			Today: today, First: monday(calendar.Workday(today)), Weeks: weeks, Rows: []LoadRow{}, Out: []LoadOut{}, Team: seesTeam(who.Principal),
			Holidays: map[string]string{}, Days: calendar.WeekDays(),
		}
		if load.At = load.First; isDay(at) && at > load.First && at < addDays(today, 3*366) {
			load.At = monday(at)
		}
		load.Columns = columnsFrom(calendar, load.At, weeks)
		for _, days := range load.Columns {
			for _, day := range days {
				if holiday := calendar.HolidayOn(day); holiday != nil {
					load.Holidays[day] = holiday.Name
				}
			}
		}

		all := &plan{days: map[string]map[string][]piece{}, ids: map[string][]string{}}
		dues := map[string]string{}
		var terms map[string]timesheet.Terms
		people := []Person{}
		if err := d.system(ctx, func() error {
			team, err := auth.Members(ctx, d.tx, d.tenant())
			if err != nil {
				return err
			}
			for _, res := range d.reg.Timed(who.Principal) {
				open, err := res.Timed.Open(ctx, d.reg.Inside(d.tx, who, res))
				if err != nil {
					return err
				}
				ids := []string{}
				for i, work := range open {
					ids, dues[work.ID] = append(ids, work.ID), work.Due
					// The work of whoever left, or may not do it any more, waits for somebody else.
					open[i].People = slices.DeleteFunc(work.People, func(id string) bool { return team[id] == nil || !res.Allows(team[id]) })
				}
				spent, err := timesheet.Sums(ctx, d.tx, d.tenant(), res.ListKey(), ids...)
				if err != nil {
					return err
				}
				all.ids[res.ListKey()] = ids
				planOf(res.ListKey(), open, spent, today, calendar, all)
			}
			ids := []string{}
			for id, one := range team {
				if id == d.me() || load.Team && Tracks(d.reg, one) {
					people, ids = append(people, Person{id, one.FullName}), append(ids, id)
				}
			}
			slices.SortFunc(people, byName)
			terms, err = timesheet.TermsOf(ctx, d.tx, d.tenant(), ids...)

			return err
		}); err != nil {
			return err
		}

		for key, ids := range all.ids {
			if _, err := d.find(ctx, key, ids...); err != nil { // All at once, for the cells below.
				return err
			}
		}
		if load.Team {
			people = append(people, Person{})
		}
		for _, person := range people {
			row := LoadRow{Person: person, Week: terms[person.ID].Week}
			some := false
			for _, days := range load.Columns {
				cell, err := d.cell(ctx, all.days[person.ID], days, dues)
				if err != nil {
					return err
				}
				row.Cells, some = append(row.Cells, cell), some || cell.Minutes > 0
			}
			if person.ID != "" || some {
				load.Rows = append(load.Rows, row)
			}
		}
		for _, one := range all.out {
			if !load.Team && !slices.Contains(one.People, d.me()) {
				continue
			}
			records, err := d.find(ctx, one.Key, one.ID)
			if err != nil {
				return err
			}
			if record, ok := records[one.ID]; ok {
				load.Out = append(load.Out, LoadOut{record.Title, record.Place, pathOf(d.reg.Find(one.Key), one.ID), one.Why, one.Over})
			}
		}

		return nil
	})

	return load, err
}

func (d *desk) cell(ctx context.Context, days map[string][]piece, column []string, dues map[string]string) (LoadCell, error) {
	cell := LoadCell{Items: []LoadItem{}}
	at := map[string]int{}
	for _, day := range column {
		for _, one := range days[day] {
			cell.Minutes += one.Minutes
			records, err := d.find(ctx, one.Key, one.ID)
			if err != nil {
				return cell, err
			}
			record, ok := records[one.ID]
			if !ok {
				cell.Hidden += one.Minutes

				continue
			}
			i, ok := at[one.ID]
			if !ok {
				i = len(cell.Items)
				at[one.ID] = i
				cell.Items = append(cell.Items, LoadItem{Title: record.Title, Place: record.Place, Path: pathOf(d.reg.Find(one.Key), one.ID), Due: dues[one.ID]})
			}
			cell.Items[i].Minutes += one.Minutes
		}
	}
	slices.SortStableFunc(cell.Items, func(a, b LoadItem) int { return int(b.Minutes - a.Minutes) })

	return cell, nil
}
