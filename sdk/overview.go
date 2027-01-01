package sdk

import (
	"context"
	"net/url"
)

// Overview is a page that sums up the records of a kind, such as what the contracts add up to. The Core draws it. Its texts are
// overview_title, overview_about, and overview_help, after the module and the kind, and overview for the link of a list.
type Overview struct {
	// Sees says whether the page exists for the person. For who does not, its address answers 404 and no page leads to it.
	Sees func(tx Tx) bool
	// Read returns the page. A currency or a choice that does not exist becomes the usual one, because both come from an address.
	Read func(ctx context.Context, tx Tx, q SumsQuery) (*Sums, error)
	// First makes the page the first one of the module in the menu, before its lists, for whoever has this permission and sees
	// the whole agency. Sees still decides. It needs a second kind of record [Resource.Under] this one.
	First string
}

// SumsQuery is what the person chose in an [Overview].
type SumsQuery struct {
	Currency string
	// Values has the values of [Sums.Choices] and [Statement.Ways], by their names.
	Values map[string]string
}

// Sums is what an [Overview] shows. Amounts of different currencies are never added, so it has one of them at a time.
type Sums struct {
	Currency string `json:"currency"`
	// Currencies are those that the records have. The page asks for one only when there are more.
	Currencies []string `json:"currencies"`
	// Start takes the place of the whole page while there is nothing to add up.
	Start *Say `json:"start,omitempty"`
	// Choices change what the page adds up, such as a month.
	Choices []SumsChoice `json:"choices,omitempty"`
	// Says is what matters now, in sentences, the most important first.
	Says   []Say   `json:"says,omitempty"`
	Totals []Total `json:"totals"`
	// Note is about the totals.
	Note       *Notice     `json:"note,omitempty"`
	Statements []Statement `json:"statements,omitempty"`
	Trend      *Trend      `json:"trend,omitempty"`
	Shares     []Shares    `json:"shares"`
	Waiting    []Waiting   `json:"waiting"`
	// WaitingLabel is the title of Waiting in place of the one of the Core, and WaitingNote a line under it.
	WaitingLabel string  `json:"waiting_label,omitempty"`
	WaitingNote  *Notice `json:"waiting_note,omitempty"`
}

// SumsChoice is something that the person chooses in an [Overview]. The first option is the usual one, and its value is empty.
type SumsChoice struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Options []Option `json:"options"`
	Value   string   `json:"value"`
	// Buttons shows the options of a [Report] side by side, for a few short ones.
	Buttons bool `json:"buttons,omitempty"`
}

// Go is a link to records: to a list of a kind of the module with filters, or to the page New. An empty Kind is that of the page.
type Go struct {
	Label Notice `json:"label"`
	Kind  string `json:"-"`
	// List is the name of a [SideList] of that kind, or empty.
	List  string     `json:"-"`
	New   bool       `json:"-"`
	Query url.Values `json:"-"`
	// Href is filled by the Core.
	Href string `json:"href"`
}

// Say is a sentence, and where it leads.
type Say struct {
	Text Notice `json:"text"`
	Tone Tone   `json:"tone,omitempty"`
	Go   *Go    `json:"go,omitempty"`
}

// Statement is a sum that a person can follow line by line, such as a profit. The lines have to add up to the last one.
type Statement struct {
	Label Notice `json:"label"`
	// Ways are other ways of doing the same sum.
	Ways  *SumsChoice `json:"ways,omitempty"`
	About *Notice     `json:"about,omitempty"`
	Lines []SumLine   `json:"lines"`
	// Why explains something about the sum, with lines of its own.
	Why *Statement `json:"why,omitempty"`
	// Aside puts it in the narrow column.
	Aside bool `json:"aside,omitempty"`
}

// SumLine is a line of a [Statement]. Label is the key of a name, and Text a name that is data.
type SumLine struct {
	Label  *Notice `json:"label,omitempty"`
	Text   string  `json:"text,omitempty"`
	About  *Notice `json:"about,omitempty"`
	Amount int64   `json:"amount"`
	// Less says that the amount, which has no sign, leaves the sum. Signed shows the sign of the amount itself.
	Less   bool `json:"less,omitempty"`
	Signed bool `json:"signed,omitempty"`
	// Part says that the line only details the one before it, and Strong that it is a sum.
	Part   bool `json:"part,omitempty"`
	Strong bool `json:"strong,omitempty"`
	Go     *Go  `json:"go,omitempty"`
}

// Total is a number, and a line about it.
type Total struct {
	Label  string `json:"label"`
	Amount int64  `json:"amount"`
	About  Notice `json:"about"`
	Tone   Tone   `json:"tone,omitempty"`
	// Go opens the records of the number, or is nil.
	Go *Go `json:"go,omitempty"`
}

// Trend is an amount at the end of each month, and what changed it between the first one and the last one.
type Trend struct {
	Label  string      `json:"label"`
	Points []Point     `json:"points"`
	Steps  []TrendStep `json:"steps"`
}

// Point is an amount on a day.
type Point struct {
	Day    string `json:"day"`
	Amount int64  `json:"amount"`
}

// TrendStep is why an amount changed. Amount is negative when it went down.
type TrendStep struct {
	Label  string `json:"label"`
	Amount int64  `json:"amount"`
}

// Shares says who an amount comes from, the greatest first. Note may be empty.
type Shares struct {
	Label string    `json:"label"`
	Parts []Portion `json:"parts"`
	Note  *Notice   `json:"note,omitempty"`
}

// Portion is one of the [Shares]. Label is the key of a name, and Text a name that is data.
type Portion struct {
	Label   string `json:"label,omitempty"`
	Text    string `json:"text,omitempty"`
	Amount  int64  `json:"amount"`
	Percent int    `json:"percent"`
}

// Waiting is a record that needs a decision. To is what the person would do, on the tab Tab of its page.
type Waiting struct {
	// Kind is that of the record in the module. An empty one is that of the page.
	Kind  string `json:"-"`
	ID    string `json:"id"`
	Title string `json:"title"`
	Of    string `json:"of,omitempty"`
	Why   Notice `json:"why"`
	Tone  Tone   `json:"tone,omitempty"`
	// Amount has the sign of what the record changes, or is nil.
	Amount *int64 `json:"amount,omitempty"`
	To     string `json:"to"`
	Tab    string `json:"-"`
	// Href is filled by the Core.
	Href string `json:"href"`
}

// PortionsOf turns amounts by name into [Shares.Parts]: the greatest most of them, and the others together. The caller sorts
// them.
func PortionsOf(parts []Portion, most int) []Portion {
	var total int64
	for _, part := range parts {
		total += part.Amount
	}
	if total <= 0 {
		return []Portion{}
	}
	if len(parts) > most+1 {
		others := Portion{Label: "core.overview.others"}
		for _, part := range parts[most:] {
			others.Amount += part.Amount
		}
		parts = append(parts[:most:most], others)
	}
	for i := range parts {
		parts[i].Percent = int((parts[i].Amount*200 + total) / (2 * total))
	}

	return parts
}
