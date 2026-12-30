package main

import (
	"os"
	"strings"
	"testing"
)

func TestTheGeneratedFileMatchesModulesYAML(t *testing.T) {
	raw, err := os.ReadFile("../../modules.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want, err := generate(raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../bootstrap/modules_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Error("bootstrap/modules_gen.go is out of date: run `go generate ./bootstrap`")
	}
}

func TestGenerateImportsEachModule(t *testing.T) {
	code, err := generate([]byte(`
schema_version: 1
core_sdk_version: "0.24.0"
modules:
  - {id: projects, source: ./modules/projects, version: 0.2.0, fixed: true}
  - {id: seo, source: example.com/seo, version: 1.0.0}
`))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`module1 "github.com/adrianofreires/core-mkt/modules/projects"`, `module2 "example.com/seo"`,
		`{ID: "projects", Version: "0.2.0", Module: module1.New(), Fixed: true}`, `{ID: "seo", Version: "1.0.0", Module: module2.New()}`,
	} {
		if !strings.Contains(string(code), want) {
			t.Errorf("the code lacks %s:\n%s", want, code)
		}
	}
}

func TestGenerateRefusesAFileThatItDoesNotUnderstand(t *testing.T) {
	const header = "schema_version: 1\ncore_sdk_version: \"0.24.0\"\n"
	for _, raw := range []string{
		"",
		"schema_version: 2\ncore_sdk_version: \"0.24.0\"\n",
		"schema_version: 1\ncore_sdk_version: \"0.17.0\"\n",
		header + "module: []\n",
		header + "modules: [{id: projects, version: 0.2.0}]\n",
		header + "modules: [{id: projects, source: ../elsewhere, version: 0.2.0}]\n",
		header + "modules: [{source: ./modules/projects, version: 0.2.0}]\n",
	} {
		if _, err := generate([]byte(raw)); err == nil {
			t.Errorf("%q: got no error", raw)
		}
	}
}
