package lookup

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

type service func(*http.Request) (*http.Response, error)

func (s service) RoundTrip(r *http.Request) (*http.Response, error) { return s(r) }

func answers(status int, header http.Header, body string) service {
	return func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
}

func TestWhatAServiceMayAnswer(t *testing.T) {
	const number = "11222333000181"
	ask := &sdk.Lookup{
		Service: "Example",
		URL:     func(number string) string { return "https://example.com/" + number },
		Read: func(body []byte) (sdk.Finding, error) {
			if len(body) == 0 {
				return sdk.Finding{}, errors.New("nothing about " + number)
			}

			return sdk.Finding{Name: string(body)}, nil
		},
	}
	for name, one := range map[string]struct {
		service service
		want    string
		missing bool
	}{
		"a name in two lines": {answers(http.StatusOK, nil, "Padaria\n\t Aurora \x00"), "Padaria Aurora", false},
		"a long name":         {answers(http.StatusPartialContent, nil, strings.Repeat("ã", 300)), strings.Repeat("ã", maxValue), false},
		"nothing known":       {answers(http.StatusNotFound, nil, "x"), "", true},
		"a refusal":           {answers(http.StatusTooManyRequests, nil, "x"), "", false},
		"something else":      {answers(http.StatusOK, nil, ""), "", false},
		"another address":     {answers(http.StatusFound, http.Header{"Location": {"https://elsewhere.example/" + number}}, ""), "", false},
		"no answer": {func(r *http.Request) (*http.Response, error) {
			return nil, &url.Error{Op: "Get", URL: r.URL.String(), Err: errors.New("no route")}
		}, "", false},
	} {
		client := New()
		asked := 0
		client.Transport = service(func(r *http.Request) (*http.Response, error) {
			asked++

			return one.service(r)
		})
		found, err := client.Ask(t.Context(), ask, "11.222.333/0001-81")
		if found.Name != one.want || (err == nil) != (one.want != "") || errors.Is(err, ErrMissing) != one.missing || asked != 1 {
			t.Errorf("%s: %+v, %v, after %d requests", name, found, err, asked)
		}
		if err != nil && strings.Contains(err.Error(), number) {
			t.Errorf("%s: the error has the number: %v", name, err)
		}
	}

	ask.URL = func(string) string { return "http://example.com/" }
	if _, err := New().Ask(t.Context(), ask, number); err == nil {
		t.Error("an address without encryption was asked")
	}
}

func TestWhatAnIndexMayAnswer(t *testing.T) {
	index := sdk.PriceIndex{
		Name: "X", Publisher: "Y", URL: func(from, to string) string { return "https://example.com/" + from + ".." + to },
		Read: func(body []byte) (months []sdk.IndexMonth, err error) {
			if len(body) == 0 {
				return nil, errors.New("nothing")
			}
			for _, month := range strings.Fields(string(body)) {
				months = append(months, sdk.IndexMonth{Month: month, Rate: 33})
			}

			return months, nil
		},
	}
	for name, one := range map[string]struct {
		service service
		count   int
		fails   bool
	}{
		"two months":      {answers(http.StatusOK, nil, "2026-01 2026-03"), 2, false},
		"none of them":    {answers(http.StatusNotFound, nil, "x"), 0, false},
		"another month":   {answers(http.StatusOK, nil, "2026-01 2026-04"), 0, true},
		"the same one":    {answers(http.StatusOK, nil, "2026-01 2026-01"), 0, true},
		"no month":        {answers(http.StatusOK, nil, "2026-1"), 0, true},
		"something else":  {answers(http.StatusOK, nil, ""), 0, true},
		"a refusal":       {answers(http.StatusBadGateway, nil, "x"), 0, true},
		"another address": {answers(http.StatusFound, http.Header{"Location": {"https://elsewhere.example"}}, ""), 0, true},
	} {
		client := New()
		client.Transport = one.service
		months, err := client.Index(t.Context(), "Example", index, "2026-01", "2026-03")
		if (err != nil) != one.fails || len(months) != one.count {
			t.Errorf("%s: %v, %v", name, months, err)
		}
	}
}
