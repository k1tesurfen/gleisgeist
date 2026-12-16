import { useQuery } from "@tanstack/react-query";
import { get, type Health } from "../api/client";
import { Card, DataTable, Panel, QueryState, StatTile, StatusBadge } from "../components/ui";
import { dateTime, num, text } from "../format";

export function HealthPage() {
  const q = useQuery({ queryKey: ["health"], queryFn: ({ signal }) => get<Health>("/health", signal), refetchInterval: 30_000 });
  return (
    <QueryState q={q}>
      {(h) => {
        const failing = h.jobs.filter((j) => j.consecutive_failures > 0);
        const boosted = h.jobs.filter((j) => j.boosted);
        return (
          <>
            <Panel title="Backend" note={`version ${h.version}`}>
              <div className="gg-grid">
                <Card small>
                  <StatTile label="Status" value={<StatusBadge level={h.status === "ok" ? "ok" : "degraded"} label={h.status} />} />
                </Card>
                <Card small>
                  <StatTile label="Collector jobs" value={h.jobs.length} />
                </Card>
                <Card small>
                  <StatTile label="Failing jobs" value={h.failing_jobs} />
                </Card>
                <Card small>
                  <StatTile label="In hot mode" value={boosted.length} />
                </Card>
              </div>
            </Panel>
            <Panel title="Sources" note="requests in the last hour">
              <DataTable
                rows={h.sources}
                columns={[
                  { key: "source", label: "Source" },
                  { key: "endpoint", label: "Endpoint" },
                  { key: "requests_1h", label: "Requests", num: true },
                  { key: "failed_1h", label: "Failed", num: true },
                  { key: "avg_ms", label: "Avg ms", num: true, render: (r) => num(r.avg_ms, 0) },
                  { key: "last_success", label: "Last success", render: (r) => dateTime(r.last_success) },
                ]}
              />
            </Panel>
            {failing.length > 0 && (
              <Panel title="Failing jobs">
                <DataTable
                  rows={failing as unknown as Record<string, unknown>[]}
                  columns={[
                    { key: "job", label: "Job" },
                    { key: "consecutive_failures", label: "Failures", num: true },
                    { key: "last_success", label: "Last success", render: (r) => dateTime(r.last_success) },
                    { key: "last_error", label: "Error", render: (r) => text(r.last_error) },
                  ]}
                />
              </Panel>
            )}
          </>
        );
      }}
    </QueryState>
  );
}
