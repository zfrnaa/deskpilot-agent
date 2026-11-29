# DeskPilot

> Windows logon cleanup, RAM and power-plan management, and on-demand file triage.

On logon, DeskPilot cleans `%TEMP%` files, purges standby RAM, checks `winget` for updates, and optionally reads today's calendar agenda aloud. Local cleanup, RAM optimization, power-plan switching, and the terminal UI require no API keys; Notion, Google Calendar, and Gemini integrations are optional.

On demand, run workflows to sort screenshots into Notion, categorize downloads before moving files, and audit Floorp bookmarks.

---

## Preview

DeskPilot opens a terminal dashboard (System Hygiene, Package Updates, Today's Agenda, and Floorp Bookmarks) and sends Windows toast notifications on logon:

<p align="center">
  <img src="assets/DeskPilotDashboard.png" alt="DeskPilot Bento Dashboard" width="64%" />
  <img src="assets/DeskPilotToast.png" alt="Startup Notification Toast" width="34%" />
</p>

---

## Architecture

DeskPilot separates fast logon tasks from lazy-loaded LangGraph workflows and the background `DeskPilot Daemon`:

<p align="center">
  <img src="assets/architecture.svg" alt="DeskPilot System Architecture" width="100%" />
</p>

1. **Layer 1 (Logon Tasks):** Runs `%TEMP%` cleanup, RAM purging, `winget` update checks, calendar sync, and optional local Kokoro-ONNX TTS concurrently without importing LLM packages.
2. **Layer 2 (On-Demand Workflows):** Lazy-loaded LangGraph pipelines using Google Gemini Vision, SQLite state persistence, and pre-execution confirmation prompts.
3. **DeskPilot Daemon:** Runs either as a native Go system-tray service (`daemon/`) or via Python (`uv run deskpilot --daemon`), sharing one SQLite state store (run one at a time).

---

## Core Features

| Feature | Layer | Description |
| :--- | :---: | :--- |
| **%TEMP% & Cache Cleanup** | 1 | Deletes temp files older than 24h; runs extended cache cleanup every 30 days. |
| **RAM & Standby List Purge** | 1 / Daemon | Trims working sets, flushes modified pages, and purges Windows Standby RAM (`--clear-ram` or `DeskPilot Daemon`). |
| **Gaming Guard & Power Sync** | Daemon | Detects active games (fullscreen windows, launcher child processes, Steam library paths) and syncs the Windows power plan via `powercfg`. |
| **Winget Update Check** | 1 | Checks for app updates with custom exclusion filters (`ignore_packages` in `config.yaml`). |
| **Google Calendar Agenda** | 1 | Displays today's events, meeting links, and token status. |
| **Spoken Briefing** | 1 | Reads today's summary aloud using local Kokoro-ONNX TTS. |
| **Screenshot Sorter** | 2 | Categorizes screenshots with Gemini Vision and uploads them to Notion (Work Notes, Due Diligence, Brainstorm); deletes local files only after upload succeeds. |
| **Downloads Hygiene** | 2 | Sorts downloads into category subfolders, flags stale installers (>30d), and waits for confirmation before moving files. |
| **Floorp Bookmarks Audit** | 2 | Scans for duplicates and strips tracker parameters from Floorp (Firefox-based) bookmarks in read-only mode. |
| **Read-Later Digest** | 2 | Pulls unread articles from your Notion reading list, sorted by priority. |
| **SystemCare Deep Clean** | 2 | Clears developer caches (`npm`, `uv`, `pip`), browser/OS history traces, and broken startup or MuiCache registry entries. |

---

## Quickstart

### Prerequisites
- Windows 10 / 11 (64-bit)
- Python 3.12+ and [`uv`](https://docs.astral.sh/uv/)
- Go 1.22+ (optional, only if building the native `daemon/` tray binary from source)

### 1. Install & Configure

```powershell
git clone https://github.com/your-username/deskpilot.git
cd deskpilot
uv sync
Copy-Item .env.example .env
```

- Edit `.env` to add optional keys (`GEMINI_API_KEY`, `NOTION_TOKEN`, Notion page/database IDs, and `LANGSMITH_API_KEY`). See `.env.example` for the full list.
- Edit `config.yaml` to customize directories, `winget.ignore_packages`, power plans, or daemon cadences.
- For **Google Calendar**, place your OAuth desktop client `credentials.json` in the project root; DeskPilot prompts once on first run to save `token.json`.

### 2. Usage

```powershell
# Launch interactive terminal dashboard
uv run deskpilot

# Run classic terminal interface (without Bento TUI)
uv run deskpilot --no-tui

# Purge Windows Standby List & trim working sets on demand
uv run deskpilot --clear-ram

# Silent logon boot run (Layer 1 + voice, then exits)
uv run deskpilot --startup

# Start Python DeskPilot Daemon (downloads alerts, RAM purge, powercfg sync)
uv run deskpilot --daemon
```

### 3. Windows Startup Setup

Run DeskPilot automatically at logon using the bundled PowerShell scripts:

```powershell
# Register silent background task on logon
.\scripts\register_startup.ps1

# Register interactive terminal window on logon
.\scripts\register_startup.ps1 -StartupFlag:$false

# Remove from Windows startup
.\scripts\unregister_startup.ps1
```

---

## Safeguards

- **Pre-Execution Confirmation:** File moves and deletions pause at LangGraph checkpoints until you confirm them.
- **Upload-Verified Deletion:** Local screenshots are deleted only after the Notion API returns success.
- **Read-Only Browser Access:** Opens the Floorp SQLite database in read-only immutable mode to avoid file locks while the browser is running.
- **Scoped Registry Cleanup:** SystemCare removes only broken MuiCache entries and invalid startup items; it leaves CLSIDs and protected keys untouched.

---

## Development & Testing

```powershell
# Run Python test suite
uv run pytest

# Run Go daemon tests
cd daemon && go test ./...
```
