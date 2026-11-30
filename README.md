# DeskPilot

> Windows logon cleanup, RAM and power-plan management, and on-demand file triage.

On logon, DeskPilot cleans `%TEMP%` files, purges standby RAM, checks `winget` for updates, and optionally reads today's calendar agenda aloud. Local cleanup, RAM optimization, power-plan switching, and the terminal UI require no API keys; Notion, Google Calendar, and Gemini integrations are optional.

On demand, run workflows to sort screenshots into Notion, categorize downloads before moving files, and audit or clean browser bookmarks.

---

## Preview

DeskPilot opens a terminal dashboard (System Hygiene, Package Updates, Today's Agenda, and Browser Bookmarks) and sends Windows toast notifications on logon:

<p align="center">
  <img src="assets/DeskPilotDashboard.png" alt="DeskPilot Bento Dashboard" width="49%" />
  <img src="assets/DeskPilotToast.png" alt="Startup Notification Toast" width="49%" />
</p>

---

## Architecture

DeskPilot uses a dual-runtime design sharing one SQLite state store:

<p align="center">
  <img src="assets/architecture.svg" alt="DeskPilot System Architecture" width="100%" />
</p>

1. **Go CLI, TUI & Daemon (`cmd/`, `internal/`, `daemon/`):** Handles the Bubble Tea terminal UI and deterministic OS tasks—`%TEMP%` cleanup, RAM/standby list purging (`--clear-ram`), Windows power-plan syncing (`--sync-power`), rule-based downloads sorting, and background watchers.
2. **Python AI & Integrations (`deskpilot/`):** Lazy-loaded LangGraph workflows for Gemini Vision screenshot triage, Notion reading digests, Kokoro-ONNX voice briefings, and LangSmith tracing.

---

## Core Features

| Feature | Runtime | Description |
| :--- | :---: | :--- |
| **%TEMP% & Cache Cleanup** | Go | Deletes temp files older than 24h; runs extended cache cleanup every 30 days. |
| **RAM & Standby List Purge** | Go | Trims working sets, flushes modified pages, and purges Windows Standby RAM (`--clear-ram` or `DeskPilot Daemon`). |
| **Gaming Guard & Power Sync** | Go | Detects active games (fullscreen windows, launcher child processes, Steam library paths) and syncs the Windows power plan via `powercfg` (`--sync-power`). |
| **Winget Update Check** | Go | Checks for app updates with custom exclusion filters (`ignore_packages` in `config.yaml`). |
| **Google Calendar Agenda** | Go / Python | Displays today's events, meeting links, and token status. |
| **Spoken Briefing** | Python | Reads today's summary aloud using local Kokoro-ONNX TTS. |
| **Screenshot Sorter** | Python | Categorizes screenshots with Gemini Vision and uploads them to Notion (Work Notes, Due Diligence, Brainstorm); deletes local files only after upload succeeds. |
| **Downloads Hygiene** | Go / Python | Sorts downloads into category subfolders, flags stale installers (>30d), and waits for confirmation before moving files. |
| **Browser Bookmarks Audit & Cleaner** | Go | Auto-detects installed browsers (Chrome, Edge, Brave, Vivaldi, Floorp, Firefox, Luma), audits bookmarks for duplicates, and cleans duplicate URLs and messy whitespace in titles (with `.bak` backups). |
| **Read-Later Digest** | Python | Pulls unread articles from your Notion reading list, sorted by priority. |
| **SystemCare Deep Clean** | Go | Clears developer caches (`npm`, `uv`, `pip`), browser/OS history traces, and broken startup or MuiCache registry entries. |

---

## Quickstart

### Prerequisites
- Windows 10 / 11 (64-bit)
- Go 1.22+
- Python 3.12+ and [`uv`](https://docs.astral.sh/uv/)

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
# Run the Go TUI / CLI
go run ./cmd/deskpilot

# Run the Go DeskPilot Daemon (downloads sorting, RAM purge, powercfg sync)
cd daemon && go run .

# Run Python AI workflows / classic CLI
uv run deskpilot --no-tui

# Purge Windows Standby List & trim working sets on demand
cd daemon && go run . --clear-ram

# Sync Windows power plan with active game state
cd daemon && go run . --sync-power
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

- **Pre-Execution Confirmation:** File moves and deletions pause at confirmation checkpoints until you approve them.
- **Upload-Verified Deletion:** Local screenshots are deleted only after the Notion API returns success.
- **Safe Browser Access:** Audits SQLite-based browsers (Floorp, Firefox, Luma) in read-only immutable mode to avoid file locks while running, and writes `.bak` backups before modifying any browser bookmarks file or database.
- **Scoped Registry Cleanup:** SystemCare removes only broken MuiCache entries and invalid startup items; it leaves CLSIDs and protected keys untouched.

---

## Development & Testing

```powershell
# Run Go tests (root TUI/CLI + daemon)
go test ./...
cd daemon && go test ./...

# Run Python test suite
uv run pytest
```
