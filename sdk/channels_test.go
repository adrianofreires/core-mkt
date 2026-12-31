package sdk

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestChannelIcon(t *testing.T) {
	for _, one := range []struct {
		id, name string
		want     Icon
	}{
		{"instagram", "", IconInstagram},
		{"google-ads", "", IconGoogleAds},
		{"google_ad", "", IconGoogleAds},
		{"youtube_short", "", IconYouTube},
		{"print", "Impresso", IconPrint},
		{"print", "Gráfica", IconPrint},          // Another word for the same place.
		{"facebook", "Pinterest", IconPinterest}, // The agency made it another place.
		{NewID(), "Instagram Stories", IconInstagram},
		{NewID(), "Google Meu Negócio", IconGoogle},
		{NewID(), "E-mail marketing", IconMail},
		{NewID(), "X", IconX},
		{NewID(), "X (Twitter)", IconX},
		{NewID(), "Banner 3 x 2", IconShare},
		{NewID(), "Meta do mês", IconShare}, // A goal, not the company.
		{NewID(), "Outdoor", IconShare},
		{"other", "", IconShare},
	} {
		if got := ChannelIcon(one.id, one.name); got != one.want {
			t.Errorf("%q called %q has the icon %q, want %q", one.id, one.name, got, one.want)
		}
	}
}

// TestTheBrowserDrawsEveryIcon compares the icons with those of the screens, where an unknown one is only a circle.
func TestTheBrowserDrawsEveryIcon(t *testing.T) {
	source, err := os.ReadFile("../web/ui-kit/icons.tsx")
	if err != nil {
		t.Fatal(err)
	}
	_, list, _ := strings.Cut(string(source), "export const MODULE_ICONS = {")
	list, _, _ = strings.Cut(list, "}")
	drawn := []Icon{}
	for line := range strings.Lines(list) {
		if name, _, found := strings.Cut(strings.TrimSpace(line), ":"); found {
			drawn = append(drawn, Icon(strings.Trim(name, "'")))
		}
	}
	for _, icon := range Icons {
		if !slices.Contains(drawn, icon) {
			t.Errorf("web/ui-kit/icons.tsx does not draw %q", icon)
		}
	}
	for _, one := range channelWords {
		if !slices.Contains(Icons, one.icon) {
			t.Errorf("Icons does not have %q", one.icon)
		}
	}
}
