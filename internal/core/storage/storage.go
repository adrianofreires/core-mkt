// Package storage keeps files in a service that speaks the protocol of Amazon S3, such as Cloudflare R2 (EM-86).
// The application never holds a file: the browser sends it to the service, and opens it there, with an address that
// works for a short time and for one file only.
package storage

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ErrMissing says that the service has no file with that key.
var ErrMissing = errors.New("storage: the file is not there")

// Config says where the files are.
type Config struct {
	// Endpoint is the address of the service, without the bucket, such as https://<account>.r2.cloudflarestorage.com.
	Endpoint, Bucket string
	// Region is "auto" for Cloudflare R2.
	Region               string
	AccessKey, SecretKey string
}

// Bucket is a place with files. Its keys only have letters, digits, hyphens, and slashes.
type Bucket struct {
	config Config
	base   *url.URL
	client *http.Client
	now    func() time.Time
	pause  time.Duration // Before it asks again. Tests make it short.
}

// New returns the bucket of a configuration, or nil when it is empty. Half of one is an error.
func New(c Config) (*Bucket, error) {
	if c.Endpoint == "" && c.Bucket == "" && c.AccessKey == "" && c.SecretKey == "" {
		return nil, nil
	}
	if c.Endpoint == "" || c.Bucket == "" || c.AccessKey == "" || c.SecretKey == "" {
		return nil, errors.New("storage: the endpoint, the bucket, the access key, and the secret key go together")
	}
	base, err := url.Parse(strings.TrimRight(c.Endpoint, "/"))
	if err != nil || base.Host == "" || base.Path != "" || base.RawQuery != "" || base.User != nil || base.Scheme != "https" && base.Scheme != "http" {
		return nil, errors.New("storage: the endpoint is an address such as https://storage.example.com, without a path")
	}
	if strings.ContainsAny(c.Bucket, "/?#% ") {
		return nil, errors.New("storage: the bucket is only a name")
	}
	if c.Region == "" {
		c.Region = "auto"
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = time.Minute

	return &Bucket{config: c, base: base, now: time.Now, pause: 2 * time.Second, client: &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// Origin is the origin of its addresses, for the Content-Security-Policy.
func (b *Bucket) Origin() string { return b.base.Scheme + "://" + b.base.Host }

const (
	algorithm = "AWS4-HMAC-SHA256"
	unsigned  = "UNSIGNED-PAYLOAD"
	stamp     = "20060102T150405Z"
)

// address signs one request (AWS Signature Version 4, in the query). Whoever uses it has to send the same headers.
func (b *Bucket) address(method, key string, query url.Values, headers map[string]string, at time.Time, lasts time.Duration) string {
	at = at.UTC()
	day := at.Format("20060102")
	scope := day + "/" + b.config.Region + "/s3/aws4_request"
	signed := map[string]string{"host": b.base.Host}
	for name, value := range headers {
		signed[strings.ToLower(name)] = strings.TrimSpace(value)
	}
	names := slices.Sorted(maps.Keys(signed))
	all := url.Values{}
	maps.Copy(all, query)
	all.Set("X-Amz-Algorithm", algorithm)
	all.Set("X-Amz-Credential", b.config.AccessKey+"/"+scope)
	all.Set("X-Amz-Date", at.Format(stamp))
	all.Set("X-Amz-Expires", strconv.Itoa(int(lasts/time.Second)))
	all.Set("X-Amz-SignedHeaders", strings.Join(names, ";"))
	// Encode sorts by name. The protocol wants %20 where Go writes a plus.
	encoded := strings.ReplaceAll(all.Encode(), "+", "%20")

	path := "/" + b.config.Bucket
	if key != "" {
		path += "/" + key
	}
	var canonical strings.Builder
	canonical.WriteString(method + "\n" + path + "\n" + encoded + "\n")
	for _, name := range names {
		canonical.WriteString(name + ":" + signed[name] + "\n")
	}
	canonical.WriteString("\n" + strings.Join(names, ";") + "\n" + unsigned)
	sum := sha256.Sum256([]byte(canonical.String()))

	secret := []byte("AWS4" + b.config.SecretKey)
	for _, part := range []string{day, b.config.Region, "s3", "aws4_request", algorithm + "\n" + at.Format(stamp) + "\n" + scope + "\n" + hex.EncodeToString(sum[:])} {
		mac := hmac.New(sha256.New, secret)
		mac.Write([]byte(part))
		secret = mac.Sum(nil)
	}

	return b.Origin() + path + "?" + encoded + "&X-Amz-Signature=" + hex.EncodeToString(secret)
}

// Upload is what a browser needs to send one file.
type Upload struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

// Upload lets a browser send exactly size bytes to a key. The size is in the signature, so the service refuses any
// other, and the browser writes that header by itself.
func (b *Bucket) Upload(key string, size int64, lasts time.Duration) Upload {
	headers := map[string]string{"Content-Type": "application/octet-stream"}

	return Upload{Headers: headers, URL: b.address(http.MethodPut, key, nil, map[string]string{
		"Content-Type": headers["Content-Type"], "Content-Length": strconv.FormatInt(size, 10),
	}, b.now(), lasts)}
}

// View says how a browser receives a file.
type View struct {
	// Type is the media type that the server chose, never what the file or the person said.
	Type string
	// Name is that of the file that the browser saves. Inline shows it in the page.
	Name   string
	Inline bool
	// Keeps is how long the browser may keep it, or 0 to ask again each time.
	Keeps time.Duration
}

// Address opens a file until lasts after from. The same from gives the same address, which a page may keep.
func (b *Bucket) Address(key string, v View, from time.Time, lasts time.Duration) string {
	kind := "attachment"
	if v.Inline {
		kind = "inline"
	}
	cache := "private, no-store"
	if v.Keeps > 0 {
		cache = "private, max-age=" + strconv.Itoa(int(v.Keeps/time.Second))
	}
	query := url.Values{
		"response-content-type":        {v.Type},
		"response-cache-control":       {cache},
		"response-content-disposition": {kind + "; filename*=UTF-8''" + strings.ReplaceAll(url.QueryEscape(v.Name), "+", "%20")},
	}

	return b.address(http.MethodGet, key, query, nil, from, lasts)
}

func (b *Bucket) do(ctx context.Context, method, key string, query url.Values, headers map[string]string, body io.Reader, size int64) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, b.address(method, key, query, headers, b.now(), time.Hour), body)
	if err != nil {
		return nil, errors.New("storage: the address is not one") // The error would have the signature.
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	if body != nil {
		request.ContentLength = size
	}
	response, err := b.client.Do(request)
	if err != nil {
		for wrapped, ok := errors.AsType[*url.Error](err); ok; wrapped, ok = errors.AsType[*url.Error](err) {
			err = wrapped.Err // The others say the whole address, which opens the file.
		}

		return nil, fmt.Errorf("storage: %s: no answer: %w", method, err)
	}
	if response.StatusCode >= 200 && response.StatusCode <= 299 {
		return response, nil
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == http.StatusNotFound && key != "" {
		return nil, ErrMissing
	}
	said, _ := io.ReadAll(io.LimitReader(response.Body, 4096))

	return nil, fmt.Errorf("storage: %s: the service answered %d %s", method, response.StatusCode, codeOf(string(said)))
}

// codeOf returns the name of an error of the service, such as AccessDenied, without the rest of what it says.
func codeOf(body string) string {
	_, after, _ := strings.Cut(body, "<Code>")
	code, _, found := strings.Cut(after, "</Code>")
	if !found || len(code) > 64 {
		return ""
	}

	return code
}

func (b *Bucket) end(response *http.Response, err error) error {
	if err != nil {
		return err
	}
	_, err = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))

	return errors.Join(err, response.Body.Close())
}

// Size returns how many bytes a file has.
func (b *Bucket) Size(ctx context.Context, key string) (int64, error) {
	response, err := b.do(ctx, http.MethodHead, key, nil, nil, nil, 0)
	if err != nil {
		return 0, err
	}

	return response.ContentLength, response.Body.Close()
}

// Open reads a file. The caller closes it.
func (b *Bucket) Open(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	response, err := b.do(ctx, http.MethodGet, key, nil, nil, nil, 0)
	if err != nil {
		return nil, 0, err
	}

	return response.Body, response.ContentLength, nil
}

// Put writes a file.
func (b *Bucket) Put(ctx context.Context, key string, body io.Reader, size int64) error {
	return b.end(b.do(ctx, http.MethodPut, key, nil, map[string]string{"Content-Type": "application/octet-stream"}, body, size))
}

// Copy copies a file inside the bucket.
func (b *Bucket) Copy(ctx context.Context, from, to string) error {
	response, err := b.do(ctx, http.MethodPut, to, nil, map[string]string{"X-Amz-Copy-Source": "/" + b.config.Bucket + "/" + from}, nil, 0)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	// It may fail after it started to answer 200.
	said, err := io.ReadAll(io.LimitReader(response.Body, 1<<16))
	if err == nil && strings.Contains(string(said), "<Error>") {
		err = fmt.Errorf("storage: copy: the service answered %s", codeOf(string(said)))
	}

	return err
}

// Delete takes a file away. One that is not there is no error.
func (b *Bucket) Delete(ctx context.Context, key string) error {
	if err := b.end(b.do(ctx, http.MethodDelete, key, nil, nil, nil, 0)); !errors.Is(err, ErrMissing) {
		return err
	}

	return nil
}

// AllowsOrigin asks the service, as a browser would, whether a page of origin may send files to it.
func (b *Bucket) AllowsOrigin(ctx context.Context, origin string) (bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodOptions, b.Origin()+"/"+b.config.Bucket+"/check", nil)
	if err != nil {
		return false, err
	}
	request.Header.Set("Origin", origin)
	request.Header.Set("Access-Control-Request-Method", http.MethodPut)
	request.Header.Set("Access-Control-Request-Headers", "content-type")
	response, err := b.client.Do(request)
	if err != nil {
		return false, fmt.Errorf("storage: ask about the origin: %w", err)
	}
	allowed := response.Header.Get("Access-Control-Allow-Origin")

	return response.StatusCode < 300 && (allowed == "*" || allowed == origin), b.end(response, nil)
}
