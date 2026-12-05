"""Notes gateway package for DeskPilot."""

from deskpilot.notes.gateway import NotesGateway, get_notes_gateway
from deskpilot.notes.notion_adapter import NotionAdapter

__all__ = [
    "NotesGateway",
    "NotionAdapter",
    "get_notes_gateway",
]
