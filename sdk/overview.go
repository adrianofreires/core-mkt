package sdk

import "context"

// Overview is a page that sums up the records of a kind, such as what the contracts add up to. The Core draws it. Its texts are
// overview (of the link), overview_title, overview_about, and overview_help, after the module and the kind.
type Overview struct {
	// Sees says whether the page exists for the person. For who does not, its address answers 404 and no page leads to it.
	Sees func(tx Tx) bool
	// Read returns the page in a currency, or in the first one when it is empty or has no records.
	Read func(ctx context.Context, tx Tx, currency string) (*Sums, error)
}

// Sums is what an [Overview] shows. Amounts of different currencies are never added, so it has one of them at a time.
type Sums struct {
	Currency string `json:"currency"`
	// Currencies are those that the records have. The page asks for one only when there are more.
	Currencies []string  `json:"currencies"`
	Totals     []Total   `json:"totals"`
	Trend      *Trend    `json:"trend,omitempty"`
	Shares     []Shares  `json:"shares"`
	Waiting    []Waiting `json:"waiting"`
}

// Total is a number, and a line about it.
type Total struct {
	Label  string `json:"label"`
	Amount int64  `json:"amount"`
	About  Notice `json:"about"`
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
	ID    string `json:"id"`
	Title string `json:"title"`
	Of    string `json:"of,omitempty"`
	Why   Notice `json:"why"`
	Tone  Tone   `json:"tone,omitempty"`
	To    string `json:"to"`
	Tab   string `json:"-"`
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
