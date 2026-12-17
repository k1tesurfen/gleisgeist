import type { Leg, Option, Plan } from "../api/client";
import { clock, signed } from "../format";
import { Verdict, Empty } from "./ui";
import { useStationNames } from "../stations";

function Delay({ min }: { min?: number }) {
  if (!min) return null;
  return <span className={min >= 10 ? "gg-delay-late" : "gg-delay-some"}> ({signed(min)})</span>;
}

function LegLine({ leg, name }: { leg: Leg; name: (k: string) => string }) {
  if (leg.kind === "walk") {
    const mins = leg.dep && leg.arr ? Math.round((Date.parse(leg.arr) - Date.parse(leg.dep)) / 60000) : 0;
    return (
      <li>
        <span className="gg-time">{clock(leg.dep)}</span> {leg.run ? "run" : "walk"} {name(leg.from!)} to {name(leg.to!)}, {mins} min
        {leg.run && <span className="gg-tag" style={{ marginLeft: 6 }}>running</span>}
      </li>
    );
  }
  if (leg.kind === "estimate") {
    return (
      <li>
        <span className="gg-time">{clock(leg.dep)}</span> {leg.label} {name(leg.from!)} to {name(leg.to!)}, about {clock(leg.arr)} <span className="gg-tag">estimate</span>
      </li>
    );
  }
  return (
    <li>
      <span className="gg-time">{clock(leg.dep)}</span>
      <Delay min={leg.dep_delay_min} /> <strong>{leg.line}</strong> {name(leg.from!)}
      {leg.platform ? `, pl. ${leg.platform}` : ""} to {name(leg.to!)} {clock(leg.arr)}
      {leg.arr_platform ? `, pl. ${leg.arr_platform}` : ""}
      <Delay min={leg.arr_delay_min} />
      {leg.transfer_slack_min !== undefined && <span className="gg-muted"> - {leg.transfer_slack_min} min to transfer</span>}
      {leg.run && <span className="gg-tag" style={{ marginLeft: 6 }}>run to make this transfer</span>}
      {!leg.realtime && <span className="gg-tag" style={{ marginLeft: 6 }}>timetable only</span>}
    </li>
  );
}

function OptionRow({ o, plan, name }: { o: Option; plan: Plan; name: (k: string) => string }) {
  const at = plan.door_from ? `${plan.door_from} ${clock(o.leave_door)}` : clock(o.leave_door ?? o.leave_at);
  const leave = (o.spare_min ?? 0) <= 0 ? "leave now" : `leave in ${o.spare_min} min (${at})`;
  const walkMin = (s?: number) => Math.round((s ?? 0) / 60);
  return (
    <div className="gg-option">
      <Verdict verdict={o.verdict} />
      <div className="gg-option-main">
        <div className="gg-option-title">
          {leave}
          <span style={{ marginLeft: 10 }}>
            {o.pace === "run" && <span className="gg-tag">only if you run</span>}
            {o.best && <span className="gg-tag">fastest</span>}
            {o.tight && <span className="gg-tag">tight transfer</span>}
            {o.estimate && <span className="gg-tag">tram estimated</span>}
            <span className="gg-tag">{o.transfers} transfer{o.transfers === 1 ? "" : "s"}</span>
          </span>
        </div>
        <ul className="gg-legs">
          {plan.door_from && (plan.walk_to_platform_s ?? 0) > 0 && (
            <li>
              <span className="gg-time">{clock(o.leave_door)}</span> walk from the {plan.door_from} to {name(plan.from ?? "")}, {walkMin(plan.walk_to_platform_s)} min
            </li>
          )}
          {(o.legs ?? []).map((l, i) => (
            <LegLine key={i} leg={l} name={name} />
          ))}
          {o.door_arr && (
            <li>
              <span className="gg-time">{clock(o.arr)}</span> walk to the {plan.door_to}, {walkMin(plan.walk_from_platform_s)} min, there at {clock(o.door_arr)}
            </li>
          )}
        </ul>
      </div>
      <div className="gg-option-arr">
        {clock(o.door_arr ?? o.arr)}
        <small>{o.door_arr ? `at the ${plan.door_to}` : "arrival"}</small>
      </div>
    </div>
  );
}

export function Options({ plan }: { plan: Plan }) {
  const name = useStationNames();
  const opts = plan.options ?? [];
  if (opts.length === 0) return <Empty>No connection found in the next hours.</Empty>;
  return (
    <div className="gg-options">
      {opts.map((o, i) => (
        <OptionRow key={i} o={o} plan={plan} name={name} />
      ))}
      {(plan.earlier_departures_not_faster ?? 0) > 0 && (
        <div className="gg-muted gg-small">{plan.earlier_departures_not_faster} earlier departure(s) would not get you there sooner.</div>
      )}
    </div>
  );
}
