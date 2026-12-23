package twofactor

import (
	"testing"
	"time"
)

// The public example of RFC 6238, appendix B.
var rfcSecret = secretEncoding.EncodeToString([]byte("12345678901234567890"))

func TestCodeFollowsTheStandard(t *testing.T) {
	for at, want := range map[int64]string{
		59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130",
	} {
		if got, err := Code(rfcSecret, time.Unix(at, 0)); err != nil || got != want {
			t.Errorf("at %d: got %s, %v, want %s", at, got, err, want)
		}
	}
}

func TestMatchingStep(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	current := step(now)
	for name, test := range map[string]struct {
		offset time.Duration
		after  int64
		want   bool
	}{
		"now":                     {0, 0, true},
		"a slow phone":            {-30 * time.Second, 0, true},
		"a fast phone":            {30 * time.Second, 0, true},
		"too old":                 {-60 * time.Second, 0, false},
		"too early":               {60 * time.Second, 0, false},
		"already used":            {0, current, false},
		"before one already used": {-30 * time.Second, current, false},
		"the next after one used": {30 * time.Second, current, true},
	} {
		code, err := Code(rfcSecret, now.Add(test.offset))
		if err != nil {
			t.Fatal(err)
		}
		matched, ok, err := matchingStep(rfcSecret, code, now, test.after)
		if err != nil || ok != test.want || (ok && matched != step(now.Add(test.offset))) {
			t.Errorf("%s: got %d, %t, %v", name, matched, ok, err)
		}
	}
}

func TestURI(t *testing.T) {
	const want = "otpauth://totp/Ac%20me%20&%20Co:ana@acme.test?issuer=Ac%20me%20%26%20Co&secret=ABC"
	if got := URI("ABC", "Ac:me & Co", "ana@acme.test"); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestNormalizeCode(t *testing.T) {
	for typed, want := range map[string]string{" 123 456 ": "123456", "abcd-efgh ijkl-mnop": "ABCDEFGHIJKLMNOP"} {
		if got := normalize(typed); got != want {
			t.Errorf("%q: got %q, want %q", typed, got, want)
		}
	}
}
