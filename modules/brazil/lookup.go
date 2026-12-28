package brazil

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The public access of CNPJá takes no key, and no parameter in the address:
// https://cnpja.com/docs/api/public-access. It is free and promises nothing, so every form works without it.
const (
	service = "CNPJá"
	address = "https://api.cnpja.com/v2/"
)

func companyURL(number string) string { return address + "establishments/" + number }

func addressURL(number string) string { return address + "postal-codes/" + number }

var errAnswer = errors.New("brazil: the answer is about another number")

// place is an address of the service. A part that it does not know is null, which stays empty here.
type place struct {
	Street   string `json:"street"`
	Number   string `json:"number"`
	Details  string `json:"details"`
	District string `json:"district"`
	City     string `json:"city"`
	State    string `json:"state"`
}

func (p place) in(found *sdk.Finding) {
	found.Street, found.Extra, found.District, found.City, found.Region = titled(p.Street), titled(p.Details), titled(p.District), titled(p.City), p.State
}

// readCompany leaves out the partners, which are people and which nobody asked for.
func readCompany(body []byte) (found sdk.Finding, err error) {
	var answer struct {
		TaxID     string `json:"taxId"`
		UpdatedAt string `json:"updatedAt"`
		TradeName string `json:"tradeName"`
		Status    struct {
			Code string `json:"code"`
		} `json:"status"`
		Company struct {
			LegalName string `json:"legalName"`
		} `json:"company"`
		Address struct {
			place
			PostalCode string `json:"postalCode"`
		} `json:"address"`
		Phones []struct {
			Number string `json:"number"`
		} `json:"phones"`
		Emails []struct {
			Address string `json:"address"`
		} `json:"emails"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return found, err
	}
	if answer.TaxID == "" || answer.Company.LegalName == "" {
		return found, errAnswer
	}
	answer.Address.in(&found)
	found.Number, found.PostalCode = answer.Address.Number, cep(answer.Address.PostalCode)
	found.LegalName, found.Name = answer.Company.LegalName, titled(answer.TradeName)
	if found.Name == "" {
		found.Name = titled(answer.Company.LegalName)
	}
	if len(answer.Phones) > 0 {
		found.Phone = phone(answer.Phones[0].Number)
	}
	if len(answer.Emails) > 0 {
		found.Email = strings.ToLower(answer.Emails[0].Address)
	}
	found.Status, found.Warning = status(answer.Status.Code)
	if at, err := time.Parse(time.RFC3339, answer.UpdatedAt); err == nil {
		found.Day = at.Format(time.DateOnly)
	}

	return found, nil
}

func status(code string) (status, warning string) {
	switch code {
	case "ACTIVE":
		return "brazil.status.active", ""
	case "SUSPENDED":
		return "brazil.status.suspended", "brazil.warning.suspended"
	case "NONCOMPLIANT":
		return "brazil.status.noncompliant", "brazil.warning.noncompliant"
	case "CLOSED":
		return "brazil.status.closed", "brazil.warning.closed"
	case "VOID":
		return "brazil.status.void", "brazil.warning.void"
	}

	return "", ""
}

func readAddress(body []byte) (found sdk.Finding, err error) {
	var answer struct {
		place
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return found, err
	}
	if answer.Code == "" || answer.City == "" {
		return found, errAnswer
	}
	answer.in(&found)
	// The extra of a postal code is about the street, such as "from 612 to 1510", and not about the client.
	found.Extra, found.PostalCode = "", cep(answer.Code)

	return found, nil
}

func cep(text string) string { return module{}.Country().PostalCode.Write(text) }

// phone writes +5541987654321 as (41) 98765-4321.
func phone(text string) string {
	local, ok := strings.CutPrefix(text, "+55")
	if !ok || len(local) != 10 && len(local) != 11 {
		return text
	}

	return "(" + local[:2] + ") " + local[2:len(local)-4] + "-" + local[len(local)-4:]
}

// small are the words of a name that stay in lowercase.
var small = []string{"da", "das", "de", "do", "dos", "e"}

// titled writes a name that came all in capitals as people do. One that has some lowercase stays as it is.
func titled(text string) string {
	if strings.ContainsFunc(text, unicode.IsLower) {
		return text
	}
	words := strings.Fields(strings.ToLower(text))
	for i, word := range words {
		if i == 0 || !slices.Contains(small, word) {
			first := []rune(word)
			first[0] = unicode.ToTitle(first[0])
			words[i] = string(first)
		}
	}

	return strings.Join(words, " ")
}
