package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/channels"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/sdk"
)

const portalChannels = portalCompany + "/channels"

// publishes adds a channel to a client, as somebody of the team.
func (a *agencyTeam) publishes(browser *laraveltest.Client, client string, sent map[string]any) *webtest.Response {
	a.t.Helper()

	return a.sendFrom(browser, client+"/channels", http.MethodPost, client+"/channels", sent)
}

func (a *agencyTeam) channelsOf(browser *laraveltest.Client, client string) []channels.Channel {
	a.t.Helper()

	return a.open(browser, client+"/channels").AssertInertia("Client").Prop[[]channels.Channel]("channels")
}

// channelsOut is what a contact sees, which is nothing at all without channels.
func (a *agencyTeam) channelsOut(browser *laraveltest.Client) *channels.Page {
	a.t.Helper()

	return a.open(browser, portalCompany).AssertInertia("PortalCompany").Prop[*channels.Page]("channels")
}

func channelNames(all []channels.Channel) string {
	names := []string{}
	for _, one := range all {
		names = append(names, one.Name)
	}

	return strings.Join(names, ", ")
}

func TestTheChannelsOfAClient(t *testing.T) {
	a := newTeam(t)
	client, other := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	field := a.newField("core.channel", "Followers", custom.Text, nil)
	a.open(a.owner, client+"/channels/new").AssertProp("editing.channel", nil).AssertProp("editing.networks.0.name", "Instagram").AssertProp("editing.networks.0.icon", "instagram").AssertSee("Followers")
	a.publishes(a.owner, client, map[string]any{"name": "Instagram", "url": "@aurora", "about": "Main shop", "custom": map[string][]string{field.Input(): {"900"}}}).
		AssertPropMissing("errors.url").AssertProp("status", "The channel was saved.")
	a.publishes(a.owner, client, map[string]any{"name": "My marketplace", "url": "shop.example/aurora"}).AssertPropMissing("errors.url")

	all := a.channelsOf(a.owner, client)
	if channelNames(all) != "Instagram, My marketplace" {
		t.Fatalf("the channels are %+v", all)
	}
	insta := all[0]
	if insta.URL != "https://www.instagram.com/aurora" || insta.Icon != sdk.IconInstagram || insta.About != "Main shop" || insta.InPortal || insta.FromClient || len(insta.Custom) != 1 || insta.Custom[0].Cell.Text != "900" {
		t.Errorf("the channel is %+v", insta)
	}
	if all[1].URL != "https://shop.example/aurora" || len(all[1].Custom) != 0 {
		t.Errorf("the other one is %+v", all[1])
	}

	// What is wrong stops there.
	a.publishes(a.owner, client, map[string]any{"name": "", "url": "javascript:alert(1)"}).AssertProp("errors.name", "Fill in this field.").
		AssertProp("errors.url", "This is not an address. Open the page and copy its address.")
	a.publishes(a.owner, client, map[string]any{"name": "WhatsApp", "url": "99999-0000"}).AssertProp("errors.url", "Start the number with + and the code of the country, or paste the link.")
	a.publishes(a.owner, client, map[string]any{"name": "Shop", "url": "https://www.instagram.com/AURORA/"}).AssertProp("errors.url", "Instagram already has this address.")

	// A change counts only over what the person saw.
	path := client + "/channels/" + insta.ID
	change := func(client string, revision int, address string) *webtest.Response {
		return a.sendFrom(a.owner, client+"/channels", http.MethodPut, client+"/channels/"+insta.ID, map[string]any{"name": "Instagram", "url": address, "revision": revision, "custom": map[string][]string{field.Input(): {"1000"}}})
	}
	a.open(a.owner, path).AssertProp("editing.channel.id", insta.ID)
	change(client, 1, "@aurora.new").AssertPropMissing("errors.form")
	change(client, 1, "@aurora.old").AssertProp("errors.form", "This channel changed meanwhile. Close the form and look at it again.")
	change(other, 2, "@aurora.old").AssertNotFound()
	a.open(a.owner, other+"/channels/"+insta.ID).AssertNotFound()
	if now := a.channelsOf(a.owner, client)[0]; now.URL != "https://www.instagram.com/aurora.new" || now.Revision != 2 || now.About != "" || now.Custom[0].Cell.Text != "1000" {
		t.Errorf("the channel is %+v", now)
	}

	a.sendFrom(a.owner, other+"/channels", http.MethodDelete, other+"/channels/"+insta.ID, nil).AssertNotFound()
	a.sendFrom(a.owner, client+"/channels", http.MethodDelete, path, nil).AssertProp("status", "The channel was deleted.")
	if left := channelNames(a.channelsOf(a.owner, client)); left != "My marketplace" {
		t.Errorf("there is still %s", left)
	}
	if n := countRows(t, a.domain, `SELECT count(*) FROM core.custom_values WHERE record_key = 'core.channel'`); n != 0 {
		t.Errorf("%d values of the deleted channel are still there", n)
	}
	// The history has the values, and the audit trail, which nobody can erase, only the name of the field.
	a.open(a.owner, client+"/history").AssertSee("instagram.com/aurora.new").AssertSee("Main shop")
	if n := countRows(t, a.domain, `SELECT count(*) FROM core.audit_logs WHERE diff_redacted::text LIKE '%aurora.new%'`); n != 0 {
		t.Error("the audit trail has the address")
	}

	// While the server keeps the portal closed, nothing says that there is one.
	a.open(a.owner, client+"/channels").AssertPropMissing("channelsOut")
	a.sendJSON(a.owner, http.MethodPut, client+"/channel-filling", map[string]any{"on": true}).AssertNotFound()
}

func TestWhoChangesTheChannels(t *testing.T) {
	a := newTeam(t)
	ours, theirs := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	a.publishes(a.owner, ours, map[string]any{"name": "Instagram", "url": "@aurora"}).AssertPropMissing("errors.url")
	a.publishes(a.owner, theirs, map[string]any{"name": "Instagram", "url": "@boreal"}).AssertPropMissing("errors.url")
	bia := a.limited("bia", "assigned_accounts")
	a.allowMembers("core.parties.read")
	a.put(a.owner, ours+"/team", url.Values{"team[]": {a.member("bia")}}).AssertPropMissing("errors.form")

	one := a.channelsOf(bia, ours)[0]
	a.publishes(bia, ours, map[string]any{"name": "TikTok", "url": "@aurora"}).AssertStatus(http.StatusForbidden)
	a.sendJSON(bia, http.MethodDelete, ours+"/channels/"+one.ID, nil).AssertStatus(http.StatusForbidden)
	a.open(bia, theirs+"/channels").AssertNotFound()

	a.allowMembers("core.parties.read", "core.parties.write")
	a.publishes(bia, ours, map[string]any{"name": "TikTok", "url": "@aurora"}).AssertPropMissing("errors.url")
	a.publishes(bia, theirs, map[string]any{"name": "TikTok", "url": "@boreal"}).AssertNotFound()
	if got := channelNames(a.channelsOf(a.owner, theirs)); got != "Instagram" {
		t.Errorf("the other client has %s", got)
	}
}

func TestTheClientFillsInTheChannels(t *testing.T) {
	a := newCompanyTeam(t)
	shown := a.newField("core.channel", "Opening hours", custom.Text, nil)
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/fields/"+shown.ID, map[string]any{"on": true}).AssertPropMissing("errors.form")
	hidden := a.newField("core.channel", "Budget", custom.Text, nil)
	client, other := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	bia := a.limited("bia", "assigned_accounts")
	a.allowMembers("core.parties.read", "core.parties.write")
	a.put(a.owner, client+"/team", url.Values{"team[]": {a.member("bia")}}).AssertPropMissing("errors.form")
	marina, contact := a.checks(client, "Marina")
	outsider, _ := a.contact(client, "Olga") // Only the brand.
	fill := func(client string, on bool) {
		a.sendFrom(a.owner, client+"/channels", http.MethodPut, client+"/channel-filling", map[string]any{"on": on}).AssertPropMissing("errors.form").AssertProp("channelsOut.fills", on)
	}
	write := func(method, path string, sent map[string]any) *webtest.Response {
		return a.sendFrom(marina, portalCompany, method, portalChannels+path, sent)
	}

	// Everything starts internal, and nothing says that there is something.
	a.publishes(a.owner, client, map[string]any{"name": "Instagram", "url": "@aurora", "custom": map[string][]string{shown.Input(): {"9 to 5"}, hidden.Input(): {"Secret 40"}}}).AssertPropMissing("errors.url")
	a.publishes(a.owner, client, map[string]any{"name": "Secret blog", "url": "secret.example"}).AssertPropMissing("errors.url")
	a.publishes(a.owner, other, map[string]any{"name": "Boreal blog", "url": "boreal.example", "inPortal": true}).AssertPropMissing("errors.url")
	if page := a.channelsOut(marina); page != nil {
		t.Fatalf("the client sees %+v", page)
	}
	all := a.channelsOf(a.owner, client)
	insta, blog := all[0], all[1]
	a.sendFrom(a.owner, client+"/channels", http.MethodPut, client+"/channels/"+insta.ID+"/portal", map[string]any{"on": true}).AssertProp("status", "The client sees the channel in the portal.")
	a.open(marina, portalCompany).AssertDontSee("Secret").AssertDontSee("Budget").AssertDontSee(blog.ID).AssertDontSee("Boreal")
	page := a.channelsOut(marina)
	if page == nil || channelNames(page.Channels) != "Instagram" || page.Fills || len(page.Networks) != 0 || len(page.Custom) != 0 || len(page.Channels[0].Custom) != 1 || page.Channels[0].Custom[0].Cell.Text != "9 to 5" {
		t.Fatalf("the client sees %+v", page)
	}

	// Seeing is not writing.
	refused := func(who string, browser *laraveltest.Client) {
		t.Helper()
		for path, method := range map[string]string{"": http.MethodPost, "/" + insta.ID: http.MethodPut, "/" + insta.ID + "?delete": http.MethodDelete} {
			path, _, _ = strings.Cut(path, "?")
			if got := a.inPortal(browser, method, portalChannels+path, map[string]any{"name": "X", "url": "x.example", "revision": 2}); got.Status != http.StatusNotFound {
				t.Errorf("%s: %s %s answers %d", who, method, path, got.Status)
			}
		}
	}
	refused("only sees them", marina)
	fill(client, true)
	refused("without the area", outsider)
	viewer := a.previews(a.owner, client, idIn(contact))
	if got := a.channelsOut(viewer); got == nil || !got.Fills {
		t.Errorf("the preview shows %+v", got)
	}
	a.inPortal(viewer, http.MethodPost, portalChannels, map[string]any{"name": "X", "url": "x.example"})
	if n := countRows(t, a.domain, `SELECT count(*) FROM core.client_channels`); n != 3 {
		t.Errorf("a preview wrote: there are %d channels", n)
	}

	a.relay()
	a.clear(a.owner)
	a.clear(bia)
	write(http.MethodPost, "", map[string]any{"name": "TikTok", "url": "aurora"}).AssertProp("errors.url", "Write @ before the name of the profile, or paste its address.")
	write(http.MethodPost, "", map[string]any{"name": "TikTok", "url": "@aurora", "inPortal": false, "custom": map[string][]string{shown.Input(): {"8 to 6"}, hidden.Input(): {"1"}}}).
		AssertPropMissing("errors.url").AssertProp("status", "Saved. The agency already sees the channel.")
	// Nothing tells that the agency has one that the client does not see.
	write(http.MethodPost, "", map[string]any{"name": "Our blog", "url": "secret.example"}).AssertPropMissing("errors.url")
	write(http.MethodPost, "", map[string]any{"name": "Other", "url": "https://www.instagram.com/aurora"}).AssertProp("errors.url", "Instagram already has this address.")
	page = a.channelsOut(marina)
	if channelNames(page.Channels) != "Instagram, Our blog, TikTok" || !page.Fills || len(page.Networks) == 0 || len(page.Custom[""]) != 1 || len(page.Custom[insta.ID]) != 1 {
		t.Fatalf("the client sees %+v", page)
	}
	tiktok := page.Channels[2]
	if !tiktok.InPortal || !tiktok.FromClient || tiktok.Custom[0].Cell.Text != "8 to 6" {
		t.Errorf("the client added %+v", tiktok)
	}

	// They change what the agency shows, but delete only what is theirs, and never reach the rest.
	write(http.MethodPut, "/"+insta.ID, map[string]any{"name": "Instagram", "url": "@aurora.cafe", "revision": page.Channels[0].Revision, "custom": map[string][]string{shown.Input(): {"24 hours"}}}).AssertPropMissing("errors.form")
	write(http.MethodDelete, "/"+insta.ID, nil).AssertNotFound()
	for _, id := range []string{blog.ID, a.channelsOf(a.owner, other)[0].ID, sdk.NewID(), "x"} {
		write(http.MethodPut, "/"+id, map[string]any{"name": "X", "url": "x.example", "revision": 1}).AssertNotFound()
		write(http.MethodDelete, "/"+id, nil).AssertNotFound()
	}
	write(http.MethodDelete, "/"+tiktok.ID, nil).AssertProp("status", "The channel was deleted.")
	now := a.channelsOf(a.owner, client)
	if channelNames(now) != "Instagram, Our blog, Secret blog" || now[0].URL != "https://www.instagram.com/aurora.cafe" || now[0].FromClient || len(now[0].Custom) != 2 {
		t.Errorf("the team sees %+v", now)
	}

	// Whoever takes care of the client hears of it, and the history says who it was.
	a.relay()
	if got := a.received(bia); len(got) != 1 || got[0].Kind != notices.ChannelsChanged || got[0].Title != "Aurora" || !strings.HasSuffix(got[0].Path, "/channels") {
		t.Errorf("the team hears %+v", got)
	}
	a.assertNotices(a.owner)
	a.open(a.owner, client+"/history").AssertSee("Marina").AssertSee("channel_shown").AssertSee("channels_opened").AssertSee("instagram.com/aurora.cafe")

	// The team takes it back at once.
	a.sendFrom(a.owner, client+"/channels", http.MethodPut, client+"/channels/"+insta.ID+"/portal", map[string]any{"on": false}).AssertPropMissing("errors.form")
	if got := channelNames(a.channelsOut(marina).Channels); got != "Our blog" {
		t.Errorf("the client still sees %s", got)
	}
	fill(client, false)
	refused("the agency closed it", marina)
	a.opens("company", false)
	a.open(marina, portalCompany).AssertNotFound()
	refused("the area is off", marina)
}

func TestHowManyChannelsAClientHas(t *testing.T) {
	a := newTeam(t)
	client := a.newClient(a.owner, "Aurora")
	a.publishes(a.owner, client, map[string]any{"name": "First", "url": "first.example"}).AssertPropMissing("errors.url")
	exec := `INSERT INTO core.client_channels (id, tenant_id, party_id, name, url)
		SELECT gen_random_uuid(), tenant_id, party_id, 'N' || n, 'https://' || n || '.example' FROM core.client_channels, generate_series(2, 60) n`
	if _, err := a.admin().Exec(exec); err != nil {
		t.Fatal(err)
	}
	a.publishes(a.owner, client, map[string]any{"name": "Last", "url": "last.example"}).AssertProp("errors.form", fmt.Sprintf("A client has %d channels at most.", 60))
	if all := a.channelsOf(a.owner, client); len(all) != 60 || slices.ContainsFunc(all, func(one channels.Channel) bool { return one.Name == "Last" }) {
		t.Errorf("there are %d", len(all))
	}
}
