package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deskpilot/internal/agents"
	"deskpilot/internal/boot"
	"deskpilot/internal/voice"
)

type tempDoneMsg boot.TempCleanResult
type calendarDoneMsg boot.CalendarResult
type systemCareDoneMsg boot.SystemCareResult
type monthlySystemCareDoneMsg struct {
	res boot.SystemCareResult
	ran bool
}
type wingetDoneMsg boot.WingetResult
type newsDoneMsg boot.NewsResult
type voiceDoneMsg struct {
	engine string
	err    error
}
type screenshotsDoneMsg agents.ScreenshotResult
type downloadsDoneMsg agents.DownloadsResult
type bookmarkDoneMsg agents.BookmarkCleanupResult
type readLaterDoneMsg agents.ReadLaterResult
type pkgDetailMsg boot.PackageDetail
type pkgUpgradeDoneMsg struct {
	id        string
	name      string
	err       error
	remaining []boot.PackageUpdate
}
type tickMsg time.Time

func tickCmd() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}


func (m Model) runCalendarCmd() tea.Cmd {
	cfg := m.cfg.Calendar
	return func() tea.Msg {
		return calendarDoneMsg(boot.RunCalendarAgenda(cfg))
	}
}

func (m Model) runSystemCareCmd() tea.Cmd {
	dryRun := m.dryRun
	storageCfg := m.cfg.Storage
	return func() tea.Msg {
		res := boot.RunSystemCareDeepClean(context.Background(), dryRun)
		if !dryRun && storageCfg.Enabled {
			_ = boot.RecordMonthlySystemCareRunAtPath(storageCfg.DbPath)
		}
		return systemCareDoneMsg(res)
	}
}

func (m Model) runMonthlySystemCareCmd() tea.Cmd {
	dryRun := m.dryRun
	storageCfg := m.cfg.Storage
	return func() tea.Msg {
		if !storageCfg.Enabled {
			return monthlySystemCareDoneMsg{}
		}
		res, ran, _ := boot.RunMonthlySystemCareIfDue(
			context.Background(),
			storageCfg.DbPath,
			boot.MonthlySystemCareCadenceDays,
			dryRun,
		)
		return monthlySystemCareDoneMsg{res: res, ran: ran}
	}
}

func (m Model) runScreenshotsCmd() tea.Cmd {
	cfg := m.cfg.Screenshots
	dryRun := m.dryRun
	return func() tea.Msg {
		return screenshotsDoneMsg(agents.RunScreenshotSorter(context.Background(), cfg, dryRun))
	}
}

func (m Model) runBookmarksCmd(dryRun bool) tea.Cmd {
	return func() tea.Msg {
		return bookmarkDoneMsg(agents.RunBookmarkCleanup(context.Background(), dryRun))
	}
}

func (m Model) runReadLaterCmd() tea.Cmd {
	cfg := m.cfg.Notion
	return func() tea.Msg {
		return readLaterDoneMsg(agents.RunReadLaterDigest(context.Background(), cfg))
	}
}

func (m Model) runTempCmd() tea.Cmd {
	cfg := m.cfg.TempCleaner
	dryRun := m.dryRun
	return func() tea.Msg {
		return tempDoneMsg(boot.RunTempCleaner(cfg, dryRun))
	}
}

func (m Model) runWingetCmd() tea.Cmd {
	cfg := m.cfg.Winget
	return func() tea.Msg {
		return wingetDoneMsg(boot.RunWingetCheck(cfg))
	}
}

func (m Model) runNewsCmd() tea.Cmd {
	cfg := m.cfg.News
	return func() tea.Msg {
		return newsDoneMsg(boot.RunNewsDigest(cfg))
	}
}

func (m Model) speakBriefingCmd() tea.Cmd {
	cfg := m.cfg.Voice
	var parts []string
	parts = append(parts, fmt.Sprintf(
		"DeskPilot today's briefing. %d temporary files processed, freeing %s. %d software updates available.",
		m.tempRes.FilesRemoved,
		boot.FormatBytes(m.tempRes.BytesFreed),
		len(m.wingetRes.Updates),
	))

	if len(m.calendarRes.Events) > 0 {
		parts = append(parts, fmt.Sprintf("You have %d events on today's schedule.", len(m.calendarRes.Events)))
		for i, ev := range m.calendarRes.Events {
			if i >= 3 {
				break
			}
			parts = append(parts, fmt.Sprintf("At %s, %s.", ev.Start, ev.Summary))
		}
	} else if m.calendarRes.Err == nil && m.calendarRes.Notice == "" {
		parts = append(parts, "Your schedule is clear today.")
	}

	if len(m.newsRes.Items) > 0 {
		parts = append(parts, "Here are today's top headlines.")
		for _, item := range m.newsRes.Items {
			title := item.Title
			if idx := strings.LastIndex(title, " - "); idx > 0 {
				title = strings.TrimSpace(title[:idx])
			}
			parts = append(parts, fmt.Sprintf("%s: %s.", item.Topic, title))
		}
	}

	summary := strings.Join(parts, " ")
	return func() tea.Msg {
		engine, err := voice.Speak(cfg, summary)
		return voiceDoneMsg{engine: engine, err: err}
	}
}

func (m Model) runDownloadsCmd() tea.Cmd {
	cfg := m.cfg.Downloads
	dryRun := m.dryRun
	return func() tea.Msg {
		return downloadsDoneMsg(agents.RunDownloadsHygiene(context.Background(), cfg, dryRun))
	}
}

func fetchPkgDetailCmd(pkgID string) tea.Cmd {
	return func() tea.Msg {
		return pkgDetailMsg(boot.FetchPackageDetail(pkgID))
	}
}

func upgradePkgCmd(pkg boot.PackageUpdate, remaining []boot.PackageUpdate) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		err := boot.RunPackageUpgrade(ctx, pkg.ID)
		return pkgUpgradeDoneMsg{
			id:        pkg.ID,
			name:      pkg.Name,
			err:       err,
			remaining: remaining,
		}
	}
}

