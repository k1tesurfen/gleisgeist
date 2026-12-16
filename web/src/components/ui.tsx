import { useState, type ReactNode } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import type { Level } from "../api/client";

// ---------- Status (icon + label, never color alone) ----------

const LEVEL_COLOR: Record<string, string> = {
  ok: "var(--gg-good)",
  degraded: "var(--gg-warning)",
  broken: "var(--gg-critical)",
  unknown: "var(--gg-neutral)",
};

function LevelIcon({ level }: { level: string }) {
  const c = LEVEL_COLOR[level] ?? LEVEL_COLOR.unknown;
  switch (level) {
    case "ok":
      return (
        <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
          <circle cx="8" cy="8" r="8" fill={c} />
          <path d="M4.5 8.2l2.3 2.3 4.7-4.8" fill="none" stroke="#fff" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      );
    case "degraded":
      return (
        <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
          <path d="M8 1l7.3 13H.7z" fill={c} strokeLinejoin="round" />
          <path d="M8 6v3.6" stroke="#0b0b0b" strokeWidth="1.6" strokeLinecap="round" />
          <circle cx="8" cy="11.8" r="0.95" fill="#0b0b0b" />
        </svg>
      );
    case "broken":
      return (
        <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
          <rect width="16" height="16" rx="4" fill={c} />
          <path d="M5 5l6 6M11 5l-6 6" stroke="#fff" strokeWidth="1.8" strokeLinecap="round" />
        </svg>
      );
    default:
      return (
        <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
          <circle cx="8" cy="8" r="7" fill="none" stroke={c} strokeWidth="2" />
          <path d="M5 8h6" stroke={c} strokeWidth="2" strokeLinecap="round" />
        </svg>
      );
  }
}

export function StatusBadge({ level, label }: { level?: Level | string; label?: string }) {
  const l = level || "unknown";
  return (
    <span className="gg-status">
      <LevelIcon level={l} />
      {label ?? l}
    </span>
  );
}

export function Verdict({ verdict }: { verdict?: string }) {
  return (
    <span className="gg-verdict" data-verdict={verdict}>
      {verdict}
    </span>
  );
}

export function levelColor(level?: string): string {
  return LEVEL_COLOR[level || "unknown"] ?? LEVEL_COLOR.unknown;
}

// ---------- Layout ----------

export function Panel({ title, note, actions, children }: { title: ReactNode; note?: ReactNode; actions?: ReactNode; children: ReactNode }) {
  return (
    <section className="gg-panel">
      <h2>
        {title}
        {note && <small>{note}</small>}
        {actions && <span style={{ marginLeft: "auto", display: "flex", gap: 8 }}>{actions}</span>}
      </h2>
      {children}
    </section>
  );
}

export function Card({ title, actions, children, small }: { title?: ReactNode; actions?: ReactNode; children: ReactNode; small?: boolean }) {
  return (
    <div className={small ? "gg-card gg-card-small" : "gg-card"}>
      {(title || actions) && (
        <div className="gg-card-head">
          {title && <h3>{title}</h3>}
          {actions && <div>{actions}</div>}
        </div>
      )}
      {children}
    </div>
  );
}

export function StatTile({ label, value, note, hero }: { label: string; value: ReactNode; note?: ReactNode; hero?: boolean }) {
  return (
    <div className="gg-stat">
      <span className="gg-stat-label">{label}</span>
      <span className={hero ? "gg-stat-value gg-stat-hero" : "gg-stat-value"}>{value}</span>
      {note && <span className="gg-stat-note">{note}</span>}
    </div>
  );
}

// Meter for the 0-10 stress index: the fill carries severity.
export function Meter({ value, max, label }: { value: number; max: number; label: string }) {
  const share = Math.max(0, Math.min(1, value / max));
  const color = value >= 4 ? "var(--gg-critical)" : value >= 2 ? "var(--gg-warning)" : "var(--gg-good)";
  return (
    <div className="gg-meter" role="meter" aria-valuemin={0} aria-valuemax={max} aria-valuenow={value} aria-label={label}>
      <span style={{ width: `${share * 100}%`, background: color }} />
    </div>
  );
}

export function Empty({ children }: { children: ReactNode }) {
  return <div className="gg-empty">{children}</div>;
}

// QueryState renders loading and error states and the content once data is there.
// On refetch the previous content stays (React Query keeps the data).
export function QueryState<T>({ q, children, empty }: { q: UseQueryResult<T>; children: (data: T) => ReactNode; empty?: (data: T) => boolean }) {
  if (q.isPending) return <div className="gg-muted gg-small">Loading...</div>;
  if (q.isError) return <div className="gg-error gg-small">Could not load: {(q.error as Error).message}</div>;
  if (empty && empty(q.data)) return <Empty>No data yet. It appears once the collector has gathered enough.</Empty>;
  return <>{children(q.data)}</>;
}

// ---------- Controls ----------

export function Segmented<T extends string | number>({ value, options, onChange, label }: { value: T; options: { value: T; label: string }[]; onChange: (v: T) => void; label: string }) {
  return (
    <div className="gg-segmented" role="group" aria-label={label}>
      {options.map((o) => (
        <button key={String(o.value)} type="button" aria-pressed={o.value === value} onClick={() => onChange(o.value)}>
          {o.label}
        </button>
      ))}
    </div>
  );
}

// ---------- Tables ----------

export interface Column<R> {
  key: string;
  label: string;
  num?: boolean;
  render?: (row: R) => ReactNode;
}

export function DataTable<R extends Record<string, unknown>>({ rows, columns, rowClass, max }: { rows: R[]; columns: Column<R>[]; rowClass?: (r: R) => string | undefined; max?: number }) {
  const [all, setAll] = useState(false);
  const shown = max && !all ? rows.slice(0, max) : rows;
  return (
    <div className="gg-table-wrap">
      <table className="gg-table">
        <thead>
          <tr>
            {columns.map((c) => (
              <th key={c.key} className={c.num ? "num" : undefined}>
                {c.label}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {shown.map((r, i) => (
            <tr key={i} className={rowClass?.(r)}>
              {columns.map((c) => (
                <td key={c.key} className={c.num ? "num" : undefined}>
                  {c.render ? c.render(r) : String(r[c.key] ?? "")}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      {max && rows.length > max && (
        <button type="button" className="gg-button gg-button-secondary" style={{ marginTop: 10 }} onClick={() => setAll(!all)}>
          {all ? "Show fewer" : `Show all ${rows.length}`}
        </button>
      )}
    </div>
  );
}

// A chart with its table-view twin.
export function ChartOrTable({ title, chart, table, extra }: { title: ReactNode; chart: ReactNode; table: ReactNode; extra?: ReactNode }) {
  const [view, setView] = useState<"chart" | "table">("chart");
  return (
    <Card
      title={title}
      actions={
        <div className="gg-row">
          {extra}
          <Segmented
            label="View"
            value={view}
            onChange={setView}
            options={[
              { value: "chart", label: "Chart" },
              { value: "table", label: "Table" },
            ]}
          />
        </div>
      }
    >
      {view === "chart" ? chart : table}
    </Card>
  );
}
