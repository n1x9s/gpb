ALTER TABLE runs ADD COLUMN IF NOT EXISTS publish_retry boolean NOT NULL DEFAULT false;
