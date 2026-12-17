# Decisions

Small decisions made during implementation, for later review. Newest last within each section.
Each entry: what was decided, why, and how to revisit it.

## Data sources

- **OpenBoards window selection is by planned time.** A request returns the 30-minute window of
  *planned* times starting at `timeStart` (verified on 2026-12-15 board data). Delayed trains therefore
  need look-back windows: corridor and Hbf fetch the windows starting at -60, -30, 0 and +30 minutes,
  full-run stations -30 and 0. Revisit if trains delayed by more than an hour go missing.
- **`timeType` semantics:** `SCHEDULE` (no real-time data), `PREVIEW` (forecast), `REAL` (actual time,
  after the event). `REAL` makes OpenBoards a source of actual times, which A1/A2 rely on.
- **Cancellation fields:** OpenBoards carries `cancelled` and `additional` as item fields (seen in
  live data). The parser keeps every unknown field in `stop_event.extra` and marks events cancelled
  when `cancelled`/`canceled`/`isCancelled` is true or the time type starts with `CANCEL`. Partial
  cancellations need a closer look once the OpenAPI spec is available.
- **VVS journeys** are identified by service date + `AVMSTripID` (fallback: line id + trip code).
  Service date is the local date of the planned departure *at that stop*, so a tram running across
  midnight could get two ids. Rare; ignored for now.
- **VVS departure monitors store all modes** (Stadtbahn and buses) at the two Stadtbahn stops. Buses
  are cheap to keep and may become fallbacks.
- **No VVS data for the DB stations yet.** OpenBoards covers the trains. VVS EFA as a cross-check is
  postponed until there's an analysis that needs it.
- **Weather, holidays and events are not collected yet.** DWD weather (Bright Sky) and holidays can be
  fetched retroactively, so nothing is lost by waiting.

## Storage

- **Raw bodies are content-addressed** (sha256 of the uncompressed body, zstd-compressed). Unchanged
  responses cost one `raw_fetch` row.
- **History is written only on change.** `stop_event_obs` gets a row when the time, time type,
  platform, cancellation, cause codes or disruptions of a stop event change.
- **Ingest is serialized** with a mutex: overlapping boards would otherwise lock the same rows in
  different orders and deadlock. At about one write per second this costs nothing.
- **Collection health is derived from `raw_fetch`** (every request, including failures, is a row)
  plus in-memory job state. No separate gap table.

## Runtime

- **One process.** `gleisgeist run` runs the collector, analysis and API in one process with an
  in-process event bus. Simpler to operate on one home-lab host; maintenance tasks are subcommands.
- **`run` applies migrations and syncs the station scope** when the scope file lists stations the
  database doesn't know. No separate setup step.
- **High-frequency windows are weekday-only** and ignore public holidays.
- **Quiet hours 01:00-04:00, every day:** no polling at all, hot mode included. The first full day of
  collection showed unusable data from the sources in that window. The range is `quiet_hours` in
  `config/gleisgeist.yaml`; narrow or drop it if night trains turn out to matter.
- **Hot mode** (boost) polls a station every 20 s for 10 minutes and fetches only the windows at -30
  and 0 minutes, to stay well inside the OpenBoards rate limit.
- **Request pacing:** DB APIs at most one request per 250 ms (4 req/s of the allowed 10), VVS one
  request per 2 s.
- **The API listens on 127.0.0.1 on the server** and reaches the tailnet through `tailscale serve`
  (HTTPS with a real certificate, tailnet only, on its own port so other services keep theirs). Bind
  address and port come from `deploy/.env`, never from the repository. HTTPS also allows installing
  the web UI as a PWA later.

## Personal data

- **Personal settings live in a git-ignored profile** (`config/profile.yaml` locally,
  `deploy/local/profile.yaml` on the server): home and work station, walking times, travel windows.
  Without it, defaults are used (Nürtingen, Dobelstraße, generic windows).
- **Two work stops.** `work` is the stop you arrive at on the way to work, `work_leave` the stop the
  way home starts at (defaults to `work`). Advice, the router endpoints and the Stadtbahn status use
  the one that fits the direction. Which stops they are is personal and lives only in the profile;
  the public station scope just lists both stops as last-mile stops.
- **Door walks are personal.** `walk_to_platform` in the profile is the walk between your door
  (home or office) and the platform of a station, in both directions. Each one becomes a measurable
  walk `door-<station key>` (normal pace counts; running is half the estimate until measured). The
  planner starts the search after the door walk and adds the walk at the destination, so options
  show when to leave the door and when you are at the door at the other end. Door walks stay out of
  `config/gleisgeist.yaml` because they reveal where you live and work.

## API and clients

- **Hand-written HTTP handlers** on the standard library router instead of generated server code.
  The contract is documented in [api/openapi.yaml](../api/openapi.yaml) for the Android client, which
  can generate its client from it.
- **Errors are JSON** (`{"error": "..."}`); empty lists are `[]`, never `null`.
- **The API retries binding** every 30 s when its port is taken, instead of stopping the collector.
  Locally `make run` uses port 8099 (8080 is often taken on a dev box).
- **`/pulse` ETag** is the situation version (unix ms of the last material change): level, alert,
  direction or headline changed. Index jitter alone does not bump it.
- **`gg` has no config file format**: the server URL comes from `-server`, `$GG_SERVER` or a
  one-line `~/.config/gg/server`. Nothing in the repository names the server.
- **`gg` uses Bubble Tea v1 and Lip Gloss** for the live screen; everything else prints plain,
  pipeable text. `gg home --plain` prints the plan once.
- **Notifications:** `gg watch` notifies when an alert starts or its headline changes, and once
  when it clears. `gg watch --install` writes a launchd agent on macOS.
- **Logged events default their direction** from the travel windows, so the ledger can pair
  `left`/`at_platform` with `arrived`.

## Web UI

- **Role:** the fallback client for looking, not for travelling: the live situation and connections,
  boards and journeys, learnings (analysis), history and replay, the personal log, walking times and
  health. On the move, `gg` and the Android app do the work. It writes only the personal log and
  walk measurements.
- **React, Vite and TypeScript as a static single-page app**, embedded into the Go binary
  (`internal/webui`) and served at `/` by `gleisgeist run`. No server-side rendering: the Go API is
  the only backend. Chosen over SvelteKit (no synergy with the rest of the stack, and the owner works
  in React) and over htmx (the analytics pages need interactive charts anyway).
- **Types are generated from `api/openapi.yaml`** (`make web-types`), so the contract stays the single
  source for all clients. TypeScript stays on 5.x for now: the generator needs its JavaScript API,
  which TypeScript 7 no longer has.
- **TanStack Query** for fetching, polling and caching. The situation refetches only when the pulse
  version changes; connections are polled every 30 seconds.
- **The web UI does not open the live stream**, so an open browser tab never puts the collector into
  hot mode. Hot mode stays reserved for `gg home`/`gg work` and the app.
- **Hash routing** (`#/learnings?days=30`) instead of a router library: every view is bookmarkable,
  no server rules needed, one dependency less.
- **Charts are small hand-written SVG components** (line with crosshair, ranked bars, columns,
  heatmap) following the data-visualization rules: thin marks, hairline grid, one tooltip per
  crosshair position, a table view next to every chart, status always as icon plus label.
- **Design:** the neumorphic language of the owner's existing admin UI (dark header band, soft raised
  panels, white cards, pill controls, one coral accent), rebuilt in `web/src/styles.css`. Light mode
  only for now; the system sans instead of the original heading fonts.
- **Local testing** runs the whole stack in Docker behind the local Traefik proxy at
  `http://gleisgeist.dev.test` (`make dev-up`).

## Router

- **Connection Scan Algorithm** over the stations of the corridor, Hbf and last-mile tiers (the
  fullrun stations only feed analysis).
- **The Stadtbahn leg is an estimate** (fixed ride time and headway from the config) when no
  real-time departure covers it, because the VVS departure monitor only looks 20-30 minutes ahead.
  Options with such a leg are flagged `estimate`.
- **Verdict thresholds:** MISSED when you would have had to leave more than a minute ago, RUN below
  2 minutes spare, GO below 10, otherwise FREE. The first option becomes WAIT when an earlier
  departure exists that does not arrive sooner.
- **Walks have two paces, normal and run.** Transfer times within a station are rules in
  `config/gleisgeist.yaml` (`network.transfers`): a general rule, per station, same platform, and
  between two platform groups of a station (e.g. Bad Cannstatt S-Bahn 1-3 to regional 4-8); the most
  specific match wins. Footpaths between stations have both paces too. All configured values are
  estimates (Hbf main tracks 4 min, S-Bahn platform 1 min, Klett to main tracks 7 min, Klett to
  S-Bahn 3 min, running roughly half). A transfer under 2 minutes of slack is flagged `tight`.
- **Personal measurements replace estimates.** Stored in the database (`walk_measurement`, seconds,
  per walk id and pace), entered with `gg walks add` or the Walks page. The effective time is the
  median of the last 5 measurements of a pace; a running time is never above the walking time. Kept
  in the database rather than the profile file so the web UI can write them and they survive deploys.
- **Run-only options.** Every plan is searched twice, at normal and at running pace. A route from
  the running search is added (at most 2) when it needs running somewhere and arrives earlier than
  every normal option that leaves no more than 2 minutes before it; legs are marked `run` (the walk
  to run, or the transfer that needs running). Options get `pace: run` ("only if you run").
- **Platform-dependent transfers are a heuristic inside CSA:** the search keeps one arrival per
  station, so an earlier arrival at an awkward platform can hide a later one at a convenient
  platform. Rare on this network; accepted for now.
- **Stuttgart Hbf (tief) is its own station** (EVA 8098096, the S-Bahn platforms 101/102), so the
  short Klett to S-Bahn walk is modelled. OpenBoards returns the whole station for either EVA
  number, so it is not polled separately (`covered_by: stuttgart-hbf`): its events were already in
  the archive without a station key and are attached when the station is synced.
- **The corridor and Hbf boards look 90 minutes ahead** (windows -60 to +90 instead of +30). With
  +30 the router knew only the trains arriving in Nürtingen within about 45 minutes, which was often
  nothing when leaving the office. This costs about 24 more DB requests a minute (about 95 in all,
  of 600 allowed). Revert the windows in `config/gleisgeist.yaml` if the archive grows too fast.
- **The Stadtbahn status counts regular lines only:** lines with at least 3% of a stop's departures
  in the last two weeks and a number in their name. At Dobelstraße the archive had a few U15 and
  U13 trips (diversions, depot runs) and one trip named just "U"; they made the status watch lines
  that do not serve the stop. The router still uses every trip that really stops there.
- **Door walks are not run in the search.** The run search starts after the normal door walk; only
  walks and transfers inside the network are run. Simpler, and you rarely know you have to run
  before you leave.
- **Buses are excluded** unless asked for (`--bus`).
- **Plain timetable data** (no real-time yet) is used but marked, so a plan is available hours ahead.

## Analysis

- **"Which weekday is best for my commute?"** (`/stats/commute`, the default weekday view on the
  Learnings page): trains from home to Stuttgart Hbf (and back), departing inside the travel window
  on weekdays. Each train counts with the delay you arrive with, never below zero; a cancelled train
  counts with the arrival of the next train that ran. The station-wide weekday average (all trains,
  all hours) is still shown below it, but it hides the rush hour behind quiet hours.

- **Status levels are rule-based** for now: Hbf stress index 0-10 from delay severity, corridor and
  Stadtbahn levels from cancellations and median and maximum delay. Thresholds live in
  `internal/analyze/status.go` and will be tuned with replays.
- **Analysis views in SQL** (`forecast_at_horizon`, `segment_delay`, `journey_causes`,
  `personal_trip`) are shared by the API statistics and the research scripts.
- **Research uses Python and pandas** reading Postgres directly (or Parquet exports), with an
  optional Jupyter service in Compose (`--profile research`). DuckDB was planned; plain pandas is
  enough at this data volume and needs no extra extension.
- **VVS line names come from `disassembledName`**: SSB depot runs carry only "U" in `number`.
  Journeys already stored with "U" are corrected on their next fetch, or by `gleisgeist reprocess`.
- **A3 vehicle cycles** pair an arriving run with a departure of the same line family 5-45 minutes
  later at its terminus. This is a first heuristic that produces many candidates; it needs repeated
  days to separate real cycles from coincidences.

## Open, needs your decision

- **Calendar source** for phase 7.
- **Android app:** separate repository; the contract is ready in `api/openapi.yaml`.
- **Database backups** on the server (where to, how often).
- **Cancel the paid ISR subscription** in the DB API Marketplace (not used).
- **Email to opendata@vvs.de** asking for official GTFS-RT or TRIAS access (draft not sent).
