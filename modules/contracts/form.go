package contracts

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	groupAbout  = "contracts.group.about"
	groupTerm   = "contracts.group.term"
	groupMoney  = "contracts.group.money"
	groupLate   = "contracts.group.late"
	groupExit   = "contracts.group.exit"
	groupPieces = "contracts.group.pieces"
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
		c.Lines = now.Lines
		if c.Title, err = tx.Text("contracts.contract.copy_of", map[string]any{"name": c.Title}); err != nil {
			return nil, err
		}
		c.Title = string([]rune(c.Title)[:min(len([]rune(c.Title)), maxTitle)])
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

	mine, err := tx.Clients(ctx)
	if err != nil {
		return nil, err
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
	atEnd := []sdk.Option{}
	for _, one := range []string{endsWithWarning, endsInRenewal, endsOpen} {
		atEnd = append(atEnd, sdk.Option{Value: one, Label: "contracts.at_end." + one})
	}
	currencies := []sdk.Option{}
	for _, one := range terms.Currencies {
		currencies = append(currencies, sdk.Option{Value: one, Text: one})
	}
	fields = append(fields,
		sdk.Field{Name: "start", Kind: sdk.FieldDate, Label: "contracts.contract.start", Required: true, Value: []string{c.Start}, Group: groupTerm, Half: true},
		sdk.Field{Name: "lasts", Kind: sdk.FieldSelect, Label: "contracts.contract.lasts", Required: true, Options: lasts, Value: []string{chosen}, Group: groupTerm, Half: true},
		sdk.Field{Name: "end", Kind: sdk.FieldDate, Label: "contracts.contract.last_day", Required: true, Value: []string{end}, Group: groupTerm, Half: true, When: "lasts", Is: []string{sdk.LastsDate}},
		sdk.Field{Name: "at_end", Kind: sdk.FieldSelect, Label: "contracts.contract.at_end", Required: true, Options: atEnd, Value: []string{c.AtEnd}, Group: groupTerm, Half: true, When: "lasts", Is: dated},
		sdk.Field{Name: "currency", Kind: sdk.FieldSelect, Label: "contracts.contract.currency", Required: true, Options: currencies, Value: []string{c.Currency}, Group: groupMoney, Half: true},
		sdk.Field{Name: "deal", Kind: sdk.FieldDeal, Label: "contracts.contract.services", Required: true, Value: []string{c.Value()}, Group: groupMoney, Deal: &sdk.DealForm{
			Start: "start", Lasts: "lasts", End: "end", Currency: "currency", Services: services, Keeps: tx.Can(sdk.PermissionServices), Home: terms.Home, Foreign: terms.Foreign,
		}},
		sdk.Field{Name: "payer", Kind: sdk.FieldSelect, Label: "contracts.contract.payer", Hint: "contracts.contract.payer_help", Options: append([]sdk.Option{{Label: "contracts.contract.payer_same"}}, clients(c.PayerID)...), Value: []string{c.PayerID}, Group: groupLate, Half: true},
		sdk.Field{Name: "grace", Kind: sdk.FieldNumber, Label: "contracts.contract.grace", Hint: "contracts.contract.grace_help", Max: maxGrace, Value: []string{plain(int64(c.Grace), strconv.FormatInt(int64(c.Grace), 10))}, Group: groupLate, Half: true},
		rate("fine", c.Fine), rate("interest", c.Interest), rate("discount", c.Discount),
	)
	fields = append(fields, exitFields(c)...)
	pieces, err := piecesField(ctx, tx, c)
	if err != nil {
		return nil, err
	}
	if pieces != nil {
		fields = append(fields, *pieces)
	}

	return fields, nil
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
func exitFields(c contract) []sdk.Field {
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
		{Name: "adjust_name", Kind: sdk.FieldText, Label: "contracts.contract.adjust_name", Hint: "contracts.contract.adjust_name_help", Required: true, Max: 80, Value: []string{c.AdjustName}, Group: groupExit, Half: true, When: "adjust", Is: rises[:1]},
		{Name: "adjust_rate", Kind: sdk.FieldDecimal, Label: "contracts.contract.adjust_rate", Required: true, Unit: "%", Decimals: 2, Value: []string{plain(c.AdjustRate, sdk.PercentText(c.AdjustRate))}, Group: groupExit, Half: true, When: "adjust", Is: rises[1:]},
		{Name: "adjust_months", Kind: sdk.FieldSelect, Label: "contracts.contract.adjust_months", Required: true, Options: months, Value: []string{strconv.Itoa(c.AdjustMonths)}, Group: groupExit, Half: true, When: "adjust", Is: rises},
		{Name: "notice_days", Kind: sdk.FieldNumber, Label: "contracts.contract.notice", Hint: "contracts.contract.notice_help", Max: maxNotice, Value: []string{plain(int64(c.Notice), strconv.Itoa(c.Notice))}, Group: groupExit, Half: true},
	}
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

// piecesField offers the channels of the tasks, and those that the contract already has.
func piecesField(ctx context.Context, tx sdk.Tx, c contract) (*sdk.Field, error) {
	names, err := tx.Names(ctx, channelsKey)
	if err != nil {
		return nil, err
	}
	has := func(id string) bool {
		return slices.ContainsFunc(c.Pieces, func(p piece) bool { return p.channel == id })
	}
	options, value := []sdk.Option{}, []string{}
	for _, one := range names {
		if !one.Off || has(one.Value) {
			options = append(options, sdk.Option{Value: one.Value, Text: one.Name})
		}
	}
	for _, one := range c.Pieces {
		if !slices.ContainsFunc(options, func(o sdk.Option) bool { return o.Value == one.channel }) {
			options = append(options, sdk.Option{Value: one.channel, Text: one.name})
		}
		value = append(value, sdk.EncodeRow(one.channel, strconv.Itoa(one.count)))
	}
	if len(options) == 0 {
		return nil, nil
	}

	return &sdk.Field{
		Name: "pieces", Kind: sdk.FieldAmounts, Label: "contracts.contract.pieces", Hint: "contracts.contract.pieces_help", Options: options, Max: maxPieces, Value: value, Group: groupPieces,
		Columns: []sdk.Field{{Name: "channel", Label: "contracts.contract.channel", Hint: "contracts.contract.choose_channel"}, {Name: "count", Label: "contracts.contract.per_month"}},
	}, nil
}

// read takes a contract from what somebody sent. before is the one that it changes, or an empty one.
func readForm(fields []sdk.Field, sent sdk.Values, before contract) (contract, error) {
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
	if sent.Has("pieces") {
		c.Pieces = nil
		names := map[string]string{}
		at := slices.IndexFunc(fields, func(f sdk.Field) bool { return f.Name == "pieces" })
		if at >= 0 {
			for _, option := range fields[at].Options {
				names[option.Value] = option.Text
			}
		}
		channels, counts := sent.Amounts("pieces")
		for i, channel := range channels {
			c.Pieces = append(c.Pieces, piece{channel, names[channel], counts[i]})
		}
	}

	return c, nil
}

func save(ctx context.Context, tx sdk.Tx, target sdk.Target, sent sdk.Values) (string, error) {
	fields, err := form(ctx, tx, target) // For the names of the channels.
	if err != nil {
		return "", err
	}
	if err := lockTypes(ctx, tx, false); err != nil {
		return "", err
	}
	before := contract{State: draft}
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
		before.CompanyID = from.CompanyID
	}
	if err := takeClient(ctx, tx, sent); err != nil {
		return "", err
	}
	c, err := readForm(fields, sent, before)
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
	if err := keepServices(ctx, tx, &c.Deal, c.Currency); err != nil {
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

// keepServices puts in the catalog the lines that somebody asked to use again.
func keepServices(ctx context.Context, tx sdk.Tx, c *sdk.Deal, currency string) error {
	var list []sdk.Service
	var at []int
	for i, line := range c.Lines {
		if line.Keep {
			list = append(list, sdk.Service{Name: line.Name, Scope: line.Scope, Money: line.Money, Bill: line.Bill, Price: line.Price, Currency: currency, Percent: line.Percent, Base: line.Base})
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
		all := args(i, line.Service, line.Name, line.Includes, line.Excludes, line.Term, line.Needs, line.Money, line.Bill, line.Quantity, line.Price, line.Percent, line.Base, line.Least)
		if termID != "" {
			all, value = append(all, termID), ", $17"
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO mod_contracts.`+lines+` (tenant_id, contract_id, position, service_id, name, includes, excludes, term, needs, money, bill, quantity, price, percent, base, least`+column+`)
			VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16`+value+`)`, all...); err != nil {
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
		for _, table := range []string{"contract_lines", "installments", "contract_pieces"} {
			if _, err := tx.Exec(ctx, `DELETE FROM mod_contracts.`+table+` WHERE contract_id = $1`, c.ID); err != nil {
				return err
			}
		}
	}
	if err := insertLines(ctx, tx, c.ID, "", c.Deal); err != nil {
		return err
	}
	for i, one := range c.Pieces {
		if _, err := tx.Exec(ctx, `INSERT INTO mod_contracts.contract_pieces (tenant_id, contract_id, position, channel, name, count) VALUES ($1, $2, $3, $4, $5, $6)`, who.TenantID, c.ID, i, one.channel, one.name, one.count); err != nil {
			return err
		}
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
	if c.Kept { // The history of what was signed stays: such a contract is closed.
		return "", "", &sdk.FieldError{Field: "code", Key: "contracts.errors.signed_once"}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mod_contracts.contracts WHERE id = $1`, id); err != nil {
		return "", "", err
	}

	if err := dropClient(ctx, tx, c.ClientID); err != nil {
		return "", "", err
	}

	return c.Title, c.Code, tx.Forget(ctx, kind, id)
}
