package brand

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/fonts"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Section is a part of a brand, which changes on its own. They are also in the CHECK of core.client_brands.
type Section string

const (
	Logos  Section = "logos"
	Rule   Section = "rules"
	Colors Section = "colors"
	Fonts  Section = "fonts"
	Styles Section = "style"
	Voices Section = "voice"
	Others Section = "more"
)

// Logo is a version of the logo, with a file for each format.
type Logo struct {
	ID string `json:"id"`
	// Version is main, horizontal, symbol, or mono.
	Version string `json:"version"`
	// On is the background that it was made for: light or dark.
	On   string `json:"on"`
	Note string `json:"note"`
	// Files are IDs of core.attachments.
	Files []string `json:"files"`
	// Found are the colors that take most of it, for the form of a color to suggest.
	Found []string `json:"found"`
}

// Rules say how to use the logos.
type Rules struct {
	Room  string   `json:"room"`
	Min   string   `json:"min"`
	Never []string `json:"never"`
}

// Color is one of the palette.
type Color struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Hex  string `json:"hex"`
	// Role is main, second, support, text, or background.
	Role string `json:"role"`
	// CMYK and Pantone come from the guide of the brand: nothing calculates them.
	CMYK    string `json:"cmyk"`
	Pantone string `json:"pantone"`
}

// Font is a font, which may be only a name.
type Font struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Use is titles, texts, or details.
	Use string `json:"use"`
	// From is google, whose files this server brings, or other.
	From string `json:"from"`
	// Weights are those of Google Fonts, and Styles is what somebody wrote about another font.
	Weights []int  `json:"weights"`
	Styles  string `json:"styles"`
	// URL is where to get it.
	URL string `json:"url"`
	// File is one of core.attachments, which only whoever says that the licence allows it sends.
	File string `json:"file"`
	// Sample is a picture that the browser of somebody who has the font drew: a PNG as a data address. Its file never came.
	Sample string `json:"sample"`
	// Instead is the font for where this one does not exist.
	Instead string `json:"instead"`
}

// Link goes to something of the brand in another place, such as Canva.
type Link struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Style says how the photos and the images are.
type Style struct {
	How   string `json:"how"`
	Avoid string `json:"avoid"`
	// Refs are IDs of core.attachments.
	Refs  []string `json:"refs"`
	Links []Link   `json:"links"`
}

// Voice says how the brand writes.
type Voice struct {
	People string   `json:"people"`
	Traits []string `json:"traits"`
	How    string   `json:"how"`
	Say    []string `json:"say"`
	Avoid  []string `json:"avoid"`
	// Never are what the brand may not promise.
	Never []string `json:"never"`
	// Good are whole texts that got the voice right.
	Good []string `json:"good"`
}

// More has the guide of the brand, one of core.attachments. The custom fields are in their own table.
type More struct {
	Guide string `json:"guide"`
}

// The kinds of files of each part. A browser shows those of an image, and an SVG only through [Store.Picture].
var (
	logoFiles  = []string{"svg", "png", "jpg", "jpeg", "webp", "pdf", "ai", "eps"}
	imageFiles = []string{"png", "jpg", "jpeg", "webp", "gif"}
	fontFiles  = []string{"ttf", "otf", "woff", "woff2"}
	guideFiles = []string{"pdf"}
)

const (
	short, medium, long = 160, 500, 5000
	// Each brand has many of nothing.
	most = 40
	// maxSample is the size of the picture of a font.
	maxSample = 200 << 10
)

var hexRe = regexp.MustCompile(`^#[0-9A-F]{6}$`)

// part is the content of a section, as Go reads it.
type part interface {
	// check tidies what somebody wrote, and refuses what is wrong. files are the names of those of the client, by ID.
	check(files map[string]string) error
	// uses are the IDs of its files.
	uses() []string
}

type (
	logoList  []Logo
	colorList []Color
	fontList  []Font
)

func newPart(s Section) part {
	switch s {
	case Logos:
		return &logoList{}
	case Rule:
		return &Rules{}
	case Colors:
		return &colorList{}
	case Fonts:
		return &fontList{}
	case Styles:
		return &Style{}
	case Voices:
		return &Voice{}
	case Others:
		return &More{}
	}

	return nil
}

// read tidies the content of a section, or refuses it with an sdk.FieldError.
func read(s Section, raw json.RawMessage, files map[string]string) (part, error) {
	p := newPart(s)
	if p == nil {
		return nil, sdk.ErrNotFound
	}
	if err := json.Unmarshal(raw, p); err != nil {
		return nil, wrong("form", "core.client_brand.wrong")
	}

	return p, p.check(files)
}

func wrong(field, key string) error { return &sdk.FieldError{Field: field, Key: key} }

func tooMany(count int) error {
	if count > most {
		return &sdk.FieldError{Field: "form", Key: "core.client_brand.too_many", Values: map[string]any{"max": most}}
	}

	return nil
}

// tidy drops what nobody sees and the spaces around, and keeps the lines of a long text.
func tidy(text *string, limit int) {
	clean := strings.Map(func(r rune) rune {
		if r < ' ' && r != '\n' || r == 0x7F {
			return -1
		}

		return r
	}, strings.ToValidUTF8(strings.ReplaceAll(*text, "\r\n", "\n"), ""))
	if limit <= short {
		clean = strings.Join(strings.Fields(clean), " ")
	}
	letters := []rune(strings.TrimSpace(clean))
	*text = strings.TrimSpace(string(letters[:min(len(letters), limit)]))
}

func tidyAll(list *[]string, limit int) {
	kept := []string{}
	for _, one := range *list {
		if tidy(&one, limit); one != "" && !slices.Contains(kept, one) && len(kept) < most {
			kept = append(kept, one)
		}
	}
	*list = kept
}

func oneOf(field, value string, options ...string) error {
	if !slices.Contains(options, value) {
		return wrong(field, "core.form.choose")
	}

	return nil
}

// named gives an ID to what has none, and refuses two with the same.
func named(id *string, seen map[string]bool) {
	if !sdk.IsID(*id) || seen[*id] {
		*id = sdk.NewID()
	}
	seen[*id] = true
}

func extension(name string) string { return strings.ToLower(strings.TrimPrefix(path.Ext(name), ".")) }

// has checks that a file is of the client, and of these kinds.
func has(files map[string]string, id string, kinds []string) error {
	name, found := files[id]
	if !found {
		return wrong("form", "core.client_brand.file_gone")
	}
	if !slices.Contains(kinds, extension(name)) {
		return wrong("form", "core.files.refused_type")
	}

	return nil
}

func address(text *string) error {
	if *text = strings.TrimSpace(*text); *text == "" {
		return nil
	}
	link, err := url.Parse(*text)
	if err != nil || link.Scheme != "https" || !strings.Contains(link.Hostname(), ".") || link.User != nil || len(link.String()) > 2000 {
		return wrong("url", "core.files.link_wrong")
	}
	*text = link.String()

	return nil
}

func (l *logoList) check(files map[string]string) error {
	if err := tooMany(len(*l)); err != nil {
		return err
	}
	seen := map[string]bool{}
	for i := range *l {
		logo := &(*l)[i]
		named(&logo.ID, seen)
		tidy(&logo.Note, short)
		if err := oneOf("version", logo.Version, "main", "horizontal", "symbol", "mono"); err != nil {
			return err
		}
		if err := oneOf("on", logo.On, "light", "dark"); err != nil {
			return err
		}
		if len(logo.Files) == 0 {
			return wrong("form", "core.client_brand.logo_empty")
		}
		formats := map[string]bool{}
		for _, id := range logo.Files {
			if err := has(files, id, logoFiles); err != nil {
				return err
			}
			format := strings.Replace(extension(files[id]), "jpeg", "jpg", 1)
			if formats[format] {
				return wrong("form", "core.client_brand.logo_twice")
			}
			formats[format] = true
		}
		found := []string{}
		for _, one := range logo.Found {
			if hexRe.MatchString(one) && len(found) < 6 {
				found = append(found, one)
			}
		}
		logo.Found = found
	}

	return nil
}

func (l *logoList) uses() (ids []string) {
	for _, one := range *l {
		ids = append(ids, one.Files...)
	}

	return ids
}

func (r *Rules) check(map[string]string) error {
	tidy(&r.Room, short)
	tidy(&r.Min, short)
	tidyAll(&r.Never, short)

	return nil
}

func (*Rules) uses() []string { return nil }

func (l *colorList) check(map[string]string) error {
	if err := tooMany(len(*l)); err != nil {
		return err
	}
	seen := map[string]bool{}
	for i := range *l {
		color := &(*l)[i]
		named(&color.ID, seen)
		tidy(&color.Name, short)
		tidy(&color.CMYK, 40)
		tidy(&color.Pantone, 40)
		if color.Hex = strings.ToUpper(strings.TrimSpace(color.Hex)); !hexRe.MatchString(color.Hex) {
			return wrong("hex", "core.client_brand.hex_wrong")
		}
		if color.Name == "" {
			color.Name = color.Hex
		}
		if err := oneOf("role", color.Role, "main", "second", "support", "text", "background"); err != nil {
			return err
		}
	}

	return nil
}

func (*colorList) uses() []string { return nil }

func (l *fontList) check(files map[string]string) error {
	if err := tooMany(len(*l)); err != nil {
		return err
	}
	seen := map[string]bool{}
	for i := range *l {
		font := &(*l)[i]
		named(&font.ID, seen)
		tidy(&font.Name, short)
		tidy(&font.Styles, short)
		tidy(&font.Instead, short)
		if font.Name == "" {
			return wrong("name", "core.client_brand.font_name")
		}
		if err := oneOf("use", font.Use, "titles", "texts", "details"); err != nil {
			return err
		}
		if err := oneOf("from", font.From, "google", "other"); err != nil {
			return err
		}
		if font.From == "google" {
			family, found := fonts.Find(font.Name)
			if !found {
				return wrong("name", "core.client_brand.font_choose")
			}
			font.Weights = slices.DeleteFunc(slices.Compact(slices.Sorted(slices.Values(font.Weights))), func(one int) bool { return !slices.Contains(family.Weights, one) })
			font.Styles, font.URL, font.File, font.Sample = "", "", "", ""
		} else {
			font.Weights = nil
			if err := address(&font.URL); err != nil {
				return err
			}
			if font.File != "" {
				if err := has(files, font.File, fontFiles); err != nil {
					return err
				}
			}
			font.Sample = redraw(font.Sample)
		}
		font.Weights = append([]int{}, font.Weights...)
	}

	return nil
}

func (l *fontList) uses() (ids []string) {
	for _, one := range *l {
		if one.File != "" {
			ids = append(ids, one.File)
		}
	}

	return ids
}

// redraw keeps the picture of a font as this server draws it again, and nothing else that came. What is not one is lost,
// and the font only has no sample.
func redraw(sample string) string {
	const start = "data:image/png;base64,"
	encoded, ok := strings.CutPrefix(sample, start)
	if !ok || len(encoded) > maxSample {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return ""
	}
	config, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || config.Width > 2000 || config.Height > 400 {
		return ""
	}
	drawn, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return ""
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, drawn); err != nil {
		return ""
	}

	return start + base64.StdEncoding.EncodeToString(out.Bytes())
}

func (s *Style) check(files map[string]string) error {
	tidy(&s.How, long)
	tidy(&s.Avoid, long)
	refs := []string{}
	for _, id := range s.Refs {
		if err := has(files, id, imageFiles); err != nil {
			return err
		}
		if !slices.Contains(refs, id) {
			refs = append(refs, id)
		}
	}
	links := []Link{}
	for _, one := range s.Links {
		if err := address(&one.URL); err != nil {
			return err
		}
		if tidy(&one.Name, short); one.URL == "" {
			continue
		}
		if one.Name == "" {
			link, _ := url.Parse(one.URL) // address has read it.
			one.Name = link.Hostname()
		}
		links = append(links, one)
	}
	s.Refs, s.Links = refs, links

	return tooMany(max(len(refs), len(links)))
}

func (s *Style) uses() []string { return s.Refs }

func (v *Voice) check(map[string]string) error {
	tidy(&v.People, medium)
	tidy(&v.How, long)
	tidyAll(&v.Traits, 60)
	tidyAll(&v.Say, short)
	tidyAll(&v.Avoid, short)
	tidyAll(&v.Never, medium)
	tidyAll(&v.Good, long)

	return nil
}

func (*Voice) uses() []string { return nil }

func (m *More) check(files map[string]string) error {
	if m.Guide == "" {
		return nil
	}

	return has(files, m.Guide, guideFiles)
}

func (m *More) uses() []string {
	if m.Guide == "" {
		return nil
	}

	return []string{m.Guide}
}
