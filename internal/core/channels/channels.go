// Package channels keeps where each client publishes, such as its Instagram and its blog, with the address of each one (EM-143).
//
// The policies show core.client_channels to nobody. [Store] first asks the database, as the person, whether they see the client,
// and [Outside] whether the contact sees the data of the company. Only then they read or write as the system.
package channels

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Kind is the kind of record, whose custom fields have the key core.channel.
const Kind = "channel"

const (
	maxName  = 60
	maxAbout = 200
	// most is how many a client has. Each page shows all of them.
	most = 60
)

// Resource gives the channels their custom fields, and nothing else: they are a part of the client.
func Resource() *modules.Resource {
	return &modules.Resource{
		Module: modules.CoreID, Registers: true, Unlisted: true, Allow: (*auth.Principal).CanSeeClients,
		Area: auth.AreaCompany, On: func() bool { return true },
		Resource: sdk.Resource{
			Kind: Kind, Path: "channels", Icon: sdk.IconShare, Read: "core.parties.read", Write: "core.parties.write",
			// Only so that no custom field takes the name of one of these.
			Form: func(context.Context, sdk.Tx, sdk.Target) (fields []sdk.Field, err error) {
				for _, name := range []string{"name", "url", "about"} {
					fields = append(fields, sdk.Field{Name: name, Label: "core.channel." + name})
				}

				return fields, nil
			},
		},
	}
}

// Network is a place that the form offers. Any other has the name that the person writes.
type Network struct {
	Name string   `json:"name"`
	Icon sdk.Icon `json:"icon"`
	// Handles says that @name is enough to find a profile there.
	Handles bool `json:"handles"`
}

// Networks are those that the form offers, in its order. Their names are the same in every language.
func Networks() []Network {
	all := []Network{}
	for _, name := range []string{
		"Instagram", "Facebook", "TikTok", "YouTube", "LinkedIn", "WhatsApp", "Google Maps", "Pinterest", "Threads", "X", "Telegram", "Spotify", "Blog",
	} {
		icon := sdk.ChannelIcon("", name)
		all = append(all, Network{name, icon, profiles[icon] != ""})
	}

	return all
}

// Channel is a place where a client publishes.
type Channel struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Icon  sdk.Icon `json:"icon"`
	URL   string   `json:"url"`
	About string   `json:"about"`
	// InPortal says that the client sees it.
	InPortal bool `json:"inPortal"`
	// FromClient says that a contact wrote it in the portal.
	FromClient bool              `json:"fromClient"`
	Revision   int               `json:"revision"`
	Custom     []sdk.CustomValue `json:"custom"`
}

// Params is what a form sends. Revision is the one that the person saw.
type Params struct {
	Name, URL, About string
	// InPortal counts only for the team.
	InPortal bool
	Revision int
}

// ErrChanged says that somebody else changed or deleted the channel meanwhile.
var ErrChanged = &sdk.FieldError{Field: "form", Key: "core.channel.changed_meanwhile"}

// profiles are where the name of a person or of a company opens its page.
var profiles = map[sdk.Icon]string{
	sdk.IconInstagram: "https://www.instagram.com/",
	sdk.IconFacebook:  "https://www.facebook.com/",
	sdk.IconTikTok:    "https://www.tiktok.com/@",
	sdk.IconYouTube:   "https://www.youtube.com/@",
	sdk.IconPinterest: "https://www.pinterest.com/",
	sdk.IconThreads:   "https://www.threads.com/@",
	sdk.IconX:         "https://x.com/",
	sdk.IconTelegram:  "https://t.me/",
}

var (
	handleRe = regexp.MustCompile(`^@[\p{L}\p{N}._-]+$`)
	phoneRe  = regexp.MustCompile(`^\+[0-9 ().-]+$`)
)

// addressOf turns what somebody wrote into an address: @name becomes the profile on that network, and a number with the code of
// its country a conversation on WhatsApp.
func addressOf(name, text string) string {
	text = strings.TrimSpace(text)
	icon := sdk.ChannelIcon("", name)
	if handleRe.MatchString(text) {
		if start := profiles[icon]; start != "" {
			return start + url.PathEscape(text[1:])
		}

		return text // No page opens with it.
	}
	if icon == sdk.IconWhatsApp && phoneRe.MatchString(text) {
		digits := strings.Map(func(r rune) rune {
			if r < '0' || r > '9' {
				return -1
			}

			return r
		}, text)
		if len(digits) >= 8 && len(digits) <= 15 { // As E.164.
			return "https://wa.me/" + digits
		}

		return text
	}

	return clients.CleanWebsite(text)
}

func (params Params) clean() Params {
	params.Name, params.About = strings.Join(strings.Fields(params.Name), " "), strings.TrimSpace(params.About)
	params.URL = addressOf(params.Name, params.URL)

	return params
}

// check returns what is wrong with a clean form.
func (params Params) check() []modules.Invalid {
	wrong := []modules.Invalid{}
	long := func(field, text string, limit int) {
		switch {
		case strings.ContainsRune(text, 0): // The database keeps no text with it.
			wrong = append(wrong, modules.Invalid{Field: field, Key: "core.form.characters"})
		case utf8.RuneCountInString(text) > limit:
			wrong = append(wrong, modules.Invalid{Field: field, Key: "core.form.too_long", Values: map[string]any{"max": limit}})
		}
	}
	if params.Name == "" {
		wrong = append(wrong, modules.Invalid{Field: "name", Key: "core.form.required"})
	}
	long("name", params.Name, maxName)
	switch {
	case params.URL == "":
		wrong = append(wrong, modules.Invalid{Field: "url", Key: "core.form.required"})
	case !clients.IsWebsite(params.URL):
		key := "core.channel.url_invalid"
		switch icon := sdk.ChannelIcon("", params.Name); {
		case icon == sdk.IconWhatsApp:
			key = "core.channel.phone_invalid"
		case profiles[icon] != "":
			key = "core.channel.handle_invalid"
		}
		wrong = append(wrong, modules.Invalid{Field: "url", Key: key})
	}
	long("about", params.About, maxAbout)

	return wrong
}

// said is how the history tells a channel.
func said(name, address, about string) string {
	text := name + ": " + address
	if about != "" {
		text += " (" + about + ")"
	}

	return text
}

// book reads and writes the channels of one client, which the caller has checked that the person reaches.
type book struct {
	tx     *sql.Tx
	who    modules.Who
	client string
	// outward is for a contact, who reaches only what the client sees.
	outward bool
}

func (b book) tenant() string { return b.who.Principal.TenantID }

func (b book) system(ctx context.Context, fn func() error) error { return rls.AsSystem(ctx, b.tx, fn) }

// list returns them by name.
func (b book) list(ctx context.Context) (all []Channel, err error) {
	err = b.system(ctx, func() error {
		rows, err := b.tx.QueryContext(ctx, `
			SELECT id::text, name, url, about, in_portal, from_client, revision FROM core.client_channels
			WHERE tenant_id = $1 AND party_id = $2 AND (in_portal OR NOT $3) ORDER BY LOWER(name), LOWER(about), id`, b.tenant(), b.client, b.outward)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, c *Channel) error {
			return row.Scan(&c.ID, &c.Name, &c.URL, &c.About, &c.InPortal, &c.FromClient, &c.Revision)
		})

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("channels: list: %w", err)
	}
	for i := range all {
		all[i].Icon, all[i].Custom = sdk.ChannelIcon("", all[i].Name), []sdk.CustomValue{}
	}

	return append([]Channel{}, all...), nil
}

// fills reports whether the contacts of the client may write them.
func (b book) fills(ctx context.Context) (on bool, err error) {
	err = b.system(ctx, func() error {
		return b.tx.QueryRowContext(ctx, `SELECT fills_channels FROM core.parties WHERE tenant_id = $1 AND id = $2`, b.tenant(), b.client).Scan(&on)
	})

	return on, err
}

// hold makes the changes to the channels of a client wait for each other, and finds one of them.
func (b book) hold(ctx context.Context, id string) (*Channel, error) {
	if _, err := b.tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('core.client_channels:' || $1::text, 0))`, b.client); err != nil {
		return nil, err
	}
	if id == "" {
		return &Channel{}, nil
	}
	all, err := b.list(ctx)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].ID == id {
			return &all[i], nil
		}
	}

	return nil, sdk.ErrNotFound
}

// save creates a channel, without an ID, or changes one. It returns its ID, or what is wrong with the form.
func (b book) save(ctx context.Context, id string, params Params) (string, []modules.Invalid, error) {
	before, err := b.hold(ctx, id)
	if err != nil {
		return "", nil, err
	}
	params = params.clean()
	wrong := params.check()
	all, err := b.list(ctx)
	if err != nil {
		return "", nil, err
	}
	// A contact never learns that the agency has one that they do not see: then there are two, and the team sees both.
	for _, other := range all {
		if other.ID != id && len(wrong) == 0 && strings.EqualFold(strings.TrimSuffix(other.URL, "/"), strings.TrimSuffix(params.URL, "/")) {
			wrong = append(wrong, modules.Invalid{Field: "url", Key: "core.channel.url_taken", Values: map[string]any{"name": other.Name}})
		}
	}
	if id == "" && len(all) >= most {
		wrong = append(wrong, modules.Invalid{Field: "form", Key: "core.channel.too_many", Values: map[string]any{"max": most}})
	}
	if len(wrong) > 0 {
		return "", wrong, nil
	}
	if b.outward {
		params.InPortal = true
	}
	if id != "" && before.Revision != params.Revision {
		return "", nil, ErrChanged
	}
	from, to := "", said(params.Name, params.URL, params.About)
	fresh := id == ""
	if fresh {
		id = sdk.NewID()
	} else {
		from = said(before.Name, before.URL, before.About)
	}
	if err := b.system(ctx, func() error {
		_, err := b.tx.ExecContext(ctx, `
			INSERT INTO core.client_channels (id, tenant_id, party_id, name, url, about, in_portal, from_client) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, url = EXCLUDED.url, about = EXCLUDED.about, in_portal = EXCLUDED.in_portal,
				revision = client_channels.revision + 1, updated_at = NOW()`,
			id, b.tenant(), b.client, params.Name, params.URL, params.About, params.InPortal, b.outward)

		return err
	}); err != nil {
		return "", nil, fmt.Errorf("channels: save: %w", err)
	}
	if err := b.record(ctx, from, to); err != nil {
		return "", nil, err
	}

	return id, nil, b.crossed(ctx, before.InPortal, params.InPortal)
}

// remove deletes a channel, whose values stay only in the history of the client.
func (b book) remove(ctx context.Context, before *Channel) error {
	if err := b.system(ctx, func() error {
		_, err := b.tx.ExecContext(ctx, `DELETE FROM core.client_channels WHERE tenant_id = $1 AND id = $2`, b.tenant(), before.ID)

		return err
	}); err != nil {
		return fmt.Errorf("channels: remove: %w", err)
	}

	return errors.Join(b.forget(ctx, before.ID), b.record(ctx, said(before.Name, before.URL, before.About), ""))
}
