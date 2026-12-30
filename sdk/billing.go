package sdk

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/currency"
)

// How a service is charged: [Service.Bill] and [DealLine.Bill].
const (
	BillMonthly = "month"
	BillOnce    = "once"
	// BillShare is a commission: a percentage of something that nobody knows yet.
	BillShare = "share"
)

// Whose money the amount of a line is. That of others, such as what goes to an advertising platform, never counts as
// revenue of the agency.
const (
	MoneyAgency = "agency"
	MoneyOthers = "others"
)

// What happens to a month of which the service covers only a part.
const (
	// PartStart counts whole months from the first day of the contract, so no month is a part.
	PartStart = "start"
	// PartDays counts the months of the calendar, and charges the first and the last one by their days.
	PartDays = "days"
	// PartSkip is as PartDays, but does not charge the first month when it is not whole.
	PartSkip = "skip"
)

// When a monthly amount is due: before the service of its period, or after it.
const (
	DueBefore = "before"
	DueAfter  = "after"
)

// The limits of a deal. The browser calculates with the same numbers, and every total stays exact there.
const (
	MaxDealLines    = 50
	MaxInstallments = 60
	MaxQuantity     = 9999
	MaxDealAmount   = 1_000_000_000_000
	MaxDealYears    = 30
	MaxPieces       = 999
	maxDealName     = 160
	maxDealPieces   = 30
	maxDealAbout    = 2000
)

// DealEvery are the numbers of months between two charges.
var DealEvery = []int{1, 3, 6, 12}

// Scope says what somebody gets for the price, so that nobody has to remember it later. Every part may be empty.
type Scope struct {
	Includes string `json:"includes"`
	Excludes string `json:"excludes"`
	// Term is how long it takes, in words, such as "10 working days".
	Term string `json:"term"`
	// Needs is what the client has to give before the work starts.
	Needs string `json:"needs"`
}

// Clean trims the texts, and says whether they fit.
func (s *Scope) Clean() (fits bool) {
	for _, text := range []*string{&s.Includes, &s.Excludes, &s.Term, &s.Needs} {
		*text = strings.TrimSpace(*text)
	}

	return len([]rune(s.Term)) <= maxDealName &&
		max(len([]rune(s.Includes)), len([]rune(s.Excludes)), len([]rune(s.Needs))) <= maxDealAbout
}

// DealLine is one service of a contract, a proposal, or an estimate. Amounts are in minor units.
type DealLine struct {
	// ID stays the same while the service goes from one version of the deal to the next, so that a project knows what it
	// works on. The module gives one to a new line: see [Deal.Identify].
	ID string `json:"id,omitempty"`
	// Service is the ID of the one of the catalog that it came from, or empty. The line is a copy: a change to the
	// catalog never reaches it.
	Service string `json:"service"`
	Name    string `json:"name"`
	Scope
	Money string `json:"money"`
	Bill  string `json:"bill"`
	// Quantity and Price are those of a line that is not a commission.
	Quantity int64 `json:"quantity"`
	Price    int64 `json:"price"`
	// Percent is in hundredths, so 1500 is 15%. Base says of what it is, and Least is the smallest amount per month.
	Percent int64  `json:"percent"`
	Base    string `json:"base"`
	Least   int64  `json:"least"`
	// Pieces are how many the service has in each channel: per month, or in all when it is charged once.
	Pieces []DealPieces `json:"pieces,omitempty"`
	// Keep also saves a new line in the catalog.
	Keep bool `json:"keep,omitzero"`
}

// DealPieces is how many pieces go to a channel, such as 8 to a social network. Name is that of the day when somebody wrote
// it, because the channel may be gone later.
type DealPieces struct {
	Channel string `json:"channel"`
	Name    string `json:"name"`
	Count   int    `json:"count"`
}

// Amount is what the line costs each time.
func (l DealLine) Amount() int64 { return l.Quantity * l.Price }

// Installment is a part of what is charged once.
type Installment struct {
	Due    string `json:"due"`
	Amount int64  `json:"amount"`
}

// Deal is what someone pays, and when: the value of a [FieldDeal]. web/ui-kit/billing.ts calculates the same, and both
// follow the cases of web/ui-kit/testdata/billing.json.
type Deal struct {
	Lines []DealLine `json:"lines"`

	// Every is how many months each charge covers, and Day that of the month in which it is due: a month without it
	// uses its last day.
	Every int    `json:"every"`
	Day   int    `json:"day"`
	When  string `json:"when"`
	Part  string `json:"part"`

	// Split divides what is charged once into that many equal parts, a month from each other, from First on. Parts
	// has them when someone wrote them by hand. Without First, they start with the deal.
	Split int           `json:"split"`
	First string        `json:"first"`
	Parts []Installment `json:"parts"`

	// Start and End are the first and the last day. Without End, it goes on. They come from other fields of the form.
	Start string `json:"start,omitempty"`
	End   string `json:"end,omitempty"`

	// Later are the changes to a deal that is already in force, in the order of their Start, which is the first day of each
	// one: its lines are all that repeats from then on, and Day when it is due. What it charges once comes on top of what the
	// deal already charged. Every, When, and Part stay those of the deal. No form sends them, so only the server knows them.
	Later []Deal `json:"-"`
}

// NewDeal has the usual answers.
func NewDeal() Deal {
	return Deal{Lines: []DealLine{}, Every: 1, Day: 10, When: DueBefore, Part: PartStart, Split: 1}
}

// Charge is an amount with a date on which it is due.
type Charge struct {
	Due    string `json:"due"`
	Amount int64  `json:"amount"`
	// From and To are the days of the service that a monthly one pays for.
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	// Partial says that the period is not whole, so the amount is in proportion to its days.
	Partial bool `json:"partial,omitzero"`
	// Mixed says that the deal changed inside the period: the amount adds up the days of each value.
	Mixed bool `json:"mixed,omitzero"`
	// Number and Of are those of a part of what is charged once.
	Number int `json:"number,omitzero"`
	Of     int `json:"of,omitzero"`
}

// Sum adds up what the lines of a kind cost each time. A commission has no amount.
func (d Deal) Sum(bill, money string) (sum int64) {
	for _, line := range d.Lines {
		if line.Bill == bill && line.Money == money && bill != BillShare {
			sum += line.Amount()
		}
	}

	return sum
}

// On is what the deal says on a day: the last change that had begun, or the deal itself. Its Later is empty.
func (d Deal) On(day string) Deal {
	now := d
	for _, later := range d.Later {
		if later.Start <= day {
			now = later
		}
	}
	now.Every, now.When, now.Part, now.End, now.Later = d.Every, d.When, d.Part, d.End, nil

	return now
}

// Identify gives an ID to each line that has none, or that has the one of a line before it.
func (d *Deal) Identify() {
	seen := map[string]bool{}
	for i := range d.Lines {
		if line := &d.Lines[i]; !IsID(line.ID) || seen[line.ID] {
			line.ID = NewID()
		}
		seen[d.Lines[i].ID] = true
	}
}

// PiecesOf adds up the pieces of some lines, by channel, in the order in which they come.
func PiecesOf(lines []DealLine) (all []DealPieces) {
	for _, line := range lines {
		for _, one := range line.Pieces {
			if at := slices.IndexFunc(all, func(p DealPieces) bool { return p.Channel == one.Channel }); at >= 0 {
				all[at].Count += one.Count
			} else {
				all = append(all, one)
			}
		}
	}

	return all
}

// Whole is what the deal charges once, with that of the changes that came into force.
func (d Deal) Whole(money string) int64 {
	sum := d.Sum(BillOnce, money)
	for _, later := range d.Later {
		if d.End == "" || later.Start <= d.End {
			sum += later.Sum(BillOnce, money)
		}
	}

	return sum
}

// Periods are the first days of the periods that the deal charges, from a day until another one.
func (d Deal) Periods(from, until string) (days []string) {
	if d.Start == "" || d.Every < 1 {
		return nil
	}
	calendar := d.Every == 1 && d.Part != PartStart
	for i := 0; i <= 12*MaxDealYears; i++ {
		day := AddMonths(d.Start, i*d.Every, 0)
		if calendar && i > 0 {
			day = AddMonths(d.Start[:8]+"01", i, 0)
		}
		if day > until {
			break
		}
		if day >= from {
			days = append(days, day)
		}
	}

	return days
}

// Shares are the commissions of the agency.
func (d Deal) Shares() (all []DealLine) {
	for _, line := range d.Lines {
		if line.Bill == BillShare {
			all = append(all, line)
		}
	}

	return all
}

// AddMonths moves a civil date by whole months. A month without the day uses its last one. With day it goes to that
// one, whatever that of the date is.
func AddMonths(day string, months, to int) string {
	at, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	if to == 0 {
		to = at.Day()
	}
	first := time.Date(at.Year(), at.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC)

	return first.AddDate(0, 0, min(to, first.AddDate(0, 1, -1).Day())-1).Format(time.DateOnly)
}

// AddDays moves a civil date by days.
func AddDays(day string, days int) string {
	at, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}

	return at.AddDate(0, 0, days).Format(time.DateOnly)
}

// daysOf counts the days of a period, with both ends.
func daysOf(from, to string) int64 {
	first, _ := time.Parse(time.DateOnly, from)
	last, _ := time.Parse(time.DateOnly, to)

	return int64(last.Sub(first)/(24*time.Hour)) + 1
}

// The day of the month of a charge, on a date or after it.
func dueFrom(date string, day int) string {
	month := date[:8] + "01"
	if due := AddMonths(month, 0, day); due >= date {
		return due
	}

	return AddMonths(month, 1, day)
}

// Monthly are the charges of what repeats. A deal without an end has those that start until a date.
func (d Deal) Monthly(until string) (all []Charge) {
	repeats := d.Sum(BillMonthly, MoneyAgency) > 0 ||
		slices.ContainsFunc(d.Later, func(later Deal) bool { return later.Sum(BillMonthly, MoneyAgency) > 0 })
	end := d.End
	if end == "" {
		end = until
	}
	if !repeats || d.Start == "" || end < d.Start || d.Every < 1 {
		return nil
	}
	// A period with a change inside adds up the days of each value, and only then rounds to the cent.
	add := func(from, to string, whole int64) {
		charge := Charge{From: from, To: to, Partial: daysOf(from, to) < whole}
		var weighed int64
		for at := from; at <= to; {
			last := to
			for _, later := range d.Later {
				if later.Start > at && later.Start <= to {
					last, charge.Mixed = AddDays(later.Start, -1), true

					break
				}
			}
			weighed += d.On(at).Sum(BillMonthly, MoneyAgency) * int64(d.Every) * daysOf(at, last)
			at = AddDays(last, 1)
		}
		if weighed == 0 {
			return
		}
		charge.Amount, _ = Prorate(weighed, 1, whole)
		charge.Due = dueFrom(from, d.On(from).Day)
		if d.When == DueAfter {
			charge.Due = dueFrom(AddDays(to, 1), d.On(to).Day)
		}
		all = append(all, charge)
	}

	if d.Every > 1 || d.Part == PartStart || d.Start[8:] == "01" {
		for i := 0; ; i++ {
			from := AddMonths(d.Start, i*d.Every, 0)
			if from > end {
				return all
			}
			to := AddDays(AddMonths(d.Start, (i+1)*d.Every, 0), -1)
			whole, last := daysOf(from, to), to
			// Without an end the last period is whole, because nothing cuts it.
			if d.End != "" {
				last = min(to, end)
			}
			add(from, last, whole)
		}
	}
	for from := d.Start; from <= end; {
		month := from[:8] + "01"
		to := AddDays(AddMonths(month, 1, 0), -1)
		whole, last := daysOf(month, to), to
		if d.End != "" {
			last = min(to, end)
		}
		if from != d.Start || daysOf(from, last) == whole || d.Part != PartSkip {
			add(from, last, whole)
		}
		from = AddDays(to, 1)
	}

	return all
}

// Once are the parts of what is charged only one time. Those of a change count on their own.
func (d Deal) Once() (all []Charge) {
	all = d.parts()
	for _, later := range d.Later {
		if d.End == "" || later.Start <= d.End {
			all = append(all, later.parts()...)
		}
	}

	return all
}

func (d Deal) parts() (all []Charge) {
	sum := d.Sum(BillOnce, MoneyAgency)
	if sum == 0 {
		return nil
	}
	parts := d.Parts
	if len(parts) == 0 {
		first := d.First
		if first == "" {
			first = d.Start
		}
		weights := slices.Repeat([]int64{1}, max(1, min(d.Split, MaxInstallments)))
		amounts, _ := Allocate(sum, weights)
		for i, amount := range amounts {
			parts = append(parts, Installment{Due: AddMonths(first, i, 0), Amount: amount})
		}
	}
	for i, part := range parts {
		all = append(all, Charge{Due: part.Due, Amount: part.Amount, Number: i + 1, Of: len(parts)})
	}

	return all
}

// Total is what the agency receives from the first day to the last one, without commissions. A deal without an end has
// none.
func (d Deal) Total() (total int64, ends bool) {
	if d.End == "" {
		return 0, false
	}
	for _, charge := range d.Monthly("") {
		total += charge.Amount
	}

	return total + d.Whole(MoneyAgency), true
}

// Charges are all of them, in the order in which they are due.
func (d Deal) Charges(until string) []Charge {
	all := append(d.Once(), d.Monthly(until)...)
	slices.SortStableFunc(all, func(a, b Charge) int {
		if a.Due != b.Due {
			if a.Due < b.Due {
				return -1
			}

			return 1
		}

		return 0
	})

	return all
}

// How long a deal lasts, as a person chooses it: a number of months, a date, or none.
const (
	LastsDate = "date"
	LastsOpen = "open"
)

// DealMonths are the numbers of months that a form offers.
var DealMonths = []int{6, 12, 24, 36}

// DealEnd is the last day of a deal that lasts that long.
func DealEnd(start, lasts, end string) string {
	switch lasts {
	case LastsOpen:
		return ""
	case LastsDate:
		return end
	}
	var months int
	if _, err := fmt.Sscan(lasts, &months); err != nil || start == "" {
		return ""
	}

	return AddDays(AddMonths(start, months, 0), -1)
}

// DealLasts is the choice that gives a last day.
func DealLasts(start, end string) string {
	if end == "" {
		return LastsOpen
	}
	for _, months := range DealMonths {
		if lasts := fmt.Sprint(months); DealEnd(start, lasts, "") == end {
			return lasts
		}
	}

	return LastsDate
}

// DealForm is what a [FieldDeal] needs besides its value.
type DealForm struct {
	// Start, Lasts, End, and Currency name other fields of the form. Lasts is a FieldSelect with the values of
	// [DealLasts], and End a FieldDate for LastsDate.
	Start    string `json:"start"`
	Lasts    string `json:"lasts"`
	End      string `json:"end"`
	Currency string `json:"currency"`
	// Services are those of the catalog, and Keeps lets the person add a line to it.
	Services []Service `json:"services"`
	Keeps    bool      `json:"keeps,omitzero"`
	// Channels are those that the pieces of a service may go to, or none.
	Channels []Option `json:"channels,omitempty"`
	// Changes is for one that changes a deal in force, whose Every, When, and Part stay: only the Day is there. The page then
	// asks [Resource.Look] what changes, in place of adding up a deal.
	Changes bool `json:"changes,omitzero"`
	// Home and Foreign are those of [Terms].
	Home    string `json:"home,omitempty"`
	Foreign string `json:"foreign,omitempty"`
}

// Service is one that the agency sells, with its usual prices. Whoever fills in a deal may change everything in it.
type Service struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Scope
	Money string `json:"money"`
	Bill  string `json:"bill"`
	// Prices has one in each currency, or none: nothing converts one to another. See [In].
	Prices  []Money `json:"prices"`
	Percent int64   `json:"percent"`
	Base    string  `json:"base"`
	// Template is the ID of the one with the tasks that the service brings to a project, or empty: see [Shelf.Services].
	Template string `json:"template"`
}

// PermissionServices lets a person change the catalog of services.
const PermissionServices = "core.services.manage"

// Terms are what a new deal starts with.
type Terms struct {
	// Currency is the main one of the agency, and Currencies are all of those in which it charges, with that one first.
	// Offer them, with the one that the record already has, and ask only when there is a choice.
	Currency   string
	Currencies []string
	// Home is the currency of the country of the agency, and Foreign the key of what someone has to know before a deal
	// in another one. Both are empty without a Country Pack that says it.
	Home, Foreign string
	// Fine and Interest are the usual ones of the country, in hundredths of a percent, or 0.
	Fine, Interest int64
}

// Company is one with which the agency signs contracts. [Tx.Companies] has them.
type Company struct {
	ID       string
	Name     string
	Default  bool
	Archived bool
}

// CurrencyPlaces is how many decimal places a currency has.
func CurrencyPlaces(code string) int {
	unit, err := currency.ParseISO(code)
	if err != nil {
		return 2
	}
	places, _ := currency.Standard.Rounding(unit)

	return places
}

// MoneyText writes an amount as a [FieldMoney] has it, such as 1500.5 EUR.
func MoneyText(m Money) string {
	text, _ := Decimal(AmountText(m.AmountMinor, m.Currency), CurrencyPlaces(m.Currency))

	return text + " " + m.Currency
}

// ReadMoney is the opposite of [MoneyText]. It reports whether the text was an amount that the currency can have.
func ReadMoney(text string) (Money, bool) {
	number, currency, _ := strings.Cut(strings.TrimSpace(text), " ")
	if !currencyCode.MatchString(currency) {
		return Money{}, false
	}
	places := CurrencyPlaces(currency)
	number, ok := Decimal(number, places)
	if !ok {
		return Money{}, false
	}
	whole, part, _ := strings.Cut(number, ".")
	minor, err := strconv.ParseInt(whole+part+strings.Repeat("0", places-len(part)), 10, 64)

	return Money{AmountMinor: minor, Currency: currency}, err == nil
}

var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

// AmountText writes an amount in minor units as a number such as 1500.50, for a table that another program reads.
func AmountText(minor int64, code string) string { return shift(minor, CurrencyPlaces(code)) }

// PercentText writes hundredths of a percent as a number such as 1.5.
func PercentText(hundredths int64) string {
	text, _ := Decimal(shift(hundredths, 2), 2)

	return text
}

func shift(number int64, places int) string {
	if places == 0 {
		return strconv.FormatInt(number, 10)
	}
	sign := ""
	if number < 0 {
		sign, number = "-", -number
	}
	text := fmt.Sprintf("%0*d", places+1, number)

	return sign + text[:len(text)-places] + "." + text[len(text)-places:]
}

// ReadPercent reads a number such as 1.5 as hundredths.
func ReadPercent(text string) int64 {
	whole, part, _ := strings.Cut(text, ".")
	number, err := strconv.ParseInt(whole+(part + "00")[:2], 10, 64)
	if err != nil {
		return 0
	}

	return number
}

// ErrDeal is a deal that no form sends.
var ErrDeal = errors.New("sdk: not a deal")

// ReadDeal reads the value of a [FieldDeal]. A problem is the key of what the person has to change, with the number of
// the line that has it, or 0.
func ReadDeal(value string) (deal Deal, problem string, line int, err error) {
	deal = NewDeal()
	if value == "" {
		return deal, "", 0, nil
	}
	if err := json.Unmarshal([]byte(value), &deal); err != nil {
		return deal, "", 0, errors.Join(ErrDeal, err)
	}
	// They belong to other fields.
	deal.Start, deal.End, deal.Later = "", "", nil
	if len(deal.Lines) > MaxDealLines || len(deal.Parts) > MaxInstallments || !slices.Contains(DealEvery, deal.Every) ||
		deal.Day < 1 || deal.Day > 31 || deal.Split < 1 || deal.Split > MaxInstallments ||
		!slices.Contains([]string{DueBefore, DueAfter}, deal.When) ||
		!slices.Contains([]string{PartStart, PartDays, PartSkip}, deal.Part) ||
		!isDay(deal.First) {
		return deal, "", 0, ErrDeal
	}
	for i := range deal.Lines {
		if problem, err = deal.Lines[i].clean(); err != nil || problem != "" {
			return deal, problem, i + 1, err
		}
	}
	if deal.Sum(BillMonthly, MoneyAgency) > MaxDealAmount || deal.Sum(BillOnce, MoneyAgency) > MaxDealAmount {
		return deal, "core.deal.too_much", 0, nil
	}
	once := deal.Sum(BillOnce, MoneyAgency)
	if once == 0 {
		deal.Split, deal.First, deal.Parts = 1, "", nil
	}
	var sum int64
	for _, part := range deal.Parts {
		if part.Due == "" || !isDay(part.Due) || part.Amount < 0 || part.Amount > MaxDealAmount {
			return deal, "core.deal.part_wrong", 0, nil
		}
		sum += part.Amount
	}
	if len(deal.Parts) > 0 {
		if sum != once {
			return deal, "core.deal.parts_differ", 0, nil
		}
		deal.Split = len(deal.Parts)
	}

	return deal, "", 0, nil
}

// clean leaves out what the way of charging does not have, so a hidden number never stays behind.
func (l *DealLine) clean() (problem string, err error) {
	l.Name, l.Base = strings.TrimSpace(l.Name), strings.TrimSpace(l.Base)
	fits := l.Scope.Clean()
	if strings.ContainsRune(l.Name+l.Base+l.Includes+l.Excludes+l.Term+l.Needs, 0) || !slices.Contains([]string{BillMonthly, BillOnce, BillShare}, l.Bill) || !slices.Contains([]string{MoneyAgency, MoneyOthers}, l.Money) {
		return "", ErrDeal
	}
	switch {
	case l.Name == "":
		return "core.deal.name_missing", nil
	case !fits || len([]rune(l.Name)) > maxDealName || len([]rune(l.Base)) > maxDealName:
		return "core.deal.too_long", nil
	}
	if l.ID != "" && !IsID(l.ID) || len(l.Pieces) > maxDealPieces {
		return "", ErrDeal
	}
	for i, one := range l.Pieces {
		if one.Channel == "" || len(one.Channel) > 64 || len([]rune(one.Name)) > maxDealName || strings.ContainsRune(one.Channel+one.Name, 0) ||
			slices.ContainsFunc(l.Pieces[:i], func(p DealPieces) bool { return p.Channel == one.Channel }) {
			return "", ErrDeal
		}
		if one.Count < 1 || one.Count > MaxPieces {
			return "core.deal.pieces_wrong", nil
		}
	}
	if l.Money == MoneyOthers {
		l.Pieces = nil // The agency makes nothing for them.
	}
	if l.Bill == BillShare {
		l.Money, l.Quantity, l.Price = MoneyAgency, 1, 0
		if l.Percent < 1 || l.Percent > 100_00 {
			return "core.deal.percent_wrong", nil
		}
		if l.Least < 0 || l.Least > MaxDealAmount {
			return "core.deal.too_much", nil
		}

		return "", nil
	}
	l.Percent, l.Base, l.Least = 0, "", 0
	if l.Quantity < 1 || l.Quantity > MaxQuantity {
		return "core.deal.quantity_wrong", nil
	}
	if l.Price < 0 || l.Price > MaxDealAmount || l.Amount() > MaxDealAmount {
		return "core.deal.too_much", nil
	}

	return "", nil
}

// Value writes the deal for a [FieldDeal].
func (d Deal) Value() string {
	d.Start, d.End = "", ""
	if d.Lines == nil {
		d.Lines = []DealLine{}
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return ""
	}

	return string(raw)
}
