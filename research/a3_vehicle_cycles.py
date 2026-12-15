"""A3: infer vehicle cycles (Umlaeufe): which arriving run becomes which departing run at a terminus?

Candidate pairs: a journey ending at station T, and a journey of the same line family starting at T
5-45 minutes later. A pairing of train numbers that repeats across days and whose delays correlate is
very likely the same vehicle. The result lets the evening train's delay be predicted hours ahead.
"""
import pandas as pd

from ggr.db import frame

pairs = frame("""
    SELECT a.journey_id AS in_journey, ja.line AS in_line, ja.number AS in_number,
           d.journey_id AS out_journey, jd.line AS out_line, jd.number AS out_number,
           a.station_key AS station, ja.service_date AS day,
           extract(epoch FROM d.sched - a.sched) / 60 AS turnaround_min,
           extract(epoch FROM a.rt - a.sched) / 60 AS in_delay_min,
           extract(epoch FROM d.rt - d.sched) / 60 AS out_delay_min
    FROM stop_event a
    JOIN journey ja ON ja.id = a.journey_id
    JOIN stop_event d ON d.station_key = a.station_key AND d.kind = 'D'
                     AND d.sched BETWEEN a.sched + interval '5 minutes' AND a.sched + interval '45 minutes'
    JOIN journey jd ON jd.id = d.journey_id
    WHERE a.kind = 'A' AND a.time_type = 'REAL' AND d.time_type = 'REAL'
      AND ja.source = 'db' AND jd.source = 'db'
      AND ja.destination = (SELECT eva::text FROM station WHERE key = a.station_key)
      AND jd.origin = ja.destination
      AND left(ja.line, 3) = left(jd.line, 3)""")
if pairs.empty:
    raise SystemExit("no turnarounds observed yet (needs a few days of data)")

agg = (pairs.groupby(["station", "in_line", "in_number", "out_line", "out_number"])
       .agg(days=("day", "nunique"), turnaround=("turnaround_min", "median"),
            corr=("in_delay_min", lambda s: s.corr(pairs.loc[s.index, "out_delay_min"])),
            in_delay=("in_delay_min", "mean"), out_delay=("out_delay_min", "mean"))
       .reset_index())
# For each arriving train number keep the most frequent successor.
best = agg.sort_values("days", ascending=False).drop_duplicates(["station", "in_number"])
pd.set_option("display.width", 160)
print(best.sort_values(["station", "in_line", "in_number"]).round(2).to_string(index=False))
