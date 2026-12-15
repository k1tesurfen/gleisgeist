# Research

Offline analyses from [docs/ANALYSIS.md](../docs/ANALYSIS.md). Findings that hold up get turned into
production features in Go.

All scripts read `GLEISGEIST_DATABASE_URL`. Nothing here may contain hosts or credentials.

## Running

With the Jupyter service (local database, or the server's database through an SSH tunnel):

    docker compose -f deploy/docker-compose.yml --env-file deploy/.env --profile research up -d jupyter
    # then open http://127.0.0.1:8888 (token in: docker compose ... logs jupyter)

Or directly with Python 3.12+ and `pip install -r research/requirements.txt`:

    cd research && python a6_dice.py

To analyse the server's data from a laptop, tunnel its database port first, e.g.
`ssh -L 5433:127.0.0.1:5433 <server>`, and point `GLEISGEIST_DATABASE_URL` at `127.0.0.1:5433`.

## Scripts

| Script | Analysis |
|---|---|
| `a2_forecast.py` | A2: forecast error by horizon, operator and type; delay creep |
| `a3_vehicle_cycles.py` | A3: which arriving run becomes which departing run (vehicle cycles) |
| `a4_stress_leadlag.py` | A4: does Hbf stress lead corridor delays, and by how much? |
| `a6_dice.py` | A6: are delay reasons consistent and informative, or dice? |
| `export.py` | Export tables to Parquet in `research/out/` (git-ignored) |

The API offers first cuts of several analyses too: `/api/v1/stats/forecast`, `/segments`, `/dice`,
`/causes`, `/reliability`, `/weekdays`.
