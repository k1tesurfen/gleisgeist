# Gleisgeist – Real-Time Routing & Terminal Client

How Gleisgeist gets you home on a chaos day, seconds matter, and how it reaches you on the MacBook.
Analyses referenced as A1–A12 are in [ANALYSIS.md](ANALYSIS.md).

---

## 1. The problem, concretely

Example situation: you're at Stuttgart Hbf. The MEX 18 home is cancelled. An earlier MEX 12 is +25
and currently somewhere near Bad Cannstatt. The S1 leaves Hbf in 4 minutes. Can you take the S1 (or
an RE) to Esslingen and **catch the delayed MEX 12 there** before it reaches Nürtingen? Is it faster to
wait for the RE 6? Do you need to run?

General journey planners are bad at this because:

- They often route on stale data, or on planned times with real-time data added afterwards.
- Combining trains and the S-Bahn happens in two different apps.
- They don't do **catch-up maneuvers**: deliberately overtaking a delayed train via another path.
- They show one plan, not "plan A, and if you miss transfer X, plan B".
- They show times, not **probabilities**.

## 2. The router

### 2.1 Own small network, own real-time state

Gleisgeist doesn't need to route all of Germany. It routes **one small network** extremely well:

- **Stations:** Stuttgart Hbf (DB and Arnulf-Klett-Platz), Bad Cannstatt, Esslingen, Plochingen,
  Wendlingen, Oberboihingen, Nürtingen, plus intermediate S1 stops, Dobelstraße and the Stadtbahn stops
  in between.
- **Trips:** every regional train, S1 and Stadtbahn trip on these stations, with **live** state from our
  own normalized real-time data (not from a third-party planner).
- **Footpaths:** per station and per platform pair, with walking times, learned personally where
  possible: Hbf DB → Arnulf-Klett-Platz, cross-platform at Esslingen, etc. Implemented: transfer
  rules per station, same platform and platform groups, footpaths between stations (Klett, Hbf main
  tracks, Hbf S-Bahn), each with a normal and a running pace; personal measurements (`gg walks add`,
  Walks page) replace the estimates. Plans also list connections that only work when running.
- **Buses:** in the graph, but heavily penalized and shown only as fallback.

### 2.2 Algorithm

- **Connection Scan Algorithm (CSA):** scans the day's connections sorted by departure time. On a
  network this size, one query takes **microseconds to milliseconds**, so the router can re-run on
  *every* data change, for every relevant origin, without any caching tricks.
- **Multi-criteria (Pareto):** arrival time, number of transfers, risk, bus yes/no. Shown as a short
  list of genuinely different options, not 20 variants.
- **Uncertainty (later step):** connections carry delay *distributions* (A1), transfers carry
  success *probabilities* (A8). CSA has a well-studied variant for this (**Minimum Expected Arrival
  Time**). It produces not one route but a **decision tree**:
  *"Take the S1 at 17:12. At Esslingen, if the MEX 12 is still ≥ 3 min away, take it (78 %);
  otherwise take the RE 6 at 17:41."*
- **Catch-up maneuvers fall out naturally:** a delayed train is simply a connection with a later
  time at Esslingen, so the router finds "overtake it with the S1" automatically, plus the probability
  that it still works.

### 2.3 Verdicts

Every option gets a verdict computed from your location, the walking time and the departure
distribution:

- **RUN**: departure minus walking time < 2 min (thresholds configurable)
- **GO**: leave now at normal pace
- **FREE**: N minutes to spare, e.g. the supermarket
- **WAIT**: a better option is coming. Waiting beats leaving now (A5)
- **STAY**: home office beats commuting today (morning only)

## 3. Freshness: how fast can it be?

Honest limits first: **we can't be faster than the sources.** If DB knows about a delay but hasn't
published it yet, we don't know either. But we can avoid adding delay of our own, and we can **beat
the apps** in three ways:

1. **Short path from source to screen.** Typical apps refresh every 30–60 s or on pull. Gleisgeist
   pushes every change to the client immediately.
2. **Merged view.** No app-switching between DB and VVS: one picture, already combined.
3. **Prediction.** Our forecast (A1, A3) can anticipate a delay DB hasn't announced yet ("delay creep",
   A2).

### Modes

| Mode | Trigger | Source polling | Client updates |
|---|---|---|---|
| **Background** | Default | Normal schedule (see PLAN.md) | `/pulse` every 60 s (two-stage) |
| **Alert** | Hbf stress or corridor degraded | Corridor and Hbf stations polled faster | Notification + `/situation` |
| **Hot** | A client starts a live session (`gg home`) | **Maximum safe rate** for the stations on the live candidate routes: DB OpenBoards every 15-30 s, VVS departures every 20–30 s | **Server-sent events (SSE) stream**: every change pushed within milliseconds of our receipt |

Hot mode is **scoped**: only the few stations that matter for your current options are polled at a high
rate, which keeps us well inside rate limits and polite to VVS. Hot mode ends automatically when the
session ends or after a timeout.

End-to-end latency target: **source update → your terminal in < 5 s** of our own overhead (the
source's own publishing lag comes on top and is measured; see `/health`).

## 4. `gg` – the terminal client (MacBook first)

The MacBook is the most reliable device during the workday, so it gets the first and most complete
client: a single Go binary, `gg`, built with the Bubble Tea / Lip Gloss TUI libraries and sharing types
with the backend.

### Commands (sketch)

```
gg                      # one-line status: corridor, Hbf stress, next good train home
gg watch                # daemon (launchd): polls /pulse, raises macOS notifications
gg home                 # full-screen LIVE router to Nürtingen (SSE, hot mode)
gg work                 # same, towards Dobelstraße
gg home --from esslingen   # odyssey mode from wherever you're stranded (fuzzy station picker)
gg board hbf            # merged live departure board (DB + S-Bahn + Stadtbahn)
gg train "MEX 18 19234" # one train's full run: delays at every stop, history, prediction
gg today | gg week      # daily summary / office day planner
gg log boarded|arrived|… # one-tap logging from the terminal
gg stats …              # analytics in the terminal (sparklines, tables)
gg prompt               # ultra-short status for tmux / Starship / SketchyBar
```

### `gg home` – what the live screen shows

```
 GLEISGEIST ▸ home ▸ from Stuttgart Hbf                     17:09:42  ● LIVE  hbf-stress 6.8 ▲
 ─────────────────────────────────────────────────────────────────────────────────────────────
  RUN   S1  17:12 Gl.101 → Esslingen 17:22   ⇢ MEX 12 (+25) 17:27 → Nürtingen 17:48   78 %
  WAIT  RE 6 17:41 (+4) Gl.6 → Nürtingen 18:09                                         95 %
  FREE  MEX 18 17:52 Gl.5 (cancelled?) – 40 % chance it runs                          
  BUS   …fallback hidden (press b)
 ─────────────────────────────────────────────────────────────────────────────────────────────
  Episode: started 16:31 at Plochingen · "Reparatur am Zug" (code 36, credibility low)
  Similar episodes recovered in 40–75 min · last update 2 s ago (DB 17:09:40, VVS 17:09:38)
```

(Mock-up: the layout will be worked out with you.)

### Notifications

- `gg watch` runs as a launchd agent and uses the two-stage `/pulse` polling.
- Native macOS notifications, with an action button that opens `gg home` in the terminal.
- **Primary trigger: Hbf stress (A4)** and corridor status, filtered by your time windows and the
  direction you're likely to travel. Rate-limited and deduplicated: one notification per new
  situation, then only for significant changes.
- Later: calendar-aware ("you have a meeting at 09:00; leave by 07:40").

### Web UI and Android

- The **web UI** shows the same situation, router and analytics in a browser, with richer dashboards
  for the analysis results.
- The **Android app** comes later (separate repo) for the train, with location-based odyssey mode and
  logging.
- All clients use the same API and the same SSE stream.

## 5. What makes this hard (and how we handle it)

| Challenge | Approach |
|---|---|
| Matching the same train across DB and VVS data | Train number + line + times. Tested with replay; mismatches logged |
| Platforms and walking times per platform pair | Configured estimates, replaced by personal measurements (median of the last 5) |
| Partial cancellations, extra stops, replacement buses | Model at stop-event level, not trip level |
| Source outages or stale data | Freshness shown on screen; router degrades to planned times + historic delay, clearly marked |
| Rate limits | Tiered and scoped polling, never per-client polling of sources |
| Being wrong | Every recommendation shows its probability and basis; regret tracking (A12) |
