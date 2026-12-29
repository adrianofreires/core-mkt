// Package fonts knows the families of Google Fonts, whose licences let anybody use, keep, and pass on the files (EM-87).
// The list is in the binary, and only this server asks Google for a font: the browsers of the agency and of its clients
// never do, so Google does not learn who they are.
package fonts

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	_ "embed" // The list.
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

const (
	// Shown is how many families a search returns.
	Shown = 7
	// wait is how long Google has for each file.
	wait = 30 * time.Second
	// atOnce is how many files this server asks for, or puts in an archive, at the same time.
	atOnce = 4
	// maxFile is the size of the largest one: those with Chinese or Japanese have many letters.
	maxFile = 25 << 20
	maxList = 1 << 20
	// kept is how many samples stay in memory. Each one has about 30 KB.
	kept = 300
)

// ErrUnknown says that Google Fonts has no such family or weight.
var ErrUnknown = errors.New("fonts: unknown family or weight")

// Family is one of Google Fonts.
type Family struct {
	Name string `json:"name"`
	// Kind is sans-serif, serif, display, handwriting, or monospace.
	Kind    string `json:"kind"`
	Weights []int  `json:"weights"`

	license, plain string
}

//go:embed catalog.json
var catalog []byte

// usual are what the search shows before anybody writes.
var usual = []string{"Inter", "Montserrat", "Poppins", "Roboto", "Open Sans", "Playfair Display", "Lora"}

var licenses = map[string]string{
	"ofl":    "SIL Open Font License 1.1\nhttps://openfontlicense.org",
	"apache": "Apache License 2.0\nhttps://www.apache.org/licenses/LICENSE-2.0",
	"ufl":    "Ubuntu Font Licence 1.0\nhttps://ubuntu.com/legal/font-licence",
}

var families = sync.OnceValue(func() []Family {
	var rows [][4]json.RawMessage
	if err := json.Unmarshal(catalog, &rows); err != nil {
		panic(err) // A test reads it.
	}
	all := make([]Family, len(rows))
	for i, row := range rows {
		f := &all[i]
		if err := errors.Join(json.Unmarshal(row[0], &f.Name), json.Unmarshal(row[1], &f.Kind), json.Unmarshal(row[2], &f.Weights), json.Unmarshal(row[3], &f.license)); err != nil {
			panic(err)
		}
		f.plain = plain(f.Name)
	}

	return all
})

func plain(text string) string {
	text, _, _ = transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn))), text)

	return strings.Join(strings.Fields(strings.ToLower(text)), " ")
}

// Find returns a family by its exact name.
func Find(name string) (Family, bool) {
	for _, one := range families() {
		if one.Name == name {
			return one, true
		}
	}

	return Family{}, false
}

// Search returns the families whose name has the text, first those that start with it.
func Search(text string) []Family {
	found := []Family{}
	if text = plain(text); text == "" {
		for _, name := range usual {
			if one, ok := Find(name); ok {
				found = append(found, one)
			}
		}

		return found
	}
	for _, one := range families() {
		if strings.Contains(one.plain, text) {
			found = append(found, one)
		}
	}
	slices.SortStableFunc(found, func(a, b Family) int {
		first := func(f Family) int {
			switch {
			case f.plain == text:
				return 0
			case strings.HasPrefix(f.plain, text):
				return 1
			}

			return 2
		}

		return cmp.Compare(first(a), first(b))
	})

	return found[:min(len(found), Shown)]
}

// Near returns the weight of the family closest to the one that somebody wants.
func (f Family) Near(weight int) int {
	return slices.MinFunc(f.Weights, func(a, b int) int { return cmp.Compare(max(a-weight, weight-a), max(b-weight, weight-b)) })
}

// Client asks Google for the files.
type Client struct {
	// Transport is for tests.
	Transport http.RoundTripper
	slots     chan struct{}

	mu      sync.Mutex
	samples map[string][]byte
	order   []string
}

// New returns a client that respects the proxy of the server, if it has one.
func New() *Client {
	return &Client{Transport: http.DefaultTransport, slots: make(chan struct{}, atOnce), samples: map[string][]byte{}}
}

// letters are what a sample is written with.
var letters = func() string {
	var all strings.Builder
	for r := rune(' '); r <= 'ÿ'; r++ {
		if r < 0x7F || r > 0xA0 {
			all.WriteRune(r)
		}
	}

	return all.String() + "–—‘’“”•…€"
}()

// Sample returns a TrueType file with only the letters of a sample.
func (c *Client) Sample(ctx context.Context, name string, weight int) ([]byte, error) {
	f, ok := Find(name)
	if !ok || !slices.Contains(f.Weights, weight) {
		return nil, ErrUnknown
	}
	key := fmt.Sprintf("%s/%d", name, weight)
	c.mu.Lock()
	file, found := c.samples[key]
	c.mu.Unlock()
	if found {
		return file, nil
	}
	files, err := c.files(ctx, f, []int{weight}, letters)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, found := c.samples[key]; !found {
		if len(c.order) == kept {
			delete(c.samples, c.order[0])
			c.order = c.order[1:]
		}
		c.samples[key], c.order = files[0], append(c.order, key)
	}

	return files[0], nil
}

// Archive returns a ZIP with the whole files of these weights, or of all of them, and the licence.
func (c *Client) Archive(ctx context.Context, name string, weights []int) ([]byte, error) {
	f, ok := Find(name)
	if !ok || slices.ContainsFunc(weights, func(one int) bool { return !slices.Contains(f.Weights, one) }) {
		return nil, ErrUnknown
	}
	if len(weights) == 0 {
		weights = f.Weights
	}
	weights = slices.Compact(slices.Sorted(slices.Values(weights)))
	files, err := c.files(ctx, f, weights, "")
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	put := func(name string, content []byte) error {
		file, err := archive.Create(name)
		if err == nil {
			_, err = file.Write(content)
		}

		return err
	}
	base := strings.ReplaceAll(f.Name, " ", "")
	for i, file := range files {
		if err := put(fmt.Sprintf("%s-%d.ttf", base, weights[i]), file); err != nil {
			return nil, err
		}
	}
	about := f.Name + "\n\n" + strings.TrimSpace(licenses[f.license]+"\n\nhttps://fonts.google.com/specimen/"+strings.ReplaceAll(f.Name, " ", "+")+"/license") + "\n"
	if err := errors.Join(put("LICENSE.txt", []byte(about)), archive.Close()); err != nil {
		return nil, err
	}

	return out.Bytes(), nil
}

// face is one weight in the style sheet that Google answers with. To whoever does not say to be a browser, it gives whole
// TrueType files.
var face = regexp.MustCompile(`font-weight:\s*(\d+);[^}]*?src:\s*url\((https://fonts\.gstatic\.com/[^)\s]+)\)`)

// files returns one file for each weight, with these letters or with all.
func (c *Client) files(ctx context.Context, f Family, weights []int, text string) ([][]byte, error) {
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return nil, fmt.Errorf("fonts: too many requests wait: %w", ctx.Err())
	}
	list := []string{}
	for _, one := range weights {
		list = append(list, fmt.Sprint(one))
	}
	query := url.Values{"family": {f.Name + ":wght@" + strings.Join(list, ";")}}
	if text != "" {
		query.Set("text", text)
	}
	sheet, err := c.get(ctx, "https://fonts.googleapis.com/css2?"+query.Encode(), maxList)
	if err != nil {
		return nil, err
	}
	addresses := map[string]string{}
	for _, found := range face.FindAllStringSubmatch(string(sheet), -1) {
		addresses[found[1]] = found[2]
	}
	files := [][]byte{}
	for _, one := range list {
		if addresses[one] == "" {
			return nil, fmt.Errorf("fonts: Google has no weight %s of %s", one, f.Name)
		}
		file, err := c.get(ctx, addresses[one], maxFile)
		if err != nil {
			return nil, err
		}
		if !IsFont(file) {
			return nil, errors.New("fonts: Google answered something else")
		}
		files = append(files, file)
	}

	return files, nil
}

// IsFont reports whether a file starts as a TrueType, an OpenType, or a web font.
func IsFont(file []byte) bool {
	return slices.ContainsFunc([]string{"\x00\x01\x00\x00", "OTTO", "true", "wOFF", "wOF2"}, func(start string) bool { return bytes.HasPrefix(file, []byte(start)) })
}

func (c *Client) get(ctx context.Context, address string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "core-mkt")
	client := http.Client{Transport: c.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("fonts: Google did not answer: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fonts: Google answered %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("fonts: Google stopped in the middle: %w", err)
	}
	if int64(len(body)) > limit {
		return nil, errors.New("fonts: the file is too large")
	}

	return body, nil
}
