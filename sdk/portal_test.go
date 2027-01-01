package sdk

import "testing"

func TestAPageOfThePortalKeepsItsLimit(t *testing.T) {
	three := func() *PortalList {
		return &PortalList{Items: []PortalItem{{ID: "1", Text: "a"}, {ID: "2"}, {ID: "3"}}}
	}

	if l := three().Cut(2); len(l.Items) != 2 || !l.More {
		t.Errorf("got %d records and more %v, want 2 and true", len(l.Items), l.More)
	}
	l := three().Cut(3)
	if len(l.Items) != 3 || l.More {
		t.Errorf("got %d records and more %v, want 3 and false", len(l.Items), l.More)
	}
	if l.Items[0].Text != "" {
		t.Error("a list has the description of a record")
	}
	if l := new(PortalList).Cut(2); l.Items == nil {
		t.Error("an empty list is null for the browser")
	}
}
