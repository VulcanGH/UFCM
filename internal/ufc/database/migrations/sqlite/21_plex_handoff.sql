ALTER TABLE ufc_processing_files ADD COLUMN plex_state TEXT NOT NULL DEFAULT '';
ALTER TABLE ufc_processing_files ADD COLUMN plex_due TEXT NOT NULL DEFAULT '';
ALTER TABLE ufc_processing_files ADD COLUMN plex_target TEXT NOT NULL DEFAULT '';
ALTER TABLE ufc_processing_files ADD COLUMN plex_checks INTEGER NOT NULL DEFAULT 0;
CREATE INDEX ufc_processing_files_plex_due ON ufc_processing_files(plex_due) WHERE plex_due<>'';
