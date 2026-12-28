package hours

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/currency"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/timesheet"
	"github.com/adrianofreires/core-mkt/internal/core/workdays"
	"github.com/adrianofreires/core-mkt/sdk"
)

// The addresses of the pages, below /app.
const (
	minePath = "hours/mine"
	teamPath = "hours/team"
)

const internal = "none" // The value of the filter for work without a client.

// report lists the entries of the person in one week, or with team those of everyone.
type report struct{ team bool }

// Resources returns the lists of entries. registry returns the one that they become part of.
func Resources(registry func() *modules.Registry) []*modules.Resource {
	pages := func(p *auth.Principal) []modules.Page {
		load := modules.Page{Path: Path, Label: "core.hours.load_mine"}
		if seesTeam(p) {
			load.Label = "core.hours.load_team"
		}
		found := []modules.Page{load, {Path: "/app/" + minePath, Label: "core.hours_mine.title"}}
		if seesTeam(p) {
			found = append(found, modules.Page{Path: "/app/" + teamPath, Label: "core.hours_team.title"})
		}

		return found
	}
	tracks := func(p *auth.Principal) bool { return Tracks(registry(), p) }
	resource := func(kind, path, read string, r report) *modules.Resource {
		return &modules.Resource{
			Module: modules.CoreID, Allow: tracks, Audits: true, StartsElsewhere: true, Pages: pages, Heading: "core.hours.title", Listed: r.list,
			Resource: sdk.Resource{
				Kind: kind, Path: path, Icon: sdk.IconWaiting, Read: read, Write: read,
				Matching: r.matching, Bulk: r.bulk(), ExportMany: r.export, ExportHelp: "core.hours.export_help",
			},
		}
	}

	return []*modules.Resource{
		resource("hours_mine", minePath, "", report{}), resource("hours_team", teamPath, Team, report{team: true}),
	}
}

// Pages returns the lists beside the load, for its page.
func Pages(reg *modules.Registry, p *auth.Principal) []modules.Page {
	return reg.Core("hours_mine").Pages(p)
}

func deskOf(tx sdk.Tx) *desk { return newDesk(modules.Inside(tx)) }

// week is the Monday that the address asks for.
func week(q sdk.ListQuery, today string) string {
	if isDay(q.Tab) && q.Tab <= today {
		return monday(q.Tab)
	}

	return monday(today)
}

// period returns every entry of the days that the person looks at, before the other filters.
func (r report) period(ctx context.Context, d *desk, q sdk.ListQuery, today string) ([]entry, error) {
	where := sdk.NewWhere(d.tenant())
	if r.team {
		where.Day("e.day", sdk.DayChoice(q.Chosen("day", sdk.DayMonth)), today, "false")
	} else {
		from := week(q, today)
		where.And(`e.membership_id = ?::uuid AND e.day BETWEEN ?::date AND ?::date`, d.me(), from, addDays(from, 6))
	}

	return d.entries(ctx, where)
}

func clientOf(e entry) string { return cmp.Or(e.record.ClientID, internal) }

// passes applies the filters that depend on the records.
func (r report) passes(q sdk.ListQuery, names map[string]string) func(entry) bool {
	has := func(filter, value string) bool {
		chosen := q.Chosen(filter)

		return len(chosen) == 0 || slices.Contains(chosen, value)
	}
	words := strings.Fields(sdk.Plain(q.Search))

	return func(e entry) bool {
		billable := "no"
		if e.Billable {
			billable = "yes"
		}
		if r.team && !has("person", e.Member) || !has("client", clientOf(e)) || !has("project", e.record.GroupID) || !has("billable", billable) {
			return false
		}
		text := sdk.Plain(strings.Join([]string{e.record.Title, e.record.WholeTitle, e.Note, e.record.ClientTitle, e.record.GroupTitle, names[e.Member]}, "\n"))

		return !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(text, word) })
	}
}

// found is what a page of the report shows, from one reading.
type found struct {
	desk    *desk
	today   string
	all     []entry
	entries []entry // Those that pass the filters.
	names   map[string]string
}

func (r report) read(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (f found, err error) {
	f.desk = deskOf(tx)
	if f.today, err = tx.Today(ctx); err != nil {
		return f, err
	}
	if f.all, err = r.period(ctx, f.desk, q, f.today); err != nil {
		return f, err
	}
	if f.names, err = f.desk.names(ctx, f.all); err != nil {
		return f, err
	}
	passes := r.passes(q, f.names)
	for _, e := range f.all {
		if passes(e) {
			f.entries = append(f.entries, e)
		}
	}

	return f, nil
}

func (r report) matching(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, limit int) ([]string, error) {
	f, err := r.read(ctx, tx, q)
	ids := []string{}
	for _, e := range f.entries[:min(limit, len(f.entries))] {
		ids = append(ids, e.ID)
	}

	return ids, err
}

// Summary goes above the list of the team.
type Summary struct {
	Entries  map[string]Entry `json:"entries"` // Of the rows, by ID.
	Count    int              `json:"count"`
	Minutes  int64            `json:"minutes"`
	Billable int64            `json:"billable"`
	Worth    *int64           `json:"worth,omitempty"`
	Blank    int64            `json:"blank"`
	People   []Total          `json:"people,omitempty"`
	Clients  []Total          `json:"clients,omitempty"`
	Projects []Total          `json:"projects,omitempty"`
	// Week is that of the person, for their own list.
	Week *Week `json:"week,omitempty"`
}

// Week has the minutes of each day, whatever the filters are.
type Week struct {
	Today string  `json:"today"`
	From  string  `json:"from"`
	Days  []int64 `json:"days"`
	// Goal is what the person works in this week, without its holidays, and Each in one of its days.
	Goal int64 `json:"goal"`
	Each int64 `json:"each"`
	// Holidays has the names of those in the week, by day.
	Holidays map[string]string `json:"holidays"`
}

func (r report) list(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, any, error) {
	f, err := r.read(ctx, tx, q)
	if err != nil {
		return nil, nil, err
	}
	d, rich := f.desk, tx.Can(Values)
	page := &sdk.List{Rows: []sdk.Row{}, Total: len(f.entries), Empty: "core.hours.empty_week"}
	if r.team {
		page.Empty = "core.hours.empty"
		page.Columns = []sdk.Column{{Label: "core.hours.person"}, {Label: "core.hours.day"}}
	}
	page.Columns = append(page.Columns, sdk.Column{Label: "core.hours.time"})
	if rich {
		page.Columns = append(page.Columns, sdk.Column{Label: "core.hours.value"})
	}
	if q.Search != "" || len(q.Filters) > 0 {
		page.Empty = "core.hours.no_match"
	}

	rows := f.entries
	if at := slices.IndexFunc(rows, func(e entry) bool { return e.ID == q.After }); at >= 0 {
		rows = rows[at+1:]
	}
	if len(rows) > sdk.PageSize {
		rows, page.More = rows[:sdk.PageSize], true
	}
	summary := &Summary{Entries: map[string]Entry{}, Count: len(f.entries)}
	shown, err := d.present(ctx, rows)
	if err != nil {
		return nil, nil, err
	}
	clientIDs := []string{}
	for _, e := range f.all {
		if e.record.ClientTitle != "" {
			clientIDs = append(clientIDs, e.record.ClientID)
		}
	}
	clients, err := tx.ClientsByID(ctx, clientIDs...)
	if err != nil {
		return nil, nil, err
	}
	unit, err := d.currency(ctx)
	if err != nil {
		return nil, nil, err
	}
	for i, e := range rows {
		summary.Entries[e.ID] = shown[i]
		row := sdk.Row{ID: e.ID, Title: e.record.Title, Own: shown[i].Can, Within: cmp.Or(e.record.WholeTitle, e.record.GroupTitle)}
		if !e.seen {
			if row.Title, err = tx.Text("core.hours.unseen", nil); err != nil {
				return nil, nil, err
			}
		} else {
			row.Href = pathOf(d.reg.Find(e.Key), e.Record)
			forWhom := sdk.NoValue("core.hours.internal")
			if e.record.ClientID != "" {
				forWhom = sdk.ClientCell(clients[e.record.ClientID])
			}
			row.For = &forWhom
		}
		if e.Note != "" {
			row.Marks = append(row.Marks, sdk.Mark{Text: e.Note})
		}
		if shown[i].Charged && !e.Billable {
			row.Marks = append(row.Marks, sdk.Mark{Label: "core.hours.not_billable"})
		}
		if r.team {
			row.Cells = append(row.Cells, sdk.TextCell(f.names[e.Member]), sdk.DateCell(e.Day))
		} else {
			row.Group = e.Day
		}
		row.Cells = append(row.Cells, sdk.ClockCell(e.Minutes))
		if rich {
			worth := sdk.MoneyCell(e.Worth(), unit)
			if !e.Billable {
				worth = sdk.NoValue("core.hours.not_charged")
			} else if e.Rate == 0 {
				worth = sdk.NoValue("core.hours.no_rate")
			}
			row.Cells = append(row.Cells, worth)
		}
		page.Rows = append(page.Rows, row)
	}
	page.Filters = r.filters(q, f, clients)

	for _, e := range f.entries {
		summary.Minutes += e.Minutes
		if e.Billable {
			summary.Billable += e.Minutes
		}
		if e.Billable && e.Rate == 0 {
			summary.Blank += e.Minutes
		}
	}
	if r.team {
		return page, summary, d.sum(ctx, tx, f, summary)
	}
	page.Tab = week(q, f.today)
	calendar, err := workdays.Of(ctx, d.tx, d.tenant())
	if err != nil {
		return nil, nil, err
	}
	summary.Week = &Week{Today: f.today, From: page.Tab, Days: make([]int64, 7), Holidays: map[string]string{}}
	for i := range summary.Week.Days {
		day := addDays(page.Tab, i)
		if holiday := calendar.HolidayOn(day); holiday != nil {
			summary.Week.Holidays[day] = holiday.Name
		}
		for _, e := range f.all {
			if e.Day == day {
				summary.Week.Days[i] += e.Minutes
			}
		}
		count := 0
		for _, e := range f.entries {
			if e.Day == day {
				count++
			}
		}
		if count > 0 {
			page.Groups = append(page.Groups, sdk.Group{Name: day, Label: "core.hours.day", Count: count})
		}
	}
	slices.Reverse(page.Groups)

	return page, summary, d.system(ctx, func() error {
		terms, err := timesheet.TermsOf(ctx, d.tx, d.tenant(), d.me())
		inAll := terms[d.me()].Week
		summary.Week.Each = inAll / int64(calendar.WeekDays())
		summary.Week.Goal = inAll * int64(len(calendar.Days(page.Tab, addDays(page.Tab, 6), 7))) / int64(calendar.WeekDays())

		return err
	})
}

func (d *desk) sum(ctx context.Context, tx sdk.Tx, f found, summary *Summary) (err error) {
	if tx.Can(Values) {
		var worth int64
		for _, e := range f.entries {
			worth += e.Worth()
		}
		summary.Worth = &worth
	}
	if summary.People, err = d.byPerson(ctx, f.entries); err != nil {
		return err
	}
	inside, err := tx.Text("core.hours.internal", nil)
	if err != nil {
		return err
	}
	loose, err := tx.Text("core.hours.no_project", nil)
	if err != nil {
		return err
	}
	unseen, err := tx.Text("core.hours.unseen", nil)
	if err != nil {
		return err
	}
	summary.Clients = d.totals(f.entries, func(e entry) (string, string, string) {
		if !e.seen {
			return "unseen", unseen, ""
		}

		return clientOf(e), cmp.Or(e.record.ClientTitle, inside), ""
	})
	summary.Projects = d.totals(f.entries, func(e entry) (string, string, string) {
		if !e.seen || e.record.GroupID != "" && e.record.GroupTitle == "" {
			return "unseen", unseen, ""
		}

		return e.record.GroupID, cmp.Or(e.record.GroupTitle, loose), ""
	})

	return nil
}

func (r report) filters(q sdk.ListQuery, f found, clients map[string]sdk.Client) []sdk.Filter {
	filters := []sdk.Filter{}
	if r.team {
		day := sdk.Filter{Name: "day", Label: "core.hours.day", Dates: true, Usual: []string{sdk.DayMonth}, Options: []sdk.Option{}}
		if choice := sdk.DayChoice(q.Chosen("day", sdk.DayMonth)); choice != "" {
			day.Value = []string{choice}
		}
		people := map[string]sdk.Option{}
		for _, e := range f.all {
			people[e.Member] = sdk.PersonOption(sdk.Person{ID: e.Member, Name: f.names[e.Member]})
		}
		filters = append(filters, day, sdk.Filter{Name: "person", Label: "core.hours.person", Value: q.Chosen("person"), Options: sorted(people)})
	}
	payers, groups := map[string]sdk.Option{}, map[string]sdk.Option{}
	for _, e := range f.all {
		if client, ok := clients[e.record.ClientID]; ok {
			payers[client.ID] = sdk.ClientOption(client)
		}
		if e.record.GroupTitle != "" {
			groups[e.record.GroupID] = sdk.Option{Value: e.record.GroupID, Text: e.record.GroupTitle}
		}
	}

	return append(filters,
		sdk.Filter{Name: "client", Label: "core.hours.client", Value: q.Chosen("client"), Options: append(sorted(payers), sdk.Option{Value: internal, Label: "core.hours.internal"})},
		sdk.Filter{Name: "project", Label: "core.hours.project", Value: q.Chosen("project"), Options: sorted(groups)},
		sdk.Filter{Name: "billable", Label: "core.hours.billable", Value: q.Chosen("billable"), Options: []sdk.Option{
			{Value: "yes", Label: "core.hours.billable_yes"}, {Value: "no", Label: "core.hours.billable_no"},
		}},
	)
}

func sorted(options map[string]sdk.Option) []sdk.Option {
	all := []sdk.Option{}
	for _, option := range options {
		all = append(all, option)
	}
	slices.SortFunc(all, func(a, b sdk.Option) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Text), strings.ToLower(b.Text)), strings.Compare(a.Value, b.Value))
	})

	return all
}

func (r report) bulk() []sdk.Bulk {
	said := func(key string) func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) {
		return func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) { return sdk.Notice{Key: key}, nil }
	}
	refuse := func(title string, err error) (string, error) {
		if err == sdk.ErrOutOfScope { //nolint:errorlint // Exactly the one of look.
			return title, &sdk.Refusal{Key: "core.hours.only_own"}
		}

		return title, err
	}

	return []sdk.Bulk{
		{
			Name: "billable", Label: "core.hours.billable", Title: "core.hours.billable_title", Icon: sdk.IconMoney,
			Fields: func(context.Context, sdk.Tx, []string) ([]sdk.Field, error) {
				return []sdk.Field{{Name: "mode", Kind: sdk.FieldSelect, Label: "core.hours.billable", Required: true, Value: []string{"no"}, Options: []sdk.Option{
					{Value: "no", Label: "core.hours.make_not_billable"}, {Value: "yes", Label: "core.hours.make_billable"},
				}}}, nil
			},
			Each: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (string, error) {
				d := deskOf(tx)
				e, err := d.lock(ctx, id)
				if err != nil {
					return refuse(e.record.Title, err)
				}

				return e.record.Title, d.setBillable(ctx, e, values.Get("mode") == "yes")
			},
			Done: said("core.hours.billable_done"),
		},
		{
			Name: "delete", Label: "core.hours.delete", Title: "core.hours.delete_title", Help: "core.hours.delete_help", Button: "core.hours.delete_button",
			Icon: sdk.IconDelete, Danger: true,
			Each: func(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) (string, error) {
				saved, err := deskOf(tx).drop(ctx, id)

				return refuse(saved.Title, err)
			},
			Done: said("core.hours.deleted_many"),
		},
	}
}

func (d *desk) setBillable(ctx context.Context, e entry, wanted bool) error {
	if e.Billable == wanted {
		return sdk.ErrUnchanged
	}
	after := e.Entry
	var err error
	if after.Billable, err = d.charges(ctx, e, wanted); err != nil {
		return err
	}
	if after.Billable != wanted {
		return &sdk.Refusal{Key: "core.hours.record_not_billable"}
	}
	if err := d.save(ctx, &after); err != nil {
		return err
	}
	if err := d.log(ctx, sdk.HoursChanged, &e.Entry, &after); err != nil {
		return err
	}

	return d.tell(ctx, d.reg.Find(e.Key), e.Member)
}

func (r report) export(ctx context.Context, tx sdk.Tx, ids []string, paper bool) (*sdk.Exported, error) {
	d, rich := deskOf(tx), tx.Can(Values)
	where := sdk.NewWhere(d.tenant())
	where.And(`e.id = ANY(?::uuid[])`, ids)
	entries, err := d.entries(ctx, where)
	if err != nil || len(entries) == 0 {
		return &sdk.Exported{}, err
	}
	names, err := d.names(ctx, entries)
	if err != nil {
		return nil, err
	}
	unit, err := d.currency(ctx)
	if err != nil {
		return nil, err
	}
	var failed error
	say := func(key string, values map[string]any) string {
		text, err := tx.Text(key, values)
		failed = cmp.Or(failed, err)

		return text
	}
	table := sdk.Table{Name: "hours", Columns: []string{"day", "person", "client", "project", "task", "part_of", "minutes", "hours", "note", "billable"}}
	if rich {
		table.Columns = append(table.Columns, "rate", "value", "currency")
	}
	var minutes, worth int64
	doc := &sdk.Document{Title: say("core.hours_team.title", nil)}
	if !r.team {
		doc.Title = say("core.hours_mine.title", nil)
	}
	people := map[string]*sdk.DocumentPart{}
	order := []string{}
	for _, e := range entries {
		title := e.record.Title
		if !e.seen {
			title = say("core.hours.unseen", nil)
		}
		billable := say("core.hours.no", nil)
		if e.Billable {
			billable = say("core.hours.yes", nil)
		}
		line := []string{
			e.Day, names[e.Member], e.record.ClientTitle, e.record.GroupTitle, title, e.record.WholeTitle, strconv.FormatInt(e.Minutes, 10),
			strconv.FormatFloat(float64(e.Minutes)/60, 'f', 2, 64), e.Note, billable,
		}
		if rich {
			line = append(line, decimal(e.Rate, unit), decimal(e.Worth(), unit), unit)
		}
		table.Rows = append(table.Rows, line)
		minutes, worth = minutes+e.Minutes, worth+e.Worth()
		if !paper {
			continue
		}
		part := people[e.Member]
		if part == nil {
			part = &sdk.DocumentPart{Title: names[e.Member]}
			people[e.Member], order = part, append(order, e.Member)
		}
		day, err := tx.Date(e.Day)
		if err != nil {
			return nil, err
		}
		about := strings.Join(slices.DeleteFunc([]string{title, e.record.ClientTitle, e.Note}, func(text string) bool { return text == "" }), ", ")
		part.Facts = append(part.Facts, sdk.DocumentFact{Name: day, Value: sdk.Clock(e.Minutes) + "  " + about})
	}
	if !paper {
		return &sdk.Exported{Tables: []sdk.Table{table}}, failed
	}
	sum := sdk.DocumentPart{Facts: []sdk.DocumentFact{{Name: say("core.hours.logged", nil), Value: sdk.Clock(minutes)}}}
	if rich {
		sum.Facts = append(sum.Facts, sdk.DocumentFact{Name: say("core.hours.value", nil), Value: unit + " " + decimal(worth, unit)})
	}
	doc.Parts = append(doc.Parts, sum)
	for _, member := range order {
		doc.Parts = append(doc.Parts, *people[member])
	}

	return &sdk.Exported{Document: doc}, failed
}

// currency is the one that the agency uses now.
func (d *desk) currency(ctx context.Context) (unit string, err error) {
	err = d.tx.QueryRowContext(ctx, `SELECT default_currency FROM core.tenants WHERE id = $1`, d.tenant()).Scan(&unit)

	return unit, err
}

// decimal writes an amount for a spreadsheet, with a point and the digits that the currency has.
func decimal(minor int64, unit string) string {
	digits := 2
	if known, err := currency.ParseISO(unit); err == nil {
		digits, _ = currency.Standard.Rounding(known)
	}
	if digits == 0 {
		return strconv.FormatInt(minor, 10)
	}
	whole := int64(math.Pow10(digits))

	return fmt.Sprintf("%d.%0*d", minor/whole, digits, minor%whole)
}
