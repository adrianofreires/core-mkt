package companies

import (
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/internal/core/clients"
)

func TestWhatContractsUse(t *testing.T) {
	c := Company{Details: Details{LegalName: "Aurora Ltd", Name: "Aurora", Address: clients.Address{City: "Curitiba"}}}
	names := func(uses []Use) string {
		var empty []string
		for _, use := range uses {
			if use.Value == "" {
				empty = append(empty, use.Name)
			}
		}

		return strings.Join(empty, " ")
	}
	// A city alone is no address, and without a signer nobody asks for what is about one.
	if got := names(c.Uses(true)); got != "document address email signer" || c.Missing() != 4 {
		t.Errorf("without a signer, %q and %d are missing", got, c.Missing())
	}

	c.Document, c.Street, c.Number, c.Email = "1", "Main", "10", "a@example.com"
	full := SignerDetails{Name: "Ana", Position: "Partner", Document: "2", Nationality: "Brazilian", MaritalStatus: "single", Profession: "lawyer", Address: "Here", Signs: true}
	late, other := full, full
	other.Name, other.Signs, other.Position = "Not chosen", false, ""
	c.Signers = []Signer{{ID: "a", SignerDetails: full}, {ID: "b", SignerDetails: late, Expired: true}, {ID: "c", SignerDetails: other}}
	// Many people have no other number, so it is there and does not count.
	if got := names(c.Uses(true)); got != "identity_card" || c.Missing() != 0 {
		t.Errorf("with a signer, %q and %d are missing", got, c.Missing())
	}
	if got := names(c.Uses(false)); got != "" {
		t.Errorf("without that number in the country, %q is missing", got)
	}
	late.Position = ""
	c.Signers[1] = Signer{ID: "b", SignerDetails: late}
	if got := c.Missing(); got != 1 || len(c.Signing()) != 2 {
		t.Errorf("with two signers, %d is missing and %d sign", got, len(c.Signing()))
	}
}
