// A minimal hash router: #/live, #/journey/<id>?x=y. Hash routing needs no server cooperation
// and keeps every view bookmarkable.
import { useSyncExternalStore } from "react";

export interface Route {
  page: string;
  arg: string;
  params: URLSearchParams;
}

function parse(): Route {
  const raw = window.location.hash.replace(/^#\/?/, "");
  const [path, query = ""] = raw.split("?", 2);
  const [page, ...rest] = path.split("/");
  return { page: page || "live", arg: decodeURIComponent(rest.join("/")), params: new URLSearchParams(query) };
}

let current = parse();
const listeners = new Set<() => void>();
window.addEventListener("hashchange", () => {
  current = parse();
  listeners.forEach((l) => l());
});

export function useRoute(): Route {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => current,
  );
}

export function href(page: string, arg?: string, params?: Record<string, string | number | undefined>): string {
  let h = `#/${page}`;
  if (arg) h += `/${encodeURIComponent(arg)}`;
  if (params) {
    const p = new URLSearchParams();
    for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== "") p.set(k, String(v));
    const s = p.toString();
    if (s) h += `?${s}`;
  }
  return h;
}

// setParams replaces the query part of the current route (keeps page and arg).
export function setParams(params: Record<string, string | number | undefined>): void {
  const r = current;
  const merged: Record<string, string> = {};
  r.params.forEach((v, k) => (merged[k] = v));
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === "") delete merged[k];
    else merged[k] = String(v);
  }
  window.location.hash = href(r.page, r.arg || undefined, merged);
}
