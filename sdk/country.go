package sdk

import (
	"slices"
	"strings"
	"unicode"
)

// CountryPack is a [Module] of the kind country_pack that knows the documents and the addresses of a country (EM-84). The
// Core has the forms, the import, and the custom fields, and asks the pack that the agency turned on. Without one, they
// take any text.
type CountryPack interface {
	Module
	Country() Country
}

// Country is what a [CountryPack] knows.
type Country struct {
	// Code is ISO 3166-1 alpha-2. Only one pack of an installation may have it.
	Code string
	// Documents identify a client. Of tells which clients have each one, and each kind of client has one at most.
	Documents []LegalDocument
	// Words are the names that files give to a column with the document, in lowercase and without accents.
	Words []string
	// PostalCode is nil in a country without one.
	PostalCode *Format
	// IdentityCard is the key of the name of another number that identifies a person in a contract, such as
	// brazil.identity.rg, or empty. After it, _issuer names who gave it, and _issuer_help says how to write that. Nobody
	// checks the number.
	IdentityCard string
	// Regions are the codes of the states, in the order of the list, or empty to let people write.
	Regions []string
	// Holidays are those of the whole country, and the days off that each agency decides on (EM-96). The texts holidays_about,
	// of the days that it decides on, and optional_holiday, the name of such a day, are then needed, after the module and
	// ".module.", and optional_holidays too, their heading.
	Holidays []PublicHoliday
	// SignPlaces are where the people of the country may sign, besides on paper and in a service, such as govbr. Each one has
	// the text sign_ and its name, after the module and a dot.
	SignPlaces []string
	// Deals is what is usual in a contract of the country, or nil.
	Deals *CountryDeals
	// Indices are those by which the price of a contract rises, or nil.
	Indices *CountryIndices
	// Unsaid returns the key of something that the text of a document should say before people sign it, or an empty text. It
	// receives the words without marks, and it only warns. It may be nil.
	Unsaid func(text string) string
	// Laws name the warnings about the law that the pack gives, for its settings. Each one has the texts law_ and its name, and
	// the same with _about, after the module and a dot.
	Laws []string
}

// CountryDeals is what is usual in the contracts of a country. An agency changes all of it in each contract.
type CountryDeals struct {
	// Currency is the one of the country, and Foreign the key of what someone has to know before a contract in another
	// one, or empty.
	Currency string
	Foreign  string
	// Fine is a part of a late amount, and Interest one for each month, both in hundredths of a percent.
	Fine, Interest int64
	// InWords writes an amount in minor units as a contract says it, such as "mil reais", or returns an empty text for a
	// currency or a language that it does not know. It may be nil.
	InWords func(minor int64, currency, locale string) string
	// Early returns the key of a warning about an amount that rises again on a day, when it began or last rose on since, or an
	// empty text. The text receives {date}. It may be nil.
	Early func(since, on string) string
}

// PublicHoliday is a holiday that a [CountryPack] knows, in every year. The Core puts it in the calendar of an agency that
// turned the module on, and stores only what the agency chose, so a correction reaches everyone with the next version.
type PublicHoliday struct {
	// ID names it in what the agencies chose, so it never changes, nor goes to another holiday. Its name is the text
	// <module>.holiday.<id>, and <id>_about is a hint that it may have.
	ID string
	// Optional is a day off only where the agency turns it on.
	Optional bool
	// Days are its civil dates in a year, in a row and in order, or none in a year without it. It calculates, and never asks
	// anything outside.
	Days func(year int) []string
}

// ClientKind is what a client is.
type ClientKind string

const (
	Organization ClientKind = "organization"
	Individual   ClientKind = "person"
)

// LegalDocument is the number that identifies the clients of a kind.
type LegalDocument struct {
	Format
	Of ClientKind `json:"of"`
}

// Format is how a number is written, and how to know that nobody mistyped it. The browser follows the same rules, in
// web/ui-kit/country-number.ts, so there is no function here.
//
// Label is the key of its name, such as brazil.format.cnpj, and its last part names the kind. The module also has the
// texts of these keys, after Label: _about, for whoever creates a custom field; _wrong, for a number that does not
// check; _kept, for one that was already wrong and may stay; and, for a document, _notice, on the page of the client.
// With a Lookup: _find, on the button; _switch, in the settings; _missing, when the service does not know it; and, for a
// postal code, _filled and _partial, when it says the street and when it does not.
type Format struct {
	Label string `json:"label"`
	// Mask has 0 for a digit, A for a digit or a letter, and everything else as it is, such as 000.000.000-00.
	Mask string `json:"mask"`
	// Weights are those of each check digit, which are the last characters. Each one multiplies the characters from the
	// first, a letter counting as its ASCII code less 48, and the digit is 11 less the rest by 11, or 0 when it is over 9.
	Weights [][]int `json:"weights"`
	// Example is a number that checks, for the model spreadsheet.
	Example string `json:"example"`
	// Lookup finds what a service outside knows of the number, or is nil: then the number never leaves.
	Lookup *Lookup `json:"-"`
}

// Lookup asks a service outside about a number, when someone presses the button. The Core makes the request, because a
// module does not reach the network, and sends nothing but what URL has.
type Lookup struct {
	// Service is the name of who answers, for the settings.
	Service string
	// URL is the address for a number, which has only its digits and letters. It starts with https, and the service has to
	// answer 404 for what it does not know.
	URL func(number string) string
	// Read finds what matters in the answer.
	Read func(body []byte) (Finding, error)
}

// Finding is what a service knows. An empty value is one that it does not know.
type Finding struct {
	Name       string `json:"name"`
	LegalName  string `json:"legalName"`
	Email      string `json:"email"`
	Phone      string `json:"phone"`
	PostalCode string `json:"postalCode"`
	Street     string `json:"street"`
	Number     string `json:"number"`
	Extra      string `json:"extra"`
	District   string `json:"district"`
	City       string `json:"city"`
	Region     string `json:"region"`
	// Status is the key of a text about a company, and Warning that of why to think twice before working with it, or empty.
	Status  string `json:"status"`
	Warning string `json:"warning"`
	// Day is the civil date of the data, or empty.
	Day string `json:"day"`
}

// Kind is the last part of Label, such as cnpj.
func (f Format) Kind() string { return f.Label[strings.LastIndex(f.Label, ".")+1:] }

// NumberKey is a number without its marks, in capitals.
func NumberKey(text string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsLetter(c) || unicode.IsDigit(c) {
			return unicode.ToUpper(c)
		}

		return -1
	}, text)
}

// Write puts the marks in as much of a number as there is, and leaves out what does not fit.
func (f Format) Write(text string) string {
	rest := []rune(NumberKey(text))
	var out, marks strings.Builder
	for _, slot := range f.Mask {
		if slot != '0' && slot != 'A' {
			marks.WriteRune(slot)

			continue
		}
		for len(rest) > 0 && !fits(slot, rest[0]) {
			rest = rest[1:]
		}
		if len(rest) == 0 {
			break
		}
		out.WriteString(marks.String())
		out.WriteRune(rest[0])
		marks.Reset()
		rest = rest[1:]
	}

	return out.String()
}

func fits(slot, c rune) bool { return c >= '0' && c <= '9' || slot == 'A' && c >= 'A' && c <= 'Z' }

func (f Format) slots() []rune {
	return slices.DeleteFunc([]rune(f.Mask), func(slot rune) bool { return slot != '0' && slot != 'A' })
}

// Check returns the number with its marks, and whether it is one.
func (f Format) Check(text string) (string, bool) {
	key, slots := []rune(NumberKey(text)), f.slots()
	if len(key) != len(slots) {
		return "", false
	}
	same := true
	for i, c := range key {
		if !fits(slots[i], c) {
			return "", false
		}
		same = same && c == key[0]
	}
	if len(f.Weights) > 0 && same { // The digits of 111.111.111-11 are right, but nobody has it.
		return "", false
	}
	for i, weights := range f.Weights {
		sum := 0
		for at, weight := range weights {
			sum += int(key[at]-'0') * weight
		}
		digit := 11 - sum%11
		if digit > 9 {
			digit = 0
		}
		if int(key[len(key)-len(f.Weights)+i]-'0') != digit {
			return "", false
		}
	}

	return f.Write(text), true
}

// Restore is [Format.Check] for a number from a spreadsheet, which may have lost the zeros that it started with: up to
// three where check digits prove that they were there, and one where nothing does.
func (f Format) Restore(text string) (string, bool) {
	key, most := NumberKey(text), 1
	if len(f.Weights) > 0 {
		most = 3
	}
	missing := len(f.slots()) - len(key)
	if key == "" || missing < 0 || missing > most || strings.ContainsFunc(key, unicode.IsLetter) && missing > 0 {
		return "", false
	}

	return f.Check(strings.Repeat("0", missing) + key)
}
