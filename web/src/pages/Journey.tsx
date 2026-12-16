import { useQuery } from "@tanstack/react-query";
import { get, type JourneyResponse, type Row } from "../api/client";
import { Card, DataTable, Panel, QueryState, StatTile } from "../components/ui";
import { LineChart } from "../components/charts";
import { clock, dateTime, day, signed, text, TYPE_LABEL } from "../format";
import { useStationNames } from "../stations";

const delayMin = (r: Row) => (r.delay_s === null || r.delay_s === undefined ? null : Math.round(Number(r.delay_s) / 60));

export function JourneyPage({ id }: { id: string }) {
  const name = useStationNames();
  const q = useQuery({
    queryKey: ["journey", id],
    queryFn: ({ signal }) => get<JourneyResponse>("/journeys/" + encodeURIComponent(id), signal),
    refetchInterval: 30_000,
    enabled: id !== "",
  });
  const stopName = (r: Row) => (r.station_key ? name(String(r.station_key)) : <span className="gg-muted">{text(r.stop)}</span>);

  return (
    <QueryState q={q}>
      {(d) => {
        const j = d.journey;
        const real = d.stops.filter((s) => s.time_type === "REAL");
        const last = real.length ? real[real.length - 1] : undefined;
        const maxDelay = Math.max(0, ...d.stops.map((s) => delayMin(s) ?? 0));
        // Delay at each observed stop over time: how the forecasts moved.
        const byStop = new Map<string, { t: number; v: number | null }[]>();
        for (const h of d.history) {
          const key = String(h.stop);
          const stop = d.stops.find((s) => s.stop === h.stop && s.kind === h.kind);
          if (!stop || !h.rt || h.cancelled) continue;
          const v = Math.round((Date.parse(String(h.rt)) - Date.parse(String(stop.sched))) / 60000);
          const arr = byStop.get(key) ?? [];
          arr.push({ t: Date.parse(String(h.seen_at)), v });
          byStop.set(key, arr);
        }
        const tracked = [...byStop.entries()].filter(([, pts]) => pts.length > 1).slice(0, 4);
        return (
          <>
            <Panel title={`${j.line} ${j.number ?? ""}`} note={`${TYPE_LABEL[j.type ?? ""] ?? j.type}, ${j.operator ?? ""}, ${day(j.service_date)}`}>
              <div className="gg-grid">
                <Card small>
                  <StatTile label="Stops" value={d.stops.length} />
                </Card>
                <Card small>
                  <StatTile label="Largest delay" value={`${signed(maxDelay) || 0} min`} />
                </Card>
                <Card small>
                  <StatTile label="Last actual" value={last ? (last.station_key ? name(String(last.station_key)) : text(last.stop)) : "not yet"} note={last ? `${clock(last.rt)}, ${signed(delayMin(last)) || "on time"}` : undefined} />
                </Card>
                <Card small>
                  <StatTile label="Recorded changes" value={d.history.length} />
                </Card>
              </div>
              {tracked.length > 0 && (
                <Card title="How the expected delay changed">
                  <LineChart
                    label="Expected delay per stop over time"
                    series={tracked.map(([stop, pts]) => {
                      const s = d.stops.find((x) => x.stop === stop);
                      return { name: s?.station_key ? name(String(s.station_key)) : stop, points: pts };
                    })}
                    xFormat={(t) => clock(t)}
                    yFormat={(v) => `${v} min`}
                    height={200}
                  />
                </Card>
              )}
            </Panel>
            <Panel title="Stops">
              <DataTable
                rows={d.stops}
                rowClass={(r) => (r.cancelled ? "gg-cancelled" : undefined)}
                columns={[
                  { key: "station", label: "Station", render: stopName },
                  { key: "kind", label: "", render: (r) => (r.kind === "A" ? "arr" : "dep") },
                  { key: "sched", label: "Planned", render: (r) => clock(r.sched) },
                  { key: "rt", label: "Expected / actual", render: (r) => clock(r.rt) },
                  { key: "delay", label: "Delay", num: true, render: (r) => signed(delayMin(r)) },
                  { key: "time_type", label: "Source", render: (r) => String(r.time_type ?? "").toLowerCase() },
                  { key: "platform_rt", label: "Platform", render: (r) => text(r.platform_rt || r.platform_sched) },
                  { key: "cause_codes", label: "Reason codes", render: (r) => text(r.cause_codes) },
                ]}
              />
            </Panel>
            <Panel title="Change history" note="every observed change, oldest first">
              <DataTable
                max={40}
                rows={d.history}
                columns={[
                  { key: "seen_at", label: "Seen", render: (r) => dateTime(r.seen_at) },
                  { key: "stop", label: "Stop", render: (r) => { const s = d.stops.find((x) => x.stop === r.stop); return s?.station_key ? name(String(s.station_key)) : text(r.stop); } },
                  { key: "kind", label: "", render: (r) => (r.kind === "A" ? "arr" : "dep") },
                  { key: "rt", label: "Expected", render: (r) => clock(r.rt) },
                  { key: "time_type", label: "Source", render: (r) => String(r.time_type ?? "").toLowerCase() },
                  { key: "cancelled", label: "Cancelled", render: (r) => (r.cancelled ? "yes" : "") },
                  { key: "cause_codes", label: "Reason codes", render: (r) => text(r.cause_codes) },
                ]}
              />
            </Panel>
          </>
        );
      }}
    </QueryState>
  );
}
