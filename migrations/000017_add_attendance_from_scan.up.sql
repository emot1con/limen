ALTER TABLE school_settings
  ADD COLUMN absent_cutoff_time time NOT NULL DEFAULT '15:00';

CREATE TABLE school_holidays (
  holiday_date date PRIMARY KEY,
  name         text NOT NULL,
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_devices_credential_ref ON devices (credential_ref) WHERE deleted_at IS NULL;
