DROP INDEX IF EXISTS idx_devices_credential_ref;
DROP TABLE IF EXISTS school_holidays;
ALTER TABLE school_settings DROP COLUMN IF EXISTS absent_cutoff_time;
