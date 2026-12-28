package brazil

import (
	"slices"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

func TestNumbersOfBrazil(t *testing.T) {
	country := New().(sdk.CountryPack).Country()
	cnpj, cpf := country.Documents[0].Format, country.Documents[1].Format
	for _, one := range []struct {
		why, text, want string
		format          sdk.Format
	}{
		{"a company", "11222333000181", "11.222.333/0001-81", cnpj},
		{"a company with letters", "12abc34501de35", "12.ABC.345/01DE-35", cnpj},
		{"a changed letter", "12ABD34501DE35", "", cnpj},
		{"a letter where only digits go", "12ABC34501DE3A", "", cnpj},
		{"a person", "529.982.247-25", "529.982.247-25", cpf},
		{"a check digit that would be ten", "11144477735", "111.444.777-35", cpf},
		{"the same digit always", "11111111111", "", cpf},
		{"a postal code", "80000000", "80000-000", *country.PostalCode},
		{"half of one", "80000", "", *country.PostalCode},
	} {
		if got, ok := one.format.Check(one.text); got != one.want || ok != (one.want != "") {
			t.Errorf("%s: %q is %q", one.why, one.text, got)
		}
	}
	if cpf.Lookup != nil {
		t.Error("a CPF may not leave")
	}
	regions := slices.Compact(slices.Sorted(slices.Values(country.Regions)))
	if len(regions) != 27 {
		t.Errorf("there are %d regions, want 27", len(regions))
	}
}

func TestReadingACompany(t *testing.T) {
	found, err := readCompany([]byte(`{"updatedAt":"2026-12-02T10:00:00.000Z","taxId":"11222333000181","tradeName":null,
		"status":{"code":"CLOSED"},"company":{"legalName":"CASA DE PÃES ÁGUA E SAL LTDA"},
		"address":{"street":"RUA DAS FLORES","number":"80","details":null,"district":"CENTRO","city":"SÃO JOSÉ DOS PINHAIS","state":"PR","postalCode":"80000000"},
		"phones":[{"number":"+5541987654321"}],"emails":[]}`))
	want := sdk.Finding{
		Name: "Casa de Pães Água e Sal Ltda", LegalName: "CASA DE PÃES ÁGUA E SAL LTDA", Phone: "(41) 98765-4321", PostalCode: "80000-000",
		Street: "Rua das Flores", Number: "80", District: "Centro", City: "São José dos Pinhais", Region: "PR",
		Status: "brazil.status.closed", Warning: "brazil.warning.closed", Day: "2026-12-02",
	}
	if err != nil || found != want {
		t.Errorf("the company is %+v, %v", found, err)
	}
	for _, wrong := range []string{`<html>`, `{}`, `{"code":429,"message":"too many"}`} {
		if _, err := readCompany([]byte(wrong)); err == nil {
			t.Errorf("%s is no company", wrong)
		}
		if _, err := readAddress([]byte(wrong)); err == nil {
			t.Errorf("%s is no address", wrong)
		}
	}
}

func TestReadingTheAddressOfAWholeCity(t *testing.T) {
	found, err := readAddress([]byte(`{"code":"85000000","street":null,"number":null,"details":"x","district":null,"city":"Guarapuava","state":"PR"}`))
	if want := (sdk.Finding{PostalCode: "85000-000", City: "Guarapuava", Region: "PR"}); err != nil || found != want {
		t.Errorf("the address is %+v, %v", found, err)
	}
}
