// Command modules writes bootstrap/modules_gen.go, which compiles the modules of modules.yaml into
// the binary (ADR-03). Run `go generate ./bootstrap` after changing modules.yaml.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/format"
	"io"
	"log"
	"os"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/adrianofreires/core-mkt/sdk"
)

const repository = "github.com/adrianofreires/core-mkt"

var sourceRe = regexp.MustCompile(`^(\./)?[A-Za-z0-9][A-Za-z0-9._~/-]*$`)

type composition struct {
	SchemaVersion  int    `yaml:"schema_version"`
	CoreSDKVersion string `yaml:"core_sdk_version"`
	Modules        []struct {
		ID      string `yaml:"id"`
		Source  string `yaml:"source"`
		Version string `yaml:"version"`
		Fixed   bool   `yaml:"fixed"`
	} `yaml:"modules"`
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 3 {
		log.Fatal("usage: modules <modules.yaml> <output.go>")
	}
	raw, err := os.ReadFile(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	code, err := generate(raw)
	if err != nil {
		log.Fatalf("%s: %v", os.Args[1], err)
	}
	if err := os.WriteFile(os.Args[2], code, 0o644); err != nil {
		log.Fatal(err)
	}
}

func generate(raw []byte) ([]byte, error) {
	var c composition
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if c.SchemaVersion != 1 {
		return nil, fmt.Errorf("schema_version must be 1, got %d", c.SchemaVersion)
	}
	if c.CoreSDKVersion != sdk.Version {
		return nil, fmt.Errorf("core_sdk_version must be %s, the version of sdk/, got %q", sdk.Version, c.CoreSDKVersion)
	}

	var imports, entries strings.Builder
	for i, m := range c.Modules {
		if m.ID == "" || m.Version == "" || !sourceRe.MatchString(m.Source) || strings.Contains(m.Source, "..") {
			return nil, fmt.Errorf("module %d needs an id, a version, and a source such as ./modules/projects or a Go import path", i+1)
		}
		path := m.Source
		if local, ok := strings.CutPrefix(path, "./"); ok {
			path = repository + "/" + local
		}
		fmt.Fprintf(&imports, "\tmodule%d %q\n", i+1, path)
		fixed := ""
		if m.Fixed {
			fixed = ", Fixed: true"
		}
		fmt.Fprintf(&entries, "\t{ID: %q, Version: %q, Module: module%d.New()%s},\n", m.ID, m.Version, i+1, fixed)
	}

	return format.Source([]byte(`// Code generated from modules.yaml by scripts/modules; DO NOT EDIT.

package bootstrap

import (
	"` + repository + `/internal/core/modules"
` + imports.String() + `)

var declared = []modules.Entry{
` + entries.String() + `}
`))
}
