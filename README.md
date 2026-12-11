<img src="docs/banner.svg" alt="osprey" width="600">

# osprey

osprey keeps your wifi connection on the best network you approve, and tells
you when anything changes.

It is a small single-user daemon for Linux (NetworkManager). On a timer it
checks that you actually have internet (not just "connected"), and if not, or
if a better network from your priority list is in range, it switches to it.
Every network state change is posted to a Discord channel via a webhook.

## How it works

1. **What am I on?** — Reads the active NetworkManager connection
   (`nmcli device status`). If it changed on its own, that counts as a network
   change.
2. **What do I see?** — Scans visible wifi networks and keeps the best signal
   per SSID.
3. **Do I have internet?** — GETs a URL that returns your public IP
   (`check_url`). A redirect or a non-IP body is treated as a captive portal.
4. **Recover.** — If offline: run your network's captive-portal script if it
   has one, otherwise try to connect to your other approved networks, best
   first.
5. **Upgrade.** — If online but a higher-priority approved network is in
   range with enough signal, switch to it. If the switch fails, go back and
   stop retrying that network for `upgrade_cooldown`.
6. **Notify.** — Post a Discord embed for startup, network changes, and
   outages/recovery.

Networks are the `[[networks]]` blocks in `config.toml`; the first entry is
the most preferred. `captive_script` is optional and lets you log in to a
portal that asks for credentials (any executable file or shell command line).

## Requirements

- Linux with NetworkManager, and a user that can run `nmcli` without a
  password (or run the daemon itself with the needed privileges)
- Go 1.27+ to build (module targets `go 1.27.3`)
- A Discord webhook URL

## Build

```sh
go build -o osprey ./cmd/osprey
```

## Configuration

The daemon looks for its config in this order:

1. the `--config` flag
2. `$XDG_CONFIG_HOME/osprey/config.toml` (or `~/.config/osprey/config.toml`)
3. `config.toml` in the current directory

Copy `config.example.toml` next to that path and fill it in:

```toml
# every 15s, ask a public IP service whether we really have internet
check_url      = "http://checkip.amazonaws.com"
check_interval = "15s"
# which wifi interface to use; leave empty to auto-detect
interface = ""

# switch to a better network when one is in range
auto_upgrade       = true
upgrade_min_signal = 30   # ignore networks weaker than this (%)
upgrade_cooldown   = "5m" # after a failed switch, don't retry for this long

[discord]
# send embeds to this Discord webhook (a channel webhook, not a bot token)
webhook_url = "https://discord.com/api/webhooks/…/…"

# most preferred first.
# ssid is also the NetworkManager connection name if one already exists.
[[networks]]
ssid = "Home"
password = "secret"

[[networks]]
ssid = "Office"
# run this (file or shell line) after connecting if the portal is down
captive_script = "wifi_auto_login.sh"
```

## Running

```sh
# foreground
./osprey --config ~/.config/osprey/config.toml

# as a systemd user service: example below
```

Example `~/.config/systemd/user/osprey.service`:

```ini
[Unit]
Description=osprey - prefer the best approved wifi network
After=NetworkManager.service

[Service]
ExecStart=/path/to/osprey --config %h/.config/osprey/config.toml
Restart=on-failure

[Install]
WantedBy=default.target
```

Then `systemctl --user enable --now osprey`.

## Notes

- osprey is intentionally boring: it only ever connects to networks you list
  in `config.toml`, and only uses passwords/scripts you give it.
- The Discord webhook is the only notifier for now. It is called with a short
  timeout on every state change and is never retried in the background.
- Secrets in `config.toml` (wifi passwords, the webhook URL) are yours to
  protect; the file is read by the user running the daemon.
