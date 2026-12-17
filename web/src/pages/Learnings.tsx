import { useQuery } from "@tanstack/react-query";
import { get, qs, type Rows, type Row } from "../api/client";
import { BarList, Columns, Heatmap, LineChart, SERIES } from "../components/charts";
import { Card, ChartOrTable, DataTable, Panel, QueryState, Segmented, StatTile } from "../components/ui";
import { num, pct, text, TYPE_LABEL } from "../format";
import { setParams, useRoute } from "../router";
import { useStations } from "../stations";

const WEEKDAYS = ["", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];

function useStats(name: string, params: Record<string, string | number | undefined>) {
  return useQuery({
    queryKey: ["stats", name, params],
    queryFn: ({ signal }) => get<Rows>(`/stats/${name}` + qs(params), signal),
    placeholderData: (prev) => prev,
    staleTime: 300_000,
  });
}

const n = (v: unknown) => (v === null || v === undefined ? null : Number(v));

export function Learnings() {
  const route = useRoute();
  const stations = useStations();
  const days = Number(route.params.get("days") || 30);
  const station = route.params.get("station") || stations.data?.home || "nuertingen";
  const kind = route.params.get("kind") || "D";
  const type = route.params.get("type") || "REGIONAL_TRAIN";

  const hours = route.params.get("hours") || "window";
  const commuteWork = useStats("commute", { direction: "to_work", hours, days });
  const commuteHome = useStats("commute", { direction: "to_home", hours, days });
  const reliability = useStats("reliability", { station, kind, type, days });
  const weekdays = useStats("weekdays", { station, kind, type, days });
  const causes = useStats("causes", { days });
  const forecast = useStats("forecast", { days });
  const segments = useStats("segments", { days });
  const dice = useStats("dice", { days });

  return (
    <>
      <div className="gg-filters">
        <Segmented
          label="Time range"
          value={days}
          onChange={(v) => setParams({ days: v })}
          options={[
            { value: 7, label: "7 days" },
            { value: 30, label: "30 days" },
            { value: 90, label: "90 days" },
            { value: 365, label: "1 year" },
          ]}
        />
        <label>
          Station
          <select className="gg-select" value={station} onChange={(e) => setParams({ station: e.target.value })}>
            {(stations.data?.stations ?? []).map((s) => (
              <option key={s.key} value={s.key}>
                {s.name}
              </option>
            ))}
          </select>
        </label>
        <Segmented
          label="Kind"
          value={kind}
          onChange={(v) => setParams({ kind: v })}
          options={[
            { value: "D", label: "Departures" },
            { value: "A", label: "Arrivals" },
          ]}
        />
        <Segmented
          label="Type"
          value={type}
          onChange={(v) => setParams({ type: v })}
          options={[
            { value: "REGIONAL_TRAIN", label: "Regional" },
            { value: "CITY_TRAIN", label: "S-Bahn" },
            { value: "STADTBAHN", label: "Stadtbahn" },
          ]}
        />
      </div>

      <Panel
        title="Which weekday is best for my commute?"
        note="your trains between home and Stuttgart Hbf; the delay you arrive with, never below zero; a cancelled train counts with the next one that ran"
      >
        <div className="gg-filters">
          <Segmented
            label="Hours"
            value={hours}
            onChange={(v) => setParams({ hours: v === "window" ? undefined : v })}
            options={[
              { value: "window", label: "My travel windows" },
              { value: "all", label: "All day, every day" },
            ]}
          />
        </div>
        <div className="gg-grid gg-grid-wide">
          <CommuteWeekdays title="To work" q={commuteWork} />
          <CommuteWeekdays title="Home" q={commuteHome} />
        </div>
      </Panel>

      <Panel title="When is it reliable?" note="completed stops with an actual time; station, kind and type from the filters">
        <QueryState q={reliability} empty={(d) => d.rows.length === 0}>
          {(d) => {
            const lines = [...new Set(d.rows.map((r) => String(r.line)))].sort();
            const hours = [...new Set(d.rows.map((r) => Number(r.hour)))].sort((a, b) => a - b);
            const cols = hours.length ? Array.from({ length: hours[hours.length - 1] - hours[0] + 1 }, (_, i) => hours[0] + i) : [];
            const cell = (line: string, hour: number) => d.rows.find((r) => r.line === line && Number(r.hour) === hour);
            return (
              <ChartOrTable
                title="Share of late departures (5+ min) by line and hour"
                chart={
                  <Heatmap
                    label="Late share by line and hour of day"
                    legend="Late share"
                    rows={lines}
                    cols={cols}
                    value={(l, h) => n(cell(l, h)?.late_share)}
                    format={(v) => pct(v)}
                    tip={(l, h) => {
                      const r = cell(l, h);
                      if (!r) return <span className="gg-muted">{l}, {h}:00: no data</span>;
                      return (
                        <div>
                          <strong>{pct(r.late_share)} late</strong> <span className="gg-muted">{l}, {String(h).padStart(2, "0")}:00</span>
                          <div className="gg-muted">
                            {text(r.events)} runs, median {num(r.p50_min)} min, 90% within {num(r.p90_min)} min, {text(r.cancelled)} cancelled
                          </div>
                        </div>
                      );
                    }}
                  />
                }
                table={
                  <DataTable
                    rows={d.rows}
                    columns={[
                      { key: "line", label: "Line" },
                      { key: "hour", label: "Hour", num: true },
                      { key: "events", label: "Runs", num: true },
                      { key: "late_share", label: "Late", num: true, render: (r) => pct(r.late_share) },
                      { key: "avg_delay_min", label: "Avg min", num: true, render: (r) => num(r.avg_delay_min) },
                      { key: "p50_min", label: "Median", num: true, render: (r) => num(r.p50_min) },
                      { key: "p90_min", label: "P90", num: true, render: (r) => num(r.p90_min) },
                      { key: "cancelled", label: "Cancelled", num: true },
                    ]}
                  />
                }
              />
            );
          }}
        </QueryState>
        <QueryState q={weekdays} empty={(d) => d.rows.length === 0}>
          {(d) => {
            const rows = [...d.rows].sort((a, b) => Number(a.weekday) - Number(b.weekday));
            return (
              <ChartOrTable
                title="All trains at this station by weekday"
                chart={
                  <Columns
                    label="Average delay in minutes by weekday, all trains at the station"
                    format={(v) => `${num(v)} min`}
                    bars={rows.map((r) => ({
                      label: WEEKDAYS[Number(r.weekday)],
                      value: n(r.avg_delay_min) ?? 0,
                      tip: (
                        <div>
                          <strong>{num(r.avg_delay_min)} min</strong> <span className="gg-muted">{WEEKDAYS[Number(r.weekday)]}</span>
                          <div className="gg-muted">
                            {pct(r.late_share)} late, 90% within {num(r.p90_min)} min, {text(r.cancelled)} cancelled, {text(r.days)} days
                          </div>
                        </div>
                      ),
                    }))}
                  />
                }
                table={
                  <DataTable
                    rows={rows}
                    columns={[
                      { key: "weekday", label: "Day", render: (r) => WEEKDAYS[Number(r.weekday)] },
                      { key: "days", label: "Days", num: true },
                      { key: "events", label: "Runs", num: true },
                      { key: "avg_delay_min", label: "Avg min", num: true, render: (r) => num(r.avg_delay_min) },
                      { key: "p90_min", label: "P90", num: true, render: (r) => num(r.p90_min) },
                      { key: "late_share", label: "Late", num: true, render: (r) => pct(r.late_share) },
                      { key: "cancelled", label: "Cancelled", num: true },
                    ]}
                  />
                }
              />
            );
          }}
        </QueryState>
      </Panel>

      <Panel title="What the stated reasons mean" note="all trains in scope">
        <div className="gg-grid gg-grid-wide">
          <QueryState q={causes} empty={(d) => d.rows.length === 0}>
            {(d) => {
              const rows = [...d.rows].filter((r) => Number(r.events) >= 3).sort((a, b) => (n(b.avg_final_delay_min) ?? 0) - (n(a.avg_final_delay_min) ?? 0));
              return (
                <ChartOrTable
                  title="Average final delay per reason"
                  chart={
                    <BarList
                      label="Average final delay per stated reason"
                      format={(v) => `${num(v)} min`}
                      bars={rows.map((r) => ({
                        label: text(r.text) || `code ${text(r.code)}`,
                        value: n(r.avg_final_delay_min) ?? 0,
                        tip: (
                          <div>
                            <strong>{num(r.avg_final_delay_min)} min</strong> <span className="gg-muted">code {text(r.code)}</span>
                            <div className="gg-muted">
                              {text(r.journeys)} trains, 90% within {num(r.p90_min)} min, {text(r.cancelled)} cancelled
                            </div>
                          </div>
                        ),
                      }))}
                    />
                  }
                  table={
                    <DataTable
                      rows={d.rows}
                      columns={[
                        { key: "code", label: "Code", num: true },
                        { key: "text", label: "Reason" },
                        { key: "journeys", label: "Trains", num: true },
                        { key: "avg_final_delay_min", label: "Avg min", num: true, render: (r) => num(r.avg_final_delay_min) },
                        { key: "p90_min", label: "P90", num: true, render: (r) => num(r.p90_min) },
                        { key: "cancelled", label: "Cancelled", num: true },
                        { key: "operators", label: "Operators", render: (r) => text(r.operators) },
                      ]}
                    />
                  }
                />
              );
            }}
          </QueryState>
          <QueryState q={dice} empty={(d) => d.rows.length === 0}>
            {(d) => {
              const total = d.rows.reduce((a, r) => a + Number(r.journeys_with_reason ?? 0), 0);
              const changed = d.rows.reduce((a, r) => a + Number(r.changed_reason ?? 0), 0);
              return (
                <Card title="Do trains keep their reason?">
                  <StatTile hero label="Trains whose stated reason changed" value={pct(total ? changed / total : 0)} note={`${changed} of ${total} trains with a reason`} />
                  <DataTable
                    rows={d.rows}
                    columns={[
                      { key: "operator", label: "Operator" },
                      { key: "journeys_with_reason", label: "With reason", num: true },
                      { key: "changed_reason", label: "Changed", num: true },
                      { key: "share_changed", label: "Share", num: true, render: (r) => pct(r.share_changed) },
                    ]}
                  />
                </Card>
              );
            }}
          </QueryState>
        </div>
      </Panel>

      <Panel title="How good are the forecasts?" note="expected minus actual time; negative means the train came later than announced">
        <QueryState q={forecast} empty={(d) => d.rows.length === 0}>
          {(d) => {
            const groups = new Map<string, Row[]>();
            for (const r of d.rows) {
              const k = `${TYPE_LABEL[String(r.type)] ?? r.type}, ${r.operator}`;
              groups.set(k, [...(groups.get(k) ?? []), r]);
            }
            const top = [...groups.entries()].sort((a, b) => b[1].reduce((s, r) => s + Number(r.events), 0) - a[1].reduce((s, r) => s + Number(r.events), 0)).slice(0, SERIES.length);
            return (
              <ChartOrTable
                title="Mean absolute forecast error by how far ahead"
                chart={
                  <LineChart
                    label="Mean absolute forecast error by forecast horizon"
                    series={top.map(([name, rows]) => ({
                      name,
                      points: rows.map((r) => ({ t: Number(r.horizon_min), v: n(r.mean_abs_error_min) })).sort((a, b) => a.t - b.t),
                    }))}
                    xFormat={(t) => `${t} min ahead`}
                    xTicks={[...new Set(d.rows.map((r) => Number(r.horizon_min)))].sort((a, b) => a - b)}
                    xTickFormat={(t) => `${t} min`}
                    yFormat={(v) => `${num(v)} min`}
                    yMin={0}
                    height={220}
                  />
                }
                table={
                  <DataTable
                    rows={d.rows}
                    columns={[
                      { key: "type", label: "Type", render: (r) => TYPE_LABEL[String(r.type)] ?? text(r.type) },
                      { key: "operator", label: "Operator" },
                      { key: "horizon_min", label: "Ahead", num: true, render: (r) => `${text(r.horizon_min)} min` },
                      { key: "events", label: "Stops", num: true },
                      { key: "mean_abs_error_min", label: "Mean abs error", num: true, render: (r) => num(r.mean_abs_error_min) },
                      { key: "bias_min", label: "Bias", num: true, render: (r) => num(r.bias_min) },
                      { key: "within_2min", label: "Within 2 min", num: true, render: (r) => pct(r.within_2min) },
                      { key: "too_optimistic", label: "Too optimistic", num: true, render: (r) => pct(r.too_optimistic) },
                    ]}
                  />
                }
              />
            );
          }}
        </QueryState>
      </Panel>

      <Panel title="Where delay builds up" note="average minutes gained between consecutive stations in scope; segments where trains recover time are in the table">
        <QueryState q={segments} empty={(d) => d.rows.length === 0}>
          {(d) => (
            <ChartOrTable
              title="Delay gained per segment and line"
              chart={
                <BarList
                  label="Average delay gained per segment"
                  labelWidth={320}
                  format={(v) => `${num(v)} min`}
                  bars={d.rows.filter((r) => (n(r.avg_gained_min) ?? 0) > 0).slice(0, 15).map((r) => ({
                    label: `${r.line}: ${r.from_station} to ${r.to_station}`,
                    value: n(r.avg_gained_min) ?? 0,
                    tip: (
                      <div>
                        <strong>{num(r.avg_gained_min)} min gained</strong> <span className="gg-muted">{text(r.line)}</span>
                        <div className="gg-muted">
                          {text(r.runs)} runs, 90% gain at most {num(r.p90_gained_min)} min
                        </div>
                      </div>
                    ),
                  }))}
                />
              }
              table={
                <DataTable
                  rows={d.rows}
                  columns={[
                    { key: "line", label: "Line" },
                    { key: "from_station", label: "From" },
                    { key: "to_station", label: "To" },
                    { key: "runs", label: "Runs", num: true },
                    { key: "avg_gained_min", label: "Avg gained", num: true, render: (r) => num(r.avg_gained_min) },
                    { key: "p90_gained_min", label: "P90 gained", num: true, render: (r) => num(r.p90_gained_min) },
                    { key: "avg_dep_delay_min", label: "Avg delay at start", num: true, render: (r) => num(r.avg_dep_delay_min) },
                  ]}
                />
              }
            />
          )}
        </QueryState>
      </Panel>
    </>
  );
}

function CommuteWeekdays({ title, q }: { title: string; q: ReturnType<typeof useStats> }) {
  return (
    <Card title={title}>
      <QueryState q={q} empty={(d) => d.rows.length === 0}>
        {(d) => {
          const rows = [...d.rows].sort((a, b) => Number(a.weekday) - Number(b.weekday));
          const win = d.window as { from: string; to: string } | undefined;
          const sub = win ? `departures ${win.from} to ${win.to}, weekdays` : "all departures";
          return (
            <ChartOrTable
              title={`Average delay you arrive with (${sub})`}
              chart={
                <Columns
                  label={`Average arrival delay by weekday, ${title.toLowerCase()}`}
                  format={(v) => `${num(v)} min`}
                  bars={rows.map((r) => ({
                    label: WEEKDAYS[Number(r.weekday)],
                    value: n(r.avg_delay_min) ?? 0,
                    tip: (
                      <div>
                        <strong>{num(r.avg_delay_min)} min</strong> <span className="gg-muted">{WEEKDAYS[Number(r.weekday)]}</span>
                        <div className="gg-muted">
                          median {num(r.p50_min)} min, 9 in 10 within {num(r.p90_min)} min, {pct(r.late_share)} 5+ min late
                        </div>
                        <div className="gg-muted">
                          {text(r.trains)} trains on {text(r.days)} days, {text(r.cancelled)} cancelled
                        </div>
                      </div>
                    ),
                  }))}
                />
              }
              table={
                <DataTable
                  rows={rows}
                  columns={[
                    { key: "weekday", label: "Day", render: (r) => WEEKDAYS[Number(r.weekday)] },
                    { key: "days", label: "Days", num: true },
                    { key: "trains", label: "Trains", num: true },
                    { key: "avg_delay_min", label: "Avg min", num: true, render: (r) => num(r.avg_delay_min) },
                    { key: "p50_min", label: "Median", num: true, render: (r) => num(r.p50_min) },
                    { key: "p90_min", label: "P90", num: true, render: (r) => num(r.p90_min) },
                    { key: "late_share", label: "5+ late", num: true, render: (r) => pct(r.late_share) },
                    { key: "cancelled", label: "Cancelled", num: true },
                  ]}
                />
              }
            />
          );
        }}
      </QueryState>
    </Card>
  );
}
