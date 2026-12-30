package sdk

import (
	"math/big"
	"slices"
	"time"
)

// This file has the price indices of a country, such as those of the inflation, by which a contract rises (EM-110). A person
// presses a button, and the Core asks the service: only the index and the months leave. The Core keeps the months that came,
// so a percentage is always calculated here, and never believed when a browser says it.

// CountryIndices are the price indices that a [CountryPack] knows where to find. The texts of these keys are then needed, after
// the module and ".index.": switch and switch_about, in the settings; off, while the agency turned the search off; hint, where
// somebody writes the name of an index; unknown, about the index {name}, which the service does not have; title, with {name}, and
// title_many, above the button; told, with {publisher}, below a number; source, with {name}, {from}, {to}, and {day}, for where a
// number came from; and down, while nobody answers.
type CountryIndices struct {
	// Service is the name of who answers, for the log.
	Service string
	List    []PriceIndex
}

// PriceIndex is a number that says, month by month, how much prices changed.
type PriceIndex struct {
	// Name is how contracts write it, and Publisher who calculates it. Both are proper names, the same in every language.
	Name, Publisher string
	// URL is the address with the months from one to another, both included and written as 2026-03. It starts with https. The
	// service may answer 404 when it has none of them.
	URL func(from, to string) string
	// Read finds the months in the answer. It leaves out one without a number, and never counts it as zero.
	Read func(body []byte) ([]IndexMonth, error)
}

// IndexMonth is how much an index changed in a month such as 2026-03, in hundredths of a percent.
type IndexMonth struct {
	Month string `json:"month"`
	Rate  int64  `json:"rate"`
}

// IndexAbout is an index that the agency may use. Texts is the start of the keys of [CountryIndices].
type IndexAbout struct {
	Name, Publisher, Texts string
	// On is false while the agency turned the search off.
	On bool
}

// IndexSpan is what somebody may search: the months of an index for one record.
type IndexSpan struct {
	Name      string `json:"name"`
	Publisher string `json:"publisher"`
	Texts     string `json:"texts"`
	From      string `json:"from"`
	To        string `json:"to"`
	// Fixed says that these months follow those of the last time, so that nobody may use earlier ones: one would count twice.
	Fixed bool `json:"fixed,omitzero"`
}

// IndexRun is what an index accumulated in some months.
type IndexRun struct {
	Name   string       `json:"name"`
	From   string       `json:"from"`
	To     string       `json:"to"`
	Months []IndexMonth `json:"months"`
	// Percent is what the months make together, in hundredths, or zero while one is Missing.
	Percent int64 `json:"percent"`
	// Missing is the first month without a number, or empty.
	Missing string `json:"missing,omitempty"`
	// Source says where the number came from, in the language of the person.
	Source string `json:"source"`
}

// IndexBack is how many months back a span may go while the last ones are not out.
const IndexBack = 6

const monthOnly = "2006-01"

// AddToMonth moves a month such as 2026-03, and returns an empty text for something else.
func AddToMonth(month string, months int) string {
	at, err := time.Parse(monthOnly, month)
	if err != nil {
		return ""
	}

	return at.AddDate(0, months, 0).Format(monthOnly)
}

// MonthText writes 2026-03 as 03/2026.
func MonthText(month string) string {
	at, err := time.Parse(monthOnly, month)
	if err != nil {
		return month
	}

	return at.Format("01/2006")
}

// Back is the same number of months, up to an earlier one.
func (s IndexSpan) Back(months int) IndexSpan {
	s.From, s.To = AddToMonth(s.From, -months), AddToMonth(s.To, -months)

	return s
}

// Until is the span that ends in a month: this one, or one that goes back a little when it may. Any other is none.
func (s IndexSpan) Until(month string) (IndexSpan, bool) {
	for back := range IndexBack + 1 {
		if one := s.Back(back); one.To == month && (back == 0 || !s.Fixed) {
			return one, true
		}
	}

	return s, false
}

// Run finds the months of a span among those that somebody knows, in any order.
func (s IndexSpan) Run(known []IndexMonth) IndexRun {
	run := IndexRun{Name: s.Name, From: s.From, To: s.To, Months: []IndexMonth{}}
	for month := s.From; month != "" && month <= s.To; month = AddToMonth(month, 1) {
		at := slices.IndexFunc(known, func(one IndexMonth) bool { return one.Month == month })
		if at < 0 {
			run.Missing = month

			break
		}
		run.Months = append(run.Months, known[at])
	}
	if run.Missing == "" {
		run.Percent = Accumulated(run.Months)
	}

	return run
}

// Accumulated is what some months make together, in hundredths of a percent. Each one counts on top of the others, so they
// multiply: their sum is another number. Only the end is rounded, with a half away from zero.
func Accumulated(months []IndexMonth) int64 {
	const whole = 100_00
	top, bottom := big.NewInt(1), big.NewInt(1)
	for _, one := range months {
		top.Mul(top, big.NewInt(whole+one.Rate))
		bottom.Mul(bottom, big.NewInt(whole))
	}
	// (top / bottom - 1) * whole, rounded.
	top.Sub(top, bottom).Mul(top, big.NewInt(2*whole))
	if top.Sign() < 0 {
		top.Sub(top, bottom)
	} else {
		top.Add(top, bottom)
	}

	return top.Quo(top, bottom.Mul(bottom, big.NewInt(2))).Int64()
}

// Knows reports whether a name that somebody wrote in a contract is this index: IPCA, ipca, and IPCA/IBGE are the same one, and
// IPCA-E is another.
func (a IndexAbout) Knows(name string) bool {
	key := NumberKey(name)

	return key == NumberKey(a.Name) || key == NumberKey(a.Name+a.Publisher)
}
