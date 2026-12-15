package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func cmdStatus(ctx context.Context, c *client) error {
	var s situation
	if err := c.get(ctx, "/situation", &s); err != nil {
		return err
	}
	fmt.Printf("%s  %s  hbf %.1f  %s\n", style(levelLabel(s.Level), levelColor(s.Level)),
		s.At.Local().Format("15:04"), s.Hbf.Index, s.Headline)
	if s.Level == "ok" && !s.Alert {
		return nil
	}
	fmt.Printf("  Hbf          %-9s %d departures, %d late, %d cancelled (stress %.1f)\n", s.Hbf.Level, s.Hbf.Total, s.Hbf.Delayed, s.Hbf.Cancelled, s.Hbf.Index)
	fmt.Printf("  to work      %-9s %s\n", s.ToWork.Level, corridorLine(s.ToWork))
	fmt.Printf("  to home      %-9s %s\n", s.ToHome.Level, corridorLine(s.ToHome))
	fmt.Printf("  Stadtbahn    %-9s %d departures, %d late, %d cancelled\n", s.Tram.Level, s.Tram.Total, s.Tram.Delayed, s.Tram.Cancelled)
	for i, d := range s.Disruptions {
		if i == 5 {
			fmt.Printf("  ... %d more disruption messages\n", len(s.Disruptions)-5)
			break
		}
		fmt.Printf("  [%s] %s\n", d.Source, d.Title)
	}
	return nil
}

func corridorLine(c corridor) string {
	if c.Trains == 0 {
		return "no trains in the window"
	}
	return fmt.Sprintf("%d trains, %d late, %d cancelled, median +%d, max +%d", c.Trains, c.Delayed, c.Cancelled, c.MedianMin, c.MaxMin)
}

func cmdPrompt(ctx context.Context, c *client) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var p pulse
	if err := c.get(ctx, "/pulse", &p); err != nil {
		fmt.Println("GG ?")
		return nil
	}
	switch p.Level {
	case "ok":
		fmt.Println("GG ok")
	default:
		fmt.Printf("GG %s %.1f\n", strings.ToUpper(p.Level), p.HbfStress)
	}
	return nil
}

// cmdWatch polls the pulse (cheap, ETag) and notifies on new alerts and when an alert clears.
func cmdWatch(ctx context.Context, c *client, args []string) error {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	interval := fs.Duration("interval", time.Minute, "poll interval")
	install := fs.Bool("install", false, "install as a launchd agent (macOS)")
	uninstall := fs.Bool("uninstall", false, "remove the launchd agent (macOS)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *install {
		return installAgent(c, *interval)
	}
	if *uninstall {
		return uninstallAgent()
	}

	etag := ""
	var last pulse
	notifiedHeadline := ""
	fmt.Printf("%s watching %s every %s\n", time.Now().Format("15:04:05"), strings.TrimSuffix(c.base, "/api/v1"), *interval)
	for {
		p, newTag, changed, err := pollPulse(ctx, c, etag)
		switch {
		case err != nil:
			fmt.Printf("%s poll failed: %v\n", time.Now().Format("15:04:05"), err)
		case changed:
			etag = newTag
			fmt.Printf("%s %s alert=%v %s\n", time.Now().Format("15:04:05"), p.Level, p.Alert, p.Headline)
			switch {
			case p.Alert && p.Headline != notifiedHeadline:
				dir := map[string]string{"to_work": "to work", "to_home": "home"}[p.Direction]
				notify(fmt.Sprintf("Gleisgeist: %s", strings.ToUpper(p.Level)), dir, p.Headline)
				notifiedHeadline = p.Headline
			case !p.Alert && last.Alert:
				notify("Gleisgeist: clear", "", "The disruption is over: "+p.Headline)
				notifiedHeadline = ""
			}
			last = p
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(*interval):
		}
	}
}

func pollPulse(ctx context.Context, c *client, etag string) (p pulse, newTag string, changed bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/pulse", nil)
	if err != nil {
		return p, etag, false, err
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return p, etag, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return p, etag, false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return p, etag, false, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil {
		return p, etag, false, err
	}
	return p, resp.Header.Get("ETag"), true, nil
}

// notify shows a desktop notification: terminal-notifier or osascript on macOS, notify-send on Linux.
func notify(title, subtitle, message string) {
	switch runtime.GOOS {
	case "darwin":
		if path, err := exec.LookPath("terminal-notifier"); err == nil {
			args := []string{"-title", title, "-message", message, "-group", "gleisgeist", "-sound", "default"}
			if subtitle != "" {
				args = append(args, "-subtitle", subtitle)
			}
			_ = exec.Command(path, args...).Run()
			return
		}
		script := fmt.Sprintf("display notification %s with title %s subtitle %s sound name \"default\"",
			strconv.Quote(message), strconv.Quote(title), strconv.Quote(subtitle))
		_ = exec.Command("osascript", "-e", script).Run()
	case "linux":
		_ = exec.Command("notify-send", "-a", "gleisgeist", title, strings.TrimSpace(subtitle+" "+message)).Run()
	}
}

const agentLabel = "io.github.k1tesurfen.gleisgeist.watch"

func agentPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", agentLabel+".plist"), nil
}

func installAgent(c *client, interval time.Duration) error {
	if runtime.GOOS != "darwin" {
		return errors.New("--install is for macOS launchd; on Linux run 'gg watch' from a systemd user unit")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	path, err := agentPath()
	if err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	logPath := filepath.Join(home, "Library", "Logs", "gleisgeist-watch.log")
	server := strings.TrimSuffix(c.base, "/api/v1")
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s</string><string>-server</string><string>%s</string>
    <string>watch</string><string>-interval</string><string>%s</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>%s</string>
  <key>StandardErrorPath</key><string>%s</string>
</dict>
</plist>
`, agentLabel, exe, server, interval, logPath, logPath)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(plist), 0o644); err != nil {
		return err
	}
	_ = exec.Command("launchctl", "unload", path).Run()
	if out, err := exec.Command("launchctl", "load", "-w", path).CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl load: %v: %s", err, out)
	}
	fmt.Printf("installed and started %s\nlog: %s\n", path, logPath)
	return nil
}

func uninstallAgent() error {
	path, err := agentPath()
	if err != nil {
		return err
	}
	_ = exec.Command("launchctl", "unload", path).Run()
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	fmt.Println("removed", path)
	return nil
}
