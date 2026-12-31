-- Accounts, categories, and entries. The search_path of a migration is the schema of the module, mod_finance.

-- Where the money of the agency is. Every amount of an account is in its currency.
CREATE TABLE accounts (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) > 0),
    kind TEXT NOT NULL CHECK (kind IN ('checking', 'digital', 'savings', 'abroad', 'cash')),
    company_id UUID NULL, -- of the agency. Only the Core reads its companies, and it never deletes one
    currency CHAR(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    opening BIGINT NOT NULL DEFAULT 0, -- what it had when opened_on began, in minor units. It may be negative
    opened_on DATE NOT NULL,
    state TEXT NOT NULL DEFAULT 'active' CHECK (state IN ('active', 'closed')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL REFERENCES core.users(id),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, id, currency)
);
CREATE INDEX idx_accounts_list ON accounts (tenant_id, state, LOWER(name), id);

-- The categories that the agency changed. One that never did has no rows here, and uses those of the module.
CREATE TABLE categories (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    id TEXT NOT NULL CHECK (id ~ '^[a-z0-9-]{1,40}$'),
    name TEXT NULL CHECK (LENGTH(TRIM(name)) > 0), -- without one, it has the translated name of the module
    part TEXT NOT NULL CHECK (part IN ('revenue', 'tax', 'job', 'team', 'fixed', 'bank', 'outside')),
    position INTEGER NOT NULL,
    off BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    PRIMARY KEY (tenant_id, id)
);

-- Money that came in, that went out, or that moved between two accounts. The foreign keys with the currency keep every
-- amount in that of its account.
CREATE TABLE entries (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('in', 'out', 'move')),
    title TEXT NOT NULL CHECK (LENGTH(TRIM(title)) > 0),
    note TEXT NOT NULL DEFAULT '',
    account_id UUID NOT NULL,
    currency CHAR(3) NOT NULL,
    amount BIGINT NOT NULL CHECK (amount > 0), -- minor units
    to_account_id UUID NULL,
    to_currency CHAR(3) NULL,
    to_amount BIGINT NULL CHECK (to_amount > 0), -- what arrived, which somebody typed when the currencies differ
    category_id TEXT NULL,
    client_id UUID NULL,
    belongs_on DATE NOT NULL CHECK (EXTRACT(DAY FROM belongs_on) = 1), -- the month of the work
    due_on DATE NULL,
    paid_on DATE NULL,
    day DATE GENERATED ALWAYS AS (COALESCE(paid_on, due_on)) STORED,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL REFERENCES core.users(id),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    UNIQUE (tenant_id, id),
    CHECK (COALESCE(paid_on, due_on) IS NOT NULL),
    CHECK ((kind = 'move') = (category_id IS NULL)),
    CHECK ((kind = 'move') = (to_account_id IS NOT NULL) AND (to_account_id IS NULL) = (to_currency IS NULL) AND (to_account_id IS NULL) = (to_amount IS NULL)),
    CHECK (kind <> 'move' OR client_id IS NULL AND paid_on IS NOT NULL AND to_account_id <> account_id),
    CHECK (to_currency <> currency OR to_amount = amount),
    FOREIGN KEY (tenant_id, account_id, currency) REFERENCES accounts (tenant_id, id, currency),
    FOREIGN KEY (tenant_id, to_account_id, to_currency) REFERENCES accounts (tenant_id, id, currency),
    FOREIGN KEY (tenant_id, client_id) REFERENCES core.parties (tenant_id, id)
);
CREATE INDEX idx_entries_list ON entries (tenant_id, day DESC, id DESC);
CREATE INDEX idx_entries_open ON entries (tenant_id, due_on, id) WHERE paid_on IS NULL;
CREATE INDEX idx_entries_account ON entries (tenant_id, account_id, day DESC);
CREATE INDEX idx_entries_to_account ON entries (tenant_id, to_account_id, day DESC) WHERE to_account_id IS NOT NULL;
CREATE INDEX idx_entries_client ON entries (tenant_id, client_id, day DESC) WHERE client_id IS NOT NULL;
CREATE INDEX idx_entries_category ON entries (tenant_id, category_id);

-- What somebody changed, in an entry or in an account.
CREATE TABLE activity (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    entry_id UUID NULL,
    account_id UUID NULL,
    actor_id UUID NOT NULL, -- a membership
    action TEXT NOT NULL,
    before TEXT NOT NULL DEFAULT '',
    after TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((entry_id IS NULL) <> (account_id IS NULL)),
    FOREIGN KEY (tenant_id, entry_id) REFERENCES entries (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, account_id) REFERENCES accounts (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, actor_id) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_activity_entry ON activity (tenant_id, entry_id, id DESC) WHERE entry_id IS NOT NULL;
CREATE INDEX idx_activity_account ON activity (tenant_id, account_id, id DESC) WHERE account_id IS NOT NULL;

ALTER TABLE accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE accounts FORCE ROW LEVEL SECURITY;
ALTER TABLE categories ENABLE ROW LEVEL SECURITY;
ALTER TABLE categories FORCE ROW LEVEL SECURITY;
ALTER TABLE entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE entries FORCE ROW LEVEL SECURITY;
ALTER TABLE activity ENABLE ROW LEVEL SECURITY;
ALTER TABLE activity FORCE ROW LEVEL SECURITY;

-- An account is of the whole agency, so only its author sees it with a smaller data scope. The system reads the names, for
-- who writes entries, and counts what uses an account or a category.
CREATE POLICY accounts_select ON accounts FOR SELECT TO erp_app
    USING (core.rls_in_scope(NULL, created_by, ARRAY[]::uuid[]) OR core.rls_actor() = 'system');
CREATE POLICY accounts_insert ON accounts FOR INSERT TO erp_app
    WITH CHECK (created_by = core.rls_user_id() AND core.rls_in_scope(NULL, created_by, ARRAY[]::uuid[]));
CREATE POLICY accounts_update ON accounts FOR UPDATE TO erp_app
    USING (core.rls_in_scope(NULL, created_by, ARRAY[]::uuid[]))
    WITH CHECK (core.rls_in_scope(NULL, created_by, ARRAY[]::uuid[]));
CREATE POLICY accounts_delete ON accounts FOR DELETE TO erp_app
    USING (core.rls_in_scope(NULL, created_by, ARRAY[]::uuid[]));

CREATE POLICY categories_all ON categories FOR ALL TO erp_app
    USING (core.rls_actor() IN ('agency_member', 'system'))
    WITH CHECK (core.rls_actor() IN ('agency_member', 'system') AND updated_by = core.rls_user_id());

-- One about a client is for who sees that client. One about the agency is for who sees everything, and for its author.
CREATE POLICY entries_select ON entries FOR SELECT TO erp_app
    USING (core.rls_in_scope(client_id, created_by, ARRAY[]::uuid[]) OR core.rls_actor() = 'system');
CREATE POLICY entries_insert ON entries FOR INSERT TO erp_app
    WITH CHECK (created_by = core.rls_user_id() AND core.rls_in_scope(client_id, created_by, ARRAY[]::uuid[]));
CREATE POLICY entries_update ON entries FOR UPDATE TO erp_app
    USING (core.rls_in_scope(client_id, created_by, ARRAY[]::uuid[]))
    WITH CHECK (core.rls_in_scope(client_id, created_by, ARRAY[]::uuid[]));
CREATE POLICY entries_delete ON entries FOR DELETE TO erp_app
    USING (core.rls_in_scope(client_id, created_by, ARRAY[]::uuid[]));

-- Whoever sees the entry or the account. Nobody changes what is written here.
CREATE POLICY activity_select ON activity FOR SELECT TO erp_app
    USING (EXISTS (SELECT 1 FROM entries e WHERE e.tenant_id = activity.tenant_id AND e.id = activity.entry_id)
        OR EXISTS (SELECT 1 FROM accounts a WHERE a.tenant_id = activity.tenant_id AND a.id = activity.account_id));
CREATE POLICY activity_insert ON activity FOR INSERT TO erp_app
    WITH CHECK (actor_id = core.rls_membership_id()
        AND (EXISTS (SELECT 1 FROM entries e WHERE e.tenant_id = activity.tenant_id AND e.id = activity.entry_id)
            OR EXISTS (SELECT 1 FROM accounts a WHERE a.tenant_id = activity.tenant_id AND a.id = activity.account_id)));
