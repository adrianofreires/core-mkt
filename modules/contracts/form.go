package contracts

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strconv"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	groupAbout = "contracts.group.about"
	groupTerm  = "contracts.group.term"
	groupMoney = "contracts.group.money"
	groupLate  = "contracts.group.late"
	groupExit  = "contracts.group.exit"
)

// maxNotice is a year, as in the database.
const maxNotice = 365

func form(ctx context.Context, tx sdk.Tx, target sdk.Target) ([]sdk.Field, error) {
	terms, err := tx.Terms(ctx)
	if err != nil {
		return nil, err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	c := contract{ClientID: target.With["client"], OwnerID: tx.Person().MembershipID, Currency: terms.Currency, AtEnd: endsWithWarning, AdjustMonths: 12, Fine: terms.Fine, Interest: terms.Interest, Deal: sdk.NewDeal()}
	c.Start = today
	c.End = sdk.DealEnd(today, "12", "")
	if target.Operation != sdk.Create {
		if c, err = find(ctx, tx, target.ID); err != nil {
			return nil, err
		}
		if !sees(tx) { // Nobody writes what they do not see.
			return nil, sdk.ErrNotFound
		}
	}
	if target.Operation == sdk.Edit && c.State != draft {
		return signedForm(ctx, tx, c)
	}
	if target.Operation == sdk.Copy {
		// It starts at the amounts of today, and with the length that the first text had.
		now := c.on(today)
		c.End, c.Later = c.agreed(), nil
		if c.Day = now.Day; len(once(now.Lines)) != len(once(c.Lines)) {
			c.Parts, c.Split, c.First = nil, 1, ""
		}
		c.Lines = slices.Clone(now.Lines)
		for i := range c.Lines {
			c.Lines[i].ID = "" // Another contract, with projects of its own.
		}
		if c.Title, err = tx.Text("contracts.contract.copy_of", map[string]any{"name": c.Title}); err != nil {
			return nil, err
		}
		c.Title = string([]rune(c.Title)[:min(len([]rune(c.Title)), maxTitle)])
	}
	mine, err := tx.Clients(ctx)
	if err != nil {
		return nil, err
	}
	if target.Operation == sdk.Create {
		if !slices.ContainsFunc(mine, func(one sdk.Client) bool { return one.ID == c.ClientID }) {
			c.ClientID = "" // The browser sent it, and the name of a client that the person does not see stays unknown.
		}
		c.Currency = currencyFor(terms, mine, c.ClientID, target.With["currency"])
	}
	services, err := tx.Services(ctx)
	if err != nil {
		return nil, err
	}
	var chooser *sdk.Field
	if target.Operation == sdk.Create {
		all, err := libraryOf(ctx, tx)
		if err != nil {
			return nil, err
		}
		chooser = all.startWith(target.With[sdk.TemplateField])
		if t := all.find(target.With[sdk.TemplateField]); t != nil {
			c.TypeID, c.Lines = t.TypeID, t.lines(services, c.Currency)
		}
	}
	l, err := lookUp(ctx, tx, c)
	if err != nil {
		return nil, err
	}
	if l.types.find(c.TypeID) == nil {
		c.TypeID = ""
	}

	// Only the clients that the person sees, and those that the contract already has.
	clients := func(now string) (options []sdk.Option) {
		for _, one := range mine {
			options = append(options, sdk.ClientOption(one))
		}
		if known, ok := l.clients[now]; ok && !slices.ContainsFunc(mine, func(one sdk.Client) bool { return one.ID == now }) {
			options = append(options, sdk.ClientOption(known))
		}

		return options
	}
	owners, err := ownerOptions(ctx, tx, l, c.OwnerID)
	if err != nil {
		return nil, err
	}
	of := clients(c.ClientID)
	if !slices.ContainsFunc(of, func(one sdk.Option) bool { return one.Value == c.ClientID }) {
		c.ClientID = ""
		of = append([]sdk.Option{{Label: "contracts.contract.choose_client"}}, of...)
	}
	who, err := clientFields(ctx, tx, of, c.ClientID)
	if err != nil {
		return nil, err
	}

	fields := []sdk.Field{
		{Name: "revision", Kind: sdk.FieldHidden, Value: []string{strconv.Itoa(c.Revision)}},
	}
	if chooser != nil {
		fields = append(fields, *chooser)
	}
	fields = append(fields, sdk.Field{Name: "title", Kind: sdk.FieldText, Label: "contracts.contract.name", Hint: "contracts.contract.name_help", Required: true, Max: maxTitle, Value: []string{c.Title}, Group: groupAbout})
	fields = append(fields, who...)
	fields = append(fields,
		sdk.Field{Name: "type", Kind: sdk.FieldSelect, Label: "contracts.contract.type", Options: l.types.options(c.TypeID), Value: []string{c.TypeID}, Group: groupAbout, Half: true},
		sdk.Field{Name: "owner", Kind: sdk.FieldSelect, Label: "contracts.contract.owner", Required: true, Options: owners, Value: []string{c.OwnerID}, Group: groupAbout, Half: true},
	)
	if company := l.companyField(c.CompanyID); company != nil {
		fields = append(fields, *company)
	}
	lasts := []sdk.Option{}
	for _, months := range sdk.DealMonths {
		lasts = append(lasts, sdk.Option{Value: strconv.Itoa(months), Label: "contracts.lasts.months_" + strconv.Itoa(months)})
	}
	lasts = append(lasts, sdk.Option{Value: sdk.LastsDate, Label: "contracts.lasts.date"}, sdk.Option{Value: sdk.LastsOpen, Label: "contracts.lasts.open"})
	chosen, end := sdk.DealLasts(c.Start, c.End), ""
	if chosen == sdk.LastsDate {
		end = c.End
	}
	dated := []string{sdk.LastsDate}
	for _, months := range sdk.DealMonths {
		dated = append(dated, strconv.Itoa(months))
	}
	channels, err := channelOptions(ctx, tx, c.Lines)
	if err != nil {
		return nil, err
	}
	atEnd := []sdk.Option{}
	for _, one := range []string{endsWithWarning, endsInRenewal, endsOpen} {
		atEnd = append(atEnd, sdk.Option{Value: one, Label: "contracts.at_end." + one})
	}
	fields = append(fields,
		sdk.Field{Name: "start", Kind: sdk.FieldDate, Label: "contracts.contract.start", Required: true, Value: []string{c.Start}, Group: groupTerm, Half: true},
		sdk.Field{Name: "lasts", Kind: sdk.FieldSelect, Label: "contracts.contract.lasts", Required: true, Options: lasts, Value: []string{chosen}, Group: groupTerm, Half: true},
		sdk.Field{Name: "end", Kind: sdk.FieldDate, Label: "contracts.contract.last_day", Required: true, Value: []string{end}, Group: groupTerm, Half: true, When: "lasts", Is: []string{sdk.LastsDate}},
		sdk.Field{Name: "at_end", Kind: sdk.FieldSelect, Label: "contracts.contract.at_end", Required: true, Options: atEnd, Value: []string{c.AtEnd}, Group: groupTerm, Half: true, When: "lasts", Is: dated},
		currencyField(terms, mine, c),
		sdk.Field{Name: "deal", Kind: sdk.FieldDeal, Label: "contracts.contract.services", Required: true, Value: []string{c.Value()}, Group: groupMoney, Deal: &sdk.DealForm{
			Start: "start", Lasts: "lasts", End: "end", Currency: "currency", Services: services, Channels: channels, Keeps: tx.Can(sdk.PermissionServices), Home: terms.Home, Foreign: terms.Foreign,
		}},
		sdk.Field{Name: "payer", Kind: sdk.FieldSelect, Label: "contracts.contract.payer", Hint: "contracts.contract.payer_help", Options: append([]sdk.Option{{Label: "contracts.contract.payer_same"}}, clients(c.PayerID)...), Value: []string{c.PayerID}, Group: groupLate, Half: true},
		sdk.Field{Name: "grace", Kind: sdk.FieldNumber, Label: "contracts.contract.grace", Hint: "contracts.contract.grace_help", Max: maxGrace, Value: []string{plain(int64(c.Grace), strconv.FormatInt(int64(c.Grace), 10))}, Group: groupLate, Half: true},
		rate("fine", c.Fine), rate("interest", c.Interest), rate("discount", c.Discount),
	)

	exit, err := exitFields(ctx, tx, c)

	return append(fields, exit...), err
}

// currencyFor is what a new contract starts with: the one that the person chose, that of the client, or the main one.
func currencyFor(terms sdk.Terms, clients []sdk.Client, client, chosen string) string {
	if slices.Contains(terms.Currencies, chosen) {
		return chosen
	}
	for _, one := range clients {
		if one.ID == client && slices.Contains(terms.Currencies, one.Currency) {
			return one.Currency
		}
	}

	return terms.Currency
}

// currencyField asks for the one of the whole contract, only when there is a choice. Another client starts it again.
func currencyField(terms sdk.Terms, clients []sdk.Client, c contract) sdk.Field {
	field := sdk.Field{Name: "currency", Kind: sdk.FieldHidden, Value: []string{c.Currency}, Group: groupMoney, Follows: "client"}
	for _, one := range terms.Currencies {
		field.Options = append(field.Options, sdk.Option{Value: one, Text: one, As: "currency"})
	}
	if !slices.Contains(terms.Currencies, c.Currency) { // The agency stopped offering it, and the contract stays in it.
		field.Options = append(field.Options, sdk.Option{Value: c.Currency, Text: c.Currency, As: "currency"})
	}
	if len(field.Options) == 1 {
		return field
	}
	field.Kind, field.Label, field.Required, field.Half = sdk.FieldSelect, "contracts.contract.currency", true, true
	switch {
	case slices.ContainsFunc(clients, func(one sdk.Client) bool { return one.ID == c.ClientID && one.Currency == c.Currency }):
		field.Hint = "contracts.contract.currency_client"
	case c.Currency == terms.Currency:
		field.Hint = "contracts.contract.currency_main"
	}

	return field
}

// signedForm has what a signed contract may still change: how the agency finds it, and nothing of what both sides agreed.
func signedForm(ctx context.Context, tx sdk.Tx, c contract) ([]sdk.Field, error) {
	l, err := lookUp(ctx, tx, c)
	if err != nil {
		return nil, err
	}
	owners, err := ownerOptions(ctx, tx, l, c.OwnerID)

	return []sdk.Field{
		stamp(c.Revision),
		{Name: "title", Kind: sdk.FieldText, Label: "contracts.contract.name", Hint: "contracts.contract.signed_help", Required: true, Max: maxTitle, Value: []string{c.Title}, Group: groupAbout},
		{Name: "type", Kind: sdk.FieldSelect, Label: "contracts.contract.type", Options: l.types.options(c.TypeID), Value: []string{c.TypeID}, Group: groupAbout, Half: true},
		{Name: "owner", Kind: sdk.FieldSelect, Label: "contracts.contract.owner", Required: true, Options: owners, Value: []string{c.OwnerID}, Group: groupAbout, Half: true},
	}, err
}

func saveSigned(ctx context.Context, tx sdk.Tx, before contract, sent sdk.Values) (string, error) {
	c := before
	c.Title, c.TypeID, c.OwnerID = sent.Get("title"), sent.Get("type"), sent.Get("owner")
	changed := changesOf(before, c)
	if len(changed) == 0 {
		return c.ID, nil
	}
	if err := changed.log(ctx, tx, c.ID); err != nil {
		return "", err
	}
	_, err := tx.Exec(ctx, `UPDATE mod_contracts.contracts SET title = $2, type_id = $3, owner_id = $4, revision = revision + 1, updated_at = NOW(), updated_by = $5 WHERE id = $1`,
		c.ID, c.Title, c.TypeID, c.OwnerID, tx.Person().UserID)

	return c.ID, err
}

// exitFields ask what the text says about how the price rises, and how somebody leaves.
func exitFields(ctx context.Context, tx sdk.Tx, c contract) ([]sdk.Field, error) {
	suggested, searches, err := suggestions(ctx, tx)
	rises, months := []string{"index", "fixed"}, []sdk.Option{}
	kinds := []sdk.Option{{Label: "contracts.adjust.kind_none"}}
	for _, one := range rises {
		kinds = append(kinds, sdk.Option{Value: one, Label: "contracts.adjust.kind_" + one})
	}
	for _, one := range []int{6, 12, 24} {
		months = append(months, sdk.Option{Value: strconv.Itoa(one), Label: "contracts.lasts.months_" + strconv.Itoa(one)})
	}

	return []sdk.Field{
		{Name: "adjust", Kind: sdk.FieldSelect, Label: "contracts.contract.adjust", Hint: "contracts.contract.adjust_help", Options: kinds, Value: []string{c.Adjust}, Group: groupExit, Half: true},
		{Name: "adjust_name", Kind: sdk.FieldText, Label: "contracts.contract.adjust_name", Hint: "contracts.contract.adjust_name_help", Required: true, Max: 80, Value: []string{c.AdjustName}, Options: suggested, About: searches, Group: groupExit, Half: true, When: "adjust", Is: rises[:1]},
		{Name: "adjust_rate", Kind: sdk.FieldDecimal, Label: "contracts.contract.adjust_rate", Required: true, Unit: "%", Decimals: 2, Value: []string{plain(c.AdjustRate, sdk.PercentText(c.AdjustRate))}, Group: groupExit, Half: true, When: "adjust", Is: rises[1:]},
		{Name: "adjust_months", Kind: sdk.FieldSelect, Label: "contracts.contract.adjust_months", Required: true, Options: months, Value: []string{strconv.Itoa(c.AdjustMonths)}, Group: groupExit, Half: true, When: "adjust", Is: rises},
		{Name: "notice_days", Kind: sdk.FieldNumber, Label: "contracts.contract.notice", Hint: "contracts.contract.notice_help", Max: maxNotice, Value: []string{plain(int64(c.Notice), strconv.Itoa(c.Notice))}, Group: groupExit, Half: true},
	}, err
}

// plain leaves a zero empty, because it means that there is none.
func plain(number int64, text string) string {
	if number == 0 {
		return ""
	}

	return text
}

func rate(name string, now int64) sdk.Field {
	return sdk.Field{Name: name, Kind: sdk.FieldDecimal, Label: "contracts.contract." + name, Hint: "contracts.contract." + name + "_help", Unit: "%", Decimals: 2, Value: []string{plain(now, sdk.PercentText(now))}, Group: groupLate, Half: true}
}

func ownerOptions(ctx context.Context, tx sdk.Tx, l lookup, now string) ([]sdk.Option, error) {
	team, err := tx.Team(ctx)
	if one, ok := l.people[now]; ok && !one.Active { // Who left the agency stays until somebody else answers for it.
		team = append(team, one)
	}
	options := []sdk.Option{}
	for _, person := range team {
		options = append(options, sdk.PersonOption(person))
	}

	return options, err
}

// companyField asks for the company only when there is a choice.
func (l lookup) companyField(now string) *sdk.Field {
	options, chosen := []sdk.Option{}, ""
	for _, one := range l.companies {
		if one.Archived && one.ID != now {
			continue
		}
		options = append(options, sdk.Option{Value: one.ID, Text: one.Name})
		if one.ID == now || one.Default && chosen == "" {
			chosen = one.ID
		}
	}
	if len(options) < 2 {
		return nil
	}
	if now != "" {
		chosen = now
	}

	return &sdk.Field{Name: "company", Kind: sdk.FieldSelect, Label: "contracts.contract.company", Hint: "contracts.contract.company_help", Required: true, Options: options, Value: []string{chosen}, Group: groupAbout, Half: true}
}

// onlyCompany is the one of a contract when nobody had to choose: that of an agency with one, or none.
func (l lookup) onlyCompany(now string) string {
	if now != "" {
		return now
	}
	for _, one := range l.companies {
		if !one.Archived {
			return one.ID
		}
	}

	return ""
}

// read takes a contract from what somebody sent. before is the one that it changes, or an empty one.
func readForm(sent sdk.Values, before contract) (contract, error) {
	c := before
	c.Title, c.ClientID, c.TypeID, c.OwnerID = sent.Get("title"), sent.Get("client"), sent.Get("type"), sent.Get("owner")
	if sent.Has("company") {
		c.CompanyID = sent.Get("company")
	}
	deal, problem, _, err := sdk.ReadDeal(sent.Get("deal"))
	if err != nil {
		return c, err
	}
	if problem != "" { // The Core already refused it.
		return c, &sdk.FieldError{Field: "deal", Key: problem}
	}
	c.Deal, c.Currency = deal, sent.Get("currency")
	c.Start, c.AtEnd = sent.Get("start"), sent.Get("at_end")
	c.End = sdk.DealEnd(c.Start, sent.Get("lasts"), sent.Get("end"))
	if c.AtEnd == "" {
		c.AtEnd = endsWithWarning
	}
	if c.End != "" && c.End < c.Start {
		return c, &sdk.FieldError{Field: "end", Key: "contracts.errors.end_before_start"}
	}
	if c.End > sdk.AddMonths(c.Start, 12*sdk.MaxDealYears, 0) {
		return c, &sdk.FieldError{Field: "end", Key: "contracts.errors.too_long", Values: map[string]any{"years": sdk.MaxDealYears}}
	}
	if c.PayerID = sent.Get("payer"); c.PayerID == c.ClientID {
		c.PayerID = ""
	}
	c.Fine, c.Interest, c.Discount = 0, 0, 0
	for name, to := range map[string]*int64{"fine": &c.Fine, "interest": &c.Interest, "discount": &c.Discount} {
		if text := sent.Get(name); text != "" {
			if *to = sdk.ReadPercent(text); *to < 0 || *to > 100_00 {
				return c, &sdk.FieldError{Field: name, Key: "contracts.errors.rate"}
			}
		}
	}
	c.Grace, _ = strconv.Atoi(sent.Get("grace")) // The Core checked it.
	c.Notice, _ = strconv.Atoi(sent.Get("notice_days"))
	c.Adjust, c.AdjustName, c.AdjustRate, c.AdjustMonths = sent.Get("adjust"), "", 0, 12
	if c.Adjust != "" {
		c.AdjustName, c.AdjustRate = sent.Get("adjust_name"), sdk.ReadPercent(cmp.Or(sent.Get("adjust_rate"), "0"))
		c.AdjustMonths, _ = strconv.Atoi(sent.Get("adjust_months"))
	}
	if c.Adjust == "fixed" && (c.AdjustRate <= 0 || c.AdjustRate > 100_00) {
		return c, &sdk.FieldError{Field: "adjust_rate", Key: "contracts.errors.rate"}
	}
	return c, nil
}

func save(ctx context.Context, tx sdk.Tx, target sdk.Target, sent sdk.Values) (string, error) {
	if err := lockTypes(ctx, tx, false); err != nil {
		return "", err
	}
	before, err := contract{State: draft}, error(nil)
	switch target.Operation {
	case sdk.Edit:
		if before, err = lock(ctx, tx, target.ID); err != nil {
			return "", err
		}
		if seen := sent.Get("revision"); seen != "" && seen != strconv.Itoa(before.Revision) {
			return "", &sdk.FieldError{Field: "title", Key: "contracts.errors.changed_meanwhile"}
		}
		if before.State != draft {
			return saveSigned(ctx, tx, before, sent)
		}
	case sdk.Copy:
		from, err := find(ctx, tx, target.ID)
		if err != nil {
			return "", err
		}
		before.CompanyID, before.Lines = from.CompanyID, from.on(from.Start).Lines
	}
	if err := takeClient(ctx, tx, sent); err != nil {
		return "", err
	}
	c, err := readForm(sent, before)
	if err != nil {
		return "", err
	}
	l, err := lookUp(ctx, tx, before, c)
	if err != nil {
		return "", err
	}
	if c.CompanyID = l.onlyCompany(c.CompanyID); c.TypeID != "" && l.types.find(c.TypeID) == nil {
		return "", &sdk.FieldError{Field: "type", Key: "core.form.choose"} // Somebody deleted it meanwhile.
	}
	if err := takeLines(ctx, tx, &c.Deal, before.Lines, c.Currency); err != nil {
		return "", err
	}

	if target.Operation == sdk.Edit {
		changed := changesOf(before, c)
		if len(changed) == 0 {
			return c.ID, nil
		}
		if err := changed.log(ctx, tx, c.ID); err != nil {
			return "", err
		}

		if err := c.write(ctx, tx, false); err != nil {
			return "", err
		}
		if before.ClientID != c.ClientID {
			err = dropClient(ctx, tx, before.ClientID)
		}

		return c.ID, err
	}
	written, err := startingText(ctx, tx, target, sent, &c)
	if err != nil {
		return "", err
	}
	c.ID = sdk.NewID()
	if c.Code, err = tx.NextCode(ctx, kind, "CTR"); err != nil {
		return "", err
	}
	if err := c.write(ctx, tx, true); err != nil {
		return "", err
	}
	if written != "" {
		if err := tx.Write(ctx, kind, c.ID, written); err != nil {
			return "", err
		}
	}

	return c.ID, changes{{action: "created"}}.log(ctx, tx, c.ID)
}

// startingText is that of the template that somebody chose, or of the contract that they copy.
func startingText(ctx context.Context, tx sdk.Tx, target sdk.Target, sent sdk.Values, c *contract) (string, error) {
	if target.Operation == sdk.Copy {
		return tx.Written(ctx, kind, target.ID)
	}
	c.Template = sent.Get(sdk.TemplateField)
	if c.Template == "" {
		return "", nil
	}
	all, err := libraryOf(ctx, tx)
	if err != nil {
		return "", err
	}
	t := all.find(c.Template)
	if t == nil { // Somebody deleted it meanwhile.
		return "", &sdk.FieldError{Field: sdk.TemplateField, Key: "contracts.errors.template_gone"}
	}

	return t.Body, nil
}

// takeLines completes the services that somebody sent: their IDs, the names of the channels, and what goes to the catalog.
// before are those that the contract had.
func takeLines(ctx context.Context, tx sdk.Tx, deal *sdk.Deal, before []sdk.DealLine, currency string) error {
	deal.Identify()
	if slices.ContainsFunc(deal.Lines, func(line sdk.DealLine) bool { return len(line.Pieces) > 0 }) {
		names, err := channelsOf(ctx, tx)
		if err != nil {
			return err
		}
		had := map[string]string{}
		for _, one := range sdk.PiecesOf(before) {
			had[one.Channel] = one.Name
		}
		for _, line := range deal.Lines {
			for i := range line.Pieces {
				one := &line.Pieces[i]
				name, ok := names[one.Channel]
				if !ok {
					name, ok = had[one.Channel]
				}
				if !ok { // The form offers no other one.
					return &sdk.FieldError{Field: "deal", Key: "core.form.choose"}
				}
				one.Name = name
			}
		}
	}

	return keepServices(ctx, tx, deal, currency)
}

// keepServices puts in the catalog the lines that somebody asked to use again.
func keepServices(ctx context.Context, tx sdk.Tx, c *sdk.Deal, currency string) error {
	var list []sdk.Service
	var at []int
	for i, line := range c.Lines {
		if line.Keep {
			list = append(list, sdk.Service{Name: line.Name, Scope: line.Scope, Money: line.Money, Bill: line.Bill, Prices: []sdk.Money{{AmountMinor: line.Price, Currency: currency}}, Percent: line.Percent, Base: line.Base})
			at = append(at, i)
		}
	}
	if len(list) == 0 {
		return nil
	}
	ids, err := tx.KeepServices(ctx, list)
	for i, id := range ids {
		c.Lines[at[i]].Service, c.Lines[at[i]].Keep = id, false
	}

	return err
}

// insertLines writes the services and the parts of a contract, or of its change termID.
func insertLines(ctx context.Context, tx sdk.Tx, contractID, termID string, deal sdk.Deal) error {
	tenant, lines, parts, column, value := tx.Person().TenantID, "contract_lines", "installments", "", ""
	args := func(more ...any) []any { return append([]any{tenant, contractID}, more...) }
	if termID != "" {
		lines, parts, column = "term_lines", "term_installments", ", term_id"
	}
	for i, line := range deal.Lines {
		pieces, err := json.Marshal(append([]sdk.DealPieces{}, line.Pieces...))
		if err != nil {
			return err
		}
		all := args(i, line.Service, line.Name, line.Includes, line.Excludes, line.Term, line.Needs, line.Money, line.Bill, line.Quantity, line.Price, line.Percent, line.Base, line.Least, line.ID, string(pieces))
		if termID != "" {
			all, value = append(all, termID), ", $19"
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO mod_contracts.`+lines+` (tenant_id, contract_id, position, service_id, name, includes, excludes, term, needs, money, bill, quantity, price, percent, base, least, id, pieces`+column+`)
			VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18`+value+`)`, all...); err != nil {
			return err
		}
	}
	for i, part := range deal.Parts {
		all := args(i, part.Due, part.Amount)
		if termID != "" {
			all, value = append(all, termID), ", $6"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO mod_contracts.`+parts+` (tenant_id, contract_id, position, due_on, amount`+column+`) VALUES ($1, $2, $3, $4, $5`+value+`)`, all...); err != nil {
			return err
		}
	}

	return nil
}

func (c contract) write(ctx context.Context, tx sdk.Tx, fresh bool) error {
	who := tx.Person()
	if fresh {
		if _, err := tx.Exec(ctx, `
			INSERT INTO mod_contracts.contracts (id, tenant_id, code, title, client_id, owner_id, currency, starts_on, template_id, created_by, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($10, '')::uuid, $9, $9)`, c.ID, who.TenantID, c.Code, c.Title, c.ClientID, c.OwnerID, c.Currency, c.Start, who.UserID, c.Template); err != nil {
			return err
		}
	} else {
		for _, table := range []string{"contract_lines", "installments"} {
			if _, err := tx.Exec(ctx, `DELETE FROM mod_contracts.`+table+` WHERE contract_id = $1`, c.ID); err != nil {
				return err
			}
		}
	}
	if err := insertLines(ctx, tx, c.ID, "", c.Deal); err != nil {
		return err
	}
	// The last one, because whoever gives the contract to somebody else may stop seeing it.
	_, err := tx.Exec(ctx, `
		UPDATE mod_contracts.contracts SET title = $2, client_id = $3, payer_id = NULLIF($4, '')::uuid, company_id = NULLIF($5, '')::uuid, type_id = $6, owner_id = $7, currency = $8,
			starts_on = $9, ends_on = NULLIF($10, '')::date, at_end = $11, every = $12, due_day = $13, due_when = $14, part = $15, split = $16, split_from = NULLIF($17, '')::date,
			fine = $18, interest = $19, grace_days = $20, discount = $21, adjust = $24, adjust_name = $25, adjust_rate = $26, adjust_months = $27, notice_days = $28, revision = CASE WHEN $22 THEN 1 ELSE revision + 1 END, updated_at = NOW(), updated_by = $23
		WHERE id = $1`,
		c.ID, c.Title, c.ClientID, c.PayerID, c.CompanyID, c.TypeID, c.OwnerID, c.Currency, c.Start, c.End, c.AtEnd, c.Every, c.Day, c.When, c.Part, c.Split, c.First,
		c.Fine, c.Interest, c.Grace, c.Discount, fresh, who.UserID,
		c.Adjust, c.AdjustName, c.AdjustRate, c.AdjustMonths, c.Notice)

	return err
}

func remove(ctx context.Context, tx sdk.Tx, id string) (title, code string, err error) {
	c, err := lock(ctx, tx, id)
	if err != nil {
		return "", "", err
	}
	switch why := c.stays(); {
	case c.Kept: // The history of what was signed stays: such a contract is closed.
		if err := c.release(ctx, tx); err != nil {
			return "", "", err
		}
	case why != "":
		return "", "", &sdk.FieldError{Field: "code", Key: why}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mod_contracts.contracts WHERE id = $1`, id); err != nil {
		return "", "", err
	}

	if err := dropClient(ctx, tx, c.ClientID); err != nil {
		return "", "", err
	}

	return c.Title, c.Code, tx.Forget(ctx, kind, id)
}
