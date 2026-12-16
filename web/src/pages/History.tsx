import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { get, qs, type Rows, type Situation } from "../api/client";
import { LineChart } from "../components/charts";
import { Card, ChartOrTable, DataTable, Panel, QueryState, Segmented, StatTile, StatusBadge } from "../components/ui";
import { clock, dateTime, num } from "../format";
import { setParams, useRoute } from "../router";

type Snap = { at: string; level: string; score: number | null; details: Record<string, unknown> };

function useStatus(scope: string, hours: number) {
  return useQuery({
    queryKey: ["status", scope, hours],
    queryFn: ({ signal }) => get<Rows>("/stats/status" + qs({ scope, hours }), signal),
    placeholderData: (prev) => prev,
    refetchInterval: 60_000,
  });
}

// Thin a long series to at most ~600 points (keeps the maximum of each bucket, so spikes stay).
function thin(points: { t: number; v: number | null }[], max = 600) {
  if (points.length <= max) return points;
  const size = Math.ceil(points.length / max);
  const out: { t: number; v: number | null }[] = [];
  for (let i = 0; i < points.length; i += size) {
    const b = points.slice(i, i + size);
    const vs = b.map((p) => p.v).filter((v): v is number => v !== null);
    out.push({ t: b[0].t, v: vs.length ? Math.max(...vs) : null });
  }
  return out;
}

function localInput(d: Date): string {
  const p = (x: number) => String(x).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
}

function Replay() {
  const [at, setAt] = useState(() => localInput(new Date(Date.now() - 3600_000)));
  const iso = at ? new Date(at).toISOString() : "";
  const q = useQuery({
    queryKey: ["replay", iso],
    queryFn: ({ signal }) => get<Situation>("/situation" + qs({ at: iso }), signal),
    enabled: iso !== "",
    placeholderData: (prev) => prev,
  });
  return (
    <Panel title="Replay" note="the situation as it was known at a past moment">
      <div className="gg-filters">
        <label>
          Moment
          <input className="gg-input" type="datetime-local" value={at} onChange={(e) => setAt(e.target.value)} />
        </label>
        {[-60, -15, 15, 60].map((m) => (
          <button key={m} type="button" className="gg-button gg-button-secondary" onClick={() => setAt(localInput(new Date(new Date(at).getTime() + m * 60_000)))}>
            {m > 0 ? `+${m}` : m} min
          </button>
        ))}
      </div>
      <QueryState q={q}>
        {(s) => (
          <>
            <div className="gg-row" style={{ gap: 16 }}>
              <StatusBadge level={s.level} />
              <p className="gg-headline">{s.headline}</p>
            </div>
            <div className="gg-grid">
              <Card small>
                <StatTile label="Hbf stress" value={(s.hbf?.index ?? 0).toFixed(1)} note={`${s.hbf?.departures ?? 0} departures, ${s.hbf?.delayed ?? 0} late, ${s.hbf?.cancelled ?? 0} cancelled`} />
              </Card>
              <Card small>
                <StatTile label="Corridor to work" value={<StatusBadge level={s.corridor_to_work?.level} />} note={`${s.corridor_to_work?.trains ?? 0} trains, median +${s.corridor_to_work?.median_delay_min ?? 0}, max +${s.corridor_to_work?.max_delay_min ?? 0}`} />
              </Card>
              <Card small>
                <StatTile label="Corridor home" value={<StatusBadge level={s.corridor_to_home?.level} />} note={`${s.corridor_to_home?.trains ?? 0} trains, median +${s.corridor_to_home?.median_delay_min ?? 0}, max +${s.corridor_to_home?.max_delay_min ?? 0}`} />
              </Card>
              <Card small>
                <StatTile label="Stadtbahn" value={<StatusBadge level={s.stadtbahn?.level} />} note={`${s.stadtbahn?.departures ?? 0} departures, ${s.stadtbahn?.delayed ?? 0} late`} />
              </Card>
            </div>
          </>
        )}
      </QueryState>
    </Panel>
  );
}

export function History() {
  const route = useRoute();
  const hours = Number(route.params.get("hours") || 24);
  const hbf = useStatus("hbf", hours);
  const work = useStatus("corridor-to-work", hours);
  const home = useStatus("corridor-to-home", hours);
  const fmt = hours > 48 ? (t: number) => dateTime(t) : (t: number) => clock(t);

  const series = (q: typeof hbf, pick: (s: Snap) => number | null) =>
    thin(((q.data?.rows ?? []) as unknown as Snap[]).map((s) => ({ t: Date.parse(s.at), v: pick(s) })));

  return (
    <>
      <div className="gg-filters">
        <Segmented
          label="Time range"
          value={hours}
          onChange={(v) => setParams({ hours: v })}
          options={[
            { value: 6, label: "6 h" },
            { value: 24, label: "24 h" },
            { value: 168, label: "7 days" },
            { value: 720, label: "30 days" },
          ]}
        />
      </div>
      <Panel title="Stress over time" note="one snapshot per minute">
        <QueryState q={hbf} empty={(d) => d.rows.length === 0}>
          {(d) => (
            <ChartOrTable
              title="Hbf stress index (0-10)"
              chart={<LineChart label="Hbf stress index over time" series={[{ name: "Hbf stress", points: series(hbf, (s) => s.score) }]} xFormat={fmt} yFormat={(v) => num(v)} yMin={0} reference={{ value: 2, label: "degraded from" }} loading={hbf.isFetching} />}
              table={
                <DataTable
                  max={60}
                  rows={[...d.rows].reverse()}
                  columns={[
                    { key: "at", label: "Time", render: (r) => dateTime(r.at) },
                    { key: "level", label: "Level", render: (r) => <StatusBadge level={String(r.level)} /> },
                    { key: "score", label: "Index", num: true, render: (r) => num(r.score) },
                  ]}
                />
              }
            />
          )}
        </QueryState>
        <QueryState q={work} empty={(d) => d.rows.length === 0}>
          {() => (
            <ChartOrTable
              title="Corridor median delay (minutes)"
              chart={
                <LineChart
                  label="Median delay in the corridor over time, both directions"
                  series={[
                    { name: "to work", points: series(work, (s) => (s.details?.trains ? Number(s.details.median_delay_min ?? 0) : null)) },
                    { name: "home", points: series(home, (s) => (s.details?.trains ? Number(s.details.median_delay_min ?? 0) : null)) },
                  ]}
                  xFormat={fmt}
                  yFormat={(v) => `${num(v)} min`}
                  yMin={0}
                  loading={work.isFetching || home.isFetching}
                />
              }
              table={
                <DataTable
                  max={60}
                  rows={[...(work.data?.rows ?? [])].reverse()}
                  columns={[
                    { key: "at", label: "Time", render: (r) => dateTime(r.at) },
                    { key: "level", label: "To work", render: (r) => <StatusBadge level={String(r.level)} /> },
                    { key: "median", label: "Median", num: true, render: (r) => num((r.details as Record<string, unknown>)?.median_delay_min) },
                    { key: "max", label: "Max", num: true, render: (r) => num((r.details as Record<string, unknown>)?.max_delay_min) },
                    { key: "trains", label: "Trains", num: true, render: (r) => num((r.details as Record<string, unknown>)?.trains) },
                  ]}
                />
              }
            />
          )}
        </QueryState>
      </Panel>
      <Replay />
    </>
  );
}
