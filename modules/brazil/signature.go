package brazil

import (
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// unsaid looks for a clause that accepts the electronic signature. Without ICP-Brasil, what makes one valid is that both sides
// accept it (MP 2.200-2/2001, art. 10, § 2). It only finds the word: whether the clause is good is for the lawyer of the agency.
func unsaid(text string) string {
	if strings.Contains(sdk.Plain(text), "eletronic") {
		return ""
	}

	return "brazil.sign.unsaid"
}
