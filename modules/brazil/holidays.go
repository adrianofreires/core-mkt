package brazil

import (
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

// holidays are the national ones, as the federal government lists them every year, and the days on which it lets public
// servants stay home, which each agency decides on. Those of states and cities are not here: there are thousands, and no
// official list has them all.
//
// Good Friday is a religious holiday, which Law 9,093 of 1995 leaves to the cities, but the government lists it as a
// national one. The others are in Laws 662 of 1949, 6,802 of 1980, 10,607 of 2002, and 14,759 of 2023.
func holidays() []sdk.PublicHoliday {
	return []sdk.PublicHoliday{
		{ID: "new_year", Days: on(time.January, 1)},
		{ID: "good_friday", Days: fromEaster(-2)},
		{ID: "tiradentes", Days: on(time.April, 21)},
		{ID: "labour_day", Days: on(time.May, 1)},
		{ID: "independence", Days: on(time.September, 7)},
		{ID: "aparecida", Days: on(time.October, 12)},
		{ID: "all_souls", Days: on(time.November, 2)},
		{ID: "republic", Days: on(time.November, 15)},
		{ID: "black_awareness", Days: func(year int) []string {
			if year < 2024 { // Before the law, only some cities and states had it.
				return nil
			}

			return on(time.November, 20)(year)
		}},
		{ID: "christmas", Days: on(time.December, 25)},

		{ID: "carnival", Optional: true, Days: fromEaster(-48, -47)},
		{ID: "ash_wednesday", Optional: true, Days: fromEaster(-46)},
		{ID: "corpus_christi", Optional: true, Days: fromEaster(60)},
		{ID: "corpus_christi_friday", Optional: true, Days: fromEaster(61)},
		{ID: "christmas_eve", Optional: true, Days: on(time.December, 24)},
		{ID: "new_year_eve", Optional: true, Days: on(time.December, 31)},
	}
}

func on(month time.Month, day int) func(int) []string {
	return func(year int) []string {
		return []string{time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)}
	}
}

func fromEaster(days ...int) func(int) []string {
	return func(year int) (dates []string) {
		for _, n := range days {
			dates = append(dates, easter(year).AddDate(0, 0, n).Format(time.DateOnly))
		}

		return dates
	}
}

// easter is the Sunday of Easter in the Gregorian calendar, by the algorithm of Meeus, Jones, and Butcher.
func easter(year int) time.Time {
	a, b, c := year%19, year/100, year%100
	h := (19*a + b - b/4 - (b-(b+8)/25+1)/3 + 15) % 30
	l := (32 + 2*(b%4) + 2*(c/4) - h - c%4) % 7
	n := h + l - 7*((a+11*h+22*l)/451) + 114

	return time.Date(year, time.Month(n/31), n%31+1, 0, 0, 0, 0, time.UTC)
}
