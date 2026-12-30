package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestARealService needs a server with the protocol and a ClamAV, as docker-compose.yml has them:
// STORAGE_TEST_ENDPOINT=http://localhost:7070 CLAMAV_TEST_ADDRESS=localhost:3310.
func TestARealService(t *testing.T) {
	endpoint := os.Getenv("STORAGE_TEST_ENDPOINT")
	if endpoint == "" {
		t.Skip("STORAGE_TEST_ENDPOINT is not set")
	}
	b, err := New(Config{Endpoint: endpoint, Bucket: "files", Region: "us-east-1", AccessKey: "coremkt", SecretKey: "coremkt_dev_only"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	send := func(u Upload, body string) int {
		request, _ := http.NewRequestWithContext(ctx, http.MethodPut, u.URL, strings.NewReader(body))
		for name, value := range u.Headers {
			request.Header.Set(name, value)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()

		return response.StatusCode
	}
	upload := b.Upload("test/a", 5, time.Minute)
	if got := send(upload, "far too long"); got < 400 {
		t.Errorf("a file of another size answered %d", got)
	}
	if got := send(upload, "hello"); got != http.StatusOK {
		t.Fatalf("the file answered %d", got)
	}
	if size, err := b.Size(ctx, "test/a"); size != 5 || err != nil {
		t.Errorf("size = %d, %v", size, err)
	}
	if err := b.Copy(ctx, "test/a", "test/b"); err != nil {
		t.Error(err)
	}
	response, err := http.Get(b.Address("test/b", View{Type: "text/plain", Name: "résumé & (1).txt"}, time.Now(), time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if string(body) != "hello" || response.Header.Get("Content-Type") != "text/plain" || !strings.HasPrefix(response.Header.Get("Content-Disposition"), "attachment;") {
		t.Errorf("%d %q %v", response.StatusCode, body, response.Header)
	}
	if response, err := http.Get(endpoint + "/files/test/b"); err != nil || response.StatusCode != http.StatusForbidden {
		t.Errorf("without a signature: %v, %v", response, err)
	}
	if ok, err := b.AllowsOrigin(ctx, "https://agency.example"); !ok || err != nil {
		t.Errorf("origin: %v, %v", ok, err)
	}
	// One full part and a piece, and then nothing at all.
	long := bytes.Repeat([]byte("0123456789"), partSize/10+7)
	for _, body := range [][]byte{long, {}} {
		if size, err := b.Send(ctx, "test/parts", bytes.NewReader(body)); size != int64(len(body)) || err != nil {
			t.Fatalf("in parts: %d of %d, %v", size, len(body), err)
		}
		file, _, err := b.Open(ctx, "test/parts")
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(file)
		_ = file.Close()
		if err != nil || !bytes.Equal(got, body) {
			t.Errorf("in parts: %d bytes came back, %v", len(got), err)
		}
	}
	if list, err := b.List(ctx, "test/p"); err != nil || len(list) != 1 || list[0].Key != "test/parts" || time.Since(list[0].At) > time.Hour {
		t.Errorf("list: %v, %v", list, err)
	}
	for _, key := range []string{"test/a", "test/b", "test/parts", "test/none"} {
		if err := b.Delete(ctx, key); err != nil {
			t.Error(err)
		}
	}
	if _, err := b.Size(ctx, "test/a"); !errors.Is(err, ErrMissing) {
		t.Errorf("after the end: %v", err)
	}
	if err := b.Copy(ctx, "test/a", "test/b"); !errors.Is(err, ErrMissing) {
		t.Errorf("copy nothing: %v", err)
	}
}

func TestARealAntivirus(t *testing.T) {
	address := os.Getenv("CLAMAV_TEST_ADDRESS")
	if address == "" {
		t.Skip("CLAMAV_TEST_ADDRESS is not set")
	}
	a := &Antivirus{Address: address}
	if version, err := a.Version(t.Context()); err != nil || !strings.HasPrefix(version, "ClamAV") {
		t.Errorf("version %q, %v", version, err)
	}
	// The harmless file that every antivirus reports, in two parts, so that nobody finds it here.
	sample := `X5O!P%@AP[4\PZX54(P^)7CC)7}$EICAR-STANDARD-` + `ANTIVIRUS-TEST-FILE!$H+H*`
	for body, want := range map[string]Verdict{"hello": Clean, sample: Infected, "": Clean} {
		if got, err := a.Scan(context.Background(), bytes.NewReader([]byte(body))); got != want || err != nil {
			t.Errorf("%.10q: %v, %v", body, got, err)
		}
	}
}
