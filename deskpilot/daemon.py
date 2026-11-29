"""Background watcher daemon for DeskPilot."""

from __future__ import annotations

import asyncio
import os
import time
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

from deskpilot.boot_tasks.memory_manager import (
    detect_active_game,
    get_system_memory_status,
    perform_game_standby_purge,
    perform_periodic_memory_cleanup,
)
from deskpilot.boot_tasks.power_manager import (
    get_active_power_plan_guid,
    resolve_power_plan_guid,
    set_power_plan,
)
from deskpilot.config import Settings
from deskpilot.storage.store import SQLiteStore
from deskpilot.ui.notifications import send_windows_toast


DAEMON_NAMESPACE = ("daemon", "cadence")
DOWNLOADS_LAST_TRIGGER_KEY = "downloads_last_triage_ts"
MONTHLY_HYGIENE_LAST_TRIGGER_KEY = "monthly_hygiene_last_run_ts"
MEMORY_CLEANUP_LAST_TRIGGER_KEY = "memory_cleanup_last_run_ts"
SCREENSHOTS_LAST_ALERT_KEY = "screenshots_last_alert_ts"
GAME_PREVIOUS_ACTIVE_KEY = "game_previous_active_name"
POWER_ACTIVE_MODE_KEY = "power_active_mode"

HIGH_MEMORY_COOLDOWN_SECONDS = 300
DEFAULT_SCREENSHOT_ALERT_COOLDOWN_SECONDS = 3600


def should_trigger_monthly_hygiene(
    store: SQLiteStore,
    cadence_days: int = 30,
) -> bool:
    """Check if the 30-day monthly SystemCare hygiene cadence has elapsed."""
    item = store.get(DAEMON_NAMESPACE, MONTHLY_HYGIENE_LAST_TRIGGER_KEY)
    now_ts = time.time()
    if item is None:
        return True

    last_ts = item.value.get("timestamp", 0)
    seconds_threshold = cadence_days * 86400
    return (now_ts - last_ts) >= seconds_threshold


def record_monthly_hygiene_run(store: SQLiteStore) -> None:
    """Record timestamp of the monthly SystemCare deep hygiene execution."""
    store.put(
        DAEMON_NAMESPACE,
        MONTHLY_HYGIENE_LAST_TRIGGER_KEY,
        {"timestamp": time.time(), "recorded_at": datetime.now(timezone.utc).isoformat()},
    )


def should_trigger_periodic_memory_clean(
    store: SQLiteStore,
    cadence_minutes: int = 30,
    memory_load_threshold: int = 75,
) -> bool:
    """Check if periodic memory cleanup is due (by time or high memory load with cooldown)."""
    item = store.get(DAEMON_NAMESPACE, MEMORY_CLEANUP_LAST_TRIGGER_KEY)
    if item is None:
        return True

    now_ts = time.time()
    last_ts = item.value.get("timestamp", 0)
    if last_ts <= 0:
        return True

    elapsed = now_ts - last_ts

    # 1. High memory load threshold check (gated by short cooldown)
    mem_stat = get_system_memory_status()
    if memory_load_threshold > 0 and mem_stat.memory_load_percent >= memory_load_threshold:
        return elapsed >= HIGH_MEMORY_COOLDOWN_SECONDS

    # 2. Time cadence check
    seconds_threshold = cadence_minutes * 60
    return elapsed >= seconds_threshold


def record_memory_cleanup_run(store: SQLiteStore) -> None:
    """Update last run timestamp for periodic memory cleanup."""
    store.put(
        DAEMON_NAMESPACE,
        MEMORY_CLEANUP_LAST_TRIGGER_KEY,
        {"timestamp": time.time(), "recorded_at": datetime.now(timezone.utc).isoformat()},
    )


def count_eligible_screenshots(screenshots_dir: Path) -> list[Path]:
    """Return list of unorganized image files in the screenshots directory."""
    if not screenshots_dir.exists() or not screenshots_dir.is_dir():
        return []
    valid_exts = {".png", ".jpg", ".jpeg", ".webp", ".bmp"}
    return [
        p
        for p in screenshots_dir.iterdir()
        if p.is_file() and not p.name.startswith((".", "~")) and p.suffix.lower() in valid_exts
    ]


def should_trigger_screenshot_alert(
    store: SQLiteStore,
    cooldown_seconds: int = DEFAULT_SCREENSHOT_ALERT_COOLDOWN_SECONDS,
) -> bool:
    """Check if the screenshot threshold alert cooldown has elapsed."""
    item = store.get(DAEMON_NAMESPACE, SCREENSHOTS_LAST_ALERT_KEY)
    if item is None:
        return True

    last_ts = item.value.get("timestamp", 0)
    if last_ts <= 0:
        return True

    return (time.time() - last_ts) >= cooldown_seconds


def record_screenshot_alert(store: SQLiteStore) -> None:
    """Record timestamp of the last dispatched screenshot threshold alert."""
    store.put(
        DAEMON_NAMESPACE,
        SCREENSHOTS_LAST_ALERT_KEY,
        {"timestamp": time.time(), "recorded_at": datetime.now(timezone.utc).isoformat()},
    )


DOWNLOADS_MIN_FILE_AGE_SECONDS = 10 * 60
DOWNLOADS_PARTIAL_EXTENSIONS = {".crdownload", ".part", ".partial", ".download", ".opdownload", ".tmp"}


def count_eligible_downloads(
    downloads_dir: Path,
    min_age_seconds: float = DOWNLOADS_MIN_FILE_AGE_SECONDS,
) -> list[Path]:
    """Return unorganized top-level files in the downloads directory that are ready to sort.

    Skips hidden/temp files, in-progress partial downloads, and files modified within
    ``min_age_seconds`` (mirrors CountEligibleDownloads in the Go daemon).
    """
    if not downloads_dir.exists() or not downloads_dir.is_dir():
        return []
    now = time.time()
    eligible: list[Path] = []
    for p in downloads_dir.iterdir():
        if not p.is_file() or p.name.startswith((".", "~")) or p.name.lower() in ("desktop.ini", "thumbs.db"):
            continue
        if p.suffix.lower() in DOWNLOADS_PARTIAL_EXTENSIONS:
            continue
        try:
            st = p.stat()
            if getattr(st, "st_file_attributes", 0) & 0x6:  # Windows HIDDEN | SYSTEM
                continue
            if now - st.st_mtime < min_age_seconds:
                continue
        except OSError:
            continue
        eligible.append(p)
    return eligible


def auto_sort_downloads(
    downloads_dir: Path,
    installer_max_age_days: int = 30,
    min_file_age_minutes: int = 10,
) -> tuple[int, int]:
    """Sort eligible top-level files into category folders without deleting anything.

    Returns (files_sorted, pending_deletions_count).
    """
    from deskpilot.agent_tasks.downloads_agent.actions import (
        assemble_action_plan,
        categorize_items,
        execute_approved_actions,
        scan_directory,
    )

    items, _ = scan_directory(downloads_dir)
    if not items:
        return 0, 0
    categorized = categorize_items(
        items,
        installer_max_age_days=installer_max_age_days,
        min_file_age_minutes=min_file_age_minutes,
    )
    plan = assemble_action_plan(categorized)
    sort_keys = [k for k in plan if k.startswith("sort_")]
    pending_deletes = sum(len(v) for k, v in plan.items() if k.startswith("delete_"))
    if not sort_keys:
        return 0, pending_deletes
    _, moved, _ = execute_approved_actions(categorized, sort_keys, sort_root=downloads_dir)
    return moved, pending_deletes


def should_trigger_downloads_triage(
    store: SQLiteStore,
    cadence_days: int = 5,
) -> bool:
    """Check if downloads triage cadence has elapsed."""
    item = store.get(DAEMON_NAMESPACE, DOWNLOADS_LAST_TRIGGER_KEY)
    now_ts = time.time()
    if item is None:
        return True

    last_ts = item.value.get("timestamp", 0)
    seconds_threshold = cadence_days * 86400
    return (now_ts - last_ts) >= seconds_threshold


def record_downloads_triage_run(store: SQLiteStore) -> None:
    """Update last run timestamp for downloads triage in store."""
    store.put(
        DAEMON_NAMESPACE,
        DOWNLOADS_LAST_TRIGGER_KEY,
        {"timestamp": time.time(), "recorded_at": datetime.now(timezone.utc).isoformat()},
    )


class DaemonCycleResult:
    """Summary of checks executed during a daemon polling iteration."""

    def __init__(
        self,
        screenshots_count: int = 0,
        screenshot_triggered: bool = False,
        downloads_triggered: bool = False,
        game_standby_purged: bool = False,
        memory_cleanup_triggered: bool = False,
        active_game: str | None = None,
        power_plan_switched: str | None = None,
    ):
        self.screenshots_count = screenshots_count
        self.screenshot_triggered = screenshot_triggered
        self.downloads_triggered = downloads_triggered
        self.game_standby_purged = game_standby_purged
        self.memory_cleanup_triggered = memory_cleanup_triggered
        self.active_game = active_game
        self.power_plan_switched = power_plan_switched


def sync_power_plan(
    settings: Settings,
    store: SQLiteStore,
    active_game: str | None = None,
) -> tuple[str | None, str | None]:
    """Reconcile Windows power plan with active game state and SQLite store."""
    power_cfg = getattr(settings, "power", None)
    if not (power_cfg and power_cfg.enabled):
        return active_game, None

    mem_cfg = getattr(settings, "memory", None)
    if active_game is None:
        active_game = detect_active_game(mem_cfg.game_processes if mem_cfg else None)

    target_mode = "gaming" if active_game else "normal"
    prev_mode_item = store.get(DAEMON_NAMESPACE, POWER_ACTIVE_MODE_KEY)
    prev_mode = prev_mode_item.value.get("mode") if prev_mode_item else None

    target_plan = power_cfg.gaming_plan if target_mode == "gaming" else power_cfg.normal_plan
    target_guid = resolve_power_plan_guid(target_plan)
    active_guid = get_active_power_plan_guid()

    if prev_mode != target_mode or (target_guid and active_guid and active_guid != target_guid):
        ok, _ = set_power_plan(target_plan)
        if ok:
            store.put(DAEMON_NAMESPACE, POWER_ACTIVE_MODE_KEY, {"mode": target_mode})
            return active_game, target_mode

    return active_game, None


async def run_daemon_tick(
    settings: Settings,
    store: SQLiteStore,
    screenshot_threshold: int = 10,
    downloads_cadence_days: int = 5,
    send_notifications: bool = True,
) -> DaemonCycleResult:
    """Perform a single daemon check cycle across screenshots, downloads, and memory/game state."""
    result = DaemonCycleResult()

    # 1. Memory Management & Game Launch Standby Purge
    mem_cfg = getattr(settings, "memory", None)
    if mem_cfg and mem_cfg.enabled:
        active_game = detect_active_game(mem_cfg.game_processes)
        result.active_game = active_game

        prev_game_item = store.get(DAEMON_NAMESPACE, GAME_PREVIOUS_ACTIVE_KEY)
        prev_game = prev_game_item.value.get("name") if prev_game_item else None

        # Game just launched (newly detected in this tick)
        if active_game and active_game != prev_game:
            if mem_cfg.standby_purge_on_game:
                clean_res = perform_game_standby_purge(mem_cfg.game_processes)
                result.game_standby_purged = clean_res.standby_purged
                if send_notifications:
                    send_windows_toast(
                        title="DeskPilot Gaming Optimization",
                        message=f"{active_game.upper()} detected. Purged Windows Standby RAM cache for smooth gameplay.",
                        action_command="deskpilot://open",
                    )
            store.put(DAEMON_NAMESPACE, GAME_PREVIOUS_ACTIVE_KEY, {"name": active_game})
        elif not active_game and prev_game:
            # Game was closed
            store.put(DAEMON_NAMESPACE, GAME_PREVIOUS_ACTIVE_KEY, {"name": None})

        # Periodic Memory Maintenance (ONLY when NOT gaming!)
        if not active_game and mem_cfg.periodic_cleanup_enabled:
            if should_trigger_periodic_memory_clean(
                store,
                cadence_minutes=mem_cfg.periodic_interval_minutes,
                memory_load_threshold=mem_cfg.high_memory_load_threshold_percent,
            ):
                perform_periodic_memory_cleanup(mem_cfg.game_processes, force_even_if_gaming=False)
                record_memory_cleanup_run(store)
                result.memory_cleanup_triggered = True

    # 1b. Dynamic Power Plan Switching
    active_game_for_power, switched_mode = sync_power_plan(
        settings, store, active_game=result.active_game
    )
    if result.active_game is None:
        result.active_game = active_game_for_power
    if switched_mode is not None:
        result.power_plan_switched = switched_mode

    # 2. Inspect screenshots directory
    screenshots_dir = settings.screenshots.get_resolved_directory()
    eligible_screens = count_eligible_screenshots(screenshots_dir)
    result.screenshots_count = len(eligible_screens)

    if result.screenshots_count >= screenshot_threshold and should_trigger_screenshot_alert(store):
        result.screenshot_triggered = True
        if send_notifications:
            send_windows_toast(
                title="DeskPilot Triage Alert",
                message=f"Accumulated {result.screenshots_count} screenshots. Run DeskPilot triage to organize them into Notion/archive.",
                action_command="deskpilot://open",
            )
        record_screenshot_alert(store)

    # 3. Inspect downloads cadence
    if should_trigger_downloads_triage(store, cadence_days=downloads_cadence_days):
        downloads_dir = settings.downloads.get_resolved_directory()
        eligible_downloads = count_eligible_downloads(downloads_dir)
        if len(eligible_downloads) > 0:
            result.downloads_triggered = True
            if settings.daemon.auto_sort_on_cadence:
                moved, pending_deletes = auto_sort_downloads(
                    downloads_dir,
                    installer_max_age_days=settings.downloads.stale_days,
                )
                if send_notifications and (moved > 0 or pending_deletes > 0):
                    msg = f"Sorted {moved} files into category folders."
                    if pending_deletes > 0:
                        msg += f" {pending_deletes} duplicates/stale installers waiting for review."
                    send_windows_toast(
                        title="Downloads Auto-Sorted",
                        message=msg,
                        action_command="deskpilot://open",
                    )
            elif send_notifications:
                send_windows_toast(
                    title="DeskPilot Downloads Maintenance",
                    message=f"It's been {downloads_cadence_days} days since your last downloads triage ({len(eligible_downloads)} files found). Run DeskPilot to organize recent files.",
                    action_command="deskpilot://open",
                )
        record_downloads_triage_run(store)

    return result


async def run_daemon_loop(
    settings: Settings,
    store: SQLiteStore,
    poll_interval_seconds: int = 60,
    screenshot_threshold: int = 10,
    downloads_cadence_days: int = 5,
    stop_event: asyncio.Event | None = None,
) -> None:
    """Continuous background loop executing daemon checks."""
    while True:
        if stop_event is not None and stop_event.is_set():
            break
        await run_daemon_tick(
            settings,
            store,
            screenshot_threshold=screenshot_threshold,
            downloads_cadence_days=downloads_cadence_days,
            send_notifications=True,
        )
        try:
            if stop_event is not None:
                await asyncio.wait_for(stop_event.wait(), timeout=poll_interval_seconds)
                break
            else:
                await asyncio.sleep(poll_interval_seconds)
        except asyncio.TimeoutError:
            pass
