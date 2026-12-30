package brazil

import "github.com/adrianofreires/core-mkt/sdk"

// earlyAdjustment warns about an adjustment by an index before a year. The law makes it void (Lei 10.192/2001, art. 2, § 1).
// Nothing stops: whether it is valid is for the lawyer of the agency.
func earlyAdjustment(since, on string) string {
	if on < sdk.AddMonths(since, 12, 0) {
		return "brazil.deal.early"
	}

	return ""
}
