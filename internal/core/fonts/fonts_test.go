package fonts

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type google func(*http.Request) (int, string)

func (g google) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := g(r)

	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func TestTheSearch(t *testing.T) {
	if all := families(); len(all) < 1800 {
		t.Fatalf("the list has %d families", len(all))
	}
	for _, one := range families() {
		if one.Name == "" || len(one.Weights) == 0 || !slices.Contains([]string{"sans-serif", "serif", "display", "handwriting", "monospace"}, one.Kind) || one.license != "" && licenses[one.license] == "" {
			t.Errorf("a wrong family: %+v", one)
		}
	}
	for text, want := range map[string]string{"": "Inter", "  MONTserrat ": "Montserrat", "playfair d": "Playfair Display", "róboto": "Roboto", "bebas": "Bebas Neue"} {
		if found := Search(text); len(found) == 0 || found[0].Name != want || len(found) > Shown {
			t.Errorf("%q finds %+v, want %s first", text, found, want)
		}
	}
	if found := Search("Proxima Nova"); len(found) != 0 {
		t.Errorf("a font that is not of Google: %+v", found)
	}
	if bebas, _ := Find("Bebas Neue"); bebas.Near(700) != 400 {
		t.Error("Bebas Neue has only one weight")
	}
}

func TestTheFilesOfGoogle(t *testing.T) {
	asked := []string{}
	c := New()
	c.Transport = google(func(r *http.Request) (int, string) {
		asked = append(asked, r.URL.Host)
		if r.URL.Host != "fonts.googleapis.com" {
			return http.StatusOK, "\x00\x01\x00\x00" + r.URL.Path
		}
		sheet := ""
		_, weights, _ := strings.Cut(r.URL.Query().Get("family"), "@")
		for _, weight := range strings.Split(weights, ";") {
			sheet += "@font-face {\n  font-family: 'Lora';\n  font-weight: " + weight + ";\n  src: url(https://fonts.gstatic.com/s/" + weight + ".ttf) format('truetype');\n}\n"
		}

		return http.StatusOK, sheet
	})

	for range 2 {
		if file, err := c.Sample(t.Context(), "Lora", 700); err != nil || !strings.HasSuffix(string(file), "/s/700.ttf") {
			t.Fatalf("%q, %v", file, err)
		}
	}
	if len(asked) != 2 {
		t.Errorf("the second sample asked Google again: %q", asked)
	}
	raw, err := c.Archive(t.Context(), "Lora", []int{700, 400, 700})
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, file := range archive.File {
		names = append(names, file.Name)
	}
	if !slices.Equal(names, []string{"Lora-400.ttf", "Lora-700.ttf", "LICENSE.txt"}) {
		t.Errorf("the archive has %q", names)
	}

	for name, weight := range map[string]int{"Lora": 950, "Proxima Nova": 400, "../Lora": 400} {
		if _, err := c.Sample(t.Context(), name, weight); !errors.Is(err, ErrUnknown) {
			t.Errorf("%s %d: %v", name, weight, err)
		}
	}
	for name, answer := range map[string]google{
		"an error": func(*http.Request) (int, string) { return http.StatusBadGateway, "" },
		"another place": func(*http.Request) (int, string) {
			return http.StatusOK, "font-weight: 400; src: url(https://example.com/a.ttf)"
		},
		"something else": func(r *http.Request) (int, string) {
			return http.StatusOK, "font-weight: 400; src: url(https://fonts.gstatic.com/a.ttf)"
		},
	} {
		c.Transport = answer
		if _, err := c.Sample(t.Context(), "Lora", 400); err == nil {
			t.Errorf("%s gives a sample", name)
		}
	}
}
