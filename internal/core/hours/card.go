package hours

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/timesheet"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Entry is one as the screens show it.
type Entry struct {
	ID     string `json:"id"`
	Member string `json:"member"`
	Name   string `json:"name"`
	Key    string `json:"key"`
	Record string `json:"record"`
	// Title and Place are empty when the person does not see the record any more.
	Title    string `json:"title"`
	Place    string `json:"place"`
	Whole    string `json:"whole,omitempty"` // The title of its whole.
	Day      string `json:"day"`
	Minutes  int64  `json:"minutes"`
	Note     string `json:"note"`
	Billable bool   `json:"billable"`
	// Charged reports that the time may be billable.
	Charged bool `json:"charged"`
	// Can reports that the person may change it.
	Can bool `json:"can"`
}

// present shows entries. book says which of them may be billable.
func (d *desk) present(ctx context.Context, entries []entry) ([]Entry, error) {
	people, places := []string{}, []timesheet.Place{}
	for _, e := range entries {
		people = append(people, e.Member)
		if e.seen {
			places = append(places, d.reg.Find(e.Key).Place(e.record))
		}
	}
	names, err := notices.NamesOf(ctx, d.tx, d.tenant(), people)
	if err != nil {
		return nil, err
	}
	var book timesheet.Book
	if err := d.system(ctx, func() (err error) {
		book, err = timesheet.Open(ctx, d.tx, d.tenant(), places)

		return err
	}); err != nil {
		return nil, err
	}
	shown := make([]Entry, len(entries))
	for i, e := range entries {
		shown[i] = Entry{
			ID: e.ID, Member: e.Member, Name: names[e.Member], Key: e.Key, Record: e.Record, Title: e.record.Title, Place: e.record.Place,
			Whole: e.record.WholeTitle, Day: e.Day, Minutes: e.Minutes, Note: e.Note, Billable: e.Billable, Can: d.fixes(e),
			Charged: e.seen && book.Of(d.reg.Find(e.Key).Place(e.record), e.Member).Billable,
		}
	}

	return shown, nil
}

// Money is what the hours of a record are worth, for whoever sees values.
type Money struct {
	// Worth has one total for each currency, with the main one of the agency first.
	Worth []sdk.Money `json:"worth"`
	// Blank are the billable minutes without a value.
	Blank int64 `json:"blank"`
	// Rate is the one that the record itself charges, or empty, and Above that of the next one up, which is empty when
	// each person has their own.
	Rate  sdk.Money `json:"rate"`
	Above sdk.Money `json:"above"`
	// Start is the currency of a first value: that of the client, when the agency charges in it.
	Start string `json:"start"`
	// Logged are the minutes that a new value may also change, by what they are worth now.
	Logged []Logged `json:"logged"`
}

// Logged is time with the same value.
type Logged struct {
	Minutes  int64     `json:"minutes"`
	Billable bool      `json:"billable"`
	Rate     sdk.Money `json:"rate"`
	// Person is the rate of whoever worked, which counts while nobody chose another one.
	Person sdk.Money `json:"person"`
}

func (d *desk) money(ctx context.Context, own timesheet.Value, above sdk.Money, client string, all []timesheet.Entry, reach func(timesheet.Entry) bool) (*Money, error) {
	money := &Money{Rate: own.Rate, Above: above, Logged: []Logged{}}
	order, err := d.currencies(ctx)
	if err != nil {
		return nil, err
	}
	money.Start = cmp.Or(above.Currency, order[0])
	if client != "" && above.Currency == "" {
		var theirs string
		if err := d.tx.QueryRowContext(ctx, `
			SELECT COALESCE(default_currency, '') FROM core.parties WHERE tenant_id = $1 AND id = $2`, d.tenant(), client).Scan(&theirs); err != nil {
			return nil, err
		}
		if slices.Contains(order, theirs) {
			money.Start = theirs
		}
	}
	members, worth := []string{}, []sdk.Money{}
	for _, e := range all {
		worth = append(worth, e.Worth())
		if e.Billable && e.Rate == (sdk.Money{}) {
			money.Blank += e.Minutes
		}
		if !slices.Contains(members, e.Member) {
			members = append(members, e.Member)
		}
	}
	money.Worth = sdk.AddUp(worth, order...)
	terms, err := timesheet.TermsOf(ctx, d.tx, d.tenant(), members...)
	if err != nil {
		return nil, err
	}
	groups := map[Logged]int64{}
	for _, e := range all {
		if reach(e) {
			groups[Logged{Billable: e.Billable, Rate: e.Rate, Person: terms[e.Member].Rate}] += e.Minutes
		}
	}
	for group, minutes := range groups {
		group.Minutes = minutes
		money.Logged = append(money.Logged, group)
	}
	slices.SortFunc(money.Logged, func(a, b Logged) int {
		return cmp.Or(cmp.Compare(b.Minutes, a.Minutes), cmp.Compare(a.Rate.AmountMinor, b.Rate.AmountMinor), cmp.Compare(a.Rate.Currency, b.Rate.Currency))
	})

	return money, nil
}

// Card is what the page of a record shows of its hours.
type Card struct {
	Key string `json:"key"`
	ID  string `json:"id"`
	// Spent has the minutes of everyone, also in the parts, and Own only those in the record itself.
	Spent   int64 `json:"spent"`
	Own     int64 `json:"own"`
	Planned int64 `json:"planned"`
	Parts   bool  `json:"parts"`
	// Part reports that it is one, and charges as its whole.
	Part bool `json:"part"`
	// Can reports that the person may spend hours on it.
	Can bool `json:"can"`
	// Client reports that someone may pay, and Billable that they do.
	Client   bool   `json:"client"`
	Billable bool   `json:"billable"`
	Money    *Money `json:"money,omitempty"`
	// From says whose rate it is.
	From    string  `json:"from,omitempty"`
	Entries []Entry `json:"entries"`
	// Hidden reports that there are entries of others that the person does not see.
	Hidden bool `json:"hidden"`
}

// Of returns the card of a record that the person sees, or nil for a kind without hours.
func (s *Store) Of(ctx context.Context, who modules.Who, key, id string) (card *Card, err error) {
	if res := s.Reg.Find(key); res == nil || res.Timed == nil {
		return nil, nil
	}
	err = s.open(ctx, who, true, func(ctx context.Context, d *desk) error {
		record, res, err := d.one(ctx, key, id)
		if err != nil {
			return err
		}
		card = &Card{
			Key: key, ID: id, Planned: record.Planned, Parts: len(record.Parts) > 0, Part: record.Whole != "", Can: record.Can, Client: record.ClientID != "",
		}
		where := sdk.NewWhere(d.tenant())
		where.And(`e.record_key = ? AND e.record_id = ANY(?::uuid[])`, key, append([]string{id}, record.Parts...))
		var all []timesheet.Entry
		if err := d.system(ctx, func() error {
			if all, err = timesheet.Find(ctx, d.tx, where); err != nil {
				return err
			}
			place := res.Place(record)
			book, err := timesheet.Open(ctx, d.tx, d.tenant(), []timesheet.Place{place})
			if err != nil {
				return err
			}
			own, rate := book.Own(place), book.Of(place, "")
			card.Billable, card.From = rate.Billable, rate.From
			if seesValues(who.Principal) {
				card.Money, err = d.money(ctx, own, book.Above(place, "").Money, record.ClientID, all, func(timesheet.Entry) bool { return true })
			}

			return err
		}); err != nil {
			return err
		}
		if _, err := d.find(ctx, key, record.Parts...); err != nil {
			return err
		}
		mine := []entry{}
		for _, e := range all {
			card.Spent += e.Minutes
			if e.Record == id {
				card.Own += e.Minutes
			}
			if at, seen := d.known[key][e.Record]; e.Member == d.me() || seen && seesTeam(who.Principal) {
				mine = append(mine, entry{e, at, seen})
			}
		}
		card.Hidden = len(mine) < len(all)
		card.Entries, err = d.present(ctx, mine)

		return err
	})

	return card, err
}

// Total is a line of a table of totals. Href is empty for what has no page, or none that the person sees.
type Total struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Href    string `json:"href,omitempty"`
	Minutes int64  `json:"minutes"`
	// Worth has one total for each currency, and is nil for whoever does not see values.
	Worth []sdk.Money `json:"worth,omitzero"`
}

// totals adds up entries by a key, the longest first.
func (d *desk) totals(ctx context.Context, entries []entry, by func(entry) (id, name, href string)) ([]Total, error) {
	order, err := d.currencies(ctx)
	if err != nil {
		return nil, err
	}
	at, all := map[string]int{}, []Total{}
	for _, e := range entries {
		id, name, href := by(e)
		i, ok := at[id]
		if !ok {
			i = len(all)
			at[id], all = i, append(all, Total{ID: id, Name: name, Href: href})
		}
		all[i].Minutes += e.Minutes
		if seesValues(d.who.Principal) {
			all[i].Worth = append(all[i].Worth, e.Worth())
		}
	}
	for i := range all {
		if all[i].Worth != nil {
			all[i].Worth = sdk.AddUp(all[i].Worth, order...)
		}
	}
	slices.SortStableFunc(all, func(a, b Total) int {
		return cmp.Or(cmp.Compare(b.Minutes, a.Minutes), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})

	return all, nil
}

// Group is what the page of a group shows of its hours, such as a project with its tasks.
type Group struct {
	Key     string `json:"key"`
	ID      string `json:"id"`
	Spent   int64  `json:"spent"`
	Planned int64  `json:"planned"`
	// Split is the sum of the estimates of its records.
	Split  int64  `json:"split"`
	Client bool   `json:"client"`
	Money  *Money `json:"money,omitempty"`
	// Over are the records that took longer than their estimate.
	Over    []Over  `json:"over"`
	People  []Total `json:"people,omitempty"`
	Records []Total `json:"records"`
	Hidden  bool    `json:"hidden"`
}

// Over is a record past its estimate.
type Over struct {
	Title   string `json:"title"`
	Href    string `json:"href"`
	Spent   int64  `json:"spent"`
	Planned int64  `json:"planned"`
}

// Group returns the hours of a group that the person sees.
func (s *Store) Group(ctx context.Context, who modules.Who, key, id string) (group *Group, err error) {
	res := s.Reg.TimedIn(key)
	if res == nil {
		return nil, sdk.ErrNotFound
	}
	err = s.open(ctx, who, true, func(ctx context.Context, d *desk) error {
		if d.timed(res.ListKey()) == nil {
			return sdk.ErrNotFound
		}
		within, err := res.Timed.Within(ctx, d.reg.Inside(d.tx, who, res), id)
		if err != nil {
			return err
		}
		records, err := d.find(ctx, res.ListKey(), within.Records...)
		if err != nil {
			return err
		}
		group = &Group{Key: key, ID: id, Planned: within.Planned, Client: within.ClientID != "", Over: []Over{}, Records: []Total{}}
		where := sdk.NewWhere(d.tenant())
		where.And(`e.record_key = ? AND e.record_id = ANY(?::uuid[])`, res.ListKey(), within.Records)
		var all []timesheet.Entry
		if err := d.system(ctx, func() error {
			if all, err = timesheet.Find(ctx, d.tx, where); err != nil || !seesValues(who.Principal) {
				return err
			}
			reach, own, err := d.reach(ctx, res, id, records)
			if err != nil {
				return err
			}
			group.Money, err = d.money(ctx, own, sdk.Money{}, within.ClientID, all, reach)

			return err
		}); err != nil {
			return err
		}

		main := func(id string) string { return cmp.Or(records[id].Whole, id) }
		spent, mine := map[string]int64{}, []entry{}
		for _, e := range all {
			group.Spent += e.Minutes
			spent[main(e.Record)] += e.Minutes
			if e.Member == d.me() || seesTeam(who.Principal) {
				mine = append(mine, entry{e, records[e.Record], true})
			}
		}
		for _, id := range within.Records {
			record := records[id]
			if record.Whole != "" {
				continue
			}
			group.Split += record.Planned
			if record.Planned > 0 && spent[id] > record.Planned {
				group.Over = append(group.Over, Over{record.Title, pathOf(res, id), spent[id], record.Planned})
			}
		}
		slices.SortStableFunc(group.Over, func(a, b Over) int { return cmp.Compare(b.Spent-b.Planned, a.Spent-a.Planned) })
		if group.Records, err = d.totals(ctx, mine, func(e entry) (string, string, string) {
			id := main(e.Record)

			return id, records[id].Title, pathOf(res, id)
		}); err != nil {
			return err
		}
		group.Hidden = len(mine) < len(all)
		if !seesTeam(who.Principal) {
			return nil
		}
		group.People, err = d.byPerson(ctx, mine)

		return err
	})

	return group, err
}

func (d *desk) byPerson(ctx context.Context, entries []entry) ([]Total, error) {
	people := []string{}
	for _, e := range entries {
		people = append(people, e.Member)
	}
	names, err := notices.NamesOf(ctx, d.tx, d.tenant(), people)
	if err != nil {
		return nil, err
	}

	return d.totals(ctx, entries, func(e entry) (string, string, string) { return e.Member, names[e.Member], "" })
}

// Marks says how much of its estimate each of these records took, with the hours of its parts. The person sees
// them. tx is of the request that reads the list.
func Marks(ctx context.Context, tx sdk.Tx, key string, ids ...string) (map[string]sdk.TimeMark, error) {
	raw, reg, who := modules.Inside(tx)
	d := newDesk(raw, reg, who)
	records, err := d.find(ctx, key, ids...)
	if err != nil {
		return nil, err
	}
	all := []string{}
	for _, id := range ids {
		all = append(append(all, id), records[id].Parts...)
	}
	var sums map[string]int64
	if err := d.system(ctx, func() (err error) {
		sums, err = timesheet.Sums(ctx, raw, d.tenant(), key, all...)

		return err
	}); err != nil {
		return nil, err
	}
	marks := map[string]sdk.TimeMark{}
	for _, id := range ids {
		record := records[id]
		mark := sdk.TimeMark{Spent: sums[id], Planned: record.Planned, Can: record.Can}
		for _, part := range record.Parts {
			mark.Spent += sums[part]
		}
		marks[id] = mark
	}

	return marks, nil
}

// Spent adds up the hours of a group that the person sees.
func Spent(ctx context.Context, tx sdk.Tx, group, id string) (minutes int64, err error) {
	raw, reg, who := modules.Inside(tx)
	res := reg.TimedIn(group)
	if res == nil {
		return 0, nil
	}
	within, err := res.Timed.Within(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	d := newDesk(raw, reg, who)
	err = d.system(ctx, func() error {
		sums, err := timesheet.Sums(ctx, raw, d.tenant(), res.ListKey(), within.Records...)
		for _, one := range sums {
			minutes += one
		}

		return err
	})

	return minutes, err
}
