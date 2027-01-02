// Package gateways receives the money of the agencies by services such as Asaas (EM-149). Each module describes its service in an
// sdk.Gateway, and this package does the rest in the same way for all: it keeps the key, makes the requests, charges a client who
// wants to pay, hears what happened, and tells the module of the record.
//
// It never sends money anywhere. The policies show its tables to nobody: every function runs as the system, after the page of the
// settings checked the person, or the link the client.
package gateways

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// wait is how long a service has to answer. A client may be waiting too.
	wait    = 20 * time.Second
	atOnce  = 8
	maxBody = 2 << 20
)

// Client makes the requests to the services.
type Client struct {
	// Transport is for tests.
	Transport http.RoundTripper
	slots     chan struct{}
}

// New returns a client that respects the proxy of the server, if it has one.
func New() *Client {
	return &Client{Transport: http.DefaultTransport, slots: make(chan struct{}, atOnce)}
}

// call is the sdk.GatewayCall of one key.
type call struct {
	client *Client
	of     *modules.Gateway
	key    string
}

// With makes the requests of a service with a key. The settings and the worker have their own way to one: this is for the gates.
func (c *Client) With(of *modules.Gateway, key string) sdk.GatewayCall { return call{c, of, key} }

func (c call) Do(ctx context.Context, method, path string, in, out any) error {
	base := c.of.Live
	if c.of.IsTest(c.key) {
		base = c.of.Test
	}
	down := func(why any) error { return fmt.Errorf("gateways: %s: %v: %w", c.of.ID, why, sdk.ErrGatewayDown) }
	var body io.Reader
	kind, once := "application/json", ""
	if form, ok := in.(sdk.GatewayForm); ok {
		kind, once, body = "application/x-www-form-urlencoded", form.Once, strings.NewReader(form.Fields.Encode())
	} else if in != nil {
		sent, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(sent)
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	select {
	case c.client.slots <- struct{}{}:
		defer func() { <-c.client.slots }()
	case <-ctx.Done():
		return down("too many requests wait")
	}
	request, err := http.NewRequestWithContext(ctx, method, base+path, body)
	if err != nil || !strings.HasPrefix(path, "/") || request.URL.Scheme != "https" {
		return fmt.Errorf("gateways: %s: the address is not one", c.of.ID)
	}
	name, value := c.of.Sign(c.key)
	request.Header.Set(name, value)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "core-mkt")
	for name, value := range c.of.Headers {
		request.Header.Set(name, value)
	}
	if in != nil {
		request.Header.Set("Content-Type", kind)
	}
	if once != "" {
		request.Header.Set("Idempotency-Key", once)
	}
	// A redirect would take the key to an address that nobody reviewed.
	to := http.Client{Transport: c.client.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := to.Do(request)
	if err != nil {
		for wrapped, ok := errors.AsType[*url.Error](err); ok; wrapped, ok = errors.AsType[*url.Error](err) {
			err = wrapped.Err // The others say the whole address.
		}

		return down(err)
	}
	defer func() { _ = response.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(response.Body, maxBody))
	if err != nil {
		return down("it stopped in the middle")
	}
	switch status := response.StatusCode; {
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return sdk.ErrGatewayKey
	case status == http.StatusNotFound:
		return sdk.ErrNotFound
	case status == http.StatusTooManyRequests, status >= 500, status >= 300 && status < 400:
		return down(status)
	case status >= 400:
		return &sdk.GatewayRefusal{Status: status, Body: answer}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(answer, out); err != nil {
		return down("it answered something else")
	}

	return nil
}
