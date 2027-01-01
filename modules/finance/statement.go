package finance

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// undoDays is for how long a statement may go back.
	undoDays = 7
	// nearDays is how far the day that somebody typed may be from that of the bank, and dueNear the due date of what waits.
	nearDays = 4
	dueNear  = 10
	// duePast and dueAhead are how far a due date may be for the person to choose it.
	duePast  = 90
	dueAhead = 30
	// maxChoices is how many entries a line offers.
	maxChoices = 20
	// taught is how many of the last answers have to agree before the same text suggests one.
	taught = 5

	// The answers: an entry that is paid, one that waits, a category for a new one, and an account for a transfer.
	isPaid     = "paid:"
	isOpen     = "open:"
	isCategory = "category:"
	isTransfer = "account:"
	// What a client paid: see matches.go.
	isReceipt = "receipt:"
)

// statement compares the entries with what a bank says (EM-125). The file shows how much each person of the team receives, so
// it is only for who sees salaries. A line never changes an entry that exists, except for paying one that waits.
func statement() *sdk.BankStatement {
	return &sdk.BankStatement{
		Sees: func(tx sdk.Tx) bool { return sees(tx) && tx.Can(salaries) && tx.Can(write) },
		Accounts: func(ctx context.Context, tx sdk.Tx) ([]sdk.Option, error) {
			accounts, err := accountsOf(ctx, tx)
			options := []sdk.Option{}
			for _, a := range accounts {
				if a.takesStatements() {
					options = append(options, sdk.Option{Value: a.ID, Text: a.Name, Detail: a.Currency})
				}
			}

			return options, err
		},
		Read: func(ctx context.Context, tx sdk.Tx, file sdk.StatementFile) (*sdk.StatementReading, error) {
			c, err := compare(ctx, tx, file)
			if err != nil {
				return nil, err
			}

			return c.reading(ctx)
		},
		Pool: func(ctx context.Context, tx sdk.Tx, file sdk.StatementFile) (*sdk.StatementPool, error) {
			c, err := compare(ctx, tx, file)
			if err != nil {
				return nil, err
			}

			return c.pool(ctx, file.Lines[0])
		},
		Save: saveStatement, Past: pastStatements, Undo: undoStatement,
	}
}

func (a account) takesStatements() bool { return a.State == stateActive && !a.isCard() }

// kept is a line that came before.
type kept struct {
	ID, Day     string
	Amount      int64
	Alike, Bank string
	How         string
	used        bool
}

// lesson is what somebody answered for a text before.
type lesson struct{ alike, answer, client, area string }

// comparison is a file beside what the module knows.
type comparison struct {
	tx         sdk.Tx
	file       sdk.StatementFile
	account    account
	accounts   accountSet
	categories categorySet
	today      string
	first      string // The first and the last day of the file.
	last       string
	entries    []entry // That a line may be.
	receipts   []receipt
	debts      []*debt
	shared     map[string][]sdk.Option
	lessons    map[string]lesson
	lines      []compared
	// For a line that is many records: see many.go.
	loose   []entry
	paid    map[string]*debt // By invoice, those of receipts.
	clients map[string]sdk.Client
}

type compared struct {
	sdk.StatementMatch
	amount int64
	kept   string // The ID of the line that came before.
}

// compare reads a file. Left are the IDs of its lines, when all of them are some that came before and were left out.
func compare(ctx context.Context, tx sdk.Tx, file sdk.StatementFile, left ...string) (*comparison, error) {
	c := &comparison{tx: tx, file: file, shared: map[string][]sdk.Option{}, lessons: map[string]lesson{}}
	var err error
	if c.accounts, err = accountsOf(ctx, tx); err != nil {
		return nil, err
	}
	if c.account = c.accounts.find(file.Account); !c.account.takesStatements() {
		return nil, sdk.ErrNotFound
	}
	if file.Currency != "" && file.Currency != c.account.Currency {
		return nil, &sdk.FieldError{Field: "account", Key: "finance.errors.statement_currency", Values: map[string]any{"file": file.Currency, "account": c.account.Currency}}
	}
	if c.categories, err = categoriesOf(ctx, tx); err != nil {
		return nil, err
	}
	if c.today, err = tx.Today(ctx); err != nil {
		return nil, err
	}
	c.first, c.last = file.Lines[0].Day, file.Lines[0].Day
	c.lines = make([]compared, len(file.Lines))
	for i, line := range file.Lines {
		c.first, c.last = min(c.first, line.Day), max(c.last, line.Day)
		c.lines[i] = compared{amount: line.Amount, StatementMatch: sdk.StatementMatch{State: sdk.StatementNew, Alike: alike(line)}}
	}

	recall := c.recall
	if len(left) > 0 {
		recall = func(context.Context) error {
			for i, id := range left {
				c.lines[i].kept, c.lines[i].State, c.lines[i].Answer = id, sdk.StatementLeft, sdk.StatementSkip
			}

			return nil
		}
	}
	for _, step := range []func(context.Context) error{recall, c.find, c.findReceipts, c.findDebts, c.learn, c.match} {
		if err := step(ctx); err != nil {
			return nil, err
		}
	}

	return c, nil
}

// alike is a text without what changes each time, such as the number of an invoice. Its sign is a part of it: what a client
// pays and what goes back to them have different answers.
func alike(line sdk.StatementLine) string {
	words := strings.FieldsFunc(strings.ToLower(line.Text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsMark(r) })
	if len(words) == 0 {
		return ""
	}
	if line.Amount < 0 {
		return "-" + strings.Join(words, " ")
	}

	return "+" + strings.Join(words, " ")
}

// recall finds the lines that came with another file. The ID of the bank tells first, when it has the same day and amount,
// because some banks use one twice and others change it. Then the text, and at last how many there are: a file has every line
// of its days, so what came before for the same day and amount is one of those.
func (c *comparison) recall(ctx context.Context) error {
	rows, err := c.tx.Query(ctx, `
		SELECT id::text, day::text, amount, alike, bank_id, how FROM mod_finance.statement_lines
		WHERE tenant_id = core.rls_tenant_id() AND (whole_id IS NULL OR whole_id = id) AND account_id = $1 AND day BETWEEN $2::date AND $3::date ORDER BY day, id`, c.account.ID, c.first, c.last)
	before, err := sdk.Collect(rows, err, func(row sdk.Scanner, k *kept) error {
		return row.Scan(&k.ID, &k.Day, &k.Amount, &k.Alike, &k.Bank, &k.How)
	})
	if err != nil {
		return err
	}
	by := map[spot][]*kept{}
	for i := range before {
		at := spot{amount: before[i].Amount, day: before[i].Day}
		by[at] = append(by[at], &before[i])
	}
	for _, same := range []func(kept, sdk.StatementLine) bool{
		func(k kept, line sdk.StatementLine) bool { return line.ID != "" && k.Bank == line.ID },
		func(k kept, line sdk.StatementLine) bool { return k.Alike == alike(line) },
		func(kept, sdk.StatementLine) bool { return true },
	} {
		for i, line := range c.file.Lines {
			if c.lines[i].kept != "" {
				continue
			}
			for _, k := range by[spot{amount: line.Amount, day: line.Day}] {
				if k.used || !same(*k, line) {
					continue
				}
				k.used, c.lines[i].kept, c.lines[i].State = true, k.ID, sdk.StatementKnown
				if k.How == "left" {
					c.lines[i].State, c.lines[i].Answer = sdk.StatementLeft, sdk.StatementSkip
				}

				break
			}
		}
	}
	for i, line := range c.file.Lines {
		if c.lines[i].State == sdk.StatementKnown {
			continue
		}
		if line.Day < c.account.OpenedOn {
			c.lines[i].State, c.lines[i].Why = sdk.StatementOut, &sdk.Notice{Key: "finance.statement.before_opening"}
		} else if line.Day > c.today {
			c.lines[i].State, c.lines[i].Why = sdk.StatementOut, &sdk.Notice{Key: "finance.statement.in_future"}
		}
	}

	return nil
}

// find reads the entries that a line may be: what this account paid and no statement has yet, and what still waits.
func (c *comparison) find(ctx context.Context) error {
	amounts := []int64{}
	for _, line := range c.file.Lines {
		amounts = append(amounts, max(line.Amount, -line.Amount))
	}
	slices.Sort(amounts)
	where := hiding(c.tx, c.categories)
	where.And(`e.receipt_id IS NULL AND e.swap_id IS NULL AND e.paid_on BETWEEN ?::date AND ?::date AND (e.account_id = ?::uuid AND e.amount = ANY(?::bigint[]) OR e.to_account_id = ?::uuid AND e.to_amount = ANY(?::bigint[]))
			AND NOT EXISTS (SELECT 1 FROM mod_finance.statement_lines l WHERE l.tenant_id = e.tenant_id AND l.entry_id = e.id AND l.account_id = ?::uuid)
		OR e.paid_on IS NULL AND e.invoice_id IS NULL AND e.currency = ? AND e.amount = ANY(?::bigint[]) AND e.due_on BETWEEN ?::date AND ?::date`,
		sdk.AddDays(c.first, -nearDays), sdk.AddDays(c.last, nearDays), c.account.ID, slices.Compact(amounts), c.account.ID, slices.Compact(amounts), c.account.ID,
		c.account.Currency, slices.Compact(amounts), sdk.AddDays(c.first, -duePast), sdk.AddDays(c.last, dueAhead))
	rows, err := c.tx.Query(ctx, selectEntries+where.String()+` ORDER BY e.day, e.id LIMIT 10000`, where.Args...)
	c.entries, err = sdk.Collect(rows, err, scan)

	return err
}

// learn reads what somebody answered for the same texts. The entry says it, so that a correction there teaches too.
func (c *comparison) learn(ctx context.Context) error {
	texts := []string{}
	for _, line := range c.lines {
		if line.Alike != "" && line.State == sdk.StatementNew {
			texts = append(texts, line.Alike)
		}
	}
	slices.Sort(texts)
	rows, err := c.tx.Query(ctx, `
		SELECT alike, answer, client, area FROM (
			SELECT l.alike, ROW_NUMBER() OVER (PARTITION BY l.alike ORDER BY l.day DESC, l.id DESC) AS turn,
				CASE WHEN r.id IS NOT NULL OR l.whole_id IS NOT NULL THEN '' WHEN e.id IS NULL THEN 'skip' WHEN e.kind <> 'move' THEN 'category:' || e.category_id
					WHEN e.bill_on IS NOT NULL THEN '' WHEN e.account_id = l.account_id THEN 'account:' || e.to_account_id ELSE 'account:' || e.account_id END AS answer,
				COALESCE(e.client_id::text, i.client_id::text, '') AS client, COALESCE(e.area_id::text, '') AS area
			FROM mod_finance.statement_lines l LEFT JOIN mod_finance.entries e ON e.tenant_id = l.tenant_id AND e.id = l.entry_id
			LEFT JOIN mod_finance.receipts r ON r.tenant_id = l.tenant_id AND r.id = l.receipt_id LEFT JOIN mod_finance.invoices i ON i.tenant_id = r.tenant_id AND i.id = r.invoice_id
			WHERE l.tenant_id = core.rls_tenant_id() AND l.alike = ANY($1::text[]) AND (l.whole_id IS NULL OR l.how <> 'made')
		) answered WHERE turn <= $2 ORDER BY alike, turn`, slices.Compact(texts), taught)
	lessons, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *lesson) error {
		return row.Scan(&one.alike, &one.answer, &one.client, &one.area)
	})
	for _, one := range lessons {
		before, known := c.lessons[one.alike]
		if !known {
			c.lessons[one.alike] = one

			continue
		}
		if before.answer != one.answer { // Nobody knows which one is right now.
			before.answer = ""
		}
		if before.client != one.client {
			before.client = ""
		}
		if before.area != one.area {
			before.area = ""
		}
		c.lessons[one.alike] = before
	}

	return err
}

// moves is how an entry changes the account, or 0 when it does not.
func (c *comparison) moves(e entry) int64 {
	switch {
	case e.Kind == kindIn:
		return e.Amount
	case e.Kind == kindMove && e.ToAccountID == c.account.ID:
		return e.ToAmount
	}

	return -e.Amount
}

// spot is where an entry may be found: by what it moves, and by the day of the money or, while it waits, of the due date.
type spot struct {
	amount int64
	day    string
	paid   bool
}

// match suggests an answer for each line, from the surest one. An entry is the answer of one line only.
func (c *comparison) match(ctx context.Context) error {
	at := map[spot][]entry{}
	for _, e := range c.entries {
		one := spot{c.moves(e), e.Paid, true}
		if e.Paid == "" {
			one.day, one.paid = e.Due, false
		}
		at[one] = append(at[one], e)
	}
	used := map[string]bool{}
	// take looks for an entry some days before or after each line that has none.
	take := func(paid bool, days int, fits func(entry, sdk.StatementLine) bool, suggest func(*compared, entry)) {
		for i, line := range c.file.Lines {
			if c.lines[i].State != sdk.StatementNew || c.lines[i].Answer != "" {
				continue
			}
			for _, e := range slices.Concat(at[spot{line.Amount, sdk.AddDays(line.Day, -days), paid}], at[spot{line.Amount, sdk.AddDays(line.Day, days), paid}]) {
				if !used[e.ID] && (fits == nil || fits(e, line)) {
					used[e.ID] = true
					suggest(&c.lines[i], e)

					break
				}
			}
		}
	}
	there := func(line *compared, e entry) { line.State, line.Answer = sdk.StatementThere, isPaid+e.ID }
	take(true, 0, func(e entry, line sdk.StatementLine) bool { return strings.EqualFold(e.Title, line.Text) }, there)
	take(true, 0, nil, there)
	if err := c.matchReceipts(ctx); err != nil {
		return err
	}
	for days := 1; days <= nearDays; days++ {
		take(true, days, nil, func(line *compared, e entry) {
			line.Answer, line.Why = isPaid+e.ID, &sdk.Notice{Key: "finance.statement.why_near", Values: map[string]any{"days": days}}
		})
	}
	for days := 0; days <= dueNear; days++ {
		take(false, days, nil, func(line *compared, e entry) {
			line.Answer, line.Why = isOpen+e.ID, &sdk.Notice{Key: "finance.statement.why_open"}
		})
	}
	if err := c.matchDebts(); err != nil {
		return err
	}
	if err := c.matchMany(ctx); err != nil {
		return err
	}
	c.matchHalves()
	for i, line := range c.file.Lines {
		one := &c.lines[i]
		if one.State == sdk.StatementKnown || one.State == sdk.StatementOut {
			continue
		}
		if err := c.choices(one, line, at); err != nil {
			return err
		}
		if known := c.lessons[one.Alike]; one.State == sdk.StatementNew && one.Answer == "" && one.Why == nil && known.answer != "" && c.offers(line.Amount, known.answer) {
			one.Answer, one.Why = known.answer, &sdk.Notice{Key: "finance.statement.why_before"}
		}
	}

	return nil
}

// choices are the entries with the amount of a line, the nearest ones first.
func (c *comparison) choices(one *compared, line sdk.StatementLine, at map[spot][]entry) error {
	for days := 0; days <= duePast; days++ {
		near := []entry{}
		for _, day := range slices.Compact([]string{sdk.AddDays(line.Day, -days), sdk.AddDays(line.Day, days)}) {
			if days <= nearDays {
				near = append(near, at[spot{line.Amount, day, true}]...)
			}
			if day <= line.Day || days <= dueAhead {
				near = append(near, at[spot{line.Amount, day, false}]...)
			}
		}
		for _, e := range near {
			value, group := isOpen+e.ID, "finance.statement.open"
			if e.Paid != "" {
				value, group = isPaid+e.ID, "finance.statement.recorded"
			}
			// The answer that the system suggests is always among the choices.
			if len(one.Options) >= maxChoices && value != one.Answer {
				continue
			}
			if e.Paid != "" {
				one.Counted = append(one.Counted, value)
			}
			day, err := c.tx.Date(e.day())
			if err != nil {
				return err
			}
			one.Options = append(one.Options, sdk.Option{Value: value, Text: e.Title + ", " + day, Group: group})
		}
	}

	return nil
}

// options are the choices of every line, for money that came in or that went out.
func (c *comparison) options(amount int64) []sdk.Option {
	kind, group := kindIn, "finance.statement.from_account"
	if amount < 0 {
		kind, group = kindOut, "finance.statement.to_account"
	}
	if c.shared[kind] != nil {
		return c.shared[kind]
	}
	options := c.categories.options(c.tx, kind, "")
	for i := range options {
		options[i].Value = isCategory + options[i].Value
	}
	for _, a := range c.accounts {
		if a.takesStatements() && a.ID != c.account.ID && a.Currency == c.account.Currency {
			options = append(options, sdk.Option{Value: isTransfer + a.ID, Text: a.Name, Group: group})
		}
	}
	c.shared[kind] = options

	return options
}

func (c *comparison) offers(amount int64, answer string) bool {
	return answer == sdk.StatementSkip || slices.ContainsFunc(c.options(amount), func(option sdk.Option) bool { return option.Value == answer })
}

func (c *comparison) reading(ctx context.Context) (*sdk.StatementReading, error) {
	r := &sdk.StatementReading{In: c.options(1), Out: c.options(-1), Notes: []sdk.Note{}, Until: c.last, Currency: c.account.Currency}
	if c.file.BalanceOn != "" {
		r.Until = c.file.BalanceOn
	}
	for _, line := range c.lines {
		r.Lines = append(r.Lines, line.StatementMatch)
	}
	var err error
	if r.Balance, err = balanceOn(ctx, c.tx, c.account.ID, r.Until); err != nil {
		return nil, err
	}

	// Another account of the same bank would bring entries that are not of this one.
	if c.file.Source != "" {
		var source string
		if err := c.tx.QueryRow(ctx, `
			SELECT COALESCE((SELECT source FROM mod_finance.statements WHERE tenant_id = core.rls_tenant_id() AND account_id = $1 AND undone_at IS NULL AND source <> '' ORDER BY created_at DESC LIMIT 1), '')`,
			c.account.ID).Scan(&source); err != nil {
			return nil, err
		}
		if source != "" && source != c.file.Source {
			r.Notes = append(r.Notes, sdk.Note{Tone: sdk.ToneWarning, Notice: sdk.Notice{Key: "finance.statement.other_account", Values: map[string]any{"file": c.file.Source, "before": source}}})
		}
	}

	// The bank may charge a bill with another amount. As an expense, it would count twice.
	rows, err := c.tx.Query(ctx, selectEntries+` AND e.account_id = $1 AND e.bill_on IS NOT NULL AND e.paid_on IS NULL AND e.due_on BETWEEN $2::date AND $3::date ORDER BY e.due_on, e.id`,
		c.account.ID, sdk.AddDays(c.first, -dueNear), sdk.AddDays(c.last, dueNear))
	bills, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	for _, bill := range bills {
		if !slices.ContainsFunc(c.lines, func(line compared) bool { return line.Answer == isOpen+bill.ID }) {
			r.Notes = append(r.Notes, sdk.Note{Notice: sdk.Notice{Key: "finance.statement.bill", Values: map[string]any{"bill": bill.Title, "amount": c.tx.Amount(bill.Amount, bill.Currency)}}})
		}
	}

	return r, nil
}

func saveStatement(ctx context.Context, tx sdk.Tx, id string, file sdk.StatementFile, answers map[int]string) ([]sdk.Notice, error) {
	if err := lockCategories(ctx, tx, false); err != nil {
		return nil, err
	}
	if err := lockStatements(ctx, tx, file.Account); err != nil {
		return nil, err
	}
	c, err := compare(ctx, tx, file)
	if err != nil {
		return nil, err
	}
	created, err := tx.Exec(ctx, `
		INSERT INTO mod_finance.statements (id, tenant_id, account_id, file_name, source, created_by) VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT DO NOTHING`,
		id, tx.Person().TenantID, c.account.ID, file.Name, file.Source, tx.Person().UserID)
	if err != nil {
		return nil, err
	}
	if created == 0 { // The answer was lost on its way, and the person sent it again.
		return saidOf(ctx, tx, id)
	}
	used := map[string]string{}
	// What a client paid in many times enters from the first day to the last one.
	order := slices.SortedStableFunc(maps.Keys(answers), func(a, b int) int {
		if min(a, b) < 0 || max(a, b) >= len(c.lines) {
			return cmp.Compare(a, b)
		}

		return cmp.Or(cmp.Compare(file.Lines[a].Day, file.Lines[b].Day), cmp.Compare(a, b))
	})
	for _, at := range order {
		if at < 0 || at >= len(c.lines) {
			return nil, sdk.ErrNotFound
		}
		line, answer := c.lines[at], answers[at]
		// Somebody brought it in the meantime, or it stays as it was.
		if line.State == sdk.StatementKnown || line.State == sdk.StatementOut || line.State == sdk.StatementLeft && answer == sdk.StatementSkip {
			continue
		}
		refuse := func(key string) error {
			return &sdk.RowError{Row: at, FieldError: sdk.FieldError{Field: "answer", Key: key}}
		}
		if !strings.HasPrefix(answer, sdk.StatementMany) && !c.offers(line.amount, answer) && !slices.ContainsFunc(line.Options, func(option sdk.Option) bool { return option.Value == answer }) {
			return nil, refuse("finance.errors.statement_changed")
		}
		several, many := sdk.ReadSeveral(answer)
		named := several.Parts
		if !many && answer != sdk.StatementSkip && !strings.HasPrefix(answer, isCategory) && !strings.HasPrefix(answer, isTransfer) {
			named = []string{answer}
		}
		again := false
		for _, one := range named {
			kind, of := recordIn(one)
			// Somebody may pay an invoice in many times.
			if again = used[of] == isOwing && kind == isOwing; used[of] != "" && !again {
				return nil, refuse("finance.errors.statement_twice")
			}
			used[of] = kind
		}
		if many {
			err = c.takeMany(ctx, id, at, several)
		} else {
			err = c.take(ctx, id, at, answer, again)
		}
		if errors.Is(err, sdk.ErrNotFound) || errors.Is(err, errPaidNow) {
			return nil, refuse("finance.errors.statement_changed")
		} else if err != nil {
			return nil, err
		}
	}
	if err := c.checkStatement(ctx, id); err != nil {
		return nil, err
	}

	return saidOf(ctx, tx, id)
}

// lockStatements holds the statements of an account until the transaction ends.
func lockStatements(ctx context.Context, tx sdk.Tx, account string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('mod_finance.statement:' || $1::text, 0))`, account)

	return err
}

var errPaidNow = errors.New("finance: somebody paid this entry in the meantime")

// recordIn is the kind of an answer and the ID of the record that it names.
func recordIn(answer string) (kind, id string) {
	kind, id, _ = strings.Cut(answer, ":")
	id, _, _ = strings.Cut(id, "@")

	return kind + ":", id
}

// bond is what a line is: an entry or the payment of an invoice, or nothing when it was left out.
// Rest is what a payment left to pay of the entry.
type bond struct{ how, entry, was, receipt, rest string }

// take does what somebody answered for a line, and keeps the line. Again says that an earlier line paid a part of the same invoice.
func (c *comparison) take(ctx context.Context, statement string, at int, answer string, again bool) error {
	sent := c.file.Lines[at]
	how, is, was, receipt := "left", "", "", ""
	kind, value, _ := strings.Cut(answer, ":")
	switch kind + ":" {
	case isPaid:
		how, is = "linked", value
	case isReceipt:
		how, receipt = "linked", value
	case isExact, isEarly, isFee, isTax, isOwing, isForgiven:
		var err error
		if receipt, err = c.receive(ctx, sent, kind+":", value, again); err != nil {
			return err
		}
		how = "paid"
	case isOpen:
		before, err := lock(ctx, c.tx, value)
		if err != nil {
			return err
		}
		if before.Paid != "" || c.moves(before) != sent.Amount {
			return errPaidNow
		}
		e := before
		e.Paid, e.AccountID = sent.Day, c.account.ID
		if err := e.update(ctx, c.tx, before); err != nil {
			return err
		}
		how, is, was = "paid", e.ID, before.AccountID
	case isCategory, isTransfer:
		e, err := c.entryOf(at, kind+":", value)
		if err != nil {
			return err
		}
		if err := e.elsewhere(ctx, c.tx); err != nil {
			return err
		}
		if err := e.insert(ctx, c.tx); err != nil {
			return err
		}
		how, is = "made", e.ID
	}

	return c.keep(ctx, statement, at, []bond{{how: how, entry: is, was: was, receipt: receipt}}, false)
}

// keep writes what a line is. Many of them, or one that has less or more than the line, lead to each other in a ring.
func (c *comparison) keep(ctx context.Context, statement string, at int, all []bond, ring bool) error {
	sent, line := c.file.Lines[at], c.lines[at]
	if line.kept != "" {
		if _, err := c.tx.Exec(ctx, `DELETE FROM mod_finance.statement_lines WHERE id = $1`, line.kept); err != nil {
			return err
		}
	}
	ids := make([]string, len(all))
	for i := range ids {
		ids[i] = sdk.NewID()
	}
	for i, one := range all {
		whole, next := "", ""
		if ring {
			whole, next = ids[0], ids[(i+1)%len(ids)]
		}
		if _, err := c.tx.Exec(ctx, `
			INSERT INTO mod_finance.statement_lines (id, tenant_id, statement_id, account_id, day, amount, text, alike, bank_id, how, entry_id, was_account_id, receipt_id, whole_id, next_id, rest_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULLIF($11, '')::uuid, NULLIF($12, '')::uuid, NULLIF($13, '')::uuid, NULLIF($14, '')::uuid, NULLIF($15, '')::uuid, NULLIF($16, '')::uuid)`,
			ids[i], c.tx.Person().TenantID, statement, c.account.ID, sent.Day, sent.Amount, sent.Text, line.Alike, sent.ID, one.how, one.entry, one.was, one.receipt, whole, next, one.rest); err != nil {
			return err
		}
	}

	return nil
}

// entryOf is a new entry with what the bank says. Its month is that of the money, which the person may change later.
func (c *comparison) entryOf(at int, kind, value string) (entry, error) {
	line := c.file.Lines[at]
	e := entry{
		ID: sdk.NewID(), Kind: kindIn, Title: line.Text, AccountID: c.account.ID, Currency: c.account.Currency, Amount: max(line.Amount, -line.Amount),
		Belongs: monthOf(line.Day), Paid: line.Day, Brought: true,
	}
	if line.Amount < 0 {
		e.Kind = kindOut
	}
	if runes := []rune(e.Title); len(runes) > maxTitle {
		e.Title = strings.TrimSpace(string(runes[:maxTitle]))
	}
	if kind == isTransfer {
		e.Kind, e.ToAccountID, e.ToCurrency, e.ToAmount = kindMove, value, e.Currency, e.Amount
		if line.Amount > 0 {
			e.AccountID, e.ToAccountID = value, c.account.ID
		}
	} else {
		e.CategoryID = value
		if known := c.lessons[c.lines[at].Alike]; known.answer == isCategory+value { // The same person pays or receives again.
			e.ClientID = known.client
			if e.Kind == kindOut {
				e.AreaID = known.area
			}
		}
	}
	if e.Title == "" {
		var err error
		if e.Title, err = c.tx.Text("finance.statement.no_text", nil); err != nil {
			return e, err
		}
	}

	return e, nil
}

// saidOf is what a statement did, one sentence for each kind of answer.
func saidOf(ctx context.Context, tx sdk.Tx, id string) ([]sdk.Notice, error) {
	type count struct {
		how   string
		lines int
	}
	rows, err := tx.Query(ctx, `SELECT how, COUNT(*) FROM mod_finance.statement_lines WHERE statement_id = $1 GROUP BY how`, id)
	counts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error { return row.Scan(&c.how, &c.lines) })
	said := []sdk.Notice{}
	for _, how := range []string{"made", "paid", "linked", "left"} {
		for _, one := range counts {
			if one.how == how {
				said = append(said, sdk.Notice{Key: "finance.statement.said_" + how, Values: map[string]any{"count": one.lines}})
			}
		}
	}

	if err != nil {
		return nil, err
	}
	checked, err := saidOfCheck(ctx, tx, id)

	return append(said, checked...), err
}

// statementFacts are the words of the bank for an entry, when they are not its title. Who may not see statements reads none.
func statementFacts(ctx context.Context, tx sdk.Tx, e entry) ([]sdk.Fact, error) {
	rows, err := tx.Query(ctx, `SELECT text FROM mod_finance.statement_lines WHERE tenant_id = core.rls_tenant_id() AND (entry_id = $1 OR receipt_id = NULLIF($3, '')::uuid) AND text NOT IN ('', $2) ORDER BY id`, e.ID, e.Title, e.ReceiptID)
	texts, err := sdk.Collect(rows, err, func(row sdk.Scanner, text *string) error { return row.Scan(text) })
	facts := []sdk.Fact{}
	if tx.Can(salaries) {
		for _, text := range texts {
			facts = append(facts, sdk.Fact{Label: "finance.entry.in_statement", Cell: sdk.TextCell(text)})
		}
	}

	return facts, err
}

func pastStatements(ctx context.Context, tx sdk.Tx) ([]sdk.PastStatement, error) {
	rows, err := tx.Query(ctx, `
		SELECT s.id::text, s.file_name, a.name, to_char(s.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), s.undone_at IS NOT NULL,
			(SELECT COUNT(*) FROM mod_finance.statement_lines l WHERE l.tenant_id = s.tenant_id AND l.statement_id = s.id AND (l.whole_id IS NULL OR l.whole_id = l.id))
		FROM mod_finance.statements s JOIN mod_finance.accounts a ON a.tenant_id = s.tenant_id AND a.id = s.account_id
		WHERE s.tenant_id = core.rls_tenant_id() AND s.created_at >= NOW() - make_interval(days => $1) ORDER BY s.created_at DESC LIMIT 20`, undoDays)

	return sdk.Collect(rows, err, func(row sdk.Scanner, one *sdk.PastStatement) error {
		return row.Scan(&one.ID, &one.File, &one.Account, &one.At, &one.Undone, &one.Lines)
	})
}

// undoStatement deletes the entries that a statement created and opens again those that it paid. What somebody changed since
// stays, with its line.
func undoStatement(ctx context.Context, tx sdk.Tx, id string) ([]sdk.Left, error) {
	var account string
	if err := tx.QueryRow(ctx, `SELECT account_id::text FROM mod_finance.statements WHERE id = $1`, id).Scan(&account); err != nil {
		return nil, err
	}
	if err := lockStatements(ctx, tx, account); err != nil {
		return nil, err
	}
	done, err := tx.Exec(ctx, `UPDATE mod_finance.statements SET undone_at = NOW() WHERE id = $1 AND undone_at IS NULL AND created_at >= NOW() - make_interval(days => $2)`, id, undoDays)
	if err != nil {
		return nil, err
	}
	if done == 0 {
		return nil, sdk.ErrNotFound
	}
	type back struct {
		entry, how, was, title, whole, rest string
		same                                bool
	}
	rows, err := tx.Query(ctx, `
		SELECT e.id::text, l.how, COALESCE(l.was_account_id::text, ''), e.title, COALESCE(l.whole_id::text, ''), COALESCE(l.rest_id::text, ''), e.updated_at = s.created_at AND (l.how = 'paid' OR e.series_id IS NULL)
				AND NOT EXISTS (SELECT 1 FROM mod_finance.statement_lines o WHERE o.tenant_id = e.tenant_id AND o.entry_id = e.id AND o.statement_id <> s.id)
				AND NOT EXISTS (SELECT 1 FROM mod_finance.entries r WHERE r.tenant_id = l.tenant_id AND r.id = l.rest_id AND r.updated_at <> s.created_at)
		FROM mod_finance.statement_lines l JOIN mod_finance.statements s ON s.tenant_id = l.tenant_id AND s.id = l.statement_id
		JOIN mod_finance.entries e ON e.tenant_id = l.tenant_id AND e.id = l.entry_id
		WHERE l.statement_id = $1 AND l.how IN ('made', 'paid') ORDER BY e.day, e.id FOR UPDATE OF e`, id)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, b *back) error {
		return row.Scan(&b.entry, &b.how, &b.was, &b.title, &b.whole, &b.rest, &b.same)
	})
	if err != nil {
		return nil, err
	}
	left, stay, made := []sdk.Left{}, []string{}, []string{}
	wholes := []string{} // That stay. What one movement paid stays together.
	for _, one := range all {
		if !one.same && one.whole != "" {
			wholes = append(wholes, one.whole)
		}
	}
	for _, one := range all {
		if !one.same || slices.Contains(wholes, one.whole) {
			left, stay = append(left, sdk.Left{ID: one.entry, Title: one.title, Why: sdk.ErrChangedSince}), append(stay, one.entry)

			continue
		}
		if one.how == "made" {
			made = append(made, one.entry)

			continue
		}
		before, err := lock(ctx, tx, one.entry)
		if err != nil {
			return nil, err
		}
		e := before
		e.Paid, e.AccountID = "", one.was
		if err := e.joinRest(ctx, tx, one.rest); err != nil {
			return nil, err
		}
		if err := e.update(ctx, tx, before); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mod_finance.checks WHERE statement_id = $1`, id); err != nil {
		return nil, err
	}
	if err := takeBackReceipts(ctx, tx, id, wholes); err != nil {
		return nil, err
	}
	if len(made) > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM mod_finance.entries WHERE id = ANY($1::uuid[])`, made); err != nil {
			return nil, err
		}
		if err := tx.Forget(ctx, entryKind, made...); err != nil {
			return nil, err
		}
	}
	_, err = tx.Exec(ctx, `DELETE FROM mod_finance.statement_lines WHERE statement_id = $1 AND (entry_id IS NULL OR NOT entry_id = ANY($2::uuid[])) AND (whole_id IS NULL OR NOT whole_id = ANY($3::uuid[]))`, id, stay, wholes)

	return left, err
}
