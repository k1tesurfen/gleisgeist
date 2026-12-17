# Gleisgeist – Technical Plan

How Gleisgeist gets built. For the *what* and *why*, see [CONCEPT.md](CONCEPT.md). The analysis program is in
[ANALYSIS.md](ANALYSIS.md), live routing and the terminal client in [REALTIME.md](REALTIME.md).
Everything here is a proposal until we start coding. Change freely.

---

## 1. System overview

```
                 ┌──────────────────────── home lab (Docker Compose) ─────────────────────────┐
                 │                                                                            │
 DB OpenBoards ──┤  ┌────────────┐   ┌──────────────┐   ┌─────────────┐   ┌───────────────┐   │
 VVS EFA       ──┼─►│ Collectors │──►│ Raw archive  │──►│ Normalizer  │──►│ Postgres +    │   │
 VVS disruptions─┤  │ (scheduled)│   │ (append-only)│   │ / Matcher   │   │ TimescaleDB   │   │
 (later: VVS     │  └────────────┘   └──────────────┘   └─────────────┘   └──────┬────────┘   │
  GTFS-RT/TRIAS, │                                                             │            │
  weather, …)    │       ┌──────────────────┐   ┌────────────────────┐         │            │
                 │       │ Analyzer         │◄──┤ Learning jobs      │◄────────┤            │
                 │       │ corridor status, │   │ stats, patterns,   │         │            │
                 │       │ advice, odyssey  │   │ predictions        │         │            │
                 │       └────────┬─────────┘   └────────────────────┘         │            │
                 │                ▼                                            │            │
                 │       ┌──────────────────┐                                  │            │
                 │       │ HTTP API + Web UI│◄─────────────────────────────────┘            │
                 │       └────────┬─────────┘                                               │
                 └────────────────┼───────────────────────────────────────────────────────────┘
                                  │  tailnet only (Tailscale)
                 ┌────────────────┼──────────────────┐
                 ▼                ▼                  ▼
          MacBook: `gg`       Smartphone        Android app
          terminal client +   (web UI / PWA)    (separate repo, later)
          notifier, web UI
```

**Ground rules**

- **Only the backend talks to external sources**, at its own controlled rate. Clients only read
  Gleisgeist's API, so polling frequency on the client side never affects DB or VVS.
- **Raw first.** Every external response is archived unmodified before anything is parsed. Parsers can
  be fixed and re-run over the whole history later.
- **Tailnet only.** The service binds to the Tailscale interface. Access control is the tailnet;
  HTTPS via `tailscale serve`.
- **Sources behind interfaces.** Each source is an adapter so it can be replaced (e.g. VVS EFA → the
  official VVS GTFS-RT feed) without touching the analysis.

## 2. Data sources

| Purpose | Source | Status | Notes |
|---|---|---|---|
| Regional trains (primary) | **DB OpenBoards** (DB API Marketplace, DB InfraGO): `POST …/open-boards/v1/departures` and `/arrivals` | **Subscribed (free), tested** | JSON. Successor to the retired Timetables/IRIS API. Planned and real-time times and platforms, cancellations, `journeyId`, origin/destination/via, operator (Arverio and DB Regio), messages incl. **`risCauseCodes`** (numeric reason codes, e.g. 36 = "Technische Störung am Zug") and disruptions. Free plan: **10 req/s**. Terms: DB InfraGO open data (same as bahnhof.de boards), attribution to Deutsche Bahn AG |
| Reason-code mapping | Codes and texts come with each OpenBoards response | Built in | Build our own code table from what we observe. derf's IRIS code list as a historical cross-reference |
| Stadtbahn + cross-check for trains | **VVS EFA** (`www3.vvs.de/...XML_DM_REQUEST`, `XML_TRIP_REQUEST2`, `rapidJSON`) | Works now, no key | Undocumented, no published terms → grey area. Poll politely, honest User-Agent. Same endpoints vvspy and govvs use |
| Stadtbahn (official, target) | **VVS GTFS-RT / TRIAS** | **Request access: opendata@vvs.de** | Replaces EFA once granted |
| Disruptions | **VVS `XML_ADDINFO_REQUEST`** | Works now, no key | Tagged with affected lines. Includes SSB and DB messages |
| Disruptions (rail) | OpenBoards `messages.disruptions` | Built in | Disruption ids, cause, effect, texts |
| Station infrastructure | **OpenStation** (DB InfraGO, NeTEx/SIRI): platforms, accessibility, station layout | Subscribed; DB recommends **Mobilithek** for permanent use | Static data: import on a schedule (e.g. weekly), never polled live. Later: walking-time defaults and platform layout at Hbf (Stuttgart 21 changes). Read their GitHub docs before use |
| Static timetable | DELFI / VVS GTFS (opendata-oepnv.de) | Open data, CC BY 4.0 | Stop IDs, lines, planned trips, for reference and matching |
| Optional realtime | gtfs.de free GTFS-RT | Open, CC BY-SA 4.0, no guarantees | Possible cross-check |
| Later: weather | DWD via Bright Sky, or Open-Meteo | Open | Learning tier 2 |
| Later: holidays | BW public and school holidays | Open | Learning tier 2 |

**Known IDs**

- VVS: Nürtingen Bf `de:08116:2931`, Hbf (Arnulf-Klett-Platz) `de:08111:6112`, Dobelstraße `de:08111:159`
- DB EVA numbers: to be looked up in phase 0 for every station in the collection scope below

**Collection scope** (driven by [ANALYSIS.md §1](ANALYSIS.md#1-what-the-questions-require-us-to-collect))

| Tier | Stations | Content |
|---|---|---|
| 1 – Corridor | Nürtingen, Oberboihingen, Wendlingen, Plochingen, Esslingen, Bad Cannstatt, Stuttgart Hbf | All regional trains + S1 |
| 1 – Hbf | Stuttgart Hbf (DB), Hauptbahnhof (Arnulf-Klett-Platz) | **Everything**: regional, S-Bahn, Fernverkehr, Stadtbahn (Hbf stress index) |
| 1 – Last mile | Dobelstraße | Stadtbahn |
| 2 – Full runs | Every stop of MEX 12, MEX 18 and RE 6 from origin to terminus | Those lines (≈ 30–40 stations) |
| 2 – Shared track | Plochingen–Stuttgart | Fernverkehr too |
| 3 – Context | Weather, holidays, events, construction notices | Hourly/daily |

**References worth studying:** piebro/deutsche-bahn-data (an open archive of DB delay data),
bahnvorhersage (delay prediction trained on IRIS history), derf's dbf (IRIS client), rlvelte/dotbahn
(.NET client using OpenBoards, StaDa and FaSta).

**OpenBoards request limits (probed 2026-12-15):** one request returns a fixed 30-minute window from
`timeWindow.timeStart`. `maxEntriesPerTransportType` is capped somewhere between 50 and 99; `maxViaStops`
accepts at least 99 (full via lists). A board covers all transport types at the station: S-Bahn, regional
and Fernverkehr.

**Station data:** StaDa (Free4All, tested) gives EVA, StaDa and IFOPT ids. The IFOPT id equals the VVS stop
id (Nürtingen: EVA `8004488`, IFOPT `de:08116:2931`), so DB and VVS stations join on IFOPT.
OpenStation (plan "Zugang") and FaSta (Free4All) are subscribed as well. Timetables/IRIS is no longer
offered; the paid RIS APIs (Journeys, Stations, Transports, Disruptions) and ISR are out of scope.

## 3. Collector schedule

| Time (Europe/Berlin) | Weekdays | Weekends/holidays |
|---|---|---|
| 05:30–10:30 | **High:** tier 1 every 1 min, tier 2 every 2–3 min | Low |
| 13:00–19:30 | **High** (from early afternoon, to see the evening vehicles coming in: vehicle cycles, A3) | Low |
| Rest of the day | **Low:** every 10–15 min | Low |
| 01:00–04:00 | **Quiet:** no polling (unusable source data at night) | Quiet |

On top of the schedule come the **alert** and **hot** modes (scoped, faster polling while a live
session runs). See [REALTIME.md §3](REALTIME.md#3-freshness-how-fast-can-it-be).

- DB: OpenBoards departures and arrivals per station on each tick (time window parameter to cover
  the next hours at low frequency, the next 30-60 min at high frequency).
- Rough budget: about 10 tier 1 stations per minute + about 35 tier 2 stations every 3 min is about
  well under 1 req/s. The OpenBoards free plan allows 10 req/s, so hot mode has plenty of headroom.
- VVS EFA: departure monitors for Nürtingen, Hbf (Arnulf-Klett-Platz) and Dobelstraße (plus Hbf
  arrivals). Disruptions every 5 min.
- Schedules and windows are configuration, not code.
- Backoff on errors, jitter, a circuit breaker per source. Gaps in collection are recorded explicitly,
  so the statistics know about missing data.

## 4. Data model (sketch)

**Raw layer**

- `raw_fetch`: source, endpoint, params, fetched_at, http_status, duration, body (compressed),
  body_hash. Identical consecutive bodies are deduplicated by hash.

**Normalized layer**

- `station`: internal id, name, DB EVA, VVS id, coordinates
- `line`: name (MEX 12, RE 6, U6, …), operator, mode
- `trip`: one train or tram run on one service day (source ids, line, origin, destination)
- `stop_event`: trip × station. Planned arr/dep, latest forecast, platform (planned and actual),
  cancelled flag, "last seen" times
- `observation`: a TimescaleDB hypertable with **every change over time** (seen_at, forecast arr/dep,
  platform, cancelled). This is what lets us ask "when did they first admit it?"
- `message`: source, code, category, text, valid_from/to, first_seen/last_seen, links to trips and
  stations
- `disruption`: VVS/SSB messages with affected lines and validity
- `corridor_status`: history of computed status (time, level, reasons)

**Personal layer**

- `journey`: a commute you made (direction, planned vs. actual departure and arrival)
- `leg`: segments of a journey, linked to `trip` when matched
- `user_event`: one-tap events with time and location
- `measurement`: derived personal values (walking time at Hbf, …)

**Learning layer**

- Materialized aggregates (reliability by train, slot, weekday, month), model outputs, predictions with
  their basis.

Note: neither DB nor VVS provide true "actual" times. "Actual" is the last forecast before the event.
Personal logs are the only real ground truth, which makes logging valuable.

## 5. API

REST + JSON, specified in **OpenAPI 3.1** (`api/openapi.yaml`). The spec is the contract with the
Android repository. Server stubs and client models are generated from it.

**Live stream (hot mode):** `GET /api/v1/live?direction=…&from=…` is a **server-sent events** stream.
The server pushes router results and situation changes the moment they're computed.

**Two-stage polling (for background clients)**

1. `GET /api/v1/pulse`: tiny, cheap, safe to call every 60 s.
   ```json
   { "level": "degraded", "version": 1842, "headline": "MEX 18 +17, RE 6 cancelled (Plochingen)",
     "window": "evening", "updated_at": "…" }
   ```
   Supports `ETag` / `If-None-Match` → `304 Not Modified` when nothing has changed.
2. `GET /api/v1/situation`: fetched only when `version` changed or `level != ok`. Full picture:
   affected trains, delays, cancellations, messages, current advice.

**Other endpoints (sketch)**

- `GET /api/v1/advice?direction=to_work|to_home&from=now`: ranked departure options with
  arrival-time distributions
- `GET /api/v1/odyssey?station=…` or `?lat=…&lon=…`: options from here with a run, walk or free-time
  verdict for each
- `GET /api/v1/departures?station=…`: merged departures (trains and Stadtbahn)
- `GET /api/v1/trips/{id}`: one trip with its full observation history
- `POST /api/v1/journeys`, `POST /api/v1/events`: personal logging
- `GET /api/v1/stats/...`: reliability, reasons, seasonal views
- `GET /api/v1/health`: collector and source status, data gaps

**Auth:** none beyond the tailnet for now. Possibly an API token later, should anything ever be exposed
outside the tailnet.

## 6. Tech stack

| Layer | Choice | Why |
|---|---|---|
| Language | **Go** (current stable) | Robust, single binaries, great for long-running collectors |
| HTTP | `net/http` (Go's built-in routing) + `oapi-codegen` | Spec-first, few dependencies |
| Database | **PostgreSQL + TimescaleDB** | Relational model plus time-series hypertables, compression and continuous aggregates |
| DB access | `pgx` + `sqlc` | Type-safe SQL without an ORM |
| Migrations | `goose` | Simple, embeddable |
| Scheduling | In-process scheduler with config-driven windows | No external cron needed |
| Web UI | **React + Vite + TypeScript** (static single-page app, embedded into the Go binary), hand-written SVG charts | Analytics, history and live overview; types generated from the OpenAPI contract. See DECISIONS.md |
| **Terminal client** | **`gg`** in Go with Bubble Tea / Lip Gloss: status, live router, boards, stats, logging, and `gg watch` as a launchd notifier | Primary client. Shares types with the backend |
| Mac notifications | `gg watch` → native macOS notifications (helper to be chosen) | Plus browser notifications in the web UI |
| Router | Own **Connection Scan Algorithm** in Go over our small network; later with delay distributions (expected arrival time) | Microsecond queries, re-run on every change |
| Phone (interim) | Web UI as a **PWA** over `tailscale serve` HTTPS | Usable before the Android app exists |
| Android | **Kotlin**, Jetpack Compose, separate repository, client generated from OpenAPI | Later phase |
| Learning (real-time) | Go: streaming features, rule-based status, exported models (quantile tables, gradient-boosted trees) | Fast and in-process |
| Learning (research) | **Python, offline:** DuckDB/Polars over Parquet exports, Jupyter, LightGBM, lifelines, ruptures | The right tools for mining. Results get productionized in Go |
| Replay engine | Re-run any past day through status, forecast and router | Back-testing every idea before it reaches a notification |
| Deployment | Docker Compose on the home lab, `Makefile`, structured logs (`slog`), Prometheus metrics endpoint | Easy to run, easy to observe |
| Config | One YAML file plus env vars for secrets (DB API keys) | Secrets never in the repo |

**Repository layout (proposal)**

```
cmd/gleisgeist/          main binary: collector, analyzer and API (subcommands or all-in-one)
cmd/gg/                  terminal client (TUI, notifier `gg watch`)
internal/source/dbboards/ DB OpenBoards adapter
internal/source/dbstada/  DB StaDa adapter (station master data)
internal/source/vvsefa/  VVS EFA adapter
internal/archive/        raw archive
internal/normalize/      parsing and trip matching
internal/analyze/        corridor status, Hbf stress index, advice, odyssey
internal/router/         CSA router, footpaths, transfer probabilities
internal/replay/         replay of archived days
internal/learn/          statistics and models
internal/api/            HTTP handlers (generated + glue)
api/openapi.yaml         API contract
db/migrations/           goose migrations
db/queries/              sqlc queries
web/                     SvelteKit app
research/                Python notebooks and analysis (offline)
deploy/                  docker-compose, example config
docs/                    CONCEPT.md, PLAN.md, data-source notes
```

## 7. Phases

Status: phases 0-3 are implemented and running; phase 4 has its research setup, first analysis
scripts and API statistics; phase 5 has `gg log`, the event log, the personal trip view and the
ledger endpoint. See [DECISIONS.md](DECISIONS.md) for what was decided along the way and what is still open.

Order matters: **the collector should run as early as possible**, because every day it isn't
running is history lost for the learning component.

### Phase 0 – Foundations (done)
- Register on the DB API Marketplace, subscribe to Timetables, and check the rate limit and licence.
- Email opendata@vvs.de to request official GTFS-RT/TRIAS access (in parallel; nothing waits on it).
- Determine the full collection scope: line runs of MEX 12, MEX 18 and RE 6, the stations and their
  DB EVA and VVS ids.
- Repo skeleton, Docker Compose with Postgres and TimescaleDB, config, migrations, CI (lint and test).

### Phase 1 – Collector and raw archive (**start the clock**) (done, running on the server)
- DB OpenBoards adapter (departures, arrivals), StaDa station import, VVS EFA adapter (departures, arrivals, disruptions).
- Tiered scheduler for the full collection scope. Raw archive with deduplication. Health and gap
  tracking.
- Deploy to the home lab and **leave it running**. Every later phase benefits from every day collected
  here.

### Phase 2 – Normalization, Hbf stress, `gg` v1 (done, except train matching across DB and VVS)
- Parse raw data into trips, stop events, observations and messages. Reason-code table. Train matching
  across DB and VVS.
- Corridor status and **Hbf stress index** (rule-based at first).
- `/pulse`, `/situation`, `/departures`, `/health`.
- **`gg` v1:** `gg`, `gg watch` (macOS notifications), `gg board`, `gg train`.
- Replay engine (basic), so thresholds can be tuned on the collected history.

### Phase 3 – Live router and hot mode (done; `/advice` uses real-time data, no historic delays yet)
- CSA router over the network (trains, S1, Stadtbahn, footpaths, penalized buses), with catch-up
  maneuvers.
- Hot mode (scoped fast polling) and the SSE `/live` stream.
- **`gg home` / `gg work` / odyssey (`--from`)** with run, go, free, wait and stay verdicts.
- `/advice` with ranked departure times (planned times + historic delay at first).

### Phase 4 – Mining round 1 (needs ~1–2 months of data) (started: research/, A1/A2/A6 statistics)
- Python research setup on Parquet exports.
- A1 segment model, A2 forecast evaluation, A3 vehicle cycles, A4 stress lead/lag, A6 reason codes,
  A7 cancellation honesty, A8 transfer reliability.
- Productionize what works: our own forecasts in the router, transfer probabilities, tuned alerts.
- Web UI v1 with analytics dashboards (done: React single-page app, see DECISIONS.md).

### Phase 5 – Personal layer (started: `gg log`, ledger)
- `gg log`, then the Android app (separate repository): logging, odyssey mode with location,
  notifications.
- Personal walking times and door-to-door model. Lost-time ledger, compensation helper.

### Phase 6 – Mining round 2 (needs months of data)
- A5 episodes and survival analysis ("wait or leave"), A9 travel-time model, A10 office day planner,
  A11 seasonal and context effects, A12 regret tracking.
- Router with delay distributions (expected arrival time, decision trees).

### Phase 7 – Calendar integration
- Read meetings (source to be decided) and turn them into constraints for advice and notifications.

## 8. Open questions and decisions

- [x] Web UI: React, Vite and TypeScript, embedded into the binary (see DECISIONS.md)
- [x] macOS notification helper for `gg watch`: terminal-notifier when installed, otherwise osascript
- [ ] Which train-link data does OpenBoards provide (through-running, joins/splits) for vehicle cycles (A3)?
- [ ] Download the OpenBoards OpenAPI spec from the portal (needs login) for the client
- [x] One binary with subcommands; `gleisgeist run` runs everything in one process
- [x] Home-lab host: the Debian box, Postgres in a named Docker volume
- [ ] Backups of the database volume
- [ ] Retention: keep raw forever? (Estimate volume after a week of collection.)
- [x] Corridor status thresholds: rule-based (see DECISIONS.md); tune with `gleisgeist replay`
- [ ] Calendar source for phase 7 (work calendar: Exchange/M365, Google, CalDAV?)
- [ ] Licence and attribution handling for DB (CC BY 4.0) and gtfs.de (CC BY-SA 4.0) data in any export
