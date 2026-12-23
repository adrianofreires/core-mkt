package tenancy

import (
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
)

// HostScope controls which application surfaces a verified domain may serve (ADR-01).
type HostScope string

const (
	HostScopeBoth       HostScope = "both"
	HostScopeAgencyOnly HostScope = "agency_only"
	HostScopePortalOnly HostScope = "portal_only"
)

// DomainKind differentiates platform subdomains from tenant-owned custom domains.
type DomainKind string

const (
	DomainKindPlatformSubdomain DomainKind = "platform_subdomain"
	DomainKindCustomDomain      DomainKind = "custom_domain"
)

var (
	// ErrInvalidHost indicates a malformed, IP-literal, or spoofed Host header.
	ErrInvalidHost = errors.New("tenancy: invalid host")
	// ErrTenantNotFound indicates no active, verified tenant domain matched the request host.
	ErrTenantNotFound = errors.New("tenancy: tenant not found")
	// ErrOutOfScope indicates the requested route surface is forbidden for this domain's host_scope.
	ErrOutOfScope = errors.New("tenancy: route surface out of domain scope")
)

// NormalizeHost validates and canonicalizes an HTTP Host value into a lowercase DNS hostname.
//
// Security guarantees (ADR-01 anti-spoofing):
//   - Rejects empty strings, whitespace, commas, schemes, paths, userinfo, and control characters.
//   - Strips a valid numeric port if present, while rejecting IPv4 and IPv6 literals.
//   - Rejects single-label bare hosts (e.g. "localhost") while allowing multi-label dev hosts
//     such as "agency.localhost" alongside standard RFC 1123 FQDNs.
func NormalizeHost(raw string) (string, error) {
	if raw == "" {
		return "", ErrInvalidHost
	}
	if strings.ContainsAny(raw, " \t\r\n/,\\@?#") {
		return "", ErrInvalidHost
	}

	host := raw
	if strings.Contains(host, ":") {
		h, portStr, err := net.SplitHostPort(host)
		if err != nil {
			return "", ErrInvalidHost
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return "", ErrInvalidHost
		}
		host = h
	}

	// Reject IPv6 bracketed or raw IP literals.
	if strings.ContainsAny(host, "[]") || net.ParseIP(host) != nil {
		return "", ErrInvalidHost
	}

	host = strings.ToLower(host)
	// Strip at most one trailing DNS root dot; double dots remain invalid below.
	host = strings.TrimSuffix(host, ".")

	if len(host) == 0 || len(host) > 253 {
		return "", ErrInvalidHost
	}

	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return "", ErrInvalidHost
	}

	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return "", ErrInvalidHost
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return "", ErrInvalidHost
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			isLower := c >= 'a' && c <= 'z'
			isDigit := c >= '0' && c <= '9'
			if !isLower && !isDigit && c != '-' {
				return "", ErrInvalidHost
			}
		}
	}

	return host, nil
}

// ExtractRequestHost resolves the canonical hostname from an incoming HTTP request.
//
// When trustForwardedHost is false (recommended default unless explicitly behind a trusted
// reverse proxy that overwrites X-Forwarded-Host), X-Forwarded-Host is completely ignored
// to prevent host header spoofing.
func ExtractRequestHost(r *http.Request, trustForwardedHost bool) (string, error) {
	if r == nil {
		return "", ErrInvalidHost
	}

	if trustForwardedHost {
		vals := r.Header.Values("X-Forwarded-Host")
		if len(vals) > 1 {
			return "", ErrInvalidHost
		}
		if len(vals) == 1 && vals[0] != "" {
			return NormalizeHost(vals[0])
		}
	}

	return NormalizeHost(r.Host)
}
