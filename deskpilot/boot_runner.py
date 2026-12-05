"""Phase 1 boot sequence orchestration."""

from __future__ import annotations

import asyncio
from typing import Any

try:
    from deskpilot.boot_tasks import (
        audit_floorp_bookmarks,
        check_winget_updates,
        clean_temp_directory,
        fetch_today_agenda,
    )
except ModuleNotFoundError:
    audit_floorp_bookmarks = None  # type: ignore[assignment]
    check_winget_updates = None  # type: ignore[assignment]
    clean_temp_directory = None  # type: ignore[assignment]
    fetch_today_agenda = None  # type: ignore[assignment]
from deskpilot.config import Settings
from deskpilot.state import BootState
from deskpilot.ui.progress import BOOT_TASK_LABELS, current_sink


async def run_phase1_boot_sequence(settings: Settings) -> BootState:
    """Concurrently execute all Phase 1 boot tasks and populate BootState.

    Runs system hygiene, winget updates check,
    and Google Calendar agenda briefing concurrently using asyncio.gather.
    Floorp bookmark audit is decoupled from boot and runs on-demand via option [3].
    """
    state = BootState()

    async def _tracked(label: str, coro: Any) -> Any:
        """Await one boot task, reporting status to the active boot sink if any.

        With no sink installed (as in the test suite) this is a pure
        pass-through: exceptions are re-raised unchanged, so
        gather(return_exceptions=True) keeps producing identical results.
        """
        sink = current_sink()
        if sink is not None:
            sink.begin(label)
        try:
            result = await coro
        except Exception as exc:
            if sink is not None:
                sink.fail(label, str(exc))
            raise
        if sink is not None:
            sink.finish(label)
        return result

    # Execute Phase 1 tasks concurrently via asyncio.gather
    boot_coros: list[Any] = [
        _tracked(BOOT_TASK_LABELS[0], clean_temp_directory(config=settings.temp_cleaner)),
        _tracked(BOOT_TASK_LABELS[1], check_winget_updates(config=settings.winget)),
        _tracked(BOOT_TASK_LABELS[2], fetch_today_agenda(config=settings.calendar)),
    ]

    news_enabled = getattr(settings, "news", None) and settings.news.enabled
    if news_enabled:
        from deskpilot.boot_tasks.news_digest import fetch_today_news
        store_inst = None
        if getattr(settings, "storage", None) and settings.storage.enabled:
            try:
                from deskpilot.storage.store import get_store
                store_inst = get_store(settings.get_resolved_storage_path())
            except Exception:
                pass
        boot_coros.append(fetch_today_news(enabled=True, store=store_inst))

    results = await asyncio.gather(*boot_coros, return_exceptions=True)

    if news_enabled:
        temp_res, winget_res, cal_res, news_res = results
        if isinstance(news_res, Exception):
            state.today_news = None
        else:
            state.today_news = news_res
    else:
        temp_res, winget_res, cal_res = results
        state.today_news = None

    # 1. System hygiene (Daily 24h Temp + Auto Monthly SystemCare if 30 days elapsed)
    if isinstance(temp_res, Exception):
        state.add_error(f"System hygiene task failed: {temp_res}")
    else:
        state.system_hygiene = temp_res
        if (
            getattr(settings.temp_cleaner, "monthly_deep_clean_enabled", False)
            and getattr(settings, "storage", None)
            and settings.storage.enabled
        ):
            try:
                from deskpilot.daemon import record_monthly_hygiene_run, should_trigger_monthly_hygiene
                from deskpilot.storage.store import get_store

                store = get_store(settings.get_resolved_storage_path())
                if should_trigger_monthly_hygiene(store, cadence_days=settings.temp_cleaner.monthly_cadence_days):
                    deep_res = await run_deep_systemcare_hygiene(config=settings.temp_cleaner)
                    state.system_hygiene.merge(deep_res)
                    record_monthly_hygiene_run(store)
            except Exception as exc:
                state.add_error(f"Monthly deep SystemCare check failed: {exc}")

    # 2. Winget updates
    if isinstance(winget_res, Exception):
        state.add_error(f"Winget updates check failed: {winget_res}")
    else:
        state.winget_updates = winget_res

    # 3. Google Calendar agenda
    if isinstance(cal_res, Exception):
        state.add_error(f"Calendar briefing failed: {cal_res}")
    else:
        state.calendar_agenda = cal_res

    # Storage Checkpoint Pruning (Boot Hygiene)
    if getattr(settings, "storage", None) and settings.storage.enabled:
        try:
            from deskpilot.storage.maintenance import prune_stale_checkpoints

            await asyncio.to_thread(
                prune_stale_checkpoints,
                db_path=settings.get_resolved_storage_path(),
                max_age_days=settings.storage.checkpoint_retention_days,
            )
        except Exception as exc:
            state.add_error(f"Storage checkpoint pruning failed: {exc}")

    return state


