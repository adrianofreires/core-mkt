package companies

import "strings"

// Use is something about a company that the text of a contract may have.
type Use struct {
	// Name is the last part of core.companies.use_<name>, except for the numbers, whose names are of the Country Pack.
	Name  string `json:"name"`
	Value string `json:"value"` // Empty when nobody wrote it.
	// Signer is the ID of whom it is about, or empty for the company.
	Signer string `json:"signer"`
	// Optional is something that many people do not have, so its absence is no flaw.
	Optional bool `json:"optional"`
}

// Uses lists what the contracts take from a company and from everyone who signs for it now. identity says that its
// country has [sdk.Country.IdentityCard]. Without anyone who may sign, only the name of the signer is there, empty.
func (c Company) Uses(identity bool) []Use {
	uses := []Use{
		{Name: "legal_name", Value: c.LegalName}, {Name: "name", Value: c.Name}, {Name: "document", Value: c.Document},
		{Name: "address", Value: c.addressLine()}, {Name: "email", Value: c.Email},
	}
	signers := c.Signing()
	if len(signers) == 0 {
		return append(uses, Use{Name: "signer"})
	}
	for _, one := range signers {
		uses = append(uses,
			Use{Name: "signer", Value: one.Name, Signer: one.ID},
			Use{Name: "position", Value: one.Position, Signer: one.ID},
			Use{Name: "signer_document", Value: one.Document, Signer: one.ID},
		)
		if identity {
			uses = append(uses, Use{Name: "identity_card", Value: strings.TrimSpace(one.IdentityCard + " " + one.IdentityIssuer), Signer: one.ID, Optional: true})
		}
		uses = append(uses,
			Use{Name: "nationality", Value: one.Nationality, Signer: one.ID},
			Use{Name: "marital_status", Value: one.MaritalStatus, Signer: one.ID},
			Use{Name: "profession", Value: one.Profession, Signer: one.ID},
			Use{Name: "home", Value: one.Address, Signer: one.ID},
		)
	}

	return uses
}

// addressLine is empty without a street, because a city alone is no address for a contract.
func (c Company) addressLine() string {
	if c.Street == "" {
		return ""
	}

	return c.Address.Line()
}

// Signing are those whom a new contract comes with, and who may still sign.
func (c Company) Signing() (signers []Signer) {
	for _, one := range c.Signers {
		if one.Signs && !one.Expired {
			signers = append(signers, one)
		}
	}

	return signers
}

// Missing counts what a contract may need and nobody wrote.
func (c Company) Missing() (count int) {
	for _, use := range c.Uses(false) {
		if use.Value == "" {
			count++
		}
	}

	return count
}
