package feature_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

// theMessage is the text of the panel that a person copies, or empty.
func (a *agencyTeam) theMessage(invoice string) string {
	a.t.Helper()
	for _, panel := range a.open(a.owner, invoice).AssertOK().Prop[[]sdk.Panel]("record.panels") {
		if panel.Kind == sdk.PanelCopy {
			return panel.Text
		}
	}

	return ""
}

func TestWhatAClientReadsOfAnInvoice(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	a.run(`UPDATE mod_finance.accounts SET how_to_pay = 'Pix: 123 <b>' WHERE tenant_id = $1`, a.tenant())
	sol, lua := a.newClient(a.owner, "Padaria Sol"), a.newClient(a.owner, "Oficina Lua")
	late := a.newInvoice(a.owner, billed(sol, itau, "Site", "1000", url.Values{"note": {"Bad payer"}}))
	a.newInvoice(a.owner, billed(sol, itau, "Blog", "200", url.Values{"fine": {"2"}}))
	a.newInvoice(a.owner, billed(lua, itau, "Logo", "300", nil))
	ahead := a.newInvoice(a.owner, billed(sol, itau, "Ads", "50", url.Values{"due_on": {monthBack(-1, 20)}}))

	// The message has what this client owes late, and nothing of the others or of the team.
	said := a.theMessage(late)
	for _, part := range []string{"Site (invoice 1)", "Blog (invoice 2)", "204.00 with the fine", "How to pay: Pix: 123 <b>"} {
		if !strings.Contains(said, part) {
			t.Errorf("the message has no %q:\n%s", part, said)
		}
	}
	for _, part := range []string{"Logo", "Ads", "Bad payer"} {
		if strings.Contains(said, part) {
			t.Errorf("the message has %q:\n%s", part, said)
		}
	}
	assertText(t, "one that is not late", a.theMessage(ahead), "")

	// The PDF is there while the invoice is, for who sees the client.
	file := a.open(a.owner, late+"/for-client").AssertOK()
	if !strings.HasPrefix(file.Body, "%PDF-") || !strings.Contains(file.Header.Get("Content-Disposition"), "invoice-1.pdf") {
		t.Errorf("got %q of %.10q", file.Header.Get("Content-Disposition"), file.Body)
	}
	bia := a.limited("bia", "assigned_accounts")
	a.allow("Team member", "core.parties.read", "finance.read")
	a.open(bia, late+"/for-client").AssertNotFound()
	a.resolve(a.owner, late, "void", url.Values{"reason": {"Twice"}}).AssertPropCount("errors", 0)
	a.open(a.owner, late+"/for-client").AssertNotFound()
}
