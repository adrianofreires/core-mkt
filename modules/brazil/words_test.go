package brazil

import "testing"

func TestAnAmountInWords(t *testing.T) {
	for minor, want := range map[int64]string{
		0: "zero real", 1: "um centavo", 100: "um real", 250: "dois reais e cinquenta centavos", 10000: "cem reais", 10100: "cento e um reais",
		100000: "mil reais", 110000: "mil e cem reais", 100500: "mil e cinco reais", 112000: "mil cento e vinte reais", 250000: "dois mil e quinhentos reais",
		123456789:   "um milhão duzentos e trinta e quatro mil quinhentos e sessenta e sete reais e oitenta e nove centavos",
		100000000:   "um milhão de reais",
		200000000:   "dois milhões de reais",
		150000000:   "um milhão e quinhentos mil reais",
		100010000:   "um milhão e cem reais",
		1900000:     "dezenove mil reais",
		99999999999: "novecentos e noventa e nove milhões novecentos e noventa e nove mil novecentos e noventa e nove reais e noventa e nove centavos",
	} {
		if got := inWords(minor, "BRL", "pt-BR"); got != want {
			t.Errorf("%d is %q, and not %q", minor, got, want)
		}
	}
	if inWords(100, "USD", "pt-BR") != "" || inWords(100, "BRL", "en") != "" || inWords(-1, "BRL", "pt-BR") != "" {
		t.Error("it wrote an amount that it does not know")
	}
}
