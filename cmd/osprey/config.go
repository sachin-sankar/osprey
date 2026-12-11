package main

import (
	"fmt"
	"time"

	"github.com/BurntSushi/toml"
)

type Duration struct{ time.Duration }

func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	d.Duration = v
	return err
}

type Network struct {
	SSID          string `toml:"ssid"`
	Password      string `toml:"password"`
	CaptiveScript string `toml:"captive_script"`
}

type DiscordConfig struct {
	WebhookURL string `toml:"webhook_url"`
}

type Config struct {
	CheckURL        string        `toml:"check_url"`
	CheckInterval   Duration      `toml:"check_interval"`
	CheckTimeout    Duration      `toml:"check_timeout"`
	ConnectTimeout  Duration      `toml:"connect_timeout"`
	CaptiveTimeout  Duration      `toml:"captive_timeout"`
	Interface       string        `toml:"interface"`
	WifiRescan      string        `toml:"wifi_rescan"`
	AutoUpgrade     *bool         `toml:"auto_upgrade"`
	UpgradeMinSig   int           `toml:"upgrade_min_signal"`
	UpgradeCooldown Duration      `toml:"upgrade_cooldown"`
	LogLevel        string        `toml:"log_level"`
	LogFile         string        `toml:"log_file"`
	Discord         DiscordConfig `toml:"discord"`
	Networks        []Network     `toml:"networks"`
}

func (c *Config) upgradeOn() bool { return c.AutoUpgrade == nil || *c.AutoUpgrade }

func (c *Config) defaults() {
	if c.CheckURL == "" {
		c.CheckURL = "http://checkip.amazonaws.com"
	}
	if c.CheckInterval.Duration == 0 {
		c.CheckInterval.Duration = 15 * time.Second
	}
	if c.CheckTimeout.Duration == 0 {
		c.CheckTimeout.Duration = 5 * time.Second
	}
	if c.ConnectTimeout.Duration == 0 {
		c.ConnectTimeout.Duration = 30 * time.Second
	}
	if c.CaptiveTimeout.Duration == 0 {
		c.CaptiveTimeout.Duration = 60 * time.Second
	}
	if c.WifiRescan == "" {
		c.WifiRescan = "auto"
	}
	if c.UpgradeMinSig == 0 {
		c.UpgradeMinSig = 25
	}
	if c.UpgradeCooldown.Duration == 0 {
		c.UpgradeCooldown.Duration = 5 * time.Minute
	}
	if c.LogLevel == "" {
		c.LogLevel = "info"
	}
}

func loadConfig(path string) (*Config, error) {
	var c Config
	if _, err := toml.DecodeFile(path, &c); err != nil {
		return nil, err
	}
	c.defaults()
	switch c.WifiRescan {
	case "auto", "yes", "no":
	default:
		return nil, fmt.Errorf("wifi_rescan must be auto, yes or no (got %q)", c.WifiRescan)
	}
	for i, n := range c.Networks {
		if n.SSID == "" {
			return nil, fmt.Errorf("networks[%d]: ssid is empty", i)
		}
	}
	return &c, nil
}
