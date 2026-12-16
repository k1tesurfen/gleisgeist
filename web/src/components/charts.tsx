// Small SVG charts. Specs: 2px lines, hairline solid grid, bars at most 24px thick with a 4px
// rounded data end and a square baseline, a crosshair with one tooltip for every series on line
// charts, a per-mark tooltip on bars and heat cells. Text uses text inks, never series colors.
import { useLayoutEffect, useRef, useState, type ReactNode } from "react";

export const SERIES = ["var(--gg-series-1)", "var(--gg-series-2)", "var(--gg-series-3)", "var(--gg-series-4)"];

function useWidth<T extends HTMLElement>(): [React.RefObject<T | null>, number] {
  const ref = useRef<T>(null);
  const [w, setW] = useState(600);
  useLayoutEffect(() => {
    if (!ref.current) return;
    const ro = new ResizeObserver((e) => setW(Math.max(200, Math.floor(e[0].contentRect.width))));
    ro.observe(ref.current);
    return () => ro.disconnect();
  }, []);
  return [ref, w];
}

function niceTicks(min: number, max: number, count = 4): number[] {
  if (!isFinite(min) || !isFinite(max)) return [0];
  if (min === max) max = min + 1;
  const span = max - min;
  const step0 = span / count;
  const mag = Math.pow(10, Math.floor(Math.log10(step0)));
  const step = [1, 2, 2.5, 5, 10].map((m) => m * mag).find((s) => span / s <= count) ?? 10 * mag;
  const out: number[] = [];
  for (let v = Math.floor(min / step) * step; v <= max + step * 0.001; v += step) out.push(Math.round(v * 1e6) / 1e6);
  return out;
}

interface Tip {
  x: number;
  y: number;
  content: ReactNode;
}

function Tooltip({ tip }: { tip: Tip | null }) {
  if (!tip) return null;
  return (
    <div className="gg-tooltip" style={{ left: tip.x, top: tip.y }}>
      {tip.content}
    </div>
  );
}

// ---------- Line chart over time ----------

export interface LineSeries {
  name: string;
  color?: string;
  points: { t: number; v: number | null }[];
}

export function LineChart({
  series,
  height = 220,
  yFormat = (v) => String(v),
  xFormat,
  yMin,
  yMax,
  reference,
  loading,
  label,
  xTicks: xTicksFixed,
  xTickFormat,
}: {
  series: LineSeries[];
  height?: number;
  yFormat?: (v: number) => string;
  xFormat: (t: number) => string;
  yMin?: number;
  yMax?: number;
  reference?: { value: number; label: string };
  loading?: boolean;
  label: string;
  /** Fixed tick positions (e.g. the few categories of a numeric axis); default: evenly spaced. */
  xTicks?: number[];
  /** Short format for tick labels; default: xFormat (which the tooltip always uses). */
  xTickFormat?: (t: number) => string;
}) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const [hover, setHover] = useState<number | null>(null);
  const m = { top: 12, right: 16, bottom: 26, left: 44 };
  const w = width - m.left - m.right;
  const h = height - m.top - m.bottom;

  const ts = Array.from(new Set(series.flatMap((s) => s.points.map((p) => p.t)))).sort((a, b) => a - b);
  const vals = series.flatMap((s) => s.points.map((p) => p.v).filter((v): v is number => v !== null));
  if (ts.length === 0 || vals.length === 0) return <div className="gg-empty">No data in this range.</div>;
  const t0 = ts[0];
  const t1 = ts[ts.length - 1] === t0 ? t0 + 1 : ts[ts.length - 1];
  const lo = yMin ?? Math.min(0, ...vals);
  const hiRaw = Math.max(...vals, reference?.value ?? -Infinity);
  const yTicks = niceTicks(lo, yMax ?? hiRaw);
  const hi = yMax ?? yTicks[yTicks.length - 1];
  const x = (t: number) => m.left + ((t - t0) / (t1 - t0)) * w;
  const y = (v: number) => m.top + h - ((v - lo) / (hi - lo || 1)) * h;

  const xTickCount = Math.max(2, Math.floor(w / 110));
  const xTicks = xTicksFixed ?? Array.from({ length: xTickCount }, (_, i) => t0 + ((t1 - t0) * i) / (xTickCount - 1));
  const tickLabel = xTickFormat ?? xFormat;

  const paths = series.map((s) => {
    let d = "";
    let pen = false;
    for (const p of s.points) {
      if (p.v === null) {
        pen = false;
        continue;
      }
      d += `${pen ? "L" : "M"}${x(p.t).toFixed(1)},${y(p.v).toFixed(1)}`;
      pen = true;
    }
    return d;
  });

  const onMove = (e: React.PointerEvent<SVGRectElement>) => {
    const r = (e.currentTarget as SVGRectElement).getBoundingClientRect();
    const t = t0 + ((e.clientX - r.left) / r.width) * (t1 - t0);
    let best = 0;
    for (let i = 1; i < ts.length; i++) if (Math.abs(ts[i] - t) < Math.abs(ts[best] - t)) best = i;
    setHover(ts[best]);
  };

  let tip: Tip | null = null;
  if (hover !== null) {
    tip = {
      x: x(hover),
      y: m.top + 4,
      content: (
        <div>
          <div className="gg-muted">{xFormat(hover)}</div>
          {series.map((s, i) => {
            const p = s.points.find((pp) => pp.t === hover);
            return (
              <div key={s.name}>
                <span className="gg-key" style={{ background: s.color ?? SERIES[i] }} />
                <strong>{p && p.v !== null ? yFormat(p.v) : "no data"}</strong> <span className="gg-muted">{s.name}</span>
              </div>
            );
          })}
        </div>
      ),
    };
  }

  return (
    <div className="gg-chart" ref={ref} data-loading={loading ? "true" : undefined}>
      {series.length > 1 && (
        <div className="gg-legend" style={{ marginBottom: 6 }}>
          {series.map((s, i) => (
            <span key={s.name} style={{ ["--key" as string]: s.color ?? SERIES[i] }}>
              {s.name}
            </span>
          ))}
        </div>
      )}
      <svg width={width} height={height} role="img" aria-label={label}>
        {yTicks.map((v) => (
          <g key={v}>
            <line x1={m.left} x2={m.left + w} y1={y(v)} y2={y(v)} stroke="var(--gg-grid)" strokeWidth="1" />
            <text className="gg-axis-label" x={m.left - 8} y={y(v) + 4} textAnchor="end">
              {yFormat(v)}
            </text>
          </g>
        ))}
        <line x1={m.left} x2={m.left + w} y1={y(lo)} y2={y(lo)} stroke="var(--gg-axis)" strokeWidth="1" />
        {xTicks.map((t, i) => (
          <text key={i} className="gg-axis-label" x={x(t)} y={height - 6} textAnchor={i === 0 ? "start" : i === xTicks.length - 1 ? "end" : "middle"}>
            {tickLabel(t)}
          </text>
        ))}
        {reference && (
          <g>
            <line x1={m.left} x2={m.left + w} y1={y(reference.value)} y2={y(reference.value)} stroke="var(--gg-ink-2)" strokeWidth="1.5" strokeDasharray="6 4" />
            <text className="gg-axis-label" x={m.left + w} y={y(reference.value) - 5} textAnchor="end">
              {reference.label} {yFormat(reference.value)}
            </text>
          </g>
        )}
        {series.length === 1 && paths[0] && (
          <path d={`${paths[0]}L${x(series[0].points[series[0].points.length - 1].t)},${y(lo)}L${x(series[0].points[0].t)},${y(lo)}Z`} fill={series[0].color ?? SERIES[0]} opacity="0.1" />
        )}
        {paths.map((d, i) => (
          <path key={i} d={d} fill="none" stroke={series[i].color ?? SERIES[i]} strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" />
        ))}
        {hover !== null && (
          <g>
            <line x1={x(hover)} x2={x(hover)} y1={m.top} y2={m.top + h} stroke="var(--gg-axis)" strokeWidth="1" />
            {series.map((s, i) => {
              const p = s.points.find((pp) => pp.t === hover);
              return p && p.v !== null ? <circle key={i} cx={x(hover)} cy={y(p.v)} r="4" fill={s.color ?? SERIES[i]} stroke="#fff" strokeWidth="2" /> : null;
            })}
          </g>
        )}
        <rect x={m.left} y={m.top} width={w} height={h} fill="transparent" onPointerMove={onMove} onPointerLeave={() => setHover(null)} />
      </svg>
      <Tooltip tip={tip} />
    </div>
  );
}

// ---------- Horizontal ranked bars ----------

export interface Bar {
  label: string;
  value: number;
  tip?: ReactNode;
}

export function BarList({ bars, format = (v) => String(v), label, labelWidth = 220 }: { bars: Bar[]; format?: (v: number) => string; label: string; labelWidth?: number }) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const [tip, setTip] = useState<Tip | null>(null);
  if (bars.length === 0) return <div className="gg-empty">No data.</div>;
  const rowH = 30;
  const thick = 14;
  const lw = Math.min(labelWidth, width * 0.45);
  const valueW = 56;
  const plotW = Math.max(40, width - lw - valueW);
  const max = Math.max(...bars.map((b) => b.value), 0) || 1;
  const height = bars.length * rowH;
  return (
    <div className="gg-chart" ref={ref}>
      <svg width={width} height={height} role="img" aria-label={label}>
        <line x1={lw} x2={lw} y1={0} y2={height} stroke="var(--gg-axis)" strokeWidth="1" />
        {bars.map((b, i) => {
          const bw = Math.max(0, (b.value / max) * plotW);
          const y0 = i * rowH + (rowH - thick) / 2;
          const r = Math.min(4, bw);
          return (
            <g
              key={b.label + i}
              tabIndex={0}
              onPointerMove={() => setTip({ x: lw + bw / 2, y: y0, content: b.tip ?? <strong>{format(b.value)}</strong> })}
              onPointerLeave={() => setTip(null)}
              onFocus={() => setTip({ x: lw + bw / 2, y: y0, content: b.tip ?? <strong>{format(b.value)}</strong> })}
              onBlur={() => setTip(null)}
            >
              <rect x={0} y={i * rowH} width={width} height={rowH} fill="transparent" />
              <text className="gg-axis-label" x={lw - 10} y={i * rowH + rowH / 2 + 4} textAnchor="end" style={{ fill: "var(--gg-ink)", fontSize: 12 }}>
                {b.label.length > 34 ? b.label.slice(0, 33) + "..." : b.label}
              </text>
              {bw > 0 && <path d={`M${lw},${y0}h${bw - r}a${r},${r} 0 0 1 ${r},${r}v${thick - 2 * r}a${r},${r} 0 0 1 -${r},${r}h-${bw - r}z`} fill="var(--gg-series-1)" />}
              <text className="gg-axis-label" x={lw + bw + 8} y={i * rowH + rowH / 2 + 4} style={{ fill: "var(--gg-ink)" }}>
                {format(b.value)}
              </text>
            </g>
          );
        })}
      </svg>
      <Tooltip tip={tip} />
    </div>
  );
}

// ---------- Columns (few categories) ----------

export function Columns({ bars, format = (v) => String(v), label, height = 200 }: { bars: Bar[]; format?: (v: number) => string; label: string; height?: number }) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const [tip, setTip] = useState<Tip | null>(null);
  if (bars.length === 0) return <div className="gg-empty">No data.</div>;
  const m = { top: 20, bottom: 24 };
  const h = height - m.top - m.bottom;
  const slot = width / bars.length;
  const thick = Math.min(24, slot * 0.6);
  const max = Math.max(...bars.map((b) => b.value), 0) || 1;
  const base = m.top + h;
  return (
    <div className="gg-chart" ref={ref}>
      <svg width={width} height={height} role="img" aria-label={label}>
        <line x1={0} x2={width} y1={base} y2={base} stroke="var(--gg-axis)" strokeWidth="1" />
        {bars.map((b, i) => {
          const bh = Math.max(0, (b.value / max) * h);
          const cx = slot * i + slot / 2;
          const x0 = cx - thick / 2;
          const r = Math.min(4, bh);
          const show = () => setTip({ x: cx, y: base - bh, content: b.tip ?? <strong>{format(b.value)}</strong> });
          return (
            <g key={b.label + i} tabIndex={0} onPointerMove={show} onPointerLeave={() => setTip(null)} onFocus={show} onBlur={() => setTip(null)}>
              <rect x={slot * i} y={m.top} width={slot} height={h} fill="transparent" />
              {bh > 0 && <path d={`M${x0},${base}v-${bh - r}a${r},${r} 0 0 1 ${r},-${r}h${thick - 2 * r}a${r},${r} 0 0 1 ${r},${r}v${bh - r}z`} fill="var(--gg-series-1)" />}
              <text className="gg-axis-label" x={cx} y={base - bh - 6} textAnchor="middle" style={{ fill: "var(--gg-ink)" }}>
                {format(b.value)}
              </text>
              <text className="gg-axis-label" x={cx} y={height - 6} textAnchor="middle">
                {b.label}
              </text>
            </g>
          );
        })}
      </svg>
      <Tooltip tip={tip} />
    </div>
  );
}

// ---------- Heatmap (rows x 24 hours), one-hue sequential ramp ----------

const RAMP = ["#cce3fd", "#9dc8f7", "#6aabf1", "#338ced", "#2370cd", "#1757ac", "#0e3d7e"];

function rampColor(share: number): string {
  const i = Math.min(RAMP.length - 1, Math.max(0, Math.floor(share * RAMP.length)));
  return RAMP[i];
}

export function Heatmap({
  rows,
  cols,
  value,
  format,
  tip,
  label,
  legend,
}: {
  rows: string[];
  cols: number[];
  value: (row: string, col: number) => number | null;
  format: (v: number) => string;
  tip: (row: string, col: number) => ReactNode;
  label: string;
  legend: string;
}) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const [hover, setHover] = useState<Tip | null>(null);
  const lw = 70;
  const cell = Math.max(10, Math.min(34, (width - lw) / cols.length));
  const rowH = 24;
  const all = rows.flatMap((r) => cols.map((c) => value(r, c))).filter((v): v is number => v !== null);
  const max = Math.max(...all, 0) || 1;
  const height = rows.length * rowH + 22;
  return (
    <div className="gg-chart" ref={ref}>
      <div className="gg-legend-ramp" style={{ marginBottom: 8 }}>
        {legend}: 0 <i style={{ background: `linear-gradient(90deg, ${RAMP.join(",")})` }} /> {format(max)}
      </div>
      <svg width={width} height={height} role="img" aria-label={label}>
        {rows.map((r, ri) => (
          <g key={r}>
            <text className="gg-axis-label" x={lw - 8} y={ri * rowH + rowH / 2 + 4} textAnchor="end" style={{ fill: "var(--gg-ink)", fontSize: 12 }}>
              {r}
            </text>
            {cols.map((c, ci) => {
              const v = value(r, c);
              const x0 = lw + ci * cell;
              const show = () => setHover({ x: x0 + cell / 2, y: ri * rowH, content: tip(r, c) });
              return (
                <rect
                  key={c}
                  x={x0 + 1}
                  y={ri * rowH + 1}
                  width={cell - 2}
                  height={rowH - 2}
                  rx="3"
                  fill={v === null ? "var(--gg-gray-20)" : rampColor(v / max)}
                  tabIndex={v === null ? undefined : 0}
                  onPointerMove={show}
                  onPointerLeave={() => setHover(null)}
                  onFocus={show}
                  onBlur={() => setHover(null)}
                />
              );
            })}
          </g>
        ))}
        {cols.map((c, ci) =>
          ci % (cell < 18 ? 3 : 2) === 0 ? (
            <text key={c} className="gg-axis-label" x={lw + ci * cell + cell / 2} y={rows.length * rowH + 16} textAnchor="middle">
              {String(c).padStart(2, "0")}
            </text>
          ) : null,
        )}
      </svg>
      <Tooltip tip={hover} />
    </div>
  );
}
