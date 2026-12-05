"""Menu action handlers and tracing/browser helpers for DeskPilot CLI."""

from __future__ import annotations

import os
import subprocess
from collections.abc import Callable
from typing import Any

import langsmith
from rich.console import Console
from rich.markup import escape as escape_markup
from rich.panel import Panel

from deskpilot.config import Settings
from deskpilot.state import BootState
from deskpilot.utils.urls import is_safe_http_url as _is_safe_http_url


def open_notion_or_browser(page_id: str, web_url: str | None = None) -> bool:
    """Open Notion page in Notion desktop app if available, otherwise open in browser (Chrome preferred)."""
    import os
    import re
    import shutil
    import webbrowser

    if web_url is not None and not _is_safe_http_url(web_url):
        return False

    raw_id = str(page_id or "").replace("-", "").strip()
    clean_id = raw_id if re.fullmatch(r"[A-Za-z0-9_]+", raw_id) else ""
    if not clean_id and not web_url:
        return False

    app_uri = f"notion://www.notion.so/{clean_id}" if clean_id else ""
    http_url = web_url.strip() if web_url else f"https://www.notion.so/{clean_id}"

    # Check for Notion desktop app executable or protocol handler
    local_app_data = os.environ.get("LOCALAPPDATA", "")
    notion_exe_path = os.path.join(local_app_data, "Programs", "Notion", "Notion.exe")

    if app_uri and ((local_app_data and os.path.exists(notion_exe_path)) or shutil.which("notion")):
        try:
            # On Windows, os.startfile with the notion:// URI opens directly in Notion app
            if hasattr(os, "startfile"):
                os.startfile(app_uri)
                return True
        except Exception:
            pass

    # Fallback to Chrome or default browser
    try:
        chrome = webbrowser.get("chrome")
        chrome.open(http_url)
        return True
    except Exception:
        return webbrowser.open(http_url)



def check_tracing_health(settings: Settings, console: Console | None = None) -> bool:
    """Check LangSmith tracing configuration and test connectivity to LangSmith API."""
    c = ui_theme.get_console(console)
    is_tracing = bool(settings.langsmith_tracing or settings.langchain_tracing_v2)

    if not is_tracing:
        c.print(
            Panel(
                "[yellow]Tracing is currently disabled.[/yellow]\n"
                "To enable tracing, set [bold]LANGSMITH_TRACING=true[/bold] in your [cyan].env[/cyan] file.",
                title="[bold yellow]LangSmith Tracing: Disabled[/bold yellow]",
                border_style="yellow",
            )
        )
        return False

    api_key = settings.langsmith_api_key or settings.langchain_api_key
    if not api_key:
        c.print(
            Panel(
                "[bold red]LANGSMITH_API_KEY is missing.[/bold red]\n"
                "Tracing is enabled, but no API key was provided.\n"
                "Please configure [bold]LANGSMITH_API_KEY[/bold] in your [cyan].env[/cyan] file.",
                title="[bold red]LangSmith Tracing: Missing API Key[/bold red]",
                border_style="red",
            )
        )
        return False

    project = settings.langsmith_project or settings.langchain_project or "DeskPilot"
    url = settings.get_langsmith_project_url()

    try:
        client = langsmith.Client(api_key=api_key)
        try:
            client.read_project(project_name=project)
        except Exception as read_err:
            if "not found" in str(read_err).lower() or type(read_err).__name__ == "LangSmithNotFoundError":
                pass
            else:
                raise read_err

        storage_line = ""
        if getattr(settings, "storage", None) and settings.storage.enabled:
            try:
                from deskpilot.storage.maintenance import get_storage_stats

                stats = get_storage_stats(settings.get_resolved_storage_path())
                db_disp = str(settings.storage.db_path)
                storage_line = f"\n[bold]Storage:[/bold] {db_disp} (healthy, {stats['memories_count']} memories, {stats['checkpoint_count']} checkpoints)"
            except Exception:
                storage_line = f"\n[bold]Storage:[/bold] {settings.storage.db_path} (unavailable)"

        c.print(
            Panel(
                f"[bold]Status:[/bold] [green]Connected[/green]\n"
                f"[bold]Project:[/bold] {project}\n"
                f"[bold]Dashboard URL:[/bold] [link={url}]{url}[/link]"
                f"{storage_line}",
                title="[bold green]LangSmith Tracing Health[/bold green]",
                border_style="green",
            )
        )
        return True
    except Exception as err:
        c.print(
            Panel(
                f"[bold]Status:[/bold] [red]Connection Failed[/red]\n"
                f"[bold]Project:[/bold] {project}\n"
                f"[bold]Error:[/bold] {err}\n"
                f"[bold]Dashboard URL:[/bold] [link={url}]{url}[/link]",
                title="[bold red]LangSmith Tracing Health Error[/bold red]",
                border_style="red",
            )
        )
        return False


async def execute_menu_action(
    choice: str,
    state: BootState | None = None,
    console: Console | None = None,
    settings: Settings | None = None,
    prompt_func: Callable[[str], str] = input,
) -> bool:
    """Execute the selected menu action.

    Returns True if the menu loop should continue, False if it should exit.
    """
    c = ui_theme.get_console(console)
    normalized_choice = normalize_menu_choice(choice)

    if normalized_choice == "0":
        c.print("[dim]Exiting DeskPilot. Have a productive day![/dim]")
        return False
    elif normalized_choice == "1":
        from deskpilot.ui.pipeline import render_pipeline
        unicode_ok = ui_theme.supports_glyphs(getattr(c, "file", None))
        c.print(
            render_pipeline(
                ["Scan", "Vision Triage", "Cluster", "Review", "Notion Sync", "Cleanup"],
                current_index=0,
                status_msg="Initializing vision model & scanning screenshots directory...",
                unicode_ok=unicode_ok,
                title="Screenshot Triage Agent Pipeline",
            )
        )
        try:
            from deskpilot.agent_tasks.screenshot_agent.graph import run_screenshot_triage
            from deskpilot.agent_tasks.screenshot_agent.vision import (
                check_gemini_quota,
                get_default_vision_llm,
                get_ollama_reasoning_llm,
                get_ollama_vision_llm,
            )

            cfg = settings or load_settings()
            selected_vision_llm = None
            selected_reasoning_llm = None
            fallback_reasoning_llm = None

            # Determine vision model routing (Gemini vs local Ollama minicpm-v)
            if cfg.gemini_api_key:
                c.print("[dim]Checking Gemini API quota / credits...[/dim]")
                has_credits = check_gemini_quota(gemini_api_key=cfg.gemini_api_key, model=cfg.gemini_model)
                if not has_credits:
                    c.print(
                        "[yellow]Gemini credits/quota exhausted or unavailable. "
                        "Automatically routing to local Ollama (minicpm-v)...[/yellow]"
                    )
                    selected_vision_llm = get_ollama_vision_llm(
                        ollama_model=getattr(cfg.ollama, "model", "minicpm-v"),
                        ollama_url=getattr(cfg.ollama, "url", "http://localhost:11434"),
                    )
                    selected_reasoning_llm = get_ollama_reasoning_llm(
                        ollama_model=getattr(cfg.ollama, "reasoning_model", "qwen2.5:3b"),
                        ollama_url=getattr(cfg.ollama, "url", "http://localhost:11434"),
                    )
                    fallback_reasoning_llm = None
                else:
                    ans = (
                        prompt_func(
                            "This will run on Gemini, will you proceed? If no, run it on Ollama [y/n]: "
                        )
                        .strip()
                        .lower()
                    )
                    if ans in {"n", "no"}:
                        c.print("[cyan]Using local Ollama (minicpm-v) as requested.[/cyan]")
                        selected_vision_llm = get_ollama_vision_llm(
                            ollama_model=getattr(cfg.ollama, "model", "minicpm-v"),
                            ollama_url=getattr(cfg.ollama, "url", "http://localhost:11434"),
                        )
                        selected_reasoning_llm = get_ollama_reasoning_llm(
                            ollama_model=getattr(cfg.ollama, "reasoning_model", "qwen2.5:3b"),
                            ollama_url=getattr(cfg.ollama, "url", "http://localhost:11434"),
                        )
                        fallback_reasoning_llm = None
                    else:
                        c.print("[cyan]Proceeding with Gemini Vision model.[/cyan]")
                        selected_vision_llm = get_default_vision_llm(
                            gemini_api_key=cfg.gemini_api_key,
                            model=cfg.gemini_model,
                        )
                        selected_reasoning_llm = get_default_vision_llm(
                            gemini_api_key=cfg.gemini_api_key,
                            model=cfg.gemini_model,
                        )
                        fallback_reasoning_llm = get_ollama_reasoning_llm(
                            ollama_model=getattr(cfg.ollama, "reasoning_model", "qwen2.5:3b"),
                            ollama_url=getattr(cfg.ollama, "url", "http://localhost:11434"),
                        )
            else:
                c.print("[yellow]Gemini API key not configured. Using local Ollama (minicpm-v)...[/yellow]")
                selected_vision_llm = get_ollama_vision_llm(
                    ollama_model=getattr(cfg.ollama, "model", "minicpm-v"),
                    ollama_url=getattr(cfg.ollama, "url", "http://localhost:11434"),
                )
                selected_reasoning_llm = get_ollama_reasoning_llm(
                    ollama_model=getattr(cfg.ollama, "reasoning_model", "qwen2.5:3b"),
                    ollama_url=getattr(cfg.ollama, "url", "http://localhost:11434"),
                )
                fallback_reasoning_llm = None

            triage_res = await run_screenshot_triage(
                cfg,
                llm=selected_vision_llm,
                reasoning_llm=selected_reasoning_llm,
                fallback_reasoning_llm=fallback_reasoning_llm,
                prompt_func=prompt_func,
                console_print=c.print,
            )
            if state is not None:
                state.set_finding("screenshot_triage", triage_res)

            synced = triage_res.get("synced_count", 0)
            deleted = triage_res.get("deleted_count", 0)
            organized = triage_res.get("organized_count", 0)
            errors = triage_res.get("errors", [])
            c.print(
                f"[bold green]Screenshot Triage complete:[/bold green] Synced: {synced}, "
                f"Organized: {organized}, Deleted: {deleted}"
            )
            if any("without passing to Notion" in str(err) for err in errors):
                c.print("[yellow]Finished the task without passing to Notion.[/yellow]")
            if errors:
                c.print(f"[yellow]Warnings/Errors ({len(errors)}):[/yellow]")
                for err in errors:
                    c.print(f"  [yellow]• {escape_markup(str(err))}[/yellow]")

            if cfg.voice.enabled:
                try:
                    from deskpilot.voice import speak_in_background, summarize_screenshots_for_voice

                    speak_in_background(
                        summarize_screenshots_for_voice(synced, len(errors)),
                        cfg.voice,
                    )
                except Exception:
                    pass
        except Exception as e:
            c.print(f"[red]Screenshot Triage failed: {escape_markup(str(e))}[/red]")
        return True
    elif normalized_choice == "2":
        from deskpilot.ui.pipeline import render_pipeline
        unicode_ok = ui_theme.supports_glyphs(getattr(c, "file", None))
        c.print(
            render_pipeline(
                ["Scan Downloads", "Categorize & Dups", "Propose Plan", "User Review", "Execute Actions"],
                current_index=0,
                status_msg="Scanning downloads folder & identifying file categories...",
                unicode_ok=unicode_ok,
                title="Downloads Hygiene Agent Pipeline",
            )
        )
        try:
            from deskpilot.agent_tasks.downloads_agent.graph import run_downloads_hygiene

            cfg = settings or load_settings()
            dh_res = await run_downloads_hygiene(cfg)
            if state is not None:
                state.set_finding("downloads_hygiene", dh_res)

            # Record downloads triage timestamp in SQLite store so daemon cadence resets
            if getattr(cfg, "storage", None) and cfg.storage.enabled:
                try:
                    from deskpilot.daemon import record_downloads_triage_run
                    from deskpilot.storage.store import get_store

                    db_store = get_store(cfg.get_resolved_storage_path())
                    record_downloads_triage_run(db_store)
                except Exception:
                    pass

            freed = format_bytes(dh_res.get("total_bytes_freed", 0))
            moved = dh_res.get("total_files_moved", 0)
            errors = dh_res.get("errors", [])
            c.print(f"[bold green]Downloads Cleanup complete:[/bold green] Freed: {freed}, Sorted into folders: {moved}")
            if errors:
                c.print(f"[yellow]Warnings/Errors ({len(errors)}):[/yellow] {escape_markup(str(errors[0]))}")

            if cfg.voice.enabled:
                try:
                    from deskpilot.voice import speak_in_background, summarize_downloads_for_voice

                    speak_in_background(
                        summarize_downloads_for_voice(moved),
                        cfg.voice,
                    )
                except Exception:
                    pass
        except Exception as e:
            c.print(f"[red]Downloads Cleanup failed: {escape_markup(str(e))}[/red]")
        return True
    elif normalized_choice == "3":
        c.print("[cyan]Auditing Floorp Bookmarks...[/cyan]")
        try:
            cfg = settings or load_settings()
            fb_res = await audit_floorp_bookmarks(config=cfg.floorp)
            if state is not None:
                state.floorp_bookmarks = fb_res

            if fb_res.error:
                c.print(f"[yellow]Floorp bookmark audit error: {escape_markup(str(fb_res.error))}[/yellow]")
            else:
                c.print(
                    Panel(
                        f"[bold]Total Bookmarks:[/bold] {fb_res.total_bookmarks}\n"
                        f"[bold]Noisy Tracking Bookmarks:[/bold] {fb_res.noisy_count}\n"
                        f"[bold]Duplicate Groups:[/bold] {fb_res.duplicate_groups_count}\n"
                        f"[bold]Profile Path:[/bold] {escape_markup(str(fb_res.profile_path or 'Default'))}",
                        title="[bold magenta]Floorp Bookmarks Preview[/bold magenta]",
                        border_style="magenta",
                    )
                )
                if fb_res.sample_noisy:
                    noisy_table = Table(
                        title="Sample Noisy Bookmarks (Tracking URLs / Low Quality Titles)",
                        show_header=True,
                    )
                    noisy_table.add_column("Title", style="white", ratio=1)
                    noisy_table.add_column("URL", style="dim", ratio=2)
                    for item in fb_res.sample_noisy[:5]:
                        noisy_table.add_row(escape_markup(str(item.get("title", "")[:40])), escape_markup(str(item.get("url", "")[:60])))
                    c.print(noisy_table)

                if fb_res.sample_duplicates:
                    dup_table = Table(title="Sample Duplicate Bookmark Groups", show_header=True)
                    dup_table.add_column("Count", style="cyan", width=8)
                    dup_table.add_column("Normalized URL", style="dim", ratio=1)
                    for item in fb_res.sample_duplicates[:5]:
                        dup_table.add_row(str(item.get("count", 0)), escape_markup(str(item.get("url", "")[:70])))
                    c.print(dup_table)

                if cfg.voice.enabled:
                    try:
                        from deskpilot.voice import speak_in_background, summarize_bookmarks_for_voice

                        speak_in_background(
                            summarize_bookmarks_for_voice(fb_res),
                            cfg.voice,
                        )
                    except Exception:
                        pass
        except Exception as e:
            c.print(f"[red]Floorp bookmark audit failed: {escape_markup(str(e))}[/red]")
        return True
    elif normalized_choice == "4":
        c.print("[cyan]Checking for package updates...[/cyan]")
        try:
            cfg = settings or load_settings()
            if cfg.winget.ignore_packages:
                c.print(
                    f"[yellow]Ignored packages excluded from reporting: {escape_markup(', '.join(cfg.winget.ignore_packages))}[/yellow]"
                )

            # Check for updates or use already fetched updates from state
            updates = None
            if state is not None and isinstance(state.winget_updates, WingetUpdateResult) and state.winget_updates.updates:
                updates = state.winget_updates.updates
            else:
                wu_res = await check_winget_updates(config=cfg.winget)
                if wu_res.error:
                    c.print(f"[yellow]Package check warning: {escape_markup(str(wu_res.error))}[/yellow]")
                elif wu_res.timed_out:
                    c.print("[yellow]Package check timed out.[/yellow]")
                elif wu_res.total_count == 0:
                    c.print("[bold green]All packages up to date! Nothing to upgrade.[/bold green]")
                    return True
                else:
                    updates = wu_res.updates

            if updates:
                pkg_table = Table(
                    title="Available Updates",
                    show_header=True,
                    box=box.ROUNDED,
                    border_style="cyan",
                    header_style="bold cyan",
                )
                pkg_table.add_column("Package Name", style="white", ratio=2)
                pkg_table.add_column("Package Id", style="cyan", ratio=2)
                pkg_table.add_column("Current Version", style="dim", ratio=1)
                pkg_table.add_column("Available Version", style="bold green", ratio=1)
                for item in updates:
                    pkg_table.add_row(
                        escape_markup(str(item.name)),
                        escape_markup(str(item.id)),
                        escape_markup(str(item.version)),
                        escape_markup(str(item.available_version)),
                    )
                c.print(pkg_table)

                prompt_glyph = ui_theme.GLYPH_PROMPT if ui_theme.supports_glyphs() else ">"
                ans = (
                    prompt_func(f"{prompt_glyph} Do you want to proceed with upgrading packages? [y/N]: ")
                    .strip()
                    .lower()
                )
                if ans not in {"y", "yes"}:
                    c.print("[dim]Package upgrade cancelled by user.[/dim]")
                    return True

            c.print("[cyan]Executing interactive winget upgrade...[/cyan]")
            subprocess.run(["winget", "upgrade", "--all", "--include-unknown"], check=False)
        except FileNotFoundError:
            c.print("[red]winget executable not found on this system.[/red]")
        except Exception as e:
            c.print(f"[red]Failed to run winget upgrade: {escape_markup(str(e))}[/red]")
        return True
    elif normalized_choice == "5":
        c.print("[cyan]Starting Notion Read-Later Digest Agent...[/cyan]")
        try:
            from deskpilot.agent_tasks.read_later_agent.graph import run_read_later_flow
            from deskpilot.agent_tasks.read_later_agent.notion_reader import update_item_status

            cfg = settings or load_settings()
            rl_res = await run_read_later_flow(cfg)
            if state is not None:
                state.set_finding("read_later_digest", rl_res)

            unread = len(rl_res.get("unread_items", []))
            rec = rl_res.get("recommended_item")
            rec_title = getattr(rec, "title", str(rec)) if rec else "None"
            errors = rl_res.get("errors", [])
            c.print(f"[bold green]Read-Later Digest complete:[/bold green] Unread: {unread}, Recommended: {escape_markup(str(rec_title))}")
            if errors:
                c.print(f"[yellow]Warnings/Errors ({len(errors)}):[/yellow] {escape_markup(str(errors[0]))}")

            if rec is not None:
                safe_rec_title = escape_markup(str(getattr(rec, "title", "Untitled")))
                safe_rec_url = escape_markup(str(getattr(rec, "url", None) or "N/A"))
                safe_rec_added = escape_markup(str(getattr(rec, "added_date", None) or "N/A"))
                raw_tags = getattr(rec, "tags", None)
                safe_rec_tags = escape_markup(", ".join(str(t) for t in raw_tags)) if raw_tags else "None"
                lines = [
                    f"[bold cyan]Title:[/bold cyan] {safe_rec_title}",
                    f"[bold]URL:[/bold] {safe_rec_url}",
                    f"[bold]Added:[/bold] {safe_rec_added}",
                    f"[bold]Tags:[/bold] {safe_rec_tags}",
                ]
                c.print(
                    Panel(
                        "\n".join(lines),
                        title="[bold green]Recommended Item to Read[/bold green]",
                        border_style="green",
                    )
                )

                ans = prompt_func("\nDo you want to open and read this item now? [Y/n]: ").strip().lower()
                if ans in ("", "y", "yes", "r", "read"):
                    c.print(f"[cyan]Opening '{safe_rec_title}'...[/cyan]")
                    opened = open_notion_or_browser(page_id=rec.page_id, web_url=rec.url)
                    if not opened:
                        c.print("[yellow]Could not launch Notion app or browser.[/yellow]")

                    mark_ans = prompt_func("\nMark this item as 'Read' in Notion? [Y/n]: ").strip().lower()
                    if mark_ans in ("", "y", "yes", "r", "read"):
                        token = cfg.notion.token
                        if token:
                            from notion_client import Client
                            cl = Client(auth=token)
                            updated = await update_item_status(page_id=rec.page_id, new_status="Read", client=cl)
                            if not updated:
                                updated = await update_item_status(page_id=rec.page_id, new_status="read", client=cl)
                            if updated:
                                c.print(f"[bold green]Successfully marked '{safe_rec_title}' as Read in Notion![/bold green]")
                            else:
                                c.print(f"[yellow]Could not update status for '{safe_rec_title}' in Notion.[/yellow]")
        except Exception as e:
            c.print(f"[red]Read-Later Digest failed: {escape_markup(str(e))}[/red]")
        return True
    elif normalized_choice == "6":
        from deskpilot.ui.pipeline import render_pipeline
        unicode_ok = ui_theme.supports_glyphs(getattr(c, "file", None))
        c.print(
            render_pipeline(
                ["Temp & Dumps", "Junk Caches", "Privacy Sweep", "Registry Hygiene"],
                current_index=0,
                status_msg="Running 3-in-1 SystemCare Deep Clean (Junk, Privacy & Safe Registry)...",
                unicode_ok=unicode_ok,
                title="SystemCare Deep Hygiene Pipeline",
            )
        )
        try:
            cfg = settings or load_settings()
            deep_res = await run_deep_systemcare_hygiene(config=cfg.temp_cleaner)
            if state is not None:
                state.system_hygiene = deep_res

            if getattr(cfg, "storage", None) and cfg.storage.enabled:
                try:
                    from deskpilot.daemon import record_monthly_hygiene_run
                    from deskpilot.storage.store import get_store
                    store = get_store(cfg.get_resolved_storage_path())
                    record_monthly_hygiene_run(store)
                except Exception:
                    pass

            freed = format_bytes(deep_res.bytes_freed)
            c.print(
                Panel(
                    f"[bold green]✓ Junk & Temp Freed:[/bold green] {freed} ({deep_res.files_removed} files, {deep_res.dirs_removed} dirs)\n"
                    f"[bold cyan]✓ Privacy Traces Swept:[/bold cyan] {deep_res.privacy_traces_cleared} stale items\n"
                    f"[bold magenta]✓ Dead Registry Entries Pruned:[/bold magenta] {deep_res.registry_entries_cleaned} keys",
                    title="[bold green]SystemCare Deep Clean Complete[/bold green]",
                    border_style="green",
                )
            )
        except Exception as e:
            c.print(f"[red]SystemCare Deep Clean failed: {escape_markup(str(e))}[/red]")
        return True
    else:
        c.print(f"[bold red]Invalid option '{escape_markup(str(choice))}'. Please select an option between 0 and 6.[/bold red]")
        return True


