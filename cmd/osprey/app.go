package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type App struct {
	cfg       *Config
	configDir string
	hostname  string

	network string // current active connection profile name
	netType string // "wifi", "ethernet" or ""
	ssid    string // SSID of the current wifi network (may differ from the profile name)
	started bool
	dirty   bool   // a network change is waiting for connectivity before notify
	from    string // network before the pending change

	bootNotified bool
	lastCaptive  time.Time
	upgradeFail  map[string]time.Time // ssid -> don't try to switch to it before this time

	// stats
	startedAt  time.Time
	seq        int
	okChecks   int
	failChecks int
	failStreak int
	downSince  time.Time
	changes    int
	upgrades   int
}

type checkResult struct {
	OK      bool
	IP      string
	Status  int
	Latency time.Duration
	Reason  string
	Portal  bool // response looks like a captive portal
}

// finds a configured network by any of the given names
func (a *App) lookup(names ...string) *Network {
	for _, name := range names {
		for i := range a.cfg.Networks {
			if a.cfg.Networks[i].SSID == name {
				return &a.cfg.Networks[i]
			}
		}
	}
	return nil
}

// priority index of an SSID in the config (0 = best), or -1 if not approved
func (a *App) priority(ssid string) int {
	for i, n := range a.cfg.Networks {
		if n.SSID == ssid {
			return i
		}
	}
	return -1
}

// Finds a file the way the user would expect:
//   - absolute path: used as is
//   - relative path or bare name: next to the config file, then the current
//     directory, then $PATH (bare names only)
//
// Returns the absolute path, its directory, and whether it was found.
func (a *App) findFile(name string) (path, dir string, found bool) {
	name = strings.TrimSpace(name)
	if strings.HasPrefix(name, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			name = filepath.Join(home, name[2:])
		}
	}
	var candidates []string
	if filepath.IsAbs(name) {
		candidates = []string{name}
	} else {
		candidates = append(candidates, filepath.Join(a.configDir, name))
		if cwd, err := os.Getwd(); err == nil {
			candidates = append(candidates, filepath.Join(cwd, name))
		}
		if !strings.Contains(name, "/") {
			if p, err := exec.LookPath(name); err == nil {
				candidates = append(candidates, p)
			}
		}
	}
	for _, c := range candidates {
		st, err := os.Stat(c)
		if err != nil || st.IsDir() {
			continue
		}
		abs, err := filepath.Abs(c)
		if err != nil {
			abs = c
		}
		return abs, filepath.Dir(abs), true
	}
	return name, "", false
}

func (a *App) markChange() {
	if !a.dirty {
		a.dirty = true
		a.from = a.network
		a.changes++
		lg("app").Info("network change started",
			"from", label(a.from), "change_no", a.changes)
	} else {
		lg("app").Info("network changed again before recovery, keeping original 'from'",
			"original_from", label(a.from))
	}
}

func (a *App) summary() {
	lg("app").Info("session summary",
		"uptime", rd(time.Since(a.startedAt)),
		"checks_total", a.okChecks+a.failChecks,
		"checks_ok", a.okChecks,
		"checks_failed", a.failChecks,
		"network_changes", a.changes,
		"upgrades", a.upgrades)
}
