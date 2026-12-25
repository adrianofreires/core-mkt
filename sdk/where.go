package sdk

import (
	"fmt"
	"strings"
	"time"
)

// Where builds the conditions of a query whose filters a person chooses. The values always go as
// parameters, never in the text.
type Where struct {
	text strings.Builder
	// Args are the values of the query, in order.
	Args []any
}

// NewWhere starts with the values that the rest of the query uses as $1, $2, and so on.
func NewWhere(args ...any) *Where { return &Where{Args: args} }

// And adds a condition. Each ? in it stands for one of args.
func (w *Where) And(condition string, args ...any) {
	parts := strings.Split(condition, "?")
	if len(parts) != len(args)+1 {
		panic(fmt.Sprintf("sdk: %d values for the condition %q", len(args), condition))
	}
	w.text.WriteString("\n\t\t  AND (" + parts[0])
	for i, part := range parts[1:] {
		w.text.WriteString(w.Arg(args[i]) + part)
	}
	w.text.WriteString(")")
}

// Arg adds a value and returns its parameter, such as $3.
func (w *Where) Arg(value any) string {
	w.Args = append(w.Args, value)

	return fmt.Sprintf("$%d", len(w.Args))
}

// String returns the conditions, each one after an AND.
func (w *Where) String() string { return w.text.String() }

// The choices of a filter of dates, besides a range such as 2026-03-01..2026-03-31, which may be open on
// one side.
const (
	DayLate  = "late" // Overdue.
	DayToday = "today"
	DayWeek  = "week"  // From today to 7 days from now.
	DayMonth = "month" // The same month as today.
	DayNone  = "none"  // Without a date.
)

// DayChoice returns what a person chose in a filter of dates, or an empty text for anything that is not
// one of the choices.
func DayChoice(chosen []string) string {
	if len(chosen) == 0 {
		return ""
	}
	switch chosen[0] {
	case DayLate, DayToday, DayWeek, DayMonth, DayNone:
		return chosen[0]
	}
	if from, to, ok := strings.Cut(chosen[0], ".."); ok && isDay(from) && isDay(to) && from+to != "" {
		return chosen[0]
	}

	return ""
}

func isDay(text string) bool {
	_, err := time.Parse(time.DateOnly, text)

	return text == "" || err == nil
}

// Day adds the condition of a filter of dates on a column. Today is that of [Tx.Today], and running is a
// condition on the records that can be overdue. Without a choice it adds nothing.
func (w *Where) Day(column, choice, today, running string) {
	switch choice {
	case "":
	case DayLate:
		w.And(running+" AND "+column+" < ?::date", today)
	case DayToday:
		w.And(column+" = ?::date", today)
	case DayWeek:
		w.And(column+" BETWEEN ?::date AND ?::date + 7", today, today)
	case DayMonth:
		w.And("DATE_TRUNC('month', "+column+") = DATE_TRUNC('month', ?::date)", today)
	case DayNone:
		w.And(column + " IS NULL")
	default:
		from, to, _ := strings.Cut(choice, "..")
		w.And(column+" BETWEEN COALESCE(NULLIF(?, '')::date, '-infinity') AND COALESCE(NULLIF(?, '')::date, 'infinity')", from, to)
	}
}
