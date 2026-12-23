package provisioning

import (
	"strings"
	"testing"
)

func valid() Agency {
	return Agency{
		Name: " Acme ", Slug: "acme", Domain: "ERP.Acme.test", Locale: "pt-BR", Timezone: "America/Sao_Paulo",
		Currency: "BRL", Country: "BR", OwnerName: "Ana", OwnerEmail: " Ana@Acme.test ",
	}
}

func TestNormalizedCleansTheFields(t *testing.T) {
	got, err := valid().normalized()
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Acme" || got.Domain != "erp.acme.test" || got.OwnerEmail != "ana@acme.test" {
		t.Errorf("got %+v", got)
	}
}

func TestNormalizedRejectsInvalidFields(t *testing.T) {
	for name, change := range map[string]func(*Agency){
		"name":     func(a *Agency) { a.Name = " " },
		"slug":     func(a *Agency) { a.Slug = "Acme Inc" },
		"domain":   func(a *Agency) { a.Domain = "localhost" },
		"port":     func(a *Agency) { a.Domain = "erp.acme.test:8000" },
		"e-mail":   func(a *Agency) { a.OwnerEmail = "Ana <ana@acme.test>" },
		"locale":   func(a *Agency) { a.Locale = "portuguese" },
		"currency": func(a *Agency) { a.Currency = "R$" },
		"country":  func(a *Agency) { a.Country = "Brazil" },
		"zone":     func(a *Agency) { a.Timezone = "Brasilia" },
		"no zone":  func(a *Agency) { a.Timezone = "" },
	} {
		agency := valid()
		change(&agency)
		if _, err := agency.normalized(); err == nil {
			t.Errorf("%s: got no error", name)
		}
	}
}

func TestNormalizedReportsEveryProblem(t *testing.T) {
	_, err := Agency{}.normalized()
	if err == nil || strings.Count(err.Error(), "\n") < 6 {
		t.Errorf("got %v, want one line for each problem", err)
	}
}
