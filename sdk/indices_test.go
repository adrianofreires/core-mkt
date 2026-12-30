package sdk

import "testing"

func months(from string, rates ...int64) (all []IndexMonth) {
	for i, rate := range rates {
		all = append(all, IndexMonth{Month: AddToMonth(from, i), Rate: rate})
	}

	return all
}

func TestAccumulated(t *testing.T) {
	for name, test := range map[string]struct {
		rates []int64
		want  int64
	}{
		"nothing":  {nil, 0},
		"one":      {[]int64{33}, 33},
		"multiply": {[]int64{10_00, 10_00}, 21_00}, // Their sum is 20%.
		// The official IPCA of 2023, month by month: IBGE published 4,62%.
		"ipca of 2023": {[]int64{53, 84, 71, 61, 23, -8, 12, 23, 26, 24, 28, 56}, 4_62},
		// That of 2024: 4,83%.
		"ipca of 2024": {[]int64{42, 83, 16, 38, 46, 21, 38, -2, 44, 56, 39, 52}, 4_83},
		"it falls":     {[]int64{-1_00, -1_00}, -1_99},
		"half up":      {[]int64{50, 1_00}, 1_51}, // 1,505%
		"half down":    {[]int64{-50, 1_00}, 50},  // 0,495%
		"half below":   {[]int64{-1_00, 50}, -51}, // -0,505%
		"all is lost":  {[]int64{-100_00, 50}, -100_00},
	} {
		if got := Accumulated(months("2023-01", test.rates...)); got != test.want {
			t.Errorf("%s: %d, want %d", name, got, test.want)
		}
	}
}

func TestAMonthThatIsNotOutIsNeverZero(t *testing.T) {
	span := IndexSpan{Name: "X", From: "2025-12", To: "2026-02"}
	known := append(months("2026-01", 20), months("2025-11", 5, 10)...)
	if run := span.Run(known); run.Missing != "2026-02" || run.Percent != 0 || len(run.Months) != 2 {
		t.Errorf("without February: %+v", run)
	}
	if run := span.Back(1).Run(known); run.From != "2025-11" || run.To != "2026-01" || run.Missing != "" || run.Percent != 35 {
		t.Errorf("until January: %+v", run)
	}
	if run := span.Run(months("2025-12", 10, 20, 0)); run.Missing != "" || run.Percent != 30 {
		t.Errorf("a published zero is a number: %+v", run)
	}
}

func TestUntil(t *testing.T) {
	span := IndexSpan{From: "2025-12", To: "2026-11"}
	if one, ok := span.Until("2026-10"); !ok || one.From != "2025-11" {
		t.Errorf("one month back: %+v", one)
	}
	for _, month := range []string{"2026-12", "2026-04", "", "x"} {
		if one, ok := span.Until(month); ok {
			t.Errorf("until %q: %+v", month, one)
		}
	}
	span.Fixed = true
	if _, ok := span.Until("2026-10"); ok {
		t.Error("a month would count twice")
	}
}

func TestTheNameOfAnIndex(t *testing.T) {
	index := IndexAbout{Name: "IGP-M", Publisher: "FGV"}
	for name, want := range map[string]bool{"IGP-M": true, "igpm": true, " IGP M ": true, "IGP-M/FGV": true, "IGP-M (FGV)": true, "IGP-DI": false, "": false, "IPCA": false} {
		if index.Knows(name) != want {
			t.Errorf("%q: %v", name, !want)
		}
	}
}
