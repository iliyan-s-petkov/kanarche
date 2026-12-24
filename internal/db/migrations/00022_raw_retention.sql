-- +goose Up
SELECT alter_job(job_id, config => jsonb_set(config, '{drop_after}', '"32 days"'))
FROM timescaledb_information.jobs
WHERE proc_name = 'policy_retention' AND hypertable_name = 'reading';

-- +goose Down
-- Nothing to undo: 00003 already sets 32 days on a fresh database.
SELECT 1;
