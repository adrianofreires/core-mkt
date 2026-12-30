package brazil

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The Banco Central publishes the monthly change of each index in its public series, which take no key:
// https://dadosabertos.bcb.gov.br. The number of a series is in its address, as in 433 for the IPCA.
const series = "https://api.bcb.gov.br/dados/serie/bcdata.sgs.%d/dados?formato=json&dataInicial=01/%s&dataFinal=01/%s"

func indices() *sdk.CountryIndices {
	one := func(name, publisher string, number int) sdk.PriceIndex {
		return sdk.PriceIndex{
			Name: name, Publisher: publisher, Read: readMonths,
			URL: func(from, to string) string { return fmt.Sprintf(series, number, slashed(from), slashed(to)) },
		}
	}

	return &sdk.CountryIndices{Service: "Banco Central", List: []sdk.PriceIndex{one("IPCA", "IBGE", 433), one("IGP-M", "FGV", 189), one("INPC", "IBGE", 188)}}
}

// slashed writes 2026-03 as 03/2026.
func slashed(month string) string { return month[5:] + "/" + month[:4] }

// readMonths reads a list such as [{"data":"01/03/2026","valor":"0.33"}]. The service answers with an object when something is
// wrong, which is no list.
func readMonths(body []byte) ([]sdk.IndexMonth, error) {
	var answer []struct {
		Day   string  `json:"data"`
		Value *string `json:"valor"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, err
	}
	months := []sdk.IndexMonth{}
	for _, one := range answer {
		at, err := time.Parse("02/01/2006", one.Day)
		if err != nil || at.Day() != 1 {
			return nil, fmt.Errorf("brazil: %q is not a month", one.Day)
		}
		if one.Value == nil || *one.Value == "" {
			continue // It is not out, and that is not a zero.
		}
		rate, ok := new(big.Rat).SetString(*one.Value)
		if !ok || strings.ContainsAny(*one.Value, "/eE") {
			return nil, fmt.Errorf("brazil: %q is not a number", *one.Value)
		}
		// The three come with two places. With more of them this would be another series.
		if rate.Mul(rate, big.NewRat(100, 1)); !rate.IsInt() || !rate.Num().IsInt64() {
			return nil, fmt.Errorf("brazil: %q has too many places", *one.Value)
		}
		months = append(months, sdk.IndexMonth{Month: at.Format("2006-01"), Rate: rate.Num().Int64()})
	}

	return months, nil
}
