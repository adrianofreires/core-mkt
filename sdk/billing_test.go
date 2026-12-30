package sdk

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestTheChargesOfADeal(t *testing.T) {
	raw, err := os.ReadFile("../web/ui-kit/testdata/billing.json") // The browser reads it too.
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Why, Start, End, Until string
		Deal                   struct {
			Deal
			Month, Once int64
		}
		Charges, Partial      int
		Total                 *int64
		Monthly, Installments [][]any
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		deal := c.Deal.Deal
		deal.Start, deal.End = c.Start, c.End
		deal.Lines = []DealLine{
			{Bill: BillMonthly, Money: MoneyAgency, Quantity: 1, Price: c.Deal.Month},
			{Bill: BillOnce, Money: MoneyAgency, Quantity: 1, Price: c.Deal.Once},
			// Neither the money of others nor a commission counts.
			{Bill: BillMonthly, Money: MoneyOthers, Quantity: 2, Price: 777},
			{Bill: BillShare, Money: MoneyAgency, Percent: 1500, Least: 100},
		}
		monthly, once, all := deal.Monthly(c.Until), deal.Once(), deal.Charges(c.Until)
		partial := 0
		for _, charge := range all {
			if charge.Partial {
				partial++
			}
		}
		if len(all) != c.Charges || partial != c.Partial {
			t.Errorf("%s: %d charges, %d partial: %+v", c.Why, len(all), partial, all)
		}
		for i, want := range c.Monthly {
			if got := monthly[i]; got.Due != want[0] || got.Amount != int64(want[1].(float64)) || got.From != want[2] || got.To != want[3] {
				t.Errorf("%s: charge %d is %+v, want %v", c.Why, i, got, want)
			}
		}
		if len(once) != len(c.Installments) {
			t.Fatalf("%s: %+v", c.Why, once)
		}
		for i, want := range c.Installments {
			if once[i].Due != want[0] || once[i].Amount != int64(want[1].(float64)) {
				t.Errorf("%s: part %d is %+v, want %v", c.Why, i, once[i], want)
			}
		}
		total, ends := deal.Total()
		if ends != (c.Total != nil) || ends && total != *c.Total {
			t.Errorf("%s: the total is %d", c.Why, total)
		}
	}
}

func TestHowLongADealLasts(t *testing.T) {
	for _, c := range [][3]string{
		{"2027-01-15", "12", "2028-01-14"},
		{"2027-08-31", "6", "2028-02-28"},
		{"2027-01-01", "24", "2028-12-31"},
	} {
		if end := DealEnd(c[0], c[1], ""); end != c[2] || DealLasts(c[0], end) != c[1] {
			t.Errorf("%v: ends on %s, and lasts %s", c, end, DealLasts(c[0], end))
		}
	}
	if DealEnd("2027-01-15", LastsOpen, "2027-03-01") != "" || DealLasts("2027-01-15", "") != LastsOpen {
		t.Error("without an end")
	}
	if DealEnd("2027-01-15", LastsDate, "2027-03-01") != "2027-03-01" || DealLasts("2027-01-15", "2027-03-01") != LastsDate {
		t.Error("until a date")
	}
}

func TestReadDeal(t *testing.T) {
	read := func(change func(*Deal)) (Deal, string, int, error) {
		deal := NewDeal()
		deal.Lines = []DealLine{
			{Name: " Social media ", Money: MoneyAgency, Bill: BillMonthly, Quantity: 2, Price: 500, Percent: 7, Base: "sales", Least: 9},
			{Name: "Setup", Money: MoneyAgency, Bill: BillOnce, Quantity: 1, Price: 100},
			{Name: "Sales", Money: MoneyOthers, Bill: BillShare, Quantity: 5, Price: 5, Percent: 1500, Base: "sales", Least: 9},
		}
		change(&deal)
		raw, err := json.Marshal(deal)
		if err != nil {
			t.Fatal(err)
		}

		return ReadDeal(string(raw))
	}

	deal, problem, _, err := read(func(d *Deal) { d.Start = "2020-01-01" })
	if err != nil || problem != "" || deal.Start != "" {
		t.Fatal(deal, problem, err)
	}
	if line := deal.Lines[0]; line.Name != "Social media" || line.Percent != 0 || line.Base != "" || line.Least != 0 {
		t.Errorf("a price keeps a percentage: %+v", line)
	}
	if line := deal.Lines[2]; line.Money != MoneyAgency || line.Price != 0 || line.Quantity != 1 {
		t.Errorf("a commission keeps a price: %+v", line)
	}

	for want, change := range map[string]func(*Deal){
		"core.deal.name_missing":   func(d *Deal) { d.Lines[1].Name = "  " },
		"core.deal.quantity_wrong": func(d *Deal) { d.Lines[1].Quantity = 0 },
		"core.deal.percent_wrong":  func(d *Deal) { d.Lines[2].Percent = 10001 },
		"core.deal.too_long":       func(d *Deal) { d.Lines[1].Term = strings.Repeat("a", 161) },
		"core.deal.too_much":       func(d *Deal) { d.Lines[1].Price = -1 },
		"core.deal.parts_differ":   func(d *Deal) { d.Parts = []Installment{{"2027-01-01", 60}, {"2027-02-01", 39}} },
		"core.deal.part_wrong":     func(d *Deal) { d.Parts = []Installment{{"2027-02-30", 100}} },
		"core.deal.part_wrong ":    func(d *Deal) { d.Parts = []Installment{{"", 100}} },
	} {
		if _, problem, _, err := read(change); problem != strings.TrimSpace(want) || err != nil {
			t.Errorf("%s: %q, %v", want, problem, err)
		}
	}
	for name, change := range map[string]func(*Deal){
		"every":    func(d *Deal) { d.Every = 2 },
		"day":      func(d *Deal) { d.Day = 32 },
		"when":     func(d *Deal) { d.When = "" },
		"bill":     func(d *Deal) { d.Lines[0].Bill = "week" },
		"nul":      func(d *Deal) { d.Lines[0].Needs = "a\x00b" },
		"too many": func(d *Deal) { d.Lines = make([]DealLine, MaxDealLines+1) },
	} {
		if _, _, _, err := read(change); !errors.Is(err, ErrDeal) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// With nothing to charge once, there is nothing to divide.
	if deal, _, _, _ := read(func(d *Deal) { d.Lines, d.Split, d.First = d.Lines[:1], 4, "2027-01-01" }); deal.Split != 1 || deal.First != "" {
		t.Errorf("%+v", deal)
	}
}
