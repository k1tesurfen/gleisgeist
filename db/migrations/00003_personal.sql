-- +goose Up

-- Personal experience log: one-tap events from gg and (later) the Android app.
-- Types: at_platform, boarded, arrived, cancelled, overcrowded, no_info, wrong_info, note, ...
CREATE TABLE user_event (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at          timestamptz NOT NULL,
    type        text        NOT NULL,
    station_key text,
    journey_id  text,
    direction   text,                 -- to_work / to_home
    note        text,
    lat         double precision,
    lon         double precision,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX user_event_at_idx ON user_event (at DESC);

-- +goose Down
DROP TABLE user_event;
