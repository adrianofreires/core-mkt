package custom

import (
	"strings"
	"testing"
)

func TestANumberKeepsEveryDigit(t *testing.T) {
	for _, test := range []struct {
		kind             Kind
		currency         string
		sent, kept, show string // Without kept, the field refuses it.
	}{
		{Number, "", "1500.50", "1500.5", "1500.5"},
		{Number, "", "-0", "0", "0"},
		{Number, "", "1.23456", "", ""},
		{Number, "", "1,5", "", ""},
		{Money, "BRL", "2500.1", "250010", "2500.1"},
		{Money, "BRL", "-0.05", "-5", "-0.05"},
		{Money, "BRL", "999999999999999.99", "99999999999999999", "999999999999999.99"},
		{Money, "JPY", "1500", "1500", "1500"},
		{Money, "JPY", "1500.5", "", ""},
		{Money, "KWD", "1.005", "1005", "1.005"},
		{Duration, "", "10.5", "630", "10.5"},
		{Duration, "", "0.3333", "20", "0.3333"},
		{Duration, "", "-1", "", ""},
		{Duration, "", "100001", "", ""},
	} {
		field := Field{Kind: test.kind, Currency: test.currency}
		kept, ok := field.Keep(test.sent)
		if ok != (test.kept != "") || ok && kept != test.kept {
			t.Errorf("%s %s keeps %q as %q, %v, want %q", test.kind, test.currency, test.sent, kept, ok, test.kept)

			continue
		}
		if ok && field.Show(kept) != test.show {
			t.Errorf("%s %s shows %q as %q, want %q", test.kind, test.currency, kept, field.Show(kept), test.show)
		}
	}
}

func TestAFilterThatSaysNothingIsNone(t *testing.T) {
	for kind, chosen := range map[Kind]string{Number: "a..b", Money: "..", Time: "25:00..", Date: "late", Text: "~ "} {
		if asked := (Field{Kind: kind, Currency: "BRL"}).Ask([]string{chosen}); asked != nil {
			t.Errorf("%s reads %q as %+v", kind, chosen, asked)
		}
	}
	asked := (Field{Kind: Money, Currency: "BRL"}).Ask([]string{"100..500.50", None})
	if asked == nil || asked.From != "10000" || asked.To != "50050" || !asked.Without || asked.Range() != "100..500.5 BRL" {
		t.Errorf("a range of money is %+v", asked)
	}
}

func TestAnAmountKeepsItsCurrency(t *testing.T) {
	field := Field{Kind: Money, Currency: "BRL"}
	for sent, want := range map[string][2]string{
		"1500.50 BRL": {"150050", "1500.5 BRL"},
		"1500.50":     {"150050", "1500.5 BRL"},
		"1500.50 EUR": {"150050 EUR", "1500.5 EUR"},
		"-5000 JPY":   {"-5000 JPY", "-5000 JPY"},
		"1.5 JPY":     {"", ""}, // Yen have no cents.
		"BRL":         {"", ""},
	} {
		kept, ok := field.KeepMoney(sent)
		if strings.Join(kept, " ") != want[0] || ok != (want[0] != "") {
			t.Errorf("%q becomes %v, %v", sent, kept, ok)

			continue
		}
		if ok && field.ShowMoney(kept) != want[1] {
			t.Errorf("%q shows as %q", sent, field.ShowMoney(kept))
		}
	}
	asked := field.Ask([]string{"100..500 JPY"})
	if asked == nil || asked.From != "100" || asked.To != "500" || asked.Currency != "JPY" || asked.base != "BRL" {
		t.Errorf("a range of yen is %+v", asked)
	}
}
