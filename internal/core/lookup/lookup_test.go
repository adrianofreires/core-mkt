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
