// Package lang holds the translations. Texts of the ERP live in core/, one ICU MessageFormat
// catalog for each language (ADR-04). The files next to this one translate only the messages that
// the framework writes by itself, such as validation errors, in the framework's own format.
package lang

import "embed"

// Framework translates the framework's messages.
//
//go:embed *.json
var Framework embed.FS

// Core holds the catalogs of the ERP.
//
//go:embed core/*.json
var Core embed.FS
