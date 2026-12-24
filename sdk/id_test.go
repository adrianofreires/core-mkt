package sdk

import (
	"fmt"
	"testing"
	"time"
)

func TestIDsAreInTheOrderOfTheirCreation(t *testing.T) {
	last := ""
	for range 10_000 { // Many in each millisecond.
		id := NewID()
		if !IsID(id) || id[14] != '7' || id <= last {
			t.Fatalf("got %s after %s", id, last)
		}
		last = id
	}
	var ms int64
	if _, err := fmt.Sscanf(last[:8]+last[9:13], "%x", &ms); err != nil || time.Since(time.UnixMilli(ms)).Abs() > time.Minute {
		t.Errorf("%s does not have the time of now: %v", last, err)
	}
	for _, text := range []string{"", "new", "{" + last + "}", "01940000-0000-7000-8000-00000000000g", "01940000000070008000000000000000", " 1940000-0000-7000-8000-000000000000"} {
		if IsID(text) {
			t.Errorf("%q is not an ID", text)
		}
	}
}
