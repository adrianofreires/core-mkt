package sdk

import (
	"errors"
	"fmt"
	"regexp"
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
	semverRe = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)
)

// Validate verifies structural invariants of module.json before boot or CI certification.
func (m Manifest) Validate() error {
	if !slugRe.MatchString(m.ID) {
		return fmt.Errorf("sdk: invalid module id %q (must match ^[a-z][a-z0-9_]{1,47}$)", m.ID)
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
