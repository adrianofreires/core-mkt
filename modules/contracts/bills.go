package contracts

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"github.com/adrianofreires/core-mkt/sdk"
)

// What the signed contracts charge in a period, for the module that makes the invoices (EM-131).

func bills() *sdk.Bills {
	return &sdk.Bills{Sees: sees, Due: dueBills, Running: running, Ending: ending}
}

// running says until when the contracts of each client go, for who may depend on them.
func running(ctx context.Context, tx sdk.Tx) (map[string]string, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, selectContracts+` AND `+isSigned+` AND c.starts_on <= $1::date`, today)
	found, err := sdk.Collect(rows, err, scan)
	until := map[string]string{}
	for _, c := range found {
		payer, goes := cmp.Or(c.PayerID, c.ClientID), c.End == "" || c.ClosedWhy == "" && c.goesOn()
		last, known := until[payer]
		switch {
		case goes:
			until[payer] = ""
		case c.End >= today && (!known || last != "" && last < c.End):
			until[payer] = c.End
		}
	}

	return until, err
}

// ending are those that nobody said that go on, with what they would charge after their last day.
func ending(ctx context.Context, tx sdk.Tx, until string) ([]sdk.Ending, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, selectContracts+` AND `+isSigned+` AND c.starts_on <= $1::date AND c.ends_on BETWEEN $1::date AND $2::date ORDER BY c.ends_on, c.id`, today, until)
	found, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	if err := load(ctx, tx, found, true); err != nil {
		return nil, err
	}
	all := []sdk.Ending{}
	for _, c := range found {
		if c.ClosedWhy != "" || c.goesOn() {
			continue
		}
		one := sdk.Ending{ClientID: cmp.Or(c.PayerID, c.ClientID), CompanyID: c.CompanyID, Currency: c.Currency, Last: c.End, Bills: []sdk.Bill{}}
		c.End, c.Deal.End = "", ""
		for _, bill := range c.bills(until) {
			if bill.From > one.Last && bill.Due <= until {
				one.Bills = append(one.Bills, bill)
			}
		}
		all = append(all, one)
	}

	return all, nil
}

func dueBills(ctx context.Context, tx sdk.Tx, from, until string) ([]sdk.Bill, error) {
	rows, err := tx.Query(ctx, selectContracts+` AND `+isSigned+` AND c.starts_on <= $1::date ORDER BY c.code, c.id`, sdk.AddMonths(until, 12, 0)) // What is charged once may be due before the first day.
	found, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	if err := load(ctx, tx, found, true); err != nil {
		return nil, err
	}
	all := []sdk.Bill{}
	for _, c := range found {
		for _, bill := range c.bills(until) {
			if bill.Due >= from && bill.Due <= until {
				all = append(all, bill)
			}
		}
	}

	return all, nil
}

// priced is a deal whose lines cost what price says, as if all of it were of the agency.
func priced(d sdk.Deal, price func(sdk.DealLine) int64) sdk.Deal {
	of := func(lines []sdk.DealLine) []sdk.DealLine {
		some := []sdk.DealLine{}
		for _, line := range lines {
			if bill := line.Bill; price(line) > 0 {
				if bill == sdk.BillShare {
					bill = sdk.BillMonthly
				}
				some = append(some, sdk.DealLine{Money: sdk.MoneyAgency, Bill: bill, Quantity: 1, Price: price(line)})
			}
		}

		return some
	}
	d.Lines, d.Later = of(d.Lines), slices.Clone(d.Later)
	for n := range d.Later {
		d.Later[n].Lines = of(d.Later[n].Lines)
	}

	return d
}

func theirs(line sdk.DealLine) int64 {
	if line.Money != sdk.MoneyOthers || line.Bill == sdk.BillShare {
		return 0
	}

	return line.Amount()
}

// bills are all the charges whose period begins until a day, and those of what is charged once.
func (c contract) bills(until string) (all []sdk.Bill) {
	put := func(key string, charge sdk.Charge, theirs int64, shares []sdk.DealLine) {
		if charge.Amount == 0 && theirs == 0 && len(shares) == 0 {
			return
		}
		all = append(all, sdk.Bill{
			Key: c.ID + ":" + key, Record: c.ID, Code: c.Code, Title: c.Title, ClientID: cmp.Or(c.PayerID, c.ClientID), CompanyID: c.CompanyID, Currency: c.Currency,
			Charge: charge, Theirs: theirs, Shares: shares, Fine: c.Fine, Interest: c.Interest, Discount: c.Discount,
		})
	}

	d := c.Deal
	if c.ClosedWhy == "" && c.goesOn() {
		d.End = "" // Its text lets it pass the last day, so nothing cuts the last period.
	}
	byStart := func(charges []sdk.Charge) map[string]sdk.Charge {
		at := map[string]sdk.Charge{}
		for _, one := range charges {
			at[one.From] = one
		}

		return at
	}
	own, others := byStart(d.Monthly(until)), byStart(priced(d, theirs).Monthly(until))
	// A period exists when anything repeats in it, also only a commission.
	for _, period := range priced(d, func(line sdk.DealLine) int64 {
		if line.Bill == sdk.BillOnce {
			return 0
		}

		return max(line.Amount(), 1)
	}).Monthly(until) {
		period.Amount = own[period.From].Amount
		put(period.From, period, others[period.From].Amount, d.On(period.From).Shares())
	}

	put1 := func(id string, d sdk.Deal) {
		d.Later = nil
		charges, passes := d.Once(), priced(d, func(line sdk.DealLine) int64 {
			if line.Bill != sdk.BillOnce {
				return 0
			}

			return theirs(line)
		})
		if passes.Parts = nil; len(charges) == 0 {
			charges = passes.Once()
			for _, charge := range charges {
				amount := charge.Amount
				charge.Amount = 0
				put("once:"+id+":"+strconv.Itoa(charge.Number), charge, amount, nil)
			}

			return
		}
		amounts, err := sdk.Allocate(passes.Sum(sdk.BillOnce, sdk.MoneyAgency), slices.Repeat([]int64{1}, len(charges)))
		for n, charge := range charges {
			var amount int64
			if err == nil {
				amount = amounts[n]
			}
			put("once:"+id+":"+strconv.Itoa(charge.Number), charge, amount, nil)
		}
	}
	put1("", c.Deal)
	for _, t := range c.Terms {
		if c.End == "" || t.Start <= c.End {
			put1(t.ID, t.Deal)
		}
	}

	return all
}
