// Thin client for the Gleisgeist API. Types come from api/openapi.yaml (npm run types).
import type { components } from "./schema";

type S = components["schemas"];
export type Level = S["Level"];
export type Pulse = S["Pulse"];
export type Situation = S["Situation"];
export type Corridor = S["Corridor"];
export type Event = S["Event"];
export type Journey = S["Journey"];
export type Station = S["Station"];
export type Plan = S["Plan"];
export type Option = S["Option"];
export type Leg = S["Leg"];
export type UserEvent = S["UserEvent"];
export type Walk = S["Walk"];
export type WalkMeasurement = S["WalkMeasurement"];

export type Row = Record<string, unknown>;
export interface Rows {
  rows: Row[];
  [key: string]: unknown;
}

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

const BASE = "/api/v1";

export function qs(params: Record<string, string | number | boolean | undefined | null>): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === null || v === "" || v === false) continue;
    p.set(k, v === true ? "1" : String(v));
  }
  const s = p.toString();
  return s ? `?${s}` : "";
}

async function handle<T>(res: Response): Promise<T> {
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try {
      const body = await res.json();
      if (body && typeof body.error === "string") msg = body.error;
    } catch {
      // not JSON
    }
    throw new ApiError(res.status, msg);
  }
  return (await res.json()) as T;
}

export async function get<T>(path: string, signal?: AbortSignal): Promise<T> {
  return handle<T>(await fetch(BASE + path, { signal, headers: { Accept: "application/json" } }));
}

export async function post<T>(path: string, body: unknown): Promise<T> {
  return handle<T>(
    await fetch(BASE + path, {
      method: "POST",
      headers: { "Content-Type": "application/json", Accept: "application/json" },
      body: JSON.stringify(body),
    }),
  );
}

export async function del(path: string): Promise<void> {
  const res = await fetch(BASE + path, { method: "DELETE", headers: { Accept: "application/json" } });
  if (!res.ok && res.status !== 204) await handle<unknown>(res);
}

// --- Loosely typed endpoints (not fully described in the contract) ---

export interface StationsResponse {
  home: string;
  work: string;
  stations: Station[];
}

export interface Board {
  station: string;
  kind: string;
  from: string;
  events: Event[];
}

export interface JourneyResponse {
  journey: Journey;
  stops: Row[];
  history: Row[];
}

export interface Advice {
  plan: Plan;
  situation: Pulse;
}

export interface Health {
  status: string;
  version: string;
  failing_jobs: number;
  sources: Row[];
  jobs: {
    job: string;
    interval: string;
    boosted: boolean;
    consecutive_failures: number;
    last_success?: string;
    last_error?: string;
  }[];
}

export interface WalksResponse {
  items: Walk[];
  measurements: WalkMeasurement[];
  median_of_last: number;
}
