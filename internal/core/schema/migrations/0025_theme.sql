-- EM-75: each person chooses the light theme, the dark one, or that of the device, for every agency where they
-- use the same e-mail. Modules do not read it (EM-74).
ALTER TABLE core.users
    ADD COLUMN preferred_theme TEXT NOT NULL DEFAULT 'light' CHECK (preferred_theme IN ('light', 'dark', 'system'));
