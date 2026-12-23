package feature_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/adrianofreires/core-mkt/internal/core/provisioning"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/tests"
)

func agencyOn(domain, slug string) provisioning.Agency {
	return provisioning.Agency{
		Name: "Acme", Slug: slug, Domain: domain, Locale: "pt-BR", Timezone: "America/Sao_Paulo", Currency: "BRL",
		OwnerName: "Ana", OwnerEmail: "owner@" + domain,
	}
}

func count(t *testing.T, conn *sql.DB, query string, args ...any) (n int) {
	t.Helper()
	if err := conn.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}

	return n
}

func TestCreateAgencyGivesTheOwnerEveryAgencyPermission(t *testing.T) {
	database := tests.Shared(t)
	control, app := openAs(t, database.ControlURL), openAs(t, database.AppURL)

	created, err := provisioning.CreateAgency(t.Context(), control, app, agencyOn("full.agency.test", "full"))
	if err != nil {
		t.Fatal(err)
	}

	err = rls.WithSystemTx(t.Context(), app, created.TenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		var status string
		var granted, catalog, credentials int
		err := tx.QueryRowContext(ctx, `
			SELECT t.status,
			       (SELECT count(*) FROM core.role_permissions rp WHERE rp.role_id = m.role_id),
			       (SELECT count(*) FROM core.permissions WHERE actor_scope = 'agency'),
			       (SELECT count(*) FROM core.user_credentials)
			FROM core.memberships m JOIN core.tenants t ON t.id = m.tenant_id
			WHERE m.user_id = $1 AND m.data_scope = 'all'`, created.OwnerID).Scan(&status, &granted, &catalog, &credentials)
		if err != nil {
			return err
		}
		if status != "active" || granted != catalog || granted == 0 || credentials != 0 {
			t.Errorf("got status %s, %d of %d permissions, %d credentials", status, granted, catalog, credentials)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCreateAgencyRefusesWhatAnotherAgencyUses(t *testing.T) {
	database := tests.Shared(t)
	control, app := openAs(t, database.ControlURL), openAs(t, database.AppURL)
	if _, err := provisioning.CreateAgency(t.Context(), control, app, agencyOn("first.agency.test", "first")); err != nil {
		t.Fatal(err)
	}

	_, err := provisioning.CreateAgency(t.Context(), control, app, agencyOn("other.agency.test", "first"))
	if !errors.Is(err, provisioning.ErrSlugTaken) {
		t.Errorf("same slug: got %v", err)
	}
	_, err = provisioning.CreateAgency(t.Context(), control, app, agencyOn("first.agency.test", "second"))
	if !errors.Is(err, provisioning.ErrDomainTaken) {
		t.Errorf("same domain: got %v", err)
	}
	if n := count(t, control, `SELECT count(*) FROM core.tenants WHERE slug = 'second'`); n != 0 {
		t.Error("the refused agency was kept")
	}
}

func TestCreateAgencyReusesTheOwnersIdentity(t *testing.T) {
	database := tests.Shared(t)
	control, app := openAs(t, database.ControlURL), openAs(t, database.AppURL)
	first, second := agencyOn("one.agency.test", "one"), agencyOn("two.agency.test", "two")
	second.OwnerEmail = "OWNER@one.agency.test"

	a, err := provisioning.CreateAgency(t.Context(), control, app, first)
	if err != nil {
		t.Fatal(err)
	}
	b, err := provisioning.CreateAgency(t.Context(), control, app, second)
	if err != nil {
		t.Fatal(err)
	}
	if a.OwnerExisted || !b.OwnerExisted || a.OwnerID != b.OwnerID {
		t.Errorf("got %+v and %+v, want one owner", a, b)
	}
}

func TestCreateAgencyLeavesNothingBehindAfterAFailure(t *testing.T) {
	database := tests.Shared(t)
	control, app := openAs(t, database.ControlURL), openAs(t, database.AppURL)

	// The erp_control login cannot write roles, so the second step fails.
	_, err := provisioning.CreateAgency(t.Context(), control, control, agencyOn("broken.agency.test", "broken"))
	if err == nil {
		t.Fatal("got no error")
	}
	if n := count(t, control, `SELECT count(*) FROM core.tenants WHERE slug = 'broken'`); n != 0 {
		t.Error("the agency was kept")
	}
	if n := count(t, control, `SELECT count(*) FROM core.users WHERE email = 'owner@broken.agency.test'`); n != 0 {
		t.Error("the owner was kept")
	}

	// The same command works once the cause is gone.
	if _, err := provisioning.CreateAgency(t.Context(), control, app, agencyOn("broken.agency.test", "broken")); err != nil {
		t.Error(err)
	}
}

func TestCreateAgencyCommandReportsMistakes(t *testing.T) {
	client := tests.New(t)
	client.Command("agency:create").AssertFailed()

	database := tests.Shared(t)
	database.ControlURL = ""
	tests.NewOn(t, database).Command("agency:create").AssertFailed()

	database.ControlURL = database.AppURL
	tests.NewOn(t, database).Command(
		"agency:create --name Acme --domain wrong.agency.test --owner-name Ana --owner-email ana@agency.test").AssertFailed()
}
