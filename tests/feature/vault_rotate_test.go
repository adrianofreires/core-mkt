package feature_test

import (
	"errors"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/internal/core/vault"
	"github.com/adrianofreires/core-mkt/tests"
)

func TestTheMasterKeyChangesWithoutLosingASecret(t *testing.T) {
	// The first one is the key of every test, and neither is a key of anything real.
	old, fresh := "test:"+strings.Repeat("A", 43)+"=", "new:"+strings.Repeat("B", 43)+"="
	// On a database of its own: the command changes the secrets of every agency, and the other tests keep theirs.
	database := tests.EmptyDatabase(t)
	app := tests.NewOn(t, database, vaultOn())
	app.Command("erp:migrate").AssertSuccessful()
	a := newTeamOn(t, app)
	client := a.newClient(a.owner, "Aurora")
	passwords := map[string]string{}
	for _, name := range []string{"One", "Two", "Three", "Four", "Five"} {
		password := name + "-" + forno
		passwords[a.newAccess(a.owner, client, name, map[string]any{"secrets": map[string]string{"password": password, "note": "note of " + name}})] = password
	}
	admin := openAs(t, database.AdminURL)
	var tenant string
	if err := admin.QueryRow(`SELECT id::text FROM core.tenants`).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	under := func(key string) (n int) {
		t.Helper()
		err := admin.QueryRow(`
			SELECT (SELECT count(*) FROM core.client_access_secrets WHERE kek_id = $1)
			     + (SELECT count(*) FROM core.user_second_factors WHERE kek_id = $1)
			     + (SELECT count(*) FROM core.tenant_secrets WHERE kek_id = $1)`, key).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}

		return n
	}
	// Nothing uses the secrets of integrations yet, and the change covers them too.
	first, err := vault.ParseKeyRing(old, "")
	if err != nil {
		t.Fatal(err)
	}
	token, err := first.Seal(tenant, "integrations.example", "token", []byte("token-of-an-integration"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(`
		INSERT INTO core.tenant_secrets (id, tenant_id, namespace, secret_key, kek_id, wrapped_dek, ciphertext)
		VALUES (gen_random_uuid(), $1, 'integrations.example', 'token', $2, $3, $4)`, tenant, token.KEKID, token.WrappedDEK, token.Ciphertext); err != nil {
		t.Fatal(err)
	}
	all := under("test")
	if all != 12 {
		t.Fatalf("got %d secrets before the change, want 10 of the accesses, the second factor of the owner, and the token", all)
	}

	// The new key comes first, and the old one stays while secrets need it.
	both := tests.NewOn(t, database, vaultOn(), laraveltest.Env(map[string]string{"VAULT_KEYS": fresh + "," + old}))
	password := tests.NewPassword(t, both, a.domain)
	b := &agencyTeam{t, both, a.emails, a.domain, tests.SignInAs(t, both, a.domain, a.email("owner"), password)}
	sameAsBefore := func(team *agencyTeam) {
		t.Helper()
		for access, want := range passwords {
			if shown := team.see(team.owner, access); shown.Password != want || !strings.HasPrefix(shown.Note, "note of ") {
				t.Errorf("%s opens as %+v, want the password %q", access, shown, want)
			}
		}
	}

	// The work stops in the middle: what moved stays moved, and everything still opens.
	ring, err := vault.ParseKeyRing(fresh+","+old, "")
	if err != nil {
		t.Fatal(err)
	}
	stopped := errors.New("the server went down")
	done, err := vault.Rotate(t.Context(), openAs(t, database.AppURL), ring, []string{tenant}, 3, func(so vault.Rotated) error {
		if so.Moved >= 6 {
			return stopped
		}

		return nil
	})
	if !errors.Is(err, stopped) || done.Moved != 6 || done.Failed != 0 {
		t.Fatalf("got %+v and %v, want 6 secrets moved before the stop", done, err)
	}
	if left, moved := under("test"), under("new"); left != all-6 || moved != 6 {
		t.Fatalf("after the stop, %d secrets under the old key and %d under the new one", left, moved)
	}
	sameAsBefore(b)

	// A secret that no key opens stays, and the command says that the old keys must stay too.
	rotate := func(app *laraveltest.Client) *laraveltest.CommandResult {
		return app.CommandArgs([]string{"vault:rotate", "--batch", "2"})
	}
	if _, err := admin.Exec(`UPDATE core.client_access_secrets SET kek_id = 'lost' WHERE kek_id = 'test' AND ctid = (SELECT min(ctid) FROM core.client_access_secrets WHERE kek_id = 'test')`); err != nil {
		t.Fatal(err)
	}
	if out := rotate(both).AssertFailed(); !strings.Contains(out.Stderr+out.Stdout, "keep every key") {
		t.Errorf("got %q and %q, want the warning to keep the keys", out.Stdout, out.Stderr)
	}
	if left, lost := under("test"), under("lost"); left != 0 || lost != 1 {
		t.Fatalf("got %d secrets under the old key and %d that nothing opens, want 0 and 1", left, lost)
	}
	if _, err := admin.Exec(`UPDATE core.client_access_secrets SET kek_id = 'test' WHERE kek_id = 'lost'`); err != nil {
		t.Fatal(err)
	}

	// It starts again and ends, and a third time finds nothing to do.
	rotate(both).AssertSuccessful()
	rotate(both).AssertSuccessful()
	if left, moved := under("test"), under("new"); left != 0 || moved != all {
		t.Fatalf("at the end, %d secrets under the old key and %d under the new one, want 0 and %d", left, moved, all)
	}
	sameAsBefore(b)

	// The old key leaves VAULT_KEYS, and nothing misses it.
	only := tests.NewOn(t, database, vaultOn(), laraveltest.Env(map[string]string{"VAULT_KEYS": fresh}))
	sameAsBefore(&agencyTeam{t, only, a.emails, a.domain, tests.SignInAs(t, only, a.domain, a.email("owner"), password)})
	alone, err := vault.ParseKeyRing(fresh, "")
	if err != nil {
		t.Fatal(err)
	}
	var (
		person string
		sealed vault.Envelope
	)
	if err := admin.QueryRow(`SELECT user_id::text, kek_id, wrapped_dek, ciphertext FROM core.user_second_factors`).
		Scan(&person, &sealed.KEKID, &sealed.WrappedDEK, &sealed.Ciphertext); err != nil {
		t.Fatal(err)
	}
	if secret, err := alone.Open(tenant, "core.second_factor", person, sealed); err != nil || len(secret) == 0 {
		t.Errorf("the second factor of the owner does not open with the new key alone: %v", err)
	}
	if err := admin.QueryRow(`SELECT kek_id, wrapped_dek, ciphertext FROM core.tenant_secrets`).Scan(&sealed.KEKID, &sealed.WrappedDEK, &sealed.Ciphertext); err != nil {
		t.Fatal(err)
	}
	if secret, err := alone.Open(tenant, "integrations.example", "token", sealed); err != nil || string(secret) != "token-of-an-integration" {
		t.Errorf("the token gives %q and %v with the new key alone", secret, err)
	}
}
