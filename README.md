# herdr-app-telegram

**English** | [繁體中文](README.zh-TW.md)

> Control and monitor your **Herdr Desktop App** (`herdr-app` + `herdr-core` / `hc`) coding agents from a Telegram forum group — one topic per live agent, across both local and remote `hc` machines.

Adapted for **Herdr Desktop App (`herdr-core` / `hc`)** from [permgps/herdr-telegram-agents](https://github.com/permgps/herdr-telegram-agents) (MIT License).

---

## Features

- **Herdr Desktop App & `herdr-core` (`hc`) native**: Connects directly to `hc events --json`, `hc read`, `hc send`, `hc keys`, and `herdr-app` — no Herdr TUI required.
- **Multi-machine out of the box**: Bridges both local agents and every remote machine added via `hc machine add` into one Telegram forum group.
- **One forum topic per live agent**: Displays live status icons (`⚡` working, `✅` idle, `🏆` done, `❓` blocked, `🏁` exited) and stable session names (e.g. `center · center_pc2`, `QuMinutes · QuMinutes_gpu3`).
- **Formatted Markdown replies + terminal status bar**: Reads local transcripts (Claude Code, Codex, OpenCode, Antigravity, Pi, Muse) and appends the agent's live `Ctx / 5h / 7d` status line below each reply.
- **Two-way control & approvals**: Reply in a topic to prompt the agent, answer blocked dialogs with inline buttons or short keys (`1`, `y`, `n`, `enter`, `esc`), send photos/documents/voice notes, or run `/screen`, `/keys`, `/git`, `/status`, `/options`, `/share`.
- **Optional Herdr App sidebar mod** (`mod/herdr-telegram`): Shows a live green status dot in the Herdr sidebar, auto-starts the daemon when Herdr opens, and provides a click popup to start/stop/restart or send a test message.

---

## Quick Install

### Prerequisites

- **Herdr Desktop App** (`herdr-app`) and **`herdr-core` (`hc`)** installed and on `PATH`
- A Telegram Bot Token from [@BotFather](https://t.me/BotFather) (recommended: **Bot Settings → Group Privacy → Turn off**)
- A Telegram Supergroup with **Topics** enabled

### 1. Install `herdr-app-tg` + Herdr App Mod

**Windows (PowerShell):**
```powershell
irm https://raw.githubusercontent.com/tino926/herdr-app-telegram/main/scripts/install-herdr-app.ps1 | iex
```

**macOS / Linux:**
```sh
curl -fsSL https://raw.githubusercontent.com/tino926/herdr-app-telegram/main/scripts/install-herdr-app.sh | sh
```

**Or build from source (requires Go 1.26+):**
```sh
git clone https://github.com/tino926/herdr-app-telegram.git
cd herdr-app-telegram
go build -o bin/herdr-app-tg ./cmd/herdr-tg
```
Then copy `mod/herdr-telegram/` to `~/.config/herdr-app/mods/herdr-telegram/`.

### 2. Pair your Telegram Bot & Group

```sh
herdr-app-tg setup
```

1. Paste your `@BotFather` token (hidden input).
2. Open the printed `https://t.me/<your_bot>?start=...` link, tap **Start**, and tap **Choose group** to pick your forum group (grants *Manage topics*, *Delete messages*, *Pin messages*).
3. Confirm to save `~/.config/herdr-app-telegram/config.json` and start the daemon.

> Tip: Mute the Telegram group so status icon updates don't ring; agent questions that need your answer still ring in your private chat with the bot.

---

## Add the Status Bar to a Custom Herdr Layout (Optional)

In your Herdr layout JSON (e.g. `~/.config/herdr-app/layouts/anygrid.json`), add a `block` in the sidebar:

```json
{
  "id": "telegram-status",
  "type": "block",
  "content": { "mod": "herdr-telegram" },
  "size": { "px": 30 }
}
```

Once placed, Herdr App automatically starts `herdr-app-tg` via `hc` on launch (toggleable in the popup menu) and adds `Telegram: Start/Stop/Restart/Send test` commands to the Command Palette.

---

## CLI Commands

```sh
herdr-app-tg setup       # Interactive bot & group pairing wizard
herdr-app-tg start       # Start background daemon
herdr-app-tg stop        # Stop daemon
herdr-app-tg restart     # Restart daemon
herdr-app-tg status      # Show live daemon status
herdr-app-tg doctor      # Run diagnostic checks
herdr-app-tg logs        # Tail daemon.log
herdr-app-tg send-test   # Send a test message to General
herdr-app-tg daemon      # Run in foreground (for hc / systemd / supervisors)
```

### Custom Config / State Paths

By default, config lives in `~/.config/herdr-app-telegram/` and state/logs/media inbox live in `~/.config/herdr-app-telegram/state/`.
You can override them with environment variables:

- `HERDR_APP_TG_CONFIG_DIR`
- `HERDR_APP_TG_STATE_DIR` (or place a single-line path in `<config_dir>/state_dir.txt`)

---

## Credits & License

This project is adapted for **Herdr Desktop App / `herdr-core` (`hc`)** from [permgps/herdr-telegram-agents](https://github.com/permgps/herdr-telegram-agents) by Alexander (`permgps`).

Licensed under the [MIT License](LICENSE).
