-- Whether a member of the agency copied a link, instead of it going only to the e-mail of the person (EM-114). The proof of a
-- signature by such a link says so. Nobody knows it about the links from before.
ALTER TABLE core.sign_tokens ADD COLUMN copied BOOLEAN NOT NULL DEFAULT FALSE;
