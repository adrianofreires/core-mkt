package brazil

import "testing"

func TestAnAdjustmentBeforeAYearHasAWarning(t *testing.T) {
	t.Parallel()
	for on, warns := range map[string]bool{"2027-02-28": true, "2027-03-01": false, "2028-01-01": false} {
		if got := earlyAdjustment("2026-03-01", on); (got != "") != warns {
			t.Errorf("on %s: %q", on, got)
		}
	}
}
