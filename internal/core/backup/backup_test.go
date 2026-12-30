package backup

import (
	"bytes"
	"crypto/md5"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/iotest"

	"github.com/adrianofreires/core-mkt/internal/core/storage"
)

// bucket stands for the service. It only knows what this package asks.
type bucket struct {
	sync.Mutex
	files map[string][]byte
	parts map[int][]byte
	busy  int // How many requests it refuses first.
}

func (b *bucket) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.Lock()
	defer b.Unlock()
	if b.busy > 0 {
		b.busy--
		http.Error(w, "<Error><Code>ServiceUnavailable</Code></Error>", http.StatusServiceUnavailable)

		return
	}
	key := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/copies"), "/")
	body, _ := io.ReadAll(r.Body)
	query := r.URL.Query()
	switch {
	case r.Method == http.MethodPost && query.Has("uploads"):
		b.parts = map[int][]byte{}
		_, _ = fmt.Fprint(w, "<R><UploadId>one</UploadId></R>")
	case r.Method == http.MethodPut:
		sum := md5.Sum(body)
		if r.Header.Get("Content-MD5") != base64.StdEncoding.EncodeToString(sum[:]) {
			http.Error(w, "<Error><Code>BadDigest</Code></Error>", http.StatusBadRequest)

			return
		}
		number, _ := strconv.Atoi(query.Get("partNumber"))
		b.parts[number] = body
		w.Header().Set("ETag", strconv.Itoa(number))
	case r.Method == http.MethodPost:
		var list struct {
			Part []struct{ PartNumber int }
		}
		_ = xml.Unmarshal(body, &list)
		b.files[key] = nil
		for _, p := range list.Part {
			b.files[key] = append(b.files[key], b.parts[p.PartNumber]...)
		}
		b.parts = nil
		_, _ = fmt.Fprint(w, "<R/>")
	case r.Method == http.MethodDelete && query.Has("uploadId"):
		b.parts = nil
	case r.Method == http.MethodDelete:
		delete(b.files, key)
	case key == "":
		// One in each page.
		var found []string
		for _, name := range slices.Sorted(maps.Keys(b.files)) {
			if strings.HasPrefix(name, query.Get("prefix")) && name > query.Get("continuation-token") {
				found = append(found, name)
			}
		}
		_, _ = fmt.Fprint(w, "<R>")
		if len(found) > 0 {
			_, _ = fmt.Fprintf(w, "<Contents><Key>%s</Key><Size>%d</Size><LastModified>2026-12-30T03:00:00.000Z</LastModified></Contents><IsTruncated>%t</IsTruncated><NextContinuationToken>%s</NextContinuationToken>",
				found[0], len(b.files[found[0]]), len(found) > 1, found[0])
		}
		_, _ = fmt.Fprint(w, "</R>")
	default:
		file, ok := b.files[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)

			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(file)))
		if r.Method == http.MethodGet {
			_, _ = w.Write(file)
		}
	}
}

func open(t *testing.T) (*Store, *bucket, string) {
	t.Helper()
	b := &bucket{files: map[string][]byte{}}
	server := httptest.NewServer(b)
	t.Cleanup(server.Close)
	public, private, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	store, err := New(storage.Config{Endpoint: server.URL, Bucket: "copies", AccessKey: "key", SecretKey: "secret"}, public)
	if err != nil {
		t.Fatal(err)
	}

	return store, b, private
}

func TestABackupComesBackAsItWas(t *testing.T) {
	store, b, private := open(t)
	// More than one part, and not a multiple of its size.
	dump := bytes.Repeat([]byte("clients of the agency. "), 1_500_000)
	b.busy = 1 // It tries again.
	size, err := store.Send(t.Context(), "core-mkt-1.dump", bytes.NewReader(dump))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Send(t.Context(), "core-mkt-2.dump", strings.NewReader("two")); err != nil {
		t.Fatal(err)
	}
	stored := b.files["backups/core-mkt-1.dump.age"]
	if int64(len(stored)) != size || bytes.Contains(stored, []byte("clients of")) {
		t.Errorf("the storage has %d bytes of %d, or reads them", len(stored), size)
	}
	list, err := store.List(t.Context())
	if err != nil || len(list) != 2 || list[0].Name != "core-mkt-1.dump" || list[1].Name != "core-mkt-2.dump" || list[0].Size != size || list[0].At.Year() != 2026 {
		t.Errorf("got %v, %v", list, err)
	}
	var back bytes.Buffer
	if err := store.Fetch(t.Context(), "core-mkt-1.dump", private+"\n", &back); err != nil || !bytes.Equal(back.Bytes(), dump) {
		t.Errorf("got %d bytes, %v", back.Len(), err)
	}

	// Whoever changes or cuts it does not go unnoticed.
	for name, file := range map[string][]byte{"cut": stored[:len(stored)-100], "changed": append(append([]byte{}, stored[:len(stored)-1]...), stored[len(stored)-1]^1)} {
		b.files["backups/core-mkt-1.dump.age"] = file
		if err := store.Fetch(t.Context(), "core-mkt-1.dump", private, io.Discard); err == nil {
			t.Errorf("%s: it was accepted", name)
		}
	}
}

func TestOnlyThePrivateKeyOpensABackup(t *testing.T) {
	store, _, private := open(t)
	if _, err := store.Send(t.Context(), "a.dump", strings.NewReader("x")); err != nil {
		t.Fatal(err)
	}
	_, other, _ := NewKey()
	for name, key := range map[string]string{"another": other, "none": "", "the public one": store.public.String(), "half": private[:30]} {
		var got bytes.Buffer
		err := store.Fetch(t.Context(), "a.dump", key, &got)
		if err == nil || got.Len() > 0 {
			t.Errorf("%s: got %q, %v", name, got.String(), err)
		} else if key != "" && strings.Contains(err.Error(), key) {
			t.Errorf("%s: the error has the key", name)
		}
	}
	if err := store.Fetch(t.Context(), "none.dump", private, io.Discard); err == nil {
		t.Error("a backup that does not exist came")
	}
}

func TestABackupThatStoppedInTheMiddleIsNotKept(t *testing.T) {
	store, b, _ := open(t)
	broken := io.MultiReader(strings.NewReader("half"), iotest.ErrReader(errors.New("the disk failed")))
	if _, err := store.Send(t.Context(), "a.dump", broken); err == nil {
		t.Error("it was accepted")
	}
	if len(b.files) != 0 || b.parts != nil {
		t.Errorf("the storage has %d files and %d parts", len(b.files), len(b.parts))
	}
}

func TestTheCheckLeavesNothing(t *testing.T) {
	store, b, _ := open(t)
	if err := store.Check(t.Context(), "try"); err != nil || len(b.files) != 0 {
		t.Errorf("%v, and %d files", err, len(b.files))
	}
}

func TestNothingLeavesWithHalfOfTheSettings(t *testing.T) {
	public, private, _ := NewKey()
	whole := storage.Config{Endpoint: "https://s3.example.com", Bucket: "copies", AccessKey: "key", SecretKey: "secret"}
	if store, err := New(storage.Config{Region: "auto"}, ""); store != nil || err != nil {
		t.Errorf("got %v, %v", store, err)
	}
	if _, err := New(whole, public); err != nil {
		t.Error(err)
	}
	for name, try := range map[string]struct {
		config storage.Config
		key    string
	}{
		"no key": {whole, ""}, "the private key": {whole, private}, "another text": {whole, "age1abc"}, "only the key": {storage.Config{}, public},
	} {
		if _, err := New(try.config, try.key); err == nil || strings.Contains(err.Error(), private) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	store, _, _ := open(t)
	for _, name := range []string{"", "../a", "a/b", "-a", "a b", strings.Repeat("a", 200)} {
		if _, err := store.Send(t.Context(), name, strings.NewReader("x")); err == nil {
			t.Errorf("the name %q was accepted", name)
		}
	}
}
