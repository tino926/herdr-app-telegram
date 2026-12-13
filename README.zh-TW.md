# herdr-app-telegram

[English](README.md) | **繁體中文**

> 透過 Telegram 論壇群組（Forum Group）遠端監看與操控 **Herdr 桌面版**（`herdr-app` + `herdr-core` / `hc`）上的所有 AI coding agents——每個活躍 agent 對應一個獨立 Topic，原生涵蓋本機與所有遠端 `hc` 機器。

本專案改編自 [permgps/herdr-telegram-agents](https://github.com/permgps/herdr-telegram-agents)（MIT License），移植至 **Herdr 桌面版（`herdr-core` / `hc`）**。

---

## 主要功能

- **原生支援 Herdr 桌面版與 `herdr-core` (`hc`)**：直接透過 `hc events --json`、`hc read`、`hc send`、`hc keys` 與 `herdr-app` 溝通，不需要安裝 Herdr TUI。
- **開箱即支援多機遠端 Agent**：本機與透過 `hc machine add` 加入的所有遠端機器上的 agent，自動統一橋接到同一個 Telegram 論壇群組。
- **一 Agent 一 Topic 與即時狀態圖示**：Topic 圖示即時反映狀態（`⚡` 執行中、`✅` 閒置、`🏆` 完成、`❓` 等待回應、`🏁` 已結束），標題自動鎖定穩定的 session 名稱（如 `center · center_pc2`、`QuMinutes · QuMinutes_gpu3`）。
- **乾淨 Markdown 回覆 + 終端機用量狀態列**：自動讀取本機 transcript（Claude Code、Codex、OpenCode、Antigravity、Pi、Muse）以格式化 Markdown 推送，並在回覆最下方附上終端機即時的 `Ctx / 5h / 7d` 狀態列。
- **雙向操控與權限核准**：在 Topic 裡直接打字即可送出指令，遇到權限或選項卡住時可用 inline 按鈕或簡短回覆（`1`、`y`、`n`、`enter`、`esc`）核准；亦支援傳送圖片/檔案/語音，以及 `/screen`、`/keys`、`/git`、`/status`、`/options`、`/share` 等指令。
- **附帶 Herdr 桌面版側欄 Mod**（`mod/herdr-telegram`）：在 Herdr 側欄顯示即時連線狀態燈、開啟 Herdr 時自動拉起 daemon，並提供點擊選單與 Command Palette 指令一鍵啟停、重啟與發送測試訊息。

---

## 快速安裝

### 事前準備

- 已安裝 **Herdr 桌面版**（`herdr-app`）與 **`herdr-core`（`hc`）** 並可在 `PATH` 執行
- 向 [@BotFather](https://t.me/BotFather) 建立 Bot 取得 Token（建議設定：**Bot Settings → Group Privacy → Turn off**）
- 建立一個已開啟 **Topics（主題）** 的 Telegram Supergroup

### 1. 安裝 `herdr-app-tg` 與 Herdr App Mod

**Windows（PowerShell）：**
```powershell
irm https://raw.githubusercontent.com/tino926/herdr-app-telegram/main/scripts/install-herdr-app.ps1 | iex
```

**macOS / Linux：**
```sh
curl -fsSL https://raw.githubusercontent.com/tino926/herdr-app-telegram/main/scripts/install-herdr-app.sh | sh
```

**或從原始碼編譯（需 Go 1.26+）：**
```sh
git clone https://github.com/tino926/herdr-app-telegram.git
cd herdr-app-telegram
go build -o bin/herdr-app-tg ./cmd/herdr-tg
```
並將 `mod/herdr-telegram/` 複製到 `~/.config/herdr-app/mods/herdr-telegram/`。

### 2. 配對 Telegram Bot 與群組

```sh
herdr-app-tg setup
```

1. 貼上 `@BotFather` 提供的 Token（輸入時會隱藏顯示）。
2. 點開精靈印出的 `https://t.me/<your_bot>?start=...` 連結，按 **Start** 後點 **Choose group** 選取你的論壇群組（授權 *管理主題*、*刪除訊息*、*釘選訊息*）。
3. 確認後即會寫入 `~/.config/herdr-app-telegram/config.json` 並啟動 daemon。

> 小提示：建議把 Telegram 群組設為靜音（Mute），避免切換狀態圖示時頻繁通知；真正需要你回答的問題仍會透過與 Bot 的私訊單獨響鈴通知。

---

## 在自訂 Herdr 版面加入側欄狀態列（選用）

在你的 Herdr 版面設定檔（例如 `~/.config/herdr-app/layouts/anygrid.json`）側欄區塊加入：

```json
{
  "id": "telegram-status",
  "type": "block",
  "content": { "mod": "herdr-telegram" },
  "size": { "px": 30 }
}
```

加入後，開啟 Herdr 桌面版時就會自動透過 `hc` 啟動 `herdr-app-tg`（可在選單中開關），同時在 Command Palette 新增 `Telegram: Start/Stop/Restart/Send test` 指令。

---

## 常用 CLI 指令

```sh
herdr-app-tg setup       # 互動式配對 Bot 與群組
herdr-app-tg start       # 背景啟動 daemon
herdr-app-tg stop        # 停止 daemon
herdr-app-tg restart     # 重啟 daemon
herdr-app-tg status      # 查看 daemon 執行狀態
herdr-app-tg doctor      # 執行環境與連線診斷
herdr-app-tg logs        # 即時追蹤 daemon.log
herdr-app-tg send-test   # 發送測試訊息至 General
herdr-app-tg daemon      # 前景執行（供 hc / systemd 等管理）
```

### 自訂設定檔與暫存路徑

預設設定檔位於 `~/.config/herdr-app-telegram/`，狀態、日誌與媒體收件匣位於 `~/.config/herdr-app-telegram/state/`。可透過環境變數自訂：

- `HERDR_APP_TG_CONFIG_DIR`
- `HERDR_APP_TG_STATE_DIR`（或在 `<config_dir>/state_dir.txt` 寫入單行路徑，方便將大檔與日誌放在其他磁碟）

---

## 致謝與授權

本專案改編自 Alexander（`permgps`）的 [permgps/herdr-telegram-agents](https://github.com/permgps/herdr-telegram-agents)，針對 **Herdr 桌面版 / `herdr-core`（`hc`）** 進行移植與擴充。

採用 [MIT License](LICENSE) 授權。
