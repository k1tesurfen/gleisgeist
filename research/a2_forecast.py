"""A2: how good are the forecasts, by horizon, operator and transport type?

error = forecast - actual. Negative means the forecast was too optimistic (the train came later).
"""
from ggr.db import frame

df = frame("SELECT * FROM forecast_at_horizon")
if df.empty:
    raise SystemExit("no forecasts with actual times yet")
df["error_min"] = df["error_s"] / 60
g = df.groupby(["type", "operator", "horizon_min"])["error_min"]
summary = g.agg(events="count", mean_abs=lambda s: s.abs().mean(), bias="mean",
                p10=lambda s: s.quantile(0.1), p90=lambda s: s.quantile(0.9),
                within_2=lambda s: (s.abs() <= 2).mean()).round(2)
print(summary[summary["events"] >= 5].to_string())

# Delay creep: how often is the forecast raised in steps before the actual time?
creep = frame("""
    SELECT journey_id, stop, kind, count(*) FILTER (WHERE time_type = 'PREVIEW') AS forecast_changes
    FROM stop_event_obs GROUP BY 1, 2, 3""")
print("\nforecast changes per stop event (distribution):")
print(creep["forecast_changes"].describe().round(2).to_string())
