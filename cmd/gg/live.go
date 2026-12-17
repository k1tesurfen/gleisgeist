package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// --- styles ---

var colors = map[string]lipgloss.Color{
	"red": "9", "yellow": "11", "green": "10", "blue": "12", "gray": "8", "cyan": "14", "white": "15",
}

func style(s, color string) string {
	if color == "" {
		return s
	}
	return lipgloss.NewStyle().Foreground(colors[color]).Bold(color == "red" || color == "yellow").Render(s)
}

func levelColor(level string) string {
	switch level {
	case "ok":
		return "green"
	case "degraded":
		return "yellow"
	case "broken":
		return "red"
	}
	return "gray"
}

func levelLabel(level string) string { return strings.ToUpper(level) }

var verdictColor = map[string]string{"RUN": "red", "GO": "yellow", "FREE": "green", "WAIT": "blue", "MISSED": "gray"}

// renderPlan formats a plan as text. live adds nothing extra; used by the TUI and --plain.
func renderPlan(p *plan, now time.Time, compact bool) string {
	var b strings.Builder
	if len(p.Options) == 0 {
		b.WriteString("  no connection found in the next hours\n")
		return b.String()
	}
	for _, o := range p.Options {
		leave := ""
		switch {
		case o.SpareMin <= 0:
			leave = "leave now"
		default:
			leave = fmt.Sprintf("leave in %d min", o.SpareMin)
		}
		if p.DoorFrom != "" && o.SpareMin > 0 {
			leave += " (" + p.DoorFrom + " " + o.LeaveDoor.Local().Format("15:04") + ")"
		}
		flags := []string{}
		if o.Pace == "run" {
			flags = append(flags, style("only if you run", "yellow"))
		}
		if o.Best {
			flags = append(flags, "fastest")
		}
		if o.Tight {
			flags = append(flags, style("tight transfer", "yellow"))
		}
		if o.Estimate {
			flags = append(flags, "tram estimated")
		}
		arrive := o.Arr.Local().Format("15:04")
		if o.DoorArr != nil {
			arrive += " (" + p.DoorTo + " " + o.DoorArr.Local().Format("15:04") + ")"
		}
		fmt.Fprintf(&b, "  %s  %-16s arrive %s  %d transfer(s)  %s\n", style(fmt.Sprintf("%-6s", o.Verdict), verdictColor[o.Verdict]),
			leave, arrive, o.Transfers, strings.Join(flags, ", "))
		if compact {
			continue
		}
		if p.DoorFrom != "" && p.WalkS > 0 {
			fmt.Fprintf(&b, "          %s walk   %s -> %s (%s)\n", o.LeaveDoor.Local().Format("15:04"), p.DoorFrom, p.From, mss(p.WalkS))
		}
		for _, l := range o.Legs {
			switch l.Kind {
			case "ride":
				delay := ""
				if l.DepDelayMin != 0 || l.ArrDelayMin != 0 {
					delay = style(fmt.Sprintf(" (%+d/%+d)", l.DepDelayMin, l.ArrDelayMin), map[bool]string{true: "red", false: "yellow"}[l.ArrDelayMin >= 10])
				}
				pl := ""
				if l.Platform != "" {
					pl = " pl. " + l.Platform
				}
				slack := ""
				if l.SlackMin != nil {
					slack = fmt.Sprintf("  [%d min spare]", *l.SlackMin)
				}
				rt := ""
				if !l.RealTime {
					rt = style(" timetable only", "gray")
				}
				run := ""
				if l.Run {
					run = style("  RUN to make it", "yellow")
				}
				fmt.Fprintf(&b, "          %s %-6s %s%s -> %s %s%s%s%s%s\n", l.Dep.Local().Format("15:04"), l.Line, l.From, pl,
					l.To, l.Arr.Local().Format("15:04"), delay, slack, rt, run)
			case "walk":
				how := "walk  "
				if l.Run {
					how = style("RUN   ", "yellow")
				}
				fmt.Fprintf(&b, "          %s %s %s -> %s (%s)\n", l.Dep.Local().Format("15:04"), how, l.From, l.To,
					mss(int(l.Arr.Sub(l.Dep).Seconds())))
			case "estimate":
				fmt.Fprintf(&b, "          %s %-6s %s -> %s, about %s (estimate)\n", l.Dep.Local().Format("15:04"), l.Label, l.From, l.To,
					l.Arr.Local().Format("15:04"))
			}
		}
		if o.DoorArr != nil {
			fmt.Fprintf(&b, "          %s walk   %s -> %s (%s), there at %s\n", o.Arr.Local().Format("15:04"), p.To, p.DoorTo,
				mss(p.WalkAfter), o.DoorArr.Local().Format("15:04"))
		}
	}
	if p.Dominated > 0 {
		fmt.Fprintf(&b, "\n  %d earlier departure(s) would not get you there sooner.\n", p.Dominated)
	}
	return b.String()
}

// --- command ---

func cmdLive(ctx context.Context, c *client, which string, args []string) error {
	fs := flag.NewFlagSet(which, flag.ContinueOnError)
	from := fs.String("from", "", "start station (odyssey mode)")
	plain := fs.Bool("plain", false, "print once instead of the live screen")
	bus := fs.Bool("bus", false, "allow buses")
	walk := fs.Int("walk", -1, "minutes to the platform (default: profile)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dir := map[string]string{"home": "to_home", "work": "to_work"}[which]
	b := ""
	if *bus {
		b = "1"
	}
	w := ""
	if *walk >= 0 {
		w = fmt.Sprint(*walk)
	}
	if *from != "" && w == "" {
		w = "0" // standing at a station
	}
	query := q("direction", dir, "from", *from, "bus", b, "walk", w)

	if *plain {
		var r struct {
			Plan      plan  `json:"plan"`
			Situation pulse `json:"situation"`
		}
		if err := c.get(ctx, "/advice"+query, &r); err != nil {
			return err
		}
		fmt.Printf("%s -> %s  %s  %s\n\n", r.Plan.From, r.Plan.To, style(levelLabel(r.Situation.Level), levelColor(r.Situation.Level)), r.Situation.Headline)
		fmt.Print(renderPlan(&r.Plan, time.Now(), false))
		return nil
	}

	m := &liveModel{title: which}
	prog := tea.NewProgram(m, tea.WithAltScreen(), tea.WithContext(ctx))
	go streamLive(ctx, c, query, prog)
	_, err := prog.Run()
	if err == tea.ErrProgramKilled {
		return nil
	}
	return err
}

type planMsg plan
type pulseMsg pulse
type connMsg struct {
	ok  bool
	err error
}
type tickMsg time.Time

// streamLive reads the server-sent events of /live and forwards them; it reconnects on errors.
func streamLive(ctx context.Context, c *client, query string, prog *tea.Program) {
	backoff := time.Second
	for ctx.Err() == nil {
		err := readStream(ctx, c, query, prog)
		prog.Send(connMsg{ok: false, err: err})
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func readStream(ctx context.Context, c *client, query string, prog *tea.Program) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/live"+query, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := (&http.Client{}).Do(req) // no timeout: the stream is long-lived
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	prog.Send(connMsg{ok: true})
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	var event, data string
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		case line == "":
			switch event {
			case "plan":
				var p plan
				if json.Unmarshal([]byte(data), &p) == nil {
					prog.Send(planMsg(p))
				}
			case "pulse":
				var p pulse
				if json.Unmarshal([]byte(data), &p) == nil {
					prog.Send(pulseMsg(p))
				}
			case "error":
				prog.Send(connMsg{ok: true, err: fmt.Errorf("%s", data)})
			}
			event, data = "", ""
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return fmt.Errorf("stream closed")
}

type liveModel struct {
	title     string
	plan      *plan
	pulse     *pulse
	connected bool
	err       error
	updated   time.Time
	now       time.Time
	width     int
}

func (m *liveModel) Init() tea.Cmd { return tick() }

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *liveModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c", "esc":
			return m, tea.Quit
		}
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case tickMsg:
		m.now = time.Time(msg)
		return m, tick()
	case planMsg:
		p := plan(msg)
		m.plan, m.updated, m.err = &p, time.Now(), nil
	case pulseMsg:
		p := pulse(msg)
		m.pulse = &p
	case connMsg:
		m.connected, m.err = msg.ok, msg.err
	}
	return m, nil
}

func (m *liveModel) View() string {
	var b strings.Builder
	now := m.now
	if now.IsZero() {
		now = time.Now()
	}
	state := style("LIVE", "green")
	if !m.connected {
		state = style("RECONNECTING", "red")
	}
	route := m.title
	if m.plan != nil {
		route = fmt.Sprintf("%s -> %s", m.plan.From, m.plan.To)
	}
	header := fmt.Sprintf(" GLEISGEIST  %s", route)
	right := fmt.Sprintf("%s  %s", now.Format("15:04:05"), state)
	if m.pulse != nil {
		right = fmt.Sprintf("%s  %s  hbf %.1f", right, style(levelLabel(m.pulse.Level), levelColor(m.pulse.Level)), m.pulse.HbfStress)
	}
	b.WriteString(lipgloss.NewStyle().Bold(true).Render(header) + "    " + right + "\n")
	b.WriteString(strings.Repeat("-", max(40, min(m.width, 100))) + "\n")
	if m.plan == nil {
		b.WriteString("  waiting for the first plan...\n")
	} else {
		b.WriteString(renderPlan(m.plan, now, false))
	}
	b.WriteString(strings.Repeat("-", max(40, min(m.width, 100))) + "\n")
	if m.pulse != nil && m.pulse.Headline != "" {
		b.WriteString("  " + m.pulse.Headline + "\n")
	}
	if m.err != nil {
		b.WriteString("  " + style(m.err.Error(), "red") + "\n")
	}
	age := ""
	if !m.updated.IsZero() {
		age = fmt.Sprintf("updated %ds ago", int(now.Sub(m.updated).Seconds()))
	}
	b.WriteString(style("  "+age+"   q quit", "gray") + "\n")
	return b.String()
}
