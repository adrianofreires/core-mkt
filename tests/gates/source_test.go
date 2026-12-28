package gates_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

const repository = "github.com/adrianofreires/core-mkt"

// sourceOf finds the folder of a module, also of one that comes from another repository.
func sourceOf(t *testing.T, module sdk.Module) string {
	t.Helper()
	kind := reflect.TypeOf(module)
	if kind.Kind() == reflect.Pointer {
		kind = kind.Elem()
	}
	out, err := exec.CommandContext(t.Context(), "go", "list", "-f", "{{.Dir}}", kind.PkgPath()).Output()
	if err != nil {
		t.Fatalf("finding the source of %s: %v", kind.PkgPath(), err)
	}

	return strings.TrimSpace(string(out))
}

// Licenses that may be combined with the AGPL-3.0 of the Core.
var licenses = []string{
	"AGPL-3.0-only", "AGPL-3.0-or-later", "GPL-3.0-only", "GPL-3.0-or-later", "LGPL-3.0-only", "LGPL-3.0-or-later", "LGPL-2.1-or-later",
	"Apache-2.0", "MIT", "BSD-2-Clause", "BSD-3-Clause", "ISC", "MPL-2.0",
}

// readContract is the first gate, and the part of the others that needs no database. It reports whether the
// application starts with the module.
func readContract(found problems, entry modules.Entry, needed []modules.Entry, source string) bool {
	manifest := entry.Module.Manifest()
	raw, err := os.ReadFile(filepath.Join(source, "module.json"))
	if err != nil {
		found.add(contract, "the module has no module.json: %v", err)
	} else {
		var written sdk.Manifest
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&written); err != nil {
			found.add(contract, "module.json: %v", err)
		} else if !reflect.DeepEqual(written, manifest) {
			found.add(contract, "Manifest() is not what module.json says")
		}
	}
	if !slices.Contains(licenses, manifest.License) {
		found.add(contract, "the license %q is not one that the AGPL-3.0 accepts, by its SPDX name: %s", manifest.License, strings.Join(licenses, ", "))
	}

	if !reflect.DeepEqual(entry.Module.Migrations(), entry.Module.Migrations()) {
		found.add(again, "Migrations() is not the same each time that the application asks")
	}

	languages, _ := fs.Glob(entry.Module.Translations(), "lang/*.json")
	for _, locale := range i18n.Core().Locales() {
		if !slices.Contains(languages, "lang/"+locale+".json") {
			found.add(texts, "there is no lang/%s.json", locale)
		}
	}

	if manifest.UIMode != sdk.UIModeDeclarative {
		found.add(design, "ui_mode is %q, but the Core does not load the widgets of modules yet: use %q", manifest.UIMode, sdk.UIModeDeclarative)
	}
	if len(manifest.Permissions.Portal) > 0 && len(manifest.PortalPolicies) == 0 {
		found.add(portal, "there are permissions for clients, and no portal_policies for the agency to open")
	}
	if _, ok := entry.Module.(sdk.GuestResourceResolver); manifest.SupportsGuestLinks && !ok {
		found.add(portal, "supports_guest_links needs a sdk.GuestResourceResolver, which decides what a link still opens")
	}

	if _, err := modules.New(append(slices.Clone(needed), entry)); err != nil {
		if errors.Is(err, modules.ErrTexts) {
			found.add(texts, "%v", err)
		} else {
			found.add(contract, "%v", err)
		}

		return false
	}

	return true
}

// allowedImports are the packages of Go that a module may use: nothing that reaches the network, the files, or
// other programs. What a module needs from outside comes from the SDK.
var allowedImports = []string{
	"bytes", "cmp", "context", "database/sql", "embed", "encoding/base64", "encoding/csv", "encoding/hex", "encoding/json", "encoding/xml", "errors",
	"fmt", "hash/fnv", "html", "io", "io/fs", "iter", "maps", "math", "math/big", "math/bits", "net/url", "regexp", "slices", "sort", "strconv", "strings",
	"text/template", "time", "unicode", "unicode/utf8", "unicode/utf16",
}

var (
	otherSchemaRe = regexp.MustCompile(`(?i)(?:\b(?:FROM|JOIN|INTO|UPDATE|ONLY|TABLE|TRUNCATE|USING|EXISTS|REFERENCES|ON)\s+|,\s*|^)"?((?:mod|pack)_\w+|framework|public)"?\s*\.\s*"?\w`)
	writesCoreRe  = regexp.MustCompile(`(?i)\b(?:INSERT\s+INTO|UPDATE|DELETE\s+FROM|MERGE\s+INTO|TRUNCATE(?:\s+TABLE)?|(?:ALTER|DROP|CREATE)\s+\w+(?:\s+IF\s+(?:NOT\s+)?EXISTS)?)\s+(?:ONLY\s+)?"?core"?\.`)
	// What a module may read from the Core, as the migrations of the Core grant it to erp_module. The database
	// refuses the rest: here the author learns it before.
	coreNameRe    = regexp.MustCompile(`(?i)\bcore"?\s*\.\s*"?(\w+)"?(\s*\()?`)
	coreTables    = []string{"tenants", "users", "memberships", "roles", "parties", "party_roles", "party_relationships", "party_assignments"}
	coreFunctions = regexp.MustCompile(`^(?:rls_[a-z_]+|search_(?:text|rich))$`)
	onCoreRe      = regexp.MustCompile(`(?i)\b(?:GRANT|REVOKE|COMMENT|INDEX|TRIGGER|POLICY|RULE)\b[^;]*?\bON\s+(?:TABLE\s+|COLUMN\s+|FUNCTION\s+|SCHEMA\s+|ALL\s+\w+\s+IN\s+SCHEMA\s+)?(?:ONLY\s+)?"?core\b|\b(?:ALTER|DROP)\s+SCHEMA\s+"?core\b|\bSET\s+SCHEMA\b`)
	rolesRe       = regexp.MustCompile(`(?i)\b(?:CREATE|ALTER|DROP)\s+(?:ROLE|USER|GROUP)\b|\bALTER\s+DEFAULT\s+PRIVILEGES\b`)
	granteeRe     = regexp.MustCompile(`(?is)\bGRANT\b[^;]*?\bTO\s+([^;]*)`)
	pretendsRe    = regexp.MustCompile(`(?i)\bset_config\s*\(|\bSET\s+(?:LOCAL\s+|SESSION\s+)?"?(?:app\.|ROLE\b|AUTHORIZATION\b|row_security)`)
	commentRe     = regexp.MustCompile(`(?s)--[^\n]*|/\*.*?\*/`)
	screenFileRe  = regexp.MustCompile(`(?i)\.(?:[cm]?[jt]sx?|css|scss|less|html?|svg|vue|svelte|wasm|woff2?|ttf|otf)$`)
	colorRe       = regexp.MustCompile(`(?i)\b(?:rgba?|hsla?|oklch)\(|<\s*(?:script|style|iframe|svg|img)\b|\bjavascript:`)
	keyRe         = regexp.MustCompile(`^[a-z][a-z0-9_]*(?:\.[a-z0-9_]+)+$`)
)

// checkSQL finds what a statement of a module must not do. It reads text, so a name that the code puts
// together escapes it: there the policies of the database answer.
func checkSQL(found problems, schema, where, statement string) {
	statement = commentRe.ReplaceAllString(statement, " ")
	for _, match := range otherSchemaRe.FindAllStringSubmatch(statement, -1) {
		if !strings.EqualFold(match[1], schema) {
			found.add(database, "%s uses the schema %s, and a module has only %s", where, match[1], schema)
		}
	}
	if match := writesCoreRe.FindString(statement); match != "" {
		found.add(database, "%s changes the Core (%s): a module only reads it, and changes it through sdk.Tx", where, strings.TrimSuffix(match, "."))
	}
	if match := onCoreRe.FindString(statement); match != "" {
		found.add(database, "%s changes the Core (%s): a module changes only its own schema", where, match)
	}
	// A key of a text, such as core.bulk.gone, has no spaces.
	if strings.ContainsAny(statement, " \n\t") {
		for _, match := range coreNameRe.FindAllStringSubmatch(statement, -1) {
			name := strings.ToLower(match[1])
			if !slices.Contains(coreTables, name) && !(match[2] != "" && coreFunctions.MatchString(name)) {
				found.add(database, "%s uses core.%s, which the Core does not open to modules: sdk.Tx answers what you need from it", where, name)
			}
		}
	}
	if match := rolesRe.FindString(statement); match != "" {
		found.add(database, "%s changes the roles of the database (%s)", where, match)
	}
	for _, match := range granteeRe.FindAllStringSubmatch(statement, -1) {
		if !strings.EqualFold(strings.TrimSpace(match[1]), "erp_app") {
			found.add(database, "%s has a GRANT that is not only TO erp_app: the Core gives the role of the module the same", where)
		}
	}
	if match := pretendsRe.FindString(statement); match != "" {
		found.add(isolation, "%s changes who the database thinks is asking (%s)", where, match)
	}
}

// labelNames are the fields of the SDK that hold the key of a text.
var labelNames = []string{"Label", "Hint", "Empty", "Section", "Help", "Button", "Key", "Without", "Refusal"}

// labelCalls are the functions that take the key of a text first.
var labelCalls = []string{"LabelCell", "NoValue", "Say", "Text"}

// readSource reads the files of the module.
func readSource(t *testing.T, found problems, entry modules.Entry, source string) {
	t.Helper()
	manifest := entry.Module.Manifest()
	for _, migration := range entry.Module.Migrations() {
		checkSQL(found, manifest.Schema(), "the migration "+migration.Version, migration.UpSQL)
	}
	known := knownKeys(entry.Module)

	err := filepath.WalkDir(source, func(path string, file fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, _ := filepath.Rel(source, path)
		if file.IsDir() {
			if file.Name() == "node_modules" || file.Name() == "testdata" {
				return filepath.SkipDir
			}

			return nil
		}
		if screenFileRe.MatchString(name) {
			found.add(design, "%s is a file of a screen, and only the Core draws them (sdk.Resource)", name)
		}
		if filepath.Ext(name) != ".go" || strings.HasSuffix(name, "_test.go") {
			return nil
		}

		return readGo(found, manifest, known, name, path)
	})
	if err != nil {
		t.Fatalf("reading the source of %s: %v", entry.ID, err)
	}
}

func knownKeys(module sdk.Module) map[string]bool {
	known := map[string]bool{}
	if raw, err := fs.ReadFile(module.Translations(), "lang/"+i18n.Source+".json"); err == nil {
		var catalog map[string]string
		_ = json.Unmarshal(raw, &catalog) // The Core refuses a catalog that it cannot read.
		for key := range catalog {
			known[key] = true
		}
	}

	return known
}

// isKey also accepts the start of a key that the code completes, such as "projects.activity.changed_".
func isKey(known map[string]bool, text string) bool {
	if !strings.HasSuffix(text, "_") {
		return known[text]
	}
	for key := range known {
		if strings.HasPrefix(key, text) {
			return true
		}
	}

	return false
}

func readGo(found problems, manifest sdk.Manifest, known map[string]bool, name, path string) error {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, path, nil, 0)
	if err != nil {
		return err
	}
	at := func(node ast.Node) string { return name + ":" + strconv.Itoa(files.Position(node.Pos()).Line) }

	own := repository + "/modules/" + manifest.ID
	for _, one := range file.Imports {
		wanted, _ := strconv.Unquote(one.Path.Value)
		first, _, _ := strings.Cut(wanted, "/")
		switch {
		case wanted == repository+"/sdk", wanted == own, strings.HasPrefix(wanted, own+"/"), slices.Contains(allowedImports, wanted):
		case wanted == repository, strings.HasPrefix(wanted, repository+"/"):
			found.add(database, "%s imports %s: a module uses nothing of Core MKT but the SDK", at(one), wanted)
		case !strings.Contains(first, "."):
			found.add(database, "%s imports %s, which a module may not use", at(one), wanted)
		}
	}

	skip := map[ast.Node]bool{}
	for _, one := range file.Imports {
		skip[one.Path] = true
	}
	loose := func(value ast.Expr) {
		literal, ok := value.(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			return
		}
		if text, _ := strconv.Unquote(literal.Value); text != "" && !keyRe.MatchString(text) {
			found.add(texts, "%s shows the fixed text %q: write it in lang/, and use its key", at(literal), text)
		}
	}
	ast.Inspect(file, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.KeyValueExpr:
			if key, ok := node.Key.(*ast.Ident); ok && slices.Contains(labelNames, key.Name) {
				loose(node.Value)
			}
		case *ast.AssignStmt:
			for i, left := range node.Lhs {
				if field, ok := left.(*ast.SelectorExpr); ok && slices.Contains(labelNames, field.Sel.Name) && len(node.Rhs) == len(node.Lhs) {
					loose(node.Rhs[i])
				}
			}
		case *ast.CallExpr:
			if call, ok := node.Fun.(*ast.SelectorExpr); ok && slices.Contains(labelCalls, call.Sel.Name) && len(node.Args) > 0 {
				loose(node.Args[0])
			}
		case *ast.Field:
			if node.Tag != nil {
				skip[node.Tag] = true
			}
		case *ast.BasicLit:
			if node.Kind != token.STRING || skip[node] {
				return true
			}
			text, _ := strconv.Unquote(node.Value)
			checkSQL(found, manifest.Schema(), at(node), text)
			if match := colorRe.FindString(text); match != "" {
				found.add(design, "%s has %q: the look of a screen is of the Core", at(node), match)
			}
			// A name of three parts or more, below the module, is a text or a permission.
			if keyRe.MatchString(text) && strings.HasPrefix(text, manifest.ID+".") && strings.Count(text, ".") > 1 && !isKey(known, text) &&
				!slices.Contains(slices.Concat(manifest.Permissions.Agency, manifest.Permissions.Portal), text) &&
				!slices.ContainsFunc(manifest.PortalPolicies, func(policy sdk.PortalPolicyDef) bool { return policy.Key == text }) {
				found.add(texts, "%s uses the text %s, which lang/%s.json does not have", at(node), text, i18n.Source)
			}
		}

		return true
	})

	return nil
}
