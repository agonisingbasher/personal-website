ALTER TABLE event_activity DROP CONSTRAINT event_activity_kind_check;
ALTER TABLE event_activity ADD CONSTRAINT event_activity_kind_check CHECK (kind IN ('vote.created','vote.changed','checkin.created','simulator.cleared','event.updated'));
