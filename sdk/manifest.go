package sdk

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// ModuleKind distinguishes domain modules from regional Country Packs (ADR-03).
type ModuleKind string

const (
	ModuleKindDomain      ModuleKind = "domain_module"
	ModuleKindCountryPack ModuleKind = "country_pack"
)

// UIMode declares whether a module relies solely on Level 1 Archetypes or ships
// a Level 2A Vite ESM widget bundle (ADR-04 / EM-36).
type UIMode string

const (
	UIModeDeclarative UIMode = "declarative"
	UIModeHybrid      UIMode = "hybrid"
)

// PermissionsManifest separates agency and portal permissions structurally (ADR-01).
type PermissionsManifest struct {
	Agency []string `json:"agency"`
	Portal []string `json:"portal"`
}

// PortalPolicyDef declares a closed-by-default Client Portal policy toggle (ADR-02).
type PortalPolicyDef struct {
	Key            string `json:"policy_key"`
	DefaultEnabled bool   `json:"default_enabled"`
	DescriptionKey string `json:"description_key"`
}

// Manifest mirrors the required embedded `module.json` contract (ADR-03).
type Manifest struct {
	ID                  string              `json:"id"`
	Version             string              `json:"version"`
	CoreSDKVersion      string              `json:"core_sdk_version"`
	Kind                ModuleKind          `json:"kind"`
	License             string              `json:"license"`
	DBSchema            string              `json:"db_schema"`
	Requires            []string            `json:"requires"`
	Enhances            []string            `json:"enhances"`
	UIMode              UIMode              `json:"ui_mode"`
	SupportsGuestLinks  bool                `json:"supports_guest_links"`
	GuestAllowedActions []string            `json:"guest_allowed_actions,omitempty"`
	Permissions         PermissionsManifest `json:"permissions"`
	PortalPolicies      []PortalPolicyDef   `json:"portal_policies,omitempty"`
	Emits               []string            `json:"emits,omitempty"`
	Subscribes          []string            `json:"subscribes,omitempty"`
}

var (
	slugRe   = regexp.MustCompile(`^[a-z][a-z0-9_]{1,47}$`)
	keyRe    = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)
	semverRe = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)
)

// Validate verifies structural invariants of module.json before boot or CI certification.
func (m Manifest) Validate() error {
	if !slugRe.MatchString(m.ID) {
		return fmt.Errorf("sdk: invalid module id %q (must match ^[a-z][a-z0-9_]{1,47}$)", m.ID)
	}
	if m.ID == "core" {
		return errors.New("sdk: the module id \"core\" belongs to the Core")
	}
	if !semverRe.MatchString(m.Version) {
		return fmt.Errorf("sdk: module %q has invalid SemVer version %q", m.ID, m.Version)
	}
	if strings.TrimSpace(m.CoreSDKVersion) == "" {
		return fmt.Errorf("sdk: module %q must declare core_sdk_version", m.ID)
	}
	if strings.TrimSpace(m.License) == "" {
		return fmt.Errorf("sdk: module %q must declare an AGPL-3.0 compatible license", m.ID)
	}

	switch m.Kind {
	case ModuleKindDomain:
		expected := "mod_" + m.ID
		if m.DBSchema != "" && m.DBSchema != expected {
			return fmt.Errorf("sdk: domain module %q db_schema must be %q, got %q", m.ID, expected, m.DBSchema)
		}
	case ModuleKindCountryPack:
		expected := "pack_" + m.ID
		if m.DBSchema != "" && m.DBSchema != expected {
			return fmt.Errorf("sdk: country pack %q db_schema must be %q, got %q", m.ID, expected, m.DBSchema)
		}
	default:
		return fmt.Errorf("sdk: module %q has unsupported kind %q", m.ID, m.Kind)
	}

	if m.UIMode != UIModeDeclarative && m.UIMode != UIModeHybrid {
		return fmt.Errorf("sdk: module %q has unsupported ui_mode %q", m.ID, m.UIMode)
	}

	for _, req := range m.Requires {
		if req == m.ID {
			return fmt.Errorf("sdk: module %q cannot require itself", m.ID)
		}
	}

	seen := map[string]bool{}
	for _, key := range slices.Concat(m.Permissions.Agency, m.Permissions.Portal) {
		if !keyRe.MatchString(key) || !strings.HasPrefix(key, m.ID+".") {
			return fmt.Errorf("sdk: permission %q must be lowercase and start with %q", key, m.ID+".")
		}
		if seen[key] {
			return fmt.Errorf("sdk: module %q declares the permission %q twice", m.ID, key)
		}
		seen[key] = true
	}

	for _, pol := range m.PortalPolicies {
		if pol.DefaultEnabled {
			return fmt.Errorf("sdk: portal policy %q in module %q must be closed by default (EM-04)", pol.Key, m.ID)
		}
		if !strings.HasPrefix(pol.Key, m.ID+".") {
			return fmt.Errorf("sdk: portal policy %q must be namespaced with %q", pol.Key, m.ID+".")
		}
	}

	if m.SupportsGuestLinks && len(m.GuestAllowedActions) == 0 {
		return errors.New("sdk: supports_guest_links requires at least one entry in guest_allowed_actions")
	}

	return nil
}

// Schema returns the only database schema that the module writes to.
func (m Manifest) Schema() string {
	if m.Kind == ModuleKindCountryPack {
		return "pack_" + m.ID
	}

	return "mod_" + m.ID
}

// NameKey is the text with the name of the module.
func (m Manifest) NameKey() string { return m.ID + ".module.name" }

// DescriptionKey is the text that says what the module is for.
func (m Manifest) DescriptionKey() string { return m.ID + ".module.description" }

// PermissionTextKey is the text that says what a permission of the module allows: "projects.tasks.write"
// has the text "projects.permissions.tasks_write".
func (m Manifest) PermissionTextKey(permission string) string {
	return m.ID + ".permissions." + strings.ReplaceAll(strings.TrimPrefix(permission, m.ID+"."), ".", "_")
}
