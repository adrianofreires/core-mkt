// Package brazil is the Country Pack of Brazil (EM-84): it knows how a CPF, a CNPJ, and a CEP are written and checked,
// how to ask a service for the company of a CNPJ and for the address of a CEP, the national holidays, the price indices of the
// Banco Central, and what the law says about a contract. It has no table: the numbers are of the clients, which are of the Core.
package brazil

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"

	"github.com/adrianofreires/core-mkt/sdk"
)

//go:embed module.json
var manifest []byte

//go:embed lang/*.json
var texts embed.FS

type module struct{ manifest sdk.Manifest }

// New returns the module.
func New() sdk.Module {
	m := module{}
	if err := json.Unmarshal(manifest, &m.manifest); err != nil {
		panic(fmt.Errorf("brazil: module.json: %w", err)) // The file is part of the program.
	}

	return m
}

func (m module) Manifest() sdk.Manifest { return m.manifest }

func (module) Migrations() []sdk.Migration { return nil }

func (module) Translations() fs.FS { return texts }

func (module) OnTenantEnable(context.Context, string) error { return nil }

func (module) Country() sdk.Country {
	return sdk.Country{
		Code: "BR",
		Documents: []sdk.LegalDocument{
			{Of: sdk.Organization, Format: sdk.Format{
				Label: "brazil.format.cnpj",
				// Since July 2026 the first twelve may be letters too.
				Mask: "AA.AAA.AAA/AAAA-00",
				Weights: [][]int{
					{5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2},
					{6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2},
				},
				Example: "12.ABC.345/01DE-35", // That of the tax authority.
				Lookup:  &sdk.Lookup{Service: service, URL: companyURL, Read: readCompany},
			}},
			// Without a Lookup: a CPF is of a person, and never leaves.
			{Of: sdk.Individual, Format: sdk.Format{
				Label: "brazil.format.cpf",
				Mask:  "000.000.000-00",
				Weights: [][]int{
					{10, 9, 8, 7, 6, 5, 4, 3, 2},
					{11, 10, 9, 8, 7, 6, 5, 4, 3, 2},
				},
				Example: "529.982.247-25",
			}},
		},
		Words: []string{"cnpj", "cpf", "cpf/cnpj", "cnpj/cpf", "cnpj ou cpf", "cpf ou cnpj"},
		PostalCode: &sdk.Format{
			Label: "brazil.format.cep", Mask: "00000-000", Example: "80000-000",
			Lookup: &sdk.Lookup{Service: service, URL: addressURL, Read: readAddress},
		},
		IdentityCard: "brazil.identity.rg",
		Regions: []string{
			"AC", "AL", "AP", "AM", "BA", "CE", "DF", "ES", "GO", "MA", "MT", "MS", "MG", "PA", "PB", "PR", "PE", "PI", "RJ", "RN",
			"RS", "RO", "RR", "SC", "SP", "SE", "TO",
		},
		Holidays: holidays(),
		// The signature of the federal government, which is free, and which everyone may have.
		SignPlaces: []string{"govbr"},
		// The usual ones. The consumer code limits the fine to 2%, and 1% a month is what the tax code has.
		Deals:   &sdk.CountryDeals{Currency: "BRL", Foreign: "brazil.deal.foreign", Fine: 200, Interest: 100, InWords: inWords, Early: earlyAdjustment},
		Indices: indices(),
		Unsaid:  unsaid,
		Laws:    []string{"early", "foreign", "signature"},
	}
}
