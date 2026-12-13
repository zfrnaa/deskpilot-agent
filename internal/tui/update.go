package tui

import (
	"fmt"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deskpilot/internal/agents"
	"deskpilot/internal/boot"
)

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case tickMsg:
		m.now = time.Time(msg)
		m.spinIdx = (m.spinIdx + 1) % len(spinnerFrames)
		if m.tempLoading || m.calendarLoading || m.wingetLoading || m.newsLoading || m.screenshotsBusy || m.downloadsBusy || m.systemCareBusy || m.bookmarksBusy || m.readLaterBusy || m.pkgUpgrading || len(m.pkgDetailLoading) > 0 {
			return m, tickCmd()
		}
	case screenshotsDoneMsg:
		m.screenshotsBusy = false
		m.screenshotsDone = true
		m.screenshotsRes = agents.ScreenshotResult(msg)
		if m.screenshotsRes.Err != nil {
			m.agentStatus = "Screenshots error: " + m.screenshotsRes.Err.Error()
		} else if m.screenshotsRes.DryRun {
			m.agentStatus = fmt.Sprintf("Screenshots: %d found (%s) [dry-run]", m.screenshotsRes.TotalFound, m.screenshotsRes.Provider)
		} else {
			m.agentStatus = fmt.Sprintf("Screenshots: organized %d/%d (%s)", m.screenshotsRes.Organized, m.screenshotsRes.TotalFound, m.screenshotsRes.Provider)
		}
	case readLaterDoneMsg:
		m.readLaterBusy = false
		m.readLaterDone = true
		m.readLaterRes = agents.ReadLaterResult(msg)
		if m.readLaterRes.Err != nil {
			m.agentStatus = "Read-Later error: " + m.readLaterRes.Err.Error()
		} else if m.readLaterRes.Notice != "" {
			m.agentStatus = "Read-Later: " + m.readLaterRes.Notice
		} else if m.readLaterRes.TodaysPick != nil {
			m.agentStatus = fmt.Sprintf("Today's Pick (%d items): %s", len(m.readLaterRes.Items), truncate(m.readLaterRes.TodaysPick.Title, 40))
		} else {
			m.agentStatus = "Read-Later: 0 unread items"
		}
	case calendarDoneMsg:
		m.calendarLoading = false
		m.calendarRes = boot.CalendarResult(msg)
		st := loadCadenceState()
		resCopy := m.calendarRes
		st.LastCalendarRes = &resCopy
		saveCadenceState(st)
	case systemCareDoneMsg:
		m.systemCareBusy = false
		m.systemCareDone = true
		m.systemCareRes = boot.SystemCareResult(msg)
		verb := "Cleaned"
		if m.systemCareRes.DryRun {
			verb = "Eligible"
		}
		m.agentStatus = fmt.Sprintf("SystemCare: %s %d files (%s)",
			verb, m.systemCareRes.FilesCleaned, boot.FormatBytes(m.systemCareRes.BytesFreed))
	case monthlySystemCareDoneMsg:
		if msg.ran {
			m.systemCareDone = true
			m.systemCareRes = msg.res
			if msg.res.FilesCleaned > 0 {
				m.agentStatus = fmt.Sprintf("Monthly SystemCare: cleaned %d files (%s)",
					msg.res.FilesCleaned, boot.FormatBytes(msg.res.BytesFreed))
			}
		}
	case bookmarkDoneMsg:
		m.bookmarksBusy = false
		m.bookmarksDone = true
		m.bookmarksRes = agents.BookmarkCleanupResult(msg)
		if m.bookmarksRes.DryRun {
			m.showBookmarkModal = true
			if len(m.bookmarksRes.BrowsersModified) == 0 {
				m.agentStatus = "Bookmarks audit: already clean (0 issues)"
			} else {
				m.agentStatus = fmt.Sprintf("Bookmarks audit [%s] • %d dupes, %d messy titles", strings.Join(m.bookmarksRes.BrowsersModified, ", "), m.bookmarksRes.DuplicatesRemoved, m.bookmarksRes.TitlesCleaned)
			}
			return m, nil
		}
		m.showBookmarkModal = true
		if len(m.bookmarksRes.BrowsersModified) == 0 {
			m.agentStatus = "Bookmarks: already clean (0 changes)"
		} else {
			m.agentStatus = fmt.Sprintf("Bookmarks [%s] • %d dupes removed, %d titles cleaned", strings.Join(m.bookmarksRes.BrowsersModified, ", "), m.bookmarksRes.DuplicatesRemoved, m.bookmarksRes.TitlesCleaned)
		}
	case pkgDetailMsg:
		d := boot.PackageDetail(msg)
		delete(m.pkgDetailLoading, d.ID)
		m.pkgDetails[d.ID] = d
	case pkgUpgradeDoneMsg:
		m.pkgUpgradedAny = true
		m.pkgUpgradeDone++
		if msg.err != nil {
			m.pkgUpgradeStatus = fmt.Sprintf("Failed %s: %v", msg.name, msg.err)
		} else {
			m.pkgUpgradeStatus = fmt.Sprintf("✓ Upgraded %s", msg.name)
			// Immediately remove the upgraded package from the visible list
			filtered := make([]boot.PackageUpdate, 0, len(m.wingetRes.Updates))
			for _, u := range m.wingetRes.Updates {
				if u.ID != msg.id {
					filtered = append(filtered, u)
				}
			}
			m.wingetRes.Updates = filtered
			if m.pkgSelected >= len(m.wingetRes.Updates) && m.pkgSelected > 0 {
				m.pkgSelected = len(m.wingetRes.Updates) - 1
			}
		}
		if len(msg.remaining) > 0 {
			next := msg.remaining[0]
			m.pkgUpgradeCurrent = next.Name
			m.pkgUpgradeStatus = fmt.Sprintf("Upgrading %s (%d/%d)...", next.Name, m.pkgUpgradeDone+1, m.pkgUpgradeTotal)
			return m, tea.Batch(tickCmd(), upgradePkgCmd(next, msg.remaining[1:]))
		}
		// Batch finished: stop upgrading and auto-refetch winget in the background
		m.pkgUpgrading = false
		m.pkgUpgradeCurrent = ""
		m.wingetLoading = true
		return m, tea.Batch(tickCmd(), m.runWingetCmd(), m.ensureSelectedPkgDetail())
	case tempDoneMsg:
		m.tempLoading = false
		m.tempRes = boot.TempCleanResult(msg)
		if m.pendingAutoBriefing && !m.wingetLoading && !m.newsLoading && !m.calendarLoading {
			m.pendingAutoBriefing = false
			return m, m.speakBriefingCmd()
		}
	case wingetDoneMsg:
		m.wingetLoading = false
		m.wingetRes = boot.WingetResult(msg)
		if m.pendingAutoBriefing && !m.tempLoading && !m.newsLoading && !m.calendarLoading {
			m.pendingAutoBriefing = false
			return m, m.speakBriefingCmd()
		}
	case newsDoneMsg:
		m.newsLoading = false
		m.newsRes = boot.NewsResult(msg)
		if m.pendingAutoBriefing && !m.tempLoading && !m.wingetLoading && !m.calendarLoading {
			m.pendingAutoBriefing = false
			return m, m.speakBriefingCmd()
		}
	case downloadsDoneMsg:
		m.downloadsBusy = false
		m.downloadsDone = true
		m.downloadsRes = agents.DownloadsResult(msg)
		if m.downloadsRes.Err != nil {
			m.agentStatus = "Downloads error: " + m.downloadsRes.Err.Error()
		} else if m.downloadsRes.DryRun {
			m.agentStatus = fmt.Sprintf("Downloads: %d files (%s, %d stale) [dry-run]",
				m.downloadsRes.TotalFound, boot.FormatBytes(m.downloadsRes.TotalBytes), m.downloadsRes.StaleCount)
		} else {
			m.agentStatus = fmt.Sprintf("Downloads: organized %d/%d files (%s)",
				m.downloadsRes.TotalMoved, m.downloadsRes.TotalFound, boot.FormatBytes(m.downloadsRes.TotalBytes))
		}
	case voiceDoneMsg:
		if msg.err != nil {
			m.voiceStatus = msg.err.Error()
		} else {
			m.voiceStatus = fmt.Sprintf("Today's briefing spoken (%s).", msg.engine)
		}
	case tea.MouseMsg:
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.scrollFocused(-1)
		case tea.MouseButtonWheelDown:
			m.scrollFocused(1)
		}
	case tea.KeyMsg:
		if m.showPalette {
			filtered := m.filteredPalette()
			switch msg.String() {
			case "esc", "ctrl+k":
				m.showPalette = false
				m.paletteQuery = ""
				m.paletteSelected = 0
				return m, nil
			case "up", "ctrl+p":
				if m.paletteSelected > 0 {
					m.paletteSelected--
				}
				return m, nil
			case "down", "ctrl+n":
				if m.paletteSelected < len(filtered)-1 {
					m.paletteSelected++
				}
				return m, nil
			case "backspace":
				if len(m.paletteQuery) > 0 {
					r := []rune(m.paletteQuery)
					m.paletteQuery = string(r[:len(r)-1])
					m.paletteSelected = 0
				}
				return m, nil
			case "enter":
				if len(filtered) > 0 && m.paletteSelected < len(filtered) {
					chosen := filtered[m.paletteSelected].Key
					m.showPalette = false
					m.paletteQuery = ""
					m.paletteSelected = 0
					return m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(chosen)})
				}
				return m, nil
			default:
				if len(msg.Runes) > 0 {
					m.paletteQuery += string(msg.Runes)
					m.paletteSelected = 0
				}
				return m, nil
			}
		}

		if m.showBookmarkModal {
			switch msg.String() {
			case "esc", "q", "n", "N":
				m.showBookmarkModal = false
				return m, nil
			case "enter", "y", "Y":
				if m.bookmarksRes.DryRun && len(m.bookmarksRes.BrowsersModified) > 0 && !m.bookmarksBusy {
					m.bookmarksBusy = true
					m.agentStatus = "Cleaning bookmarks..."
					return m, tea.Batch(tickCmd(), m.runBookmarksCmd(false))
				}
				m.showBookmarkModal = false
				return m, nil
			}
			return m, nil
		}
		if m.showSystemCareModal {
			switch msg.String() {
			case "esc", "q", "enter":
				m.showSystemCareModal = false
				return m, nil
			case "r":
				if !m.systemCareBusy {
					m.systemCareBusy = true
					m.agentStatus = "Running 3-in-1 SystemCare Deep Clean..."
					return m, tea.Batch(tickCmd(), m.runSystemCareCmd())
				}
				return m, nil
			}
			return m, nil
		}
		if m.showReadLaterModal {
			switch msg.String() {
			case "esc", "q":
				m.showReadLaterModal = false
				return m, nil
			case "up", "k":
				if m.readLaterSelected > 0 {
					m.readLaterSelected--
				}
				return m, nil
			case "down", "j":
				if m.readLaterSelected < len(m.readLaterRes.Items)-1 {
					m.readLaterSelected++
				}
				return m, nil
			case "enter", "o":
				if len(m.readLaterRes.Items) > 0 && m.readLaterSelected < len(m.readLaterRes.Items) {
					it := m.readLaterRes.Items[m.readLaterSelected]
					targetURL := it.SourceURL
					if targetURL == "" {
						targetURL = it.URL
					}
					if targetURL != "" {
						_ = exec.Command("cmd", "/c", "start", "", targetURL).Start()
						m.agentStatus = "Opened in browser: " + truncate(it.Title, 38)
					}
				}
				return m, nil
			}
			return m, nil
		}

		if m.showNewsModal {
			switch msg.String() {
			case "esc", "q":
				m.showNewsModal = false
			case "up", "k":
				if m.newsSelected > 0 {
					m.newsSelected--
				}
			case "down", "j":
				if m.newsSelected < len(m.newsRes.Items)-1 {
					m.newsSelected++
				}
			case "enter", "o":
				if len(m.newsRes.Items) > 0 && m.newsSelected < len(m.newsRes.Items) {
					if link := m.newsRes.Items[m.newsSelected].Link; link != "" {
						_ = exec.Command("cmd", "/c", "start", "", link).Start()
					}
				}
			}
			return m, nil
		}
		if m.showPkgModal {
			switch msg.String() {
			case "esc", "q":
				m.showPkgModal = false
				if m.pkgUpgradedAny {
					m.pkgUpgradedAny = false
					m.wingetLoading = true
					return m, tea.Batch(tickCmd(), m.runWingetCmd())
				}
				return m, nil
			case "up", "k":
				if m.pkgSelected > 0 {
					m.pkgSelected--
					return m, m.ensureSelectedPkgDetail()
				}
				return m, nil
			case "down", "j":
				if m.pkgSelected < len(m.wingetRes.Updates)-1 {
					m.pkgSelected++
					return m, m.ensureSelectedPkgDetail()
				}
				return m, nil
			case "enter", "u":
				if !m.pkgUpgrading && len(m.wingetRes.Updates) > 0 && m.pkgSelected < len(m.wingetRes.Updates) {
					pkg := m.wingetRes.Updates[m.pkgSelected]
					m.pkgUpgrading = true
					m.pkgUpgradeTotal = 1
					m.pkgUpgradeDone = 0
					m.pkgUpgradeCurrent = pkg.Name
					m.pkgUpgradeStatus = fmt.Sprintf("Upgrading %s...", pkg.Name)
					return m, tea.Batch(tickCmd(), upgradePkgCmd(pkg, nil))
				}
				return m, nil
			case "a":
				if !m.pkgUpgrading && len(m.wingetRes.Updates) > 0 {
					m.pkgUpgrading = true
					m.pkgUpgradeTotal = len(m.wingetRes.Updates)
					m.pkgUpgradeDone = 0
					first := m.wingetRes.Updates[0]
					m.pkgUpgradeCurrent = first.Name
					m.pkgUpgradeStatus = fmt.Sprintf("Upgrading %s (1/%d)...", first.Name, m.pkgUpgradeTotal)
					return m, tea.Batch(tickCmd(), upgradePkgCmd(first, m.wingetRes.Updates[1:]))
				}
				return m, nil
			}
			return m, nil
		}

		switch msg.String() {
		case "q", "0", "ctrl+c":
			return m, tea.Quit
		case "ctrl+k", "/":
			m.showPalette = true
			m.paletteQuery = ""
			m.paletteSelected = 0
			return m, nil
		case "u":
			m.showPkgModal = true
			m.pkgSelected = 0
			m.pkgUpgradeStatus = ""
			return m, m.ensureSelectedPkgDetail()
		case "enter":
			if m.focusedCard == 2 {
				m.showPkgModal = true
				m.pkgSelected = 0
				m.pkgUpgradeStatus = ""
				return m, m.ensureSelectedPkgDetail()
			}
		case "tab":
			m.focusedCard = (m.focusedCard + 1) % 3
		case "up", "k":
			m.scrollFocused(-1)
		case "down", "j":
			m.scrollFocused(1)
		case "pgup":
			m.scrollFocused(-4)
		case "pgdown":
			m.scrollFocused(4)
		case "r":
			m.tempLoading = true
			m.calendarLoading = true
			m.wingetLoading = true
			m.newsLoading = true
			m.newsScroll = 0
			m.wingetScroll = 0
			m.voiceStatus = ""
			return m, tea.Batch(tickCmd(), m.runTempCmd(), m.runCalendarCmd(), m.runWingetCmd(), m.runNewsCmd())
		case "6", "c":
			m.showSystemCareModal = true
			if !m.systemCareBusy {
				m.systemCareBusy = true
				m.agentStatus = "Running 3-in-1 SystemCare Deep Clean..."
				return m, tea.Batch(tickCmd(), m.runSystemCareCmd())
			}
			return m, nil
		case "1":
			if !m.screenshotsBusy {
				m.screenshotsBusy = true
				m.agentStatus = "Running Smart Screenshot Sorter..."
				return m, tea.Batch(tickCmd(), m.runScreenshotsCmd())
			}
		case "2":
			if !m.downloadsBusy {
				m.downloadsBusy = true
				m.agentStatus = "Running Downloads Hygiene..."
				return m, tea.Batch(tickCmd(), m.runDownloadsCmd())
			}
		case "3":
			if !m.bookmarksBusy {
				m.bookmarksBusy = true
				m.agentStatus = "Auditing bookmarks across installed browsers..."
				return m, tea.Batch(tickCmd(), m.runBookmarksCmd(true))
			}
		case "4":
			m.showPkgModal = true
			return m, nil
		case "5":
			m.showReadLaterModal = true
			m.readLaterSelected = 0
			if !m.readLaterBusy && !m.readLaterDone {
				m.readLaterBusy = true
				m.agentStatus = "Fetching Notion Read-Later Digest..."
				return m, tea.Batch(tickCmd(), m.runReadLaterCmd())
			}
			return m, nil
		case "n":
			if len(m.newsRes.Items) > 0 {
				m.showNewsModal = true
			}
			return m, nil
		case "v":
			m.voiceStatus = "Synthesizing today's briefing via Piper..."
			return m, m.speakBriefingCmd()
		}
	}
	return m, nil
}

