package sdk

import (
	"slices"
	"time"
)

// WorkCalendar says on which days an agency works. Ask [Tx.Calendar] for it, and never assume that a week has a
// weekend, or that it is on Saturday and Sunday. The browser counts the same way in
// resources/js/records/workdays.ts.
type WorkCalendar struct {
	// Week has the days of the week with work, from 0 on Monday to 6 on Sunday. Without any, it is from Monday to
	// Friday.
	Week     []int     `json:"week"`
	Holidays []Holiday `json:"holidays"`
}

// Holiday is one day or more in a row when the agency does not work.
type Holiday struct {
	Name string `json:"name"`
	// From and To are civil dates, both without work.
	From string `json:"from"`
	To   string `json:"to"`
	// Yearly is for the same dates of every year, whatever the year of From.
	Yearly bool `json:"yearly"`
}

// farthest is how far a search for a day with work goes, so that a year of holidays does not hold the server.
const farthest = 366

// Has reports whether a date is in the holiday.
func (h Holiday) Has(date string) bool {
	if len(date) != len(time.DateOnly) || len(h.From) != len(date) || len(h.To) != len(date) {
		return false
	}
	if !h.Yearly {
		return h.From <= date && date <= h.To
	}
	from, to, day := h.From[5:], h.To[5:], date[5:]
	if h.From[:4] < h.To[:4] { // It goes into the next year.
		return day >= from || day <= to
	}

	return from <= day && day <= to
}

// HolidayOn returns the holiday of a date, or nil.
func (c WorkCalendar) HolidayOn(date string) *Holiday {
	at := slices.IndexFunc(c.Holidays, func(h Holiday) bool { return h.Has(date) })
	if at < 0 {
		return nil
	}

	return &c.Holidays[at]
}

// InWeek reports whether the agency works on that day of the week, even if it is a holiday.
func (c WorkCalendar) InWeek(date string) bool {
	at := weekdayOf(parseDay(date))
	if len(c.Week) == 0 {
		return at < 5
	}

	return slices.Contains(c.Week, at)
}

// WeekDays is how many days of a week have work.
func (c WorkCalendar) WeekDays() int {
	if len(c.Week) == 0 {
		return 5
	}

	return len(c.Week)
}

// Works reports whether the agency works on a date.
func (c WorkCalendar) Works(date string) bool { return c.InWeek(date) && c.HolidayOn(date) == nil }

// Workday is the date itself, or the first one after it with work.
func (c WorkCalendar) Workday(date string) string { return c.nearest(date, 1) }

func (c WorkCalendar) nearest(date string, way int) string {
	if date == "" {
		return ""
	}
	day := parseDay(date)
	for range farthest {
		if found := day.Format(time.DateOnly); c.Works(found) {
			return found
		}
		day = day.AddDate(0, 0, way)
	}

	return date
}

// Later goes forward by so many days with work, from the first one that is not before the date.
func (c WorkCalendar) Later(date string, days int) string { return c.walk(date, days, 1) }

// Earlier goes back by so many days with work, from the last one that is not after the date.
func (c WorkCalendar) Earlier(date string, days int) string { return c.walk(date, days, -1) }

func (c WorkCalendar) walk(date string, days, way int) string {
	if date == "" {
		return ""
	}
	for date = c.nearest(date, way); days > 0; days-- {
		date = c.nearest(parseDay(date).AddDate(0, 0, way).Format(time.DateOnly), way)
	}

	return date
}

// Days lists the days with work from one date to another, with both, and no more than limit.
func (c WorkCalendar) Days(from, to string, limit int) (days []string) {
	if from == "" {
		return nil
	}
	for day := parseDay(from); len(days) < limit; day = day.AddDate(0, 0, 1) {
		date := day.Format(time.DateOnly)
		if date > to {
			break
		}
		if c.Works(date) {
			days = append(days, date)
		}
	}

	return days
}
