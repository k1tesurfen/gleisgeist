# gleisgeist
Real-time reconnaissance for the Stuttgart commute. Tracking Deutsche Bahn ghost trains, phantom delays, and questionable excuses before you even leave the office.

## Docs

- [Concept](docs/CONCEPT.md): what Gleisgeist is and why
- [Technical plan](docs/PLAN.md): architecture, data sources, API, stack, phases
- [Analysis program](docs/ANALYSIS.md): the data mining questions and methods
- [Real-time routing & `gg`](docs/REALTIME.md): live router, freshness, terminal client

## Web UI

`gleisgeist run` serves the web UI at `/` next to the API: live situation and connections, boards and
journeys, learnings, history with replay, the personal log and health. Source in `web/`.

## gg on a Mac

    make gg-mac                          # builds bin/gg-darwin-arm64 and bin/gg-darwin-amd64
    install bin/gg-darwin-arm64 /usr/local/bin/gg
    mkdir -p ~/.config/gg && echo "https://<server>.<tailnet>.ts.net:8443" > ~/.config/gg/server
    gg                                   # status
    gg work                              # live router (q to quit)
    gg watch --install                   # background notifications via launchd
    gg walks                             # walking and transfer times the router assumes
    gg walks add klett-hbf-tief run 75   # store your own measurement (seconds)
    gg walks add door-nuertingen normal 610   # door walks come from your profile (walk_to_platform)

`brew install terminal-notifier` gives nicer notifications; without it `gg` uses osascript.
