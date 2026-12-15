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
- **Hot mode** (boost) polls a station every 20 s for 10 minutes and fetches only the windows at -30
  and 0 minutes, to stay well inside the OpenBoards rate limit.
- **Request pacing:** DB APIs at most one request per 250 ms (4 req/s of the allowed 10), VVS one
  request per 2 s.
- **API bind address** comes from `deploy/.env` (`GLEISGEIST_API_BIND`, the server's Tailscale address),
  never from the repository.

## Personal data

- **Personal settings live in a git-ignored profile** (`config/profile.yaml` locally,
  `deploy/local/profile.yaml` on the server): home and work station, walking times, travel windows.
  Without it, defaults are used (Nürtingen, Dobelstraße, generic windows).
