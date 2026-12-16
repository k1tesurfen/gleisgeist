import { useQuery } from "@tanstack/react-query";
import { get, qs, type Board as BoardData, type Event } from "../api/client";
import { DataTable, Panel, QueryState, Segmented } from "../components/ui";
import { clock, signed, TYPE_LABEL } from "../format";
import { href, setParams, useRoute } from "../router";
import { useStations } from "../stations";

function delayOf(e: Event): number | null {
  if (e.time_type === "SCHEDULE" || !e.rt || !e.sched) return null;
  return Math.round((Date.parse(e.rt) - Date.parse(e.sched)) / 60000);
}

export function Board() {
  const route = useRoute();
  const stations = useStations();
  const station = route.params.get("station") || "stuttgart-hbf";
  const kind = route.params.get("kind") || "D";
  const type = route.params.get("type") || "";
  const minutes = Number(route.params.get("minutes") || 60);

  const board = useQuery({
    queryKey: ["board", station, kind, type, minutes],
    queryFn: ({ signal }) => get<BoardData>("/departures" + qs({ station, kind, type, minutes }), signal),
    refetchInterval: 30_000,
    placeholderData: (prev) => prev,
  });

  return (
    <>
      <div className="gg-filters">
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
            { value: "", label: "All" },
            { value: "REGIONAL_TRAIN", label: "Regional" },
            { value: "CITY_TRAIN", label: "S-Bahn" },
            { value: "STADTBAHN", label: "Stadtbahn" },
            { value: "BUS", label: "Bus" },
          ]}
        />
        <Segmented
          label="Time span"
          value={minutes}
          onChange={(v) => setParams({ minutes: v })}
          options={[
            { value: 30, label: "30 min" },
            { value: 60, label: "1 h" },
            { value: 180, label: "3 h" },
          ]}
        />
      </div>
      <Panel title={kind === "A" ? "Arrivals" : "Departures"} note={board.data ? `${board.data.events.length} entries from ${clock(board.data.from)}` : undefined}>
        <QueryState q={board} empty={(b) => b.events.length === 0}>
          {(b) => (
            <DataTable
              rows={b.events as Record<string, unknown>[]}
              rowClass={(r) => ((r as Event).cancelled ? "gg-cancelled" : undefined)}
              columns={[
                { key: "sched", label: "Planned", render: (r) => clock((r as Event).sched) },
                { key: "rt", label: "Expected", render: (r) => clock((r as Event).rt) },
                {
                  key: "delay",
                  label: "Delay",
                  num: true,
                  render: (r) => {
                    const d = delayOf(r as Event);
                    return d === null ? <span className="gg-muted">plan</span> : <span className={d >= 10 ? "gg-delay-late" : d >= 3 ? "gg-delay-some" : undefined}>{signed(d)}</span>;
                  },
                },
                {
                  key: "line",
                  label: "Line",
                  render: (r) => (
                    <a href={href("journey", (r as Event).journey_id)}>
                      <strong>{(r as Event).line}</strong>
                    </a>
                  ),
                },
                { key: "type", label: "Type", render: (r) => TYPE_LABEL[(r as Event).type ?? ""] ?? (r as Event).type },
                { key: "operator", label: "Operator" },
                { key: "platform", label: "Platform" },
                {
                  key: "info",
                  label: "Info",
                  render: (r) => {
                    const e = r as Event;
                    if (e.cancelled) return <strong className="gg-keep">cancelled</strong>;
                    return e.cause_codes?.length ? <span className="gg-muted">reason codes {e.cause_codes.join(", ")}</span> : null;
                  },
                },
              ]}
            />
          )}
        </QueryState>
      </Panel>
    </>
  );
}
