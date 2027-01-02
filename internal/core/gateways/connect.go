package gateways

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/currencies"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/vault"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	namespace = "core.gateway"
	// MaxKey is the longest key that somebody may paste.
	MaxKey = 500
	// HookPath is where the services warn, before the ID of the service and that of the connection.
	HookPath = "/webhooks/in"
)

// Store receives money. Address is where the services find an agency.
type Store struct {
	DB      *sql.DB
	Keys    *vault.KeyRing
	Reg     *modules.Registry
	Client  *Client
	Address func(ctx context.Context, tenant string) (string, error)
	// Door says to whom the server may write (EM-154).
	Door portal.Door
}

func (s *Store) system(ctx context.Context, tenant string, reads bool, fn rls.TxFunc) error {
	return rls.WithSystemTx(ctx, s.DB, tenant, &sql.TxOptions{ReadOnly: reads}, fn)
}

// secret is what the vault has of a connection.
type secret struct {
	Key  string `json:"key"`
	Hook string `json:"hook"` // What the warnings of the service bring.
}

func secretKey(id string) string { return "g" + id }

// hookKey is where the secret of the warnings is, for a service that chooses it.
func hookKey(id string) string { return "h" + id }

// connection is a row of core.gateways.
type connection struct {
	id, tenant, provider, key, place string
	author, hook                     string
	public                           string // The key that the browser of a client has, or empty.
	ways                             []string
	closed, test                     bool
	keepsOff                         bool // The service did not let this account charge again, some days ago.
}

const selectConnections = `
	SELECT g.id::text, g.tenant_id::text, g.provider, g.record_key, g.place_id::text, g.author_id::text, g.hook_id, ARRAY_TO_STRING(g.ways, ','), g.closed_at IS NOT NULL, g.test, g.public_key, COALESCE(g.keeps_off_until > NOW(), FALSE)
	FROM core.gateways g WHERE g.tenant_id = $1 AND g.erased_at IS NULL`

func scanConnection(row sdk.Scanner, c *connection) error {
	var ways string
	err := row.Scan(&c.id, &c.tenant, &c.provider, &c.key, &c.place, &c.author, &c.hook, &ways, &c.closed, &c.test, &c.public, &c.keepsOff)
	c.ways = strings.Split(ways, ",")

	return err
}

func connectionsOf(ctx context.Context, tx *sql.Tx, tenant string) ([]connection, error) {
	rows, err := tx.QueryContext(ctx, selectConnections+` ORDER BY g.created_at, g.id`, tenant)

	return sdk.Collect(rows, err, scanConnection)
}

// reach opens the key of a connection. The service is nil when this installation does not have it anymore.
func (s *Store) reach(ctx context.Context, c connection) (call, secret, error) {
	of := s.Reg.Gateway(c.provider)
	if of == nil {
		return call{}, secret{}, fmt.Errorf("gateways: there is no service %s", c.provider)
	}
	sealed, err := vault.NewStore(s.DB, s.Keys).GetForRuntime(ctx, c.tenant, namespace, secretKey(c.id))
	if err != nil {
		return call{}, secret{}, err
	}
	defer sealed.Zero()
	var kept secret
	if err := json.Unmarshal(sealed.Bytes(), &kept); err != nil {
		return call{}, secret{}, errors.New("gateways: the secret of a connection is not one")
	}

	return call{s.Client, of, kept.Key}, kept, nil
}

// Connected is a connection as the settings show it. Nothing ever shows its key.
type Connected struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Test     bool   `json:"test"`
	Place    string `json:"place"`
	Name     string `json:"name"`
	Document string `json:"document"`
	Problem  string `json:"problem"`
	Since    string `json:"since"`
	// KeepsOff says that the service does not let this account charge again what a client allows (EM-155).
	KeepsOff bool `json:"keepsOff"`
}

// Check is a payment that waits for a person.
type Check struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Client   string `json:"client"`
	Href     string `json:"href"`
	Gross    int64  `json:"gross"`
	Currency string `json:"currency"`
	PaidOn   string `json:"paidOn"`
	Why      string `json:"why"`
	Key      string `json:"-"`
	Record   string `json:"-"`
}

// Desk is what the settings have.
type Desk struct {
	Connected []Connected    `json:"connected"`
	Checks    []Check        `json:"checks"`
	Places    []sdk.PayPlace `json:"places"`
	// Routes are who receives each way to pay.
	Routes []Route `json:"routes"`
	// Currencies are those of the agency.
	Currencies []string `json:"-"`
}

const maxChecks = 50

// Desk returns it, for who may connect a service to charge res.
func (s *Store) Desk(ctx context.Context, p *auth.Principal, res *modules.Resource) (d Desk, err error) {
	err = s.system(ctx, p.TenantID, true, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, provider, test, place_id::text, account_name, account_document,
				CASE WHEN problem <> 'key' AND answered_at < NOW() - $3 * INTERVAL '1 second' THEN 'quiet' ELSE problem END, TO_CHAR(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), COALESCE(keeps_off_until > NOW(), FALSE)
			FROM core.gateways WHERE tenant_id = $1 AND closed_at IS NULL AND record_key = $2 ORDER BY created_at, id`, p.TenantID, res.ListKey(), int64(quietAfter/time.Second))
		if d.Connected, err = sdk.Collect(rows, err, func(row sdk.Scanner, c *Connected) error {
			return row.Scan(&c.ID, &c.Provider, &c.Test, &c.Place, &c.Name, &c.Document, &c.Problem, &c.Since, &c.KeepsOff)
		}); err != nil {
			return err
		}
		rows, err = tx.QueryContext(ctx, `
			SELECT y.id::text, g.provider, p.display_name, y.gross, c.currency, y.paid_on::text, y.why, c.record_key, c.record_id::text
			FROM core.gateway_payments y JOIN core.gateway_charges c ON c.tenant_id = y.tenant_id AND c.id = y.charge_id
			JOIN core.gateways g ON g.tenant_id = c.tenant_id AND g.id = c.gateway_id JOIN core.parties p ON p.tenant_id = c.tenant_id AND p.id = c.client_id
			WHERE y.tenant_id = $1 AND y.state = 'check' AND c.record_key = $2 ORDER BY y.created_at, y.id LIMIT $3`, p.TenantID, res.ListKey(), maxChecks)
		if d.Checks, err = sdk.Collect(rows, err, func(row sdk.Scanner, c *Check) error {
			return row.Scan(&c.ID, &c.Provider, &c.Client, &c.Gross, &c.Currency, &c.PaidOn, &c.Why, &c.Key, &c.Record)
		}); err != nil {
			return err
		}
		for i := range d.Checks {
			d.Checks[i].Href = s.Reg.RecordPath(d.Checks[i].Key, d.Checks[i].Record)
		}
		if d.Currencies, err = currencies.Of(ctx, tx, p.TenantID); err != nil {
			return err
		}
		if d.Routes, _, err = s.routesOf(ctx, tx, p, res.ListKey()); err != nil {
			return err
		}
		d.Places, err = s.Reg.PayPlaces(ctx, tx, p.TenantID, p.MembershipID, res.ListKey())

		return err
	})
	d.Connected, d.Checks, d.Places = append([]Connected{}, d.Connected...), append([]Check{}, d.Checks...), append([]sdk.PayPlace{}, d.Places...)

	return d, err
}

// Solve takes a payment out of the list, once somebody looked at it.
func (s *Store) Solve(ctx context.Context, p *auth.Principal, id string) error {
	if !sdk.IsID(id) {
		return sdk.ErrNotFound
	}

	return s.system(ctx, p.TenantID, false, func(ctx context.Context, tx *sql.Tx) error {
		return one(tx.ExecContext(ctx, `
			UPDATE core.gateway_payments SET state = 'solved', solved_by = $3, solved_at = NOW() WHERE tenant_id = $1 AND id = $2 AND state = 'check'`, p.TenantID, id, p.MembershipID))
	})
}

func one(done sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := done.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, sdk.ErrNotFound)
	}

	return nil
}

// trouble is why a service refuses, in a field of the form.
func trouble(of *modules.Gateway, err error) error {
	switch {
	case errors.Is(err, sdk.ErrGatewayKey):
		return &sdk.FieldError{Field: "key", Key: of.Module + ".gateway." + of.ID + "_key_wrong"}
	case errors.Is(err, sdk.ErrGatewayDown), errors.Is(err, sdk.ErrNotFound):
		return &sdk.FieldError{Field: "key", Key: "core.gateways.down", Values: map[string]any{"name": of.Name}}
	}
	if _, refused := errors.AsType[*sdk.GatewayRefusal](err); refused {
		return &sdk.FieldError{Field: "key", Key: of.Module + ".gateway." + of.ID + "_key_wrong"}
	}

	return err
}

// Look says whose key it is, before anybody keeps it.
func (s *Store) Look(ctx context.Context, of *modules.Gateway, key string) (sdk.GatewayAccount, bool, error) {
	key = strings.TrimSpace(key)
	if key == "" || len(key) > MaxKey || strings.ContainsFunc(key, func(c rune) bool { return c <= ' ' || c > '~' }) {
		return sdk.GatewayAccount{}, false, trouble(of, sdk.ErrGatewayKey)
	}
	account, err := of.Account(ctx, call{s.Client, of, key})
	if err != nil {
		return account, false, trouble(of, err)
	}

	return account, of.IsTest(key), nil
}

// pair makes sure that the public key is of the same account as the other one. Without it, only a client would find the mistake.
func (s *Store) pair(ctx context.Context, of *modules.Gateway, key, public string) error {
	if of.Inside == nil {
		return nil
	}
	wrong := &sdk.FieldError{Field: "public", Key: of.Module + ".gateway." + of.ID + "_public_wrong"}
	if len(public) > MaxKey || strings.ContainsFunc(public, func(c rune) bool { return c <= ' ' || c > '~' }) || !of.Inside.Fits(public, key) {
		return wrong
	}
	err := of.Inside.Pair(ctx, call{s.Client, of, key}, call{s.Client, of, public})
	if errors.Is(err, sdk.ErrGatewayForeign) {
		return wrong
	}

	return trouble(of, err)
}

// Try is Look with everything that somebody pasted.
func (s *Store) Try(ctx context.Context, of *modules.Gateway, c Choice) (sdk.GatewayAccount, bool, error) {
	account, test, err := s.Look(ctx, of, c.Key)
	if err == nil {
		err = s.pair(ctx, of, strings.TrimSpace(c.Key), strings.TrimSpace(c.Public))
	}

	return account, test, err
}

// Choice is what somebody answers about a service.
type Choice struct {
	Key string
	// Public is the key for the browser, for a service with a form in the page.
	Public string
	Place  string
	Ways   []string
}

// check returns the place of a choice. Except is the connection that changes, if there is one.
func (s *Store) check(ctx context.Context, p *auth.Principal, of *modules.Gateway, res *modules.Resource, place, except string) (found sdk.PayPlace, err error) {
	return found, s.system(ctx, p.TenantID, true, func(ctx context.Context, tx *sql.Tx) error {
		places, err := s.Reg.PayPlaces(ctx, tx, p.TenantID, p.MembershipID, res.ListKey())
		if err != nil {
			return err
		}
		at := slices.IndexFunc(places, func(one sdk.PayPlace) bool { return one.ID == place && of.Charges(one.Currency) })
		if at < 0 {
			return &sdk.FieldError{Field: "place", Key: "core.gateways.no_place"}
		}
		found = places[at]
		others, err := connectionsOf(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		for _, other := range others { // Two accounts of one service would be the same answer in the choice of who receives.
			same := slices.ContainsFunc(places, func(one sdk.PayPlace) bool { return one.ID == other.place && one.CompanyID == found.CompanyID })
			if same && !other.closed && other.provider == of.ID && other.id != except {
				return &sdk.FieldError{Field: "place", Key: "core.gateways.twice", Values: map[string]any{"name": of.Name}}
			}
		}

		return nil
	})
}

// ready asks the service whether the agency may receive in these ways.
func ready(ctx context.Context, to call, ways []string) error {
	if to.of.Ready == nil {
		return nil
	}
	wanted := make([]sdk.PayWay, len(ways))
	for i, way := range ways {
		wanted[i] = sdk.PayWay(way)
	}
	err := to.of.Ready(ctx, to, wanted)
	if lacks, ok := errors.AsType[*sdk.Refusal](err); ok {
		return &sdk.FieldError{Field: "ways", Key: lacks.Key, Values: lacks.Values}
	}

	return err
}

// Connect keeps a key, and asks the service to warn this server. The person confirmed who they are just before.
func (s *Store) Connect(ctx context.Context, p *auth.Principal, of *modules.Gateway, res *modules.Resource, c Choice, ip string) error {
	if c.Key, c.Public = strings.TrimSpace(c.Key), strings.TrimSpace(c.Public); of.Inside == nil {
		c.Public = ""
	}
	account, test, err := s.Try(ctx, of, c)
	if err != nil {
		return err
	}
	place, err := s.check(ctx, p, of, res, c.Place, "")
	if err != nil {
		return err
	}
	ways := []string{}
	for _, way := range of.Ways {
		if slices.Contains(c.Ways, string(way)) {
			ways = append(ways, string(way))
		}
	}
	if len(ways) == 0 {
		return &sdk.FieldError{Field: "ways", Key: "core.gateways.no_way"}
	}
	if err := ready(ctx, call{s.Client, of, c.Key}, ways); err != nil {
		return err
	}
	id, word := sdk.NewID(), make([]byte, 32)
	if _, err := rand.Read(word); err != nil {
		return err
	}
	kept := secret{Key: c.Key, Hook: hex.EncodeToString(word)}
	text, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	if _, err := vault.NewStore(s.DB, s.Keys).Put(ctx, p, namespace, secretKey(id), text, vault.WriteOptions{RequireStepUp: true, IPAddress: ip}); err != nil {
		return err
	}
	// A server that the service does not reach, such as one on a computer, still asks for itself.
	hook, problem := s.listen(ctx, connection{id: id, tenant: p.TenantID, provider: of.ID}, call{s.Client, of, c.Key}, kept, p.Email), ""
	if hook == "" {
		problem = problemSilent
	}

	return s.system(ctx, p.TenantID, false, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.gateways (id, tenant_id, provider, test, record_key, place_id, ways, account_name, account_document, hook_id, problem, author_id, public_key)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
			id, p.TenantID, of.ID, test, res.ListKey(), c.Place, ways, account.Name, account.Document, hook, problem, p.MembershipID, c.Public); err != nil {
			return err
		}
		codes, err := currencies.Of(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		codes = slices.DeleteFunc(codes, func(code string) bool { return !of.Charges(code) || code != place.Currency && !of.Exchanges })
		answers := make([]Answer, len(ways)) // Whoever says that the clients pay here takes these ways from the other services.
		for i, way := range ways {
			answers[i] = Answer{way, codes, id}
		}
		if err := choose(ctx, tx, p, res.ListKey(), place.CompanyID, answers); err != nil {
			return err
		}

		return audit(ctx, tx, p, "gateway.connected", id, of.ID, ip)
	})
}

// The problems of a connection.
const (
	problemKey    = "key"
	problemSilent = "silent"
)

// quietAfter is how long a service may leave the worker without an answer before the settings say so. Nothing keeps it as a problem,
// because a worker that stopped could not write it.
const quietAfter = 3 * Every

// listen asks the service to warn this server, and returns an empty text when it does not.
func (s *Store) listen(ctx context.Context, c connection, to call, kept secret, email string) string {
	root, err := s.Address(ctx, c.tenant)
	if err != nil || !strings.HasPrefix(root, "https://") {
		return ""
	}
	made, err := to.of.Listen(ctx, to, sdk.GatewayHook{URL: root + HookPath + "/" + c.provider + "/" + c.id, Email: email, Secret: kept.Hook})
	if err != nil {
		return ""
	}
	if made.Secret != "" {
		if err := s.keepHook(ctx, c, made.Secret); err != nil { // Nobody would believe its warnings.
			_ = to.of.Deafen(ctx, to, made.ID)

			return ""
		}
	}

	return made.ID
}

// keepHook keeps the secret that a service chose for its warnings, in place of the one of before.
func (s *Store) keepHook(ctx context.Context, c connection, word string) error {
	if err := s.system(ctx, c.tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM core.tenant_secrets WHERE tenant_id = $1 AND namespace = $2 AND secret_key = $3`, c.tenant, namespace, hookKey(c.id))

		return err
	}); err != nil {
		return err
	}
	sealed, err := vault.NewStore(s.DB, s.Keys).Own(ctx, c.tenant, namespace, hookKey(c.id), func() ([]byte, error) { return []byte(word), nil })
	if err != nil {
		return err
	}
	sealed.Zero()

	return nil
}

// hookSecret is what the warnings of a connection bring.
func (s *Store) hookSecret(ctx context.Context, c connection, kept secret) (string, error) {
	sealed, err := vault.NewStore(s.DB, s.Keys).GetForRuntime(ctx, c.tenant, namespace, hookKey(c.id))
	if errors.Is(err, vault.ErrSecretNotFound) {
		return kept.Hook, nil
	}
	if err != nil {
		return "", err
	}
	defer sealed.Zero()

	return string(sealed.Bytes()), nil
}

// Change is another place. The charges that are open stay as they are: only the money of the next payments goes there.
func (s *Store) Change(ctx context.Context, p *auth.Principal, res *modules.Resource, id string, c Choice, ip string) error {
	before, err := s.find(ctx, p, res, id)
	if err != nil {
		return err
	}
	of := s.Reg.Gateway(before.provider)
	if of == nil {
		return sdk.ErrNotFound
	}
	place, err := s.check(ctx, p, of, res, c.Place, id)
	if err != nil {
		return err
	}

	return s.system(ctx, p.TenantID, false, func(ctx context.Context, tx *sql.Tx) error {
		if err := one(tx.ExecContext(ctx, `UPDATE core.gateways SET place_id = $3 WHERE tenant_id = $1 AND id = $2 AND closed_at IS NULL`, p.TenantID, id, c.Place)); err != nil {
			return err
		}
		// What it received for another company, somebody chooses again.
		if _, err := tx.ExecContext(ctx, `DELETE FROM core.gateway_routes WHERE tenant_id = $1 AND gateway_id = $2 AND company_id IS DISTINCT FROM NULLIF($3, '')::uuid`, p.TenantID, id, place.CompanyID); err != nil {
			return err
		}

		return audit(ctx, tx, p, "gateway.changed", id, of.ID, ip)
	})
}

// NewKey changes the key of a connection, for another one of the same account.
func (s *Store) NewKey(ctx context.Context, p *auth.Principal, res *modules.Resource, id, key, ip string) error {
	before, err := s.find(ctx, p, res, id)
	if err != nil {
		return err
	}
	old, kept, err := s.reach(ctx, before)
	if err != nil {
		return err
	}
	key = strings.TrimSpace(key)
	account, test, err := s.Look(ctx, old.of, key)
	if err != nil {
		return err
	}
	var document string
	var was bool
	if err := s.system(ctx, p.TenantID, true, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT account_document, test FROM core.gateways WHERE tenant_id = $1 AND id = $2`, p.TenantID, id).Scan(&document, &was)
	}); err != nil {
		return err
	}
	// Its charges and its clients are of the other account.
	same := account.Document == document
	if before.public != "" { // Some keys cannot say whose they are, and the public one always can.
		same = s.pair(ctx, old.of, key, before.public) == nil
	}
	if !same || test != was {
		return &sdk.FieldError{Field: "key", Key: "core.gateways.other_account"}
	}
	kept.Key = key
	text, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	if _, err := vault.NewStore(s.DB, s.Keys).Put(ctx, p, namespace, secretKey(id), text, vault.WriteOptions{RequireStepUp: true, IPAddress: ip}); err != nil {
		return err
	}

	return s.system(ctx, p.TenantID, false, func(ctx context.Context, tx *sql.Tx) error {
		// The worker looks at the warnings again at once.
		if err := one(tx.ExecContext(ctx, `UPDATE core.gateways SET problem = CASE WHEN hook_id = '' THEN 'silent' ELSE '' END, checked_at = 'epoch', answered_at = NOW() WHERE tenant_id = $1 AND id = $2 AND closed_at IS NULL`, p.TenantID, id)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE core.gateway_charges SET next_at = NOW() WHERE tenant_id = $1 AND gateway_id = $2 AND next_at IS NOT NULL`, p.TenantID, id); err != nil {
			return err
		}

		return audit(ctx, tx, p, "gateway.key_changed", id, before.provider, ip)
	})
}

// Disconnect stops a service at once for the clients. The worker then takes away what is open there, and erases the key.
func (s *Store) Disconnect(ctx context.Context, p *auth.Principal, res *modules.Resource, id, ip string) error {
	before, err := s.find(ctx, p, res, id)
	if err != nil {
		return err
	}

	return s.system(ctx, p.TenantID, false, func(ctx context.Context, tx *sql.Tx) error {
		if err := one(tx.ExecContext(ctx, `UPDATE core.gateways SET closed_at = NOW() WHERE tenant_id = $1 AND id = $2 AND closed_at IS NULL`, p.TenantID, id)); err != nil {
			return err
		}
		// Another service that started with the same ways receives in them again.
		if _, err := tx.ExecContext(ctx, `DELETE FROM core.gateway_routes WHERE tenant_id = $1 AND gateway_id = $2`, p.TenantID, id); err != nil {
			return err
		}

		return audit(ctx, tx, p, "gateway.disconnected", id, before.provider, ip)
	})
}

func (s *Store) find(ctx context.Context, p *auth.Principal, res *modules.Resource, id string) (c connection, err error) {
	if !sdk.IsID(id) {
		return c, sdk.ErrNotFound
	}
	err = s.system(ctx, p.TenantID, true, func(ctx context.Context, tx *sql.Tx) error {
		return scanConnection(tx.QueryRowContext(ctx, selectConnections+` AND g.id = $2 AND g.closed_at IS NULL AND g.record_key = $3`, p.TenantID, id, res.ListKey()), &c)
	})
	if errors.Is(err, sql.ErrNoRows) {
		err = sdk.ErrNotFound
	}

	return c, err
}

func audit(ctx context.Context, tx *sql.Tx, p *auth.Principal, action, id, provider, ip string) error {
	return auth.AuditChange(ctx, tx, p, action, "gateway", id, ip, map[string]any{"provider": provider})
}
