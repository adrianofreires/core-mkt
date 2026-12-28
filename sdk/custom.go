package sdk

import (
	"math/big"
	"regexp"
	"strings"
	"time"
)

// Every kind of record of a module has the custom fields that the agency creates in the settings. The Core keeps
// their values, and draws them in the form, on the page, in the list, in the filters, in an import, and in an
// export. A module only has to:
//
//   - call [Where.Narrow] in List, Board, and Matching, which is how a filter of a custom field reaches its query;
//   - put the ID of each record in [Table.IDs] and [DocumentPart.ID] of what it exports;
//   - call [Tx.CopyFields] where it creates a record from another one, outside of Save.

// Narrow is what the filters of the custom fields leave of a list.
type Narrow struct {
	// Only has the IDs that pass, or is nil when nothing limits them. Except has those that do not pass.
	Only   []string
	Except []string
	// Whole leaves out the records that are parts of another one.
	Whole bool
}

// Narrow adds the filters of the custom fields to a query, or nothing when there are none. id is the column of the
// ID of the record, such as "t.id", and parent that of its whole, or empty for a kind without parts.
func (w *Where) Narrow(q ListQuery, id, parent string) {
	if q.Narrow == nil {
		return
	}
	if q.Narrow.Only != nil {
		w.And(id+" = ANY(?::uuid[])", q.Narrow.Only)
	}
	if len(q.Narrow.Except) > 0 {
		w.And("NOT "+id+" = ANY(?::uuid[])", q.Narrow.Except)
	}
	if q.Narrow.Whole && parent != "" {
		w.And(parent + " IS NULL")
	}
}

// CustomFieldsName is the name of the field that [CustomFields] makes.
const CustomFieldsName = "custom"

// CustomFields is the place of the custom fields of a kind of record in a form. Without it, they come at the end.
// value is what [Tx.FieldsOf] returned for a record like this one, such as a template, or empty. Only the form of a
// [Library] receives it back, in [Values], to keep it.
func CustomFields(kind, value string) Field {
	return Field{Name: CustomFieldsName, Kind: FieldCustom, Label: kind, Value: []string{value}}
}

// CustomValue is a custom field of a record on its page. The Core makes it.
type CustomValue struct {
	Name string `json:"name"`
	Cell Cell   `json:"cell"`
	Wide bool   `json:"wide,omitzero"`
}

// Color is a code such as #0F6B5C.
var colorCode = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// Color returns the code of a color in capital letters, and whether the text was one.
func Color(text string) (string, bool) { return strings.ToUpper(text), colorCode.MatchString(text) }

var decimalNumber = regexp.MustCompile(`^-?[0-9]{1,15}(\.[0-9]+)?$`)

// Decimal returns a number such as 1500.5 without the zeros that say nothing, and whether the text was one with at
// most this many decimal places. It is never a float, so it keeps what the person wrote.
func Decimal(text string, places int) (string, bool) {
	if !decimalNumber.MatchString(text) {
		return "", false
	}
	number, _ := new(big.Rat).SetString(text)
	whole, part, _ := strings.Cut(text, ".")
	part = strings.TrimRight(part, "0")
	if len(part) > places {
		return "", false
	}
	if number.Sign() == 0 {
		return "0", true
	}
	sign := ""
	if strings.HasPrefix(whole, "-") {
		sign, whole = "-", whole[1:]
	}
	if whole = strings.TrimLeft(whole, "0"); whole == "" {
		whole = "0"
	}
	if part != "" {
		part = "." + part
	}

	return sign + whole + part, true
}

// Period returns the two civil dates of a text such as 2026-03-01..2026-03-31, which may be open on one side, and
// whether it was one.
func Period(text string) (from, to string, ok bool) {
	from, to, ok = strings.Cut(text, "..")
	for _, day := range []string{from, to} {
		if at, err := time.Parse(time.DateOnly, day); day != "" && (err != nil || at.Year() < 1900) {
			return "", "", false
		}
	}

	return from, to, ok && from+to != "" && (from == "" || to == "" || from <= to)
}
