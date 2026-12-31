-- ADR-01 / EM-113: the documents that a client signs, in the portal, and what the two sides say about one.

ALTER TABLE core.portal_accesses DROP CONSTRAINT portal_accesses_areas_check,
    ADD CONSTRAINT portal_accesses_areas_check CHECK (areas <@ '{brand,projects,approvals,accesses,contracts}'::TEXT[]);
INSERT INTO core.portal_policy_definitions (policy_key, module_id, default_enabled, description_key)
VALUES ('core.portal.contracts', 'core', FALSE, 'core.portal_settings.area_contracts_about');

-- Whoever signs by a link writes too, without an account. The name is the one in the version that they were sent.
ALTER TABLE core.client_messages
    ADD COLUMN recipient_id UUID NULL,
    -- 'asks' is the message with which somebody stopped the signing, and 'keeps' the answer that went on with the same text.
    -- Both are part of what happened to the document, so nobody erases them.
    ADD COLUMN mark TEXT NULL,
    ADD CONSTRAINT client_messages_recipient_check CHECK (recipient_id IS NULL OR from_client),
    ADD CONSTRAINT client_messages_mark_check CHECK (mark IS NULL OR mark IN ('asks', 'keeps') AND erased_at IS NULL AND from_client = (mark = 'asks')),
    ADD FOREIGN KEY (tenant_id, recipient_id) REFERENCES core.sign_recipients (tenant_id, id) ON DELETE SET NULL (recipient_id);
CREATE INDEX idx_core_client_messages_recipient ON core.client_messages (tenant_id, recipient_id) WHERE recipient_id IS NOT NULL;

-- An e-mail that says only that the agency wrote.
ALTER TABLE core.sign_mails DROP CONSTRAINT sign_mails_kind_check,
    ADD CONSTRAINT sign_mails_kind_check CHECK (kind IN ('invite', 'reminder', 'answer', 'talk', 'copy'));

-- What a contact hears of about a document: that it is there or waits for them, that its value changed, and that it ends.
ALTER TABLE core.contact_notices DROP CONSTRAINT contact_notices_kind_check, DROP CONSTRAINT contact_notices_event_check,
    ADD CONSTRAINT contact_notices_kind_check CHECK (kind IN ('pieces', 'reminder', 'talk', 'news', 'access', 'document', 'amount', 'ending')),
    ADD CONSTRAINT contact_notices_event_check CHECK (event IN ('sent', 'waits', 'replied', 'shown', 'done', 'files', 'asked', 'signs', 'amount', 'ending'));
ALTER TABLE core.contact_mails DROP CONSTRAINT contact_mails_kind_check,
    ADD CONSTRAINT contact_mails_kind_check CHECK (kind IN ('pieces', 'reminder', 'talk', 'news', 'access', 'announcement', 'document', 'amount', 'ending'));
ALTER TABLE core.push_choices DROP CONSTRAINT push_choices_kinds_check,
    ADD CONSTRAINT push_choices_kinds_check
        CHECK (kinds <@ '{assigned,mention,reply,client,morning,announcement,reminder,pieces,talk,access,news,document,amount,ending}'::TEXT[]);

-- The notice that a document ends starts off: it could remind a client to leave before anybody of the agency talks to them.
ALTER TABLE core.tenants DROP CONSTRAINT tenants_mails_off_check,
    ADD CONSTRAINT tenants_mails_off_check
        CHECK (mails_off <@ '{assigned,mention,morning,announcement,reminder,reminder_from,client_pieces,client_reminder,client_news,client_access,client_announcement,client_document,client_amount,client_ending}'::TEXT[]),
    ALTER COLUMN mails_off SET DEFAULT '{client_ending}';
ALTER TABLE core.tenants NO FORCE ROW LEVEL SECURITY;
UPDATE core.tenants SET mails_off = ARRAY_APPEND(mails_off, 'client_ending');
ALTER TABLE core.tenants FORCE ROW LEVEL SECURITY;
