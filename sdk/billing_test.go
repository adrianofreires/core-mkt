package sdk

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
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

// A contract with everything that may happen to it, whose numbers somebody added up by hand: 6 months of 4,000, 6 of 4,800,
// and 24 of 5,016.
func changedDeal() Deal {
	of := func(start string, price int64, more ...DealLine) Deal {
		return Deal{Start: start, Day: 10, Split: 1, Lines: append([]DealLine{{Bill: BillMonthly, Money: MoneyAgency, Quantity: 1, Price: price}}, more...)}
	}
	deal := of("2025-02-01", 4_000_00)
	deal.Every, deal.When, deal.Part, deal.End = 1, DueBefore, PartStart, "2028-01-31"
	deal.Later = []Deal{of("2025-08-01", 4_800_00), of("2026-02-01", 5_016_00)}

	return deal
}

func TestADealThatChanged(t *testing.T) {
	deal := changedDeal()
	for day, want := range map[string]int64{
		"2025-02-01": 4_000_00, "2025-07-31": 4_000_00, "2025-08-01": 4_800_00, "2026-01-12": 4_800_00, "2026-02-01": 5_016_00, "2028-01-31": 5_016_00,
	} {
		if got := deal.On(day).Sum(BillMonthly, MoneyAgency); got != want {
			t.Errorf("on %s it is worth %d, want %d", day, got, want)
		}
	}
	if total, ends := deal.Total(); !ends || total != 173_184_00 {
		t.Errorf("the total is %d (%v), want 173.184,00", total, ends)
	}

	// Another one in the middle of a period of 28 days: 14 days of 5,016 and 14 of 7,503.50 are 6,259.75.
	once := DealLine{Bill: BillOnce, Money: MoneyAgency, Quantity: 1, Price: 900_00}
	deal.Later = append(deal.Later, Deal{Start: "2027-02-15", Day: 20, Split: 2, Lines: []DealLine{{Bill: BillMonthly, Money: MoneyAgency, Quantity: 1, Price: 7_503_50}, once}})
	at := map[string]Charge{}
	for _, charge := range deal.Monthly("") {
		at[charge.From] = charge
	}
	if got := at["2027-02-01"]; got.Amount != 6_259_75 || !got.Mixed || got.Partial || got.Due != "2027-02-10" {
		t.Errorf("the period of the change is %+v", got)
	}
	if got := at["2027-03-01"]; got.Amount != 7_503_50 || got.Mixed || got.Due != "2027-03-20" {
		t.Errorf("the period after the change is %+v", got)
	}
	parts := deal.Once()
	if len(parts) != 2 || parts[0].Due != "2027-02-15" || parts[0].Amount != 450_00 || parts[1].Due != "2027-03-15" || parts[1].Of != 2 {
		t.Errorf("what the change charges once is %+v", parts)
	}
	// 6 x 4,000 + 6 x 4,800 + 12 x 5,016 + 6,259.75 + 11 x 7,503.50 + 900.
	if total, _ := deal.Total(); total != 202_690_25 {
		t.Errorf("the total with the change is %d, want 202.690,25", total)
	}

	// It ends before that change, on a day that cuts the last period: 10 of 31 days of 5,016.
	deal.End = "2027-01-10"
	charges := deal.Monthly("")
	if last := charges[len(charges)-1]; last.Amount != 1_618_06 || !last.Partial || last.Mixed {
		t.Errorf("the last charge is %+v", last)
	}
	if len(deal.Once()) != 0 || deal.Whole(MoneyAgency) != 0 {
		t.Error("a change after the end charges something")
	}
}

func TestThePeriodsOfADeal(t *testing.T) {
	deal := changedDeal()
	if got := deal.Periods("2027-01-05", "2027-03-31"); !slices.Equal(got, []string{"2027-02-01", "2027-03-01"}) {
		t.Errorf("months: %v", got)
	}
	deal.Start, deal.Every = "2027-01-31", 3
	if got := deal.Periods("", "2027-08-01"); !slices.Equal(got, []string{"2027-01-31", "2027-04-30", "2027-07-31"}) {
		t.Errorf("every three months: %v", got)
	}
	deal.Every, deal.Part = 1, PartDays
	if got := deal.Periods("", "2027-03-01"); !slices.Equal(got, []string{"2027-01-31", "2027-02-01", "2027-03-01"}) {
		t.Errorf("by the calendar: %v", got)
	}
	// From nothing that repeats to something that does.
	deal = NewDeal()
	deal.Start, deal.End = "2027-01-01", "2027-04-30"
	deal.Later = []Deal{{Start: "2027-03-01", Day: 5, Lines: changedDeal().Lines}}
	if got := deal.Monthly(""); len(got) != 2 || got[0].From != "2027-03-01" || got[0].Due != "2027-03-05" {
		t.Errorf("only the change repeats: %+v", got)
	}
}

func TestThePiecesOfADeal(t *testing.T) {
	line := func(id string, pieces ...DealPieces) DealLine { return DealLine{ID: id, Pieces: pieces} }
	same := NewID()
	deal := Deal{Lines: []DealLine{
		line(same, DealPieces{Channel: "a", Count: 8}, DealPieces{Channel: "b", Count: 4}), line("", DealPieces{Channel: "a", Count: 2}), line(same),
	}}
	if got := PiecesOf(deal.Lines); !slices.Equal(got, []DealPieces{{Channel: "a", Count: 10}, {Channel: "b", Count: 4}}) {
		t.Errorf("the pieces are %v", got)
	}
	// A line keeps its ID, and a copy of it gets another one.
	deal.Identify()
	if deal.Lines[0].ID != same || !IsID(deal.Lines[1].ID) || !IsID(deal.Lines[2].ID) || deal.Lines[2].ID == same {
		t.Errorf("the lines are %v", deal.Lines)
	}
}

func TestPortionsOf(t *testing.T) {
	parts := []Portion{}
	for i := range 11 {
		parts = append(parts, Portion{Text: string(rune('a' + i)), Amount: 100})
	}
	got := PortionsOf(parts, 8)
	if len(got) != 9 || got[8].Label != "core.overview.others" || got[8].Amount != 300 || got[8].Percent != 27 || got[0].Percent != 9 {
		t.Errorf("the parts are %+v", got)
	}
	if len(PortionsOf(parts[:9], 8)) != 9 || len(PortionsOf([]Portion{{Amount: 0}}, 8)) != 0 {
		t.Error("one more has a line of its own, and nothing has none")
	}
}
