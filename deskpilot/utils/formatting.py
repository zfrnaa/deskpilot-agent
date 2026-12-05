"""Formatting helpers."""

from __future__ import annotations


def format_bytes(num_bytes: int) -> str:
    """Format bytes into human-readable representation."""
    val = float(num_bytes)
    for unit in ("B", "KB", "MB", "GB", "TB"):
        if abs(val) < 1024.0:
            return f"{val:.1f} {unit}" if unit != "B" else f"{int(val)} B"
        val /= 1024.0
    return f"{val:.1f} PB"
