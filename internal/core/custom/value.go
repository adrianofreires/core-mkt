package custom

import (
	"math"
	"strconv"
	"strings"

	"golang.org/x/text/currency"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// Places is how many decimal places a number has at most.
	Places = 4
	// maxMinutes is that of a duration: 100000 hours, as in a field of hours.
	maxMinutes = 100000 * 60
)

// Scale is how many decimal places a currency has.
func Scale(code string) int {
	unit, err := currency.ParseISO(code)
	if err != nil {
		return 2
	}
	places, _ := currency.Standard.Rounding(unit)

	return places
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
