-- +goose Up

-- Daily PM10 and dust means from the CAMS forecast, one row per area, day and run.
CREATE TABLE air_forecast (
    area_slug   text NOT NULL,
    target_date date NOT NULL,
    fetched_at  timestamptz NOT NULL,
    pm10_mean   double precision NOT NULL CHECK (pm10_mean >= 0),
    dust_mean   double precision CHECK (dust_mean >= 0),
    hours       smallint NOT NULL CHECK (hours BETWEEN 1 AND 25),
    PRIMARY KEY (area_slug, target_date, fetched_at)
);

CREATE INDEX air_forecast_fetched_idx ON air_forecast (fetched_at);

-- +goose Down
DROP TABLE air_forecast;
