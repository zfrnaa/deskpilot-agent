"""Rich terminal dashboard rendering and menu prompts for DeskPilot."""

from __future__ import annotations

from typing import Any

from rich import box
from rich.console import Console
from rich.markup import escape as escape_markup
from rich.panel import Panel
from rich.table import Table
from rich.text import Text

try:
    from deskpilot.boot_tasks import (
        BookmarkAuditResult,
        CalendarAgendaResult,
        TempCleanResult,
        WingetUpdateResult,
    )
except ModuleNotFoundError:
    BookmarkAuditResult = Any  # type: ignore[misc,assignment]
    CalendarAgendaResult = Any  # type: ignore[misc,assignment]
    TempCleanResult = Any  # type: ignore[misc,assignment]
    WingetUpdateResult = Any  # type: ignore[misc,assignment]
from deskpilot.config import Settings
from deskpilot.state import BootState
from deskpilot.ui import art as ui_art
from deskpilot.ui import theme as ui_theme
from deskpilot.utils.formatting import format_bytes


def _render_progress_bar(percent: float, width: int = 14, unicode_ok: bool = True) -> str:
    """Render a sleek mini bar with filled blocks and empty dots or ASCII equivalents."""
    filled_len = max(0, min(width, round(width * (percent / 100.0))))
    empty_len = width - filled_len
    block_char = ui_theme.GLYPH_BLOCK if unicode_ok else "#"
    empty_char = ui_theme.GLYPH_EMPTY_BAR if unicode_ok else "-"
    bar = block_char * filled_len + empty_char * empty_len
    return f"[bold green]{bar}[/bold green]"


def _create_hygiene_panel(state: BootState, unicode_ok: bool = True) -> Panel:
    """Build the Bento-styled Rich panel for System Hygiene (%TEMP% cleaner)."""
    if state.system_hygiene is None or not isinstance(state.system_hygiene, TempCleanResult):
        return ui_theme.card_panel(
            Text("Cleaner not executed or disabled", style="dim"),
            "System Hygiene (%TEMP%)",
            "cyan",
            ui_theme.ICON_HYGIENE,
        )

    sh: TempCleanResult = state.system_hygiene
    freed_str = format_bytes(sh.bytes_freed)

    clean_pct = min(100.0, max(15.0, (sh.bytes_freed / (50 * 1024 * 1024)) * 100.0)) if sh.bytes_freed > 0 else 100.0
    bar_str = _render_progress_bar(clean_pct, width=12, unicode_ok=unicode_ok)
    dot = ui_theme.GLYPH_DOT if unicode_ok else "*"

    sep = "•" if unicode_ok else "|"

    lines: list[str] = [
        f"[dim]Status:[/dim] [bold green]{dot} Cleared[/bold green]  [dim]Storage freed:[/dim] [bold bright_blue]{freed_str}[/bold bright_blue]",
        f"[dim]Hygiene Index:[/dim] {bar_str} [dim]({clean_pct:.0f}%)[/dim]",
        "",
        f"[dim]Items Purged:[/dim] [bold cyan]{sh.files_removed}[/bold cyan] [dim]files[/dim] {sep} [bold cyan]{sh.dirs_removed}[/bold cyan] [dim]dirs[/dim]",
    ]
    if sh.monthly_deep_ran or sh.privacy_traces_cleared > 0 or sh.registry_entries_cleaned > 0:
        lines.append(
            f"[dim]SystemCare:[/dim] [bold magenta]{sh.privacy_traces_cleared}[/bold magenta] [dim]privacy traces[/dim] {sep} [bold magenta]{sh.registry_entries_cleaned}[/bold magenta] [dim]registry keys[/dim]"
        )
    if sh.errors:
        lines.append(f"[yellow]Warnings/Errors ({len(sh.errors)}):[/yellow] [dim]{escape_markup(str(sh.errors[0]))}[/dim]")

    return ui_theme.card_panel(
        "\n".join(lines),
        "System Hygiene (%TEMP%)",
        "cyan",
        ui_theme.ICON_HYGIENE,
    )


def _create_bookmarks_panel(state: BootState, unicode_ok: bool = True) -> Panel:
    """Build the Bento-styled Rich panel for Floorp browser bookmarks audit."""
    if state.floorp_bookmarks is None or not isinstance(state.floorp_bookmarks, BookmarkAuditResult):
        return ui_theme.card_panel(
            Text("Audit not executed or disabled", style="dim"),
            "Floorp Bookmarks",
            "magenta",
            ui_theme.ICON_BOOKMARKS,
        )

    fb: BookmarkAuditResult = state.floorp_bookmarks
    if fb.error:
        content = f"[yellow]{escape_markup(str(fb.error))}[/yellow]"
    else:
        dot = ui_theme.GLYPH_DOT if unicode_ok else "*"
        noisy_badge = f"[bold green]0[/bold green]" if fb.noisy_count == 0 else f"[bold yellow]{fb.noisy_count}[/bold yellow]"
        dup_badge = f"[bold green]0[/bold green]" if fb.duplicate_groups_count == 0 else f"[bold yellow]{fb.duplicate_groups_count}[/bold yellow]"
        lines = [
            f"[dim]Audit Status:[/dim] [bold green]{dot} Synced[/bold green]  [dim]Total Bookmarks:[/dim] [bold magenta]{fb.total_bookmarks}[/bold magenta]",
            "",
            f"[dim]Tracking Parameters:[/dim] {noisy_badge} [dim]noisy URLs detected[/dim]",
            f"[dim]Duplicate Clusters:[/dim]  {dup_badge} [dim]duplicate groups[/dim]",
        ]
        content = "\n".join(lines)

    return ui_theme.card_panel(
        content,
        "Floorp Bookmarks",
        "magenta",
        ui_theme.ICON_BOOKMARKS,
    )


def _create_winget_panel(state: BootState, unicode_ok: bool = True) -> Panel:
    """Build the Bento-styled Rich panel for winget package updates."""
    if state.winget_updates is None or not isinstance(state.winget_updates, WingetUpdateResult):
        return ui_theme.card_panel(
            Text("Check not executed or disabled", style="dim"),
            "Package Updates (winget)(Details, press 4)",
            "blue",
            ui_theme.ICON_WINGET,
        )

    wu: WingetUpdateResult = state.winget_updates
    dot = ui_theme.GLYPH_DOT if unicode_ok else "*"
    arrow = "->" if not unicode_ok else "→"
    bullet = ui_theme.GLYPH_PROMPT if unicode_ok else ">"

    if wu.timed_out:
        content = "[yellow]Query timed out. Run manually if needed.[/yellow]"
    elif wu.error:
        content = f"[yellow]{escape_markup(str(wu.error))}[/yellow]"
    elif wu.total_count == 0:
        content = (
            f"[bold green]{dot} Up to date[/bold green]\n\n"
            "[dim]All local software packages and dependencies are on their latest release.[/dim]"
        )
    else:
        lines = [
            f"[dim]Status:[/dim] [bold yellow]{dot} Updates Pending[/bold yellow]  [dim]Available:[/dim] [bold yellow]{wu.total_count}[/bold yellow] [dim]package(s)[/dim]",
            "",
        ]
        for item in wu.updates[:4]:
            safe_name = escape_markup(str(item.name))
            safe_ver = escape_markup(str(item.version))
            safe_avail = escape_markup(str(item.available_version))
            lines.append(f" [cyan]{bullet}[/cyan] [bold]{safe_name}[/bold] [dim]({safe_ver} {arrow} [green]{safe_avail}[/green])[/dim]")
        if len(wu.updates) > 4:
            lines.append(f"   [dim]... and {len(wu.updates) - 4} more updates pending[/dim]")
        content = "\n".join(lines)

    return ui_theme.card_panel(
        content,
        "Package Updates (winget)(Details, press 4)",
        "blue",
        ui_theme.ICON_WINGET,
    )


def _create_calendar_panel(state: BootState, unicode_ok: bool = True) -> Panel:
    """Build the Bento-styled Rich panel for Google Calendar today's agenda."""
    if state.calendar_agenda is None or not isinstance(state.calendar_agenda, CalendarAgendaResult):
        return ui_theme.card_panel(
            Text("Agenda not fetched or disabled", style="dim"),
            "Today's Agenda (Google Calendar)",
            "green",
            ui_theme.ICON_CALENDAR,
        )

    ca: CalendarAgendaResult = state.calendar_agenda
    dot = ui_theme.GLYPH_DOT if unicode_ok else "*"
    arrow = "->" if not unicode_ok else "→"

    if ca.error:
        content = f"[yellow]{escape_markup(str(ca.error))}[/yellow]"
    elif not ca.is_configured:
        content = "[dim]Calendar not configured (token/credentials missing)[/dim]"
    elif not ca.events:
        safe_date = escape_markup(str(ca.date_str or "today"))
        content = f"[bold green]{dot} Clear Schedule[/bold green]\n\n[dim]No meetings or events scheduled for today ({safe_date}).[/dim]"
    else:
        safe_date = escape_markup(str(ca.date_str))
        date_header = f"[dim]Date:[/dim] [bold white]{safe_date}[/bold white]  [dim]Events:[/dim] [bold green]{ca.total_count}[/bold green]"
        lines = [date_header, ""]
        for ev in ca.events[:5]:
            safe_start = escape_markup(str(ev.start_time))
            safe_end = escape_markup(str(ev.end_time))
            safe_summary = escape_markup(str(ev.summary))
            safe_loc = escape_markup(str(ev.location)) if ev.location else ""
            time_badge = "[bold cyan][All Day][/bold cyan]" if ev.is_all_day else f"[bold cyan]{safe_start}[/bold cyan] [dim]{arrow} {safe_end}[/dim]"
            loc = f" [dim]({safe_loc})[/dim]" if safe_loc else ""
            lines.append(f" [green]{dot}[/green] {time_badge}  [bold]{safe_summary}[/bold]{loc}")
        if len(ca.events) > 5:
            lines.append(f"   [dim]... and {len(ca.events) - 5} more upcoming[/dim]")
        content = "\n".join(lines)

    return ui_theme.card_panel(
        content,
        "Today's Agenda (Google Calendar)",
        "green",
        ui_theme.ICON_CALENDAR,
    )


def _create_news_panel(state: BootState, unicode_ok: bool = True) -> Panel:
    """Build the Bento-styled Rich panel for top curated today's news headlines."""
    from deskpilot.boot_tasks.news_digest import NewsDigestResult

    mn = getattr(state, "today_news", None)
    if mn is None or not isinstance(mn, NewsDigestResult) or not mn.headlines:
        return ui_theme.card_panel(
            Text("No news headlines fetched or offline", style="dim"),
            "Today Briefing (Top Headlines)",
            "yellow",
            "[NEWS]",
        )

    dot = ui_theme.GLYPH_DOT if unicode_ok else "*"
    diamond = ui_theme.GLYPH_DIAMOND if unicode_ok else "*"

    lines: list[str] = [
        f"[dim]Intelligence Feed:[/dim] [bold yellow]{dot} Live[/bold yellow]  [dim]Curated:[/dim] [bold white]{len(mn.headlines)} stories[/bold white]",
        "",
    ]
    for item in mn.headlines[:5]:
        safe_topic = escape_markup(str(item.topic))
        safe_title = escape_markup(str(item.title))
        safe_source = escape_markup(str(item.source)) if item.source else ""
        badge = f"[bold magenta]{safe_topic}[/bold magenta]"
        src = f" [dim]via {safe_source}[/dim]" if safe_source else ""
        safe_link = (
            item.link.strip()
            if item.link and _is_safe_http_url(item.link) and not any(c in item.link for c in (" ", "[", "]"))
            else ""
        )
        link_str = f" [link={safe_link}][dim underline]open[/dim underline][/link]" if safe_link else ""
        lines.append(f" [yellow]{diamond}[/yellow] [{badge}] [bold]{safe_title}[/bold]{src}{link_str}")

    return ui_theme.card_panel(
        "\n".join(lines),
        "Today Briefing (Top Headlines)",
        "yellow",
        "[NEWS]",
    )


def render_dashboard(
    state: BootState,
    console: Console | None = None,
    settings: Settings | None = None,
) -> None:
    """Render the boot terminal dashboard using Rich components."""
    c = ui_theme.get_console(console)

    # Header banner (block-art wordmark, or a single line on narrow terminals)
    time_str = state.timestamp.strftime("%A, %B %d, %Y - %I:%M %p")
    header_panel = ui_art.make_header(
        time_str,
        width=c.width,
        unicode_ok=ui_theme.supports_glyphs(getattr(c, "file", None)),
    )
    c.print(header_panel)

    # Tracing indicator if enabled
    tracing_enabled = False
    project = "DeskPilot"
    url = "https://smith.langchain.com/projects/p/DeskPilot"

    if settings is not None:
        tracing_enabled = bool(settings.langsmith_tracing or settings.langchain_tracing_v2)
        project = settings.langsmith_project or settings.langchain_project or "DeskPilot"
        url = settings.get_langsmith_project_url()
    elif os.getenv("LANGSMITH_TRACING") == "true" or os.getenv("LANGCHAIN_TRACING_V2") == "true":
        tracing_enabled = True
        project = os.getenv("LANGSMITH_PROJECT") or os.getenv("LANGCHAIN_PROJECT") or "DeskPilot"
        url = f"https://smith.langchain.com/projects/p/{project}"

    if tracing_enabled:
        icon = "\U0001F4E1 " if ui_theme.supports_glyphs(getattr(c, "file", None)) else ""
        c.print(
            f"[dim]{icon}LangSmith Tracing: [green]Active[/green] (Project: {project}) [link={url}]{url}[/link][/dim]"
        )

    unicode_ok = ui_theme.supports_glyphs(getattr(c, "file", None))
    hygiene_panel = _create_hygiene_panel(state, unicode_ok=unicode_ok)
    winget_panel = _create_winget_panel(state, unicode_ok=unicode_ok)
    calendar_panel = _create_calendar_panel(state, unicode_ok=unicode_ok)

    # --- Two-column Bento Grid Layout ---
    # Left column: Workflow Pipeline Status + Today's News Feed + (optional) Floorp Bookmarks
    # Right column: System Hygiene + Today's Agenda + Package Updates
    left_table = Table.grid(expand=True, padding=(0, 0))
    right_table = Table.grid(expand=True, padding=(0, 0))

    from deskpilot.ui.pipeline import render_pipeline

    pipeline_card = render_pipeline(
        ["Ingest Watcher", "Vision Triage", "Notion Sync"],
        current_index=0,
        status_msg="Orchestrator ready. Monitoring pending triage queues.",
        unicode_ok=unicode_ok,
        title="Agent Workflow Pipeline",
    )

    left_table.add_row(pipeline_card)
    if getattr(state, "today_news", None) is not None:
        left_table.add_row(_create_news_panel(state, unicode_ok=unicode_ok))
    if state.bookmarks is not None:
        left_table.add_row(_create_bookmarks_panel(state, unicode_ok=unicode_ok))

    # Right column stack
    right_table.add_row(hygiene_panel)
    right_table.add_row(calendar_panel)
    right_table.add_row(winget_panel)

    grid = Table.grid(expand=True, padding=(0, 1))
    grid.add_column("left", ratio=5)
    grid.add_column("right", ratio=5)
    grid.add_row(left_table, right_table)

    c.print(grid)

    # Error panel if any errors were recorded during boot
    if state.has_errors():
        err_lines = "\n".join(f"• {escape_markup(str(err))}" for err in state.errors)
        c.print(
            ui_theme.panel(
                err_lines,
                "Boot Sequence Warnings & Errors",
                "red",
                ui_theme.ICON_ERROR,
            )
        )


def normalize_menu_choice(raw: str) -> str:
    """Normalize input choice by stripping whitespace, BOM markers, and brackets."""
    clean = raw.strip().strip("'\"").strip("\ufeff\xef\xbb\xbf\x00 ")
    if clean in {"0", "1", "2", "3", "4", "5", "6"}:
        return clean
    digits = [ch for ch in clean if ch in "0123456"]
    if len(digits) == 1:
        return digits[0]
    return clean


def prompt_action_menu(
    console: Console | None = None,
    prompt_func: Callable[[str], str] = input,
    voice_enabled: bool = True,
) -> str:
    """Display the action menu and prompt user for their selection."""
    c = ui_theme.get_console(console)
    unicode_ok = ui_theme.supports_glyphs(getattr(c, "file", None))

    menu_table = Table(show_header=False, box=None, padding=(0, 1))
    menu_table.add_column("Key", style="bold cyan", width=6)
    menu_table.add_column("Action", style="white")

    # Clean action chips with badges
    badge_active = "[bold green]LIVE[/bold green]" if unicode_ok else "LIVE"
    bullet = "▸" if unicode_ok else ">"

    menu_table.add_row(
        "[bold cyan][1][/bold cyan]",
        f"Triage Screenshots  [dim]• Sort to Notion & cleanup[/dim]",
    )
    menu_table.add_row(
        "[bold cyan][2][/bold cyan]",
        f"Downloads Folder Cleanup  [dim]• Sort into category folders & delete advice[/dim]",
    )
    menu_table.add_row(
        "[bold cyan][3][/bold cyan]",
        f"Clean Floorp Bookmarks  [dim]• Launch floorp bookmark preview[/dim]",
    )
    menu_table.add_row(
        "[bold cyan][4][/bold cyan]",
        f"Upgrade Winget Packages  [dim]• Execute interactive winget upgrade[/dim]",
    )
    menu_table.add_row(
        "[bold cyan][5][/bold cyan]",
        f"Notion Read-Later Digest  [dim]• Preview pick & mark read[/dim]",
    )
    menu_table.add_row(
        "[bold cyan][6][/bold cyan]",
        f"SystemCare Deep Clean  [dim]• Privacy Sweep, Junk Clean & Safe Registry Hygiene[/dim]",
    )
    menu_table.add_row(
        "[bold yellow][0][/bold yellow]",
        "[dim]Dismiss & Exit[/dim]",
    )

    c.print(
        ui_theme.card_panel(
            menu_table,
            "Action Menu",
            "green",
            ui_theme.ICON_MENU,
        )
    )
    prompt_glyph = ui_theme.GLYPH_PROMPT if unicode_ok else ">"
    selection = normalize_menu_choice(prompt_func(f"{prompt_glyph} Select an option [0-6]: "))
    if selection in {"0", "1", "2", "3", "4", "5", "6"} and voice_enabled:
        try:
            from deskpilot.voice import play_chime_in_background

            play_chime_in_background("option")
        except Exception:
            pass
    return selection


def show_storage_status(settings: Settings, console: Console | None = None) -> None:
    """Display SQLite storage and cross-thread memory diagnostics."""
    c = ui_theme.get_console(console)
    from deskpilot.storage.maintenance import get_storage_stats

    db_path = settings.get_resolved_storage_path()
    stats = get_storage_stats(db_path)

    table = Table(show_header=True, header_style="bold magenta", box=None)
    table.add_column("Property", style="bold cyan")
    table.add_column("Value", style="white")

    table.add_row("Database Path", str(stats["db_path"]))
    table.add_row("File Size", stats["file_size_formatted"])
    table.add_row(
        "Checkpoints",
        f"{stats['checkpoint_count']} active checkpoints",
    )
    table.add_row(
        "Total Long-Term Memories",
        f"{stats['memories_count']} items across {len(stats['namespaces'])} namespace(s)",
    )
    table.add_row(
        "Retention Policy",
        f"Auto-pruning stale checkpoints older than {settings.storage.checkpoint_retention_days} days",
    )

    if stats["namespaces"]:
        table.add_section()
        for ns, count in stats["namespaces"].items():
            unit = "rule" if count == 1 else "rules"
            table.add_row(f"  • {ns}", f"{count} {unit}")

    panel = Panel(
        table,
        title="[bold green]DeskPilot SQLite Storage & Memory Status[/bold green]",
        subtitle="[dim]Dual-Layer Persistence Diagnostics[/dim]",
        border_style="green",
        expand=False,
    )
    c.print(panel)


