import { useQuery } from "@tanstack/react-query";
import { get, qs, type Advice, type Corridor, type Situation } from "../api/client";
import { Card, Meter, Panel, QueryState, Segmented, StatTile, StatusBadge } from "../components/ui";
import { Options } from "../components/Options";
import { clock, directionLabel, signed } from "../format";
import { href, setParams, useRoute } from "../router";
import { useStationNames, useStations } from "../stations";

function CorridorCard({ title, c }: { title: string; c?: Corridor }) {
  const name = useStationNames();
  const legs = (c?.legs ?? []).slice(0, 6);
  return (
    <Card title={title} actions={<StatusBadge level={c?.level} />}>
      {!c || !c.trains ? (
        <span className="gg-muted gg-small">No trains in the window.</span>
      ) : (
        <>
          <div className="gg-row" style={{ gap: 28 }}>
            <StatTile label="Trains" value={c.trains} />
            <StatTile label="Late (5+ min)" value={c.delayed} />
            <StatTile label="Cancelled" value={c.cancelled} />
            <StatTile label="Median delay" value={`${c.median_delay_min ?? 0} min`} />
          </div>
          <ul className="gg-legs">
            {legs.map((l, i) => {
              const d = l.dep!;
              const late = d.time_type !== "SCHEDULE" && d.rt && d.sched ? Math.round((Date.parse(d.rt) - Date.parse(d.sched)) / 60000) : 0;
              return (
                <li key={i} style={d.cancelled ? { textDecoration: "line-through", color: "var(--gg-ink-2)" } : undefined}>
                  <span className="gg-time">{clock(d.sched)}</span>
                  {late !== 0 && <span className={late >= 10 ? "gg-delay-late" : "gg-delay-some"}>{signed(late)} </span>}
                  <a href={href("journey", d.journey_id)}>
                    <strong>{d.line}</strong>
                  </a>{" "}
                  {name(d.station ?? "")} to {name(l.arr?.station ?? "")} {clock(l.arr?.rt)}
                  {d.cancelled && " (cancelled)"}
                </li>
              );
            })}
          </ul>
        </>
      )}
    </Card>
  );
}

export function Live({ pulseVersion }: { pulseVersion?: number }) {
  const route = useRoute();
  const stationName = useStationNames();
  const stations = useStations();
  const direction = route.params.get("direction") ?? "";
  const from = route.params.get("from") ?? "";

  // The situation only changes when the pulse version changes.
  const sit = useQuery({
    queryKey: ["situation", pulseVersion],
    queryFn: ({ signal }) => get<Situation>("/situation", signal),
    placeholderData: (prev) => prev,
  });
  const dir = direction || sit.data?.direction || "to_work";
  // Advice is polled (the web UI does not hold a live stream, so it never triggers hot mode).
  const advice = useQuery({
    queryKey: ["advice", dir, from],
    queryFn: ({ signal }) => get<Advice>("/advice" + qs({ direction: dir, from, walk: from ? 0 : undefined }), signal),
    refetchInterval: 30_000,
    placeholderData: (prev) => prev,
  });

  const network = (stations.data?.stations ?? []).filter((s) => !(s.tiers ?? []).includes("fullrun"));

  return (
    <>
      <div className="gg-filters">
        <Segmented
          label="Direction"
          value={direction}
          onChange={(v) => setParams({ direction: v })}
          options={[
            { value: "", label: "Auto" },
            { value: "to_work", label: "To work" },
            { value: "to_home", label: "Home" },
          ]}
        />
        <label>
          From
          <select className="gg-select" value={from} onChange={(e) => setParams({ from: e.target.value })}>
            <option value="">usual start</option>
            {network.map((s) => (
              <option key={s.key} value={s.key}>
                {s.name}
              </option>
            ))}
          </select>
        </label>
      </div>

      <Panel title="Situation" note={sit.data ? `as of ${clock(sit.data.at)}` : undefined}>
        <QueryState q={sit}>
          {(s) => (
            <>
              <div className="gg-row" style={{ gap: 16 }}>
                <StatusBadge level={s.level} />
                <p className="gg-headline">{s.headline}</p>
                {s.alert && <span className="gg-tag">alert</span>}
              </div>
              <div className="gg-grid">
                <Card title="Stuttgart Hbf" actions={<StatusBadge level={s.hbf?.level} />}>
                  <StatTile label="Stress index (0-10)" value={(s.hbf?.index ?? 0).toFixed(1)} hero />
                  <Meter value={s.hbf?.index ?? 0} max={10} label="Hbf stress index" />
                  <span className="gg-muted gg-small">
                    {s.hbf?.departures ?? 0} departures in the hour around now, {s.hbf?.delayed ?? 0} late, {s.hbf?.cancelled ?? 0} cancelled
                  </span>
                </Card>
                <Card title="Stadtbahn" actions={<StatusBadge level={s.stadtbahn?.level} />}>
                  <div className="gg-row" style={{ gap: 28 }}>
                    <StatTile label="Departures" value={s.stadtbahn?.departures ?? 0} />
                    <StatTile label="Late (3+ min)" value={s.stadtbahn?.delayed ?? 0} />
                    <StatTile label="Cancelled" value={s.stadtbahn?.cancelled ?? 0} />
                  </div>
                  <span className="gg-muted gg-small">
                    Lines{s.stadtbahn?.stop ? ` serving ${stationName(s.stadtbahn.stop)}` : ""}: {(s.stadtbahn?.lines ?? []).join(", ") || "none seen yet"}
                  </span>
                </Card>
              </div>
              <div className="gg-grid gg-grid-wide">
                <CorridorCard title="Corridor to work" c={s.corridor_to_work} />
                <CorridorCard title="Corridor home" c={s.corridor_to_home} />
              </div>
            </>
          )}
        </QueryState>
      </Panel>

      <Panel title={`Connections ${directionLabel[dir] ?? dir}`} note={advice.data ? `${advice.data.plan.from} to ${advice.data.plan.to}, updated ${clock(new Date(advice.dataUpdatedAt))}` : undefined}>
        <QueryState q={advice}>{(a) => <Options plan={a.plan} />}</QueryState>
      </Panel>

      <Panel title="Disruption messages" note={sit.data ? `${sit.data.disruptions?.length ?? 0} current` : undefined}>
        <QueryState q={sit}>
          {(s) =>
            (s.disruptions ?? []).length === 0 ? (
              <span className="gg-muted">None.</span>
            ) : (
              <div className="gg-grid gg-grid-wide">
                {(s.disruptions ?? []).map((d) => (
                  <Card key={d.id} small>
                    <div className="gg-row">
                      <span className="gg-tag">{d.source}</span>
                      {(d.lines ?? []).slice(0, 8).map((l) => (
                        <span key={l} className="gg-tag">
                          {l}
                        </span>
                      ))}
                    </div>
                    <strong>{d.title || d.cause}</strong>
                    {d.text && <span className="gg-muted gg-small">{d.text.length > 280 ? d.text.slice(0, 279) + "..." : d.text}</span>}
                  </Card>
                ))}
              </div>
            )
          }
        </QueryState>
      </Panel>
    </>
  );
}
