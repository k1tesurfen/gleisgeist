import { useQuery } from "@tanstack/react-query";
import { get, type Pulse } from "./api/client";
import { href, useRoute } from "./router";
import { StatusBadge } from "./components/ui";
import { clock } from "./format";
import { Live } from "./pages/Live";
import { Board } from "./pages/Board";
import { JourneyPage } from "./pages/Journey";
import { Learnings } from "./pages/Learnings";
import { History } from "./pages/History";
import { Log } from "./pages/Log";
import { HealthPage } from "./pages/Health";
import { Walks } from "./pages/Walks";

const PAGES: { page: string; label: string }[] = [
  { page: "live", label: "Live" },
  { page: "board", label: "Boards" },
  { page: "learnings", label: "Learnings" },
  { page: "history", label: "History" },
  { page: "log", label: "Log" },
  { page: "walks", label: "Walks" },
  { page: "health", label: "Health" },
];

export function App() {
  const route = useRoute();
  // The pulse is cheap: poll it for the header on every page.
  const pulse = useQuery({ queryKey: ["pulse"], queryFn: ({ signal }) => get<Pulse>("/pulse", signal), refetchInterval: 30_000 });
  const active = route.page === "journey" ? "board" : route.page;

  let page;
  switch (route.page) {
    case "board":
      page = <Board />;
      break;
    case "journey":
      page = <JourneyPage id={route.arg} />;
      break;
    case "learnings":
      page = <Learnings />;
      break;
    case "history":
      page = <History />;
      break;
    case "log":
      page = <Log />;
      break;
    case "walks":
      page = <Walks />;
      break;
    case "health":
      page = <HealthPage />;
      break;
    default:
      page = <Live pulseVersion={pulse.data?.version} />;
  }

  return (
    <>
      <div className="gg-band">
        <header className="gg-header">
          <h1 className="gg-brand">Gleisgeist</h1>
          <nav className="gg-nav" aria-label="Sections">
            {PAGES.map((p) => (
              <a key={p.page} className="gg-pill" href={href(p.page)} aria-current={active === p.page ? "page" : undefined}>
                {p.label}
              </a>
            ))}
          </nav>
          <div className="gg-header-right">
            {pulse.data ? (
              <>
                <span style={{ background: "var(--gg-white)", borderRadius: 69, padding: "4px 12px" }}>
                  <StatusBadge level={pulse.data.level} />
                </span>
                <span>hbf {pulse.data.hbf_stress?.toFixed(1)}</span>
                <span>{clock(pulse.data.updated_at)}</span>
              </>
            ) : pulse.isError ? (
              <span>backend unreachable</span>
            ) : null}
          </div>
        </header>
      </div>
      <main className="gg-main">{page}</main>
    </>
  );
}
