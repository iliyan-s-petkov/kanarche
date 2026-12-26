-- +goose Up

-- One row per browser. No IP address and no user agent.
CREATE TABLE alert_subscription (
    endpoint   text PRIMARY KEY,
    p256dh     bytea NOT NULL,
    auth       bytea NOT NULL,
    sensor_id  bigint NOT NULL REFERENCES sensor ON DELETE CASCADE,
    lang       text NOT NULL,
    limits     jsonb NOT NULL,
    quiet_from smallint,
    quiet_to   smallint,
    state      jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX alert_subscription_sensor_idx ON alert_subscription (sensor_id);

-- +goose Down
DROP TABLE alert_subscription;
