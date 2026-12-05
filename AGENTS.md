# DeskPilot Project Guidelines

## Dual-Runtime Daemon Parity (Go + Python)
- DeskPilot runs a native Go background daemon (`daemon/`) for deterministic OS/system tasks (`--sync-power`, `--clear-ram`, rule-based downloads sorting, and watchers) and Python (`deskpilot/`) for AI & integrations (AI screenshot triage, voice briefing, Notion, LangSmith), sharing the same SQLite state store.
- Whenever modifying cadence checks, threshold logic, or state timestamps for shared watchers, update the Go daemon (`daemon/internal/watcher/watcher_test.go`) and any remaining Python CLI helpers (`tests/test_daemon.py`).

## Notification & Cadence Hygiene
- Gate periodic hygiene notifications on actionable work (e.g., verify eligible items > 0 before dispatching a toast/alert).
- Always advance the corresponding SQLite cadence timestamp when an alert is dispatched, when a folder is confirmed clean, or when the user runs the triage action manually from the CLI—preventing repeated nagging alerts within the same cadence window.

## Branding & Phrasing Invariants
- Use **time-neutral phrasing** (`"today"`, `"today's"`, `"day"`) across UI banners, TUI cards, voice briefings, docs, and config comments. Avoid hardcoded `"morning"` references.
- Refer to the background service as **`DeskPilot Daemon`** (omit the word `"Autonomous"`).

## Dynamic Power Plan & Gaming Guard
- When syncing Windows power plans (`daemon/internal/power/sync_windows.go`), reconcile against the **actual active Windows power plan** (`powercfg`), not only cached in-memory gaming state transitions—so external plan changes self-heal on the next tick.
- Game detection (`daemon/internal/power/sync_windows.go`) combines fullscreen window checks, launcher child-process inspection, and Steam library paths; add unit tests in `daemon/internal/power/sync_test.go` when extending detection heuristics.

## Go CLI / TUI Runtime Hygiene (`cmd/`, `internal/`)
- Explicitly load `.env` at startup before initializing OpenTelemetry/LangSmith or reading API keys (`NOTION_TOKEN`, `GEMINI_API_KEY`, `LANGSMITH_API_KEY`).
- For Bubble Tea / Lip Gloss views on transparent terminals, explicitly style all horizontal/vertical spacers, pane gaps, and modal headers/footers with the target canvas/card background color, and enforce exact vertical row budgets so the top header never clips on restored windows.
- Defer automatic voice briefings in the TUI until all async boot fetches (temp, calendar, winget, news) have completed (`f480388`).
- Validate archive entry paths against the destination directory when extracting archives (e.g., `internal/voice/piper.go`) to prevent Zip Slip path traversal.

## Test Isolation
- Keep LangSmith trace uploads disabled in `pytest` (`tests/conftest.py`) so local test runs never pollute production LangSmith projects.
