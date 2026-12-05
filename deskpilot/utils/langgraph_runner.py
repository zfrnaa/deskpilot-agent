"""Reusable LangGraph checkpointer, store, thread config, and HITL runner utilities."""

from __future__ import annotations

import contextlib
import uuid
from collections.abc import Iterator, Sequence
from pathlib import Path
from typing import Any

from langgraph.checkpoint.base import BaseCheckpointSaver
from langgraph.graph.state import CompiledStateGraph
from langgraph.store.base import BaseStore

from deskpilot.storage.checkpointer import get_sqlite_checkpointer
from deskpilot.storage.store import get_store


@contextlib.contextmanager
def open_checkpointer(db_path: Path | None = None) -> Iterator[BaseCheckpointSaver]:
    """Open a SQLite-backed LangGraph checkpointer and close its connection on exit."""
    saver = get_sqlite_checkpointer(db_path=db_path)
    try:
        yield saver
    finally:
        conn = getattr(saver, "conn", None)
        if conn is not None:
            try:
                conn.close()
            except Exception:
                pass


def resolve_store(settings: Any | None = None, store: BaseStore | None = None) -> BaseStore:
    """Return the provided store or initialize the default SQLiteStore from settings."""
    if store is not None:
        return store
    storage_path_fn = getattr(settings, "get_resolved_storage_path", None) if settings is not None else None
    if callable(storage_path_fn):
        return get_store(storage_path_fn())
    return get_store()


def build_thread_config(
    *,
    run_name: str,
    tags: Sequence[str] | None = None,
    metadata: dict[str, Any] | None = None,
    thread_id: str | None = None,
    include_thread_id: bool = False,
) -> dict[str, Any]:
    """Build a LangGraph runnable config with optional thread_id for checkpointing."""
    config: dict[str, Any] = {"run_name": run_name}
    if tags is not None:
        config["tags"] = list(tags)
    if metadata is not None:
        config["metadata"] = dict(metadata)
    if include_thread_id or thread_id is not None:
        config["configurable"] = {"thread_id": thread_id or str(uuid.uuid4())}
    return config


def extract_interrupts(result: Any) -> list[Any]:
    """Extract LangGraph ``__interrupt__`` payloads from an invoke result."""
    if not isinstance(result, dict):
        return []
    raw = result.get("__interrupt__")
    if raw is None:
        return []
    if isinstance(raw, (list, tuple)):
        return list(raw)
    return [raw]


async def run_graph_with_hitl(
    graph: CompiledStateGraph,
    initial_state: Any,
    *,
    run_name: str,
    tags: Sequence[str] | None = None,
    metadata: dict[str, Any] | None = None,
    thread_id: str | None = None,
    checkpointer: Any = None,
) -> Any:
    """Invoke a compiled LangGraph workflow with standardized thread/checkpointer config."""
    config = build_thread_config(
        run_name=run_name,
        tags=tags,
        metadata=metadata,
        thread_id=thread_id,
        include_thread_id=checkpointer is not None or thread_id is not None,
    )
    return await graph.ainvoke(initial_state, config=config)


async def resume_graph_with_hitl(
    graph: CompiledStateGraph,
    thread_id: str,
    *,
    run_name: str,
    tags: Sequence[str] | None = None,
    metadata: dict[str, Any] | None = None,
    state_updates: dict[str, Any] | None = None,
) -> Any:
    """Resume an interrupted LangGraph workflow, optionally updating state first."""
    config = build_thread_config(
        run_name=run_name,
        tags=tags,
        metadata=metadata,
        thread_id=thread_id,
        include_thread_id=True,
    )
    if state_updates is not None:
        graph.update_state(config, state_updates)
    return await graph.ainvoke(None, config=config)
