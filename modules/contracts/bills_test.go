package contracts

import (
	"fmt"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

func TestWhatAContractCharges(t *testing.T) {
	line := func(money, bill string, price int64) sdk.DealLine {
		return sdk.DealLine{ID: "l", Name: "x", Money: money, Bill: bill, Quantity: 1, Price: price}
	}
	share := sdk.DealLine{ID: "s", Name: "share", Money: sdk.MoneyAgency, Bill: sdk.BillShare, Percent: 1000}
	of := func(change func(*contract), lines ...sdk.DealLine) contract {
		c := contract{ID: "c", AtEnd: endsWithWarning, Deal: sdk.NewDeal()}
		c.Start, c.End, c.Lines = "2027-01-01", "2027-12-31", lines
		if change != nil {
			change(&c)
		}

		return c
	}
	for name, one := range map[string]struct {
		contract
		want string
	}{
		"monthly":                  {of(nil, line(sdk.MoneyAgency, sdk.BillMonthly, 100)), "2027-01-01 2027-01-10 100+0 s0, 2027-02-01 2027-02-10 100+0 s0"},
		"with an ad budget":        {of(nil, line(sdk.MoneyAgency, sdk.BillMonthly, 100), line(sdk.MoneyOthers, sdk.BillMonthly, 40)), "2027-01-01 2027-01-10 100+40 s0, 2027-02-01 2027-02-10 100+40 s0"},
		"only a commission":        {of(nil, share), "2027-01-01 2027-01-10 0+0 s1, 2027-02-01 2027-02-10 0+0 s1"},
		"every quarter":            {of(func(c *contract) { c.Every = 3 }, line(sdk.MoneyAgency, sdk.BillMonthly, 100)), "2027-01-01 2027-01-10 300+0 s0"},
		"once in two parts":        {of(func(c *contract) { c.Split = 2 }, line(sdk.MoneyAgency, sdk.BillOnce, 101), line(sdk.MoneyOthers, sdk.BillOnce, 10)), "once::1 2027-01-01 51+5 s0, once::2 2027-02-01 50+5 s0"},
		"only money of the client": {of(nil, line(sdk.MoneyOthers, sdk.BillOnce, 10)), "once::1 2027-01-01 0+10 s0"},
		"a change inside": {of(func(c *contract) {
			later := sdk.Deal{Lines: []sdk.DealLine{line(sdk.MoneyAgency, sdk.BillMonthly, 200), line(sdk.MoneyAgency, sdk.BillOnce, 30)}, Day: 10, Start: "2027-02-01", Split: 1}
			c.Later, c.Terms = []sdk.Deal{later}, []term{{ID: "t", Deal: later}}
		}, line(sdk.MoneyAgency, sdk.BillMonthly, 100)), "2027-01-01 2027-01-10 100+0 s0, 2027-02-01 2027-02-10 200+0 s0, once:t:1 2027-02-01 30+0 s0"},
		"over, and it goes on": {of(func(c *contract) { c.End, c.AtEnd = "2027-01-15", endsOpen }, line(sdk.MoneyAgency, sdk.BillMonthly, 100)), "2027-01-01 2027-01-10 100+0 s0, 2027-02-01 2027-02-10 100+0 s0"},
		"closed on a day":      {of(func(c *contract) { c.End, c.AtEnd, c.ClosedWhy = "2027-01-15", endsOpen, "agreed" }, line(sdk.MoneyAgency, sdk.BillMonthly, 310)), "2027-01-01 2027-01-10 150+0 s0"},
	} {
		got := []string{}
		for _, b := range one.bills("2027-02-28") {
			if b.Due > "2027-02-28" {
				continue // A contract with a last day has all of its charges.
			}
			got = append(got, fmt.Sprintf("%s %s %d+%d s%d", strings.TrimPrefix(b.Key, "c:"), b.Due, b.Charge.Amount, b.Theirs, len(b.Shares)))
		}
		if said := strings.Join(got, ", "); said != one.want {
			t.Errorf("%s: got %q, want %q", name, said, one.want)
		}
	}
}
