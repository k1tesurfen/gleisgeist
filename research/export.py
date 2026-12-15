"""Export the main tables to Parquet (research/out/) for DuckDB, Polars or pandas."""
import pathlib

from ggr.db import frame

out = pathlib.Path(__file__).parent / "out"
out.mkdir(exist_ok=True)
for table in ("station", "journey", "stop_event", "stop_event_obs", "cause_code", "disruption", "status_snapshot",
              "user_event"):
    df = frame(f"SELECT * FROM {table}")
    for col in df.columns:
        if df[col].dtype == object:
            df[col] = df[col].astype(str)
    df.to_parquet(out / f"{table}.parquet", index=False)
    print(f"{table}: {len(df)} rows")
