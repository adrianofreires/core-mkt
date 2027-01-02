-- EM-156: the settings say how each connection is, and one that nobody could check for hours is not shown as if it worked.

-- When the service last answered whether the key works. checked_at is when somebody last asked, also without an answer.
ALTER TABLE core.gateways ADD COLUMN answered_at TIMESTAMPTZ NOT NULL DEFAULT NOW();
