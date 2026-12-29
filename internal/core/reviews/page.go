package reviews

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Page is what the page of a record needs to show its review.
type Page struct {
	Key   string `json:"key"`
	State string `json:"state"`
	// Version is the last one that somebody sent, or 0.
	Version   int        `json:"version"`
	Versions  []Version  `json:"versions"`
	Decisions []Decision `json:"decisions"`
	Reviewers []Reviewer `json:"reviewers"`
	NeedsAll  bool       `json:"needsAll"`
	// Sends, Decides, and Reopens are what the person may do now. OwnWork says that they would decide, but sent it.
	Sends   bool `json:"sends"`
	Decides bool `json:"decides"`
	Reopens bool `json:"reopens"`
	OwnWork bool `json:"ownWork"`
	// Closed says that the record is out of use, so nobody sends or decides.
	Closed  bool         `json:"closed,omitzero"`
	Reasons []sdk.Option `json:"reasons"`
	// Waiting counts the other records that wait for the person, and Next is the first of them.
	Waiting int    `json:"waiting"`
	Next    string `json:"next,omitempty"`
	Tray    *Tray  `json:"tray,omitempty"`
	// Client is nil for a record that never goes to one.
	Client *Outward `json:"client,omitempty"`
}

// Version is one as the page shows it. Draft is only for whoever may send it.
type Version struct {
	Number  int     `json:"number"`
	Draft   bool    `json:"draft,omitzero"`
	By      string  `json:"by"`
	At      string  `json:"at"`
	Caption string  `json:"caption"`
	Note    string  `json:"note,omitempty"`
	Items   []Piece `json:"items"`
}

// Piece is a file or a video of a version.
type Piece struct {
	// ID is that of the file, or the address of the video, so that the browser finds what is the same in two versions.
	ID   string `json:"id"`
	Name string `json:"name"`
	// Kind is image, video, audio, pdf, link, or file for one that the browser only saves.
	Kind string `json:"kind"`
	Size int64  `json:"size,omitzero"`
	// State is checking, ready, refused, or gone.
	State     string `json:"state"`
	Thumbnail string `json:"thumbnail,omitempty"`
	URL       string `json:"url,omitempty"`
	Embed     string `json:"embed,omitempty"`
	Tall      bool   `json:"tall,omitzero"`
}

// Decision is one as the history shows it.
type Decision struct {
	Version     int      `json:"version"`
	By          string   `json:"by"`
	At          string   `json:"at"`
	Kind        string   `json:"kind"`
	Reasons     []string `json:"reasons"`
	Message     string   `json:"message,omitempty"`
	Fingerprint string   `json:"fingerprint"`
}

// Reviewer is who decides.
type Reviewer struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Approved bool   `json:"approved"`
}

// Tray says how the browser sends the files of a version: see [files.Tray].
type Tray struct {
	Key     string   `json:"key"`
	ID      string   `json:"id"`
	Limit   int64    `json:"limit"`
	Accepts []string `json:"accepts"`
	Stored  bool     `json:"stored"`
	Scanned bool     `json:"scanned"`
	Most    int      `json:"most"`
}

// TrayOf returns that of a person.
func TrayOf(ctx context.Context, tx sdk.Tx, store *files.Store) (*Tray, error) {
	raw, who := modules.Core(tx)
	limit, accepts, err := store.Limits(ctx, raw, who)

	return &Tray{
		Key: files.Tray, ID: who.Principal.MembershipID, Limit: limit, Accepts: accepts, Most: maxItems,
		Stored: store.Disk.Files != nil, Scanned: store.Disk.Antivirus != nil,
	}, err
}

// Of returns the review of a record that the person sees.
func (s *Store) Of(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string) (*Page, error) {
	store := s.Files
	of, err := modules.Reviewing(ctx, tx, res, id)
	if err != nil {
		return nil, err
	}
	raw, _, who := modules.Inside(tx)
	me := who.Principal.MembershipID
	page := &Page{Key: res.ListKey(), Versions: []Version{}, Decisions: []Decision{}, Reviewers: []Reviewer{}, NeedsAll: of.NeedsAll, Closed: of.Closed}
	var h *history
	if err := rls.AsSystem(ctx, raw, func() error {
		if h, err = read(ctx, raw, who.Principal.TenantID, res.ListKey(), id); err != nil {
			return err
		}

		return page.fill(ctx, raw, store, who, h, of)
	}); err != nil {
		return nil, err
	}
	if page.Client, err = s.outward(ctx, tx, res, id, h, of); err != nil {
		return nil, err
	}
	waits := page.State == sdk.ReviewWaiting && decides(of, me) && !slices.ContainsFunc(page.Reviewers, func(one Reviewer) bool { return one.ID == me && one.Approved })
	page.Sends = of.Sends && !of.Closed && page.State != sdk.ReviewWithClient && !approved(page.State)
	page.Decides = waits
	page.OwnWork = waits && page.OwnWork && !of.OwnWork
	page.Reopens = (approved(page.State) || page.State == sdk.ReviewChanges) && (decides(of, me) || !of.Closed && who.Principal.CanManageAgency())
	if page.Decides {
		if page.Reasons, err = res.Review.Reasons(ctx, tx); err != nil {
			return nil, err
		}
	}
	if page.Sends {
		if page.Tray, err = TrayOf(ctx, tx, store); err != nil {
			return nil, err
		}
	}
	waiting, err := res.Review.Waiting(ctx, tx)
	waiting = slices.DeleteFunc(waiting, func(one string) bool { return one == id })
	if page.Waiting = len(waiting); page.Waiting > 0 {
		page.Next = "/app/" + res.Path + "/" + waiting[0]
	}

	return page, err
}

func (p *Page) fill(ctx context.Context, tx *sql.Tx, store *files.Store, who modules.Who, h *history, of sdk.Reviewing) error {
	now := h.standing(of)
	p.State, p.Version = now.State, now.Version
	people, ids := slices.Clone(of.Reviewers), []string{}
	for _, v := range h.versions {
		people = append(people, v.author)
		for _, one := range v.items {
			if one.file != "" {
				ids = append(ids, one.file)
			}
		}
	}
	for _, d := range h.decisions {
		people = append(people, d.by)
	}
	names, err := notices.NamesOf(ctx, tx, who.Principal.TenantID, people)
	if err != nil {
		return err
	}
	found, err := store.Look(ctx, tx, who, ids)
	if err != nil {
		return err
	}
	numbers := map[string]int{}
	for _, v := range h.versions {
		numbers[v.id] = v.number
		if !v.sent && !of.Sends {
			continue
		}
		if v.sent && v.number == now.Version {
			p.OwnWork = v.author == who.Principal.MembershipID
		}
		shown := Version{Number: v.number, Draft: !v.sent, By: names[v.author], At: v.at.UTC().Format(time.RFC3339), Caption: v.caption, Note: v.note, Items: []Piece{}}
		for _, one := range v.items {
			shown.Items = append(shown.Items, pieceOf(one, found))
		}
		p.Versions = append(p.Versions, shown)
	}
	for _, d := range h.decisions {
		p.Decisions = append(p.Decisions, Decision{
			Version: numbers[d.version], By: names[d.by], At: d.at.UTC().Format(time.RFC3339), Kind: d.kind, Reasons: d.reasons, Message: d.message, Fingerprint: d.sum,
		})
	}
	for _, one := range of.Reviewers {
		p.Reviewers = append(p.Reviewers, Reviewer{ID: one, Name: names[one], Approved: slices.Contains(now.Approved, one)})
	}

	return nil
}

func pieceOf(one item, found map[string]files.Shown) Piece {
	if one.url != "" {
		video, _ := VideoOf(one.url)

		return Piece{ID: one.url, Name: one.name, Kind: "link", State: "ready", URL: one.url, Embed: video.Embed, Tall: video.Tall}
	}
	f, ok := found[one.file]
	if !ok {
		return Piece{ID: one.file, Name: one.name, Kind: "file", State: "gone"}
	}

	return Piece{ID: one.file, Name: one.name, Kind: cmp.Or(f.Opens, "file"), Size: f.Size, State: f.State, Thumbnail: f.Thumbnail}
}

// Covers returns a small image of each record that has one: that of the last version that somebody sent. The person sees
// the records: the caller has read them as the person.
func Covers(ctx context.Context, tx sdk.Tx, store *files.Store, key string, records ...string) (map[string]string, error) {
	covers := map[string]string{}
	if len(records) == 0 {
		return covers, nil
	}
	raw, _, who := modules.Inside(tx)
	err := rls.AsSystem(ctx, raw, func() error {
		type first struct{ record, file string }
		rows, err := raw.QueryContext(ctx, `
			SELECT DISTINCT ON (v.record_id) v.record_id::text, i.attachment_id::text
			FROM core.review_versions v JOIN core.review_items i ON i.tenant_id = v.tenant_id AND i.version_id = v.id
			WHERE v.tenant_id = $1 AND v.record_key = $2 AND v.record_id = ANY($3::uuid[]) AND v.sent_at IS NOT NULL AND i.attachment_id IS NOT NULL
				AND NOT EXISTS (SELECT 1 FROM core.review_versions n
					WHERE n.tenant_id = v.tenant_id AND n.record_key = v.record_key AND n.record_id = v.record_id AND n.sent_at IS NOT NULL AND n.number > v.number)
			ORDER BY v.record_id, i.position`, who.Principal.TenantID, key, records)
		firsts, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *first) error { return row.Scan(&one.record, &one.file) })
		if err != nil {
			return err
		}
		ids := []string{}
		for _, one := range firsts {
			ids = append(ids, one.file)
		}
		found, err := store.Look(ctx, raw, who, ids)
		for _, one := range firsts {
			if small := found[one.file].Thumbnail; small != "" {
				covers[one.record] = small
			}
		}

		return err
	})

	return covers, err
}
