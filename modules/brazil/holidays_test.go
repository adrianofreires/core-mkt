package brazil

import (
	"slices"
	"testing"
)

func TestEaster(t *testing.T) {
	// The earliest and the latest that there are, and years where simpler formulas are wrong.
	for year, want := range map[int]string{
		1818: "1818-03-22", 1943: "1943-04-25", 1954: "1954-04-18", 1981: "1981-04-19", 2000: "2000-04-23", 2024: "2024-03-31",
		2025: "2025-04-20", 2026: "2026-04-05", 2027: "2027-03-28", 2028: "2028-04-16", 2038: "2038-04-25", 2049: "2049-04-18",
	} {
		if got := easter(year).Format("2006-01-02"); got != want {
			t.Errorf("Easter of %d is on %s, want %s", year, got, want)
		}
	}
}

func TestTheHolidaysOfAYear(t *testing.T) {
	year := func(year int, optional bool) (dates []string) {
		for _, one := range holidays() {
			if one.Optional == optional {
				dates = append(dates, one.Days(year)...)
			}
		}

		return dates
	}
	// Those of the ordinance of the federal government for 2026 (MGI 11,460 of 2025).
	if got := year(2026, false); !slices.Equal(got, []string{
		"2026-01-01", "2026-04-03", "2026-04-21", "2026-05-01", "2026-09-07", "2026-10-12", "2026-11-02", "2026-11-15", "2026-11-20", "2026-12-25",
	}) {
		t.Errorf("the national ones are %q", got)
	}
	if got := year(2026, true); !slices.Equal(got, []string{
		"2026-02-16", "2026-02-17", "2026-02-18", "2026-06-04", "2026-06-05", "2026-12-24", "2026-12-31",
	}) {
		t.Errorf("the optional ones are %q", got)
	}
	if got := year(2023, false); len(got) != 9 || slices.Contains(got, "2023-11-20") {
		t.Errorf("before the law of 2023 there were %q", got)
	}
}
