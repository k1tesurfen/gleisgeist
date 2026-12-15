"""A6: the dice hypothesis. Are stated delay reasons consistent and informative, or noise?

1. Consistency: share of journeys whose stated reason changes, compared with a random baseline where
   each observation's reason is drawn independently from the overall reason distribution.
2. Information: does the reason explain the final delay? (Kruskal-Wallis across reasons.)
"""
import numpy as np
from scipy import stats

from ggr.db import frame

obs = frame("""
    SELECT o.journey_id, j.operator, c AS code
    FROM stop_event_obs o CROSS JOIN LATERAL unnest(o.cause_codes) c JOIN journey j ON j.id = o.journey_id""")
if obs.empty:
    raise SystemExit("no cause codes observed yet")

per_journey = obs.groupby("journey_id")["code"].agg(["nunique", "size"])
actual = (per_journey["nunique"] > 1).mean()
p = obs["code"].value_counts(normalize=True).values
rng = np.random.default_rng(1)
sim = []
for _ in range(200):
    changed = [len(set(rng.choice(len(p), size=n, p=p))) > 1 for n in per_journey["size"]]
    sim.append(np.mean(changed))
print(f"journeys with a reason: {len(per_journey)}")
print(f"share whose reason changed: actual {actual:.3f}, random baseline {np.mean(sim):.3f} "
      f"(95% {np.percentile(sim, 2.5):.3f}-{np.percentile(sim, 97.5):.3f})")
print("-> reasons are far more consistent than dice" if actual < np.percentile(sim, 2.5)
      else "-> not distinguishable from dice (yet)")

final = frame("""
    SELECT unnest(cause_codes) AS code, (delay_s / 60.0)::float8 AS delay_min
    FROM stop_event_delay WHERE time_type = 'REAL' AND cardinality(cause_codes) > 0""")
groups = [g["delay_min"].values for _, g in final.groupby("code") if len(g) >= 5]
if len(groups) >= 2:
    h, pv = stats.kruskal(*groups)
    print(f"\nfinal delay differs by reason: Kruskal-Wallis H={h:.1f}, p={pv:.2g}")
print(final.groupby("code")["delay_min"].describe()[["count", "mean", "50%", "max"]].round(1).to_string())
