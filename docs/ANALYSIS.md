# Gleisgeist – Data Mining & Analysis Program

The collector is not a hoover that we point at everything and look at later. It is the instrument for
a set of **concrete questions**, decided up front. Those questions dictate *what* we collect, *where*
and at *what time resolution*. Broad raw capture stays, because cheap storage lets us answer
questions we haven't thought of yet. But the core collection is designed around the analyses below.

See [CONCEPT.md](CONCEPT.md) for the why and [REALTIME.md](REALTIME.md) for how the results feed live
decisions.

---

## 0. The central insight: trains carry their history

MEX 12, MEX 18 and RE 6 are **through-running lines**. The train you board in Nürtingen in the morning,
or at Hbf in the evening, has often been on the road for an hour. It brings the delay it picked up on
the way, and by the time it reaches you that delay is mostly locked in.

That has three consequences:

1. **We observe whole runs, not stations.** For every relevant train we record its delay at *every*
   stop from its origin to its terminus. Watching only Nürtingen and Hbf would throw away most of the
   signal.
2. **The future of a train is predictable from its past.** A train that is +8 at Tübingen and losing
   time between Reutlingen and Metzingen will not magically be +3 in Nürtingen. Where along the line
   delay is *built up* and where it is *recovered* is learnable per segment.
3. **Trains and vehicles are chained.** The train you take home at 17:07 is very often the *same
   vehicle* that arrived at Stuttgart on an inbound run shortly before, or turned around at a terminus.
   If we infer these vehicle cycles from the data, we can see the evening train's delay **hours ahead**.

DB's own forecasts mostly carry the current delay forward unchanged. Doing better is a measurable goal:
**beat the Bahn's forecast.**

## 1. What the questions require us to collect

| Requirement | Why | Collection consequence |
|---|---|---|
| Full train runs | Delay propagation, segment models | Poll **all stations along MEX 12, MEX 18 and RE 6**, origin to terminus (≈ 30–40 stations), not just the corridor |
| Shared infrastructure | Regional trains share tracks with long-distance and freight between Plochingen and Stuttgart. A late ICE delays a MEX | Collect **Fernverkehr** on shared segments too, even though you can't ride it |
| Hbf as an early-warning sensor | "Lots of delays around Hbf" precedes corridor chaos | Collect **all departures at Stuttgart Hbf**: regional, S-Bahn, Fernverkehr, Stadtbahn |
| Alternative paths | S1 to Esslingen or Plochingen to catch a delayed train | Collect **S-Bahn S1** (Hbf ↔ Plochingen) and Bad Cannstatt, Esslingen, Plochingen in full |
| *When* information appeared | Honesty analysis, forecast lead time | **High time resolution**: every change gets a timestamp (`observation` table), with ticks of ≤ 1 min in the windows and ≤ 30 s in hot mode |
| Stadtbahn last mile | Transfer at Hbf, Dobelstraße arrivals | Departures and arrivals at Hbf (Arnulf-Klett-Platz) and Dobelstraße |
| Context | Seasons, weather, events | Weather (hourly), holidays, school holidays, strikes, event calendar, construction notices |
| Ground truth | "Actual" times are just last forecasts | Personal logs: boarded, arrived, walking times |

Budget check: DB OpenBoards (free plan, 10 req/s) is far more than enough for polling about 40
stations every 1-3 min and hot stations every 15-30 s. Polling is **tiered by
importance** (corridor > Hbf > full-run stations > context) and adapts to the situation.

## 2. Analyses

Each analysis has a question, a method and a **product**: what it changes in daily use.

### A1. Delay trajectories and segment model
- **Question:** Where along each line is delay built up, and where is it absorbed? What is the delay
  distribution at Nürtingen/Hbf given the delay observed upstream?
- **Method:** Per train run, a delay time series over stops. Per segment (stop i → i+1): distribution of
  delay *gained*, by line, time of day, load and season. Conditional quantile models
  (quantile regression → gradient boosting with quantile loss).
- **Product:** Our own arrival forecast as a *distribution* (P10/P50/P90), not a single number.

### A2. Beat-the-Bahn forecast evaluation
- **Question:** How wrong is DB's forecast, depending on how far ahead it was made? Is ours better?
- **Method:** For each stop event, store every forecast with its timestamp. Error by forecast horizon
  (60, 30, 15, 5 min before). Same for our forecasts. Typical pattern to detect: **delay creep**, the
  forecast raised in small steps (+5, +10, +15…).
- **Product:** A scoreboard. Our forecast is used live only where it beats DB's.

### A3. Vehicle cycles (Umläufe)
- **Question:** Which inbound run becomes which outbound run? How much delay survives the turnaround?
- **Method:** Infer pairings from repeating patterns: arrival at a terminus or Hbf followed by a departure
  of the same line family within the turnaround window, plus a strong correlation between the arriving
  delay and the departing delay. Validate across weeks. Use explicit train links where the source
  provides them.
- **Product:** Evening-train risk visible in the early afternoon. *"Your 17:07 is the vehicle currently
  +22 near Heilbronn. Expect +15 or worse."*

### A4. Hbf stress index – the early-warning sensor
- **Question:** Does network-wide stress around Stuttgart Hbf lead corridor disruptions? By how much?
- **Method:** Per minute, a composite of the share of delayed or cancelled departures at Hbf weighted by
  severity, platform changes and disruption messages, across all modes. Lead/lag analysis against
  corridor delay (cross-correlation, Granger-style tests). Tune notification thresholds on history.
- **Product:** The **primary MacBook notification**: "Hbf is under stress (index 7.4, normally < 2),
  8 of 14 regional departures late, 2 cancelled."

### A5. Disruption episodes and recovery
- **Question:** When chaos starts, how long does it last? What does recovery look like?
- **Method:** Episode detection: change-point detection on corridor delay and cancellation series,
  plus clustering in space and time. Characterize each episode (onset, peak, duration, trigger, stated
  reasons). **Survival analysis** (Kaplan–Meier, then Cox models) for "time until normal" given
  features at onset.
- **Product:** The answer to *"wait or leave now?"*: *"Episodes like this one usually recover in
  45–70 min. Waiting until 18:10 beats leaving now by about 20 min (median)."*

### A6. Reason codes – the dice hypothesis
- **Question:** Do stated reasons carry information, or are they noise?
- **Method:**
  - **Consistency:** how often a train's reason changes along its run, compared with a random baseline.
  - **Transition matrices** between codes.
  - **Information gain:** does knowing the code improve prediction of the final delay or episode
    duration beyond the delay itself?
  - Breakdown by operator (Arverio vs. DB Regio).
- **Product:** A credibility score per code and operator, and a verdict on the dice hypothesis,
  backed by data. Codes that carry information become features in A1/A5. Codes that don't are
  ignored.

### A7. Cancellation honesty
- **Question:** How early before departure are cancellations visible? Are partial cancellations
  (train ends early, skips stops) announced late?
- **Method:** Lead-time distribution from first appearance of the cancellation flag to the planned
  departure. Ghost trains: shown as running, then vanishing.
- **Product:** A risk discount for trains on a known-flaky pattern.

### A8. Transfer reliability (Hbf and Esslingen/Plochingen)
- **Question:** For each pair of train arrival and Stadtbahn departure (or S1 and MEX at Esslingen),
  what is the probability of making it?
- **Method:** Arrival distribution (A1) combined with walking time (personal, per platform; learned
  from logs) and departure distribution.
- **Product:** Transfer probabilities in the router ([REALTIME.md](REALTIME.md)).

### A9. Personal travel-time model
- **Question:** For "leave at time t on day d", what is the door-to-door arrival distribution?
- **Method:** Historical simulation. Replay archived real-time data for every past day and departure
  minute through the router (A8) to get empirical door-to-door distributions. Calibrate with personal
  logs (Bayesian updating, since the personal data is small).
- **Product:**
  - Best default departure times.
  - "Latest departure for 95 % arrival by 09:00".
  - Weekday and season tables.

### A10. Office day planner
- **Question:** Which weekdays (and weeks) should be office days?
- **Method:** Expected lost time and variance by weekday × season × known context (construction,
  holidays, weather forecast, events) from A9 and A5.
- **Product:** A weekly forecast: *"Next week: Tuesday and Thursday look best; Friday has construction
  between Plochingen and Esslingen."*

### A11. Seasonal and context effects
- **Question:** How much do autumn leaves, heat, frost, storms, the Wasen, Christmas markets, holidays
  and strikes matter?
- **Method:** Context features in the A1/A5/A9 models, with effect sizes reported.
- **Product:** A risk calendar and a better office day planner.

### A12. Regret and advisor evaluation
- **Question:** Is Gleisgeist itself any good?
- **Method:** For every logged commute, compare three things: what you did, what Gleisgeist advised,
  and the **hindsight-optimal** choice (computable from the archive). Track regret in minutes over
  time.
- **Product:** An honest score for the advisor. Bad advice becomes a test case.

## 3. Methods toolbox

- **Real-time path (Go):** streaming features, rule-based status, router, simple models exported to Go
  (quantile tables, gradient-boosted trees via a portable format).
- **Research path (Python, offline):** DuckDB/Polars over Parquet exports of the archive, Jupyter,
  LightGBM (quantile), lifelines (survival analysis), ruptures (change points), statsmodels.
  Findings are turned into production features in Go, or served by a small Python model service if
  that's simpler.
- **Replay engine:** re-run any past day minute by minute through status, forecast and router. This
  is the most important research tool: every idea can be back-tested against real history before it
  reaches a notification.

## 4. Timeline expectations

| After | Usable |
|---|---|
| 1–2 weeks | Hbf stress index (rule-based), forecast-error basics, segment statistics on normal days |
| 1–2 months | Vehicle cycles, first episode statistics, transfer probabilities, reason-code consistency |
| 3–6 months | Survival models, departure-time optimization, office day planner |
| 12 months | Seasonal effects (autumn leaves only come once a year) |

This is why the collector must start early and collect broadly from day one: whole runs, all of Hbf,
S1 and Fernverkehr on shared track. Missing data can't be recollected later.
