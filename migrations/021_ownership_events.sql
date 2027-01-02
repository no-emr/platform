-- Events for removals and ownership changes (document.removed, share.revoked
-- when a removed document ends a share). Document removal runs as
-- noemr_eraser, so that role writes its events to the outbox, in the same
-- transaction as the removal.
GRANT INSERT ON event_outbox TO noemr_eraser;
