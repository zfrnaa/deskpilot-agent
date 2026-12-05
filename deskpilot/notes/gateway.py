"""Notes gateway protocol and backend factory."""

from __future__ import annotations

from typing import Any, Protocol, runtime_checkable


@runtime_checkable
class NotesGateway(Protocol):
    """Protocol defining core note-storage operations across backends."""

    def save_screenshot_note(self, item: Any, **kwargs: Any) -> dict[str, Any]:
        """Persist a triaged screenshot note to the backend."""
        ...

    def search_notes(self, query: str, **kwargs: Any) -> list[dict[str, Any]]:
        """Search existing notes matching *query*."""
        ...

    def fetch_read_later(self, **kwargs: Any) -> list[Any]:
        """Fetch unread / read-later items from the backend."""
        ...


def get_notes_gateway(backend: str = "notion", **kwargs: Any) -> NotesGateway:
    """Instantiate a NotesGateway for the requested *backend*."""
    normalized = backend.strip().lower()
    if normalized == "notion":
        from deskpilot.notes.notion_adapter import NotionAdapter

        return NotionAdapter(**kwargs)
    if normalized == "obsidian":
        raise NotImplementedError("Obsidian backend not yet implemented")
    raise ValueError(f"Unsupported notes backend: {backend!r}")
