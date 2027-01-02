// Package finance is the module of the money of the agency (EM-118): its accounts, the categories, and the entries, which
// are what came in, what went out, and what moved between two accounts.
//
// The invoices own some of the entries (EM-127), so that every sum reads only entries.
//
// Two rules are everywhere. An amount is always in the currency of its account, and nothing converts it or adds up two
// currencies. And an entry in a category of the team, such as a salary, does not exist for who lacks the permission: every
// query about entries goes through [hiding], and every read of one through [find] or [lock].
package finance

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	read      = "finance.read"
	write     = "finance.write"
	erase     = "finance.delete"
	results   = "finance.results"
	salaries  = "finance.salaries"
	configure = "finance.settings"

	accountKind = "account"
	entryKind   = "entry"

	maxTitle = 160
	// maxAmount keeps every sum far from the limits of a BIGINT.
	maxAmount = 1_000_000_000_000_00
	recent    = 100
)

//go:embed module.json
var manifest []byte

//go:embed lang/*.json
var texts embed.FS

//go:embed migrations/0001_finance.sql
var createFinance string

//go:embed migrations/0002_cards.sql
var createCards string

//go:embed migrations/0003_repeats.sql
var createRepeats string

//go:embed migrations/0004_areas.sql
var createAreas string

//go:embed migrations/0005_statements.sql
var createStatements string

//go:embed migrations/0006_invoices.sql
var createInvoicing string

//go:embed migrations/0007_received.sql
var matchReceived string

//go:embed migrations/0008_refunds.sql
var createRefunds string

//go:embed migrations/0009_how_to_pay.sql
var sayHowToPay string

//go:embed migrations/0010_bills.sql
var createBills string

//go:embed migrations/0011_paid_on_time.sql
var markPaidOnTime string

//go:embed migrations/0012_bills_alone.sql
var createBillsAlone string

//go:embed migrations/0013_suppliers.sql
var nameSuppliers string

//go:embed migrations/0014_payments.sql
var keepRests string

//go:embed migrations/0015_splits.sql
var keepSplits string

//go:embed migrations/0016_client_money.sql
var keepClientMoney string

//go:embed migrations/0017_only_theirs.sql
var chargeOnlyTheirs string

//go:embed migrations/0018_many_in_a_line.sql
var takeMany string

//go:embed migrations/0019_checks.sql
var createChecks string

//go:embed migrations/0020_explained.sql
var explainChecks string

//go:embed migrations/0021_profit_taxes.sql
var addProfitTaxes string

//go:embed migrations/0022_closings.sql
var createClosings string

//go:embed migrations/0023_awaited.sql
var addAwaited string

//go:embed migrations/0024_exchanges.sql
var addExchanges string

//go:embed migrations/0025_recurring.sql
var repeatInvoices string

//go:embed migrations/0026_ways_to_pay.sql
var waysToPay string

//go:embed migrations/0027_reminders.sql
var remindClients string

type module struct{ manifest sdk.Manifest }

var _ sdk.ChoreRunner = module{}

// New returns the module.
func New() sdk.Module {
	m := module{}
	if err := json.Unmarshal(manifest, &m.manifest); err != nil {
		panic(fmt.Errorf("finance: module.json: %w", err)) // The file is part of the program.
	}

	return m
}

func (m module) Manifest() sdk.Manifest { return m.manifest }

func (module) Migrations() []sdk.Migration {
	return []sdk.Migration{
		{ModuleID: "finance", Version: "0001", Name: "finance", UpSQL: createFinance},
		{ModuleID: "finance", Version: "0002", Name: "cards", UpSQL: createCards},
		{ModuleID: "finance", Version: "0003", Name: "repeats", UpSQL: createRepeats},
		{ModuleID: "finance", Version: "0004", Name: "areas", UpSQL: createAreas},
		{ModuleID: "finance", Version: "0005", Name: "statements", UpSQL: createStatements},
		{ModuleID: "finance", Version: "0006", Name: "invoices", UpSQL: createInvoicing},
		{ModuleID: "finance", Version: "0007", Name: "received", UpSQL: matchReceived},
		{ModuleID: "finance", Version: "0008", Name: "refunds", UpSQL: createRefunds},
		{ModuleID: "finance", Version: "0009", Name: "how_to_pay", UpSQL: sayHowToPay},
		{ModuleID: "finance", Version: "0010", Name: "bills", UpSQL: createBills},
		{ModuleID: "finance", Version: "0011", Name: "paid_on_time", UpSQL: markPaidOnTime},
		{ModuleID: "finance", Version: "0012", Name: "bills_alone", UpSQL: createBillsAlone},
		{ModuleID: "finance", Version: "0013", Name: "suppliers", UpSQL: nameSuppliers},
		{ModuleID: "finance", Version: "0014", Name: "payments", UpSQL: keepRests},
		{ModuleID: "finance", Version: "0015", Name: "splits", UpSQL: keepSplits},
		{ModuleID: "finance", Version: "0016", Name: "client_money", UpSQL: keepClientMoney},
		{ModuleID: "finance", Version: "0017", Name: "only_theirs", UpSQL: chargeOnlyTheirs},
		{ModuleID: "finance", Version: "0018", Name: "many_in_a_line", UpSQL: takeMany},
		{ModuleID: "finance", Version: "0019", Name: "checks", UpSQL: createChecks},
		{ModuleID: "finance", Version: "0020", Name: "explained", UpSQL: explainChecks},
		{ModuleID: "finance", Version: "0021", Name: "profit_taxes", UpSQL: addProfitTaxes},
		{ModuleID: "finance", Version: "0022", Name: "closings", UpSQL: createClosings},
		{ModuleID: "finance", Version: "0023", Name: "awaited", UpSQL: addAwaited},
		{ModuleID: "finance", Version: "0024", Name: "exchanges", UpSQL: addExchanges},
		{ModuleID: "finance", Version: "0025", Name: "recurring", UpSQL: repeatInvoices},
		{ModuleID: "finance", Version: "0026", Name: "ways_to_pay", UpSQL: waysToPay},
		{ModuleID: "finance", Version: "0027", Name: "reminders", UpSQL: remindClients},
	}
}

func (module) Translations() fs.FS { return texts }

func (module) OnTenantEnable(context.Context, string) error { return nil }

// sees reports whether the person may know balances. With a smaller data scope a sum would leave out what they do not see,
// and a wrong balance is worse than none.
func sees(tx sdk.Tx) bool {
	return tx.Can(results) && tx.Person().DataScope == sdk.DataScopeAll
}

func (module) Resources() []sdk.Resource {
	return keeping([]sdk.Resource{
		invoiceResource(), // Before the accounts, in the order of the tabs.
		clientMoney(),
		{
			Kind: accountKind, Path: "finance-accounts", Icon: sdk.IconMoney, Read: results, Write: configure, Under: entryKind,
			Statuses: accountStates, SetStatus: setState, ListEditor: areaEditor(),
			List: listAccounts, Show: showAccount, Form: accountForm, Save: saveAccount,
			Delete:         &sdk.Deletion{Permission: configure, Run: removeAccount},
			CurrenciesUsed: currenciesUsed, Asks: []sdk.Ask{checking(), bringing(), accepting()},
		},
		{
			Kind: entryKind, Path: "finance", Icon: sdk.IconMoney, Read: read, Write: write, OfClient: true, Refills: []string{"account", "to", "month", "like", "meant"},
			ListEditor: categoryEditor(),
			Lists:      []sdk.SideList{{Name: payables}},
			List:       list, Matching: matching, Search: search, Show: show, Form: form, Save: save,
			Delete:  &sdk.Deletion{Permission: erase, Run: removeOne},
			Actions: []sdk.Action{{Name: repeatFrom, Permission: write, Run: follow}},
			Asks:    append([]sdk.Ask{settling(), receiving()}, explaining()...), Bulk: bulk(), ExportMany: exportMany,
			Overview:  &sdk.Overview{Sees: sees, Read: overview, First: results},
			Reports:   reports(),
			Statement: statement(),
		},
	})
}
