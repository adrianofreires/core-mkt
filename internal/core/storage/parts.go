package storage

import (
	"bytes"
	"context"
	"crypto/md5" //nolint:gosec // The protocol asks for it, to notice a part that arrives damaged.
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// partSize is how much of a file is in memory at a time. A service takes up to 10,000 parts, so a file may have 156 GB.
const partSize = 16 << 20

// Object is a file of the service.
type Object struct {
	Key  string    `xml:"Key"`
	Size int64     `xml:"Size"`
	At   time.Time `xml:"LastModified"`
}

// again repeats a request that failed: a service such as Backblaze B2 refuses some when it is busy, and expects that.
func (b *Bucket) again(ctx context.Context, method, key string, query url.Values, headers map[string]string, body []byte) (*http.Response, error) {
	for try := 1; ; try++ {
		var reader io.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		}
		response, err := b.do(ctx, method, key, query, headers, reader, int64(len(body)))
		if err == nil || errors.Is(err, ErrMissing) || try == 4 {
			return response, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(time.Duration(try*try) * b.pause):
		}
	}
}

// answer reads the XML of a response into v. An error may come after the service started to answer 200.
func answer(response *http.Response, v any) error {
	defer func() { _ = response.Body.Close() }()
	said, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("storage: read the answer: %w", err)
	}
	if strings.Contains(string(said), "<Error>") {
		return fmt.Errorf("storage: the service answered %s", codeOf(string(said)))
	}
	if v == nil {
		return nil
	}
	if err := xml.Unmarshal(said, v); err != nil {
		return fmt.Errorf("storage: read the answer: %w", err)
	}

	return nil
}

// Send writes a file whose size nobody knows yet, in parts, and returns that size. If the reader fails, the service
// keeps nothing.
func (b *Bucket) Send(ctx context.Context, key string, body io.Reader) (size int64, err error) {
	response, err := b.again(ctx, http.MethodPost, key, url.Values{"uploads": {""}}, map[string]string{"Content-Type": "application/octet-stream"}, nil)
	if err != nil {
		return 0, err
	}
	var started struct {
		ID string `xml:"UploadId"`
	}
	if err := answer(response, &started); err != nil {
		return 0, err
	}
	if started.ID == "" {
		return 0, errors.New("storage: the service did not start to receive the file")
	}
	defer func() {
		if err != nil {
			// Also when ctx ended: parts that stay behind cost money.
			clean, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
			defer stop()
			_ = b.end(b.do(clean, http.MethodDelete, key, url.Values{"uploadId": {started.ID}}, nil, nil, 0))
		}
	}()

	type part struct {
		Number int    `xml:"PartNumber"`
		ETag   string `xml:"ETag"`
	}
	var parts []part
	buffer := make([]byte, partSize)
	for last := false; !last; {
		n, err := io.ReadFull(body, buffer)
		switch {
		case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
			last = true
		case err != nil:
			return 0, fmt.Errorf("storage: read the file: %w", err)
		}
		if n == 0 && len(parts) > 0 {
			break
		}
		sum := md5.Sum(buffer[:n]) //nolint:gosec // See the import.
		query := url.Values{"partNumber": {strconv.Itoa(len(parts) + 1)}, "uploadId": {started.ID}}
		response, err := b.again(ctx, http.MethodPut, key, query, map[string]string{"Content-MD5": base64.StdEncoding.EncodeToString(sum[:])}, buffer[:n])
		if err := b.end(response, err); err != nil {
			return 0, err
		}
		parts = append(parts, part{len(parts) + 1, response.Header.Get("ETag")})
		size += int64(n)
	}

	list, err := xml.Marshal(struct {
		XMLName xml.Name `xml:"CompleteMultipartUpload"`
		Parts   []part   `xml:"Part"`
	}{Parts: parts})
	if err != nil {
		return 0, err
	}
	if response, err = b.do(ctx, http.MethodPost, key, url.Values{"uploadId": {started.ID}}, map[string]string{"Content-Type": "application/xml"}, bytes.NewReader(list), int64(len(list))); err != nil {
		return 0, err
	}
	if err := answer(response, nil); err != nil {
		return 0, err
	}
	there, err := b.Size(ctx, key)
	if err != nil {
		return 0, err
	}
	if there != size {
		return 0, fmt.Errorf("storage: the service has %d bytes of %d", there, size)
	}

	return size, nil
}

// List returns the files whose keys start with prefix, by key.
func (b *Bucket) List(ctx context.Context, prefix string) ([]Object, error) {
	var all []Object
	query := url.Values{"list-type": {"2"}, "prefix": {prefix}}
	for {
		response, err := b.again(ctx, http.MethodGet, "", query, nil, nil)
		if err != nil {
			return nil, err
		}
		var page struct {
			Objects []Object `xml:"Contents"`
			More    bool     `xml:"IsTruncated"`
			Next    string   `xml:"NextContinuationToken"`
		}
		if err := answer(response, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Objects...)
		if !page.More || page.Next == "" {
			return all, nil
		}
		query.Set("continuation-token", page.Next)
	}
}
