from __future__ import annotations

import os
import time
from pathlib import Path
from unittest.mock import MagicMock, patch
import pytest

from deskpilot.config import Settings
from deskpilot.daemon import (
    DAEMON_NAMESPACE,
    MEMORY_CLEANUP_LAST_TRIGGER_KEY,
    SCREENSHOTS_LAST_ALERT_KEY,
    count_eligible_downloads,
    count_eligible_screenshots,
    record_downloads_triage_run,
    record_memory_cleanup_run,
    record_screenshot_alert,
    run_daemon_tick,
    should_trigger_downloads_triage,
    should_trigger_periodic_memory_clean,
    should_trigger_screenshot_alert,
)
from deskpilot.storage.store import SQLiteStore


def test_count_eligible_screenshots(tmp_path: Path):
    screenshots_dir = tmp_path / "Screenshots"
    screenshots_dir.mkdir()
    (screenshots_dir / "shot1.png").write_text("dummy")
    (screenshots_dir / "shot2.jpg").write_text("dummy")
    (screenshots_dir / "shot3.webp").write_text("dummy")
    (screenshots_dir / "shot4.bmp").write_text("dummy")
    (screenshots_dir / ".hidden.png").write_text("hidden")
    (screenshots_dir / "~temp.png").write_text("temp")
    (screenshots_dir / "not_an_image.txt").write_text("text")

    res = count_eligible_screenshots(screenshots_dir)
    assert len(res) == 4
    filenames = {p.name for p in res}
    assert {"shot1.png", "shot2.jpg", "shot3.webp", "shot4.bmp"} == filenames


def test_count_eligible_downloads(tmp_path: Path):
    downloads_dir = tmp_path / "Downloads"
    downloads_dir.mkdir()
    assert count_eligible_downloads(downloads_dir) == []

    old = time.time() - 3600
    for name in ("setup.exe", "archive.zip", ".hidden", "movie.mp4.crdownload", "desktop.ini"):
        (downloads_dir / name).write_text("x")
        os.utime(downloads_dir / name, (old, old))
    (downloads_dir / "fresh.pdf").write_text("just downloaded")
    (downloads_dir / "SubDir").mkdir()

    res = count_eligible_downloads(downloads_dir)
    assert len(res) == 2
    # Fresh file counts once the minimum age is disabled; partial download never does
    assert len(count_eligible_downloads(downloads_dir, min_age_seconds=0)) == 3
    filenames = {p.name for p in res}
    assert "setup.exe" in filenames
    assert "archive.zip" in filenames
    assert ".hidden" not in filenames


def test_downloads_cadence_trigger(tmp_path: Path):
    db_file = tmp_path / "test_store.db"
    store = SQLiteStore(db_path=db_file)

    assert should_trigger_downloads_triage(store, cadence_days=5) is True
    record_downloads_triage_run(store)
    assert should_trigger_downloads_triage(store, cadence_days=5) is False

    from deskpilot.daemon import DAEMON_NAMESPACE, DOWNLOADS_LAST_TRIGGER_KEY
    six_days_ago = time.time() - (6 * 86400)
    store.put(DAEMON_NAMESPACE, DOWNLOADS_LAST_TRIGGER_KEY, {"timestamp": six_days_ago})

    assert should_trigger_downloads_triage(store, cadence_days=5) is True



def test_screenshot_alert_cooldown(tmp_path: Path):
    store = SQLiteStore(db_path=tmp_path / "shots_cooldown.db")
    assert should_trigger_screenshot_alert(store, cooldown_seconds=3600) is True
    record_screenshot_alert(store)
    assert should_trigger_screenshot_alert(store, cooldown_seconds=3600) is False

    two_hours_ago = time.time() - 7200
    store.put(DAEMON_NAMESPACE, SCREENSHOTS_LAST_ALERT_KEY, {"timestamp": two_hours_ago})
    assert should_trigger_screenshot_alert(store, cooldown_seconds=3600) is True



def test_sqlite_store_wal_and_busy_timeout(tmp_path: Path):
    store = SQLiteStore(db_path=tmp_path / "wal_check.db")
    conn = store._get_connection()
    try:
        mode = conn.execute("PRAGMA journal_mode;").fetchone()[0]
        timeout = conn.execute("PRAGMA busy_timeout;").fetchone()[0]
        assert str(mode).lower() == "wal"
        assert int(timeout) == 5000
    finally:
        conn.close()


def test_power_config_defaults():
    from deskpilot.config import Settings

    s = Settings()
    assert s.power.enabled is True
    assert s.power.gaming_plan == "8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c"
    assert s.power.normal_plan == "381b4222-f694-41f0-9685-ff5bb260df2e"



@pytest.mark.skipif(os.name != "nt", reason="Windows file attributes only")
def test_count_eligible_downloads_skips_windows_hidden_files(tmp_path: Path):
    import subprocess

    (tmp_path / "hidden.pdf").write_text("x")
    (tmp_path / "visible.pdf").write_text("x")
    subprocess.run(["attrib", "+h", str(tmp_path / "hidden.pdf")], check=True)
    res = count_eligible_downloads(tmp_path, min_age_seconds=0)
    assert [p.name for p in res] == ["visible.pdf"]


def test_auto_sort_downloads_sorts_without_deleting(tmp_path: Path):
    from deskpilot.daemon import auto_sort_downloads

    old = time.time() - 3600
    for name in ("pic.png", "doc.pdf", "doc (1).pdf"):
        (tmp_path / name).write_text("data")
        os.utime(tmp_path / name, (old, old))
    (tmp_path / "fresh.zip").write_text("fresh")

    moved, pending_deletes = auto_sort_downloads(tmp_path, installer_max_age_days=30, min_file_age_minutes=10)
    assert moved == 2
    assert pending_deletes == 1
    assert (tmp_path / "Images" / "pic.png").exists()
    assert (tmp_path / "Documents" / "doc.pdf").exists()
    assert (tmp_path / "doc (1).pdf").exists()  # duplicate NOT deleted by auto-sort
    assert (tmp_path / "fresh.zip").exists()  # recent file skipped
