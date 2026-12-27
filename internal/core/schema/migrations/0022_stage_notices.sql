-- A notice about a stage that ended with something open (EM-68).

ALTER TABLE core.notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE core.notifications ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('assigned', 'repeat', 'status', 'due', 'done', 'morning', 'deadline', 'stage', 'reminder', 'mention', 'everyone', 'reply', 'comment', 'timer'));
