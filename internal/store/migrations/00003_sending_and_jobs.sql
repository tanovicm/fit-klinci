-- +goose Up
-- Sending notifications: retry a failed message a few times and keep the last error.
ALTER TABLE notifications ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE notifications ADD COLUMN last_error TEXT NOT NULL DEFAULT '';

-- Scheduled jobs: one row per job run, so a restart never sends the same reminder twice.
CREATE TABLE job_runs (
    job     TEXT NOT NULL,
    run_key TEXT NOT NULL,
    ran_at  TIMESTAMP NOT NULL,
    PRIMARY KEY (job, run_key)
);

-- +goose Down
DROP TABLE job_runs;
ALTER TABLE notifications DROP COLUMN last_error;
ALTER TABLE notifications DROP COLUMN attempts;
