package projects

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The screens show the key when a text is missing, and no compiler notices it.
func TestEveryTextExistsInEveryLanguage(t *testing.T) {
	named := map[string]bool{}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	keyRe := regexp.MustCompile(`"(projects\.[a-z_]+\.[a-z_]*[a-z])"`)
	for _, file := range files {
		code, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range keyRe.FindAllStringSubmatch(string(code), -1) {
			named[match[1]] = true
		}
	}
	// These are composed in the code.
	for area, names := range map[string]string{
		"activity": `created copied edited status_changed team_changed person_added person_removed task_created task_added task_finished
			task_reopened task_deleted link_added link_removed list_add list_rename list_remove list_restore item_add items_add item_edit
			item_check item_uncheck item_remove item_restore changed_name changed_title changed_description changed_client changed_status
			changed_task_status changed_start changed_due changed_hours changed_lead changed_team changed_tags changed_settings
			part_added parts_added part_from part_out part_left part_into
			part_joined part_deleted changed_relation changed_priority changed_people changed_followers changed_everyone
			stage_added stage_deleted changed_stage changed_stage_name changed_stage_about changed_stage_color changed_stage_start changed_stage_due changed_pieces changed_air
			task_cancelled cancel_why`,
		"priority":  strings.Join(priorities, " "),
		"tabs":      strings.Join(tabs, " "),
		"task":      "about_mine about_following about_all",
		"task_time": "late today week later undated done cancelled",
		"channel":   "instagram facebook tiktok youtube linkedin google_ads meta_ads blog email whatsapp print",
		"template":  "stages tasks days due hours pieces parts checklists items",
	} {
		for _, name := range strings.Fields(names) {
			named["projects."+area+"."+name] = true
		}
	}
	for _, resource := range (module{}).Resources() {
		for _, key := range resource.TextKeys("projects") {
			named[key] = true
		}
	}
	if len(named) < 50 {
		t.Fatalf("got only %d keys from the code", len(named))
	}

	languages, err := fs.Glob(texts, "lang/*.json")
	if err != nil || len(languages) < 2 {
		t.Fatalf("got %v, %v", languages, err)
	}
	for _, language := range languages {
		raw, err := texts.ReadFile(language)
		if err != nil {
			t.Fatal(err)
		}
		var catalog map[string]string
		if err := json.Unmarshal(raw, &catalog); err != nil {
			t.Fatal(err)
		}
		for key := range named {
			if strings.HasPrefix(key, "projects.") && catalog[key] == "" {
				t.Errorf("%s has no %s", language, key)
			}
		}
	}
}

func TestACopyLastsAsLongAsTheOriginal(t *testing.T) {
	for _, test := range []struct{ start, due, wantDue string }{
		{"2026-01-10", "2026-01-30", "2026-03-21"},
		{"2026-01-10", "", ""},
		{"", "2026-01-30", ""}, // Nobody knows how long it takes.
	} {
		if start, due := moved(test.start, test.due, "2026-03-01"); start != "2026-03-01" || due != test.wantDue {
			t.Errorf("%+v: got %s to %s", test, start, due)
		}
	}
}

func TestADayOfATemplate(t *testing.T) {
	for _, test := range []struct {
		weekend bool
		start   string
		day     int
		want    string
	}{
		{true, "2030-01-07", 1, "2030-01-07"},
		{true, "2030-01-07", 6, "2030-01-14"}, // A Saturday.
		{true, "2030-01-07", 7, "2030-01-14"},
		{false, "2030-01-07", 6, "2030-01-12"},
		{true, "2030-01-07", 0, ""},
		{true, "", 3, ""},
	} {
		if got := (template{content: content{Weekend: test.weekend}}).dayAt(test.start, test.day); got != test.want {
			t.Errorf("%+v: got %s", test, got)
		}
	}
}
