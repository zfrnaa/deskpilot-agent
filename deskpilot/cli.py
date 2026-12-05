"""DeskPilot Rich terminal dashboard and boot orchestrator CLI."""

from __future__ import annotations

import argparse
import asyncio
import sys

import langsmith
from rich.console import Console

from deskpilot.actions.menu import (
    check_tracing_health,
    execute_menu_action,
    open_notion_or_browser,
)
from deskpilot.boot_runner import run_phase1_boot_sequence
from deskpilot.config import Settings, load_settings
from deskpilot.ui import theme as ui_theme
from deskpilot.ui.dashboard import (
    _create_bookmarks_panel,
    _create_calendar_panel,
    _create_hygiene_panel,
    _create_news_panel,
    _create_winget_panel,
    _render_progress_bar,
    normalize_menu_choice,
    prompt_action_menu,
    render_dashboard,
    show_storage_status,
)
from deskpilot.ui.progress import animation_enabled, boot_animation
from deskpilot.utils.urls import is_safe_http_url as _is_safe_http_url


def parse_args(args: list[str] | None = None) -> argparse.Namespace:
    """Parse command-line arguments for DeskPilot CLI."""
    parser = argparse.ArgumentParser(
        prog="deskpilot",
        description="DeskPilot Command Center and Boot Orchestrator",
    )
    parser.add_argument(
        "--startup",
        action="store_true",
        help="Run in non-interactive startup mode (executes boot sequence, renders dashboard, and exits without waiting for user input)",
    )
    parser.add_argument(
        "--check-tracing",
        action="store_true",
        help="Run LangSmith tracing health check and connectivity diagnostic",
    )
    parser.add_argument(
        "--eval",
        action="store_true",
        help="Run agent evaluation suite and benchmark",
    )
    parser.add_argument(
        "--eval-target",
        default="downloads",
        choices=["downloads"],
        help="Agent target for evaluation",
    )
    parser.add_argument(
        "--local-only",
        action="store_true",
        help="Run evaluations locally without syncing to LangSmith",
    )
    parser.add_argument(
        "--storage-status",
        action="store_true",
        help="Display SQLite storage and cross-thread memory statistics",
    )
    parser.add_argument(
        "--tui",
        action="store_true",
        default=None,
        help="Launch the full-screen interactive modern Bento TUI dashboard",
    )
    parser.add_argument(
        "--no-tui",
        action="store_false",
        dest="tui",
        help="Launch classic Rich terminal dashboard instead of TUI",
    )
    parser.add_argument(
        "--clear-ram",
        action="store_true",
        help="Purge Windows standby list and optimize physical RAM",
    )
    parser.add_argument(
        "--periodic",
        action="store_true",
        help="When used with --clear-ram, skip cleanup if an active game process is detected",
    )
    parser.add_argument(
        "--sync-power",
        action="store_true",
        help="Reconcile Windows power plan with active game state",
    )
    parser.add_argument(
        "--daemon",
        action="store_true",
        help="Run background watcher daemon (screenshot threshold & downloads cadence)",
    )
    parsed, _ = parser.parse_known_args(args)
    return parsed



async def main_async(
    console: Console | None = None,
    settings: Settings | None = None,
    prompt_func: Callable[[str], str] = input,
    startup: bool = False,
    check_tracing: bool = False,
    run_eval: bool = False,
    eval_target: str = "downloads",
    local_only: bool = False,
    storage_status: bool = False,
    use_tui: bool = False,
    clear_ram: bool = False,
    periodic: bool = False,
    sync_power: bool = False,
) -> int:
    """Asynchronous entry point for the DeskPilot boot orchestrator."""
    c = ui_theme.get_console(console)
    if settings is None:
        try:
            settings = load_settings()
        except Exception as e:
            c.print(f"[red]Error loading configuration: {e}[/red]")
            return 1

    if sync_power:
        from deskpilot.daemon import sync_power_plan
        from deskpilot.storage.store import get_store

        db_store = get_store(settings.get_resolved_storage_path())
        active_game, switched = sync_power_plan(settings, db_store)
        if switched:
            c.print(f"[bold green]Power plan switched to {switched}[/bold green] (active_game={active_game or 'none'})")
        return 0

    if clear_ram:
        c.print("[yellow]--clear-ram is now handled natively by deskpilot-go.exe --clear-ram.[/yellow]")
        return 0
        c.print(f"  [green]✓ Trimmed {clean_res.processes_trimmed} user process working sets[/green]")
        return 0

    if storage_status:
        show_storage_status(settings, console=c)
        return 0

    if check_tracing:
        healthy = check_tracing_health(settings, console=c)
        return 0 if healthy else 1

    if run_eval:
        try:
            from deskpilot.evals.runner import run_downloads_evaluation

            api_key = settings.langsmith_api_key or settings.langchain_api_key
            if not local_only and api_key:
                c.print(f"[cyan]Running {eval_target} evaluation against LangSmith...[/cyan]")
                client = langsmith.Client(api_key=api_key)
                run_downloads_evaluation(client=client, local_only=False)
            else:
                c.print(f"[cyan]Running {eval_target} evaluation in local-only benchmark mode...[/cyan]")
                run_downloads_evaluation(local_only=True)
            return 0
        except Exception as e:
            c.print(f"[red]Evaluation run failed: {e}[/red]")
            return 1

    # Initialize LangSmith / LangChain tracing if configured
    settings.setup_tracing()

    # Run Phase 1 boot sequence concurrently, animated on a real terminal only.
    animate = animation_enabled(c, startup)
    with boot_animation(c, enabled=animate, labels=BOOT_TASK_LABELS):
        state = await run_phase1_boot_sequence(settings)

    # Render terminal dashboard unless launching interactive full-screen TUI
    if not use_tui or startup:
        render_dashboard(state, console=c, settings=settings)

    # Conversational voice briefing dispatch
    voice_worker: Any = None
    if settings.voice.enabled:
        try:
            from deskpilot.voice import speak_in_background, summarize_boot_for_voice

            speech_text = summarize_boot_for_voice(state)
            voice_worker = speak_in_background(speech_text, settings.voice)
        except Exception:
            pass

    if startup:
        c.print("[dim]Startup mode active: boot sequence completed successfully.[/dim]")
        try:
            from deskpilot.ui.notifications import format_boot_notification, send_windows_toast
            title, body = format_boot_notification(state)
            send_windows_toast(title, body, action_command="deskpilot://open")
        except Exception:
            pass

        # In startup mode, wait for the background voice briefing to finish before process termination
        if voice_worker is not None and getattr(voice_worker, "is_alive", None) and voice_worker.is_alive():
            voice_worker.join(timeout=90.0)
        return 0


    # If calendar token is unconfigured or failed authorization/refresh, prompt user to re-authorize
    cal_res = state.calendar_agenda
    if (
        isinstance(cal_res, CalendarAgendaResult)
        and (not cal_res.is_configured or cal_res.error)
        and settings.calendar.enabled
        and settings.calendar.get_resolved_credentials_path().exists()
    ):
        prompt_glyph = ui_theme.GLYPH_PROMPT if ui_theme.supports_glyphs() else ">"
        reauth_ans = prompt_func(
            f"{prompt_glyph} Google Calendar token is expired or not authorized. Would you like to re-authorize now in your browser? [Y/n]: "
        ).strip().lower()
        if reauth_ans in ("", "y", "yes"):
            c.print("[cyan]Opening browser for Google Calendar authorization...[/cyan]")
            try:
                await asyncio.to_thread(run_calendar_oauth_flow, settings.calendar)
                c.print("[green]Re-authorization successful! Fetching today's agenda...[/green]")
                new_cal_res = await fetch_today_agenda(config=settings.calendar)
                state.calendar_agenda = new_cal_res
                render_dashboard(state, console=c, settings=settings)
            except Exception as auth_exc:
                c.print(f"[red]Google Calendar authorization failed: {auth_exc}[/red]")

    # Interactive menu loop
    voice_active = getattr(settings, "voice", None) is None or settings.voice.enabled
    while True:
        try:
            if use_tui and not startup:
                from deskpilot.ui.tui_app import run_tui_dashboard

                tui_choice = await run_tui_dashboard(state=state, settings=settings)
                choice = str(tui_choice)
            else:
                choice = prompt_action_menu(console=c, prompt_func=prompt_func, voice_enabled=voice_active)
        except (KeyboardInterrupt, EOFError):
            c.print("\n[dim]Dismissed. Exiting DeskPilot.[/dim]")
            return 0

        should_continue = await execute_menu_action(
            choice,
            state=state,
            console=c,
            settings=settings,
            prompt_func=prompt_func,
        )
        if not should_continue:
            return 0


def _configure_stdio() -> None:
    """Force UTF-8 stdio so dashboard glyphs cannot crash redirected output.

    Windows falls back to the ANSI code page (cp1252) whenever stdout is not a
    console - piped output, a log file, or the logon task. The dashboard uses
    box-drawing, block art and emoji that cp1252 cannot encode, which would
    otherwise raise UnicodeEncodeError mid-boot. ``errors="replace"`` degrades
    an unencodable glyph instead of aborting the run.
    """
    for stream in (sys.stdout, sys.stderr):
        reconfigure = getattr(stream, "reconfigure", None)
        if reconfigure is None:
            continue
        try:
            reconfigure(encoding="utf-8", errors="replace")
        except Exception:
            pass


def main(args: list[str] | None = None) -> None:
    """DeskPilot CLI entry point."""
    _configure_stdio()
    parsed = parse_args(args if args is not None else sys.argv[1:])
    try:
        if parsed.daemon:
            from deskpilot.daemon import run_daemon_loop
            from deskpilot.storage.store import get_store

            settings = load_settings()
            store = get_store(settings.get_resolved_storage_path())
            sys.exit(
                asyncio.run(
                    run_daemon_loop(
                        settings=settings,
                        store=store,
                        poll_interval_seconds=settings.daemon.poll_interval_seconds,
                        screenshot_threshold=settings.daemon.screenshot_threshold,
                        downloads_cadence_days=settings.daemon.downloads_cadence_days,
                    )
                )
            )
        elif parsed.clear_ram:
            sys.exit(asyncio.run(main_async(clear_ram=True, periodic=parsed.periodic)))
        elif parsed.sync_power:
            sys.exit(asyncio.run(main_async(sync_power=True)))
        elif parsed.storage_status:
            sys.exit(asyncio.run(main_async(storage_status=True)))
        elif parsed.check_tracing:
            sys.exit(asyncio.run(main_async(check_tracing=True)))
        elif parsed.eval:
            sys.exit(
                asyncio.run(
                    main_async(
                        run_eval=True,
                        eval_target=parsed.eval_target,
                        local_only=parsed.local_only,
                    )
                )
            )
        else:
            if parsed.tui is True:
                use_tui = True
            elif parsed.tui is False:
                use_tui = False
            else:
                use_tui = not parsed.startup

            if parsed.startup and parsed.tui is None:
                sys.exit(asyncio.run(main_async(startup=True)))
            else:
                sys.exit(asyncio.run(main_async(startup=parsed.startup, use_tui=use_tui)))
    except KeyboardInterrupt:
        sys.exit(0)


if __name__ == "__main__":
    main()
