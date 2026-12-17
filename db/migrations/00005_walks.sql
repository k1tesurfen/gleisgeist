-- +goose Up

-- One StaDa station can have several EVA numbers (Stuttgart Hbf: 8000096 for the main station,
-- 8098096 for the S-Bahn station below it). Each becomes its own station in the scope.
ALTER TABLE station DROP CONSTRAINT station_stada_key;
CREATE INDEX station_stada_idx ON station (stada);

-- Stations whose events arrive on another station's board and are not polled themselves.
ALTER TABLE station ADD COLUMN covered_by text;

-- Personal measurements of walking and transfer times (seconds), keyed by the walk ids of the
-- network configuration. They replace the configured estimates once they exist.
CREATE TABLE walk_measurement (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    walk       text        NOT NULL,
    pace       text        NOT NULL CHECK (pace IN ('normal', 'run')),
    seconds    integer     NOT NULL CHECK (seconds > 0 AND seconds < 3600),
    note       text,
    at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX walk_measurement_walk_idx ON walk_measurement (walk, pace, at DESC);

-- +goose Down
DROP TABLE walk_measurement;
ALTER TABLE station DROP COLUMN covered_by;
DROP INDEX station_stada_idx;
ALTER TABLE station ADD CONSTRAINT station_stada_key UNIQUE (stada);
