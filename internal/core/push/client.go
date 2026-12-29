package push

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// wait is how long a service has to answer.
	wait = 15 * time.Second
	// lasts is how long a service keeps what a browser that is off has not received.
	lasts = 24 * time.Hour
)

// services are those of the browsers. The address comes from the browser of a person, so this server asks no other one:
// otherwise anyone could make it knock at any door, also of the network where it runs.
var services = []string{
	"fcm.googleapis.com", "jmt17.google.com", // Chrome, Edge on Android, Opera, Samsung, and others.
	".push.services.mozilla.com", ".push.apple.com", ".notify.windows.com",
}

// ErrService refuses an address that is not of one of them.
var ErrService = errors.New("push: this is not the service of a browser")

// errGone says that the browser does not receive any more: the person turned it off there, or removed it.
var errGone = errors.New("push: the browser is gone")

// serviceOf returns the origin of an address of a service.
func serviceOf(endpoint string) (string, error) {
	at, err := url.Parse(endpoint)
	if err != nil || at.Scheme != "https" || at.User != nil || at.Port() != "" && at.Port() != "443" || at.Fragment != "" || len(endpoint) > maxEndpoint {
		return "", ErrService
	}
	host := strings.ToLower(at.Hostname())
	if !slices.ContainsFunc(services, func(one string) bool { return host == one || one[0] == '.' && strings.HasSuffix(host, one) }) {
		return "", ErrService
	}

	return "https://" + host, nil
}

// Client sends to the services.
type Client struct {
	// Transport is for tests.
	Transport http.RoundTripper
}

// New returns a client that respects the proxy of the server, if it has one.
func New() *Client { return &Client{Transport: http.DefaultTransport} }

type parcel struct {
	endpoint     string
	p256dh, auth []byte
	message      []byte
	// topic replaces what the service still keeps about the same.
	topic  string
	urgent bool
}

// post sends one message. An error never has the address, because it goes to the log.
func (c *Client) post(ctx context.Context, key []byte, sender string, p parcel, now time.Time) error {
	service, err := serviceOf(p.endpoint)
	if err != nil {
		return errGone
	}
	body, err := seal(p.message, p.p256dh, p.auth)
	if errors.Is(err, errKeys) {
		return errGone
	}
	if err != nil {
		return err
	}
	signed, err := pass(key, service, sender, now)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(body))
	if err != nil {
		return errGone
	}
	urgency := "normal"
	if p.urgent {
		urgency = "high"
	}
	for name, value := range map[string]string{
		"Authorization": signed, "Content-Encoding": "aes128gcm", "Content-Type": "application/octet-stream",
		"TTL": strconv.Itoa(int(lasts.Seconds())), "Urgency": urgency, "Topic": p.topic,
	} {
		request.Header.Set(name, value)
	}
	client := http.Client{Transport: c.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		if failed, ok := errors.AsType[*url.Error](err); ok {
			err = failed.Err
		}

		return fmt.Errorf("push: %s: %w", service, err)
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<16)) // So that the connection serves again.
	switch {
	case response.StatusCode < 300:
		return nil
	case response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusGone:
		return errGone
	}

	return fmt.Errorf("push: %s answered %d", service, response.StatusCode)
}
