import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { del, get, post, type Walk, type WalkMeasurement, type WalksResponse } from "../api/client";
import { DataTable, Panel, QueryState, Segmented } from "../components/ui";
import { dateTime } from "../format";
import { useStationNames } from "../stations";

// 95 -> "1:35"
export const mss = (s: number | null | undefined) => (s === null || s === undefined ? "-" : `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`);

// Door walks share their label; the station tells them apart.
function title(w: Walk, name: (k: string) => string): string {
  if (w.kind === "door") return `${w.label}, ${name(w.station ?? "")}`;
  return w.label || w.id || "";
}

function where(w: Walk, name: (k: string) => string): string {
  if (w.kind === "door") return `your door to ${name(w.station ?? "")}`;
  if (w.kind === "footpath") return `${name(w.from ?? "")} to ${name(w.to ?? "")}`;
  const parts = [w.station ? name(w.station) : "any station"];
  if (w.platforms?.length === 2) parts.push(`platforms ${w.platforms[0].join(", ")} to ${w.platforms[1].join(", ")}`);
  if (w.same_platform) parts.push("same platform");
  return parts.join(", ");
}

function PaceCell({ eff, est, measured, count }: { eff?: number; est?: number; measured?: number | null; count?: number }) {
  return (
    <span>
      <strong>{mss(eff)}</strong>{" "}
      {measured !== null && measured !== undefined ? (
        <span className="gg-tag">measured, {count}x</span>
      ) : (
        <span className="gg-tag">estimate</span>
      )}
      {measured !== null && measured !== undefined && est !== undefined && <span className="gg-muted gg-small"> (estimate {mss(est)})</span>}
    </span>
  );
}

export function Walks() {
  const qc = useQueryClient();
  const name = useStationNames();
  const walks = useQuery({ queryKey: ["walks"], queryFn: ({ signal }) => get<WalksResponse>("/walks", signal) });

  const [walk, setWalk] = useState("");
  const [pace, setPace] = useState<"normal" | "run">("normal");
  const [seconds, setSeconds] = useState("");
  const [note, setNote] = useState("");
  const chosen = walk || walks.data?.items[0]?.id || "";
  const refresh = () => qc.invalidateQueries({ queryKey: ["walks"] });
  const add = useMutation({
    mutationFn: () => post<WalkMeasurement>(`/walks/${encodeURIComponent(chosen)}/measurements`, { pace, seconds: Number(seconds), note: note || undefined }),
    onSuccess: () => {
      setSeconds("");
      setNote("");
      refresh();
    },
  });
  const remove = useMutation({ mutationFn: (id: number) => del(`/walk-measurements/${id}`), onSuccess: refresh });

  return (
    <>
      <Panel title="Add a measurement" note="in seconds; the router uses the median of your last measurements instead of the estimate">
        <form
          className="gg-filters"
          onSubmit={(e) => {
            e.preventDefault();
            add.mutate();
          }}
        >
          <select className="gg-select" value={chosen} onChange={(e) => setWalk(e.target.value)} aria-label="Walk">
            {(walks.data?.items ?? []).map((w) => (
              <option key={w.id} value={w.id}>
                {title(w, name)}
              </option>
            ))}
          </select>
          <Segmented
            label="Pace"
            value={pace}
            onChange={setPace}
            options={[
              { value: "normal", label: "Walking" },
              { value: "run", label: "Running" },
            ]}
          />
          <input
            className="gg-input"
            style={{ width: 120 }}
            type="number"
            min={1}
            max={3599}
            required
            placeholder="seconds"
            aria-label="Seconds"
            value={seconds}
            onChange={(e) => setSeconds(e.target.value)}
          />
          <input className="gg-input" style={{ minWidth: 220 }} placeholder="note (optional)" value={note} onChange={(e) => setNote(e.target.value)} maxLength={300} />
          <button className="gg-button" type="submit" disabled={add.isPending || !chosen || !seconds}>
            Save
          </button>
          {seconds && Number(seconds) > 0 && <span className="gg-muted gg-small">{mss(Number(seconds))} min</span>}
          {add.isError && <span className="gg-error gg-small">{(add.error as Error).message}</span>}
        </form>
      </Panel>

      <Panel title="Walking and transfer times" note="what the router assumes now; transfers are minimum times between two trains at one station; door walks are measured from closing your door to standing on the platform">
        <QueryState q={walks} empty={(d) => d.items.length === 0}>
          {(d) => (
            <DataTable
              rows={d.items.map((w) => ({ w, id: w.id }))}
              columns={[
                { key: "label", label: "Walk", render: (r) => title(r.w, name) },
                { key: "where", label: "Where", render: (r) => where(r.w, name) },
                {
                  key: "normal",
                  label: "Walking",
                  render: (r) => <PaceCell eff={r.w.effective?.normal_s} est={r.w.estimate?.normal_s} measured={r.w.measured?.normal_s} count={r.w.measured?.normal_count} />,
                },
                {
                  key: "run",
                  label: "Running",
                  render: (r) => <PaceCell eff={r.w.effective?.run_s} est={r.w.estimate?.run_s} measured={r.w.measured?.run_s} count={r.w.measured?.run_count} />,
                },
              ]}
            />
          )}
        </QueryState>
      </Panel>

      <Panel title="Your measurements" note="newest first">
        <QueryState q={walks} empty={(d) => d.measurements.length === 0}>
          {(d) => {
            const label = (id?: string) => {
              const w = d.items.find((x) => x.id === id);
              return w ? title(w, name) : id || "";
            };
            return (
              <DataTable
                max={20}
                rows={d.measurements.map((m) => ({ m, id: m.id }))}
                columns={[
                  { key: "at", label: "When", render: (r) => dateTime(r.m.at) },
                  { key: "walk", label: "Walk", render: (r) => label(r.m.walk) },
                  { key: "pace", label: "Pace", render: (r) => (r.m.pace === "run" ? "running" : "walking") },
                  { key: "seconds", label: "Time", num: true, render: (r) => `${r.m.seconds} s (${mss(r.m.seconds)})` },
                  { key: "note", label: "Note", render: (r) => r.m.note ?? "" },
                  {
                    key: "del",
                    label: "",
                    render: (r) => (
                      <button className="gg-button gg-button-secondary" type="button" disabled={remove.isPending} onClick={() => r.m.id !== undefined && remove.mutate(r.m.id)}>
                        Delete
                      </button>
                    ),
                  },
                ]}
              />
            );
          }}
        </QueryState>
      </Panel>
    </>
  );
}
