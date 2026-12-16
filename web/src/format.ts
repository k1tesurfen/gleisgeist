// Formatting. Times are shown in the commute's time zone, whatever the browser's is.
const TZ = "Europe/Berlin";

const timeFmt = new Intl.DateTimeFormat("de-DE", { timeZone: TZ, hour: "2-digit", minute: "2-digit" });
const dateFmt = new Intl.DateTimeFormat("de-DE", { timeZone: TZ, weekday: "short", day: "2-digit", month: "2-digit" });
const dateTimeFmt = new Intl.DateTimeFormat("de-DE", {
  timeZone: TZ,
  day: "2-digit",
  month: "2-digit",
  hour: "2-digit",
  minute: "2-digit",
});

function toDate(v: unknown): Date | null {
  if (v instanceof Date) return v;
  if (typeof v === "string" || typeof v === "number") {
    const d = new Date(v);
    return isNaN(d.getTime()) || d.getUTCFullYear() < 1900 ? null : d;
  }
  return null;
}

export const clock = (v: unknown) => {
  const d = toDate(v);
  return d ? timeFmt.format(d) : "";
};
export const day = (v: unknown) => {
  const d = toDate(v);
  return d ? dateFmt.format(d) : "";
};
export const dateTime = (v: unknown) => {
  const d = toDate(v);
  return d ? dateTimeFmt.format(d) : "";
};

export function minutesBetween(a: unknown, b: unknown): number | null {
  const x = toDate(a);
  const y = toDate(b);
  if (!x || !y) return null;
  return Math.round((y.getTime() - x.getTime()) / 60000);
}

export function signed(n: number | null | undefined): string {
  if (n === null || n === undefined || Number.isNaN(n)) return "";
  return n > 0 ? `+${n}` : String(n);
}

export function num(v: unknown, digits = 1): string {
  if (v === null || v === undefined || v === "") return "";
  const n = Number(v);
  if (Number.isNaN(n)) return String(v);
  return n.toLocaleString("en-US", { maximumFractionDigits: digits });
}

export function pct(v: unknown): string {
  if (v === null || v === undefined) return "";
  const n = Number(v);
  return Number.isNaN(n) ? "" : `${Math.round(n * 100)}%`;
}

export function text(v: unknown): string {
  if (v === null || v === undefined) return "";
  if (Array.isArray(v)) return v.map(text).join(", ");
  if (typeof v === "object") return JSON.stringify(v);
  return String(v);
}

export const directionLabel: Record<string, string> = { to_work: "to work", to_home: "home" };

export const TYPE_LABEL: Record<string, string> = {
  REGIONAL_TRAIN: "Regional",
  CITY_TRAIN: "S-Bahn",
  STADTBAHN: "Stadtbahn",
  BUS: "Bus",
  LONG_DISTANCE: "Long distance",
  HIGH_SPEED_TRAIN: "ICE",
  INTERCITY_TRAIN: "IC",
};
