package reviews

import (
	"encoding/json"
	"os"
	"testing"
)

func TestTheAddressesOfVideos(t *testing.T) {
	file, err := os.ReadFile("../../../web/ui-kit/testdata/videos.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		From, URL, Embed, Site string
		Tall                   bool
	}
	if err := json.Unmarshal(file, &cases); err != nil {
		t.Fatal(err)
	}
	for _, one := range cases {
		got, ok := VideoOf(one.From)
		if want := (Video{URL: one.URL, Embed: one.Embed, Site: one.Site, Tall: one.Tall}); got != want || ok != (one.URL != "") {
			t.Errorf("VideoOf(%q) = %+v, %v, want %+v", one.From, got, ok, want)
		}
	}
}
