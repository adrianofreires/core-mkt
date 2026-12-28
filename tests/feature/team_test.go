package feature_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/tests"
)

const (
	teamPath  = "/app/team"
	rolesPath = "/app/roles"

	outOfReach     = "You cannot change this person: their role allows more than yours."
	roleOutOfReach = "You cannot save this role: it is your own, or it allows more than yours."
)

// listed is a person or a role in a list.
type listed struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// agencyTeam is an agency with people in several roles.
type agencyTeam struct {
	t      *testing.T
	client *laraveltest.Client
	emails *mailtest.Fake
	domain string
	owner  *laraveltest.Client
}

func newTeam(t *testing.T) *agencyTeam {
	t.Helper()

	return newTeamOn(t, tests.New(t))
}

func newTeamOn(t *testing.T, client *laraveltest.Client) *agencyTeam {
	t.Helper()
	emails := mailtest.New(client)
	domain := tests.NewAgency(t, client)

	return &agencyTeam{t, client, emails, domain, tests.SignIn(t, client, domain, tests.NewPassword(t, client, domain))}
}

func (a *agencyTeam) email(name string) string { return name + "@" + a.domain }

func (a *agencyTeam) url(path string) string { return "http://" + a.domain + path }

func (a *agencyTeam) open(browser *laraveltest.Client, path string) *webtest.Response {
	return browser.Do(tests.Request(a.domain, path))
}

// role returns the ID of the role with the name, as the owner sees it.
func (a *agencyTeam) role(name string) string {
	a.t.Helper()
	for _, role := range a.open(a.owner, rolesPath).AssertInertia("Roles").Prop[[]listed]("roles") {
		if role.Name == name {
			return role.ID
		}
	}
	a.t.Fatalf("the agency has no role %q", name)

	return ""
}

// member returns the ID of the membership of the person.
func (a *agencyTeam) member(name string) string {
	a.t.Helper()
	for _, member := range a.people(a.owner, "?status=") {
		if member.Within == a.email(name) {
			return member.ID
		}
	}
	a.t.Fatalf("%s is not on the team", name)

	return ""
}

// people are the lines of the list of the team.
func (a *agencyTeam) people(browser *laraveltest.Client, query string) []sdk.Row {
	a.t.Helper()

	return a.open(browser, teamPath+query).AssertInertia("RecordList").Prop[[]sdk.Row]("list.rows")
}

// access is the tab of a person that says what they may do.
func (a *agencyTeam) access(member string) *webtest.Response {
	return a.open(a.owner, teamPath+"/"+member+"/access").AssertInertia("Member")
}

// join brings someone in by invitation.
func (a *agencyTeam) join(name, role string) {
	a.t.Helper()
	submit(a.owner, a.domain, invitationsPath, url.Values{"email": {a.email(name)}, "role": {a.role(role)}}).
		AssertPropMissing("errors.email").AssertPropMissing("errors.role")
	_, token := lastEmail(a.t, a.emails, a.email(name))
	browser := a.client.NewBrowser()
	openLink(browser, a.domain, invitationPath, token)
	submit(browser, a.domain, invitationPath, url.Values{"name": {name}, "password": {newPassword}}).AssertInertia("SignIn")
}

// joinAndSignIn is for the roles that require the second factor.
func (a *agencyTeam) joinAndSignIn(name, role string) *laraveltest.Client {
	a.t.Helper()
	a.join(name, role)

	return tests.SignInAs(a.t, a.client, a.domain, a.email(name), newPassword)
}

func (a *agencyTeam) giveAccess(browser *laraveltest.Client, member, role, scope string) *webtest.Response {
	return browser.From(a.url(teamPath+"/"+member+"/access")).Put(a.url(teamPath+"/"+member+"/access"), url.Values{"role": {role}, "dataScope": {scope}})
}

func TestTheTeamPageShowsWhoHasAccess(t *testing.T) {
	a := newTeam(t)
	a.join("bia", "Team member")

	a.open(a.owner, teamPath).AssertInertia("RecordList").AssertProp("list.total", 2).AssertProp("pages.1.count", 0).
		AssertProp("list.rows.0.title", "Ana").AssertProp("list.rows.0.cells.0.label", "core.roles.owner").AssertPropMissing("list.rows.0.own").
		AssertProp("list.rows.1.title", "bia").AssertProp("list.rows.1.cells.0.label", "core.roles.member").AssertProp("list.rows.1.own", true)
	a.access(a.member("owner")).AssertProp("member.self", true).AssertProp("member.manageable", false).AssertProp("member.hasSecondFactor", true)
	a.access(a.member("bia")).AssertProp("member.dataScope", "assigned_accounts").AssertProp("member.hasSecondFactor", false)

	// Whoever does not manage the team sees neither it nor the roles.
	bia := a.client.NewBrowser()
	signIn(bia, a.domain, a.email("bia"), newPassword).AssertInertia("Home").
		AssertProp("user.hasSettings", false)
	a.open(bia, teamPath).AssertNotFound()
	for _, path := range []string{invitationsPath, teamPath + "/" + a.member("bia"), rolesPath, rolesPath + "/new", rolesPath + "/" + a.role("Owner")} {
		a.open(bia, path).AssertForbidden()
	}
	a.giveAccess(bia, a.member("bia"), a.role("Owner"), "all").AssertForbidden()
	bia.Post(a.url(rolesPath), url.Values{"name": {"Mine"}, "dataScope": {"all"}}).AssertForbidden()
}

func TestAccessChangesAtOnce(t *testing.T) {
	a := newTeam(t)
	a.join("bia", "Team member")
	bia, id := a.client.NewBrowser(), a.member("bia")
	signIn(bia, a.domain, a.email("bia"), newPassword).AssertInertia("Home")

	a.giveAccess(a.owner, id, a.role("Administrator"), "all").AssertInertia("Member").
		AssertProp("status", "The access changed, and it is already in effect.").AssertProp("member.role", "Administrator")
	// The new role requires the second factor, also in the session that was open.
	a.open(bia, "/app").AssertInertia("TwoFactorSetup")
	tests.SetUpTwoFactor(t, bia, a.domain, a.email("bia"))
	a.open(bia, "/app").AssertProp("user.hasSettings", true)

	// The role still allows it, but someone who sees part of the clients manages nobody.
	a.giveAccess(a.owner, id, a.role("Administrator"), "own_only").AssertProp("member.dataScope", "own_only")
	a.open(bia, teamPath).AssertNotFound()
	a.open(bia, teamPath+"/"+id).AssertForbidden()

	a.giveAccess(a.owner, id, a.role("Administrator"), "everything").AssertInertia("Member").AssertProp("status", nil)
	a.giveAccess(a.owner, id, "invented", "all").AssertProp("errors.role", "You cannot give this role")
	// Owners see everything, whatever the request says.
	a.giveAccess(a.owner, id, a.role("Owner"), "own_only").AssertProp("member.role", "Owner").AssertProp("member.dataScope", "all")

	assertAudited(t, a.domain, "core.team.member_changed")
}

func TestNobodyGivesAPowerThatTheyDoNotHave(t *testing.T) {
	a := newTeam(t)
	admin := a.joinAndSignIn("bia", "Administrator")
	a.join("caio", "Team member")
	caio, ana := a.member("caio"), a.member("owner")
	ownerRole, adminRole, memberRole := a.role("Owner"), a.role("Administrator"), a.role("Team member")

	// An administrator does not make owners, by any way.
	a.open(admin, teamPath+"/"+caio+"/access").AssertInertia("Member").AssertPropCount("roles", 2)
	a.giveAccess(admin, caio, ownerRole, "all").AssertProp("errors.role", "You cannot give this role")
	submit(admin, a.domain, invitationsPath, url.Values{"email": {a.email("eva")}, "role": {ownerRole}}).
		AssertProp("errors.role", "You cannot give this role")

	// Nor touches one.
	a.open(admin, teamPath+"/"+ana).AssertProp("member.manageable", false)
	page := admin.From(a.url(teamPath + "/" + ana))
	a.giveAccess(admin, ana, memberRole, "all").AssertProp("errors.form", outOfReach)
	page.Delete(a.url(teamPath+"/"+ana)).AssertProp("errors.form", outOfReach)
	page.Post(a.url(teamPath+"/"+ana+"/suspension"), nil).AssertProp("errors.form", outOfReach)
	page.Delete(a.url(teamPath+"/"+ana+"/two-factor")).AssertProp("errors.form", outOfReach)

	// Nor changes their own access.
	bia := a.member("bia")
	a.giveAccess(admin, bia, memberRole, "all").AssertProp("errors.form", outOfReach)
	admin.From(a.url(teamPath+"/"+bia)).Delete(a.url(teamPath+"/"+bia+"/two-factor")).AssertProp("errors.form", outOfReach)

	// Roles are not a way around it.
	saveRole := func(id string, permissions ...string) *webtest.Response {
		return admin.From(a.url(rolesPath+"/"+id)).Put(a.url(rolesPath+"/"+id), url.Values{"name": {"Changed"}, "dataScope": {"all"}, "permissions[]": permissions})
	}
	saveRole(memberRole, "core.memberships.manage", "core.secrets.manage").AssertProp("errors.form", roleOutOfReach)
	saveRole(memberRole, "core.portal.access").AssertProp("errors.form", roleOutOfReach)
	// Changing their own role would change their own access.
	a.open(admin, rolesPath+"/"+adminRole).AssertProp("role.editable", false)
	saveRole(adminRole, "core.roles.manage").AssertProp("errors.form", roleOutOfReach)
	saveRole(ownerRole).AssertProp("errors.form", roleOutOfReach)
	admin.From(a.url(rolesPath+"/new")).Post(a.url(rolesPath), url.Values{"name": {"Mine"}, "dataScope": {"all"}, "permissions[]": {"core.tenants.manage"}}).
		AssertProp("errors.form", roleOutOfReach)
	admin.From(a.url(rolesPath+"/"+ownerRole)).Delete(a.url(rolesPath+"/"+ownerRole)).AssertProp("errors.form", roleOutOfReach)

	a.giveAccess(admin, caio, adminRole, "all").AssertProp("status", "The access changed, and it is already in effect.")
}

// A role that allows everything still does not make its people owners.
func TestOnlyOwnersReachOwners(t *testing.T) {
	a := newTeam(t)
	asSystem(t, a.domain, `INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope)
		SELECT r.tenant_id, r.id, p.key, 'agency' FROM core.roles r, core.permissions p
		WHERE r.slug = 'admin' AND p.actor_scope = 'agency' ON CONFLICT DO NOTHING`)
	admin, ana := a.joinAndSignIn("bia", "Administrator"), a.member("owner")
	a.open(admin, teamPath+"/"+ana+"/access").AssertProp("member.manageable", false).AssertPropCount("roles", 2)
	admin.From(a.url(teamPath+"/"+ana)).Delete(a.url(teamPath+"/"+ana)).AssertProp("errors.form", outOfReach)
}

func TestSuspendingAndRemoving(t *testing.T) {
	a := newTeam(t)
	a.join("bia", "Team member")
	id := a.member("bia")
	browser := a.client.NewBrowser()
	enter := func() *webtest.Response { return signIn(browser, a.domain, a.email("bia"), newPassword) }
	enter().AssertInertia("Home")

	page := a.owner.From(a.url(teamPath + "/" + id + "/access"))
	page.Post(a.url(teamPath+"/"+id+"/suspension"), nil).AssertProp("member.suspended", true)
	if active, inactive := a.people(a.owner, ""), a.people(a.owner, "?status=suspended"); len(active) != 1 || len(inactive) != 1 || inactive[0].Title != "bia" {
		t.Errorf("got %d active people, and %v inactive", len(active), inactive)
	}
	a.open(browser, "/app").AssertInertia("SignIn")
	enter().AssertInertia("SignIn")
	page.Delete(a.url(teamPath+"/"+id+"/suspension")).AssertProp("member.suspended", false)
	// The old session does not come back.
	a.open(browser, "/app").AssertInertia("SignIn")
	enter().AssertInertia("Home")

	party, err := auth.NewUUIDv7()
	if err != nil {
		t.Fatal(err)
	}
	asOwner(t, a, `INSERT INTO core.parties (id, tenant_id, kind, display_name) VALUES ($1, $2, 'organization', 'Client')`, party, tenantOf(t, a.domain))
	asOwner(t, a, `INSERT INTO core.party_assignments (tenant_id, party_id, membership_id) VALUES ($1, $2, $3)`, tenantOf(t, a.domain), party, id)

	a.owner.Delete(a.url(teamPath+"/"+id)).AssertInertia("RecordList").AssertProp("list.total", 1).AssertProp("status", "The person left the team.")
	a.open(browser, "/app").AssertInertia("SignIn")
	enter().AssertInertia("SignIn")
	a.owner.Delete(a.url(teamPath + "/" + id)).AssertNotFound()
	a.open(a.owner, teamPath+"/"+id).AssertNotFound()

	// Whoever comes back starts without clients.
	a.join("bia", "Team member")
	enter().AssertInertia("Home")
	if left := countRows(t, a.domain, `SELECT count(*) FROM core.party_assignments`); left != 0 {
		t.Errorf("%d clients are still assigned", left)
	}
	for _, action := range []string{"suspended", "reactivated", "removed"} {
		assertAudited(t, a.domain, "core.team.member_"+action)
	}
}

func TestAColleagueWhoLostThePhone(t *testing.T) {
	a := newTeam(t)
	admin := a.joinAndSignIn("bia", "Administrator")
	id := a.member("bia")
	a.owner.From(a.url(teamPath+"/"+id+"/access")).Delete(a.url(teamPath+"/"+id+"/two-factor")).AssertInertia("Member").AssertProp("member.hasSecondFactor", false)
	a.open(admin, "/app").AssertInertia("SignIn")
	signIn(admin, a.domain, a.email("bia"), newPassword).AssertInertia("TwoFactorSetup")
	assertAudited(t, a.domain, "core.auth.second_factor_reset")
}

func TestTheTeamOfAnotherAgencyDoesNotExist(t *testing.T) {
	a, b := newTeam(t), newTeam(t)
	a.join("bia", "Team member")
	id, role := a.member("bia"), a.role("Team member")

	b.open(b.owner, teamPath+"/"+id).AssertNotFound()
	b.open(b.owner, rolesPath+"/"+role).AssertNotFound()
	b.owner.Delete(b.url(teamPath + "/" + id)).AssertNotFound()
	b.owner.Delete(b.url(teamPath + "/" + id + "/two-factor")).AssertNotFound()
	b.owner.Delete(b.url(rolesPath + "/" + role)).AssertNotFound()
	b.join("caio", "Team member")
	b.giveAccess(b.owner, b.member("caio"), role, "all").AssertProp("errors.role", "You cannot give this role")
}

func TestTeamChangesAskWhoIsThere(t *testing.T) {
	a := newTeam(t)
	a.join("bia", "Team member")
	member, role := a.url(teamPath+"/"+a.member("bia")), a.url(rolesPath+"/"+a.role("Team member"))
	asSystem(t, a.domain, forgetIdentity)

	const needed = "Confirm that it is you to go on"
	page := a.owner.From(member)
	for name, res := range map[string]*webtest.Response{
		"update":     page.Put(member+"/access", nil),
		"remove":     page.Delete(member),
		"suspend":    page.Post(member+"/suspension", nil),
		"reactivate": page.Delete(member + "/suspension"),
		"reset":      page.Delete(member + "/two-factor"),
		"new role":   page.Post(a.url(rolesPath), nil),
		"role":       page.Put(role, nil),
		"no role":    page.Delete(role),
	} {
		if got := res.Prop[string]("errors.identity"); got != needed {
			t.Errorf("%s: got %q", name, got)
		}
	}
}

func TestRolesOfTheAgency(t *testing.T) {
	a := newTeam(t)
	save := func(path string, fields url.Values) *webtest.Response {
		return a.owner.From(a.url(rolesPath)).Post(a.url(path), fields)
	}
	save(rolesPath, url.Values{"name": {"Designer"}, "dataScope": {"assigned_records"}, "permissions[]": {"core.parties.read"}}).
		AssertProp("status", "The role was saved. Whoever has it already works with the change.").
		AssertPropCount("roles", 4).AssertProp("roles.3.name", "Designer").AssertProp("roles.3.members", 0)
	save(rolesPath, url.Values{"name": {"designer"}, "dataScope": {"all"}}).AssertProp("errors.name", "Another role already has this name")
	save(rolesPath, url.Values{"name": {" "}, "dataScope": {"all"}}).AssertProp("errors.name", "The name field is required.")

	a.join("bia", "Designer")
	designer := a.role("Designer")
	a.access(a.member("bia")).AssertProp("member.dataScope", "assigned_records")
	bia := a.client.NewBrowser()
	signIn(bia, a.domain, a.email("bia"), newPassword).AssertInertia("Home")

	// A change is in effect at once, and a dangerous permission asks for the second factor.
	update := func(id, name string, permissions ...string) *webtest.Response {
		return a.owner.From(a.url(rolesPath)).Put(a.url(rolesPath+"/"+id), url.Values{"name": {name}, "dataScope": {"all"}, "permissions[]": permissions})
	}
	update(designer, "Art director", "core.roles.manage").AssertProp("roles.3.name", "Art director").AssertProp("roles.3.members", 1)
	a.open(bia, "/app").AssertInertia("TwoFactorSetup")
	a.open(a.owner, rolesPath+"/"+designer).AssertProp("role.permissions", []string{"core.roles.manage"}).AssertProp("role.dataScope", "all")
	a.access(a.member("bia")).AssertProp("member.dataScope", "assigned_records")

	// The role that comes with the system keeps its translation until it gets another name.
	member := a.role("Team member")
	update(member, "Team member", "core.parties.read").AssertPropMissing("errors.name")
	if named := countRows(t, a.domain, `SELECT count(*) FROM core.roles WHERE slug = 'member' AND custom_name IS NULL`); named != 1 {
		t.Error("the translated name was lost")
	}

	remove := func(id string) *webtest.Response {
		return a.owner.From(a.url(rolesPath)).Delete(a.url(rolesPath + "/" + id))
	}
	inUse := "Someone has this role, or was invited with it. Give them another one, or cancel the invitation, first."
	remove(designer).AssertProp("errors.form", inUse)
	a.giveAccess(a.owner, a.member("bia"), member, "all")
	submit(a.owner, a.domain, invitationsPath, url.Values{"email": {a.email("caio")}, "role": {designer}}).AssertPropCount("invitations", 1)
	remove(designer).AssertProp("errors.form", inUse)
	a.owner.Delete(a.url(invitationsPath + "/" + a.open(a.owner, invitationsPath).Prop[string]("invitations.0.id")))
	remove(designer).AssertProp("status", "The role was deleted.").AssertPropCount("roles", 3)
	a.open(a.owner, rolesPath+"/"+designer).AssertNotFound()
	save(rolesPath, url.Values{"name": {"Art director"}, "dataScope": {"all"}}).AssertPropMissing("errors.name")

	for _, action := range []string{"created", "changed", "deleted"} {
		assertAudited(t, a.domain, "core.roles."+action)
	}
	var diff struct {
		Permissions struct{ From, To []string }
	}
	if err := json.Unmarshal([]byte(auditDiff(t, a.domain, "core.roles.changed")), &diff); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(diff.Permissions.From, []string{"core.parties.read"}) || !slices.Equal(diff.Permissions.To, []string{"core.roles.manage"}) {
		t.Errorf("the audit trail has %+v", diff)
	}
}

// Two owners who remove each other at the same time must not leave the agency without any.
func TestTheLastOwnerStays(t *testing.T) {
	a := newTeam(t)
	a.joinAndSignIn("bia", "Owner")
	store := auth.NewSessionStore(openAs(t, tests.Shared(t).AppURL))
	ana, bia := principalOf(t, a, "owner"), principalOf(t, a, "bia")
	memberRole := a.role("Team member")

	for name, act := range map[string]func(by, on *auth.Principal) error{
		"removing": func(by, on *auth.Principal) error {
			return store.SetMemberStatus(t.Context(), by, on.MembershipID, auth.MembershipDeactivated, "")
		},
		"suspending": func(by, on *auth.Principal) error {
			return store.SetMemberStatus(t.Context(), by, on.MembershipID, auth.MembershipSuspended, "")
		},
		"changing the role": func(by, on *auth.Principal) error {
			return store.UpdateMember(t.Context(), by, on.MembershipID, memberRole, auth.DataScopeAll, "")
		},
	} {
		t.Run(name, func(t *testing.T) {
			var errs [2]error
			var done sync.WaitGroup
			done.Go(func() { errs[0] = act(ana, bia) })
			done.Go(func() { errs[1] = act(bia, ana) })
			done.Wait()
			if failed := errors.Join(errs[:]...); !errors.Is(failed, auth.ErrForbidden) || (errs[0] == nil) == (errs[1] == nil) {
				t.Errorf("got %v and %v, want one of them to be forbidden", errs[0], errs[1])
			}
			owners := countRows(t, a.domain, `SELECT count(*) FROM core.memberships m JOIN core.roles r ON r.id = m.role_id WHERE r.slug = 'owner' AND m.status = 'active'`)
			if owners != 1 {
				t.Errorf("the agency has %d owners, want 1", owners)
			}
			asSystem(t, a.domain, `UPDATE core.memberships SET status = 'active', role_id = (SELECT id FROM core.roles WHERE slug = 'owner')`)
		})
	}

	// Nobody acts on themselves, so whoever is left stays.
	for _, status := range []auth.MembershipStatus{auth.MembershipDeactivated, auth.MembershipSuspended} {
		if err := store.SetMemberStatus(t.Context(), ana, ana.MembershipID, status, ""); !errors.Is(err, auth.ErrForbidden) {
			t.Errorf("got %v", err)
		}
	}
}

func principalOf(t *testing.T, a *agencyTeam, name string) *auth.Principal {
	t.Helper()
	tenantID := tenantOf(t, a.domain)
	p := &auth.Principal{TenantID: tenantID, ActorType: "agency_member", DataScope: auth.DataScopeAll, RoleID: a.role("Owner")}
	err := rls.WithSystemTx(t.Context(), openAs(t, tests.Shared(t).AppURL), tenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT m.id::text, u.id::text FROM core.memberships m JOIN core.users u ON u.id = m.user_id WHERE u.email = $1`,
			strings.ToLower(a.email(name))).Scan(&p.MembershipID, &p.UserID)
	})
	if err != nil {
		t.Fatal(err)
	}

	return p
}

func asOwner(t *testing.T, a *agencyTeam, statement string, args ...any) {
	t.Helper()
	ctx := sdk.WithTenantContext(t.Context(), principalOf(t, a, "owner").ToTenantContext())
	err := rls.WithTenantTx(ctx, openAs(t, tests.Shared(t).AppURL), nil, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, statement, args...)

		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func countRows(t *testing.T, domain, query string) (n int) {
	t.Helper()
	err := rls.WithSystemTx(t.Context(), openAs(t, tests.Shared(t).AppURL), tenantOf(t, domain), nil, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, query).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}

	return n
}

// countSeen is countRows for what the system does not read: it counts as who sees the whole agency.
func countSeen(t *testing.T, domain, query string) (n int) {
	t.Helper()
	ctx := sdk.WithTenantContext(t.Context(), sdk.TenantContext{TenantID: tenantOf(t, domain), ActorType: sdk.ActorAgencyMember, DataScope: sdk.DataScopeAll})
	if err := rls.WithTenantTx(ctx, openAs(t, tests.Shared(t).AppURL), nil, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, query).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}

	return n
}

// auditDiff returns what the first entry of an action says that changed.
func auditDiff(t *testing.T, domain, action string) (diff string) {
	t.Helper()
	ctx := sdk.WithTenantContext(t.Context(), sdk.TenantContext{TenantID: tenantOf(t, domain), ActorType: sdk.ActorAgencyMember, DataScope: sdk.DataScopeAll})
	err := rls.WithTenantTx(ctx, openAs(t, tests.Shared(t).AppURL), nil, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT diff_redacted::text FROM core.audit_logs WHERE action = $1 ORDER BY id LIMIT 1`, action).Scan(&diff)
	})
	if err != nil {
		t.Fatal(err)
	}

	return diff
}
