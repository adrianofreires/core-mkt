package brazil

import "strings"

// This file writes an amount as a contract says it, such as "mil duzentos e trinta reais e cinquenta centavos".

var (
	units = []string{
		"", "um", "dois", "três", "quatro", "cinco", "seis", "sete", "oito", "nove", "dez", "onze", "doze", "treze", "quatorze",
		"quinze", "dezesseis", "dezessete", "dezoito", "dezenove",
	}
	tens     = []string{"", "", "vinte", "trinta", "quarenta", "cinquenta", "sessenta", "setenta", "oitenta", "noventa"}
	hundreds = []string{"", "cento", "duzentos", "trezentos", "quatrocentos", "quinhentos", "seiscentos", "setecentos", "oitocentos", "novecentos"}
	groups   = []struct{ one, many string }{{"", ""}, {"mil", "mil"}, {"milhão", "milhões"}, {"bilhão", "bilhões"}, {"trilhão", "trilhões"}}
)

// inWords knows only the real, in Portuguese.
func inWords(minor int64, currency, locale string) string {
	if currency != "BRL" || !strings.HasPrefix(locale, "pt") || minor < 0 || minor >= 1e15*100 {
		return ""
	}
	parts := []string{}
	if whole := minor / 100; whole > 0 {
		words := number(whole)
		switch {
		case whole == 1:
			words += " real"
		case whole%1_000_000 == 0:
			words += " de reais"
		default:
			words += " reais"
		}
		parts = append(parts, words)
	}
	if cents := minor % 100; cents == 1 {
		parts = append(parts, "um centavo")
	} else if cents > 0 {
		parts = append(parts, below1000(cents)+" centavos")
	}
	if len(parts) == 0 {
		return "zero real"
	}

	return strings.Join(parts, " e ")
}

func number(n int64) string {
	said := ""
	for at := len(groups) - 1; at >= 0; at-- {
		size := int64(1)
		for range at {
			size *= 1000
		}
		group := n / size % 1000
		if group == 0 {
			continue
		}
		words := below1000(group)
		switch {
		case at == 1 && group == 1:
			words = "mil"
		case at > 0 && group == 1:
			words += " " + groups[at].one
		case at > 0:
			words += " " + groups[at].many
		}
		if said != "" {
			said += " "
			// "Mil e cem", "mil e cinco", but "mil cento e vinte".
			if n%size == 0 && (group < 100 || group%100 == 0) {
				said += "e "
			}
		}
		said += words
	}

	return said
}

func below1000(n int64) string {
	if n == 100 {
		return "cem"
	}
	parts := []string{}
	if n >= 100 {
		parts = append(parts, hundreds[n/100])
	}
	if rest := n % 100; rest >= 20 {
		parts = append(parts, tens[rest/10])
		if rest%10 > 0 {
			parts = append(parts, units[rest%10])
		}
	} else if rest > 0 {
		parts = append(parts, units[rest])
	}

	return strings.Join(parts, " e ")
}
