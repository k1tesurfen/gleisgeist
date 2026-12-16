import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { get, post, type Rows, type UserEvent } from "../api/client";
import { Card, DataTable, Panel, QueryState, StatTile } from "../components/ui";
import { clock, dateTime, day, directionLabel, text } from "../format";
import { useStationNames, useStations } from "../stations";

interface EventsResponse {
  events: UserEvent[];
  types: string[];
}

export function Log() {
  const qc = useQueryClient();
  const stations = useStations();
  const name = useStationNames();
  const events = useQuery({ queryKey: ["events"], queryFn: ({ signal }) => get<EventsResponse>("/events?since=-43200&limit=200", signal) });
  const ledger = useQuery({ queryKey: ["ledger"], queryFn: ({ signal }) => get<Rows & { trips: number; lost_minutes: number }>("/stats/ledger", signal) });

  const [type, setType] = useState("note");
  const [station, setStation] = useState("");
  const [direction, setDirection] = useState("");
  const [note, setNote] = useState("");
  const add = useMutation({
    mutationFn: () => post<UserEvent>("/events", { type, station: station || undefined, direction: direction || undefined, note: note || undefined }),
    onSuccess: () => {
      setNote("");
      qc.invalidateQueries({ queryKey: ["events"] });
      qc.invalidateQueries({ queryKey: ["ledger"] });
    },
  });

  return (
    <>
      <Panel title="Log an experience" note="the phone app and gg log do the same; this is the fallback">
        <form
          className="gg-filters"
          onSubmit={(e) => {
            e.preventDefault();
            add.mutate();
          }}
        >
          <select className="gg-select" value={type} onChange={(e) => setType(e.target.value)} aria-label="Type">
            {(events.data?.types ?? ["note"]).map((t) => (
              <option key={t} value={t}>
                {t.replace("_", " ")}
              </option>
            ))}
          </select>
          <select className="gg-select" value={station} onChange={(e) => setStation(e.target.value)} aria-label="Station">
            <option value="">no station</option>
            {(stations.data?.stations ?? []).map((s) => (
              <option key={s.key} value={s.key}>
                {s.name}
              </option>
            ))}
          </select>
          <select className="gg-select" value={direction} onChange={(e) => setDirection(e.target.value)} aria-label="Direction">
            <option value="">direction from time</option>
            <option value="to_work">to work</option>
            <option value="to_home">home</option>
          </select>
          <input className="gg-input" style={{ minWidth: 260 }} placeholder="note (optional)" value={note} onChange={(e) => setNote(e.target.value)} maxLength={500} />
          <button className="gg-button" type="submit" disabled={add.isPending}>
            Log now
          </button>
          {add.isError && <span className="gg-error gg-small">{(add.error as Error).message}</span>}
          {add.isSuccess && <span className="gg-muted gg-small">logged at {clock(add.data.at)}</span>}
        </form>
      </Panel>

      <Panel title="Time ledger" note="door-to-door trips (left or at platform, then arrived) against your median">
        <QueryState q={ledger}>
          {(l) => (
            <>
              <div className="gg-grid">
                <Card small>
                  <StatTile hero label="Minutes lost, last 90 days" value={l.lost_minutes} />
                </Card>
                <Card small>
                  <StatTile label="Trips recorded" value={l.trips} />
                </Card>
              </div>
              {l.rows.length > 0 && (
                <DataTable
                  rows={l.rows}
                  columns={[
                    { key: "day", label: "Day", render: (r) => day(r.day) },
                    { key: "direction", label: "Direction", render: (r) => directionLabel[String(r.direction)] ?? text(r.direction) },
                    { key: "started", label: "Start", render: (r) => clock(r.started) },
                    { key: "arrived", label: "Arrived", render: (r) => clock(r.arrived) },
                    { key: "minutes", label: "Minutes", num: true },
                    { key: "median_minutes", label: "Median", num: true },
                    { key: "lost_minutes", label: "Lost", num: true },
                  ]}
                />
              )}
            </>
          )}
        </QueryState>
      </Panel>

      <Panel title="Recent entries" note="last 30 days">
        <QueryState q={events} empty={(d) => d.events.length === 0}>
          {(d) => (
            <DataTable
              max={50}
              rows={d.events as Record<string, unknown>[]}
              columns={[
                { key: "at", label: "When", render: (r) => dateTime(r.at) },
                { key: "type", label: "Type", render: (r) => text(r.type).replace("_", " ") },
                { key: "station", label: "Station", render: (r) => (r.station ? name(String(r.station)) : "") },
                { key: "direction", label: "Direction", render: (r) => directionLabel[String(r.direction)] ?? "" },
                { key: "note", label: "Note" },
              ]}
            />
          )}
        </QueryState>
      </Panel>
    </>
  );
}
