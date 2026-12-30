-- EM-108: what people sign. The system draws the PDF once, keeps it with its SHA-256, and from then on nobody changes it, not
-- even the system: the database refuses it. The team writes down who signed that file somewhere else.

-- A version of a record that is ready to sign. Its people are those of that day, as in the file.
CREATE TABLE core.signings (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    record_key TEXT NOT NULL,
    record_id UUID NOT NULL,
    version INTEGER NOT NULL CHECK (version > 0),
    file BYTEA NOT NULL CHECK (OCTET_LENGTH(file) BETWEEN 1 AND 20971520),
    sha256 TEXT NOT NULL,
    people JSONB NOT NULL CHECK (JSONB_TYPEOF(people) = 'array' AND JSONB_ARRAY_LENGTH(people) BETWEEN 1 AND 20),
    page JSONB NOT NULL, -- the text and the values of its fields, for the screen
    wait_until DATE NULL, -- it only warns
    author_id UUID NOT NULL, -- a membership
    created_at TIMESTAMPTZ NOT NULL DEFAULT CLOCK_TIMESTAMP(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, record_key, record_id, version),
    CONSTRAINT signings_mark CHECK (sha256 = ENCODE(SHA256(file), 'hex')),
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id)
);

-- What happened to a version, in order. A mistake gets another row, and both stay.
CREATE TABLE core.signing_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    signing_id UUID NOT NULL,
    -- signed and refused are of a person, voided is of a signature, waiting takes a refusal back, and reopened ends the version.
    kind TEXT NOT NULL CHECK (kind IN ('signed', 'refused', 'voided', 'waiting', 'reopened')),
    person INTEGER NULL CHECK (person >= 0), -- the place in people
    signed_on DATE NULL,
    place TEXT NOT NULL DEFAULT '' CHECK (place ~ '^[a-z]{0,20}$'),
    voids UUID NULL,
    why TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(why) <= 1000),
    author_id UUID NOT NULL, -- a membership
    created_at TIMESTAMPTZ NOT NULL DEFAULT CLOCK_TIMESTAMP(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, voids),
    CHECK ((kind IN ('signed', 'refused')) = (person IS NOT NULL)),
    CHECK ((kind = 'signed') = (signed_on IS NOT NULL) AND (kind = 'signed') = (place <> '')),
    CHECK ((kind = 'voided') = (voids IS NOT NULL)),
    CHECK (kind NOT IN ('refused', 'voided', 'reopened') OR why <> ''),
    FOREIGN KEY (tenant_id, signing_id) REFERENCES core.signings (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, voids) REFERENCES core.signing_events (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_core_signing_events_signing ON core.signing_events (tenant_id, signing_id, id);

-- The signed PDF that somebody sent. The last one counts, and the others stay. Without ON DELETE, the file never goes first.
ALTER TABLE core.attachments ADD CONSTRAINT attachments_tenant_id_id_key UNIQUE (tenant_id, id);
CREATE TABLE core.signed_files (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    record_key TEXT NOT NULL,
    record_id UUID NOT NULL,
    attachment_id UUID NOT NULL,
    author_id UUID NOT NULL, -- a membership
    created_at TIMESTAMPTZ NOT NULL DEFAULT CLOCK_TIMESTAMP(),
    UNIQUE (tenant_id, attachment_id),
    FOREIGN KEY (tenant_id, attachment_id) REFERENCES core.attachments (tenant_id, id),
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_core_signed_files_record ON core.signed_files (tenant_id, record_key, record_id, id);

-- For how many years after its end a signed record stays. Without a number, it always stays.
ALTER TABLE core.paper_looks ADD COLUMN keep_years INTEGER NULL CHECK (keep_years IN (5, 10, 20));

-- An owner decided that a signed record goes, after that time. Without this row, the database deletes nothing below.
CREATE TABLE core.signed_gone (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    record_key TEXT NOT NULL,
    record_id UUID NOT NULL,
    ended_on DATE NOT NULL,
    author_id UUID NOT NULL, -- a membership
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, record_key, record_id),
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id)
);

DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['signings', 'signing_events', 'signed_files', 'signed_gone']
    LOOP
        EXECUTE format('ALTER TABLE core.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE core.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_insert', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview())', tbl || '_block_preview_delete', tbl);
        -- As core.papers: only the module knows who sees a record, so the Core asks it first and then works as the system.
        EXECUTE format('CREATE POLICY %I ON core.%I FOR ALL TO erp_app
            USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')
            WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')', tbl || '_system', tbl);
        EXECUTE format('REVOKE UPDATE, TRUNCATE ON core.%I FROM erp_app', tbl);
    END LOOP;
END
$$;
REVOKE DELETE ON core.signing_events, core.signed_gone FROM erp_app; -- The events go with their version.

-- Whoever signed did it with one file, so a record with a signature that stands has no other version.
CREATE FUNCTION core.has_signature(record_key TEXT, record_id UUID, voided BOOLEAN) RETURNS BOOLEAN
    LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS
$$
    SELECT EXISTS (
        SELECT 1 FROM core.signings s JOIN core.signing_events e ON e.tenant_id = s.tenant_id AND e.signing_id = s.id
        WHERE s.tenant_id = core.rls_tenant_id() AND s.record_key = $1 AND s.record_id = $2 AND e.kind = 'signed'
            AND ($3 OR NOT EXISTS (SELECT 1 FROM core.signing_events v WHERE v.tenant_id = e.tenant_id AND v.voids = e.id)))
$$;
CREATE FUNCTION core.has_gone(record_key TEXT, record_id UUID) RETURNS BOOLEAN
    LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS
$$
    SELECT EXISTS (SELECT 1 FROM core.signed_gone g WHERE g.tenant_id = core.rls_tenant_id() AND g.record_key = $1 AND g.record_id = $2)
$$;

CREATE POLICY signings_signed ON core.signings AS RESTRICTIVE FOR INSERT TO erp_app
    WITH CHECK (NOT core.has_signature(record_key, record_id, FALSE));

-- A draft that nobody ever signed may go with its versions. Anything else waits for an owner.
CREATE POLICY signings_stay ON core.signings AS RESTRICTIVE FOR DELETE TO erp_app
    USING (NOT core.has_signature(record_key, record_id, TRUE) OR core.has_gone(record_key, record_id));
CREATE POLICY signed_files_stay ON core.signed_files AS RESTRICTIVE FOR DELETE TO erp_app USING (core.has_gone(record_key, record_id));
CREATE POLICY signed_gone_later ON core.signed_gone AS RESTRICTIVE FOR INSERT TO erp_app
    WITH CHECK (ended_on + MAKE_INTERVAL(years => (SELECT l.keep_years FROM core.paper_looks l WHERE l.tenant_id = signed_gone.tenant_id)) < CURRENT_DATE);

-- The text below a signature stays as it was.
CREATE POLICY papers_signed ON core.papers AS RESTRICTIVE FOR UPDATE TO erp_app
    USING (TRUE) WITH CHECK (NOT core.has_signature(record_key, record_id, FALSE));
CREATE POLICY paper_signers_signed_insert ON core.paper_signers AS RESTRICTIVE FOR INSERT TO erp_app
    WITH CHECK (NOT core.has_signature(record_key, record_id, FALSE));
-- A signed PDF never goes to the trash, nor changes its name.
CREATE FUNCTION core.keep_signed_file() RETURNS TRIGGER
    LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS
$$
BEGIN
    IF (NEW.deleted_at IS NOT NULL OR NEW.name <> OLD.name OR NEW.record_id <> OLD.record_id OR NEW.record_key <> OLD.record_key)
        AND EXISTS (SELECT 1 FROM core.signed_files k WHERE k.tenant_id = OLD.tenant_id AND k.attachment_id = OLD.id) THEN
        RAISE EXCEPTION 'attachment % is a signed document', OLD.id USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER attachments_keep_signed BEFORE UPDATE ON core.attachments FOR EACH ROW EXECUTE FUNCTION core.keep_signed_file();
