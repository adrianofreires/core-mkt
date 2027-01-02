// Package gates_test certifies the modules: every module that this repository compiles, and the example of the
// guide, has to pass the seven gates of ADR-03. `make certify` runs it, and so does CI.
//
// The gates find mistakes, not bad intentions. A module is code of the same binary: whoever adds one to
// modules.yaml still reads it first.
package gates_test

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/bootstrap"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/modules/example"
	"github.com/adrianofreires/core-mkt/modules/examplepay"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/tests"
)

type gate int

const (
	contract  gate = iota + 1 // module.json, what it requires, and no collisions.
	again                     // Starting, migrating, and turning on more than once.
	database                  // Only its own schema, with forced Row-Level Security in every table.
	isolation                 // Nothing between agencies, nor beyond the data scope of a person.
	portal                    // Nothing to clients and guests, and no change in a Portal Preview.
	texts                     // Every text in every language, and none outside of the catalogs.
	design                    // Nothing on the screens but what the Core draws.
)

var gateNames = map[gate]string{
	contract: "contract", again: "again", database: "database", isolation: "isolation", portal: "portal", texts: "texts", design: "design",
}

// problems are what a module has to correct, by gate.
type problems map[gate][]string

func (p problems) add(g gate, format string, args ...any) {
	if text := fmt.Sprintf(format, args...); !slices.Contains(p[g], text) {
		p[g] = append(p[g], text)
	}
}

func TestMain(m *testing.M) { tests.Main(m) }

func exampleEntry() modules.Entry { return entryOf(example.New()) }

func entryOf(module sdk.Module) modules.Entry {
	return modules.Entry{ID: module.Manifest().ID, Version: module.Manifest().Version, Module: module}
}

func TestEveryModulePassesTheGates(t *testing.T) {
	all := append(bootstrap.Modules(), exampleEntry(), entryOf(examplepay.New()))
	wanted, found := os.Getenv("MODULE"), false
	for _, entry := range all {
		if wanted != "" && wanted != entry.ID {
			continue
		}
		found = true
		t.Run(entry.ID, func(t *testing.T) {
			t.Parallel()
			result := certify(t, entry, required(t, all, entry), sourceOf(t, entry.Module))
			for g := contract; g <= design; g++ {
				t.Run(fmt.Sprintf("%d_%s", g, gateNames[g]), func(t *testing.T) {
					for _, problem := range result[g] {
						t.Error(problem)
					}
				})
			}
		})
	}
	if !found {
		t.Errorf("there is no module %q: is it in modules.yaml, and did you run `go generate ./bootstrap`?", wanted)
	}
}

// required returns the modules that one needs, and nothing else: a module that uses another one without
// declaring it fails.
func required(t *testing.T, all []modules.Entry, entry modules.Entry) (needed []modules.Entry) {
	t.Helper()
	var visit func(ids []string)
	visit = func(ids []string) {
		for _, id := range ids {
			at := slices.IndexFunc(all, func(other modules.Entry) bool { return other.ID == id })
			if at < 0 || id == entry.ID || slices.ContainsFunc(needed, func(other modules.Entry) bool { return other.ID == id }) {
				continue // The first gate reports what is missing.
			}
			needed = append(needed, all[at])
			visit(all[at].Module.Manifest().Requires)
		}
	}
	visit(entry.Module.Manifest().Requires)

	return needed
}

// certify returns what is wrong with a module. A gate that cannot run, because of an earlier one, has nothing.
func certify(t *testing.T, entry modules.Entry, needed []modules.Entry, source string) problems {
	t.Helper()
	found := problems{}
	readSource(t, found, entry, source)
	if !readContract(found, entry, needed, source) {
		return found
	}
	if provider, ok := entry.Module.(sdk.GatewayProvider); ok {
		for _, one := range provider.Gateways() {
			checkGateway(t, found, &modules.Gateway{Module: entry.ID, Gateway: one})
		}
	}
	lab, ok := newLab(t, found, entry, needed)
	if !ok {
		return found
	}
	lab.try(t, found)

	return found
}

func (p problems) String() string {
	var lines []string
	for g := contract; g <= design; g++ {
		for _, problem := range p[g] {
			lines = append(lines, fmt.Sprintf("gate %d (%s): %s", g, gateNames[g], problem))
		}
	}

	return strings.Join(lines, "\n")
}
