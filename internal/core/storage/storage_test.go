package storage

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// The example that Amazon publishes for a presigned address, with the bucket in the host.
func TestTheSignatureOfTheProtocol(t *testing.T) {
	b, err := New(Config{Endpoint: "https://s3.amazonaws.com", Bucket: "examplebucket", Region: "us-east-1", AccessKey: "AKIAIOSFODNN7EXAMPLE", SecretKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	// The published one puts the bucket in the host and "/test.txt" in the path.
	b.base.Host, b.config.Bucket = "examplebucket.s3.amazonaws.com", "test.txt"
	got := b.address("GET", "", nil, nil, at, 24*time.Hour)
	if want := "aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404"; !strings.HasSuffix(got, "X-Amz-Signature="+want) {
		t.Errorf("got %s", got)
	}
}

func TestHalfOfAConfigurationIsAnError(t *testing.T) {
	if b, err := New(Config{Region: "auto"}); b != nil || err != nil {
		t.Errorf("got %v, %v", b, err)
	}
	whole := Config{Endpoint: "https://storage.example.com", Bucket: "files", AccessKey: "key", SecretKey: "secret"}
	for name, change := range map[string]func(*Config){
		"no secret":     func(c *Config) { c.SecretKey = "" },
		"a path":        func(c *Config) { c.Endpoint += "/files" },
		"no scheme":     func(c *Config) { c.Endpoint = "storage.example.com" },
		"a bad bucket":  func(c *Config) { c.Bucket = "a/b" },
		"with password": func(c *Config) { c.Endpoint = "https://a:b@storage.example.com" },
	} {
		c := whole
		change(&c)
		if _, err := New(c); err == nil {
			t.Errorf("%s: it was accepted", name)
		}
	}
}

// clamd answers like the antivirus, and returns what it received.
func clamd(t *testing.T, answer string) (*Antivirus, chan []byte) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	received := make(chan []byte, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		command := make([]byte, len("zINSTREAM\x00"))
		if _, err := io.ReadFull(conn, command); err != nil {
			return
		}
		var file bytes.Buffer
		for {
			var size uint32
			if binary.Read(conn, binary.BigEndian, &size) != nil || size == 0 {
				break
			}
			_, _ = io.CopyN(&file, conn, int64(size))
		}
		received <- file.Bytes()
		_, _ = conn.Write([]byte(answer + "\x00"))
	}()

	return &Antivirus{Address: listener.Addr().String()}, received
}

func TestTheAntivirusReadsTheWholeFile(t *testing.T) {
	file := bytes.Repeat([]byte("abcdefg"), 30_000) // More than three pieces.
	for answer, want := range map[string]Verdict{
		"stream: OK":                                        Clean,
		"stream: Eicar-Test-Signature FOUND":                Infected,
		"stream: Heuristics.Limits.Exceeded.MaxFiles FOUND": Unsure,
		"INSTREAM size limit exceeded. ERROR":               Unsure,
	} {
		antivirus, received := clamd(t, answer)
		got, err := antivirus.Scan(t.Context(), bytes.NewReader(file))
		if err != nil || got != want {
			t.Errorf("%s: got %v, %v", answer, got, err)
		}
		if !bytes.Equal(<-received, file) {
			t.Errorf("%s: it received something else", answer)
		}
	}

	// What it does not say is never a clean file.
	antivirus, _ := clamd(t, "stream: something new ERROR")
	if got, err := antivirus.Scan(t.Context(), strings.NewReader("x")); err == nil || got == Clean {
		t.Errorf("got %v, %v", got, err)
	}
	if got, err := (&Antivirus{Address: "127.0.0.1:1"}).Scan(t.Context(), strings.NewReader("x")); err == nil || got == Clean {
		t.Errorf("without an antivirus: got %v, %v", got, err)
	}
}

func TestTheDateOfTheListOfViruses(t *testing.T) {
	for version, want := range map[string]string{
		"ClamAV 1.4.7/28210/Sun Dec 13 06:26:32 2026": "2026-12-13",
		"ClamAV 1.4.7/28200/Thu Dec  3 06:26:32 2026": "2026-12-03",
		"ClamAV 1.4.7":            "",
		"ClamAV 1.4.7/28210/soon": "",
	} {
		made, known := ListDate(version)
		if known != (want != "") || known && made.Format(time.DateOnly) != want {
			t.Errorf("%s: got %v, %v", version, made, known)
		}
	}
}
