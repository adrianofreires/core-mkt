package paper

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The browser numbers the clauses with the same cases (web/ui-kit/paper.test.ts).
func TestTheNumbersOfTheClauses(t *testing.T) {
	raw, err := os.ReadFile("../../../web/ui-kit/testdata/paper.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Clause string `json:"clause"`
		Cases  []struct {
			About  string   `json:"about"`
			Blocks []string `json:"blocks"`
			Words  []string `json:"words"`
			Plain  []string `json:"plain"`
			None   []string `json:"none"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	for _, one := range file.Cases {
		text := &strings.Builder{}
		for _, level := range one.Blocks {
			text.WriteString(`<p data-clause="` + level + `">x</p>`)
		}
		for style, want := range map[string][]string{"words": one.Words, "plain": one.Plain, "none": one.None} {
			if got := Number(sdk.PaperNodes(text.String()), style, file.Clause); !slices.Equal(got, want) {
				t.Errorf("%s, %s: %q, and not %q", one.About, style, got, want)
			}
		}
	}
}

func sample(body string) Letter {
	field := func(name, value string) Filled {
		return Filled{sdk.PaperField{Name: name, Value: value}, "Label of " + name}
	}

	return Letter{
		Sheet: Sheet{Agency: "Aurora Agency", Page: "Page {page} of {pages}", Lang: "en", Made: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)},
		Title: "Social media", Code: "CTR-2027-0001", State: "Draft", Body: body, Place: "start", Justified: true, Numbers: "words", Clause: "Clause {number}", Footer: "aurora.example",
		Fields: map[string]Filled{
			"client.name": field("client.name", "Example Bakery Ltd."), "client.address": field("client.address", ""),
			"services.table": {sdk.PaperField{Block: true, Table: &sdk.PaperTable{Head: []string{"Service", "Charged", "Value"}, Rows: [][]string{{"Social media", "Every month", "USD 2,500.00"}, {"A website with a very long name that takes more than one line of the table", "Once", "USD 9,000.00"}}, Foot: [][]string{{"Total", "", "USD 11,500.00"}}, Amounts: true}}, "Services"},
			"paper.signatures": {sdk.PaperField{Block: true, Signs: []sdk.PaperSign{
				{Name: "Ana Example", About: []string{"Director", "Aurora Agency"}}, {Name: "Bruno Example", About: []string{"Owner", "Example Bakery Ltd."}}, {Name: "Carla Example", About: []string{"Witness"}},
			}}, "Signatures"},
		},
	}
}

const body = `<h2>Agreement</h2><p>Between <strong>Aurora</strong> and <strong><span data-field="client.name"></span></strong>, at <span data-field="client.address"></span>.</p>` +
	`<p data-clause="1">What the agency does</p><p data-clause="2">The <u>agency does</u> what the <em>table</em> says:</p><div data-field="services.table"></div>` +
	`<ul><li>First</li><li><p>Second</p><ol><li>Inside</li></ol></li></ul>`

func TestATextOnPaper(t *testing.T) {
	long := body + strings.Repeat(`<p data-clause="2">`+strings.Repeat("The quick brown fox jumps over the lazy dog. ", 14)+`</p>`, 24) +
		`<p>` + strings.Repeat("x", 400) + `</p><hr><div data-field="paper.signatures"></div>`
	one := image.NewNRGBA(image.Rect(0, 0, 600, 120))
	for x := range 600 {
		for y := range 120 {
			one.Set(x, y, color.NRGBA{40, 90, 160, 255})
		}
	}
	logo := &bytes.Buffer{}
	if err := png.Encode(logo, one); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Letter){
		"usual": func(*Letter) {}, "logo": func(l *Letter) { l.Logo, l.EveryPage = logo.Bytes(), true }, "center": func(l *Letter) { l.Symbol, l.Place = logo.Bytes(), "center" },
		"none": func(l *Letter) { l.Place, l.Numbers, l.Justified = "none", "none", false }, "empty": func(l *Letter) { l.Body = "" },
	} {
		l := sample(long)
		change(&l)
		drawn, err := DrawText(l)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !bytes.HasPrefix(drawn, []byte("%PDF-")) {
			t.Errorf("%s: this is not a PDF", name)
		}
		if again, _ := DrawText(l); !bytes.Equal(drawn, again) {
			t.Errorf("%s: the same text makes another file", name)
		}
		if out := os.Getenv("PAPER_OUT"); out != "" {
			if err := os.WriteFile(out+"/"+name+".pdf", drawn, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestTheLinesOfAParagraph(t *testing.T) {
	l := sample("").draw(1)
	node := func(text string) *html.Node { return sdk.PaperNodes(text)[0] }
	said := func(text string, width float64) (lines []string) {
		for _, line := range l.lines(l.words(node(text), font{size: letterText}), width) {
			one := ""
			sum := 0.0
			for _, w := range line {
				for _, part := range w.pieces {
					one += part.text
				}
				if w.spaced {
					one += " "
				}
				sum += w.width()
			}
			if sum > width+0.01 {
				t.Errorf("%q is wider than the paper", one)
			}
			lines = append(lines, strings.TrimSpace(one))
		}

		return lines
	}
	for text, want := range map[string][]string{
		"<p>one <strong>tw</strong>o  three</p>":                      {"one two three"},
		"<p>one<br>two</p>":                                           {"one", "two"},
		`<p>To <span data-field="client.name"></span>, now</p>`:       {"To Example Bakery Ltd., now"},
		`<p>At <span data-field="client.address"></span></p>`:         {"At [Label of client.address]"},
		`<p>At <span data-field="client.gone"></span></p>`:            {"At [?]"},
		"<p>a <strong>bold</strong> <em>and</em>\n  slanted word</p>": {"a bold and slanted word"},
	} {
		if got := said(text, 170); !slices.Equal(got, want) {
			t.Errorf("%s is %q, and not %q", text, got, want)
		}
	}
	if got := said("<p>"+strings.Repeat("w", 200)+"</p>", 100); len(got) < 3 {
		t.Errorf("a long word has %d lines", len(got))
	}
}
