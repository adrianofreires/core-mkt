package tests

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/laraveltest"
)

// Disk stands for a storage and an antivirus. The real ones are in internal/core/storage/real_test.go.
type Disk struct {
	mu    sync.Mutex
	files map[string][]byte
	down  bool
	env   map[string]string
}

// Virus is what the antivirus refuses.
const Virus = "a pretend virus"

// NewDisk starts both. The buckets are files and copies.
func NewDisk(t testing.TB) *Disk {
	t.Helper()
	d := &Disk{files: map[string][]byte{}}
	server := httptest.NewServer(d)
	t.Cleanup(server.Close)
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go d.scan(conn)
		}
	}()
	d.env = map[string]string{"CLAMAV_ADDRESS": listener.Addr().String(), "STORAGE_QUOTA_GB": "1"}
	for prefix, bucket := range map[string]string{"STORAGE_": "files", "STORAGE_COPY_": "copies"} {
		d.env[prefix+"ENDPOINT"], d.env[prefix+"BUCKET"] = server.URL, bucket
		d.env[prefix+"ACCESS_KEY"], d.env[prefix+"SECRET_KEY"] = "key", "secret"
	}

	return d
}

// Env configures the application, without some of the variables.
func (d *Disk) Env(without ...string) laraveltest.Option {
	env := map[string]string{}
	for name, value := range d.env {
		env[name] = value
	}
	for _, name := range without {
		env[name] = ""
	}

	return laraveltest.Env(env)
}

// Keys are those of the files, such as files/incoming/<agency>/<file>.
func (d *Disk) Keys() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	keys := []string{}
	for key := range d.files {
		keys = append(keys, key)
	}

	return keys
}

// Lose takes away the files whose key starts so.
func (d *Disk) Lose(prefix string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for key := range d.files {
		if strings.HasPrefix(key, prefix) {
			delete(d.files, key)
		}
	}
}

func (d *Disk) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	key := strings.TrimPrefix(r.URL.Path, "/")
	if !r.URL.Query().Has("X-Amz-Signature") {
		w.WriteHeader(http.StatusForbidden)

		return
	}
	body, found := d.files[key]
	switch r.Method {
	case http.MethodPut:
		if from := r.Header.Get("X-Amz-Copy-Source"); from != "" {
			if body, found = d.files[strings.TrimPrefix(from, "/")]; !found {
				w.WriteHeader(http.StatusNotFound)

				return
			}
		} else {
			body, _ = io.ReadAll(r.Body)
		}
		d.files[key] = body
	case http.MethodDelete:
		delete(d.files, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		if !found {
			w.WriteHeader(http.StatusNotFound)

			return
		}
		w.Header().Set("Content-Type", r.URL.Query().Get("response-content-type"))
		_, _ = w.Write(body)
	}
}

func (d *Disk) scan(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	d.mu.Lock()
	down := d.down
	d.mu.Unlock()
	if down {
		return
	}
	reader := bufio.NewReader(conn)
	if command, err := reader.ReadString(0); err != nil || command != "zINSTREAM\x00" {
		_, _ = conn.Write([]byte("ClamAV 1.4.0\x00"))

		return
	}
	var file strings.Builder
	for {
		var size uint32
		if err := binary.Read(reader, binary.BigEndian, &size); err != nil {
			return
		}
		if size == 0 {
			break
		}
		if _, err := io.CopyN(&file, reader, int64(size)); err != nil {
			return
		}
	}
	answer := "stream: OK\x00"
	if strings.Contains(file.String(), Virus) {
		answer = "stream: Pretend-Virus FOUND\x00"
	}
	_, _ = conn.Write([]byte(answer))
}

// TurnAntivirus makes the antivirus hang up on everyone, or work again.
func (d *Disk) TurnAntivirus(on bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.down = !on
}
