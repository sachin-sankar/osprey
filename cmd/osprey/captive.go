package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Turns the configured captive_script into a shell command line.
// A file is run directly if executable, otherwise through "sh".
// Anything that is not a file is treated as an inline shell command.
func (a *App) resolveScript(script string) (cmdline, dir, how string) {
	script = strings.TrimSpace(script)
	first, rest := script, ""
	if i := strings.IndexAny(script, " \t"); i >= 0 {
		first, rest = script[:i], script[i:]
	}
	path, d, found := a.findFile(first)
	if !found {
		return script, "", "inline shell command (no matching file found)"
	}
	if st, err := os.Stat(path); err == nil && st.Mode()&0o111 != 0 {
		return shQuote(path) + rest, d, "file " + path + " (executable)"
	}
	return "sh " + shQuote(path) + rest, d, "file " + path + " (not executable, run via sh)"
}

func (a *App) runCaptive(ctx context.Context, n *Network) bool {
	l := lg("captive").With("ssid", n.SSID)
	if ctx.Err() != nil {
		l.Info("skipping captive script, shutting down")
		return false
	}
	a.lastCaptive = time.Now()

	cmdline, dir, how := a.resolveScript(n.CaptiveScript)
	l.Info("running captive portal script",
		"configured", n.CaptiveScript, "resolved", how, "command", cmdline,
		"workdir", label(dir), "timeout", a.cfg.CaptiveTimeout.Duration)

	cctx, cancel := context.WithTimeout(ctx, a.cfg.CaptiveTimeout.Duration)
	defer cancel()
	start := time.Now()
	cmd := exec.CommandContext(cctx, "sh", "-c", cmdline)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "NETWORK_SSID="+n.SSID)
	out, err := cmd.CombinedOutput()
	for _, line := range lines(string(out)) {
		l.Info("script output", "line", line)
	}
	if err != nil {
		code := -1
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		}
		hint := ""
		switch {
		case ctx.Err() != nil:
			hint = "cancelled by shutdown"
		case cctx.Err() == context.DeadlineExceeded:
			hint = "timed out, raise captive_timeout"
		case code == 127:
			hint = "command not found, use an absolute path in captive_script (names are case-sensitive)"
		case code == 126:
			hint = "permission denied or not executable"
		}
		l.Error("captive script failed", "exit_code", code, "hint", hint,
			"dur", rd(time.Since(start)), "err", err)
		return false
	}
	l.Info("captive script finished", "exit_code", 0, "dur", rd(time.Since(start)))
	return true
}
