"""File and download filtering helpers."""

from __future__ import annotations

from pathlib import Path

PARTIAL_DOWNLOAD_EXTENSIONS = {".crdownload", ".part", ".partial", ".download", ".opdownload", ".tmp"}
WINDOWS_SHELL_FILES = {"desktop.ini", "thumbs.db"}
_WIN_HIDDEN_OR_SYSTEM = 0x2 | 0x4  # FILE_ATTRIBUTE_HIDDEN | FILE_ATTRIBUTE_SYSTEM


def is_hidden_or_system(path: Path) -> bool:
    """True if Windows marks the file as hidden or system (no-op on other platforms)."""
    try:
        attrs = getattr(path.stat(), "st_file_attributes", 0)
    except OSError:
        return False
    return bool(attrs & _WIN_HIDDEN_OR_SYSTEM)


def is_ignored_download(name: str) -> bool:
    """True for hidden/temp files and in-progress partial downloads."""
    if name.startswith((".", "~")) or name.lower() in WINDOWS_SHELL_FILES:
        return True
    return Path(name).suffix.lower() in PARTIAL_DOWNLOAD_EXTENSIONS
