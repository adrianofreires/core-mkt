package push

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The example of RFC 8291, appendix A.
func TestSealFollowsTheStandard(t *testing.T) {
	own, err := ecdh.P256().NewPrivateKey(decode("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	const message = "When I grow up, I want to be a watermelon"
	sealed, err := sealWith(own, decode("DGv6ra1nlYgDCS1FRnbzlw"), []byte(message),
		decode("BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"), decode("BTBZMqHH6r4Tts7J_aSIgg"), 0)
	if err != nil {
		t.Fatal(err)
	}
	const want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if got := base64.RawURLEncoding.EncodeToString(sealed); got != want {
		t.Errorf("sealed as\n%s, want\n%s", got, want)
	}
}

func TestTheLengthOfAMessageSaysNothing(t *testing.T) {
	theirs, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	short, err := seal([]byte("a"), theirs.PublicKey().Bytes(), make([]byte, 16))
	if err != nil {
		t.Fatal(err)
	}
	long, err := seal([]byte(strings.Repeat("a", 900)), theirs.PublicKey().Bytes(), make([]byte, 16))
	if err != nil || len(short) != len(long) {
		t.Errorf("%d and %d bytes: %v", len(short), len(long), err)
	}
	for name, keys := range map[string][2][]byte{"no key": {nil, make([]byte, 16)}, "a point outside of the curve": {append([]byte{4}, make([]byte, 64)...), make([]byte, 16)}, "a short secret": {theirs.PublicKey().Bytes(), make([]byte, 15)}} {
		if _, err := seal(nil, keys[0], keys[1]); !errors.Is(err, errKeys) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOnlyTheServicesOfTheBrowsersAreAsked(t *testing.T) {
	for _, good := range []string{
		"https://fcm.googleapis.com/fcm/send/abc", "https://fcm.googleapis.com:443/wp/abc", "https://updates.push.services.mozilla.com/wpush/v2/abc",
		"https://web.push.apple.com/abc", "https://wns2-by3p.notify.windows.com/w/?token=abc",
	} {
		if _, err := serviceOf(good); err != nil {
			t.Errorf("refuses %s", good)
		}
	}
	for _, bad := range []string{
		"", "abc", "http://fcm.googleapis.com/x", "https://fcm.googleapis.com:8443/x", "https://user@fcm.googleapis.com/x", "https://127.0.0.1/x", "https://localhost/x",
		"https://169.254.169.254/latest", "https://fcm.googleapis.com.evil.example/x", "https://evilnotify.windows.com.example/x", "https://notify.windows.com/x",
		"https://xpush.apple.com/x", "https://fcm.googleapis.com/#x", "https://fcm.googleapis.com/" + strings.Repeat("a", maxEndpoint),
	} {
		if _, err := serviceOf(bad); err == nil {
			t.Errorf("takes %s", bad)
		}
	}
}

type service func(*http.Request) (*http.Response, error)

func (s service) RoundTrip(r *http.Request) (*http.Response, error) { return s(r) }

func TestEachMessageIsSignedByTheAgency(t *testing.T) {
	key, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	public, err := PublicKey(key)
	if err != nil || len(decode(public)) != 65 {
		t.Fatalf("the public key is %q: %v", public, err)
	}
	theirs, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	status, now := http.StatusCreated, time.Now()
	client := &Client{Transport: service(func(r *http.Request) (*http.Response, error) {
		signed, found := strings.CutPrefix(r.Header.Get("Authorization"), "vapid t=")
		token, of, _ := strings.Cut(signed, ", k=")
		parts := strings.Split(token, ".")
		if !found || of != public || len(parts) != 3 {
			t.Fatalf("Authorization is %q", r.Header.Get("Authorization"))
		}
		var claims struct {
			Aud, Sub string
			Exp      int64
		}
		if err := json.Unmarshal(decode(parts[1]), &claims); err != nil || claims.Aud != "https://web.push.apple.com" || claims.Sub != "https://erp.example.com" ||
			claims.Exp <= now.Unix() || claims.Exp > now.Add(24*time.Hour).Unix() {
			t.Errorf("claims %+v: %v", claims, err)
		}
		sum, signature := sha256.Sum256([]byte(parts[0]+"."+parts[1])), decode(parts[2])
		signer, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), decode(public))
		if err != nil || !ecdsa.Verify(signer, sum[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
			t.Errorf("the signature is wrong: %v", err)
		}
		if r.Header.Get("TTL") != "86400" || r.Header.Get("Urgency") != "high" || r.Header.Get("Topic") != "team-mention" || r.Header.Get("Content-Encoding") != "aes128gcm" {
			t.Errorf("headers %v", r.Header)
		}
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "secret text") {
			t.Error("the service can read it")
		}

		return &http.Response{StatusCode: status, Header: http.Header{"Location": {"https://127.0.0.1/"}}, Body: http.NoBody, Request: r}, nil
	})}
	send := func() error {
		return client.post(context.Background(), key, "https://erp.example.com", parcel{
			endpoint: "https://web.push.apple.com/abc", p256dh: theirs.PublicKey().Bytes(), auth: make([]byte, 16), message: []byte("secret text"), topic: "team-mention", urgent: true,
		}, now)
	}
	if err := send(); err != nil {
		t.Error(err)
	}
	for _, status = range []int{http.StatusNotFound, http.StatusGone} {
		if err := send(); !errors.Is(err, errGone) {
			t.Errorf("%d: %v", status, err)
		}
	}
	for _, status = range []int{http.StatusFound, http.StatusTooManyRequests, http.StatusBadGateway} { // It never follows an address.
		if err := send(); err == nil || errors.Is(err, errGone) || strings.Contains(err.Error(), "abc") {
			t.Errorf("%d: %v", status, err)
		}
	}
}
