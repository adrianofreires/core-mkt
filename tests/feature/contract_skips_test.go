package feature_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

func TestAnAdjustmentThatTheAgencyLetsPass(t *testing.T) {
	a := newContractTeam(t)
	client := a.newClient(a.owner, "Aurora")
	contract, first, _ := a.signedContract(client, "Social media", url.Values{"lasts": {"36"}, "adjust": {"fixed"}, "adjust_rate": {"5"}})
	day, next := sdk.AddMonths(first, 12, 0), sdk.AddMonths(first, 24, 0)

	a.open(a.owner, contract+"/asks/unskip").AssertNotFound()
	a.resolve(a.owner, contract, "skip", url.Values{"why": {"other"}}) // Another reason needs words.
	a.open(a.owner, contract+"/asks/unskip").AssertNotFound()
	a.resolve(a.owner, contract, "skip", url.Values{"why": {"keep"}, "note": {"Until the summer"}})
	a.assertWorth(contract, next, 5000_00) // No amount changes.
	starts := func() string {
		t.Helper()
		for _, field := range a.asked(a.owner, contract, "adjust").Fields {
			if field.Name == "start" {
				return field.Value[0]
			}
		}

		return ""
	}
	if start := starts(); start != next {
		t.Errorf("the next one starts on %s, and not on %s", start, next)
	}
	if body := a.open(a.owner, contract+"?tab=term").Body; !strings.Contains(body, "Until the summer") || !strings.Contains(body, day) {
		t.Error("the page does not say what the agency decided")
	}

	// It says that a price did not rise, so it is of who sees the values.
	bia := a.limited("bia", "all")
	a.allow("Team member", "core.parties.read", "contracts.read")
	for _, tab := range []string{"", "?tab=term", "?tab=activity"} {
		if body := a.open(bia, contract+tab).AssertOK().Body; strings.Contains(body, "Until the summer") || strings.Contains(body, "why_keep") || strings.Contains(body, "skipped") {
			t.Errorf("Bia reads the decision in %q", tab)
		}
	}
	a.open(bia, contract+"/asks/skip").AssertNotFound()

	a.resolve(a.owner, contract, "unskip", nil)
	if start := starts(); start != day {
		t.Errorf("after the change is undone, the next one starts on %s, and not on %s", start, day)
	}
	// Both steps stay in the history, and an adjustment closes the matter.
	if body := a.open(a.owner, contract+"?tab=activity").Body; !strings.Contains(body, "activity.skipped") || !strings.Contains(body, "activity.unskipped") {
		t.Error("the history lost a step")
	}
	a.resolve(a.owner, contract, "skip", url.Values{"why": {"client"}})
	a.resolve(a.owner, contract, "adjust", url.Values{"percent": {"5"}, "start": {next}})
	a.assertWorth(contract, next, 5250_00)
	a.open(a.owner, contract+"/asks/unskip").AssertNotFound()
}

func TestThePiecesOfEachService(t *testing.T) {
	a := newContractTeam(t)
	client := a.newClient(a.owner, "Aurora")
	line := func(name string, pieces ...sdk.DealPieces) sdk.DealLine {
		one := monthlyLine(name, 1000_00)
		one.Pieces = pieces

		return one
	}
	contract := a.newContract(client, "Social media", url.Values{"deal": {dealOf(nil,
		line("Posts", sdk.DealPieces{Channel: "instagram", Count: 8, Name: "Hacked"}, sdk.DealPieces{Channel: "tiktok", Count: 4}), line("Stories", sdk.DealPieces{Channel: "instagram", Count: 12}),
	)}})
	body := a.open(a.owner, contract).AssertOK().Body
	if strings.Contains(body, "Hacked") {
		t.Error("the name of a channel came from the browser")
	}
	exported := a.open(a.owner, contract+"/export?format=json&parts=services").Body
	if !strings.Contains(exported, "Instagram 8; TikTok 4") || !strings.Contains(exported, "Instagram 12") {
		t.Errorf("the file says %s", exported)
	}
	for name, pieces := range map[string][]sdk.DealPieces{
		"a channel that does not exist": {{Channel: "carrier-pigeon", Count: 1}}, "none": {{Channel: "instagram", Count: 0}},
		"the same channel twice": {{Channel: "instagram", Count: 1}, {Channel: "instagram", Count: 2}},
	} {
		page := a.sendContract(a.owner, "POST", contractsPath, contractOf(client, name, url.Values{"deal": {dealOf(nil, line("Posts", pieces...))}}))
		if page.Prop[string]("errors.deal") == "" {
			t.Errorf("the contract takes %s", name)
		}
	}
}
