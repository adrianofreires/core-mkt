-- EM-111: people sign by a link of their own, without an account. Nothing here loosens what 0051 keeps: a signature is still a
-- row that nobody changes, and now the database also refuses a second one, one of another file, and one without its code.

-- How an agency has its documents signed. Without a row, everything is as the defaults say, and nobody signs by a link.
CREATE TABLE core.sign_settings (
    tenant_id UUID PRIMARY KEY REFERENCES core.tenants(id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    -- Who else signs a new document, besides the client. Each document may say something else: core.paper_sides.
    agency BOOLEAN NOT NULL DEFAULT FALSE,
    witness BOOLEAN NOT NULL DEFAULT FALSE,
    phrase TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(phrase) <= 500), -- what a person accepts, or empty for the usual one
    remind_every INTEGER NOT NULL DEFAULT 3 CHECK (remind_every IN (0, 3, 7)), -- days, or never
    days INTEGER NOT NULL DEFAULT 15 CHECK (days IN (7, 15, 30)), -- for how long a link works, unless somebody says another day
    visits BOOLEAN NOT NULL DEFAULT TRUE,
    opens BOOLEAN NOT NULL DEFAULT TRUE,
    -- Where a person types a code from their e-mail: to open a document, to sign it, and to open a piece to approve.
    code_open BOOLEAN NOT NULL DEFAULT FALSE,
    code_sign BOOLEAN NOT NULL DEFAULT FALSE,
    code_piece BOOLEAN NOT NULL DEFAULT TRUE,
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Somebody chose who signs a record, so the settings above do not say it anymore.
CREATE TABLE core.paper_sides (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    record_key TEXT NOT NULL,
    record_id UUID NOT NULL,
    agency BOOLEAN NOT NULL,
    PRIMARY KEY (tenant_id, record_key, record_id)
);
ALTER TABLE core.paper_signers NO FORCE ROW LEVEL SECURITY;
INSERT INTO core.paper_sides (tenant_id, record_key, record_id, agency) SELECT tenant_id, record_key, record_id, TRUE FROM core.paper_signers GROUP BY 1, 2, 3;
ALTER TABLE core.paper_signers FORCE ROW LEVEL SECURITY;

-- A version that somebody sent. Another one takes its place, such as after the last day.
CREATE TABLE core.sign_sendings (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    signing_id UUID NOT NULL,
    author_id UUID NOT NULL, -- a membership
    ordering TEXT NOT NULL CHECK (ordering IN ('last', 'all', 'first')), -- when the agency signs
    needs_code BOOLEAN NOT NULL,
    phrase TEXT NOT NULL CHECK (phrase <> ''),
    message TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(message) <= 500),
    expires_on DATE NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CLOCK_TIMESTAMP(),
    closed_at TIMESTAMPTZ NULL, -- everyone signed, somebody refused, the text is a draft again, or another one took its place
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, signing_id) REFERENCES core.signings (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id)
);
CREATE UNIQUE INDEX idx_core_sign_sendings_open ON core.sign_sendings (tenant_id, signing_id) WHERE closed_at IS NULL;
CREATE INDEX idx_core_sign_sendings_signing ON core.sign_sendings (tenant_id, signing_id, id);

-- Who signs by a link, at one e-mail. Another e-mail is another row, and the links of the old one stop.
CREATE TABLE core.sign_recipients (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    sending_id UUID NOT NULL,
    person INTEGER NOT NULL CHECK (person >= 0), -- the place in the people of the version
    email TEXT NOT NULL CHECK (email <> ''),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CLOCK_TIMESTAMP(),
    stopped_at TIMESTAMPTZ NULL,
    -- The code of now, without the code itself.
    code_hash TEXT NULL,
    code_until TIMESTAMPTZ NULL,
    code_tries INTEGER NOT NULL DEFAULT 0,
    codes_sent INTEGER NOT NULL DEFAULT 0,
    codes_since TIMESTAMPTZ NULL,
    told_at TIMESTAMPTZ NULL, -- when the team heard that nobody opened it
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, sending_id) REFERENCES core.sign_sendings (tenant_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX idx_core_sign_recipients_person ON core.sign_recipients (tenant_id, sending_id, person) WHERE stopped_at IS NULL;

-- The links of a person: each e-mail and each copy has one. The database never has what the address says.
CREATE TABLE core.sign_tokens (
    token_hash TEXT PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    recipient_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, recipient_id) REFERENCES core.sign_recipients (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_sign_tokens_recipient ON core.sign_tokens (tenant_id, recipient_id);

-- The document with the page that says who signed it, as everyone receives it.
CREATE TABLE core.signed_copies (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    signing_id UUID NOT NULL,
    file BYTEA NOT NULL,
    sha256 TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CLOCK_TIMESTAMP(),
    UNIQUE (tenant_id, id),
    CONSTRAINT signed_copies_mark CHECK (sha256 = ENCODE(SHA256(file), 'hex')),
    FOREIGN KEY (tenant_id, signing_id) REFERENCES core.signings (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_signed_copies_signing ON core.signed_copies (tenant_id, signing_id, id);

-- The e-mails, as in core.contact_notices: when to try next, and empty when there is nothing to send.
CREATE TABLE core.sign_mails (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    recipient_id UUID NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('invite', 'reminder', 'answer', 'copy')),
    said TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(said) <= 1000), -- what the agency wrote for this person
    copy_id UUID NULL,
    asked_by UUID NULL, -- a membership, for a reminder that somebody asked for
    created_at TIMESTAMPTZ NOT NULL DEFAULT CLOCK_TIMESTAMP(),
    mail_at TIMESTAMPTZ NULL DEFAULT NOW(),
    mail_tries SMALLINT NOT NULL DEFAULT 0,
    mailed_at TIMESTAMPTZ NULL,
    mail_failed TEXT NULL CHECK (mail_failed IN ('refused', 'failed')),
    -- An image in the e-mail, whose address says nothing and opens nothing. It is only a sign that somebody saw it.
    image_hash TEXT NULL UNIQUE,
    opened_at TIMESTAMPTZ NULL,
    CHECK ((kind = 'copy') = (copy_id IS NOT NULL)),
    FOREIGN KEY (tenant_id, recipient_id) REFERENCES core.sign_recipients (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, copy_id) REFERENCES core.signed_copies (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, asked_by) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_core_sign_mails_recipient ON core.sign_mails (tenant_id, recipient_id, id);
CREATE INDEX idx_core_sign_mails_due ON core.sign_mails (tenant_id, mail_at) WHERE mail_at IS NOT NULL;

-- When a person had the page on their screen. It goes away 90 days after the end, and a signature keeps its own proof.
CREATE TABLE core.sign_visits (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    recipient_id UUID NOT NULL,
    started_at TIMESTAMPTZ NOT NULL DEFAULT CLOCK_TIMESTAMP(),
    seen_at TIMESTAMPTZ NOT NULL DEFAULT CLOCK_TIMESTAMP(),
    seconds INTEGER NOT NULL DEFAULT 0 CHECK (seconds >= 0),
    percent INTEGER NOT NULL DEFAULT 0 CHECK (percent BETWEEN 0 AND 100), -- how far down the text they are
    ip_address INET NULL,
    browser TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(browser) <= 300),
    FOREIGN KEY (tenant_id, recipient_id) REFERENCES core.sign_recipients (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_sign_visits_recipient ON core.sign_visits (tenant_id, recipient_id, id);

-- Somebody of the agency opened a document that waits for them, and may sign it.
CREATE TABLE core.sign_reads (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    signing_id UUID NOT NULL,
    membership_id UUID NOT NULL,
    read_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, signing_id, membership_id),
    FOREIGN KEY (tenant_id, signing_id) REFERENCES core.signings (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id)
);

-- Now a person does things too, and not only the team: each row says which of the two it was.
ALTER TABLE core.signing_events DROP CONSTRAINT signing_events_kind_check, DROP CONSTRAINT signing_events_check, DROP CONSTRAINT signing_events_check3;
ALTER TABLE core.signing_events ALTER COLUMN author_id DROP NOT NULL,
    ADD COLUMN recipient_id UUID NULL,
    ADD COLUMN proof JSONB NULL, -- how the system knows it, for a signature that happened here
    -- sent and moved are of the links, asked is somebody who wants another text, and answered keeps the text.
    ADD CONSTRAINT signing_events_kind_check CHECK (kind IN ('signed', 'refused', 'voided', 'waiting', 'reopened', 'sent', 'moved', 'asked', 'answered')),
    ADD CONSTRAINT signing_events_about_check CHECK ((kind IN ('signed', 'refused', 'moved', 'asked', 'answered')) = (person IS NOT NULL)),
    ADD CONSTRAINT signing_events_reason_check CHECK (kind NOT IN ('refused', 'voided', 'reopened', 'moved', 'asked', 'answered') OR why <> ''),
    ADD CONSTRAINT signing_events_who_check CHECK ((author_id IS NULL) = (recipient_id IS NOT NULL)),
    ADD CONSTRAINT signing_events_outside_check CHECK (recipient_id IS NULL OR kind IN ('signed', 'refused', 'asked')),
    ADD CONSTRAINT signing_events_proof_check CHECK (proof IS NULL AND (kind <> 'signed' OR place NOT IN ('link', 'system')) AND (recipient_id IS NULL OR kind <> 'signed')
        OR proof IS NOT NULL AND kind = 'signed' AND place = CASE WHEN recipient_id IS NULL THEN 'system' ELSE 'link' END),
    ADD FOREIGN KEY (tenant_id, recipient_id) REFERENCES core.sign_recipients (tenant_id, id);

-- The last word about a signature, whatever the program does: nobody signs twice, nor another file, nor without the code that
-- the agency asks for, nor by a link that stopped. What a person signed here is no mistake that the agency takes back.
CREATE FUNCTION core.check_signing_event() RETURNS TRIGGER
    LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS
$$
DECLARE
    link RECORD;
BEGIN
    PERFORM pg_advisory_xact_lock(hashtextextended('core.signing_events:' || NEW.signing_id::text, 0));
    IF NEW.kind = 'voided' THEN
        IF EXISTS (SELECT 1 FROM core.signing_events e WHERE e.tenant_id = NEW.tenant_id AND e.id = NEW.voids AND e.proof IS NOT NULL) THEN
            RAISE EXCEPTION 'the signature % happened here, and stays', NEW.voids USING ERRCODE = 'restrict_violation';
        END IF;
        RETURN NEW;
    END IF;
    IF NEW.kind = 'signed' AND EXISTS (
        SELECT 1 FROM core.signing_events e WHERE e.tenant_id = NEW.tenant_id AND e.signing_id = NEW.signing_id AND e.kind = 'signed' AND e.person = NEW.person
            AND NOT EXISTS (SELECT 1 FROM core.signing_events v WHERE v.tenant_id = e.tenant_id AND v.voids = e.id)) THEN
        RAISE EXCEPTION 'the person % has signed %', NEW.person, NEW.signing_id USING ERRCODE = 'restrict_violation';
    END IF;
    IF NEW.proof IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM core.signings s WHERE s.tenant_id = NEW.tenant_id AND s.id = NEW.signing_id AND s.sha256 = NEW.proof ->> 'sum') THEN
        RAISE EXCEPTION 'the signature is of another file than %', NEW.signing_id USING ERRCODE = 'restrict_violation';
    END IF;
    IF NEW.recipient_id IS NOT NULL THEN
        SELECT d.needs_code INTO link FROM core.sign_recipients r JOIN core.sign_sendings d ON d.tenant_id = r.tenant_id AND d.id = r.sending_id
        WHERE r.tenant_id = NEW.tenant_id AND r.id = NEW.recipient_id AND r.person = NEW.person AND r.stopped_at IS NULL AND d.signing_id = NEW.signing_id AND d.closed_at IS NULL;
        IF NOT FOUND THEN
            RAISE EXCEPTION 'the link % does not work anymore', NEW.recipient_id USING ERRCODE = 'restrict_violation';
        END IF;
        IF NEW.kind = 'signed' AND link.needs_code AND NEW.proof ->> 'code' IS DISTINCT FROM 'true' THEN
            RAISE EXCEPTION 'the agency asks for a code' USING ERRCODE = 'restrict_violation';
        END IF;
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER signing_events_check BEFORE INSERT ON core.signing_events FOR EACH ROW EXECUTE FUNCTION core.check_signing_event();

DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['sign_settings', 'paper_sides', 'sign_sendings', 'sign_recipients', 'sign_tokens', 'signed_copies', 'sign_mails', 'sign_visits', 'sign_reads']
    LOOP
        EXECUTE format('ALTER TABLE core.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE core.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_insert', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_update', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview())', tbl || '_block_preview_delete', tbl);
        -- As core.signings: the module says who sees a record, so the Core asks it first and then works as the system.
        EXECUTE format('CREATE POLICY %I ON core.%I FOR ALL TO erp_app
            USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')
            WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')', tbl || '_system', tbl);
        EXECUTE format('REVOKE TRUNCATE ON core.%I FROM erp_app', tbl);
    END LOOP;
END
$$;
REVOKE UPDATE, DELETE ON core.signed_copies, core.sign_tokens FROM erp_app;
REVOKE DELETE ON core.sign_sendings, core.sign_recipients, core.sign_mails, core.sign_reads, core.sign_settings FROM erp_app; -- They go with their version.
