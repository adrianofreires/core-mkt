package brazil

import (
	"slices"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

func TestTheAddressOfAnIndex(t *testing.T) {
	want := map[string]string{"IPCA": "433", "IGP-M": "189", "INPC": "188"}
	for _, index := range indices().List {
		// Nothing but the index and the months.
		if got := index.URL("2025-12", "2026-11"); got != "https://api.bcb.gov.br/dados/serie/bcdata.sgs."+want[index.Name]+"/dados?formato=json&dataInicial=01/12/2025&dataFinal=01/11/2026" {
			t.Errorf("%s asks %s", index.Name, got)
		}
	}
}

func TestReadingTheMonths(t *testing.T) {
	got, err := readMonths([]byte(`[{"data":"01/12/2025","valor":"0.33"},{"data":"01/01/2026","valor":"-0.08"},{"data":"01/02/2026","valor":"0.00"},{"data":"01/03/2026","valor":"1.5"}]`))
	want := []sdk.IndexMonth{{Month: "2025-12", Rate: 33}, {Month: "2026-01", Rate: -8}, {Month: "2026-02", Rate: 0}, {Month: "2026-03", Rate: 150}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%v, %v", got, err)
	}
	// A month without a number is not a zero.
	got, err = readMonths([]byte(`[{"data":"01/12/2025","valor":"0.33"},{"data":"01/01/2026","valor":null},{"data":"01/02/2026","valor":""},{"data":"01/03/2026"}]`))
	if err != nil || len(got) != 1 {
		t.Errorf("%v, %v", got, err)
	}
	for _, body := range []string{
		``, `<html>`, `{"error":"x"}`, `[{"data":"2025-12-01","valor":"0.33"}]`, `[{"data":"15/12/2025","valor":"0.33"}]`, `[{"data":"01/12/2025","valor":"0,33"}]`,
		`[{"data":"01/12/2025","valor":"1/3"}]`, `[{"data":"01/12/2025","valor":"1e2"}]`, `[{"data":"01/12/2025","valor":"0.333"}]`, `[{"data":"01/12/2025","valor":"NaN"}]`,
	} {
		if got, err := readMonths([]byte(body)); err == nil {
			t.Errorf("%s: %v", body, got)
		}
	}
}

func TestTheClauseOfElectronicSignatures(t *testing.T) {
	for text, warns := range map[string]bool{
		"As partes aceitam a assinatura ELETRÔNICA.": false, "assinado eletronicamente": false, "documento eletrônico": false,
		"As partes assinam em duas vias.": true, "": true,
	} {
		if (unsaid(text) != "") != warns {
			t.Errorf("%q", text)
		}
	}
}
