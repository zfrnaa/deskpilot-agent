"""URL validation helpers."""

from __future__ import annotations

from urllib.parse import urlparse


def is_safe_http_url(url: str | None) -> bool:
    """Return True if url is a safe http:// or https:// URL without control characters."""
    if not url or not isinstance(url, str):
        return False
    cleaned = url.strip()
    if any(ch in cleaned for ch in ("\r", "\n", "\x00")):
        return False
    try:
        parsed = urlparse(cleaned)
        return parsed.scheme.lower() in {"http", "https"} and bool(parsed.netloc)
    except Exception:
        return False
