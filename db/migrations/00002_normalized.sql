-- +goose Up

-- One run of a train, S-Bahn or Stadtbahn on one service day.
--   DB:  id = 'db:'  || OpenBoards journeyId (contains the service date)
--   VVS: id = 'vvs:' || service date || ':' || AVMSTripID (or a line/trip code fallback)
CREATE TABLE journey (
    id           text PRIMARY KEY,
    source       text        NOT NULL,           -- 'db' or 'vvs'
    service_date date        NOT NULL,
    type         text,                           -- e.g. REGIONAL_TRAIN, CITY_TRAIN, HIGH_SPEED_TRAIN, STADTBAHN, BUS
    category     text,                           -- e.g. ARV, DB, S, ICE
    line         text,                           -- e.g. MEX18, RE6, S1, U6
    number       text,                           -- train number or trip code
    operator     text,                           -- e.g. 'Arverio Baden-Württemberg', 'SSB'
    origin       text,                           -- stop id of the first stop (EVA or IFOPT/VVS id)
    destination  text,                           -- stop id of the last stop
    travels_with text[]      NOT NULL DEFAULT '{}', -- journeys coupled to this one (DB travelsWith)
    first_seen   timestamptz NOT NULL,
    last_seen    timestamptz NOT NULL
);
CREATE INDEX journey_date_line_idx ON journey (service_date, line);

-- Current state of one arrival ('A') or departure ('D') of a journey at a stop.
-- stop is the source's stop id: EVA number for DB, IFOPT/global id for VVS.
-- station_key links to station.key when the stop is in the collection scope.
CREATE TABLE stop_event (
    journey_id     text        NOT NULL REFERENCES journey (id),
    stop           text        NOT NULL,
    kind           char(1)     NOT NULL CHECK (kind IN ('A', 'D')),
    station_key    text,
    sched          timestamptz NOT NULL,          -- planned time
    rt             timestamptz NOT NULL,          -- latest known time (forecast, or sched without real-time data)
    time_type      text        NOT NULL,          -- DB: SCHEDULE / PREVIEW / ...; VVS: SCHEDULE / ESTIMATED
    platform_sched text,
    platform_rt    text,
    cancelled      boolean     NOT NULL DEFAULT false,
    cause_codes    integer[]   NOT NULL DEFAULT '{}', -- DB RIS cause codes (delay reasons)
    disruptions    text[]      NOT NULL DEFAULT '{}', -- disruption ids
    extra          jsonb,                          -- source fields not modelled (yet), e.g. cancellation flags
    first_seen     timestamptz NOT NULL,
    last_seen      timestamptz NOT NULL,
    changed_at     timestamptz NOT NULL,
    PRIMARY KEY (journey_id, stop, kind)
);
CREATE INDEX stop_event_station_sched_idx ON stop_event (station_key, sched);
CREATE INDEX stop_event_stop_sched_idx ON stop_event (stop, sched);

-- Every observed change of a stop event: the history that answers "when did they first admit it?".
CREATE TABLE stop_event_obs (
    seen_at     timestamptz NOT NULL,
    journey_id  text        NOT NULL,
    stop        text        NOT NULL,
    kind        char(1)     NOT NULL,
    rt          timestamptz NOT NULL,
    time_type   text        NOT NULL,
    platform_rt text,
    cancelled   boolean     NOT NULL,
    cause_codes integer[]   NOT NULL,
    disruptions text[]      NOT NULL
);
SELECT create_hypertable('stop_event_obs', by_range('seen_at', INTERVAL '7 days'));
CREATE INDEX stop_event_obs_key_idx ON stop_event_obs (journey_id, stop, kind, seen_at DESC);

-- DB RIS cause codes as they appear in OpenBoards responses.
CREATE TABLE cause_code (
    code       integer PRIMARY KEY,
    text       text        NOT NULL,
    first_seen timestamptz NOT NULL,
    last_seen  timestamptz NOT NULL
);

-- Disruption messages from DB (OpenBoards) and VVS (departure monitor infos, ADDINFO feed).
CREATE TABLE disruption (
    id          text PRIMARY KEY,                 -- 'db:<disruptionID>' or 'vvs:<ems id>'
    source      text        NOT NULL,
    cause       text,                             -- DB cause / VVS AlertCause
    effect      text,
    priority    text,
    title       text,
    text        text,
    lines       text[]      NOT NULL DEFAULT '{}',
    provider    text,
    valid_from  timestamptz,
    valid_to    timestamptz,
    first_seen  timestamptz NOT NULL,
    last_seen   timestamptz NOT NULL
);
CREATE INDEX disruption_last_seen_idx ON disruption (last_seen DESC);

-- Delay in seconds where real-time data exists, plus journey attributes. The base for analyses.
CREATE VIEW stop_event_delay AS
SELECT e.*, j.source, j.service_date, j.type, j.category, j.line, j.number, j.operator,
       j.origin, j.destination,
       CASE WHEN e.time_type = 'SCHEDULE' THEN NULL
            ELSE extract(epoch FROM e.rt - e.sched)::integer END AS delay_s
FROM stop_event e JOIN journey j ON j.id = e.journey_id;

-- Computed status snapshots (Hbf stress, corridor and Stadtbahn levels), one per scope and minute.
CREATE TABLE status_snapshot (
    at      timestamptz NOT NULL,
    scope   text        NOT NULL,                 -- 'hbf', 'corridor-to-work', 'corridor-to-home', 'stadtbahn'
    level   text        NOT NULL,                 -- 'ok', 'degraded', 'broken', 'unknown'
    score   double precision,                     -- e.g. Hbf stress index 0-10
    details jsonb       NOT NULL DEFAULT '{}'
);
SELECT create_hypertable('status_snapshot', by_range('at', INTERVAL '30 days'));
CREATE INDEX status_snapshot_scope_idx ON status_snapshot (scope, at DESC);

-- +goose Down
DROP TABLE status_snapshot;
DROP VIEW stop_event_delay;
DROP TABLE disruption;
DROP TABLE cause_code;
DROP TABLE stop_event_obs;
DROP TABLE stop_event;
DROP TABLE journey;
