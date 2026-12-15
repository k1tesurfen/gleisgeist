-- +goose Up

-- A2: what did the forecast say N minutes before the actual time, and how wrong was it?
-- Only DB stop events with an actual time (REAL). Forecasts are the last observation before the horizon.
CREATE VIEW forecast_at_horizon AS
SELECT e.journey_id, e.stop, e.kind, e.station_key, j.line, j.type, j.operator, e.sched, e.rt AS actual,
       h.min AS horizon_min, f.rt AS forecast, f.time_type AS forecast_type,
       extract(epoch FROM f.rt - e.rt)::integer AS error_s,
       extract(epoch FROM e.rt - e.sched)::integer AS actual_delay_s
FROM stop_event e
JOIN journey j ON j.id = e.journey_id
CROSS JOIN (VALUES (5), (15), (30), (60)) AS h (min)
JOIN LATERAL (
    SELECT o.rt, o.time_type FROM stop_event_obs o
    WHERE o.journey_id = e.journey_id AND o.stop = e.stop AND o.kind = e.kind
      AND o.seen_at <= e.rt - make_interval(mins => h.min)
    ORDER BY o.seen_at DESC LIMIT 1) f ON true
WHERE e.time_type = 'REAL' AND NOT e.cancelled AND j.source = 'db';

-- A1: delay gained (or recovered) between consecutive observed stations of a DB journey.
CREATE VIEW segment_delay AS
SELECT d.journey_id, j.line, j.type, j.operator, j.service_date,
       d.station_key AS from_station, a.station_key AS to_station, d.sched AS dep_sched,
       extract(epoch FROM d.rt - d.sched)::integer AS dep_delay_s,
       extract(epoch FROM a.rt - a.sched)::integer AS arr_delay_s,
       extract(epoch FROM (a.rt - a.sched) - (d.rt - d.sched))::integer AS gained_s
FROM stop_event d
JOIN LATERAL (
    SELECT a.* FROM stop_event a
    WHERE a.journey_id = d.journey_id AND a.kind = 'A' AND a.sched > d.sched AND a.station_key IS NOT NULL
    ORDER BY a.sched LIMIT 1) a ON true
JOIN journey j ON j.id = d.journey_id
WHERE d.kind = 'D' AND d.station_key IS NOT NULL AND d.time_type = 'REAL' AND a.time_type = 'REAL'
  AND NOT d.cancelled AND NOT a.cancelled AND j.source = 'db';

-- A6: the cause codes a journey was given over its run and over time.
CREATE VIEW journey_causes AS
SELECT o.journey_id, j.line, j.operator, j.service_date,
       array_agg(DISTINCT c ORDER BY c) AS codes,
       count(DISTINCT c) AS distinct_codes,
       min(o.seen_at) AS first_cause_seen,
       max(o.seen_at) AS last_cause_seen
FROM stop_event_obs o
CROSS JOIN LATERAL unnest(o.cause_codes) AS c
JOIN journey j ON j.id = o.journey_id
GROUP BY o.journey_id, j.line, j.operator, j.service_date;

-- Personal: door-to-door trips from the event log. A trip starts with the first 'left' or
-- 'at_platform' event of a direction and day and ends with the next 'arrived'.
CREATE VIEW personal_trip AS
WITH starts AS (
    SELECT DISTINCT ON ((at AT TIME ZONE 'Europe/Berlin')::date, direction)
           (at AT TIME ZONE 'Europe/Berlin')::date AS day, direction, at AS started
    FROM user_event WHERE type IN ('left', 'at_platform') AND direction IS NOT NULL
    ORDER BY (at AT TIME ZONE 'Europe/Berlin')::date, direction, at)
SELECT s.day, s.direction, s.started, a.at AS arrived,
       round(extract(epoch FROM a.at - s.started) / 60.0)::integer AS minutes
FROM starts s
JOIN LATERAL (
    SELECT at FROM user_event
    WHERE type = 'arrived' AND at > s.started AND at < s.started + interval '6 hours'
    ORDER BY at LIMIT 1) a ON true;

-- +goose Down
DROP VIEW personal_trip;
DROP VIEW journey_causes;
DROP VIEW segment_delay;
DROP VIEW forecast_at_horizon;
