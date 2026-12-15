-- +goose Up
CREATE EXTENSION IF NOT EXISTS timescaledb;

-- Stations in the collection scope (config/stations.yaml), enriched from DB StaDa.
CREATE TABLE station (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    key        text        NOT NULL UNIQUE,      -- stable internal key, e.g. 'nuertingen'
    name       text        NOT NULL,
    eva        integer     UNIQUE,               -- DB EVA number (null for Stadtbahn stops)
    stada      integer     UNIQUE,               -- DB StaDa station number
    ifopt      text        UNIQUE,               -- global stop id, equals the VVS stop id
    ril100     text,                             -- DB operational code, e.g. 'TNU'
    lat        double precision,
    lon        double precision,
    tiers      text[]      NOT NULL DEFAULT '{}',
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Raw archive: every response of an external source, unmodified.
-- Bodies are content-addressed (sha256 of the uncompressed body), so identical responses are stored
-- once no matter how often they are fetched.
CREATE TABLE raw_body (
    hash       bytea       PRIMARY KEY,          -- sha256 of the uncompressed body
    encoding   text        NOT NULL,             -- 'zstd'
    size       integer     NOT NULL,             -- uncompressed size in bytes
    body       bytea       NOT NULL,
    first_seen timestamptz NOT NULL DEFAULT now()
);

-- One row per request to an external source, successful or not.
CREATE TABLE raw_fetch (
    fetched_at  timestamptz NOT NULL,            -- when the request was sent
    source      text        NOT NULL,            -- e.g. 'db-openboards', 'db-stada', 'vvs-efa'
    endpoint    text        NOT NULL,            -- e.g. 'departures'
    request     jsonb       NOT NULL,            -- request parameters (never credentials)
    http_status integer,                         -- null when no response was received
    duration_ms integer     NOT NULL,
    error       text,
    body_hash   bytea       REFERENCES raw_body (hash)
);
SELECT create_hypertable('raw_fetch', by_range('fetched_at', INTERVAL '1 day'));
CREATE INDEX raw_fetch_source_endpoint_idx ON raw_fetch (source, endpoint, fetched_at DESC);

-- +goose Down
DROP TABLE raw_fetch;
DROP TABLE raw_body;
DROP TABLE station;
