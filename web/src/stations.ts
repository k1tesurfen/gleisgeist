import { useQuery } from "@tanstack/react-query";
import { get, type StationsResponse } from "./api/client";

export function useStations() {
  return useQuery({ queryKey: ["stations"], queryFn: ({ signal }) => get<StationsResponse>("/stations", signal), staleTime: 3_600_000 });
}

// useStationNames maps station keys to display names (falls back to the key).
export function useStationNames(): (key: string) => string {
  const q = useStations();
  const names = new Map((q.data?.stations ?? []).map((s) => [s.key ?? "", s.name ?? ""]));
  return (key: string) => names.get(key) || key;
}
