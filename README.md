# gleisgeist
Real-time reconnaissance for the Stuttgart commute. Tracking Deutsche Bahn ghost trains, phantom delays, and questionable excuses before you even leave the office.

## Docs

- [Concept](docs/CONCEPT.md): what Gleisgeist is and why
- [Technical plan](docs/PLAN.md): architecture, data sources, API, stack, phases
- [Analysis program](docs/ANALYSIS.md): the data mining questions and methods
- [Real-time routing & `gg`](docs/REALTIME.md): live router, freshness, terminal client

## gg on a Mac

    make gg-mac                          # builds bin/gg-darwin-arm64 and bin/gg-darwin-amd64
    install bin/gg-darwin-arm64 /usr/local/bin/gg
    mkdir -p ~/.config/gg && echo "http://<server>:8080" > ~/.config/gg/server
    gg                                   # status
    gg work                              # live router (q to quit)
    gg watch --install                   # background notifications via launchd

`brew install terminal-notifier` gives nicer notifications; without it `gg` uses osascript.
