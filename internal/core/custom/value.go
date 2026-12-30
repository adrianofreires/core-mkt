package custom

import (
	"math"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// Places is how many decimal places a number has at most.
	Places = 4
	// maxMinutes is that of a duration: 100000 hours, as in a field of hours.
	maxMinutes = 100000 * 60
)

// Scale is how many decimal places a currency has.
func Scale(code string) int { return sdk.CurrencyPlaces(code) }

// In is the field with another currency. Each value of a field of money has its own (EM-107).
func (f Field) In(currency string) Field {
	if f.Kind == Money && currency != "" {
		f.Currency = currency
	}

	return f
}

// Of is the field with the currency of a value: its second part, which only one that is not in f.Currency has. That one
// never changes, or the values without a second part would.
func (f Field) Of(value []string) Field {
	if len(value) < 2 {
		return f
	}

	return f.In(value[1])
}

// KeepMoney returns an amount as the field keeps it, from a text such as 1500.50 EUR. One without a currency is in that
// of the field.
func (f Field) KeepMoney(text string) ([]string, bool) {
	number, code, _ := strings.Cut(text, " ")
	minor, ok := f.In(code).Keep(number)
	switch {
	case !ok:
		return nil, false
	case code == "" || code == f.Currency:
		return []string{minor}, true
	}

	return []string{minor, code}, true
}

// ShowMoney is the opposite of [Field.KeepMoney].
func (f Field) ShowMoney(kept []string) string {
	of := f.Of(kept)

	return of.Show(kept[0]) + " " + of.Currency
}

// Decimals is how many places a person may write.
func (f Field) Decimals() int {
	if f.Kind == Money {
		return Scale(f.Currency)
	}

	return Places
}

// Keep returns a number as the field keeps it, from what a form sends, such as 1500.50: an amount becomes minor units,
// and hours become minutes. It reports whether the text was one.
func (f Field) Keep(text string) (string, bool) {
	text, ok := sdk.Decimal(text, f.Decimals())
	if !ok {
		return "", false
	}
	switch f.Kind {
	case Money:
		whole, part, _ := strings.Cut(text, ".")
		minor, err := strconv.ParseInt(whole+part+strings.Repeat("0", f.Decimals()-len(part)), 10, 64)

		return strconv.FormatInt(minor, 10), err == nil
	case Duration:
		hours, _ := strconv.ParseFloat(text, 64) // Decimal has checked it, and a minute is far above its precision.
		minutes := math.Round(hours * 60)

		return strconv.Itoa(int(minutes)), minutes >= 0 && minutes <= maxMinutes
	}

	return text, true
}

// Show is the opposite of [Field.Keep], as a form has it.
func (f Field) Show(kept string) string {
	switch {
	case kept == "":
		return ""
	case f.Kind == Money && f.Decimals() > 0:
		sign, digits := "", kept
		if digits[0] == '-' {
			sign, digits = "-", digits[1:]
		}
		places := f.Decimals()
		if len(digits) <= places {
			digits = strings.Repeat("0", places+1-len(digits)) + digits
		}
		text, _ := sdk.Decimal(sign+digits[:len(digits)-places]+"."+digits[len(digits)-places:], places)

		return text
	case f.Kind == Duration:
		minutes, _ := strconv.Atoi(kept)
		text, _ := sdk.Decimal(strconv.FormatFloat(float64(minutes)/60, 'f', Places, 64), Places)

		return text
	}

	return kept
}
