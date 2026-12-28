package sdk

import (
	"encoding/json"
	"errors"
	"slices"
	"time"
)

// Units of a [RepeatRule].
const (
	RepeatDay   = "day"
	RepeatWeek  = "week"
	RepeatMonth = "month"
	RepeatYear  = "year"
)

// The names of the actions of a kind of record that repeats: see [Repeating]. RepeatSet receives a rule as
// JSON in "rule", and RepeatFrom makes the next ones follow the date that the record has now. [Deletion.Skip]
// deletes only this one.
const (
	RepeatSet  = "repeat_set"
	RepeatStop = "repeat_stop"
	RepeatFrom = "repeat_from"
)

// RepeatRule says when a record comes back. It counts from a base, the civil date that the rule gave to the
// record of now, so that putting one turn off does not move the others. The browser has the same rules in
// resources/js/records/repeat.ts, to show the next dates while the person chooses.
type RepeatRule struct {
	Every int    `json:"every"` // From 1 to 99 units.
	Unit  string `json:"unit"`
	// Weekdays are for weeks, from 0 on Monday to 6 on Sunday.
	Weekdays []int `json:"weekdays"`
	// By is "date", for the day Day of the month, or "weekday", for the Nth Weekday of it. The fifth is the
	// last one. Day stays, so that what is due on the 31st comes back to it after February.
	By      string `json:"by"`
	Day     int    `json:"day"`
	Nth     int    `json:"nth"`
	Weekday int    `json:"weekday"`
	// End is "never", "date", which is Until, or "count", for Count more times after this one.
	End   string `json:"end"`
	Until string `json:"until"`
	Count int    `json:"count"`
	// When is "calendar", or "done" to wait until this one is done.
	When string `json:"when"`
	// Weekend is "keep", or "monday" for the next day with work when the date has none. It has this name because it
	// was only about weekends before 0.5.0, and the rules that people saved have it.
	Weekend string `json:"weekend"`
	// Name is that of the next ones, where {month} and {year} are those of their date.
	Name string `json:"name"`
	// Ahead is how many days before its start a record is created.
	Ahead int `json:"ahead"`
}

// ErrRepeat refuses a rule that no screen sends.
var ErrRepeat = errors.New("sdk: this is not a rule of a repetition")

// ParseRepeat reads a rule that a browser sent, for a record whose date is base.
func ParseRepeat(raw, base string) (r RepeatRule, err error) {
	if json.Unmarshal([]byte(raw), &r) != nil {
		return r, ErrRepeat
	}
	r.Weekdays = slices.Sorted(slices.Values(r.Weekdays))
	// What is due on the 31st is still about the 31st on 28 February.
	day := parseDay(base)
	if last := day.AddDate(0, 1, -day.Day()).Day(); r.Day < 1 || min(r.Day, last) != day.Day() {
		r.Day = day.Day()
	}
	if !r.valid() {
		return r, ErrRepeat
	}
	if r.End != "date" {
		r.Until = ""
	}
	if r.End != "count" {
		r.Count = 0
	}

	return r, nil
}

func (r RepeatRule) valid() bool {
	weekday := func(day int) bool { return day >= 0 && day <= 6 }
	days := slices.Compact(slices.Sorted(slices.Values(r.Weekdays)))
	switch {
	case r.Every < 1 || r.Every > 99 || r.Ahead < 0 || r.Ahead > 90 || len(days) != len(r.Weekdays):
		return false
	case !slices.Contains([]string{RepeatDay, RepeatWeek, RepeatMonth, RepeatYear}, r.Unit):
		return false
	case r.Unit == RepeatWeek && len(days) == 0 || slices.ContainsFunc(days, func(day int) bool { return !weekday(day) }):
		return false
	case r.By != "date" && (r.By != "weekday" || r.Nth < 1 || r.Nth > 5 || !weekday(r.Weekday)):
		return false
	case r.End != "never" && (r.End != "date" || r.Until == "" || !isDay(r.Until)) && (r.End != "count" || r.Count < 1 || r.Count > 999):
		return false
	case r.When != "calendar" && r.When != "done", r.Weekend != "keep" && r.Weekend != "monday":
		return false
	}

	return true
}

// From returns the rule counted from another date, which also is the day of the week or of the month from then on.
func (r RepeatRule) From(base string) RepeatRule {
	day := parseDay(base)
	r.Day = day.Day()
	r.Weekdays = slices.Sorted(slices.Values(r.Weekdays))
	if r.Unit == RepeatWeek && len(r.Weekdays) == 1 {
		r.Weekdays = []int{weekdayOf(day)}
	}
	if r.By == "weekday" {
		r.Weekday = weekdayOf(day)
		if last := day.AddDate(0, 0, 7).Month() != day.Month(); r.Nth != 5 || !last {
			r.Nth = (day.Day()-1)/7 + 1
		}
	}

	return r
}

// Next returns up to amount dates of the rule after base, before what Settle does to them.
func (r RepeatRule) Next(base string, amount int) []string {
	from := parseDay(base)
	if r.End == "count" {
		amount = min(amount, r.Count)
	}
	dates := []string{}
	add := func(day time.Time) (more bool) {
		date := day.Format(time.DateOnly)
		if date <= base {
			return true
		}
		if r.End == "date" && date > r.Until || day.Year() > 9999 {
			return false
		}
		dates = append(dates, date)

		return len(dates) < amount
	}
	if amount < 1 {
		return dates
	}
	for step := 0; ; step += r.Every {
		switch r.Unit {
		case RepeatDay:
			if !add(from.AddDate(0, 0, step)) {
				return dates
			}
		case RepeatWeek:
			monday := from.AddDate(0, 0, step*7-weekdayOf(from))
			for _, day := range r.Weekdays {
				if !add(monday.AddDate(0, 0, day)) {
					return dates
				}
			}
		default:
			months := step
			if r.Unit == RepeatYear {
				months *= 12
			}
			if !add(r.inMonth(time.Date(from.Year(), from.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC))) {
				return dates
			}
		}
	}
}

// inMonth is the day of the rule in the month that starts on first.
func (r RepeatRule) inMonth(first time.Time) time.Time {
	last := first.AddDate(0, 1, -1)
	if r.By == "date" {
		return first.AddDate(0, 0, min(r.Day, last.Day())-1)
	}
	if r.Nth == 5 {
		return last.AddDate(0, 0, -((weekdayOf(last) - r.Weekday + 7) % 7))
	}

	return first.AddDate(0, 0, (r.Weekday-weekdayOf(first)+7)%7+(r.Nth-1)*7)
}

// Settle returns the date of a turn after the rule for days without work.
func (r RepeatRule) Settle(date string, c WorkCalendar) string {
	if r.Weekend == "monday" {
		return c.Workday(date)
	}

	return date
}

// After returns the rule as the next record has it, with one time less to go.
func (r RepeatRule) After() RepeatRule {
	if r.End == "count" {
		r.Count--
	}

	return r
}

func parseDay(date string) time.Time {
	day, _ := time.Parse(time.DateOnly, date) // It comes from the database, or was checked before.

	return day
}

// weekdayOf is 0 on Monday, as in Europe and in ISO 8601.
func weekdayOf(day time.Time) int { return (int(day.Weekday()) + 6) % 7 }

// Repeating is the repetition of a record, on its page.
type Repeating struct {
	// Rule is nil for a record that does not repeat.
	Rule *RepeatRule `json:"rule"`
	// Start reports that the rule is about when the record starts, and not about when it is due.
	Start bool `json:"start"`
	// Base is the date that the rule counts from, and Date the one that the record has now.
	Base string `json:"base"`
	Date string `json:"date"`
	// Span is how many days the record takes, from its start to its due date.
	Span int `json:"span"`
	Turn int `json:"turn"`
	// Last reports that there is no next one.
	Last bool `json:"last"`
	// Born, NextStart, and NextDue are about the next one. What is missing is empty.
	Born      string `json:"born,omitempty"`
	NextStart string `json:"next_start,omitempty"`
	NextDue   string `json:"next_due,omitempty"`
	// Can reports that the person may change it.
	Can bool `json:"can"`
}
