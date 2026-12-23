package branding

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	cssVarNameRe  = regexp.MustCompile(`^--[a-z][a-z0-9-]{1,62}$`)
	cssSafeValRe  = regexp.MustCompile(`^[a-zA-Z0-9#%.,()/\s-]+$`)
	ErrInvalidCSS = errors.New("branding: invalid CSS variable name or value")
)

// RenderSSRStyleTag renders a deterministic, XSS-safe <style id="core-mkt-brand-tokens"> block
// for server-side injection into resources/views/app.html (ADR-04 zero-FOUC white-label).
//
// Only validated custom property names (--*) and safe CSS values are accepted; any attempt to
// inject semicolons, braces, quotes, or closing </style> tags is rejected.
func RenderSSRStyleTag(vars map[string]string) (string, error) {
	if len(vars) == 0 {
		return "", nil
	}

	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	b.WriteString(`<style id="core-mkt-brand-tokens">:root{`)
	for _, k := range keys {
		val := strings.TrimSpace(vars[k])
		if !cssVarNameRe.MatchString(k) || val == "" || !cssSafeValRe.MatchString(val) {
			return "", fmt.Errorf("%w: %q=%q", ErrInvalidCSS, k, val)
		}
		if strings.Contains(strings.ToLower(val), "expression") || strings.Contains(strings.ToLower(val), "url(") {
			return "", fmt.Errorf("%w: forbidden token in %q", ErrInvalidCSS, k)
		}
		b.WriteString(k)
		b.WriteByte(':')
		b.WriteString(val)
		b.WriteByte(';')
	}
	b.WriteString(`}</style>`)
	return b.String(), nil
}
