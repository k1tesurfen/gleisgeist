# Gleisgeist – Concept

> Real-time reconnaissance and long-term memory for one commute:
> **Nürtingen Bf ⇄ Stuttgart Hbf ⇄ Stadtbahn Dobelstraße.**

This document describes *what* Gleisgeist is and *why*. The *how* lives in [PLAN.md](PLAN.md).
Deep dives: [ANALYSIS.md](ANALYSIS.md) (data mining program) and [REALTIME.md](REALTIME.md) (live routing
and the `gg` terminal client).
All of these are living documents – add ideas freely, especially in the [parking lot](#ideas-parking-lot).

---

## 1. The problem

Taking public transport on this corridor fails in predictable ways:

- **Noticing too late.** Chaos on the Neckartal line is visible in the data long before it reaches the
  platform display or the app you happen to check. By the time you notice, the good options are gone.
- **Vague, possibly meaningless communication.** Delays come with one of a small set of stock reasons
  ("Verzögerungen im Betriebsablauf", "Reparatur am Zug", …) that tell you nothing about what will happen
  next. The suspicion is that the reasons are close to random.
- **Juggling apps while stranded.** On a bad day (e.g. stuck in Esslingen) you switch between a DB app and
  a VVS app to answer simple questions: *What are my options from here? Do I need to run, or do I have
  30 minutes to buy snacks?*
- **No memory.** Every commuter has a gut feeling about which train is "always late" or which weekday is
  bad. Nobody has the numbers.

## 2. The commute

| Leg | Options | Notes |
|---|---|---|
| Nürtingen Bf → Stuttgart Hbf | **MEX 12**, **MEX 18** (Arverio), **RE 6** (DB Regio) | Deutschlandticket: all regional trains allowed, no Fernverkehr |
| Hbf (DB) → Hbf (Arnulf-Klett-Platz) | Walk | Walking time is personal and affected by Stuttgart 21 construction |
| Hbf (Arnulf-Klett-Platz) → Dobelstraße | **All Stadtbahn lines except U15** | SSB |
| Fallback | Buses | Last resort only: slow, crowded. Shown only when stranded |

**Through-running trains:** the MEX and RE trains don't start or end at Stuttgart or Nürtingen. They
arrive from further away with delay already built up and carry it on. A train's delay at your station
is largely decided upstream, which makes it observable, and predictable, long before it arrives.

**Flexibility** is the commuter's biggest asset and Gleisgeist's main lever:

- **Morning and evening travel windows** of several hours each, within which departure can be moved
  freely. The personal usual times and windows are configuration (kept out of this public repository),
  not documentation.
- **Home office** is an option on bad days.
- **Meetings** constrain the flexibility (later: calendar integration).

So Gleisgeist's main question is **"when should I go, and is today a day to go at all?"**
Which train to take is secondary.

## 3. Core idea

Gleisgeist does three things:

1. **Watch.** Collect raw data from official sources continuously, along the *full runs* of every
   relevant train, all of Stuttgart Hbf (every mode), the S1 and long-distance trains on shared track,
   not just the one you plan to take.
2. **Remember.** Archive everything raw and forever. After weeks and months the data shows which train is
   reliable, which transfer breaks, and what the delay reasons actually predict.
3. **Advise.** Turn the data into a decision: *"Leave now: 85 % chance to be at Dobelstraße by 17:55"*,
   *"Wait 40 min, it's clearing up"*, *"Tomorrow looks bad, consider home office."*

**Clients:** the MacBook is the most reliable device during the workday, so the primary client is
**`gg`, a terminal tool**: notifications, status, live router and analytics. The web UI and the
Android app follow.

**Ambition:** this is a serious personal data mining project with a real-time application, not a
logging toy. The analysis program is specified in [ANALYSIS.md](ANALYSIS.md).

## 4. Feature pillars

### 4.1 Live reconnaissance – "see it coming"

- **Corridor health:** one status for the Neckartal corridor (`ok` / `degraded` / `broken`) derived from
  *all* trains on it, not just one. Three trains in a row losing 15 min at Plochingen means something is
  wrong, announced or not.
- **Upstream watching:** see delays at upstream stations before Nürtingen's display shows them.
- **Stadtbahn health** at Hbf → Dobelstraße, including SSB disruption messages.
- **Hbf stress index:** many delayed or cancelled trains around Stuttgart Hbf is the strongest early
  sign that something is up. It is the primary trigger for MacBook notifications.
- **Early warning:** a notification within the travel windows, sent only when something is off, so it
  doesn't turn into noise. In the morning early enough to change plans before the usual departure.

### 4.2 Departure advice

- For the current window, rank *departure times*, not just connections. "Leave now", "wait until X",
  "go earlier than usual" or "stay home".
- Each option gets a door-to-door **arrival-time distribution** (e.g. "80 % by 08:20, 95 % by 08:35"),
  not a single timetable time.
- **Transfer probabilities** at Hbf use your *measured* walking time and the real-time Stadtbahn data:
  "the 07:42 tram works 60 % of the time when the MEX is 3+ min late."

### 4.3 Live router and odyssey mode – "I'm stranded, now what?"

A live, second-by-second router over trains, S-Bahn and Stadtbahn, including **catch-up maneuvers**
(S1 to Esslingen to catch a delayed MEX that's still heading to Nürtingen). Details in
[REALTIME.md](REALTIME.md).

One screen that replaces the two-app shuffle:

- **Where am I?** Location (GPS) or a station you pick: Esslingen, Plochingen, Wendlingen, …
- **What are my options from here?** Every continuation to Dobelstraße or Nürtingen, with trains and
  the Stadtbahn merged into one list. Buses appear as a clearly marked fallback.
- **How much time do I have?** A clear verdict per option:
  - **Run** – leaving very soon, you need to move now
  - **Walk calmly** – enough time, but don't wander off
  - **Free time** – 25 min until the best option; the supermarket next to the station is fine
- Updates live as delays change.

### 4.4 "What they say vs. what happens"

DB attaches **numeric delay-reason codes** to its messages (about 110 known codes; e.g. 99 =
"Verzögerungen im Betriebsablauf"). Gleisgeist stores every message with timestamps and links it to the
delay that actually happened. Then it can answer:

- Does a train's stated reason change from stop to stop or hour to hour? (The dice hypothesis.)
- Which reasons predict long, cascading disruptions and which predict 5-minute blips?
- How accurate are delay forecasts, and how long before departure do cancellations get announced?
- Do the operators (Arverio vs. DB Regio) differ in reliability *and* in how honestly they communicate?

Output: a **credibility score per reason, line and operator.** When they say "X", what usually happens?

### 4.5 Experience logging

What you experienced is the ground truth. Via the Android app (and the web UI):

- One-tap events: *at platform*, *boarded*, *arrived*, *cancelled*, *overcrowded*, *no info at platform*,
  *wrong info at platform*.
- Optional passive logging: location detects when you're actually moving, so the trip logs itself.
- Personal measurements: real walking time at Hbf, real door-to-door times.
- **Lost-time ledger:** minutes lost per week, month and year.
- **Compensation helper:** flags trips that qualify under passenger rights (Deutschlandticket rules) and
  collects the evidence.

### 4.6 Learning

Built in from the start, in three tiers:

| Tier | Learns | Needs |
|---|---|---|
| **1. Statistics** | Reliability per train, slot, weekday and month; transfer success at Hbf; personal walking and travel times | A few weeks of data |
| **2. Patterns** | Best office days vs. home-office days, seasonal hotspots (autumn leaves, construction summers, December), weather effects, event days, how disruptions cascade | Months of data plus weather and calendar context |
| **3. Prediction** | Arrival-time distributions for "leave at X today"; risk forecasts for tomorrow ("Thursday looks bad") | Several months of history plus personal logs |

Principles:

- Tiers 1 and 2 are transparent statistics you can check yourself. A model only comes in when the data
  justifies one.
- Keep **corridor-wide** learning (all trains, all days) separate from **personal** learning (your trips,
  your timings).
- Every prediction shows its basis ("based on 43 similar weekdays").

### 4.7 Calendar (later)

Knowing your meetings turns flexibility into hard constraints: with a 09:00 meeting, the advice
changes from "wait until 08:30, it'll clear" to "leave now, or you'll miss the meeting".

## 5. Non-goals

- Not a general journey planner for Germany. It knows *one* commute (plus the stations in between)
  very well.
- No Fernverkehr routing (the Deutschlandticket doesn't cover it).
- No public service. It runs on a home lab, for its owner, and polls official sources politely.

## 6. Success criteria

- On a chaos day, Gleisgeist warns **before** you'd normally leave.
- On a stranded day, **one screen** answers "where to, and how much time do I have?"
- After three months, you can answer "which train, which weekday, which season?" with numbers.
- The dice hypothesis is confirmed or refuted by data.

## Ideas parking lot

Ideas not yet assigned to a phase. Add freely.

- Train composition and length (short trains = overcrowding) if any source provides it.
- Weather correlation (DWD open data via Bright Sky, or Open-Meteo).
- Event days: VfB home games, Cannstatter Wasen, Christmas market, strikes (GDL/EVG).
- School holidays in Baden-Württemberg (noticeably emptier trains?).
- Construction announcements (Baustelleninfo) as a known-in-advance risk factor.
- Weekly or monthly report: "Your commute in November".
- Open dataset export of the corridor archive.
- Lift and escalator status at stations (DB FaSta API).
- Stuttgart 21: track and walkway changes at Hbf will invalidate learned walking times. Detect that
  and re-learn.
