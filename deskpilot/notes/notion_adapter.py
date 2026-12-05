"""Notion-backed implementation of NotesGateway."""

from __future__ import annotations

from typing import Any


class NotionAdapter:
    """NotesGateway adapter delegating to DeskPilot's Notion helpers."""

    def __init__(
        self,
        notion_client: Any = None,
        database_id: str = "",
        page_id: str = "",
    ) -> None:
        self.notion_client = notion_client
        self.database_id = database_id
        self.page_id = page_id

    def save_screenshot_note(self, item: Any, **kwargs: Any) -> dict[str, Any]:
        """Persist a triaged screenshot item to Notion."""
        from deskpilot.agent_tasks.screenshot_agent.notion_sync import (
            sync_screenshot_to_notion,
        )

        client = kwargs.pop("notion_client", self.notion_client)
        db_id = kwargs.pop("database_id", self.database_id)
        pg_id = kwargs.pop("page_id", self.page_id)
        return sync_screenshot_to_notion(
            notion_client=client,
            item=item,
            database_id=db_id,
            page_id=pg_id,
            **kwargs,
        )

    def search_notes(self, query: str, **kwargs: Any) -> list[dict[str, Any]]:
        """Search Notion pages/databases matching *query*."""
        if self.notion_client is None:
            return []
        response = self.notion_client.search(query=query, **kwargs)
        return list(response.get("results", []))

    def fetch_read_later(self, **kwargs: Any) -> list[Any]:
        """Fetch and parse read-later pages from a Notion database."""
        from deskpilot.agent_tasks.read_later_agent.notion_reader import (
            parse_notion_page,
        )

        if self.notion_client is None:
            return []
        db_id = kwargs.pop("database_id", self.database_id)
        if not db_id:
            return []
        response = self.notion_client.databases.query(database_id=db_id, **kwargs)
        return [parse_notion_page(page) for page in response.get("results", [])]
