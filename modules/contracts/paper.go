package contracts

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

const tabText = "text"

// The text says every value, so it does not exist for who may not see them.
func text() *sdk.Paper {
	return &sdk.Paper{Tab: tabText, Sees: sees, About: about, Models: models, Changed: func(ctx context.Context, tx sdk.Tx, id, what string) error {
		return changes{{action: what}}.log(ctx, tx, id)
	}, Signing: signContracts()}
}

// lockedIn are the key of the state of a document, and that of why nobody writes its text then.
func lockedIn(state string) (said, why string) {
	said = "contracts.state." + state
	switch state {
	case draft:
		return said, ""
	case awaiting:
		return said, "contracts.paper.waiting"
	case refused:
		return said, "contracts.paper.refused"
	}

	return said, "contracts.paper.locked"
}

// noTerm, noOnce, and the others are why a contract has no value for a field.
const (
	noTerm = "contracts.paper.without_end"
	noSuch = "contracts.paper.without_it"
	noWord = "contracts.paper.without_words"
)

// about says between whom a contract is, and what its text may take from it. Without an ID, it is for a template.
func about(ctx context.Context, tx sdk.Tx, id string) (*sdk.PaperAbout, error) {
	c := contract{Deal: sdk.NewDeal()}
	if id != "" {
		var err error
		if c, err = find(ctx, tx, id); err != nil {
			return nil, err
		}
	}
	all := &sdk.PaperAbout{Title: c.Title, Code: c.Code, Client: c.ClientID, Company: c.CompanyID}
	if id != "" {
		all.Version = c.Round.Version
		all.State, all.Locked = lockedIn(c.State)
	}
	// What changes after the signature is of the addenda, and never of this text.
	c = c.signed()
	w := writer{ctx: ctx, tx: tx, c: c, whole: c, blank: id == ""}
	w.contract()
	if w.blank { // A template may be for an addendum too.
		w.changes = &term{}
		w.addendum()
	}
	w.services()
	w.values()
	all.Fields = w.fields

	return all, w.err
}

// writer puts the fields together. After an error, it writes nothing else.
type writer struct {
	ctx context.Context
	tx  sdk.Tx
	c   contract
	// whole has the total: that of the contract, with the addendum.
	whole contract
	// changes is the addendum that the text is of, and was what repeated before it.
	changes *term
	was     sdk.Deal
	blank   bool
	group   string
	fields  []sdk.PaperField
	err     error
}

func (w *writer) text(key string, values map[string]any) (text string) {
	if w.err == nil {
		text, w.err = w.tx.Text(key, values)
	}

	return text
}

func (w *writer) date(day string) (text string) {
	if w.err == nil && day != "" {
		text, w.err = w.tx.Date(day)
	}

	return text
}

// add takes the value of a field, and why there is none.
func (w *writer) add(name, value, unused string) {
	one := sdk.PaperField{Name: w.group + "." + name, Label: "contracts.paper." + w.group + "_" + name, Group: "contracts.paper.group_" + w.group, Value: value, Where: sdk.PaperRecord}
	if w.blank {
		one.Value = ""
	} else if value == "" {
		one.Unused = unused
	}
	w.fields = append(w.fields, one)
}

func (w *writer) table(name string, table *sdk.PaperTable, unused string) {
	w.add(name, "", unused)
	one := &w.fields[len(w.fields)-1]
	if one.Block = true; !w.blank && len(table.Rows) > 0 {
		one.Table, one.Unused = table, ""
	}
}

func (w *writer) contract() {
	w.group = "contract"
	c := w.c
	w.add("code", c.Code, "")
	w.add("title", c.Title, "")
	w.add("start", w.date(c.Start), "")
	w.add("end", w.date(c.End), noTerm)
	w.add("length", w.length(), noTerm)
	atEnd := ""
	if c.End != "" && !w.blank {
		atEnd = w.text("contracts.at_end."+c.AtEnd, nil)
	}
	w.add("at_end", atEnd, noTerm)
	today := ""
	if w.err == nil {
		today, w.err = w.tx.Today(w.ctx)
	}
	w.add("today", w.date(cmp.Or(w.c.SignedOn, today)), "")
	notice := ""
	if c.Notice > 0 {
		notice = w.text("contracts.paper.days", map[string]any{"count": c.Notice})
	}
	w.add("notice", notice, noSuch)
}

// addendum has what only the text of an addendum may say.
func (w *writer) addendum() {
	w.group = "addendum"
	t := w.changes
	w.add("number", strconv.Itoa(t.Number), "")
	w.add("signed_on", w.date(w.c.SignedOn), "")
	w.add("start", w.date(t.Start), "")
	table := &sdk.PaperTable{Head: []string{w.text("contracts.contract.service", nil), w.text("contracts.addendum.before", nil), w.text("contracts.addendum.after", nil)}}
	if !w.blank {
		for _, one := range shifts(standing(w.was.Lines), t.Lines, w.c.Currency) {
			name := one.Text
			if one.Label != "" {
				name += ", " + w.text(one.Label, nil)
			}
			table.Rows = append(table.Rows, []string{name, w.said(one.From), w.said(one.To)})
		}
	}
	w.table("changes", table, "contracts.paper.without_changes")
	w.add("before", w.amount(w.was.Sum(sdk.BillMonthly, sdk.MoneyAgency)), noSuch)
	w.add("after", w.amount(t.Sum(sdk.BillMonthly, sdk.MoneyAgency)), noSuch)
}

// said writes a cell of a shift.
func (w *writer) said(cell *sdk.Cell) string {
	if cell == nil {
		return ""
	}
	if cell.Label != "" {
		return w.text(cell.Label, nil)
	}
	if len(cell.Amounts) > 0 {
		all := []sdk.DealPieces{}
		for _, one := range cell.Amounts {
			all = append(all, sdk.DealPieces{Name: one.Text, Count: one.Count})
		}

		return w.pieces(all)
	}
	parts := []string{}
	for _, one := range cell.Worth {
		parts = append(parts, w.text(one.Label, map[string]any{"amount": w.tx.Amount(one.Amount, one.Currency), "percent": strings.TrimSuffix(w.tx.Percent(one.Percent), "%")}))
	}

	return strings.Join(parts, "\n")
}

// length is how long the contract lasts, in months when they are whole.
func (w *writer) length() string {
	c := w.c
	if c.End == "" {
		return ""
	}
	for months := 1; months <= 12*sdk.MaxDealYears; months++ {
		switch end := sdk.DealEnd(c.Start, strconv.Itoa(months), ""); {
		case end == c.End:
			return w.text("contracts.paper.months", map[string]any{"count": months})
		case end > c.End:
			return w.text("contracts.paper.until", map[string]any{"date": w.date(c.End)})
		}
	}

	return ""
}

func (w *writer) amount(minor int64) string {
	if minor == 0 {
		return ""
	}

	return w.tx.Amount(minor, w.c.Currency)
}

func (w *writer) services() {
	w.group = "services"
	c := w.c
	table := &sdk.PaperTable{Amounts: true, Head: []string{
		w.text("contracts.contract.service", nil), w.text("contracts.contract.billing", nil), w.text("contracts.contract.quantity", nil), w.text("contracts.contract.amount", nil),
	}}
	scope := &sdk.PaperTable{Head: []string{w.text("contracts.contract.service", nil), w.text("contracts.paper.scope", nil)}}
	for _, line := range c.Lines {
		bill := "contracts.bill." + line.Bill
		if line.Money == sdk.MoneyOthers {
			bill = "contracts.bill.others_" + line.Bill
		}
		quantity, amount := strconv.FormatInt(line.Quantity, 10), w.amount(line.Amount())
		if line.Bill == sdk.BillShare {
			quantity, amount = "", strings.TrimSpace(w.tx.Percent(line.Percent)+" "+line.Base)
			if line.Least > 0 {
				amount += "\n" + w.text("contracts.paper.at_least", map[string]any{"amount": w.amount(line.Least)})
			}
		} else if amount == "" {
			amount = w.text("contracts.contract.no_value", nil)
		}
		table.Rows = append(table.Rows, []string{line.Name, w.text(bill, nil), quantity, amount})
		said := []string{}
		for _, part := range []struct{ label, text string }{{"includes", line.Includes}, {"excludes", line.Excludes}, {"term", line.Term}, {"needs", line.Needs}} {
			if part.text != "" {
				said = append(said, w.text("contracts.scope."+part.label, nil)+": "+part.text)
			}
		}
		if len(line.Pieces) > 0 {
			label := "contracts.scope.pieces"
			if line.Bill == sdk.BillOnce {
				label = "contracts.scope.pieces_once"
			}
			said = append(said, w.text(label, nil)+": "+w.pieces(line.Pieces))
		}
		if len(said) > 0 {
			scope.Rows = append(scope.Rows, []string{line.Name, strings.Join(said, "\n")})
		}
	}
	for _, sum := range []struct{ label, bill, money string }{
		{"month", sdk.BillMonthly, sdk.MoneyAgency}, {"once", sdk.BillOnce, sdk.MoneyAgency}, {"others_month", sdk.BillMonthly, sdk.MoneyOthers}, {"others_once", sdk.BillOnce, sdk.MoneyOthers},
	} {
		if amount := w.amount(c.Sum(sum.bill, sum.money)); amount != "" {
			table.Foot = append(table.Foot, []string{w.text("contracts.sum."+sum.label, nil), "", "", amount})
		}
	}
	w.table("table", table, noSuch)
	w.table("scope", scope, "contracts.paper.without_scope")
	w.add("pieces", w.pieces(sdk.PiecesOf(standing(c.Lines))), noSuch)
}

func (w *writer) pieces(all []sdk.DealPieces) string {
	said := []string{}
	for _, one := range all {
		said = append(said, w.text("contracts.paper.piece", map[string]any{"channel": one.Name, "count": one.Count}))
	}

	return strings.Join(said, ", ")
}

func (w *writer) values() {
	w.group = "values"
	c := w.c
	sum := func(name string, minor int64, unused string) {
		w.add(name, w.amount(minor), unused)
		words := ""
		if minor > 0 {
			words, unused = w.tx.InWords(minor, c.Currency), noWord
		}
		w.add(name+"_words", words, unused)
	}
	sum("monthly", c.Sum(sdk.BillMonthly, sdk.MoneyAgency), noSuch)
	sum("once", c.Sum(sdk.BillOnce, sdk.MoneyAgency), noSuch)
	parts := &sdk.PaperTable{Amounts: true, Head: []string{w.text("contracts.charge.due", nil), w.text("contracts.contract.amount", nil)}}
	if !w.blank {
		for _, one := range c.Once() {
			parts.Rows = append(parts.Rows, []string{w.date(one.Due), w.amount(one.Amount)})
		}
	}
	w.table("installments", parts, noSuch)
	total, ends := int64(0), false
	if !w.blank {
		total, ends = w.whole.Total()
	}
	why := noSuch
	if !ends {
		why = noTerm
	}
	sum("total", total, why)
	due := ""
	if c.Sum(sdk.BillMonthly, sdk.MoneyAgency) > 0 {
		due = strconv.Itoa(c.Day)
	}
	w.add("due_day", due, noSuch)
	for _, one := range []struct {
		name string
		rate int64
	}{{"fine", c.Fine}, {"interest", c.Interest}, {"discount", c.Discount}} {
		rate := ""
		if one.rate > 0 {
			rate = w.tx.Percent(one.rate)
		}
		w.add(one.name, rate, noSuch)
	}
	rule := ""
	if c.Adjust != "" && !w.blank && w.err == nil {
		rule, w.err = c.rule(w.tx)
	}
	w.add("adjust", rule, noSuch)
	grace := ""
	if c.Grace > 0 {
		grace = w.text("contracts.paper.days", map[string]any{"count": c.Grace})
	}
	w.add("grace", grace, noSuch)
}

// newClient is the choice of who is not a client yet, whose name and e-mail the form then asks for.
const newClient = "new"

// clientFields ask for the client: one that exists, somebody else's lead, or somebody new.
func clientFields(ctx context.Context, tx sdk.Tx, options []sdk.Option, now string) ([]sdk.Field, error) {
	leads, err := tx.Leads(ctx)
	if err != nil {
		return nil, err
	}
	for i := range options {
		if options[i].Value != "" {
			options[i].Group = "contracts.contract.clients"
		}
	}
	has := func(id string) bool {
		return slices.ContainsFunc(options, func(one sdk.Option) bool { return one.Value == id })
	}
	for _, one := range leads {
		option := sdk.ClientOption(one)
		if option.Group = "contracts.contract.leads"; !has(one.ID) {
			options = append(options, option)
		}
	}
	options = append(options, sdk.Option{Value: newClient, Label: "contracts.contract.new_client", Group: "contracts.contract.leads"})
	fresh := func(field sdk.Field) sdk.Field {
		field.Group, field.Half, field.When, field.Is = groupAbout, true, "client", []string{newClient}

		return field
	}

	return []sdk.Field{
		{Name: "client", Kind: sdk.FieldSelect, Label: "contracts.contract.client", Required: true, Options: options, Value: []string{now}, Group: groupAbout, Half: true},
		fresh(sdk.Field{Name: "lead_name", Kind: sdk.FieldText, Label: "contracts.contract.lead_name", Hint: "contracts.contract.lead_help", Required: true, Max: maxTitle, Value: []string{""}}),
		fresh(sdk.Field{Name: "lead_email", Kind: sdk.FieldEmail, Label: "contracts.contract.lead_email", Required: true, Max: 254, Value: []string{""}}),
		fresh(sdk.Field{Name: "lead_document", Kind: sdk.FieldText, Label: "contracts.contract.lead_document", Hint: "contracts.contract.lead_document_help", Max: 40, Value: []string{""}}),
	}, nil
}

// takeClient adds who is not a client yet, when the form is about them.
func takeClient(ctx context.Context, tx sdk.Tx, sent sdk.Values) error {
	if sent.Get("client") != newClient {
		return nil
	}
	id, err := tx.AddLead(ctx, sdk.Prospect{Name: sent.Get("lead_name"), Email: sent.Get("lead_email"), Document: sent.Get("lead_document")})
	if refused, ok := err.(*sdk.FieldError); ok { //nolint:errorlint // AddLead returns it as it is.
		return &sdk.FieldError{Field: "lead_" + refused.Field, Key: refused.Key, Values: refused.Values}
	}
	sent["client"] = []string{id}

	return err
}

// dropClient forgets who was not a client yet when no contract is about them anymore.
func dropClient(ctx context.Context, tx sdk.Tx, id string) error {
	used := true
	if err := tx.WholeAgency(ctx, func() error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM mod_contracts.contracts WHERE tenant_id = core.rls_tenant_id() AND $1::uuid IN (client_id, payer_id))`, id).Scan(&used)
	}); err != nil || used {
		return err
	}

	return tx.DropLead(ctx, id)
}
