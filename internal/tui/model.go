package tui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deskpilot/internal/agents"
	"deskpilot/internal/boot"
	"deskpilot/internal/config"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// 5-row block-art masks matching DeskPilot's Python TUI wordmark.

type Model struct {
	cfg        *config.Config
	configPath string
	dryRun     bool
	width      int
	height     int

	spinIdx         int
	tempLoading         bool
	calendarLoading     bool
	wingetLoading       bool
	newsLoading         bool
	pendingAutoBriefing bool

	tempRes     boot.TempCleanResult
	calendarRes boot.CalendarResult
	wingetRes   boot.WingetResult
	newsRes     boot.NewsResult

	voiceStatus      string
	agentStatus      string
	systemCareBusy   bool
	systemCareDone   bool
	systemCareRes    boot.SystemCareResult
	screenshotsBusy  bool
	screenshotsDone  bool
	screenshotsRes   agents.ScreenshotResult
	downloadsBusy    bool
	downloadsDone    bool
	downloadsRes     agents.DownloadsResult
	bookmarksBusy    bool
	bookmarksDone    bool
	bookmarksRes     agents.BookmarkCleanupResult
	readLaterBusy    bool
	readLaterDone    bool
	readLaterRes     agents.ReadLaterResult
	langsmithActive  bool
	now              time.Time

	focusedCard    int // 0 = News, 1 = Today's Agenda, 2 = Package Updates
	newsScroll     int
	calendarScroll int
	wingetScroll   int

	showPkgModal       bool
	showBookmarkModal  bool
	pkgSelected       int
	pkgDetails        map[string]boot.PackageDetail
	pkgDetailLoading  map[string]bool
	pkgUpgrading      bool
	pkgUpgradeTotal   int
	pkgUpgradeDone    int
	pkgUpgradeCurrent string
	pkgUpgradeStatus  string
	pkgUpgradedAny    bool

	showReadLaterModal  bool
	readLaterSelected   int
	showSystemCareModal bool
	showNewsModal       bool
	newsSelected        int

	showPalette     bool
	paletteQuery    string
	paletteSelected int
}

type paletteCmd struct {
	Key   string
	Title string
	Desc  string
}

var allPaletteCommands = []paletteCmd{
	{Key: "u", Title: "Winget Package Inspector & Upgrader", Desc: "Inspect changelogs and upgrade packages"},
	{Key: "c", Title: "SystemCare Deep Clean", Desc: "Clean dev, browser, app & shader caches, logs & dumps"},
	{Key: "1", Title: "Smart Screenshot Sorter", Desc: "Classify & organize screenshots semantically"},
	{Key: "2", Title: "Downloads Hygiene", Desc: "Categorize top-level Downloads & flag stale files"},
	{Key: "3", Title: "Bookmarks Cleaning", Desc: "Remove duplicate URLs & clean messy bookmark titles"},
	{Key: "4", Title: "Notion Read-Later Digest", Desc: "Browse Notion Read-Later & open Today's Pick"},
	{Key: "v", Title: "Speak Today's Briefing (Piper)", Desc: "Read hygiene, agenda & headlines aloud"},
	{Key: "r", Title: "Refresh All Boot Tasks", Desc: "Re-run hygiene, calendar, winget & news"},
}

func NewModel(cfg *config.Config, configPath string, dryRun, langsmithActive bool) Model {
	return Model{
		cfg:              cfg,
		configPath:       configPath,
		dryRun:           dryRun,
		langsmithActive:  langsmithActive,
		width:            120,
		height:           36,
		tempLoading:         true,
		calendarLoading:     true,
		wingetLoading:       true,
		newsLoading:         true,
		pendingAutoBriefing: shouldRunDailyBriefing(),
		now:              time.Now(),
		pkgDetails:       make(map[string]boot.PackageDetail),
		pkgDetailLoading: make(map[string]bool),
	}
}


func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{
		tickCmd(),
		m.runTempCmd(),
		m.runMonthlySystemCareCmd(),
		m.runWingetCmd(),
		m.runNewsCmd(),
	}
	if shouldRunCalendar() {
		cmds = append(cmds, m.runCalendarCmd())
	} else {
		st := loadCadenceState()
		if st.LastCalendarRes != nil {
			cmds = append(cmds, func() tea.Msg {
				return calendarDoneMsg(*st.LastCalendarRes)
			})
		} else {
			cmds = append(cmds, func() tea.Msg {
				return calendarDoneMsg(boot.CalendarResult{})
			})
		}
	}
	return tea.Batch(cmds...)
}


func (m Model) filteredPalette() []paletteCmd {
	q := strings.ToLower(strings.TrimSpace(m.paletteQuery))
	if q == "" {
		return allPaletteCommands
	}
	var out []paletteCmd
	for _, c := range allPaletteCommands {
		if strings.Contains(strings.ToLower(c.Title), q) ||
			strings.Contains(strings.ToLower(c.Desc), q) ||
			strings.ToLower(c.Key) == q {
			out = append(out, c)
		}
	}
	return out
}

func (m *Model) ensureSelectedPkgDetail() tea.Cmd {
	if len(m.wingetRes.Updates) == 0 || m.pkgSelected >= len(m.wingetRes.Updates) {
		return nil
	}
	id := m.wingetRes.Updates[m.pkgSelected].ID
	if _, ok := m.pkgDetails[id]; ok {
		return nil
	}
	if m.pkgDetailLoading[id] {
		return nil
	}
	m.pkgDetailLoading[id] = true
	return tea.Batch(tickCmd(), fetchPkgDetailCmd(id))
}

func (m *Model) scrollFocused(delta int) {
	switch m.focusedCard {
	case 0:
		m.newsScroll += delta
		if m.newsScroll < 0 {
			m.newsScroll = 0
		}
	case 1:
		m.calendarScroll += delta
		if m.calendarScroll < 0 {
			m.calendarScroll = 0
		}
	case 2:
		m.wingetScroll += delta
		if m.wingetScroll < 0 {
			m.wingetScroll = 0
		}
	}
}

