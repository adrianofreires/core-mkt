package sdk

import "testing"

func TestDecimal(t *testing.T) {
	for text, want := range map[string]string{
		"1500.50": "1500.5", "007": "7", "-0.10": "-0.1", "0.00": "0", "-0": "0", "12.3400": "12.34", "0.5": "0.5", "999999999999999": "999999999999999",
	} {
		if got, ok := Decimal(text, 2); !ok || got != want {
			t.Errorf("Decimal(%q) = %q, %v; want %q", text, got, ok, want)
		}
	}
	for _, text := range []string{"", "1,5", "1e9", ".5", "5.", "1.234", "NaN", "1000000000000000", "0x10", " 1"} {
		if got, ok := Decimal(text, 2); ok {
			t.Errorf("Decimal(%q) = %q; want a refusal", text, got)
		}
	}
}

func TestPeriod(t *testing.T) {
	for text, want := range map[string]bool{
		"2026-03-01..2026-03-31": true, "2026-03-01..": true, "..2026-03-31": true, "2026-03-01..2026-03-01": true,
		"": false, "..": false, "2026-03-01": false, "2026-03-31..2026-03-01": false, "2026-02-30..": false, "0001-01-01..": false,
	} {
		if _, _, ok := Period(text); ok != want {
			t.Errorf("Period(%q) = %v", text, ok)
		}
	}
}

func TestNarrow(t *testing.T) {
	for name, one := range map[string]struct {
		narrow *Narrow
		parent string
		want   string
	}{
		"nothing":      {nil, "t.parent_id", ""},
		"nothing left": {&Narrow{Only: []string{}}, "", "\n\t\t  AND (t.id = ANY($1::uuid[]))"},
		"all but some": {&Narrow{Except: []string{"a"}, Whole: true}, "t.parent_id", "\n\t\t  AND (NOT t.id = ANY($1::uuid[]))\n\t\t  AND (t.parent_id IS NULL)"},
		"no parts":     {&Narrow{Whole: true}, "", ""},
	} {
		where := NewWhere()
		where.Narrow(ListQuery{Narrow: one.narrow}, "t.id", one.parent)
		if got := where.String(); got != one.want {
			t.Errorf("%s: %q, want %q", name, got, one.want)
		}
	}
}
