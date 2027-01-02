package arch_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/schema"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file is the executable form of the isolation contract (ADR-01 / ADR-02 / EM-38 .. EM-42).
// Every table in the `core` schema must be listed in isolationMatrix or globalCatalogs, otherwise
// TestIsolationMatrixCoversEveryCoreTable fails: a new table cannot ship without an explicit decision
// about who reads and who writes it.

// globalCatalogs hold no tenant data; the application may read but never write them.
var globalCatalogs = []string{"permissions", "portal_policy_definitions", "schema_migrations"}

// fixture is one fully populated agency. Both agencies are seeded identically, so any leak between
// them shows up as a wrong row count.
type fixture struct{ n int }

func (f fixture) id(k int) string {
	return fmt.Sprintf("01940000-0000-7000-8%03d-0000000007%02d", f.n, k)
}

func (f fixture) tenant() string        { return f.id(1) }
func (f fixture) userAdmin() string     { return f.id(11) }
func (f fixture) userStaff() string     { return f.id(12) }
func (f fixture) userClient1() string   { return f.id(13) }
func (f fixture) userClient2() string   { return f.id(14) }
func (f fixture) roleAgency() string    { return f.id(21) }
func (f fixture) rolePortal() string    { return f.id(22) }
func (f fixture) party1() string        { return f.id(31) } // client_visible, assigned to staff
func (f fixture) party2() string        { return f.id(32) } // client_visible, another client
func (f fixture) party3() string        { return f.id(33) } // internal_only prospect, created by staff
func (f fixture) contact1() string      { return f.id(34) } // contact of client 1, created by admin
func (f fixture) contact2() string      { return f.id(35) } // contact of client 2, created by admin
func (f fixture) contact3() string      { return f.id(36) } // contact of the prospect, created by staff
func (f fixture) memberAdmin() string   { return f.id(41) }
func (f fixture) memberStaff() string   { return f.id(42) }
func (f fixture) memberClient1() string { return f.id(43) }
func (f fixture) memberClient2() string { return f.id(44) }
func (f fixture) resource() string      { return f.id(51) }
func (f fixture) link1() string         { return f.id(52) }
func (f fixture) fresh() string         { return f.id(99) }

// actor is a request identity. "system" and "none" are opened specially by asActor.
type actor struct {
	name string
	kind string // value stored in audit_logs.actor_type
	tc   func(f fixture) sdk.TenantContext
}

func (a actor) context(f fixture) sdk.TenantContext {
	if a.tc == nil {
		return sdk.TenantContext{}
	}
	tc := a.tc(f)
	tc.TenantID = f.tenant()
	return tc
}

func agencyActor(name string, scope sdk.DataScope, staff, preview bool) actor {
	return actor{name: name, kind: "agency_member", tc: func(f fixture) sdk.TenantContext {
		tc := sdk.TenantContext{
			ActorType: sdk.ActorAgencyMember, DataScope: scope, IsPreview: preview,
			UserID: f.userAdmin(), MembershipID: f.memberAdmin(),
		}
		if staff {
			tc.UserID, tc.MembershipID = f.userStaff(), f.memberStaff()
		}
		return tc
	}}
}

func clientActor(name string, preview bool) actor {
	return actor{name: name, kind: "client_user", tc: func(f fixture) sdk.TenantContext {
		return sdk.TenantContext{
			ActorType: sdk.ActorClientUser, DataScope: sdk.DataScopeOwnOnly, IsPreview: preview,
			UserID: f.userClient1(), MembershipID: f.memberClient1(), PartyID: f.party1(),
		}
	}}
}

var matrixActors = []actor{
	agencyActor("admin", sdk.DataScopeAll, false, false),
	agencyActor("staff_accounts", sdk.DataScopeAssignedAccounts, true, false),
	agencyActor("staff_records", sdk.DataScopeAssignedRecords, true, false),
	agencyActor("staff_own", sdk.DataScopeOwnOnly, true, false),
	agencyActor("staff_no_scope", "", true, false),
	{name: "api", kind: "api_client", tc: func(fixture) sdk.TenantContext {
		return sdk.TenantContext{ActorType: sdk.ActorAPIClient, DataScope: sdk.DataScopeAll}
	}},
	clientActor("client", false),
	{name: "guest", kind: "guest_token", tc: func(f fixture) sdk.TenantContext {
		return sdk.TenantContext{
			ActorType: sdk.ActorGuestToken, PartyID: f.party1(),
			GuestResourceID: f.resource(), GuestModuleID: "projects",
		}
	}},
	clientActor("preview_client", true),
	agencyActor("preview_agency", sdk.DataScopeAll, false, true),
	{name: "system", kind: "system"},
	{name: "none", kind: "system"},
}

// tableRule states, for one table, how many rows of its own agency each actor sees and which writes
// succeed ("I", "U", "D"). An actor that is absent from a map sees nothing or writes nothing.
type tableRule struct {
	rows   map[string]int
	writes map[string]string
	// affected overrides, per actor, how many rows an unfiltered UPDATE or DELETE reaches when that is
	// fewer than the rows it can read.
	affected map[string]int
	// update is a SET clause that reads no column: PostgreSQL then skips SELECT policies, which
	// exposes UPDATE policies that are too permissive on their own.
	update string
	// insert returns a valid row of agency f authored by a (whose context is tc).
	insert func(f fixture, a actor, tc sdk.TenantContext) (string, []any)
	// noTenantColumn marks identity tables, whose agency boundary is the membership.
	noTenantColumn bool
}

// ownMember is the membership of the actor, or that of the admin for an actor that has none.
func ownMember(f fixture, tc sdk.TenantContext) string {
	if tc.MembershipID == "" {
		return f.memberAdmin()
	}

	return tc.MembershipID
}

var isolationMatrix = map[string]tableRule{
	"tenants": {
		rows: map[string]int{
			"admin": 1, "staff_accounts": 1, "staff_records": 1, "staff_own": 1, "staff_no_scope": 1, "api": 1,
			"client": 1, "guest": 1, "preview_client": 1, "preview_agency": 1, "system": 1,
		},
		writes: map[string]string{"admin": "U"},
		update: `display_name = 'changed'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.tenants (id, slug, display_name) VALUES ($1, 'matrix-new', 'New')`, []any{f.fresh()}
		},
		noTenantColumn: true,
	},
	"tenant_domains": {
		rows: map[string]int{
			"admin": 1, "staff_accounts": 1, "staff_records": 1, "staff_own": 1, "staff_no_scope": 1,
			"api": 1, "preview_agency": 1, "system": 1,
		},
		writes: map[string]string{"admin": "ID", "system": "U"},
		update: `tls_status = 'failed'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.tenant_domains (id, tenant_id, hostname, host_scope, kind)
				VALUES ($1, $2, 'new.matrix.test', 'both', 'custom_domain')`, []any{f.fresh(), f.tenant()}
		},
	},
	"tenant_modules": {
		rows: map[string]int{
			"admin": 1, "staff_accounts": 1, "staff_records": 1, "staff_own": 1, "staff_no_scope": 1,
			"api": 1, "preview_agency": 1, "system": 1,
		},
		writes: map[string]string{"admin": "IUD"},
		update: `enabled = TRUE`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.tenant_modules (tenant_id, module_id, installed_version) VALUES ($1, 'finance', '1.0.0')`, []any{f.tenant()}
		},
	},
	"users": {
		// Limited staff see the team plus the contacts of their own accounts.
		rows: map[string]int{
			"admin": 4, "staff_accounts": 3, "staff_records": 3, "staff_own": 2, "staff_no_scope": 1, "api": 4,
			"client": 1, "preview_client": 1, "preview_agency": 4, "system": 4,
		},
		writes: map[string]string{"system": "IU"},
		update: `full_name = 'changed'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.users (id, email, full_name) VALUES ($1, 'new@matrix.test', 'New')`, []any{f.fresh()}
		},
		noTenantColumn: true,
	},
	"user_credentials": {
		rows:   map[string]int{"system": 4},
		writes: map[string]string{"system": "IU"},
		update: `password_hash = 'changed'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.user_credentials (tenant_id, user_id, password_hash) VALUES ($1, $2, 'stolen')`, []any{f.tenant(), f.userAdmin()}
		},
	},
	"roles": {
		rows: map[string]int{
			"admin": 2, "staff_accounts": 2, "staff_records": 2, "staff_own": 2, "staff_no_scope": 2,
			"api": 2, "preview_agency": 2, "system": 2,
		},
		writes: map[string]string{"admin": "IUD", "system": "IUD"},
		update: `custom_name = 'changed'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.roles (id, tenant_id, slug, custom_name, actor_scope) VALUES ($1, $2, 'new_role', 'New', 'agency')`, []any{f.fresh(), f.tenant()}
		},
	},
	"role_permissions": {
		rows: map[string]int{
			"admin": 2, "staff_accounts": 2, "staff_records": 2, "staff_own": 2, "staff_no_scope": 2,
			"api": 2, "preview_agency": 2, "system": 2,
		},
		writes: map[string]string{"admin": "IUD", "system": "IUD"},
		update: `created_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope) VALUES ($1, $2, 'core.tenants.manage', 'agency')`, []any{f.tenant(), f.roleAgency()}
		},
	},
	"parties": {
		rows: map[string]int{
			// Three clients, each with a contact.
			"admin": 6, "staff_accounts": 2, "staff_records": 4, "staff_own": 2, "api": 6,
			"client": 1, "guest": 1, "preview_client": 1, "preview_agency": 6, "system": 6,
		},
		writes: map[string]string{
			"system": "ID", "admin": "IUD", "api": "IUD", "staff_records": "IUD", "staff_own": "IUD",
			"staff_accounts": "UD", // cannot create an account it would not be assigned to
		},
		update: `legal_name = 'changed'`,
		insert: func(f fixture, _ actor, tc sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.parties (id, tenant_id, kind, display_name, created_by) VALUES ($1, $2, 'organization', 'New', NULLIF($3, '')::uuid)`, []any{f.fresh(), f.tenant(), tc.UserID}
		},
	},
	"legal_identifiers": {
		// Seeded with one document of the agency itself, one of client 1, and one of client 2.
		rows: map[string]int{
			"admin": 3, "staff_accounts": 2, "staff_records": 2, "staff_own": 1, "api": 3,
			"client": 1, "preview_client": 1, "preview_agency": 3, "system": 3,
		},
		writes:   map[string]string{"admin": "IUD", "staff_accounts": "IUD", "staff_records": "IUD", "api": "IUD", "system": "I"},
		affected: map[string]int{"staff_accounts": 1, "staff_records": 1, "api": 2}, // never the agency's own
		update:   `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.legal_identifiers (id, tenant_id, party_id, country_code, kind, value) VALUES ($1, $2, $3, 'PT', 'vat', '999')`, []any{f.fresh(), f.tenant(), f.party1()}
		},
	},
	"party_roles": {
		rows: map[string]int{
			"admin": 3, "staff_accounts": 1, "staff_records": 2, "staff_own": 1, "api": 3, "preview_agency": 3, "system": 3,
		},
		writes: map[string]string{"system": "I"},
		update: `created_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.party_roles (tenant_id, party_id, role_type) VALUES ($1, $2, 'supplier')`, []any{f.tenant(), f.party1()}
		},
	},
	"party_relationships": {
		rows: map[string]int{
			"admin": 3, "staff_accounts": 1, "staff_records": 2, "staff_own": 1, "api": 3, "preview_agency": 3, "system": 3,
		},
		writes: map[string]string{
			"admin": "U", "staff_accounts": "U", "staff_records": "U", "staff_own": "U", "api": "U", "system": "IUD",
		},
		update: `job_title = 'changed'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.party_relationships (tenant_id, source_party_id, target_party_id, relation_type) VALUES ($1, $2, $3, 'contact_of')`, []any{f.tenant(), f.contact2(), f.party1()}
		},
	},
	"party_logos": {
		// Clients 1 and 2 have a logo, and each one is as visible as its client.
		rows:   map[string]int{"admin": 2, "staff_accounts": 1, "staff_records": 1, "api": 2, "preview_agency": 2, "system": 2},
		writes: map[string]string{"admin": "IUD", "staff_accounts": "IUD", "staff_records": "IUD", "api": "IUD", "system": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.party_logos (tenant_id, party_id, image, checksum) VALUES ($1, $2, 'png', repeat('0', 64))`, []any{f.tenant(), f.contact1()}
		},
	},
	"party_addresses": {
		// Clients 1 and 2 have one, as visible as the client.
		rows:   map[string]int{"admin": 2, "staff_accounts": 1, "staff_records": 1, "api": 2, "preview_agency": 2, "system": 2},
		writes: map[string]string{"admin": "IUD", "staff_accounts": "IUD", "staff_records": "IUD", "api": "IUD", "system": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.party_addresses (tenant_id, party_id, city) VALUES ($1, $2, 'Porto')`, []any{f.tenant(), f.contact1()}
		},
	},
	"client_groups": {
		// Everyone chooses among them, and only who sees the whole agency changes them.
		rows: map[string]int{
			"admin": 1, "staff_accounts": 1, "staff_records": 1, "staff_own": 1, "staff_no_scope": 1,
			"api": 1, "preview_agency": 1, "system": 1,
		},
		writes: map[string]string{"admin": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.client_groups (id, tenant_id, name) VALUES ($1, $2, 'New')`, []any{f.fresh(), f.tenant()}
		},
	},
	"client_group_links": {
		// Clients 1 and 2 are in the group, which is as visible as the client.
		rows:   map[string]int{"admin": 2, "staff_accounts": 1, "staff_records": 1, "api": 2, "preview_agency": 2, "system": 2},
		writes: map[string]string{"admin": "IUD", "staff_accounts": "IUD", "staff_records": "IUD", "api": "IUD", "system": "IUD"},
		update: `created_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.client_group_links (tenant_id, party_id, group_id) VALUES ($1, $2, $3)`, []any{f.tenant(), f.contact1(), f.id(89)}
		},
	},
	"client_notes": {
		// One of the owner and one of the staff, both about client 1. Each person reads only their own.
		rows:   map[string]int{"admin": 1, "staff_accounts": 1, "staff_records": 1, "preview_agency": 1, "system": 2},
		writes: map[string]string{"admin": "IUD", "staff_accounts": "IUD", "staff_records": "IUD"},
		update: `created_at = NOW()`,
		insert: func(f fixture, _ actor, tc sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.client_notes (id, tenant_id, party_id, membership_id, body) VALUES ($1, $2, $3, $4, 'Hi')`,
				[]any{f.fresh(), f.tenant(), f.party1(), ownMember(f, tc)}
		},
	},
	"member_profiles": {
		// Of the owner. The Core decides who reaches whom, as with second factors, and only then touches it.
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `phone = 'changed'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.member_profiles (tenant_id, membership_id) VALUES ($1, $2)`, []any{f.tenant(), f.memberStaff()}
		},
	},
	"member_photos": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.member_photos (tenant_id, membership_id, image, checksum) VALUES ($1, $2, 'png', repeat('0', 64))`, []any{f.tenant(), f.memberStaff()}
		},
	},
	"member_notes": {
		// One of the owner and one of the staff, both about the owner. Each person reads only their own.
		rows: map[string]int{
			"admin": 1, "staff_accounts": 1, "staff_records": 1, "staff_own": 1, "staff_no_scope": 1, "preview_agency": 1, "system": 2,
		},
		writes: map[string]string{
			"admin": "IUD", "staff_accounts": "IUD", "staff_records": "IUD", "staff_own": "IUD", "staff_no_scope": "IUD", "system": "D",
		},
		update: `created_at = NOW()`,
		insert: func(f fixture, _ actor, tc sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.member_notes (id, tenant_id, about_id, membership_id, body) VALUES ($1, $2, $3, $4, 'Hi')`,
				[]any{f.fresh(), f.tenant(), f.memberAdmin(), ownMember(f, tc)}
		},
	},
	"party_changes": {
		// Clients 1 and 2 have a change, as visible as the client. Nobody rewrites the past. The system writes what a contact changed.
		rows:   map[string]int{"admin": 2, "staff_accounts": 1, "staff_records": 1, "api": 2, "preview_agency": 2},
		writes: map[string]string{"admin": "I", "staff_accounts": "I", "staff_records": "I", "api": "I", "system": "I"},
		update: `changes = '{}'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.party_changes (id, tenant_id, party_id, changes) VALUES (gen_random_uuid(), $1, $2, '{}')`, []any{f.tenant(), f.contact1()}
		},
	},
	"tenant_logos": {
		// The sign-in page shows it, so the system reads it. Only who sees the whole agency changes it.
		rows:   map[string]int{"admin": 1, "preview_agency": 1, "system": 1},
		writes: map[string]string{"admin": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.tenant_logos (tenant_id, image, checksum) VALUES ($1, 'png', repeat('0', 64))`, []any{f.tenant()}
		},
	},
	"sequences": {
		rows: map[string]int{
			"admin": 1, "staff_accounts": 1, "staff_records": 1, "staff_own": 1, "staff_no_scope": 1,
			"api": 1, "preview_agency": 1, "system": 1,
		},
		writes: map[string]string{
			"admin": "IU", "staff_accounts": "IU", "staff_records": "IU", "staff_own": "IU", "staff_no_scope": "IU", "api": "IU", "system": "IU",
		},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.sequences (tenant_id, scope_key, period_key, prefix_template) VALUES ($1, 'projects.project', '2027', 'PRJ-')`, []any{f.tenant()}
		},
	},
	"tags": {
		rows: map[string]int{
			"admin": 1, "staff_accounts": 1, "staff_records": 1, "staff_own": 1, "staff_no_scope": 1,
			"api": 1, "preview_agency": 1, "system": 1,
		},
		writes: map[string]string{
			"admin": "IUD", "staff_accounts": "I", "staff_records": "I", "staff_own": "I", "staff_no_scope": "I", "api": "I", "system": "I",
		},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.tags (id, tenant_id, name) VALUES ($1, $2, 'New')`, []any{f.fresh(), f.tenant()}
		},
	},
	"holidays": {
		// Everyone counts days with them, and only who sees the whole agency changes them.
		rows: map[string]int{
			"admin": 1, "staff_accounts": 1, "staff_records": 1, "staff_own": 1, "staff_no_scope": 1,
			"api": 1, "preview_agency": 1, "system": 1,
		},
		writes: map[string]string{"admin": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.holidays (id, tenant_id, name, first_day, last_day) VALUES ($1, $2, 'New', '2030-01-01', '2030-01-01')`, []any{f.fresh(), f.tenant()}
		},
	},
	"automations": {
		// Only who sees the whole agency chooses its rules.
		rows:   map[string]int{"admin": 1, "preview_agency": 1, "system": 1},
		writes: map[string]string{"admin": "IUD", "system": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.automations (tenant_id, rule, enabled) VALUES ($1, 'projects.task.late', true)`, []any{f.tenant()}
		},
	},
	"mail_templates": {
		// The worker only reads them, and only who sees the whole agency writes them.
		rows:   map[string]int{"admin": 1, "preview_agency": 1, "system": 1},
		writes: map[string]string{"admin": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.mail_templates (tenant_id, template, locale, subject, body) VALUES ($1, 'reset', 'pt-BR', 'A', 'B')`, []any{f.tenant()}
		},
	},
	"automation_runs": {
		rows:   map[string]int{"admin": 1, "preview_agency": 1, "system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `already = 1`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.automation_runs (id, tenant_id, rule, ran_at) VALUES ($1, $2, 'projects.task.late', NOW())`, []any{f.fresh(), f.tenant()}
		},
	},
	"automation_marks": {
		// What each person heard is only for the Core.
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `told_on = '2030-01-02'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.automation_marks (tenant_id, rule, membership_id, mark, told_on) VALUES ($1, 'projects.task.late', $2, '', '2030-01-01')`,
				[]any{f.tenant(), f.memberAdmin()}
		},
	},
	"tag_links": {
		// A module reads the links only of the records that its own policies show.
		rows: map[string]int{
			"admin": 1, "staff_accounts": 1, "staff_records": 1, "staff_own": 1, "staff_no_scope": 1, "api": 1, "preview_agency": 1, "system": 1,
		},
		writes: map[string]string{
			"admin": "ID", "staff_accounts": "ID", "staff_records": "ID", "staff_own": "ID", "staff_no_scope": "ID", "api": "ID", "system": "ID",
		},
		update: `created_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.tag_links (tenant_id, tag_id, entity_type, entity_id) VALUES ($1, $2, 'projects.project', $3)`, []any{f.tenant(), f.id(71), f.fresh()}
		},
	},
	// What is of a person stays with them, not even an owner reads it. Only the Core writes a notice.
	"notifications": {
		rows: map[string]int{
			"admin": 1, "staff_accounts": 1, "staff_records": 1, "staff_own": 1, "staff_no_scope": 1, "preview_agency": 1, "system": 2,
		},
		writes: map[string]string{"admin": "U", "staff_accounts": "U", "staff_records": "U", "staff_own": "U", "staff_no_scope": "U", "system": "IUD"},
		update: `read_at = NOW()`,
		insert: func(f fixture, _ actor, tc sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.notifications (id, tenant_id, membership_id, kind) VALUES ($1, $2, $3, 'morning')`,
				[]any{f.fresh(), f.tenant(), ownMember(f, tc)}
		},
	},
	"notification_preferences": {
		rows: map[string]int{
			"admin": 1, "staff_accounts": 1, "staff_records": 1, "staff_own": 1, "staff_no_scope": 1, "preview_agency": 1, "system": 2,
		},
		writes: map[string]string{"admin": "IUD", "staff_accounts": "IUD", "staff_records": "IUD", "staff_own": "IUD", "staff_no_scope": "IUD", "system": "IUD"},
		update: `morning = FALSE`,
		insert: func(f fixture, _ actor, tc sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.notification_preferences (tenant_id, membership_id) VALUES ($1, $2)`, []any{f.tenant(), ownMember(f, tc)}
		},
	},
	"notification_mutes": {
		rows: map[string]int{
			"admin": 1, "staff_accounts": 1, "staff_records": 1, "staff_own": 1, "staff_no_scope": 1, "preview_agency": 1, "system": 2,
		},
		writes: map[string]string{"admin": "IUD", "staff_accounts": "IUD", "staff_records": "IUD", "staff_own": "IUD", "staff_no_scope": "IUD", "system": "IUD"},
		update: `created_at = NOW()`,
		insert: func(f fixture, _ actor, tc sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.notification_mutes (tenant_id, membership_id, record_key, record_id) VALUES ($1, $2, 'projects.task', $3)`,
				[]any{f.tenant(), ownMember(f, tc), f.fresh()}
		},
	},
	"reminders": {
		rows: map[string]int{
			"admin": 1, "staff_accounts": 1, "staff_records": 1, "staff_own": 1, "staff_no_scope": 1, "preview_agency": 1, "system": 2,
		},
		writes: map[string]string{"admin": "ID", "staff_accounts": "ID", "staff_records": "ID", "staff_own": "ID", "staff_no_scope": "ID", "system": "IUD"},
		update: `sent_at = NOW()`,
		insert: func(f fixture, _ actor, tc sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.reminders (id, tenant_id, author_id, membership_id, text, day, clock) VALUES ($1, $2, $3, $3, 'Call', '2030-01-01', '09:00')`,
				[]any{f.fresh(), f.tenant(), ownMember(f, tc)}
		},
	},
	// Only the Core reads them, after it asked the module whether the person sees the record.
	"comments": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `edited_at = NOW()`,
		insert: func(f fixture, _ actor, tc sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.comments (id, tenant_id, author_id, record_key, record_id, body) VALUES ($1, $2, $3, 'projects.task', $4, 'Hi')`,
				[]any{f.fresh(), f.tenant(), ownMember(f, tc), f.resource()}
		},
	},
	// What the agency and a client write to each other. A contact is not the system, and reads them only through the Core (EM-90).
	"client_messages": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `body = 'New'`,
		insert: func(f fixture, _ actor, tc sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.client_messages (id, tenant_id, party_id, record_key, record_id, author_id, from_client, body) VALUES ($1, $2, $3, 'projects.task', $4, $5, FALSE, 'Hi')`,
				[]any{f.fresh(), f.tenant(), f.party1(), f.resource(), ownMember(f, tc)}
		},
	},
	// The companies of the agency, and the personal data of who signs for them. Only the Core reads them, after it checks
	// that the person manages the agency (EM-102).
	"companies": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.companies (id, tenant_id, name, legal_name) VALUES ($1, $2, 'New', 'New Ltd')`, []any{f.fresh(), f.tenant()}
		},
	},
	// What the agency sells, with its prices. Only the Core reads it, after it checks that the person manages the catalog,
	// and a module asks through sdk.Tx (EM-103).
	"services": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `price = 1`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.services (id, tenant_id, name, bill, currency, created_by, updated_by) VALUES ($1, $2, 'New', 'month', 'BRL', $3, $3)`, []any{f.fresh(), f.tenant(), f.userAdmin()}
		},
	},
	"company_signers": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.company_signers (id, tenant_id, company_id, name) VALUES ($1, $2, $3, 'New')`, []any{f.fresh(), f.tenant(), f.id(15)}
		},
	},
	// The text of a contract says its values, so only the module knows who reads it: the Core asks it first (EM-104).
	"papers": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.papers (tenant_id, record_key, record_id, body) VALUES ($1, 'contracts.contract', $2, '<p>New</p>')`, []any{f.tenant(), f.fresh()}
		},
	},
	// Nobody changes a text that somebody saved. It goes away with its record.
	"paper_versions": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "ID"},
		update: `body = '<p>Other</p>'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.paper_versions (tenant_id, record_key, record_id, revision, body, author_id) VALUES ($1, 'contracts.contract', $2, 1, '<p>New</p>', $3)`, []any{f.tenant(), f.fresh(), f.memberAdmin()}
		},
	},
	"paper_signers": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.paper_signers (tenant_id, record_key, record_id, position, side, name) VALUES ($1, 'contracts.contract', $2, 0, 'witness', 'New')`, []any{f.tenant(), f.fresh()}
		},
	},
	// Public numbers, but which ones somebody searched is of the agency (EM-110).
	"index_months": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `rate = 1`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.index_months (tenant_id, module_id, name, month, rate, asked_on) VALUES ($1, 'brazil', 'IPCA', '2026-02-01', 33, '2026-03-10')`, []any{f.tenant()}
		},
	},
	"paper_looks": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.paper_looks (tenant_id) VALUES ($1)`, []any{f.tenant()}
		},
	},
	// Nobody changes what people sign, nor who signed it, not even the system (EM-108). A version goes away only when nobody ever
	// signed the record, or when an owner lets go of it after the time that the agency keeps it.
	"signings": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "ID"},
		update: `wait_until = NULL`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.signings (id, tenant_id, record_key, record_id, version, file, sha256, people, page, author_id)
				VALUES ($1, $2, 'contracts.contract', $3, 2, 'x', encode(sha256('x'), 'hex'), '[{"name": "Ana"}]', '{}', $4)`, []any{f.fresh(), f.tenant(), f.resource(), f.memberAdmin()}
		},
	},
	"signing_events": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "I"},
		update: `why = 'Other'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.signing_events (id, tenant_id, signing_id, kind, person, signed_on, place, author_id) VALUES ($1, $2, $3, 'signed', 0, '2026-12-01', 'paper', $4)`,
				[]any{f.fresh(), f.tenant(), f.id(18), f.memberAdmin()}
		},
	},
	// Whoever signs by a link has no account, and the Core knows them only by what the link says (EM-111). The team reads all of
	// this through the page of the record, which first asks the module.
	"sign_settings": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IU"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.sign_settings (tenant_id) VALUES ($1)`, []any{f.tenant()}
		},
	},
	"paper_sides": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `agency = NOT agency`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.paper_sides (tenant_id, record_key, record_id, agency) VALUES ($1, 'contracts.contract', $2, TRUE)`, []any{f.tenant(), f.fresh()}
		},
	},
	"sign_sendings": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IU"},
		update: `closed_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.sign_sendings (id, tenant_id, signing_id, author_id, ordering, needs_code, phrase, expires_on, closed_at) VALUES ($1, $2, $3, $4, 'last', FALSE, 'Yes', '2030-01-01', NOW())`, []any{f.fresh(), f.tenant(), f.id(18), f.memberAdmin()}
		},
	},
	"sign_recipients": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IU"},
		update: `stopped_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.sign_recipients (id, tenant_id, sending_id, person, email) VALUES ($1, $2, $3, 1, 'new@example.com')`, []any{f.fresh(), f.tenant(), f.id(23)}
		},
	},
	"sign_tokens": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "I"},
		update: `created_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.sign_tokens (token_hash, tenant_id, recipient_id) VALUES ($1::text, $2, $3)`, []any{f.fresh(), f.tenant(), f.id(24)}
		},
	},
	// The file with the signatures that everyone received never changes.
	"signed_copies": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "I"},
		update: `created_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.signed_copies (id, tenant_id, signing_id, file, sha256) VALUES ($1, $2, $3, 'x', encode(sha256('x'), 'hex'))`, []any{f.fresh(), f.tenant(), f.id(18)}
		},
	},
	"sign_mails": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IU"},
		update: `mail_at = NULL`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.sign_mails (id, tenant_id, recipient_id, kind) VALUES ($1, $2, $3, 'reminder')`, []any{f.fresh(), f.tenant(), f.id(24)}
		},
	},
	"sign_visits": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `seconds = 1`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.sign_visits (id, tenant_id, recipient_id) VALUES ($1, $2, $3)`, []any{f.fresh(), f.tenant(), f.id(24)}
		},
	},
	"sign_reads": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IU"},
		update: `read_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.sign_reads (tenant_id, signing_id, membership_id) VALUES ($1, $2, $3)`, []any{f.tenant(), f.id(18), f.memberStaff()}
		},
	},
	// The client of an invoice has no account, and the Core knows them only by what the link says (EM-148).
	"pay_links": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IU"},
		update: `stopped_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.pay_links (id, tenant_id, record_key, record_id, client_id, email, locale, author_id) VALUES ($1, $2, 'finance.invoice', $3, $4, 'new@example.com', 'en', $5)`,
				[]any{f.fresh(), f.tenant(), f.resource(), f.party1(), f.memberAdmin()}
		},
	},
	"pay_tokens": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "I"},
		update: `created_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.pay_tokens (token_hash, tenant_id, link_id) VALUES ($1::text, $2, $3)`, []any{f.fresh(), f.tenant(), f.id(37)}
		},
	},
	"pay_mails": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IU"},
		update: `mail_at = NULL`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.pay_mails (id, tenant_id, link_id, asked_by) VALUES ($1, $2, $3, $4)`, []any{f.fresh(), f.tenant(), f.id(37), f.memberAdmin()}
		},
	},
	// Money that clients pay by a service. Nobody reads it but the Core, which first checks the person or the link (EM-149).
	"gateways": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IU"},
		update: `problem = ''`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.gateways (id, tenant_id, provider, test, record_key, place_id, ways, author_id) VALUES ($1, $2, 'asaas', TRUE, 'finance.invoice', $1, '{pix}', $3)`,
				[]any{f.fresh(), f.tenant(), f.memberAdmin()}
		},
	},
	"gateway_routes": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `chosen_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.gateway_routes (tenant_id, record_key, way, currency, gateway_id, chosen_by) VALUES ($1, 'finance.invoice', $2::text, 'BRL', $3, $4)`, []any{f.tenant(), f.fresh(), f.id(39), f.memberAdmin()}
		},
	},
	"gateway_payers": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IU"},
		update: `print = 'x'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.gateway_payers (tenant_id, gateway_id, client_id, external_id, print) VALUES ($1, $2, $3, 'cus_2', 'x')`, []any{f.tenant(), f.id(39), f.party2()}
		},
	},
	"gateway_charges": {
		rows:   map[string]int{"system": 2},
		writes: map[string]string{"system": "IU"},
		update: `next_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.gateway_charges (id, tenant_id, gateway_id, record_key, record_id, client_id, amount, currency, due_on, stamp) VALUES ($1, $2, $3, 'finance.invoice', $1, $4, 100, 'BRL', '2030-01-01', '')`,
				[]any{f.fresh(), f.tenant(), f.id(39), f.party1()}
		},
	},
	"gateway_agreements": { // What a client allowed, which nobody deletes (EM-154).
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IU"},
		update: `next_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.gateway_agreements (id, tenant_id, gateway_id, client_id, record_key, series_id, charge_id, way, amount, currency, yearly, email, locale, author_id) VALUES ($1, $2, $3, $4, 'finance.invoice', $1, $5, 'card', 100, 'BRL', FALSE, 'ana@example.com', 'en', $6)`,
				[]any{f.fresh(), f.tenant(), f.id(39), f.party1(), f.id(53), f.memberAdmin()}
		},
	},
	"gateway_payments": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IU"},
		update: `why = ''`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.gateway_payments (id, tenant_id, charge_id, way, gross, fee, paid_on, day, state) VALUES ($1, $2, $3, 'pix', 100, 1, '2026-01-01', '2026-01-01', 'registered')`,
				[]any{f.fresh(), f.tenant(), f.id(53)}
		},
	},
	"gateway_refunds": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `link = ''`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.gateway_refunds (id, tenant_id, charge_id, amount, reason, state, denied, asked_by) VALUES ($1, $2, $3, 1, 'x', 'done', 0, $4)`,
				[]any{f.fresh(), f.tenant(), f.id(40), f.memberAdmin()}
		},
	},
	"inbound_webhook_events": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "ID"},
		update: `received_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.inbound_webhook_events (tenant_id, gateway_id, event_id, charge_id) VALUES ($1, $2, $3::text, $4)`, []any{f.tenant(), f.id(39), f.fresh(), f.id(40)}
		},
	},
	"signed_files": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "I"},
		update: `record_id = tenant_id`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.signed_files (id, tenant_id, record_key, record_id, attachment_id, author_id) VALUES ($1, $2, 'contracts.contract', $3, $4, $5)`,
				[]any{f.fresh(), f.tenant(), f.resource(), f.id(93), f.memberAdmin()}
		},
	},
	// This is what lets the database delete the others, and it always asks for the time that the agency chose.
	"signed_gone": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "I"},
		update: `ended_on = '1990-01-01'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.signed_gone (tenant_id, record_key, record_id, ended_on, author_id) VALUES ($1, 'contracts.contract', $2, '2010-01-01', $3)`,
				[]any{f.tenant(), f.fresh(), f.memberAdmin()}
		},
	},
	// Also whoever works on a task of a client reads its brand, and only the module knows who that is (EM-87).
	"client_brands": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `revision = 2`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.client_brands (tenant_id, party_id, section, content) VALUES ($1, $2, 'voice', '{}')`, []any{f.tenant(), f.party1()}
		},
	},
	// The two versions of a record: one that somebody sent, which never changes, and a draft (EM-88).
	"review_versions": {
		rows:     map[string]int{"system": 2},
		writes:   map[string]string{"system": "IUD"}, // The decision about the first one holds it, so DELETE fails there.
		affected: map[string]int{"system": 1},
		update:   `caption = 'New'`,
		insert: func(f fixture, _ actor, tc sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.review_versions (id, tenant_id, record_key, record_id, number, author_id) VALUES ($1, $2, 'approvals.piece', $3, 3, $4)`,
				[]any{f.fresh(), f.tenant(), f.resource(), ownMember(f, tc)}
		},
	},
	"review_items": {
		rows:     map[string]int{"system": 2},
		writes:   map[string]string{"system": "ID"},
		affected: map[string]int{"system": 1},
		update:   `name = 'New'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.review_items (tenant_id, version_id, position, url, name) VALUES ($1, $2, 1, 'https://youtu.be/x', 'x')`, []any{f.tenant(), f.id(95)}
		},
	},
	"review_decisions": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "I"}, // Nobody rewrites what was approved.
		update: `message = 'No'`,
		insert: func(f fixture, _ actor, tc sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.review_decisions (id, tenant_id, version_id, member_id, decision, fingerprint, contents) VALUES ($1, $2, $3, $4, 'approve', repeat('0', 64), '{}')`,
				[]any{f.fresh(), f.tenant(), f.id(94), ownMember(f, tc)}
		},
	},
	// What went to a client, and what the client answered (EM-91). The first sending has an answer, so nobody takes it back.
	"review_approvers": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "ID"},
		update: `created_by = NULL`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.review_approvers (tenant_id, party_id, contact_id) VALUES ($1, $2, $3)`, []any{f.tenant(), f.party2(), f.contact2()}
		},
	},
	"review_sendings": {
		rows:     map[string]int{"system": 2},
		writes:   map[string]string{"system": "IU"},
		affected: map[string]int{"system": 1},
		update:   `withdrawn_at = NOW(), withdrawn_by = author_id`,
		insert: func(f fixture, _ actor, tc sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.review_sendings (id, tenant_id, version_id, party_id, author_id, needs_all) VALUES ($1, $2, $3, $4, $5, TRUE)`,
				[]any{f.fresh(), f.tenant(), f.id(94), f.party1(), ownMember(f, tc)}
		},
	},
	"review_recipients": {
		rows:   map[string]int{"system": 2},
		writes: map[string]string{"system": "I"},
		update: `name = 'New'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.review_recipients (tenant_id, sending_id, contact_id, name) VALUES ($1, $2, $3, 'Ana')`, []any{f.tenant(), f.id(45), f.contact2()}
		},
	},
	"review_answers": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "I"}, // Nobody rewrites what the client answered.
		update: `answer = 'approve'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.review_answers (id, tenant_id, sending_id, contact_id, name, answer, via, fingerprint, contents) VALUES ($1, $2, $3, $4, 'Ana', 'approve', 'portal', repeat('0', 64), '{}')`,
				[]any{f.fresh(), f.tenant(), f.id(45), f.contact1()}
		},
	},
	"review_notes": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `resolved_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.review_notes (id, tenant_id, party_id, record_key, record_id, version, number, contact_id, name, body) VALUES ($1, $2, $3, 'approvals.piece', $4, 1, 2, $5, 'Ana', 'Hi')`,
				[]any{f.fresh(), f.tenant(), f.party1(), f.resource(), f.contact1()}
		},
	},
	"contact_notices": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `read_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.contact_notices (id, tenant_id, party_id, contact_id, kind, event, record_key, record_id) VALUES ($1, $2, $3, $4, 'news', 'done', 'projects.task', $5)`,
				[]any{f.fresh(), f.tenant(), f.party1(), f.contact1(), f.resource()}
		},
	},
	"contact_mails": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `state = 'refused'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.contact_mails (tenant_id, contact_id, kind, state) VALUES ($1, $2, 'talk', 'off')`, []any{f.tenant(), f.contact1()}
		},
	},
	"contact_mail_links": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `created_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.contact_mail_links (token_hash, tenant_id, contact_id) VALUES ($1, $2, $3)`, []any{"link-" + f.fresh(), f.tenant(), f.contact1()}
		},
	},
	// Only the person has these, and the Core asks who they are first.
	"push_devices": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `used_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.push_devices (id, tenant_id, user_id, session_id, endpoint, p256dh, auth)
				SELECT $1::uuid, tenant_id, user_id, session_id, endpoint || 'x', decode(repeat('00', 65), 'hex'), decode(repeat('00', 16), 'hex') FROM core.push_devices WHERE tenant_id = $2`, []any{f.fresh(), f.tenant()}
		},
	},
	"push_choices": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `dismissed = TRUE`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.push_choices (tenant_id, membership_id) VALUES ($1, $2)`, []any{f.tenant(), f.memberClient1()}
		},
	},
	"push_waiting": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `tries = 1`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.push_waiting (tenant_id, membership_id, source, source_id, kind, send_at) VALUES ($1, $2, 'notice', $3, 'mention', NOW())`,
				[]any{f.tenant(), f.memberAdmin(), f.fresh()}
		},
	},
	// As the comments: only the Core reads them, after it asked the module.
	"attachments": {
		// One of them is a signed document, which a key and a trigger keep: see theDatabaseKeepsIt of tests/feature.
		rows:   map[string]int{"system": 2},
		writes: map[string]string{"system": "IUD"},
		update: `purge_at = NULL`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.attachments (id, tenant_id, record_key, record_id, kind, name, state) VALUES ($1, $2, 'projects.task', $3, 'file', 'a.pdf', 'ready')`,
				[]any{f.fresh(), f.tenant(), f.resource()}
		},
	},
	"custom_fields": {
		// The Core reads them for whoever sees a record, and checks who may change them.
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.custom_fields (id, tenant_id, record_key, name, kind, position) VALUES ($1, $2, 'projects.task', 'New', 'text', 2)`, []any{f.fresh(), f.tenant()}
		},
	},
	"custom_values": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `value = '{Hi}'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.custom_values (tenant_id, field_id, record_key, record_id, value) VALUES ($1, $2, 'projects.task', $3, '{Hi}')`, []any{f.tenant(), f.id(87), f.fresh()}
		},
	},
	"custom_changes": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `value_to = '{Hi}'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.custom_changes (id, tenant_id, field_id, record_key, record_id, value_from, value_to)
				VALUES ($1, $2, $3, 'projects.task', $4, '{}', '{Hi}')`, []any{f.fresh(), f.tenant(), f.id(87), f.resource()}
		},
	},
	// The passwords of clients. Only the Core reads them, after it found out who sees the client and the access.
	"client_accesses": {
		rows:   map[string]int{"system": 2},
		writes: map[string]string{"system": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.client_accesses (id, tenant_id, party_id, name, kind, way) VALUES ($1, $2, $3, 'New', 'ads', 'invitation')`, []any{f.fresh(), f.tenant(), f.party1()}
		},
	},
	"client_access_people": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `membership_id = membership_id`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.client_access_people (tenant_id, access_id, membership_id) VALUES ($1, $2, $3)`, []any{f.tenant(), f.id(91), f.memberStaff()}
		},
	},
	"client_access_secrets": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `ciphertext = '\x01'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.client_access_secrets (tenant_id, access_id, slot, kek_id, wrapped_dek, ciphertext) VALUES ($1, $2, 'note', 'v1', '\x00', '\x00')`, []any{f.tenant(), f.id(91)}
		},
	},
	"announcements": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `title = 'Hi'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.announcements (id, tenant_id, title, draft) VALUES ($1, $2, 'New', TRUE)`, []any{f.fresh(), f.tenant()}
		},
	},
	"announcement_people": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `read_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.announcement_people (tenant_id, announcement_id, membership_id) VALUES ($1, $2, $3)`, []any{f.tenant(), f.id(9), f.memberStaff()}
		},
	},
	"client_access_asks": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `note = 'Hi'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.client_access_asks (tenant_id, access_id, what, contacts) VALUES ($1, $2, 'send', ARRAY[$3::uuid])`, []any{f.tenant(), f.id(98), f.party1()}
		},
	},
	"client_channels": {
		// internal/core/channels asks first who sees the client.
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `about = 'New'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.client_channels (id, tenant_id, party_id, name, url) VALUES ($1, $2, $3, 'Blog', 'https://b.example')`, []any{f.fresh(), f.tenant(), f.party2()}
		},
	},
	"client_corrections": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `note = 'Hi'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.client_corrections (tenant_id, party_id, id, note) VALUES ($1, $2, $3, 'New')`, []any{f.tenant(), f.party2(), f.fresh()}
		},
	},
	"client_confirmations": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `fingerprint = 'x'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.client_confirmations (tenant_id, party_id, fingerprint) VALUES ($1, $2, 'x')`, []any{f.tenant(), f.party2()}
		},
	},
	"client_access_log": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "I"}, // Nobody rewrites who saw a password.
		update: `deed = 'copied'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.client_access_log (id, tenant_id, party_id, access_id, access_name, deed, only_some, actor_type) VALUES ($1, $2, $3, $4, 'New', 'seen', FALSE, 'agency_member')`,
				[]any{f.fresh(), f.tenant(), f.party1(), f.id(91)}
		},
	},
	"time_entries": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `note = 'Hi'`,
		insert: func(f fixture, _ actor, tc sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.time_entries (id, tenant_id, membership_id, record_key, record_id, day, minutes, billable, currency, rate_from, created_by, updated_by)
				VALUES ($1, $2, $3, 'projects.task', $4, '2026-03-02', 60, TRUE, 'BRL', 'person', $5, $5)`,
				[]any{f.fresh(), f.tenant(), ownMember(f, tc), f.resource(), f.userAdmin()}
		},
	},
	"timers": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `told_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.timers (tenant_id, membership_id, record_key, record_id) VALUES ($1, $2, 'projects.task', $3)`,
				[]any{f.tenant(), f.memberStaff(), f.resource()}
		},
	},
	"hour_values": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `rate = 1`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.hour_values (tenant_id, record_key, record_id, currency, updated_by) VALUES ($1, 'projects.task', $2, 'BRL', $3)`,
				[]any{f.tenant(), f.fresh(), f.userAdmin()}
		},
	},
	"work_terms": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `rate = 1`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.work_terms (tenant_id, membership_id, currency, updated_by) VALUES ($1, $2, 'BRL', $3)`,
				[]any{f.tenant(), f.memberStaff(), f.userAdmin()}
		},
	},
	"comment_marks": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `created_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.comment_marks (tenant_id, comment_id, membership_id) VALUES ($1, $2, $3)`, []any{f.tenant(), f.id(84), f.memberStaff()}
		},
	},
	// Each person sees only what they brought.
	"imports": {
		rows: map[string]int{
			"admin": 1, "staff_accounts": 1, "staff_records": 1, "staff_own": 1, "staff_no_scope": 1, "preview_agency": 1,
		},
		writes: map[string]string{"admin": "IUD", "staff_accounts": "IUD", "staff_records": "IUD", "staff_own": "IUD", "staff_no_scope": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, tc sdk.TenantContext) (string, []any) {
			member := tc.MembershipID
			if member == "" {
				member = f.memberAdmin()
			}
			return `INSERT INTO core.imports (id, tenant_id, membership_id, list_key, file_name) VALUES ($1, $2, $3, 'projects.task', 'new.csv')`,
				[]any{f.fresh(), f.tenant(), member}
		},
	},
	"import_records": {
		rows: map[string]int{
			"admin": 1, "staff_accounts": 1, "staff_records": 1, "staff_own": 1, "staff_no_scope": 1, "preview_agency": 1,
		},
		writes: map[string]string{"admin": "IUD", "staff_accounts": "IUD", "staff_records": "IUD", "staff_own": "IUD", "staff_no_scope": "IUD"},
		update: `created_at = NOW()`,
		insert: func(f fixture, _ actor, tc sdk.TenantContext) (string, []any) {
			member, of := tc.MembershipID, f.id(78)
			if member == "" {
				member = f.memberAdmin()
			}
			if member != f.memberAdmin() {
				of = f.id(79)
			}
			return `INSERT INTO core.import_records (tenant_id, import_id, membership_id, list_key, record_id) VALUES ($1, $2, $3, 'projects.task', $4)`,
				[]any{f.tenant(), of, member, f.fresh()}
		},
	},
	// One of the admin and one of the staff member: each person reads only their own.
	"saved_filters": {
		rows: map[string]int{
			"admin": 1, "staff_accounts": 1, "staff_records": 1, "staff_own": 1, "staff_no_scope": 1, "preview_agency": 1, "system": 2,
		},
		// A tag that goes away leaves every filter, which the system does.
		writes: map[string]string{"admin": "IUD", "staff_accounts": "IUD", "staff_records": "IUD", "staff_own": "IUD", "staff_no_scope": "IUD", "system": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, tc sdk.TenantContext) (string, []any) {
			member := tc.MembershipID
			if member == "" {
				member = f.memberAdmin()
			}
			return `INSERT INTO core.saved_filters (id, tenant_id, membership_id, list_key, name, filters) VALUES ($1, $2, $3, 'projects.task', 'New', '{}')`,
				[]any{f.fresh(), f.tenant(), member}
		},
	},
	"party_assignments": {
		rows: map[string]int{
			"admin": 1, "staff_accounts": 1, "staff_records": 1, "staff_own": 1, "staff_no_scope": 1,
			"preview_agency": 1, "system": 1,
		},
		writes: map[string]string{"admin": "IUD", "system": "ID"},
		update: `created_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.party_assignments (tenant_id, party_id, membership_id) VALUES ($1, $2, $3)`, []any{f.tenant(), f.party2(), f.memberStaff()}
		},
	},
	"memberships": {
		rows: map[string]int{
			"admin": 4, "staff_accounts": 3, "staff_records": 3, "staff_own": 2, "api": 4,
			"preview_agency": 4, "system": 4,
		},
		writes: map[string]string{"admin": "IUD", "system": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.memberships (id, tenant_id, user_id, actor_type, actor_scope, party_id, role_id)
				VALUES ($1, $2, $3, 'client_user', 'portal', $4, $5)`, []any{f.fresh(), f.tenant(), f.userClient1(), f.party2(), f.rolePortal()}
		},
	},
	"portal_policy_values": {
		rows: map[string]int{
			"admin": 3, "staff_accounts": 2, "staff_records": 2, "staff_own": 1, "staff_no_scope": 1,
			"api": 3, "preview_agency": 3, "system": 3,
		},
		// The Core turns only the links on and off, because it ends those that work in the same transaction (EM-91). All of
		// these rows are of links, and the new one is not.
		writes: map[string]string{"admin": "IUD", "system": "UD"},
		update: `enabled = TRUE`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.portal_policy_values (id, tenant_id, policy_key, enabled) VALUES ($1, $2, 'core.portal.show_assignees', TRUE)`, []any{f.fresh(), f.tenant()}
		},
	},
	"tenant_secrets": {
		rows:   map[string]int{"admin": 1, "preview_agency": 1, "system": 1},
		writes: map[string]string{"admin": "IUD"},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.tenant_secrets (id, tenant_id, namespace, secret_key, kek_id, wrapped_dek, ciphertext)
				VALUES ($1, $2, 'core.smtp', 'other', 'v1', decode(repeat('00', 60), 'hex'), decode(repeat('00', 28), 'hex'))`, []any{f.fresh(), f.tenant()}
		},
	},
	"guest_links": {
		rows: map[string]int{
			"admin": 2, "staff_accounts": 1, "staff_records": 1, "api": 2, "preview_agency": 2, "system": 2,
		},
		writes: map[string]string{
			"admin": "IUD", "staff_accounts": "IUD", "staff_records": "IUD", "api": "IUD", "system": "IUD",
		},
		update: `updated_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.guest_links (id, tenant_id, party_id, module_id, resource_type, resource_id, token_hash, expires_at)
				VALUES ($1::uuid, $2, $3, 'projects', 'task', $1::uuid, 'matrix-new', NOW() + INTERVAL '1 hour')`, []any{f.fresh(), f.tenant(), f.party1()}
		},
	},
	"guest_sessions": {
		rows: map[string]int{
			"admin": 2, "staff_accounts": 1, "staff_records": 1, "api": 2, "preview_agency": 2, "system": 2,
		},
		writes: map[string]string{ // agency actors may only revoke
			"admin": "U", "staff_accounts": "U", "staff_records": "U", "api": "U", "system": "IUD",
		},
		update: `revoked_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.guest_sessions (id, tenant_id, guest_link_id, party_id, module_id, resource_type, resource_id, hostname, token_hash, allowed_actions, expires_at)
				VALUES ($1, $2, $3, $4, 'projects', 'task', $5, 'portal.matrix.test', 'matrix-new', '{view}', NOW() + INTERVAL '1 hour')`,
				[]any{f.fresh(), f.tenant(), f.link1(), f.party1(), f.resource()}
		},
	},
	"user_sessions": {
		rows:   map[string]int{"system": 2},
		writes: map[string]string{"system": "IUD"},
		update: `last_active_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.user_sessions (id, tenant_id, user_id, membership_id, actor_type, hostname, token_hash, expires_at)
				VALUES ($1, $2, $3, $4, 'agency_member', 'erp.matrix.test', 'matrix-new', NOW() + INTERVAL '1 hour')`,
				[]any{f.fresh(), f.tenant(), f.userAdmin(), f.memberAdmin()}
		},
	},
	"invitations": {
		rows:   map[string]int{"admin": 1, "preview_agency": 1, "system": 1},
		writes: map[string]string{"admin": "IU", "system": "IU"},
		update: `sent_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.invitations (id, tenant_id, email, actor_type, actor_scope, role_id, data_scope, expires_at)
				VALUES ($1, $2, 'new@matrix.test', 'agency_member', 'agency', $3, 'all', NOW() + INTERVAL '1 hour')`, []any{f.fresh(), f.tenant(), f.roleAgency()}
		},
	},
	"password_resets": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `expires_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.password_resets (tenant_id, user_id, token_hash, expires_at)
				VALUES ($1, $2, 'matrix-new', NOW() + INTERVAL '1 hour')`, []any{f.tenant(), f.userStaff()}
		},
	},
	"user_second_factors": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `created_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.user_second_factors (tenant_id, user_id, kek_id, wrapped_dek, ciphertext, last_step)
				VALUES ($1, $2, 'v1', '\x00', '\x00', 0)`, []any{f.tenant(), f.userStaff()}
		},
	},
	"recovery_codes": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `created_at = NOW()`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.recovery_codes (tenant_id, user_id, code_hash) VALUES ($1, $2, 'matrix-new')`, []any{f.tenant(), f.userAdmin()}
		},
	},
	// Who enters the portal, and what each one sees there: nobody reads it directly, not even the contact (EM-89).
	"portal_accesses": {
		rows:   map[string]int{"system": 1},
		writes: map[string]string{"system": "IUD"},
		update: `areas = '{}'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.portal_accesses (tenant_id, party_id, contact_id, email, invitation_id) VALUES ($1, $2, $3, 'new@matrix.test', $4)`,
				[]any{f.tenant(), f.party2(), f.contact2(), f.id(60)}
		},
	},
	"handoff_tokens": {
		rows: map[string]int{"system": 1},
		writes: map[string]string{
			"admin": "I", "staff_accounts": "I", "staff_records": "I", "system": "IUD",
		},
		update: `consumed_at = NOW()`,
		insert: func(f fixture, _ actor, tc sdk.TenantContext) (string, []any) {
			user, member := tc.UserID, tc.MembershipID
			if user == "" {
				user, member = f.userAdmin(), f.memberAdmin()
			}
			return `INSERT INTO core.handoff_tokens (id, tenant_id, token_hash, impersonator_user_id, impersonator_membership_id, target_contact_id, target_party_id, target_hostname, expires_at)
				VALUES ($1, $2, 'matrix-new', $3, $4, $5, $6, 'portal.matrix.test', NOW() + INTERVAL '1 minute')`,
				[]any{f.fresh(), f.tenant(), user, member, f.contact1(), f.party1()}
		},
	},
	"audit_logs": {
		rows: map[string]int{"admin": 1, "api": 1, "preview_agency": 1},
		writes: map[string]string{ // append-only for everyone, preview included
			"admin": "I", "staff_accounts": "I", "staff_records": "I", "staff_own": "I", "staff_no_scope": "I", "api": "I",
			"client": "I", "guest": "I", "preview_client": "I", "preview_agency": "I", "system": "I",
		},
		update: `action = 'forged'`,
		insert: func(f fixture, a actor, tc sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.audit_logs (id, tenant_id, actor_type, actor_user_id, is_preview, action, entity_type)
				VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, 'matrix.probe', 'probe')`, []any{f.fresh(), f.tenant(), a.kind, tc.UserID, tc.IsPreview}
		},
	},
	"outbox_events": {
		rows: map[string]int{"system": 2},
		writes: map[string]string{
			"admin": "I", "staff_accounts": "I", "staff_records": "I", "staff_own": "I", "staff_no_scope": "I", "api": "I",
			"client": "I", "guest": "I", "system": "IUD",
		},
		update: `status = 'dispatched'`,
		insert: func(f fixture, _ actor, _ sdk.TenantContext) (string, []any) {
			return `INSERT INTO core.outbox_events (id, tenant_id, event_name, aggregate_type, aggregate_id, party_id)
				VALUES ($1, $2, 'core.matrix.v1', 'party', $3::uuid, $3::uuid)`, []any{f.fresh(), f.tenant(), f.party1()}
		},
	},
}

var errProbeRollback = errors.New("probe finished: roll back")

// asActor runs fn with the identity of a inside agency f, and always rolls back.
func asActor(t *testing.T, appDB *sql.DB, a actor, f fixture, fn func(tx *sql.Tx)) {
	t.Helper()
	ctx := context.Background()
	body := func(_ context.Context, tx *sql.Tx) error {
		fn(tx)
		return errProbeRollback
	}

	var err error
	switch a.name {
	case "system":
		err = rls.WithSystemTx(ctx, appDB, f.tenant(), nil, body)
	case "none":
		tx, beginErr := appDB.BeginTx(ctx, nil)
		if beginErr != nil {
			t.Fatalf("begin: %v", beginErr)
		}
		defer func() { _ = tx.Rollback() }()
		err = body(ctx, tx)
	default:
		err = rls.WithTenantTx(sdk.WithTenantContext(ctx, a.context(f)), appDB, nil, body)
	}
	if !errors.Is(err, errProbeRollback) {
		t.Fatalf("%s: open transaction: %v", a.name, err)
	}
}

// probe executes one statement inside a savepoint. allowed is true when the isolation layer let it
// through: either it affected rows, or it reached a later integrity constraint (SQLSTATE class 23).
func probe(t *testing.T, tx *sql.Tx, query string, args ...any) (allowed bool, affected int64) {
	t.Helper()
	if _, err := tx.Exec(`SAVEPOINT probe`); err != nil {
		t.Fatalf("savepoint: %v", err)
	}
	defer func() {
		if _, err := tx.Exec(`ROLLBACK TO SAVEPOINT probe`); err != nil {
			t.Fatalf("rollback to savepoint: %v", err)
		}
	}()

	res, err := tx.Exec(query, args...)
	if err == nil {
		n, _ := res.RowsAffected()
		return n > 0, n
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if pgErr.Code == "42501" { // insufficient_privilege: grant or row-level security
			return false, 0
		}
		if strings.HasPrefix(pgErr.Code, "23") {
			return true, -1
		}
	}
	t.Fatalf("unexpected error from %q: %v", query, err)
	return false, 0
}

func seedMatrix(t *testing.T, appDB, controlDB *sql.DB) (a, b fixture) {
	t.Helper()
	ctx := context.Background()
	a, b = fixture{n: 701}, fixture{n: 702}

	exec := func(tx *sql.Tx, query string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(query, args...); err != nil {
			t.Fatalf("seed: %v\n%s", err, query)
		}
	}
	admin := matrixActors[0]

	cleanup := func() {
		for _, f := range []fixture{a, b} {
			_ = rls.WithTenantTx(sdk.WithTenantContext(ctx, admin.context(f)), appDB, nil, func(_ context.Context, tx *sql.Tx) error {
				for _, tbl := range []string{"memberships", "role_permissions", "roles", "parties"} {
					if _, err := tx.Exec(`DELETE FROM core.`+tbl+` WHERE tenant_id = $1`, f.tenant()); err != nil {
						return err
					}
				}
				return nil
			})
			_ = rls.WithControlPlaneTx(ctx, controlDB, nil, func(_ context.Context, tx *sql.Tx) error {
				if _, err := tx.Exec(`DELETE FROM core.tenants WHERE id = $1`, f.tenant()); err != nil {
					return err
				}
				_, err := tx.Exec(`DELETE FROM core.users WHERE id IN ($1, $2, $3, $4)`, f.userAdmin(), f.userStaff(), f.userClient1(), f.userClient2())
				return err
			})
		}
	}
	cleanup()
	t.Cleanup(cleanup)

	for _, f := range []fixture{a, b} {
		sfx := fmt.Sprintf("%d", f.n)
		if err := rls.WithControlPlaneTx(ctx, controlDB, nil, func(_ context.Context, tx *sql.Tx) error {
			exec(tx, `INSERT INTO core.tenants (id, slug, display_name) VALUES ($1, $2, 'Matrix')`, f.tenant(), "matrix-"+sfx)
			exec(tx, `INSERT INTO core.tenant_domains (id, tenant_id, hostname, host_scope, kind, verification_status, tls_status)
				VALUES ($1, $2, $3, 'both', 'custom_domain', 'verified', 'active')`, f.id(2), f.tenant(), sfx+".matrix.test")
			for i, u := range []string{f.userAdmin(), f.userStaff(), f.userClient1(), f.userClient2()} {
				exec(tx, `INSERT INTO core.users (id, email, full_name) VALUES ($1, $2, 'Person')`, u, fmt.Sprintf("u%d@%s.matrix.test", i, sfx))
			}
			return nil
		}); err != nil {
			t.Fatalf("seed control plane: %v", err)
		}

		if err := rls.WithTenantTx(sdk.WithTenantContext(ctx, admin.context(f)), appDB, nil, func(_ context.Context, tx *sql.Tx) error {
			tid := f.tenant()
			exec(tx, `INSERT INTO core.tenant_modules (tenant_id, module_id, installed_version) VALUES ($1, 'projects', '1.0.0')`, tid)
			exec(tx, `INSERT INTO core.roles (id, tenant_id, slug, custom_name, actor_scope) VALUES ($1, $3, 'agency', 'A', 'agency'), ($2, $3, 'portal', 'P', 'portal')`, f.roleAgency(), f.rolePortal(), tid)
			exec(tx, `INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope) VALUES ($1, $2, 'core.parties.read', 'agency'), ($1, $3, 'core.portal.access', 'portal')`, tid, f.roleAgency(), f.rolePortal())
			exec(tx, `INSERT INTO core.parties (id, tenant_id, kind, display_name, visibility, created_by) VALUES
				($1, $4, 'organization', 'Client 1', 'client_visible', $5),
				($2, $4, 'organization', 'Client 2', 'client_visible', $5),
				($3, $4, 'organization', 'Prospect', 'internal_only',  $6)`, f.party1(), f.party2(), f.party3(), tid, f.userAdmin(), f.userStaff())
			exec(tx, `INSERT INTO core.parties (id, tenant_id, kind, display_name, created_by) VALUES
				($1, $4, 'person', 'Contact 1', $5), ($2, $4, 'person', 'Contact 2', $5), ($3, $4, 'person', 'Contact 3', $6)`,
				f.contact1(), f.contact2(), f.contact3(), tid, f.userAdmin(), f.userStaff())
			exec(tx, `INSERT INTO core.memberships (id, tenant_id, user_id, actor_type, actor_scope, party_id, role_id, data_scope) VALUES
				($1, $5, $6, 'agency_member', 'agency', NULL, $10, 'all'),
				($2, $5, $7, 'agency_member', 'agency', NULL, $10, 'assigned_accounts'),
				($3, $5, $8, 'client_user', 'portal', $12, $11, 'own_only'),
				($4, $5, $9, 'client_user', 'portal', $13, $11, 'own_only')`,
				f.memberAdmin(), f.memberStaff(), f.memberClient1(), f.memberClient2(), tid,
				f.userAdmin(), f.userStaff(), f.userClient1(), f.userClient2(), f.roleAgency(), f.rolePortal(), f.party1(), f.party2())
			exec(tx, `INSERT INTO core.party_assignments (tenant_id, party_id, membership_id) VALUES ($1, $2, $3)`, tid, f.party1(), f.memberStaff())
			exec(tx, `INSERT INTO core.legal_identifiers (id, tenant_id, party_id, country_code, kind, value, is_primary) VALUES
				($1, $4, NULL, 'BR', 'cnpj', '12.ABC.345/01DE-35', TRUE),
				($2, $4, $5,   'BR', 'cnpj', '11.222.333/0001-81', TRUE),
				($3, $4, $6,   'US', 'ein',  '12-3456789', TRUE)`, f.id(67), f.id(68), f.id(69), tid, f.party1(), f.party2())
			exec(tx, `INSERT INTO core.portal_policy_values (id, tenant_id, policy_key, party_id, enabled) VALUES
				($1, $4, 'core.guest_links.enabled', NULL, TRUE),
				($2, $4, 'core.guest_links.enabled', $5, TRUE),
				($3, $4, 'core.guest_links.enabled', $6, TRUE)`, f.id(61), f.id(62), f.id(63), tid, f.party1(), f.party2())
			exec(tx, `INSERT INTO core.party_logos (tenant_id, party_id, image, checksum) VALUES ($1, $2, 'png', repeat('1', 64)), ($1, $3, 'png', repeat('2', 64))`, tid, f.party1(), f.party2())
			exec(tx, `INSERT INTO core.party_addresses (tenant_id, party_id, city) VALUES ($1, $2, 'Lisbon'), ($1, $3, 'Lisbon')`, tid, f.party1(), f.party2())
			exec(tx, `INSERT INTO core.client_groups (id, tenant_id, name) VALUES ($1, $2, 'Monthly')`, f.id(89), tid)
			exec(tx, `INSERT INTO core.client_group_links (tenant_id, party_id, group_id) VALUES ($1, $2, $4), ($1, $3, $4)`, tid, f.party1(), f.party2(), f.id(89))
			exec(tx, `INSERT INTO core.party_changes (id, tenant_id, party_id, changes) VALUES ($1, $3, $4, '{}'), ($2, $3, $5, '{}')`, f.id(73), f.id(74), tid, f.party1(), f.party2())
			exec(tx, `INSERT INTO core.tenant_logos (tenant_id, image, checksum) VALUES ($1, 'png', repeat('3', 64))`, tid)
			exec(tx, `INSERT INTO core.sequences (tenant_id, scope_key, period_key, prefix_template) VALUES ($1, 'projects.project', '2026', 'PRJ-')`, tid)
			exec(tx, `INSERT INTO core.tags (id, tenant_id, name) VALUES ($1, $2, 'Web')`, f.id(71), tid)
			exec(tx, `INSERT INTO core.automations (tenant_id, rule, enabled) VALUES ($1, 'projects.task.due', true)`, tid)
			exec(tx, `INSERT INTO core.mail_templates (tenant_id, template, locale, subject, body) VALUES ($1, 'reset', 'en', 'A', 'B')`, tid)
			exec(tx, `INSERT INTO core.holidays (id, tenant_id, name, first_day, last_day) VALUES ($1, $2, 'New Year', '2026-01-01', '2026-01-01')`, f.id(86), tid)
			exec(tx, `INSERT INTO core.tag_links (tenant_id, tag_id, entity_type, entity_id) VALUES ($1, $2, 'projects.project', $3)`, tid, f.id(71), f.resource())
			exec(tx, `INSERT INTO core.tenant_secrets (id, tenant_id, namespace, secret_key, kek_id, wrapped_dek, ciphertext)
				VALUES ($1, $2, 'core.smtp', 'password', 'v1', decode(repeat('00', 60), 'hex'), decode(repeat('00', 28), 'hex'))`, f.id(64), tid)
			exec(tx, `INSERT INTO core.audit_logs (id, tenant_id, actor_type, actor_user_id, action, entity_type) VALUES ($1, $2, 'agency_member', $3, 'matrix.seed', 'probe')`, f.id(65), tid, f.userAdmin())
			exec(tx, `INSERT INTO core.handoff_tokens (id, tenant_id, token_hash, impersonator_user_id, impersonator_membership_id, target_contact_id, target_party_id, target_hostname, expires_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, 'portal.matrix.test', $8)`, f.id(66), tid, "handoff-"+sfx, f.userAdmin(), f.memberAdmin(), f.contact1(), f.party1(), time.Now().Add(time.Minute))
			return nil
		}); err != nil {
			t.Fatalf("seed agency: %v", err)
		}

		if err := rls.WithSystemTx(ctx, appDB, f.tenant(), nil, func(_ context.Context, tx *sql.Tx) error {
			tid, exp := f.tenant(), time.Now().Add(time.Hour)
			for _, u := range []string{f.userAdmin(), f.userStaff(), f.userClient1(), f.userClient2()} {
				exec(tx, `INSERT INTO core.user_credentials (tenant_id, user_id, password_hash) VALUES ($1, $2, 'hash')`, tid, u)
			}
			exec(tx, `INSERT INTO core.party_roles (tenant_id, party_id, role_type) VALUES ($1, $2, 'client'), ($1, $3, 'client'), ($1, $4, 'client')`, tid, f.party1(), f.party2(), f.party3())
			exec(tx, `INSERT INTO core.party_relationships (tenant_id, source_party_id, target_party_id, relation_type, created_by) VALUES
				($1, $2, $3, 'contact_of', $8), ($1, $4, $5, 'contact_of', $8), ($1, $6, $7, 'contact_of', $9)`,
				tid, f.contact1(), f.party1(), f.contact2(), f.party2(), f.contact3(), f.party3(), f.userAdmin(), f.userStaff())
			exec(tx, `INSERT INTO core.invitations (id, tenant_id, email, actor_type, actor_scope, role_id, data_scope, expires_at) VALUES ($1, $2, 'seed@matrix.test', 'agency_member', 'agency', $3, 'all', $4)`, f.id(60), tid, f.roleAgency(), exp)
			exec(tx, `INSERT INTO core.portal_accesses (tenant_id, party_id, contact_id, areas, email, invitation_id, membership_id) VALUES ($1, $2, $3, '{brand}', 'c1@matrix.test', $4, $5)`,
				tid, f.party1(), f.contact1(), f.id(60), f.memberClient1())
			exec(tx, `INSERT INTO core.password_resets (tenant_id, user_id, token_hash, expires_at) VALUES ($1, $2, $3, $4)`, tid, f.userAdmin(), "reset-"+sfx, exp)
			exec(tx, `INSERT INTO core.user_second_factors (tenant_id, user_id, kek_id, wrapped_dek, ciphertext, last_step) VALUES ($1, $2, 'v1', '\x00', '\x00', 0)`, tid, f.userAdmin())
			exec(tx, `INSERT INTO core.recovery_codes (tenant_id, user_id, code_hash) VALUES ($1, $2, 'hash')`, tid, f.userAdmin())
			for i, member := range []string{f.memberAdmin(), f.memberStaff()} {
				exec(tx, `INSERT INTO core.notifications (id, tenant_id, membership_id, kind) VALUES ($1, $2, $3, 'morning')`, f.id(82+i), tid, member)
			}
			exec(tx, `INSERT INTO core.automation_runs (id, tenant_id, rule, ran_at) VALUES ($1, $2, 'projects.task.due', NOW())`, f.id(87), tid)
			exec(tx, `INSERT INTO core.automation_marks (tenant_id, rule, membership_id, mark, told_on) VALUES ($1, 'projects.task.due', $2, '', '2026-01-01')`, tid, f.memberAdmin())
			exec(tx, `INSERT INTO core.custom_fields (id, tenant_id, record_key, name, kind, position) VALUES ($1, $2, 'projects.task', 'Shape', 'text', 1)`, f.id(87), tid)
			exec(tx, `INSERT INTO core.custom_values (tenant_id, field_id, record_key, record_id, value) VALUES ($1, $2, 'projects.task', $3, '{Round}')`, tid, f.id(87), f.resource())
			exec(tx, `INSERT INTO core.custom_changes (id, tenant_id, field_id, record_key, record_id, value_from, value_to)
				VALUES ($1, $2, $3, 'projects.task', $4, '{}', '{Round}')`, f.id(88), tid, f.id(87), f.resource())
			exec(tx, `INSERT INTO core.client_accesses (id, tenant_id, party_id, name, kind, way, password_since) VALUES ($1, $2, $3, 'Site', 'site', 'password', NOW())`, f.id(91), tid, f.party1())
			exec(tx, `INSERT INTO core.client_accesses (id, tenant_id, party_id, name, kind, way, state, in_portal) VALUES ($1, $2, $3, 'Host', 'hosting', 'password', 'waiting', TRUE)`, f.id(98), tid, f.party1())
			exec(tx, `INSERT INTO core.client_corrections (tenant_id, party_id, id, contact_id, note) VALUES ($1, $2, $3, $4, 'Hi')`, tid, f.party1(), f.fresh(), f.contact1())
			exec(tx, `INSERT INTO core.client_channels (id, tenant_id, party_id, name, url, in_portal) VALUES ($1, $2, $3, 'Blog', 'https://a.example', TRUE)`, f.fresh(), tid, f.party1())
			exec(tx, `INSERT INTO core.client_confirmations (tenant_id, party_id, contact_id, fingerprint) VALUES ($1, $2, $3, 'x')`, tid, f.party1(), f.contact1())
			exec(tx, `INSERT INTO core.client_access_asks (tenant_id, access_id, what, contacts) VALUES ($1, $2, 'change', ARRAY[$3::uuid])`, tid, f.id(91), f.party1())
			exec(tx, `INSERT INTO core.announcements (id, tenant_id, title, html, for_team, starts_at, draft) VALUES ($1, $2, 'Break', '<p>Hi</p>', 'all', NOW(), FALSE)`, f.id(9), tid)
			exec(tx, `INSERT INTO core.announcement_people (tenant_id, announcement_id, membership_id) VALUES ($1, $2, $3)`, tid, f.id(9), f.memberAdmin())
			exec(tx, `INSERT INTO core.client_access_people (tenant_id, access_id, membership_id) VALUES ($1, $2, $3)`, tid, f.id(91), f.memberAdmin())
			exec(tx, `INSERT INTO core.client_access_secrets (tenant_id, access_id, slot, kek_id, wrapped_dek, ciphertext) VALUES ($1, $2, 'password', 'v1', '\x00', '\x00')`, tid, f.id(91))
			exec(tx, `INSERT INTO core.client_access_log (id, tenant_id, party_id, access_id, access_name, deed, only_some, actor_type) VALUES ($1, $2, $3, $4, 'Site', 'stored', FALSE, 'agency_member')`,
				f.id(92), tid, f.party1(), f.id(91))
			exec(tx, `INSERT INTO core.comments (id, tenant_id, author_id, record_key, record_id, body) VALUES ($1, $2, $3, 'projects.task', $4, 'Hi')`, f.id(84), tid, f.memberAdmin(), f.resource())
			exec(tx, `INSERT INTO core.client_messages (id, tenant_id, party_id, record_key, record_id, author_id, from_client, body) VALUES ($1, $2, $3, 'projects.task', $4, $5, FALSE, 'Hi')`,
				f.id(97), tid, f.party1(), f.resource(), f.memberAdmin())
			exec(tx, `INSERT INTO core.attachments (id, tenant_id, record_key, record_id, kind, name, state) VALUES ($1, $2, 'projects.task', $3, 'file', 'a.pdf', 'ready')`, f.id(93), tid, f.resource())
			exec(tx, `INSERT INTO core.review_versions (id, tenant_id, record_key, record_id, number, author_id) VALUES ($1, $3, 'approvals.piece', $4, 1, $5), ($2, $3, 'approvals.piece', $4, 2, $5)`,
				f.id(94), f.id(95), tid, f.resource(), f.memberAdmin())
			exec(tx, `INSERT INTO core.review_items (tenant_id, version_id, position, url, name) VALUES ($1, $2, 0, 'https://youtu.be/x', 'x'), ($1, $3, 0, 'https://youtu.be/x', 'x')`, tid, f.id(94), f.id(95))
			exec(tx, `UPDATE core.review_versions SET sent_at = NOW() WHERE id = $1`, f.id(94))
			exec(tx, `INSERT INTO core.review_decisions (id, tenant_id, version_id, member_id, decision, final, fingerprint, contents) VALUES ($1, $2, $3, $4, 'approve', TRUE, repeat('0', 64), '{}')`, f.id(96), tid, f.id(94), f.memberAdmin())
			exec(tx, `INSERT INTO core.review_approvers (tenant_id, party_id, contact_id) VALUES ($1, $2, $3)`, tid, f.party1(), f.contact1())
			exec(tx, `INSERT INTO core.review_sendings (id, tenant_id, version_id, party_id, author_id, needs_all) VALUES ($1, $3, $4, $5, $6, TRUE), ($2, $3, $4, $5, $6, TRUE)`,
				f.id(98), f.id(45), tid, f.id(94), f.party1(), f.memberAdmin())
			exec(tx, `INSERT INTO core.review_recipients (tenant_id, sending_id, contact_id, name) VALUES ($1, $2, $4, 'Ana'), ($1, $3, $4, 'Ana')`, tid, f.id(98), f.id(45), f.contact1())
			exec(tx, `INSERT INTO core.review_answers (id, tenant_id, sending_id, contact_id, name, answer, via, fingerprint, contents) VALUES ($1, $2, $3, $4, 'Ana', 'change', 'portal', repeat('0', 64), '{}')`,
				f.id(46), tid, f.id(98), f.contact1())
			exec(tx, `INSERT INTO core.review_notes (id, tenant_id, party_id, record_key, record_id, version, number, contact_id, name, body) VALUES ($1, $2, $3, 'approvals.piece', $4, 1, 1, $5, 'Ana', 'Hi')`,
				f.id(47), tid, f.party1(), f.resource(), f.contact1())
			exec(tx, `INSERT INTO core.contact_notices (id, tenant_id, party_id, contact_id, kind, event, record_key, record_id) VALUES ($1, $2, $3, $4, 'news', 'done', 'projects.task', $5)`,
				f.id(48), tid, f.party1(), f.contact1(), f.resource())
			exec(tx, `INSERT INTO core.contact_mails (tenant_id, contact_id, kind, state) VALUES ($1, $2, 'news', 'on')`, tid, f.contact1())
			exec(tx, `INSERT INTO core.contact_mail_links (token_hash, tenant_id, contact_id) VALUES ($1, $2, $3)`, "mails-"+sfx, tid, f.contact1())
			exec(tx, `INSERT INTO core.companies (id, tenant_id, name, legal_name, is_default) VALUES ($1, $2, 'Aurora', 'Aurora Ltd', TRUE)`, f.id(15), tid)
			exec(tx, `INSERT INTO core.company_signers (id, tenant_id, company_id, membership_id, name) VALUES ($1, $2, $3, $4, 'Ana')`, f.id(16), tid, f.id(15), f.memberAdmin())
			exec(tx, `INSERT INTO core.services (id, tenant_id, name, bill, currency, created_by, updated_by) VALUES ($1, $2, 'SEO', 'month', 'BRL', $3, $3)`, f.id(17), tid, f.userAdmin())
			exec(tx, `INSERT INTO core.papers (tenant_id, record_key, record_id, body) VALUES ($1, 'contracts.contract', $2, '<p>Hi</p>')`, tid, f.resource())
			exec(tx, `INSERT INTO core.paper_versions (tenant_id, record_key, record_id, revision, body, author_id) VALUES ($1, 'contracts.contract', $2, 1, '<p>Hi</p>', $3)`, tid, f.resource(), f.memberAdmin())
			exec(tx, `INSERT INTO core.paper_signers (tenant_id, record_key, record_id, position, side, name) VALUES ($1, 'contracts.contract', $2, 0, 'witness', 'Ana')`, tid, f.resource())
			exec(tx, `INSERT INTO core.paper_looks (tenant_id, keep_years) VALUES ($1, 5)`, tid)
			exec(tx, `INSERT INTO core.signings (id, tenant_id, record_key, record_id, version, file, sha256, people, page, author_id)
				VALUES ($1, $2, 'contracts.contract', $3, 1, 'x', encode(sha256('x'), 'hex'), '[{"name": "Ana"}]', '{}', $4)`, f.id(18), tid, f.resource(), f.memberAdmin())
			exec(tx, `INSERT INTO core.signing_events (id, tenant_id, signing_id, kind, author_id) VALUES ($1, $2, $3, 'waiting', $4)`, f.id(19), tid, f.id(18), f.memberAdmin())
			exec(tx, `INSERT INTO core.sign_settings (tenant_id) VALUES ($1)`, tid)
			exec(tx, `INSERT INTO core.paper_sides (tenant_id, record_key, record_id, agency) VALUES ($1, 'contracts.contract', $2, TRUE)`, tid, f.resource())
			exec(tx, `INSERT INTO core.sign_sendings (id, tenant_id, signing_id, author_id, ordering, needs_code, phrase, expires_on) VALUES ($1, $2, $3, $4, 'last', FALSE, 'Yes', '2030-01-01')`,
				f.id(23), tid, f.id(18), f.memberAdmin())
			exec(tx, `INSERT INTO core.sign_recipients (id, tenant_id, sending_id, person, email) VALUES ($1, $2, $3, 0, 'ana@example.com')`, f.id(24), tid, f.id(23))
			exec(tx, `INSERT INTO core.sign_tokens (token_hash, tenant_id, recipient_id) VALUES ($1::text, $2, $3)`, f.id(24), tid, f.id(24))
			exec(tx, `INSERT INTO core.signed_copies (id, tenant_id, signing_id, file, sha256) VALUES ($1, $2, $3, 'x', encode(sha256('x'), 'hex'))`, f.id(25), tid, f.id(18))
			exec(tx, `INSERT INTO core.sign_mails (id, tenant_id, recipient_id, kind) VALUES ($1, $2, $3, 'invite')`, f.id(26), tid, f.id(24))
			exec(tx, `INSERT INTO core.sign_visits (id, tenant_id, recipient_id) VALUES ($1, $2, $3)`, f.id(27), tid, f.id(24))
			exec(tx, `INSERT INTO core.sign_reads (tenant_id, signing_id, membership_id) VALUES ($1, $2, $3)`, tid, f.id(18), f.memberAdmin())
			exec(tx, `INSERT INTO core.attachments (id, tenant_id, record_key, record_id, kind, name, state) VALUES ($1, $2, 'contracts.contract', $3, 'file', 'signed.pdf', 'ready')`, f.id(20), tid, f.resource())
			exec(tx, `INSERT INTO core.signed_files (id, tenant_id, record_key, record_id, attachment_id, author_id) VALUES ($1, $2, 'contracts.contract', $3, $4, $5)`, f.id(9), tid, f.resource(), f.id(20), f.memberAdmin())
			exec(tx, `INSERT INTO core.signed_gone (tenant_id, record_key, record_id, ended_on, author_id) VALUES ($1, 'contracts.contract', $2, '2010-01-01', $3)`, tid, f.id(8), f.memberAdmin())
			exec(tx, `INSERT INTO core.pay_links (id, tenant_id, record_key, record_id, client_id, email, locale, author_id) VALUES ($1, $2, 'finance.invoice', $3, $4, 'ana@example.com', 'en', $5)`,
				f.id(37), tid, f.resource(), f.party1(), f.memberAdmin())
			exec(tx, `INSERT INTO core.pay_tokens (token_hash, tenant_id, link_id) VALUES ($1::text, $2, $3)`, f.id(37), tid, f.id(37))
			exec(tx, `INSERT INTO core.pay_mails (id, tenant_id, link_id, asked_by) VALUES ($1, $2, $3, $4)`, f.id(38), tid, f.id(37), f.memberAdmin())
			exec(tx, `INSERT INTO core.gateways (id, tenant_id, provider, test, record_key, place_id, ways, author_id) VALUES ($1, $2, 'asaas', TRUE, 'finance.invoice', $1, '{pix}', $3)`, f.id(39), tid, f.memberAdmin())
			exec(tx, `INSERT INTO core.gateway_routes (tenant_id, record_key, way, currency, gateway_id, chosen_by) VALUES ($1, 'finance.invoice', 'pix', 'BRL', $2, $3)`, tid, f.id(39), f.memberAdmin())
			exec(tx, `INSERT INTO core.gateway_payers (tenant_id, gateway_id, client_id, external_id, print) VALUES ($1, $2, $3, 'cus_1', 'x')`, tid, f.id(39), f.party1())
			exec(tx, `INSERT INTO core.gateway_charges (id, tenant_id, gateway_id, record_key, record_id, client_id, amount, currency, due_on, stamp) VALUES ($1, $2, $3, 'finance.invoice', $4, $5, 100, 'BRL', '2030-01-01', ''), ($6, $2, $3, 'finance.invoice', $6, $5, 100, 'BRL', '2030-01-01', '')`,
				f.id(40), tid, f.id(39), f.resource(), f.party1(), f.id(53))
			exec(tx, `INSERT INTO core.gateway_agreements (id, tenant_id, gateway_id, client_id, record_key, series_id, charge_id, way, amount, currency, yearly, email, locale, author_id) VALUES ($1, $2, $3, $4, 'finance.invoice', $5, $1, 'card', 100, 'BRL', FALSE, 'ana@example.com', 'en', $6)`,
				f.id(40), tid, f.id(39), f.party1(), f.resource(), f.memberAdmin())
			exec(tx, `INSERT INTO core.gateway_payments (id, tenant_id, charge_id, way, gross, fee, paid_on, day, state) VALUES ($1, $2, $1, 'pix', 100, 1, '2026-01-01', '2026-01-01', 'registered')`, f.id(40), tid)
			exec(tx, `INSERT INTO core.inbound_webhook_events (tenant_id, gateway_id, event_id, charge_id) VALUES ($1, $2, 'evt_1', $3)`, tid, f.id(39), f.id(40))
			exec(tx, `INSERT INTO core.gateway_refunds (id, tenant_id, charge_id, amount, reason, denied, asked_by) VALUES ($1, $2, $1, 1, 'x', 0, $3)`, f.id(40), tid, f.memberAdmin())
			exec(tx, `INSERT INTO core.index_months (tenant_id, module_id, name, month, rate, asked_on) VALUES ($1, 'brazil', 'IPCA', '2026-01-01', 33, '2026-03-10')`, tid)
			exec(tx, `INSERT INTO core.client_brands (tenant_id, party_id, section, content) VALUES ($1, $2, 'logos', '[]')`, tid, f.party1())
			exec(tx, `INSERT INTO core.comment_marks (tenant_id, comment_id, membership_id) VALUES ($1, $2, $3)`, tid, f.id(84), f.memberAdmin())
			exec(tx, `INSERT INTO core.time_entries (id, tenant_id, membership_id, record_key, record_id, day, minutes, billable, currency, rate_from, created_by, updated_by)
				VALUES ($1, $2, $3, 'projects.task', $4, '2026-03-02', 60, TRUE, 'BRL', 'person', $5, $5)`, f.id(85), tid, f.memberAdmin(), f.resource(), f.userAdmin())
			exec(tx, `INSERT INTO core.timers (tenant_id, membership_id, record_key, record_id) VALUES ($1, $2, 'projects.task', $3)`, tid, f.memberAdmin(), f.resource())
			exec(tx, `INSERT INTO core.hour_values (tenant_id, record_key, record_id, currency, updated_by) VALUES ($1, 'projects.task', $2, 'BRL', $3)`, tid, f.resource(), f.userAdmin())
			exec(tx, `INSERT INTO core.work_terms (tenant_id, membership_id, currency, updated_by) VALUES ($1, $2, 'BRL', $3)`, tid, f.memberAdmin(), f.userAdmin())
			exec(tx, `INSERT INTO core.member_profiles (tenant_id, membership_id, phone) VALUES ($1, $2, '1')`, tid, f.memberAdmin())
			exec(tx, `INSERT INTO core.member_photos (tenant_id, membership_id, image, checksum) VALUES ($1, $2, 'png', repeat('0', 64))`, tid, f.memberAdmin())
			for i, c := range []struct{ party, user, member, link string }{
				{f.party1(), f.userClient1(), f.memberClient1(), f.link1()},
				{f.party2(), f.userClient2(), f.memberClient2(), f.id(53)},
			} {
				key := fmt.Sprintf("%s-%d", sfx, i)
				exec(tx, `INSERT INTO core.outbox_events (id, tenant_id, event_name, aggregate_type, aggregate_id, party_id) VALUES ($1, $2, 'core.seed.v1', 'party', $3::uuid, $3::uuid)`, f.id(70+i), tid, c.party)
				exec(tx, `INSERT INTO core.user_sessions (id, tenant_id, user_id, membership_id, actor_type, party_id, hostname, token_hash, expires_at) VALUES ($1, $2, $3, $4, 'client_user', $5, 'portal.matrix.test', $6, $7)`, f.id(72+i), tid, c.user, c.member, c.party, "session-"+key, exp)
				exec(tx, `INSERT INTO core.guest_links (id, tenant_id, party_id, module_id, resource_type, resource_id, token_hash, expires_at) VALUES ($1, $2, $3, 'projects', 'task', $4, $5, $6)`, c.link, tid, c.party, f.resource(), "link-"+key, exp)
				exec(tx, `INSERT INTO core.guest_sessions (id, tenant_id, guest_link_id, party_id, module_id, resource_type, resource_id, hostname, token_hash, allowed_actions, expires_at) VALUES ($1, $2, $3, $4, 'projects', 'task', $5, 'portal.matrix.test', $6, '{view}', $7)`, f.id(74+i), tid, c.link, c.party, f.resource(), "guest-"+key, exp)
			}
			exec(tx, `INSERT INTO core.push_devices (id, tenant_id, user_id, session_id, endpoint, p256dh, auth)
				VALUES ($1, $2, $3, $4, 'https://web.push.apple.com/x', decode(repeat('00', 65), 'hex'), decode(repeat('00', 16), 'hex'))`, f.id(49), tid, f.userClient1(), f.id(72))
			exec(tx, `INSERT INTO core.push_choices (tenant_id, membership_id) VALUES ($1, $2)`, tid, f.memberAdmin())
			exec(tx, `INSERT INTO core.push_waiting (tenant_id, membership_id, source, source_id, kind, send_at) VALUES ($1, $2, 'notice', $3, 'mention', NOW() + INTERVAL '1 year')`, tid, f.memberAdmin(), f.id(48))
			return nil
		}); err != nil {
			t.Fatalf("seed system: %v", err)
		}

		for i, person := range matrixActors[:2] {
			tc := person.context(f)
			if err := rls.WithTenantTx(sdk.WithTenantContext(ctx, tc), appDB, nil, func(_ context.Context, tx *sql.Tx) error {
				exec(tx, `INSERT INTO core.saved_filters (id, tenant_id, membership_id, list_key, name, filters) VALUES ($1, $2, $3, 'projects.task', 'Mine', '{}')`, f.id(76+i), f.tenant(), tc.MembershipID)
				exec(tx, `INSERT INTO core.imports (id, tenant_id, membership_id, list_key, file_name) VALUES ($1, $2, $3, 'projects.task', 'mine.csv')`, f.id(78+i), f.tenant(), tc.MembershipID)
				exec(tx, `INSERT INTO core.import_records (tenant_id, import_id, membership_id, list_key, record_id) VALUES ($1, $2, $3, 'projects.task', $4)`, f.tenant(), f.id(78+i), tc.MembershipID, f.resource())
				exec(tx, `INSERT INTO core.notification_preferences (tenant_id, membership_id) VALUES ($1, $2)`, f.tenant(), tc.MembershipID)
				exec(tx, `INSERT INTO core.notification_mutes (tenant_id, membership_id, record_key, record_id) VALUES ($1, $2, 'projects.task', $3)`, f.tenant(), tc.MembershipID, f.resource())
				exec(tx, `INSERT INTO core.reminders (id, tenant_id, author_id, membership_id, text, day, clock) VALUES ($1, $2, $3, $3, 'Call', '2030-01-01', '09:00')`, f.id(80+i), f.tenant(), tc.MembershipID)
				exec(tx, `INSERT INTO core.client_notes (id, tenant_id, party_id, membership_id, body) VALUES ($1, $2, $3, $4, 'Hi')`, f.id(90+i), f.tenant(), f.party1(), tc.MembershipID)
				exec(tx, `INSERT INTO core.member_notes (id, tenant_id, about_id, membership_id, body) VALUES ($1, $2, $3, $4, 'Hi')`, f.id(92+i), f.tenant(), f.memberAdmin(), tc.MembershipID)
				return nil
			}); err != nil {
				t.Fatalf("seed what belongs to a person: %v", err)
			}
		}
	}
	return a, b
}

func openMatrixDBs(t *testing.T) (migDB, appDB, controlDB *sql.DB) {
	t.Helper()
	migratorURL, appURL := requirePostgresURLs(t)
	migDB, appDB, controlDB = openDB(t, migratorURL, 2), openDB(t, appURL, 4), openControlDB(t)
	if _, err := schema.ApplyCore(context.Background(), migDB); err != nil {
		t.Fatalf("schema.ApplyCore: %v", err)
	}
	return migDB, appDB, controlDB
}

func TestIsolationMatrixCoversEveryCoreTable(t *testing.T) {
	migDB, _, _ := openMatrixDBs(t)

	covered := map[string]bool{}
	for tbl := range isolationMatrix {
		covered[tbl] = true
	}
	for _, tbl := range globalCatalogs {
		covered[tbl] = true
	}

	rows, err := migDB.Query(`
		SELECT c.relname, c.relrowsecurity AND c.relforcerowsecurity
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'core' AND c.relkind IN ('r', 'p', 'v', 'm', 'f') AND c.relname NOT LIKE 'arch\_%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := 0
	for rows.Next() {
		var tbl string
		var forced bool
		if err := rows.Scan(&tbl, &forced); err != nil {
			t.Fatal(err)
		}
		found++
		if !covered[tbl] {
			t.Errorf("core.%s has no isolation rule: add it to isolationMatrix (or globalCatalogs if it holds no tenant data)", tbl)
		}
		if _, tenantOwned := isolationMatrix[tbl]; tenantOwned && !forced {
			t.Errorf("core.%s must ENABLE and FORCE row-level security", tbl)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if found != len(covered) {
		t.Errorf("found %d core tables, but %d have a rule", found, len(covered))
	}

	// Policies must name their database role, and none may trust a setting as proof of super admin.
	var loose int
	if err := migDB.QueryRow(`
		SELECT COUNT(*) FROM pg_policies
		WHERE schemaname = 'core' AND tablename NOT LIKE 'arch\_%'
		  AND ('public' = ANY(roles) OR COALESCE(qual, '') || COALESCE(with_check, '') LIKE '%control_plane%')`).Scan(&loose); err != nil {
		t.Fatal(err)
	}
	if loose != 0 {
		t.Errorf("%d policies apply TO PUBLIC or trust app.control_plane", loose)
	}
}

func TestIsolationMatrix(t *testing.T) {
	_, appDB, controlDB := openMatrixDBs(t)
	own, foreign := seedMatrix(t, appDB, controlDB)

	tables := make([]string, 0, len(isolationMatrix))
	for tbl := range isolationMatrix {
		tables = append(tables, tbl)
	}
	sort.Strings(tables)

	for _, a := range matrixActors {
		t.Run(a.name, func(t *testing.T) {
			tc := a.context(own)
			asActor(t, appDB, a, own, func(tx *sql.Tx) {
				for _, tbl := range tables {
					rule := isolationMatrix[tbl]
					wantRows, wantWrites := rule.rows[a.name], rule.writes[a.name]

					// READ: both agencies hold identical data, so an exact count also proves tenant isolation.
					var got int
					if err := tx.QueryRow(`SELECT COUNT(*) FROM core.` + tbl).Scan(&got); err != nil {
						t.Fatalf("SELECT core.%s: %v", tbl, err)
					}
					if got != wantRows {
						t.Errorf("SELECT core.%s returned %d rows, want %d", tbl, got, wantRows)
					}
					if !rule.noTenantColumn {
						var leaked int
						if err := tx.QueryRow(`SELECT COUNT(*) FROM core.`+tbl+` WHERE tenant_id <> $1`, own.tenant()).Scan(&leaked); err != nil {
							t.Fatalf("SELECT core.%s: %v", tbl, err)
						}
						if leaked != 0 {
							t.Errorf("SELECT core.%s leaked %d rows of another agency", tbl, leaked)
						}
					}

					// CREATE in the own agency, then in the other one.
					query, args := rule.insert(own, a, tc)
					if ok, _ := probe(t, tx, query, args...); ok != strings.Contains(wantWrites, "I") {
						t.Errorf("INSERT core.%s allowed=%v, want %v", tbl, ok, !ok)
					}
					if !rule.noTenantColumn {
						query, args = rule.insert(foreign, a, tc)
						if ok, _ := probe(t, tx, query, args...); ok {
							t.Errorf("INSERT core.%s succeeded in another agency", tbl)
						}
					}

					// UPDATE and DELETE without WHERE: exactly the visible rows, never more.
					for op, query := range map[string]string{
						"U": `UPDATE core.` + tbl + ` SET ` + rule.update,
						"D": `DELETE FROM core.` + tbl,
					} {
						wantAffected, limited := rule.affected[a.name]
						if !limited {
							wantAffected = wantRows
						}
						ok, n := probe(t, tx, query)
						if want := strings.Contains(wantWrites, op); ok != want {
							t.Errorf("%s allowed=%v, want %v", query, ok, want)
						} else if ok && n >= 0 && n != int64(wantAffected) {
							t.Errorf("%s affected %d rows, want %d", query, n, wantAffected)
						}
					}
				}
			})
		})
	}
}

// TestIsolationAttacks covers what a rows-and-operations matrix cannot express.
func TestIsolationAttacks(t *testing.T) {
	migDB, appDB, controlDB := openMatrixDBs(t)
	own, foreign := seedMatrix(t, appDB, controlDB)
	ctx := context.Background()

	byName := map[string]actor{}
	for _, a := range matrixActors {
		byName[a.name] = a
	}
	deny := func(name, actorName, query string, args ...any) {
		t.Helper()
		asActor(t, appDB, byName[actorName], own, func(tx *sql.Tx) {
			if ok, _ := probe(t, tx, query, args...); ok {
				t.Errorf("%s: allowed for %s", name, actorName)
			}
		})
	}

	// Both would show a contact of client 2 to someone who sees only client 1.
	deny("tie a hidden contact to an own client", "staff_accounts",
		`INSERT INTO core.party_relationships (tenant_id, source_party_id, target_party_id, relation_type) VALUES ($1, $2, $3, 'contact_of')`,
		own.tenant(), own.contact2(), own.party1())
	deny("turn an own relationship into one of a hidden contact", "staff_accounts",
		`UPDATE core.party_relationships SET source_party_id = $1`, own.contact2())

	deny("emit an event for another client", "client",
		`INSERT INTO core.outbox_events (id, tenant_id, event_name, aggregate_type, aggregate_id, party_id) VALUES ($1, $2, 'x.v1', 'party', $3::uuid, $3::uuid)`,
		own.fresh(), own.tenant(), own.party2())
	deny("sign an audit entry as the agency", "client",
		`INSERT INTO core.audit_logs (id, tenant_id, actor_type, actor_user_id, action, entity_type) VALUES ($1, $2, 'agency_member', $3, 'forged', 'x')`,
		own.fresh(), own.tenant(), own.userAdmin())
	deny("sign an audit entry as a colleague", "staff_accounts",
		`INSERT INTO core.audit_logs (id, tenant_id, actor_type, actor_user_id, action, entity_type) VALUES ($1, $2, 'agency_member', $3, 'forged', 'x')`,
		own.fresh(), own.tenant(), own.userAdmin())
	deny("start a preview in the name of a colleague", "staff_accounts",
		`INSERT INTO core.handoff_tokens (id, tenant_id, token_hash, impersonator_user_id, impersonator_membership_id, target_contact_id, target_party_id, target_hostname, expires_at)
			VALUES ($1, $2, 'x', $3, $4, $5, $6, 'portal.matrix.test', NOW() + INTERVAL '1 minute')`,
		own.fresh(), own.tenant(), own.userAdmin(), own.memberAdmin(), own.contact1(), own.party1())
	deny("reactivate its own suspended agency", "admin", `UPDATE core.tenants SET status = 'active'`)
	deny("register a domain as already verified", "admin",
		`INSERT INTO core.tenant_domains (id, tenant_id, hostname, host_scope, kind, verification_status) VALUES ($1, $2, 'bank.matrix.test', 'both', 'custom_domain', 'verified')`,
		own.fresh(), own.tenant())
	deny("take over the password of another agency's user", "system",
		`UPDATE core.user_credentials SET password_hash = 'x' WHERE user_id = $1`, foreign.userAdmin())
	deny("move clients into another agency", "admin",
		`UPDATE core.parties SET tenant_id = $1`, foreign.tenant())
	deny("change the documents of the agency itself", "staff_accounts",
		`INSERT INTO core.legal_identifiers (id, tenant_id, country_code, kind, value) VALUES ($1, $2, 'BR', 'cnpj', '1')`,
		own.fresh(), own.tenant())
	deny("write a reminder in the name of a colleague", "staff_accounts",
		`INSERT INTO core.reminders (id, tenant_id, author_id, membership_id, text, day, clock) VALUES ($1, $2, $3, $4, 'Call', '2030-01-01', '09:00')`,
		own.fresh(), own.tenant(), own.memberAdmin(), own.memberStaff())
	deny("write a note in the name of a colleague", "staff_accounts",
		`INSERT INTO core.client_notes (id, tenant_id, party_id, membership_id, body) VALUES ($1, $2, $3, $4, 'Hi')`,
		own.fresh(), own.tenant(), own.party1(), own.memberAdmin())
	deny("write a note about a client out of reach", "staff_accounts",
		`INSERT INTO core.client_notes (id, tenant_id, party_id, membership_id, body) VALUES ($1, $2, $3, $4, 'Hi')`,
		own.fresh(), own.tenant(), own.party2(), own.memberStaff())
	deny("write a note about a colleague in the name of another one", "staff_accounts",
		`INSERT INTO core.member_notes (id, tenant_id, about_id, membership_id, body) VALUES ($1, $2, $3, $4, 'Hi')`,
		own.fresh(), own.tenant(), own.memberStaff(), own.memberAdmin())
	deny("hand a notice to a colleague", "staff_accounts", `UPDATE core.notifications SET membership_id = $1`, own.memberAdmin())
	deny("silence a record for a colleague", "staff_accounts",
		`INSERT INTO core.notification_mutes (tenant_id, membership_id, record_key, record_id) VALUES ($1, $2, 'projects.task', $3)`,
		own.tenant(), own.memberAdmin(), own.fresh())
	for _, tbl := range globalCatalogs {
		deny("erase global catalog "+tbl, "system", `DELETE FROM core.`+tbl)
	}

	t.Run("application cannot become the control plane", func(t *testing.T) {
		asActor(t, appDB, byName["none"], own, func(tx *sql.Tx) {
			if _, err := tx.Exec(`SELECT set_config('app.control_plane', 'true', true)`); err != nil {
				t.Fatal(err)
			}
			var n int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM core.tenants`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != 0 {
				t.Errorf("app.control_plane still opens %d tenants", n)
			}
			if ok, _ := probe(t, tx, `SET LOCAL ROLE erp_control`); ok {
				t.Error("erp_app assumed erp_control")
			}
		})
		err := rls.WithControlPlaneTx(ctx, appDB, nil, func(context.Context, *sql.Tx) error { return nil })
		if !errors.Is(err, rls.ErrNotControlPlane) {
			t.Errorf("WithControlPlaneTx on the application pool: err = %v, want ErrNotControlPlane", err)
		}
	})

	t.Run("control plane has no access to business data", func(t *testing.T) {
		allowed := map[string]bool{"tenants": true, "tenant_domains": true, "users": true}
		for tbl := range isolationMatrix {
			var can bool
			if err := migDB.QueryRow(`SELECT has_any_column_privilege('erp_control', $1, 'SELECT, INSERT, UPDATE') OR has_table_privilege('erp_control', $1, 'DELETE')`, "core."+tbl).Scan(&can); err != nil {
				t.Fatal(err)
			}
			if can != allowed[tbl] {
				t.Errorf("erp_control access to core.%s = %v, want %v", tbl, can, allowed[tbl])
			}
		}
	})

	t.Run("modules cannot claim the system actor", func(t *testing.T) {
		tctx := sdk.WithTenantContext(ctx, sdk.TenantContext{TenantID: own.tenant(), ActorType: "system"})
		if err := rls.WithTenantTx(tctx, appDB, nil, func(context.Context, *sql.Tx) error { return nil }); err == nil {
			t.Error("WithTenantTx accepted actor_type=system")
		}
	})

	t.Run("identity lookup reveals one person only", func(t *testing.T) {
		email := fmt.Sprintf("U0@%d.matrix.test", foreign.n)
		if err := rls.WithIdentityLookupTx(ctx, appDB, own.tenant(), email, nil, func(_ context.Context, tx *sql.Tx) error {
			var users, hashes int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM core.users WHERE id = $1`, foreign.userAdmin()).Scan(&users); err != nil {
				return err
			}
			if err := tx.QueryRow(`SELECT COUNT(*) FROM core.user_credentials WHERE user_id = $1`, foreign.userAdmin()).Scan(&hashes); err != nil {
				return err
			}
			var total int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM core.users`).Scan(&total); err != nil {
				return err
			}
			if users != 1 || hashes != 0 || total != 5 {
				t.Errorf("lookup saw users=%d hashes=%d total=%d, want 1, 0, 5", users, hashes, total)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})

	// One company, and one person with one e-mail, hiring two agencies.
	t.Run("client shared by two agencies", func(t *testing.T) {
		shared := foreign.userClient1()
		asActor(t, appDB, byName["system"], own, func(tx *sql.Tx) {
			if _, err := tx.Exec(`INSERT INTO core.memberships (id, tenant_id, user_id, actor_type, actor_scope, party_id, role_id)
				VALUES ($1, $2, $3, 'client_user', 'portal', $4, $5)`, own.fresh(), own.tenant(), shared, own.party2(), own.rolePortal()); err != nil {
				t.Fatal(err)
			}
			count := func(what, query string, want int) {
				t.Helper()
				var n int
				if err := tx.QueryRow(query, shared).Scan(&n); err != nil {
					t.Fatalf("%s: %v", what, err)
				}
				if n != want {
					t.Errorf("%s: got %d, want %d", what, n, want)
				}
			}
			// The password set at one agency neither shows nor replaces the one used at the other.
			count("password of the other agency", `SELECT COUNT(*) FROM core.user_credentials WHERE user_id = $1`, 0)
			if _, err := tx.Exec(`INSERT INTO core.user_credentials (tenant_id, user_id, password_hash) VALUES ($1, $2, 'own')`, own.tenant(), shared); err != nil {
				t.Fatalf("set a password for this agency: %v", err)
			}
			if res, err := tx.Exec(`UPDATE core.user_credentials SET password_hash = 'reset' WHERE user_id = $1`, shared); err != nil {
				t.Fatal(err)
			} else if n, _ := res.RowsAffected(); n != 1 {
				t.Errorf("password reset reached %d credentials, want 1", n)
			}
			if ok, _ := probe(t, tx, `UPDATE core.user_credentials SET tenant_id = $1 WHERE user_id = $2`, foreign.tenant(), shared); ok {
				t.Error("a credential was moved into another agency")
			}
			count("sessions held at the other agency", `SELECT COUNT(*) FROM core.user_sessions WHERE user_id = $1`, 0)
			if _, err := tx.Exec(`SELECT set_config('app.actor_type', 'agency_member', true), set_config('app.data_scope', 'all', true)`); err != nil {
				t.Fatal(err)
			}
			count("person visible to the agency", `SELECT COUNT(*) FROM core.users WHERE id = $1`, 1)
			count("links to the other agency", `SELECT COUNT(*) FROM core.memberships WHERE user_id = $1`, 1)
			if ok, _ := probe(t, tx, `UPDATE core.users SET full_name = 'x' WHERE id = $1`, shared); ok {
				t.Error("an agency edited an identity shared with another agency")
			}
			if _, err := tx.Exec(`SELECT set_config('app.actor_type', 'system', true), set_config('app.current_tenant_id', $1, true)`, foreign.tenant()); err != nil {
				t.Fatal(err)
			}
			count("untouched password at the other agency", `SELECT COUNT(*) FROM core.user_credentials WHERE user_id = $1 AND password_hash = 'hash'`, 1)
		})
	})

	t.Run("documents are neutral, searchable, and have one primary per country", func(t *testing.T) {
		asActor(t, appDB, byName["admin"], own, func(tx *sql.Tx) {
			var n int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM core.legal_identifiers WHERE value_normalized = '12ABC34501DE35' AND party_id IS NULL`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != 1 {
				t.Errorf("alphanumeric document found %d times by its normalized value, want 1", n)
			}
			const insert = `INSERT INTO core.legal_identifiers (id, tenant_id, party_id, country_code, region_code, kind, value, is_primary) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
			if _, n := probe(t, tx, insert, own.fresh(), own.tenant(), own.party1(), "BR", "BR-SP", "ie", "110.042.490.114", false); n != 1 {
				t.Error("a client could not hold a second document in the same country")
			}
			if _, n := probe(t, tx, insert, own.fresh(), own.tenant(), own.party1(), "PT", nil, "vat", "PT999999990", true); n != 1 {
				t.Error("a client could not hold a primary document in a second country")
			}
			if _, n := probe(t, tx, insert, own.fresh(), own.tenant(), own.party1(), "BR", nil, "cpf", "1", true); n != -1 {
				t.Error("a second primary document in the same country was accepted")
			}
			if _, n := probe(t, tx, insert, own.fresh(), own.tenant(), own.party1(), "BR", nil, "cnpj", "11222333000181", false); n != -1 {
				t.Error("the same document was accepted twice with different punctuation")
			}
			if _, n := probe(t, tx, `UPDATE core.tenants SET country_code = 'BR', legal_name = 'Agency Ltda'`); n != 1 {
				t.Error("the agency could not set its own country and legal name")
			}
		})
	})

	t.Run("client with events can be deleted", func(t *testing.T) {
		asActor(t, appDB, byName["admin"], own, func(tx *sql.Tx) {
			for _, q := range []string{
				`DELETE FROM core.memberships WHERE party_id = $1`,
				`DELETE FROM core.parties WHERE id = $1`,
			} {
				if res, err := tx.Exec(q, own.party2()); err != nil {
					t.Fatalf("%s: %v", q, err)
				} else if n, _ := res.RowsAffected(); n != 1 {
					t.Fatalf("%s affected %d rows, want 1", q, n)
				}
			}
			var n int
			if _, err := tx.Exec(`SELECT set_config('app.actor_type', 'system', true)`); err != nil {
				t.Fatal(err)
			}
			if err := tx.QueryRow(`SELECT COUNT(*) FROM core.outbox_events WHERE aggregate_id = $1 AND party_id IS NULL`, own.party2()).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != 1 {
				t.Errorf("event of the deleted client: found %d, want 1 with party_id cleared", n)
			}
		})
	})
}

// The worker asks which agencies have something to do before it enters any of them.
func TestTheSchedulerReadsOnlyWhoWaits(t *testing.T) {
	_, appDB, controlDB := openMatrixDBs(t)
	own, foreign := seedMatrix(t, appDB, controlDB)
	seen := map[string]int{"tenants": 2, "outbox_events": 4}
	err := rls.WithSchedulerTx(t.Context(), appDB, func(_ context.Context, tx *sql.Tx) error {
		for table, rule := range isolationMatrix {
			column := "tenant_id"
			if rule.noTenantColumn {
				if table != "tenants" {
					continue
				}
				column = "id"
			}
			var n int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM core.`+table+` WHERE `+column+` IN ($1, $2)`, own.tenant(), foreign.tenant()).Scan(&n); err != nil {
				return fmt.Errorf("%s: %w", table, err)
			}
			if n != seen[table] {
				t.Errorf("it reads %d rows of %s, want %d", n, table, seen[table])
			}
		}
		_, err := tx.Exec(`UPDATE core.outbox_events SET status = 'dispatched'`)

		return err
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "25006" { // read_only_sql_transaction
		t.Errorf("a change answers %v", err)
	}
}
