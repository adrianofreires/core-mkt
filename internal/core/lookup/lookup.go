// Package lookup asks a service outside about a number, for the Country Packs (EM-84): a module does not reach the
// network, so it describes the request in an sdk.Lookup, and the Core makes it.
package lookup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"
	"unicode"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// Wait is how long a service has to answer. Whoever pressed the button is waiting too.
	Wait = 20 * time.Second

	// atOnce is how many requests leave this server at the same time. The free services count them by address.
	atOnce   = 4
	maxBody  = 1 << 20
	maxValue = 160
)

// ErrMissing is the answer about a number that the service does not know.
var ErrMissing = errors.New("lookup: the service does not know this number")

// Client makes the requests.
type Client struct {
	// Transport is for tests.
	Transport http.RoundTripper
	slots     chan struct{}
}

// New returns a client that respects the proxy of the server, if it has one.
func New() *Client {
	return &Client{Transport: http.DefaultTransport, slots: make(chan struct{}, atOnce)}
}

// Ask returns what the service of l knows about a number that the caller has checked. Nothing else leaves: no
// parameter, no cookie, and nothing about who asks. An error never has the number, because it goes to the log.
func (c *Client) Ask(ctx context.Context, l *sdk.Lookup, number string) (found sdk.Finding, err error) {
	body, err := c.get(ctx, l.Service, l.URL(sdk.NumberKey(number)))
	if err != nil {
		return found, err
	}
	if found, err = l.Read(body); err != nil {
		return found, fmt.Errorf("lookup: %s answered something else", l.Service)
	}

	return tidy(found), nil
}

// Index returns the months of a price index, from one to another, that are already out (EM-110). Only the index and the months
// leave.
func (c *Client) Index(ctx context.Context, service string, index sdk.PriceIndex, from, to string) ([]sdk.IndexMonth, error) {
	body, err := c.get(ctx, service, index.URL(from, to))
	if errors.Is(err, ErrMissing) {
		return nil, nil // None of them is out.
	}
	if err != nil {
		return nil, err
	}
	months, err := index.Read(body)
	if err != nil {
		return nil, fmt.Errorf("lookup: %s answered something else about %s", service, index.Name)
	}
	seen := map[string]bool{}
	for _, one := range months {
		// Prices never lose everything in a month, nor double: that is another series, or a mistake.
		if one.Month < from || one.Month > to || sdk.AddToMonth(one.Month, 0) != one.Month || seen[one.Month] || one.Rate <= -100_00 || one.Rate >= 100_00 {
			return nil, fmt.Errorf("lookup: %s answered about other months of %s", service, index.Name)
		}
		seen[one.Month] = true
	}

	return months, nil
}

func (c *Client) get(ctx context.Context, service, address string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, Wait)
	defer cancel()
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return nil, fmt.Errorf("lookup: %s: too many requests wait: %w", service, ctx.Err())
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil || request.URL.Scheme != "https" {
		return nil, fmt.Errorf("lookup: %s: the address is not one", service)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "core-mkt")
	// A redirect would take the number to an address that nobody reviewed.
	client := http.Client{Transport: c.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		for wrapped, ok := errors.AsType[*url.Error](err); ok; wrapped, ok = errors.AsType[*url.Error](err) {
			err = wrapped.Err // The others say the whole address, with the number.
		}

		return nil, fmt.Errorf("lookup: %s did not answer: %w", service, err)
	}
	defer func() { _ = response.Body.Close() }()
	switch {
	case response.StatusCode == http.StatusNotFound:
		return nil, ErrMissing
	case response.StatusCode < 200 || response.StatusCode > 299:
		return nil, fmt.Errorf("lookup: %s answered %d", service, response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("lookup: %s stopped in the middle: %w", service, err)
	}

	return body, nil
}

// tidy leaves only what a form takes: one line, and not too long.
func tidy(found sdk.Finding) sdk.Finding {
	fields := reflect.ValueOf(&found).Elem()
	for i := range fields.NumField() {
		text := strings.Join(strings.FieldsFunc(fields.Field(i).String(), func(c rune) bool { return unicode.IsSpace(c) || unicode.IsControl(c) }), " ")
		runes := []rune(text)
		fields.Field(i).SetString(string(runes[:min(len(runes), maxValue)]))
	}

	return found
}
