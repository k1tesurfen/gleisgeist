"""A4: does Hbf stress lead corridor trouble, and by how many minutes?

Cross-correlation between the Hbf stress index and the corridor median delay at lags of -60..+60
minutes (positive lag: Hbf stress comes first).
"""
import numpy as np
import pandas as pd

from ggr.db import frame

df = frame("""
    SELECT at, scope, score, (details->>'median_delay_min')::float AS median_delay
    FROM status_snapshot WHERE scope IN ('hbf', 'corridor-to-work', 'corridor-to-home')""")
if df.empty:
    raise SystemExit("no status snapshots yet")
hbf = df[df.scope == "hbf"].set_index("at")["score"].resample("1min").mean()
for scope in ("corridor-to-work", "corridor-to-home"):
    cor = df[df.scope == scope].set_index("at")["median_delay"].resample("1min").mean()
    joined = pd.concat([hbf, cor], axis=1, keys=["hbf", "corridor"]).dropna()
    if len(joined) < 120:
        print(f"{scope}: only {len(joined)} minutes of data, need more")
        continue
    lags = range(-60, 61, 5)
    cc = [(lag, joined["hbf"].corr(joined["corridor"].shift(-lag))) for lag in lags]
    best = max(cc, key=lambda x: (x[1] if not np.isnan(x[1]) else -1))
    print(f"{scope}: best lag {best[0]} min, correlation {best[1]:.2f}")
    print("  " + "  ".join(f"{lag:+d}:{c:.2f}" for lag, c in cc if not np.isnan(c)))
