package finance

import (
	"errors"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

// What a service says that a client paid has to be what the invoice expects, or a person decides.
func TestWhatAPaymentWas(t *testing.T) {
	i := invoice{ID: "i", Currency: "BRL", Amount: 1000_00, Theirs: 200_00, Due: "2026-05-10", Fine: 2_00, Interest: 1_00, Withheld: 1_50, Discount: 10_00}
	for _, one := range []struct {
		why   string
		gross int64
		on    string
		want  receipt
		wrong string
	}{
		{"on time, without the discount", 1185_00, "2026-05-10", receipt{Work: 1000_00, Theirs: 200_00, Tax: 15_00}, ""},
		{"on time, with it", 1085_00, "2026-05-10", receipt{Work: 900_00, Theirs: 200_00, Tax: 15_00, Forgiven: 100_00, OnTime: true}, ""},
		{"ten days late", 1213_00, "2026-05-20", receipt{Work: 1000_00, Theirs: 200_00, Tax: 15_00, Late: 28_00}, ""},
		{"late, rounded in another way", 1213_07, "2026-05-20", receipt{Work: 1000_00, Theirs: 200_00, Tax: 15_00, Late: 28_07}, ""},
		{"much more than it was", 1300_00, "2026-05-20", receipt{}, "finance.invoice.unfit_more"},
		{"paid twice in one", 2370_00, "2026-05-10", receipt{}, "finance.invoice.unfit_more"},
	} {
		got, err := i.fit(nil, sdk.Payment{Gross: one.gross, PaidOn: one.on}, nil)
		if one.wrong != "" {
			if refusal, ok := errors.AsType[*sdk.Refusal](err); !ok || refusal.Key != one.wrong {
				t.Errorf("%s: got %v", one.why, err)
			}

			continue
		}
		one.want.InvoiceID, one.want.Currency = "i", "BRL"
		if err != nil || got != one.want {
			t.Errorf("%s: got %+v, %v", one.why, got, err)
		}
		// What arrived and what was kept have to give what was paid, which the database checks too.
		if got.Work+got.Theirs+got.Late != one.gross+got.Tax {
			t.Errorf("%s: it does not close", one.why)
		}
	}
}

func TestWhatAServiceCharges(t *testing.T) {
	i := invoice{Amount: 1000_00, Due: "2026-05-10", Fine: 2_00, Interest: 1_00, Withheld: 1_50, Discount: 10_00}
	early, late := i.terms("2026-05-10", 885_00), i.terms("2026-05-20", 1008_00)
	if early.Amount != 985_00 || early.Discount != 100_00 || early.Due != "2026-05-10" || early.Fine != 2_00 {
		t.Errorf("got %+v", early)
	}
	if late.Amount != 1008_00 || late.Discount != 0 || late.Due != "2026-05-20" || late.Fine != 0 || late.Interest != 1_00 {
		t.Errorf("got %+v", late)
	}
	if early.Stamp != late.Stamp {
		t.Error("a day that passes makes another charge")
	}
	i.Fine = 0
	if i.terms("2026-05-10", 0).Stamp == early.Stamp {
		t.Error("a change to the invoice keeps the charge")
	}
}

func TestWhichMoneyWentBack(t *testing.T) {
	both := invoice{gotten: 295_00, paidFee: 5_00, paidTheirs: 100_00}
	work := invoice{gotten: 200_00, backWork: 50_00}
	for _, one := range []struct {
		why                  string
		i                    invoice
		amount, work, theirs int64
		ok                   bool
	}{
		{"everything", both, 300_00, 200_00, 100_00, true},
		{"a part that may be of any", both, 100_00, 0, 0, false},
		{"a part of the work", work, 30_00, 30_00, 0, true},
		{"what was left", work, 150_00, 150_00, 0, true},
		{"more than it had", work, 150_01, 0, 0, false},
		{"only of the client", invoice{gotten: 100_00, paidTheirs: 100_00}, 40_00, 0, 40_00, true},
	} {
		if w, l, ok := one.i.parts(one.amount); w != one.work || l != one.theirs || ok != one.ok {
			t.Errorf("%s: got %d, %d, %v", one.why, w, l, ok)
		}
	}
}
