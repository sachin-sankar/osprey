package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func defaultConfigPath() string {
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "osprey", "config.toml")
	}
	return "config.toml"
}

func main() {
	path := flag.String("config", defaultConfigPath(), "path to config.toml")
	level := flag.String("log-level", "", "debug, info, warn or error (overrides config)")
	flag.Parse()

	cfg, err := loadConfig(*path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}
	if *level != "" {
		cfg.LogLevel = *level
	}
	closeLog, err := setupLogging(cfg.LogLevel, cfg.LogFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "log setup error: %v\n", err)
		os.Exit(1)
	}
	defer closeLog()

	cfgDir := "."
	if abs, err := filepath.Abs(*path); err == nil {
		cfgDir = filepath.Dir(abs)
	}
	host, _ := os.Hostname()

	l := lg("main")
	cwd, _ := os.Getwd()
	ssids := make([]string, len(cfg.Networks))
	for i, n := range cfg.Networks {
		s := n.SSID
		if n.CaptiveScript != "" {
			s += "(captive)"
		}
		ssids[i] = s
	}
	l.Info("osprey starting",
		"config", *path,
		"config_dir", cfgDir,
		"cwd", cwd,
		"host", host,
		"log_level", cfg.LogLevel,
		"log_file", label(cfg.LogFile),
		"check_url", cfg.CheckURL,
		"interval", cfg.CheckInterval.Duration,
		"check_timeout", cfg.CheckTimeout.Duration,
		"interface", label(cfg.Interface),
		"wifi_rescan", cfg.WifiRescan,
		"auto_upgrade", cfg.upgradeOn(),
		"upgrade_min_signal", cfg.UpgradeMinSig,
		"upgrade_cooldown", cfg.UpgradeCooldown.Duration,
		"networks_by_priority", strings.Join(ssids, ","),
		"discord_webhook_set", cfg.Discord.WebhookURL != "",
		"pid", os.Getpid())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app := &App{
		cfg:         cfg,
		configDir:   cfgDir,
		hostname:    host,
		upgradeFail: map[string]time.Time{},
		startedAt:   time.Now(),
	}

	// log how each captive script resolves so path problems show up at startup
	for _, n := range cfg.Networks {
		if n.CaptiveScript == "" {
			continue
		}
		cmdline, dir, how := app.resolveScript(n.CaptiveScript)
		lg("captive").Info("captive script configured", "ssid", n.SSID,
			"configured", n.CaptiveScript, "resolved", how, "command", cmdline, "workdir", label(dir))
	}

	if cfg.Discord.WebhookURL == "" {
		l.Warn("no [discord] webhook_url configured, notifications will be skipped",
			"hint", "set webhook_url under [discord] in config.toml")
	}

	app.tick(ctx)
	t := time.NewTicker(cfg.CheckInterval.Duration)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			l.Info("shutdown signal received")
			app.summary()
			l.Info("osprey stopped")
			return
		case <-t.C:
			app.tick(ctx)
		}
	}
}
