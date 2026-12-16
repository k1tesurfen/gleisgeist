# Gleisgeist

Personal real-time reconnaissance and data mining for the commute Nürtingen Bf - Stuttgart Hbf -
Stadtbahn Dobelstraße. Go backend (collectors, archive, analysis, API) runs on a home lab and is reached
over Tailscale only. Clients: `gg` terminal tool (primary), web UI, Android app (separate repository).

Read before working on anything substantial:

- `docs/CONCEPT.md` - what and why
- `docs/PLAN.md` - architecture, data sources, API, stack, phases
- `docs/ANALYSIS.md` - data mining program (analyses A1-A12)
- `docs/REALTIME.md` - live router, hot mode, `gg` terminal client

## Rules

- **No emojis anywhere.** Not in documents, code, comments, log messages, CLI/TUI output, web UI,
  commit messages or test data. Use plain words or text labels instead (e.g. `RUN`, `WAIT`).
- **This repository is public.** Never commit infrastructure details (IP addresses, host names, user
  names or paths of the home lab or deployment target) or the owner's personal schedule (usual
  departure and arrival times). Those belong in local, git-ignored configuration.
- **Secrets never go into the repository.** API keys (DB API Marketplace Client ID and Client Secret,
  later VVS credentials) come from environment variables or a secrets file outside the repo or ignored
  by git. Never print them in logs or command output.
- **Poll external sources politely.** Only the backend talks to DB and VVS, with rate limits, backoff
  and an honest User-Agent. Clients only talk to the Gleisgeist API. Never write code that makes
  client requests fan out to external sources.
- **Raw first.** Every external response is archived unmodified before parsing.
- Documents are written in English.

## Development

Go is not installed on the dev box; the Makefile falls back to the `golang` Docker image.

- `make check` - vet and test; `make build` - builds the web UI and `bin/gleisgeist` (UI embedded)
- Web UI in `web/` (React, Vite, TypeScript; npm from nvm or the node Docker image). `make web-types`
  regenerates `web/src/api/schema.d.ts` after changing `api/openapi.yaml`. Dev server with hot
  reload: `cd web && GG_API=http://127.0.0.1:8099 npm run dev` against `make run`
- `make dev-up` / `make dev-down` - whole stack in Docker behind the local Traefik proxy at
  `http://gleisgeist.dev.test` (needs `127.0.0.1 gleisgeist.dev.test` in /etc/hosts)
- `make db-up` / `make db-down` - local TimescaleDB (`deploy/docker-compose.yml`, `127.0.0.1:5433`),
  password in `deploy/.env` (from `deploy/example.env`, ignored by git)
- `make migrate`, `make stations-sync` - run the binary against the local database, with DB API
  credentials from `~/.config/gleisgeist/db.env`
- Station scope: `config/stations.yaml`. Migrations: `db/migrations` (goose, embedded)
