package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"deskpilot/internal/agents"
	"deskpilot/internal/boot"
	"deskpilot/internal/config"
	"deskpilot/internal/voice"
)

type tempDoneMsg boot.TempCleanResult
type calendarDoneMsg boot.CalendarResult
type systemCareDoneMsg boot.SystemCareResult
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

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// 5-row block-art masks matching DeskPilot's Python TUI wordmark.
var wordmarkLetters = map[rune][]string{
	'D': {"████ ", "█   █", "█   █", "█   █", "████ "},
	'E': {"█████", "█    ", "████ ", "█    ", "█████"},
	'S': {"█████", "█    ", "█████", "    █", "█████"},
	'K': {"█   █", "█  █ ", "███  ", "█  █ ", "█   █"},
	'P': {"████ ", "█   █", "████ ", "█    ", "█    "},
	'I': {"█████", "  █  ", "  █  ", "  █  ", "█████"},
	'L': {"█    ", "█    ", "█    ", "█    ", "█████"},
	'O': {"█████", "█   █", "█   █", "█   █", "█████"},
	'T': {"█████", "  █  ", "  █  ", "  █  ", "  █  "},
}

// Warm Yellow -> Orange -> Coral gradient stops matching DASHBOARD_CSS.
var wordmarkGradient = []string{
	"#ffea79", "#ffd166", "#ffb357", "#f69d50", "#f4845f",
	"#f26a5b", "#ef5350", "#f47067", "#ff8a65",
}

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
	{Key: "c", Title: "3-in-1 SystemCare Deep Clean", Desc: "Clean dev caches (npm, pip, uv) & dumps"},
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

func tickCmd() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{
		tickCmd(),
		m.runTempCmd(),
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

type tuiCadenceState struct {
	LastBriefingDate string               `json:"last_briefing_date"`
	LastCalendarSlot string               `json:"last_calendar_slot"`
	LastCalendarRes  *boot.CalendarResult `json:"last_calendar_res,omitempty"`
}

func cadenceStatePath() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "DeskPilot", "tui_cadence.json")
}

func loadCadenceState() tuiCadenceState {
	var st tuiCadenceState
	if data, err := os.ReadFile(cadenceStatePath()); err == nil {
		_ = json.Unmarshal(data, &st)
	}
	return st
}

func saveCadenceState(st tuiCadenceState) {
	p := cadenceStatePath()
	_ = os.MkdirAll(filepath.Dir(p), 0755)
	if data, err := json.Marshal(st); err == nil {
		_ = os.WriteFile(p, data, 0644)
	}
}

func shouldRunDailyBriefing() bool {
	now := time.Now()
	period := "day"
	if now.Hour() >= 18 {
		period = "night"
	}
	slot := now.Format("2006-01-02") + "-" + period
	st := loadCadenceState()
	if st.LastBriefingDate == slot {
		return false
	}
	st.LastBriefingDate = slot
	saveCadenceState(st)
	return true
}

func shouldRunCalendar() bool {
	now := time.Now()
	period := "day"
	if now.Hour() >= 18 {
		period = "night"
	}
	slot := now.Format("2006-01-02") + "-" + period
	st := loadCadenceState()
	if st.LastCalendarSlot == slot && st.LastCalendarRes != nil && st.LastCalendarRes.Err == nil && st.LastCalendarRes.Notice == "" {
		return false
	}
	st.LastCalendarSlot = slot
	saveCadenceState(st)
	return true
}

func (m Model) runCalendarCmd() tea.Cmd {
	cfg := m.cfg.Calendar
	return func() tea.Msg {
		return calendarDoneMsg(boot.RunCalendarAgenda(cfg))
	}
}

func (m Model) runSystemCareCmd() tea.Cmd {
	dryRun := m.dryRun
	return func() tea.Msg {
		return systemCareDoneMsg(boot.RunSystemCareDeepClean(context.Background(), dryRun))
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

func renderWordmark(bg lipgloss.Color) string {
	word := []rune("DESKPILOT")
	gap := lipgloss.NewStyle().Background(bg).Render(" ")
	var rows []string
	for r := 0; r < 5; r++ {
		var row strings.Builder
		for i, ch := range word {
			col := wordmarkGradient[i%len(wordmarkGradient)]
			st := lipgloss.NewStyle().Foreground(lipgloss.Color(col)).Background(bg).Bold(true)
			row.WriteString(st.Render(wordmarkLetters[ch][r]))
			if i < len(word)-1 {
				row.WriteString(gap)
			}
		}
		rows = append(rows, row.String())
	}
	return strings.Join(rows, "\n")
}

func (m Model) View() string {
	bgCanvas := lipgloss.Color("#0d1117")
	bgCard := lipgloss.Color("#151b23")
	borderCol := lipgloss.Color("#2d333b")
	gold := lipgloss.Color("#ffea79")
	orange := lipgloss.Color("#f69d50")
	blue := lipgloss.Color("#58a6ff")
	green := lipgloss.Color("#3fb950")
	purple := lipgloss.Color("#bc8cff")
	muted := lipgloss.Color("#8b949e")
	textCol := lipgloss.Color("#e6edf3")

	// Flexible sizing that fits strictly inside m.width x m.height so the header never clips.
	const (
		minWidth  = 84
		minHeight = 24
	)
	viewW := m.width
	if viewW < minWidth {
		viewW = minWidth
	}
	viewH := m.height
	if viewH < minHeight {
		viewH = minHeight
	}

	totalW := viewW
	// Outer border adds 2 chars to each card; gap between columns is 2 chars.
	leftW := int(float64(totalW)*0.55) - 2
	rightW := totalW - leftW - 2
	if rightW < 34 {
		rightW = 34
	}

	// Use compact 1-line gradient DESKPILOT header whenever width OR height is tight.
	compactHeader := totalW < 88 || viewH < 36
	headerRows := 5
	if compactHeader {
		headerRows = 1
	}

	// Exact vertical budget for left-border-only panels (0 top/bottom border rows):
	// headerRows + headerSpacer + bentoTotalH + dockSpacer(1) + dock(1) == viewH.
	spacerRows := 1
	if compactHeader {
		spacerRows = 0
	}
	bentoTotalH := viewH - headerRows - spacerRows - 3
	if bentoTotalH < 16 {
		bentoTotalH = 16
	}

	// Right column: 4 panels + 3 gap rows (0 top/bottom borders).
	rightPanelsAvail := bentoTotalH - 3
	hygieneH := 6
	calendarH := 4
	if n := len(m.calendarRes.Events); n > 1 {
		if n > 3 {
			n = 3
		}
		calendarH = 3 + n
	}
	agentH := 5
	wingetH := rightPanelsAvail - hygieneH - calendarH - agentH
	if wingetH < 3 {
		wingetH = 3
	}
	actualRightTotalH := hygieneH + calendarH + wingetH + agentH + 3

	// Left column: 2 panels + 1 gap row; matches actualRightTotalH exactly so ZERO empty space!
	pipelineH := 4
	newsH := actualRightTotalH - pipelineH - 1
	if newsH < 6 {
		newsH = 6
	}

	cardSp := lipgloss.NewStyle().Background(bgCard).Render(" ")
	canvasSp := lipgloss.NewStyle().Background(bgCanvas).Render(" ")

	// OpenCode-inspired tonal panel: subtle elevated surface + crisp left accent bar (no heavy 4-sided box).
	leftBarBorder := lipgloss.Border{Left: "┃"}
	cardBase := lipgloss.NewStyle().
		Border(leftBarBorder, false, false, false, true).
		BorderForeground(borderCol).
		BorderBackground(bgCanvas).
		Background(bgCard).
		Foreground(textCol).
		Padding(1, 2)

	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(gold).Background(bgCard)
	mutedCard := lipgloss.NewStyle().Foreground(muted).Background(bgCard)
	okCard := lipgloss.NewStyle().Foreground(green).Bold(true).Background(bgCard)
	warnCard := lipgloss.NewStyle().Foreground(orange).Bold(true).Background(bgCard)
	textCard := lipgloss.NewStyle().Foreground(textCol).Background(bgCard)

	// --- TOP HEADER (Responsive Wordmark + Meta Block) ---
	modeLabel := "LIVE"
	modeColor := green
	if m.dryRun {
		modeLabel = "DRY-RUN"
		modeColor = orange
	}
	headerStatus := lipgloss.NewStyle().Foreground(green).Background(bgCanvas).Render("● Ready")
	if m.langsmithActive {
		headerStatus += lipgloss.NewStyle().Foreground(muted).Background(bgCanvas).Render(" • LangSmith")
	}
	modePill := headerStatus + canvasSp + canvasSp + lipgloss.NewStyle().
		Foreground(bgCanvas).
		Background(modeColor).
		Bold(true).
		Padding(0, 1).
		Render(modeLabel)

	var header string
	if compactHeader {
		var compactLogo strings.Builder
		for i, ch := range []rune("DESKPILOT") {
			col := wordmarkGradient[i%len(wordmarkGradient)]
			compactLogo.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(col)).Background(bgCanvas).Bold(true).Render(string(ch)))
		}
		leftTitle := compactLogo.String() + canvasSp + canvasSp +
			lipgloss.NewStyle().Foreground(muted).Background(bgCanvas).Render("Command Center")
		rightMeta := lipgloss.NewStyle().Foreground(muted).Background(bgCanvas).Render(m.now.Format("Mon, 02 Jan 15:04")) +
			canvasSp + canvasSp + modePill
		gapW := totalW - lipgloss.Width(leftTitle) - lipgloss.Width(rightMeta)
		if gapW < 2 {
			gapW = 2
		}
		header = lipgloss.JoinHorizontal(
			lipgloss.Center,
			leftTitle,
			lipgloss.NewStyle().Background(bgCanvas).Width(gapW).Render(""),
			rightMeta,
		)
	} else {
		logoBlock := renderWordmark(bgCanvas)
		metaW := totalW - lipgloss.Width(logoBlock) - 2
		if metaW < 24 {
			metaW = 24
		}
		metaLines := []string{
			lipgloss.NewStyle().Foreground(gold).Background(bgCanvas).Bold(true).Render("DeskPilot Command Center"),
			lipgloss.NewStyle().Foreground(muted).Background(bgCanvas).Render(m.now.Format("Mon, 02 Jan 2006  15:04:05")),
			lipgloss.NewStyle().Background(bgCanvas).Render(""),
			modePill,
		}
		metaBlock := lipgloss.NewStyle().
			Background(bgCanvas).
			Align(lipgloss.Right).
			PaddingRight(2).
			Width(metaW).
			Height(5).
			Render(strings.Join(metaLines, "\n"))

		headerGap := lipgloss.NewStyle().Background(bgCanvas).Width(2).Height(5).Render("")
		header = lipgloss.JoinHorizontal(lipgloss.Top, logoBlock, headerGap, metaBlock)
	}

	// --- LEFT COLUMN: 1. Agent Workflow Pipeline ---
	pillDone := lipgloss.NewStyle().Foreground(bgCanvas).Background(green).Bold(true).Padding(0, 1)
	pillRun := lipgloss.NewStyle().Foreground(bgCanvas).Background(orange).Bold(true).Padding(0, 1)
	pillIdle := lipgloss.NewStyle().Foreground(textCol).Background(lipgloss.Color("#21262d")).Padding(0, 1)
	conn := mutedCard.Render(" ──▶ ")
	sp := spinnerFrames[m.spinIdx]

	stepTemp := pillDone.Render("✓ Hygiene")
	if m.tempLoading {
		stepTemp = pillRun.Render(sp + " Hygiene")
	}
	stepWinget := pillDone.Render("✓ Winget")
	if m.wingetLoading {
		stepWinget = pillRun.Render(sp + " Winget")
	}
	stepNews := pillDone.Render("✓ News")
	if m.newsLoading {
		stepNews = pillRun.Render(sp + " News")
	}
	stepReady := pillIdle.Render("● Ready")
	if !m.tempLoading && !m.wingetLoading && !m.newsLoading {
		stepReady = pillDone.Render("◆ Ready")
	}

	pipelineContent := titleStyle.Render("◈ AGENT WORKFLOW PIPELINE") + "\n" +
		stepTemp + conn + stepWinget + conn + stepNews + conn + stepReady
	pipelineCard := cardBase.Width(leftW).Height(pipelineH).MaxHeight(pipelineH + 2).Render(pipelineContent)

	// --- LEFT COLUMN: 2. Curated Today's News Briefing (Scrollable & Wrapped) ---
	var allNewsLines []string
	if m.newsLoading {
		allNewsLines = append(allNewsLines, warnCard.Render(sp+" Fetching live RSS intelligence feeds..."))
	} else if len(m.newsRes.Items) == 0 {
		allNewsLines = append(allNewsLines, mutedCard.Render("No headlines available (offline or disabled)."))
	} else {
		innerNewsW := leftW - 17
		if innerNewsW < 24 {
			innerNewsW = 24
		}
		for i, it := range m.newsRes.Items {
			chipColor := blue
			switch strings.ToLower(it.Topic) {
			case "malaysia":
				chipColor = green
			case "music":
				chipColor = purple
			}
			chip := lipgloss.NewStyle().
				Foreground(bgCanvas).
				Background(chipColor).
				Bold(true).
				Width(10).
				Align(lipgloss.Center).
				Render(strings.ToUpper(it.Topic))

			wrapped := lipgloss.NewStyle().
				Foreground(textCol).
				Background(bgCard).
				Width(innerNewsW).
				Render(it.Title)

			row := lipgloss.JoinHorizontal(lipgloss.Top, chip, cardSp, wrapped)
			if i > 0 {
				allNewsLines = append(allNewsLines, "")
			}
			allNewsLines = append(allNewsLines, strings.Split(row, "\n")...)
		}
	}

	newsVisibleH := newsH - 2
	if newsVisibleH < 1 {
		newsVisibleH = 1
	}
	newsStart, newsMax := clampScroll(m.newsScroll, len(allNewsLines), newsVisibleH)
	newsEnd := newsStart + newsVisibleH
	if newsEnd > len(allNewsLines) {
		newsEnd = len(allNewsLines)
	}
	newsTitle := titleStyle.Render("◈ CURATED TODAY'S NEWS BRIEFING")
	if newsMax > 0 {
		newsTitle += cardSp + mutedCard.Render(fmt.Sprintf("[↑↓ %d/%d]", newsStart+1, newsMax+1))
	}
	newsBody := newsTitle + "\n\n" + strings.Join(allNewsLines[newsStart:newsEnd], "\n")
	newsCardStyle := cardBase.Width(leftW).Height(newsH)
	if m.focusedCard == 0 {
		newsCardStyle = newsCardStyle.BorderForeground(orange)
	}
	newsCard := newsCardStyle.Render(newsBody)

	leftColGap := lipgloss.NewStyle().Background(bgCanvas).Width(leftW + 1).Render("")
	leftCol := lipgloss.JoinVertical(lipgloss.Left, pipelineCard, leftColGap, newsCard)

	// --- RIGHT COLUMN: 1. System Hygiene & Storage Metrics ---
	var hygLines []string
	hygLines = append(hygLines, titleStyle.Render("◈ SYSTEM HYGIENE & STORAGE METRICS"))
	if m.tempLoading {
		hygLines = append(hygLines, mutedCard.Render("Status:")+cardSp+warnCard.Render(sp+" Scanning temporary files..."))
	} else if m.tempRes.Err != nil {
		hygLines = append(hygLines, mutedCard.Render("Status:")+cardSp+warnCard.Render("Error: "+m.tempRes.Err.Error()))
	} else {
		statusBadge := okCard.Render("● Cleared")
		if m.tempRes.DryRun {
			statusBadge = warnCard.Render("● Dry-Run")
		}
		if m.systemCareBusy {
			statusBadge = warnCard.Render(sp + " Deep Cleaning...")
		}
		totalFiles := m.tempRes.FilesRemoved + m.systemCareRes.FilesCleaned
		totalBytes := m.tempRes.BytesFreed + m.systemCareRes.BytesFreed
		hygLines = append(hygLines, mutedCard.Render("Status:")+cardSp+statusBadge)
		hygLines = append(hygLines, mutedCard.Render("Cleaned:")+cardSp+textCard.Render(fmt.Sprintf("%d files (%s)", totalFiles, boot.FormatBytes(totalBytes))))

		freeGB, totalGB, usedPct := getDiskUsageGB("C:\\")
		if totalGB > 0 {
			barW := 16
			filled := min(barW, max(0, (usedPct*barW)/100))
			bar := lipgloss.NewStyle().Foreground(orange).Background(bgCard).Render(strings.Repeat("#", filled)) +
				mutedCard.Render(strings.Repeat("-", barW-filled))
			hygLines = append(hygLines, mutedCard.Render("Disk:  ")+cardSp+textCard.Render("[")+bar+textCard.Render("]")+cardSp+okCard.Render(fmt.Sprintf("%d%% used", usedPct)))
			hygLines = append(hygLines, mutedCard.Render("Space: ")+cardSp+okCard.Render(fmt.Sprintf("%.1f GB free", freeGB))+cardSp+mutedCard.Render(fmt.Sprintf("of %.1f GB", totalGB)))
		}
	}
	hygieneCard := cardBase.Width(rightW).Height(hygieneH).MaxHeight(hygieneH + 2).Render(strings.Join(hygLines, "\n"))

	// --- RIGHT COLUMN: 2. Today's Agenda (Scrollable) ---
	var allCalLines []string
	if m.calendarLoading {
		allCalLines = append(allCalLines, warnCard.Render(sp+" Syncing Google Calendar..."))
	} else if m.calendarRes.Err != nil {
		allCalLines = append(allCalLines, warnCard.Render("Calendar error: "+truncate(m.calendarRes.Err.Error(), rightW-20)))
	} else if m.calendarRes.Notice != "" {
		allCalLines = append(allCalLines, mutedCard.Render(m.calendarRes.Notice))
	} else if len(m.calendarRes.Events) == 0 {
		allCalLines = append(allCalLines, okCard.Render("✓ Clear schedule today."))
	} else {
		for _, ev := range m.calendarRes.Events {
			chip := lipgloss.NewStyle().Foreground(bgCanvas).Background(blue).Bold(true).Padding(0, 1).Render(ev.Start)
			allCalLines = append(allCalLines, chip+cardSp+textCard.Render(truncate(ev.Summary, rightW-15)))
		}
	}
	calVisibleH := calendarH - 1
	if calVisibleH < 1 {
		calVisibleH = 1
	}
	calStart, calMax := clampScroll(m.calendarScroll, len(allCalLines), calVisibleH)
	calEnd := calStart + calVisibleH
	if calEnd > len(allCalLines) {
		calEnd = len(allCalLines)
	}
	calTitle := titleStyle.Render("◈ TODAY'S AGENDA")
	if calMax > 0 {
		calTitle += cardSp + mutedCard.Render(fmt.Sprintf("[↑↓ %d/%d]", calStart+1, calMax+1))
	}
	calBody := calTitle + "\n" + strings.Join(allCalLines[calStart:calEnd], "\n")
	calCardStyle := cardBase.Width(rightW).Height(calendarH).MaxHeight(calendarH + 2)
	if m.focusedCard == 1 {
		calCardStyle = calCardStyle.BorderForeground(orange)
	}
	calendarCard := calCardStyle.Render(calBody)

	// --- RIGHT COLUMN: 2. Package Updates (Scrollable) ---
	var allWgLines []string
	if m.wingetLoading {
		allWgLines = append(allWgLines, warnCard.Render(sp+" Querying Windows Package Manager..."))
	} else if m.wingetRes.Err != nil {
		allWgLines = append(allWgLines, warnCard.Render("Winget error: "+m.wingetRes.Err.Error()))
	} else if len(m.wingetRes.Updates) == 0 {
		allWgLines = append(allWgLines, okCard.Render("✓ All tracked packages are up to date."))
	} else {
		allWgLines = append(allWgLines, warnCard.Render(fmt.Sprintf("%d upgrades available:", len(m.wingetRes.Updates))))
		for _, u := range m.wingetRes.Updates {
			row := okCard.Render("▸") + cardSp +
				textCard.Render(truncate(u.Name, 22)) + cardSp +
				mutedCard.Render(fmt.Sprintf("%s → %s", u.Version, u.Available))
			allWgLines = append(allWgLines, row)
		}
	}
	wgVisibleH := wingetH - 2
	if wgVisibleH < 1 {
		wgVisibleH = 1
	}
	wgStart, wgMax := clampScroll(m.wingetScroll, len(allWgLines), wgVisibleH)
	wgEnd := wgStart + wgVisibleH
	if wgEnd > len(allWgLines) {
		wgEnd = len(allWgLines)
	}
	wgTitle := titleStyle.Render("◈ PACKAGE UPDATES (WINGET)")
	if wgMax > 0 {
		wgTitle += cardSp + mutedCard.Render(fmt.Sprintf("[↑↓ %d/%d]", wgStart+1, wgMax+1))
	}
	wgBody := wgTitle + "\n\n" + strings.Join(allWgLines[wgStart:wgEnd], "\n")
	wgCardStyle := cardBase.Width(rightW).Height(wingetH)
	if m.focusedCard == 2 {
		wgCardStyle = wgCardStyle.BorderForeground(orange)
	}
	wingetCard := wgCardStyle.Render(wgBody)

	// --- RIGHT COLUMN: 3. AI Agents ---
	var agLines []string
	agTitle := titleStyle.Render("◈ AI AGENTS")
	if m.langsmithActive {
		agTitle += cardSp + okCard.Render("[LangSmith]")
	}
	agLines = append(agLines, agTitle)
	for _, ag := range agents.PlannedAgents() {
		keyBadge := lipgloss.NewStyle().Foreground(gold).Background(lipgloss.Color("#21262d")).Bold(true).Padding(0, 1).Render(ag.Key)
		statusText := mutedCard.Render(ag.Status)
		switch ag.Key {
		case "1":
			if m.screenshotsBusy {
				statusText = warnCard.Render(sp + " Sorting")
			} else if m.screenshotsDone {
				statusText = okCard.Render(fmt.Sprintf("✓ %d imgs", m.screenshotsRes.TotalFound))
			} else {
				statusText = okCard.Render("Ready")
			}
		case "2":
			if m.downloadsBusy {
				statusText = warnCard.Render(sp + " Running")
			} else if m.downloadsDone {
				statusText = okCard.Render(fmt.Sprintf("✓ %d files", m.downloadsRes.TotalFound))
			} else {
				statusText = okCard.Render("Ready")
			}
		case "3":
			if m.bookmarksBusy {
				statusText = warnCard.Render(sp + " Auditing")
			} else if m.bookmarksDone {
				statusText = okCard.Render(fmt.Sprintf("✓ -%d dupes, %d titles", m.bookmarksRes.DuplicatesRemoved, m.bookmarksRes.TitlesCleaned))
			} else {
				statusText = okCard.Render("Ready")
			}
		case "4":
			if m.readLaterBusy {
				statusText = warnCard.Render(sp + " Fetching")
			} else if m.readLaterDone {
				statusText = okCard.Render(fmt.Sprintf("✓ %d items", len(m.readLaterRes.Items)))
			} else {
				statusText = okCard.Render("Ready")
			}
		}
		row := keyBadge + cardSp + textCard.Render(truncate(ag.Name, rightW-18)) + cardSp + statusText
		agLines = append(agLines, row)
	}


	rightColGap := lipgloss.NewStyle().Background(bgCanvas).Width(rightW + 1).Render("")
	rightCol := lipgloss.JoinVertical(lipgloss.Left, hygieneCard, rightColGap, calendarCard, rightColGap, wingetCard)
	if lh, rh := lipgloss.Height(leftCol), lipgloss.Height(rightCol); rh < lh {
		pad := lipgloss.NewStyle().Background(bgCanvas).Width(rightW + 1).Height(lh - rh).Render("")
		rightCol = lipgloss.JoinVertical(lipgloss.Left, rightCol, pad)
	}

	// Paint the vertical column gap across the full bento height so terminal transparency never bleeds through.
	colGap := lipgloss.NewStyle().Background(bgCanvas).Width(2).Height(actualRightTotalH).Render("")
	bento := lipgloss.JoinHorizontal(lipgloss.Top, leftCol, colGap, rightCol)

	// --- SLEEK OPENCODE-STYLE BOTTOM STATUS BAR ---
	hint := func(k, label string) string {
		return lipgloss.NewStyle().Foreground(gold).Background(bgCard).Bold(true).Render(k) +
			lipgloss.NewStyle().Foreground(muted).Background(bgCard).Render(" "+label)
	}
	dotSep := lipgloss.NewStyle().Foreground(borderCol).Background(bgCard).Render("  ·  ")

	statusMsg := m.agentStatus
	if m.voiceStatus != "" {
		statusMsg = m.voiceStatus
	}
	leftStatus := okCard.Render("●") + cardSp + textCard.Render("Ready")
	if statusMsg != "" {
		leftStatus = warnCard.Render("▸") + cardSp + textCard.Render(truncate(statusMsg, totalW/2-6))
	}
	if m.langsmithActive && statusMsg == "" {
		leftStatus += dotSep + mutedCard.Render("LangSmith")
	}

	rightHints := strings.Join([]string{
		hint("ctrl+k", "commands"),
		hint("tab", "focus"),
	}, dotSep)

	hotkeyItem := func(k, label string, col lipgloss.Color) string {
		return lipgloss.NewStyle().Foreground(col).Bold(true).Background(bgCard).Render("["+k+"]") +
			cardSp +
			textCard.Render(label)
	}
	hkDiv := lipgloss.NewStyle().Foreground(borderCol).Background(bgCard).Render(" │ ")
	hotkeysLine := mutedCard.Render("Hotkeys:") + cardSp + strings.Join([]string{
		hotkeyItem("1", "Screenshots", gold),
		hotkeyItem("2", "Downloads", gold),
		hotkeyItem("3", "Bookmarks", gold),
		hotkeyItem("4", "Winget", gold),
		hotkeyItem("5", "Read Later", gold),
		hotkeyItem("6", "SystemCare", gold),
		hotkeyItem("N", "News", blue),
		hotkeyItem("0/Q", "Exit", lipgloss.Color("#F85149")),
	}, cardSp) + hkDiv + rightHints

	dock := lipgloss.NewStyle().
		Background(bgCard).
		Padding(0, 2).
		Width(totalW).
		MaxHeight(1).
		Render(hotkeysLine)

	var content string
	if spacerRows > 0 {
		spacer := lipgloss.NewStyle().Background(bgCanvas).Width(totalW).Render("")
		content = lipgloss.JoinVertical(lipgloss.Left, header, spacer, bento, spacer, dock)
	} else {
		spacer := lipgloss.NewStyle().Background(bgCanvas).Width(totalW).Render("")
		content = lipgloss.JoinVertical(lipgloss.Left, header, bento, spacer, dock)
	}
	content = lipgloss.Place(m.width, m.height, lipgloss.Left, lipgloss.Top, content, lipgloss.WithWhitespaceBackground(bgCanvas))

	if m.showPalette {
		content = m.renderPaletteModal(m.width, m.height, bgCanvas, bgCard, borderCol, gold, orange, muted, textCol)
		return lipgloss.Place(
			m.width,
			m.height,
			lipgloss.Center,
			lipgloss.Center,
			content,
			lipgloss.WithWhitespaceBackground(bgCanvas),
		)
	}
	if m.showBookmarkModal {
		content = m.renderBookmarkModal(m.width, m.height, bgCanvas, bgCard, borderCol, gold, orange, green, muted, textCol)
	}
	if m.showSystemCareModal {
		content = m.renderSystemCareModal(m.width, m.height, bgCanvas, bgCard, borderCol, gold, orange, green, muted, textCol)
		return lipgloss.Place(
			m.width,
			m.height,
			lipgloss.Center,
			lipgloss.Center,
			content,
			lipgloss.WithWhitespaceBackground(bgCanvas),
		)
	}
	if m.showReadLaterModal {
		content = m.renderReadLaterModal(m.width, m.height, bgCanvas, bgCard, borderCol, gold, orange, blue, green, muted, textCol)
		return lipgloss.Place(
			m.width,
			m.height,
			lipgloss.Center,
			lipgloss.Center,
			content,
			lipgloss.WithWhitespaceBackground(bgCanvas),
		)
	}

	if m.showNewsModal {
		content = m.renderNewsModal(m.width, m.height, bgCanvas, bgCard, borderCol, gold, orange, blue, green, muted, textCol)
	}
	if m.showPkgModal {
		content = m.renderPkgModal(m.width, m.height, bgCanvas, bgCard, borderCol, gold, orange, blue, green, muted, textCol)
		return lipgloss.Place(
			m.width,
			m.height,
			lipgloss.Center,
			lipgloss.Center,
			content,
			lipgloss.WithWhitespaceBackground(bgCanvas),
		)
	}

	// Fill the entire terminal viewport with solid bgCanvas so no transparent gaps bleed through.
	return lipgloss.Place(
		viewW,
		viewH,
		lipgloss.Center,
		lipgloss.Top,
		content,
		lipgloss.WithWhitespaceBackground(bgCanvas),
	)
}

func getDiskUsageGB(root string) (freeGB, totalGB float64, usedPct int) {
	k32 := syscall.NewLazyDLL("kernel32.dll")
	proc := k32.NewProc("GetDiskFreeSpaceExW")
	ptr, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return 0, 0, 0
	}
	var freeBytes, totalBytes, totalFree uint64
	r1, _, _ := proc.Call(
		uintptr(unsafe.Pointer(ptr)),
		uintptr(unsafe.Pointer(&freeBytes)),
		uintptr(unsafe.Pointer(&totalBytes)),
		uintptr(unsafe.Pointer(&totalFree)),
	)
	if r1 == 0 || totalBytes == 0 {
		return 0, 0, 0
	}
	const gb = 1024 * 1024 * 1024
	freeGB = float64(freeBytes) / gb
	totalGB = float64(totalBytes) / gb
	usedPct = int(((totalBytes - freeBytes) * 100) / totalBytes)
	return freeGB, totalGB, usedPct
}

func (m Model) renderBookmarkModal(winW, winH int, bgCanvas, bgCard, borderCol, gold, orange, green, muted, textCol lipgloss.Color) string {
	boxW := min(64, max(44, winW-8))
	titleText := "Bookmarks Cleaning — Audit"
	if !m.bookmarksRes.DryRun {
		titleText = "Bookmarks Cleaning — Complete"
	}
	title := lipgloss.NewStyle().Foreground(gold).Bold(true).Background(bgCard).Render(titleText)

	var body []string
	body = append(body, title, "")
	if len(m.bookmarksRes.BrowsersModified) == 0 {
		body = append(body, lipgloss.NewStyle().Foreground(green).Background(bgCard).Render("✓ All detected Chromium bookmarks are already clean."))
		body = append(body, "")
		body = append(body, lipgloss.NewStyle().Foreground(muted).Background(bgCard).Render("[Enter / Esc] Close"))
	} else if !m.bookmarksRes.DryRun {
		body = append(body, lipgloss.NewStyle().Foreground(green).Background(bgCard).Render(
			fmt.Sprintf("✓ Cleaned %d duplicate URLs and %d messy titles.", m.bookmarksRes.DuplicatesRemoved, m.bookmarksRes.TitlesCleaned),
		))
		body = append(body, lipgloss.NewStyle().Foreground(textCol).Background(bgCard).Render(
			fmt.Sprintf("Browsers updated: %s (.bak backup saved)", strings.Join(m.bookmarksRes.BrowsersModified, ", ")),
		))
		body = append(body, "")
		body = append(body, lipgloss.NewStyle().Foreground(muted).Background(bgCard).Render("[Enter / Esc] Close"))
	} else {
		body = append(body, lipgloss.NewStyle().Foreground(textCol).Background(bgCard).Render(
			fmt.Sprintf("Browsers: %s", strings.Join(m.bookmarksRes.BrowsersModified, ", ")),
		))
		body = append(body, lipgloss.NewStyle().Foreground(orange).Background(bgCard).Render(
			fmt.Sprintf("• Duplicate URLs found: %d", m.bookmarksRes.DuplicatesRemoved),
		))
		body = append(body, lipgloss.NewStyle().Foreground(orange).Background(bgCard).Render(
			fmt.Sprintf("• Messy titles found:   %d", m.bookmarksRes.TitlesCleaned),
		))
		body = append(body, "")
		body = append(body, lipgloss.NewStyle().Foreground(textCol).Background(bgCard).Render("Clean up now? (.bak backup will be saved)"))
		body = append(body, lipgloss.NewStyle().Foreground(muted).Background(bgCard).Render("[Enter / y] Clean up now   [Esc / n] Cancel"))
	}

	box := lipgloss.NewStyle().
		Width(boxW).
		Padding(1, 2).
		Background(bgCard).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderCol).
		Render(strings.Join(body, "\n"))

	return lipgloss.Place(winW, winH, lipgloss.Center, lipgloss.Center, box, lipgloss.WithWhitespaceBackground(bgCanvas))
}

func (m Model) renderPaletteModal(winW, winH int, bgCanvas, bgCard, borderCol, gold, orange, muted, textCol lipgloss.Color) string {
	w := winW - 12
	if w > 72 {
		w = 72
	}
	if w < 52 {
		w = 52
	}
	innerW := w - 6

	titleSt := lipgloss.NewStyle().Bold(true).Foreground(gold).Background(bgCard)
	mutedSt := lipgloss.NewStyle().Foreground(muted).Background(bgCard)
	textSt := lipgloss.NewStyle().Foreground(textCol).Background(bgCard)
	selSt := lipgloss.NewStyle().Foreground(bgCanvas).Background(gold).Bold(true)
	cardSp := lipgloss.NewStyle().Background(bgCard).Render(" ")

	prompt := titleSt.Render("❯ ") + textSt.Render(m.paletteQuery) + lipgloss.NewStyle().Foreground(orange).Background(bgCard).Render("█")
	if m.paletteQuery == "" {
		prompt = titleSt.Render("❯ ") + mutedSt.Render("Type a command...")
	}

	filtered := m.filteredPalette()
	var rows []string
	rows = append(rows, titleSt.Render("COMMANDS"), prompt, mutedSt.Render(strings.Repeat("─", innerW)))
	if len(filtered) == 0 {
		rows = append(rows, mutedSt.Render("No matching commands."))
	} else {
		for i, c := range filtered {
			keyTag := fmt.Sprintf("[%s]", c.Key)
			line := fmt.Sprintf("%-4s %s  %s", keyTag, c.Title, truncate(c.Desc, innerW-len(c.Title)-8))
			if i == m.paletteSelected {
				rows = append(rows, selSt.Width(innerW).Render("▸ "+truncate(line, innerW-2)))
			} else {
				rows = append(rows, textSt.Width(innerW).Render("  "+truncate(line, innerW-2)))
			}
		}
	}
	rows = append(rows, "", mutedSt.Render("↑↓ navigate"+cardSp+"·"+cardSp+"enter run"+cardSp+"·"+cardSp+"esc close"))

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(orange).
		BorderBackground(bgCanvas).
		Background(bgCard).
		Padding(1, 2).
		Width(w - 2).
		Render(strings.Join(rows, "\n"))
}

func (m Model) renderReadLaterModal(winW, winH int, bgCanvas, bgCard, borderCol, gold, orange, blue, green, muted, textCol lipgloss.Color) string {
	modalOuterW := winW - 4
	if modalOuterW > 112 {
		modalOuterW = 112
	}
	if modalOuterW < 64 {
		modalOuterW = 64
	}
	innerW := modalOuterW - 6
	listOuterW := int(float64(innerW) * 0.44)
	if listOuterW < 26 {
		listOuterW = 26
	}
	detailOuterW := innerW - listOuterW - 1
	if detailOuterW < 30 {
		detailOuterW = 30
	}
	paneInnerH := winH - 12
	if paneInnerH > 20 {
		paneInnerH = 20
	}
	if paneInnerH < 7 {
		paneInnerH = 7
	}

	titleSt := lipgloss.NewStyle().Bold(true).Foreground(gold).Background(bgCard)
	mutedSt := lipgloss.NewStyle().Foreground(muted).Background(bgCard)
	textSt := lipgloss.NewStyle().Foreground(textCol).Background(bgCard)
	okSt := lipgloss.NewStyle().Foreground(green).Bold(true).Background(bgCard)
	warnSt := lipgloss.NewStyle().Foreground(orange).Bold(true).Background(bgCard)
	selSt := lipgloss.NewStyle().Foreground(bgCanvas).Background(gold).Bold(true)
	sp := spinnerFrames[m.spinIdx]

	// Left Pane: Read-Later List
	listContentW := listOuterW - 4
	var listLines []string
	listLines = append(listLines, titleSt.Render("◈ READ-LATER LIST"))
	if m.readLaterBusy {
		listLines = append(listLines, "", warnSt.Render(sp+" Fetching from Notion..."))
	} else if m.readLaterRes.Err != nil {
		listLines = append(listLines, "", warnSt.Render("Error: "+truncate(m.readLaterRes.Err.Error(), listContentW-7)))
	} else if m.readLaterRes.Notice != "" {
		listLines = append(listLines, "", mutedSt.Render(truncate(m.readLaterRes.Notice, listContentW)))
	} else if len(m.readLaterRes.Items) == 0 {
		listLines = append(listLines, "", okSt.Render("✓ No unread items found."))
	} else {
		listLines = append(listLines, "")
		for i, it := range m.readLaterRes.Items {
			if len(listLines) >= paneInnerH {
				break
			}
			prefix := "  "
			if i == 0 {
				prefix = "★ "
			}
			label := truncate(prefix+it.Title, listContentW-2)
			if i == m.readLaterSelected {
				listLines = append(listLines, selSt.Width(listContentW).Render("▸ "+label))
			} else {
				listLines = append(listLines, textSt.Width(listContentW).Render("  "+label))
			}
		}
	}
	leftPane := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderCol).
		BorderBackground(bgCard).
		Background(bgCard).
		Padding(0, 1).
		Width(listOuterW - 2).
		Height(paneInnerH).
		MaxHeight(paneInnerH + 2).
		Render(strings.Join(listLines, "\n"))

	// Right Pane: Brief Content & Links
	detailContentW := detailOuterW - 4
	var detLines []string
	detLines = append(detLines, titleSt.Render("◈ ARTICLE BRIEF & LINKS"))
	if len(m.readLaterRes.Items) > 0 && m.readLaterSelected < len(m.readLaterRes.Items) {
		it := m.readLaterRes.Items[m.readLaterSelected]
		wrappedTitle := lipgloss.NewStyle().Foreground(green).Background(bgCard).Bold(true).Width(detailContentW).Render(it.Title)
		detLines = append(detLines, "")
		detLines = append(detLines, strings.Split(wrappedTitle, "\n")...)

		if it.Priority != "" {
			detLines = append(detLines, mutedSt.Render("Tag / Priority: "+it.Priority))
		}
		if it.Summary != "" {
			wrappedSum := lipgloss.NewStyle().Foreground(textCol).Background(bgCard).Width(detailContentW).Render(it.Summary)
			detLines = append(detLines, "", titleSt.Render("Brief:"))
			detLines = append(detLines, strings.Split(wrappedSum, "\n")...)
		} else {
			detLines = append(detLines, "", mutedSt.Render("No summary text in Notion properties — press Enter to open."))
		}
		if it.SourceURL != "" {
			detLines = append(detLines, "", titleSt.Render("Article URL:"), mutedSt.Render(truncate(it.SourceURL, detailContentW)))
		}
		if it.URL != "" {
			detLines = append(detLines, "", titleSt.Render("Notion Page:"), mutedSt.Render(truncate(it.URL, detailContentW)))
		}
	}
	if len(detLines) > paneInnerH {
		detLines = detLines[:paneInnerH]
	}
	rightPane := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderCol).
		BorderBackground(bgCard).
		Background(bgCard).
		Padding(0, 1).
		Width(detailOuterW - 2).
		Height(paneInnerH).
		MaxHeight(paneInnerH + 2).
		Render(strings.Join(detLines, "\n"))

	paneGap := lipgloss.NewStyle().Background(bgCard).Width(1).Height(paneInnerH + 2).Render("")
	body := lipgloss.JoinHorizontal(lipgloss.Top, leftPane, paneGap, rightPane)

	keyCap := func(k, label string) string {
		return lipgloss.NewStyle().Foreground(bgCanvas).Background(gold).Bold(true).Padding(0, 1).Render(k) +
			lipgloss.NewStyle().Foreground(textCol).Background(bgCard).Padding(0, 1).Render(label)
	}
	sep := lipgloss.NewStyle().Background(bgCard).Render("  ")
	footer := lipgloss.NewStyle().Background(bgCard).Width(innerW).Render(strings.Join([]string{
		keyCap("↑↓", "Select"),
		keyCap("Enter/o", "Open in Browser"),
		keyCap("Esc", "Close"),
	}, sep))

	modalSpacer := lipgloss.NewStyle().Background(bgCard).Width(innerW).Render("")
	modalContent := lipgloss.JoinVertical(
		lipgloss.Left,
		titleSt.Width(innerW).Render("◈ NOTION READ-LATER DIGEST"),
		modalSpacer,
		body,
		modalSpacer,
		footer,
	)

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(orange).
		BorderBackground(bgCanvas).
		Background(bgCard).
		Padding(1, 2).
		Width(modalOuterW - 2).
		Render(modalContent)
}

func (m Model) renderPkgModal(winW, winH int, bgCanvas, bgCard, borderCol, gold, orange, blue, green, muted, textCol lipgloss.Color) string {
	// Fit strictly inside the actual terminal window (winW x winH) so nothing ever clips.
	modalOuterW := winW - 4
	if modalOuterW > 112 {
		modalOuterW = 112
	}
	if modalOuterW < 64 {
		modalOuterW = 64
	}
	// Outer modal has 2 border cols + 4 padding cols = 6 cols.
	innerW := modalOuterW - 6

	listOuterW := int(float64(innerW) * 0.42)
	if listOuterW < 26 {
		listOuterW = 26
	}
	detailOuterW := innerW - listOuterW - 1
	if detailOuterW < 30 {
		detailOuterW = 30
	}

	// Outer modal overhead: border(2) + padding(2) + title(2) + footer(2) = 8 rows.
	paneInnerH := winH - 12
	if paneInnerH > 20 {
		paneInnerH = 20
	}
	if paneInnerH < 7 {
		paneInnerH = 7
	}

	titleSt := lipgloss.NewStyle().Bold(true).Foreground(gold).Background(bgCard)
	mutedSt := lipgloss.NewStyle().Foreground(muted).Background(bgCard)
	textSt := lipgloss.NewStyle().Foreground(textCol).Background(bgCard)
	okSt := lipgloss.NewStyle().Foreground(green).Bold(true).Background(bgCard)
	warnSt := lipgloss.NewStyle().Foreground(orange).Bold(true).Background(bgCard)
	selSt := lipgloss.NewStyle().Foreground(bgCanvas).Background(gold).Bold(true)
	sp := spinnerFrames[m.spinIdx]

	// Left Pane: Package List
	listContentW := listOuterW - 4 // border(2) + padding(2)
	var listLines []string
	listLines = append(listLines, titleSt.Render("◈ AVAILABLE UPGRADES"))
	if len(m.wingetRes.Updates) == 0 {
		listLines = append(listLines, "", okSt.Render("✓ No upgrades available."))
	} else {
		listLines = append(listLines, "")
		for i, u := range m.wingetRes.Updates {
			if len(listLines) >= paneInnerH {
				break
			}
			label := truncate(fmt.Sprintf("%s (%s→%s)", u.Name, u.Version, u.Available), listContentW-2)
			if i == m.pkgSelected {
				listLines = append(listLines, selSt.Width(listContentW).Render("▸ "+label))
			} else {
				listLines = append(listLines, textSt.Width(listContentW).Render("  "+label))
			}
		}
	}
	leftPane := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderCol).
		BorderBackground(bgCard).
		Background(bgCard).
		Padding(0, 1).
		Width(listOuterW - 2).
		Height(paneInnerH).
		MaxHeight(paneInnerH + 2).
		Render(strings.Join(listLines, "\n"))

	// Right Pane: Changelog & Details (strictly clamped to paneInnerH lines)
	detailContentW := detailOuterW - 4 // border(2) + padding(2)
	var detLines []string
	detLines = append(detLines, titleSt.Render("◈ PACKAGE DETAILS & CHANGELOG"))
	if len(m.wingetRes.Updates) > 0 && m.pkgSelected < len(m.wingetRes.Updates) {
		pkg := m.wingetRes.Updates[m.pkgSelected]
		detLines = append(detLines,
			okSt.Render(truncate(pkg.Name, detailContentW)),
			mutedSt.Render(truncate(fmt.Sprintf("ID: %s  •  %s → %s", pkg.ID, pkg.Version, pkg.Available), detailContentW)),
		)
		if m.pkgDetailLoading[pkg.ID] {
			detLines = append(detLines, "", warnSt.Render(sp+" Fetching changelog from winget..."))
		} else if d, ok := m.pkgDetails[pkg.ID]; ok {
			if d.Publisher != "" {
				detLines = append(detLines, mutedSt.Render("Publisher: "+truncate(d.Publisher, detailContentW-11)))
			}
			if d.Description != "" {
				wrappedDesc := lipgloss.NewStyle().Foreground(textCol).Background(bgCard).Width(detailContentW).Render(d.Description)
				detLines = append(detLines, "")
				detLines = append(detLines, strings.Split(wrappedDesc, "\n")...)
			}
			if d.ReleaseNotes != "" {
				wrappedNotes := lipgloss.NewStyle().Foreground(textCol).Background(bgCard).Width(detailContentW).Render(d.ReleaseNotes)
				detLines = append(detLines, "", titleSt.Render("Release Notes:"))
				detLines = append(detLines, strings.Split(wrappedNotes, "\n")...)
			} else if d.ReleaseNotesURL != "" {
				detLines = append(detLines, "", mutedSt.Render("Changelog: "+truncate(d.ReleaseNotesURL, detailContentW-11)))
			} else {
				detLines = append(detLines, "", mutedSt.Render("No release notes published for this version."))
			}
		}
	}
	if len(detLines) > paneInnerH {
		detLines = detLines[:paneInnerH]
	}
	rightPane := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderCol).
		BorderBackground(bgCard).
		Background(bgCard).
		Padding(0, 1).
		Width(detailOuterW - 2).
		Height(paneInnerH).
		MaxHeight(paneInnerH + 2).
		Render(strings.Join(detLines, "\n"))

	paneGap := lipgloss.NewStyle().Background(bgCard).Width(1).Height(paneInnerH + 2).Render("")
	body := lipgloss.JoinHorizontal(lipgloss.Top, leftPane, paneGap, rightPane)

	// Live Progress Bar (shown while upgrading or right after completion)
	cardSp := lipgloss.NewStyle().Background(bgCard).Render(" ")
	var progressLine string
	if m.pkgUpgrading && m.pkgUpgradeTotal > 0 {
		barW := 24
		// Animated progress: completed items + animated slice for active item
		filled := (m.pkgUpgradeDone * barW) / m.pkgUpgradeTotal
		if filled < barW {
			pulse := (m.spinIdx % 4) + 1
			if filled+pulse <= barW {
				filled += pulse
			}
		}
		bar := lipgloss.NewStyle().Foreground(green).Background(bgCard).Render(strings.Repeat("█", filled)) +
			lipgloss.NewStyle().Foreground(borderCol).Background(bgCard).Render(strings.Repeat("░", barW-filled))
		pct := (m.pkgUpgradeDone * 100) / m.pkgUpgradeTotal
		progressLine = warnSt.Render(sp+" ") + bar + cardSp +
			textSt.Render(fmt.Sprintf("%d%% (%d/%d)", pct, m.pkgUpgradeDone, m.pkgUpgradeTotal)) +
			cardSp + mutedSt.Render("• "+truncate(m.pkgUpgradeStatus, innerW-barW-20))
	} else if m.wingetLoading && m.pkgUpgradedAny {
		progressLine = warnSt.Render(sp + " Re-syncing winget package list...")
	} else if m.pkgUpgradeStatus != "" {
		progressLine = okSt.Render("▸ " + truncate(m.pkgUpgradeStatus, innerW-4))
	}

	// Modal Footer / Actions
	keyCap := func(k, label string) string {
		return lipgloss.NewStyle().Foreground(bgCanvas).Background(gold).Bold(true).Padding(0, 1).Render(k) +
			lipgloss.NewStyle().Foreground(textCol).Background(bgCard).Padding(0, 1).Render(label)
	}
	sep := lipgloss.NewStyle().Background(bgCard).Render("  ")
	footer := strings.Join([]string{
		keyCap("↑↓", "Select"),
		keyCap("Enter", "Upgrade"),
		keyCap("a", "Upgrade All"),
		keyCap("Esc", "Close"),
	}, sep)

	modalSpacer := lipgloss.NewStyle().Background(bgCard).Width(innerW).Render("")
	modalParts := []string{
		titleSt.Width(innerW).Render("◈ WINGET PACKAGE INSPECTOR & UPGRADER"),
		modalSpacer,
		body,
	}
	if progressLine != "" {
		modalParts = append(modalParts, lipgloss.NewStyle().Background(bgCard).Width(innerW).Render(progressLine))
	} else {
		modalParts = append(modalParts, modalSpacer)
	}
	modalParts = append(modalParts, lipgloss.NewStyle().Background(bgCard).Width(innerW).Render(footer))
	modalContent := lipgloss.JoinVertical(lipgloss.Left, modalParts...)

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(orange).
		BorderBackground(bgCanvas).
		Background(bgCard).
		Padding(1, 2).
		Width(modalOuterW - 2).
		Render(modalContent)
}

func clampScroll(offset, total, visible int) (int, int) {
	maxScroll := total - visible
	if maxScroll < 0 {
		maxScroll = 0
	}
	if offset < 0 {
		return 0, maxScroll
	}
	if offset > maxScroll {
		return maxScroll, maxScroll
	}
	return offset, maxScroll
}

func truncate(s string, max int) string {
	if max <= 3 {
		return s
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-3]) + "..."
}

func (m Model) renderSystemCareModal(w, h int, bgCanvas, bgCard, borderCol, gold, orange, green, muted, textCol lipgloss.Color) string {
	modalW := min(68, max(44, w-12))
	titleStyle := lipgloss.NewStyle().Foreground(gold).Background(bgCard).Bold(true)
	mutedStyle := lipgloss.NewStyle().Foreground(muted).Background(bgCard)
	textStyle := lipgloss.NewStyle().Foreground(textCol).Background(bgCard)
	warnStyle := lipgloss.NewStyle().Foreground(orange).Background(bgCard)
	okStyle := lipgloss.NewStyle().Foreground(green).Background(bgCard)
	sp := lipgloss.NewStyle().Background(bgCard).Render(" ")

	var lines []string
	lines = append(lines, titleStyle.Render("3-in-1 SystemCare Deep Clean"))
	lines = append(lines, mutedStyle.Render("Dev caches (npm, pip, uv), memory dumps & browser caches"))
	lines = append(lines, mutedStyle.Render(strings.Repeat("─", modalW-6)))

	if m.systemCareBusy {
		lines = append(lines, warnStyle.Render("⏳ Running SystemCare Deep Clean..."))
		lines = append(lines, mutedStyle.Render("Scanning and cleaning target directories..."))
	} else {
		mode := okStyle.Render("Live Clean")
		if m.systemCareRes.DryRun {
			mode = warnStyle.Render("Dry-Run")
		}
		lines = append(lines, mutedStyle.Render("Mode:     ")+sp+mode)
		lines = append(lines, mutedStyle.Render("Duration: ")+sp+textStyle.Render(m.systemCareRes.Duration.Round(time.Millisecond).String()))
		lines = append(lines, mutedStyle.Render("Cleaned:  ")+sp+okStyle.Render(fmt.Sprintf("%d files (%s)", m.systemCareRes.FilesCleaned, boot.FormatBytes(m.systemCareRes.BytesFreed))))

		if len(m.systemCareRes.Categories) > 0 {
			lines = append(lines, "")
			lines = append(lines, mutedStyle.Render("Breakdown by category:"))
			var keys []string
			for k := range m.systemCareRes.Categories {
				keys = append(keys, k)
			}
			for i := 0; i < len(keys); i++ {
				for j := i + 1; j < len(keys); j++ {
					if keys[j] < keys[i] {
						keys[i], keys[j] = keys[j], keys[i]
					}
				}
			}
			for _, k := range keys {
				b := m.systemCareRes.Categories[k]
				lines = append(lines, mutedStyle.Render("  • ")+textStyle.Render(fmt.Sprintf("%-18s %s", k, boot.FormatBytes(b))))
			}
		} else {
			lines = append(lines, "")
			lines = append(lines, mutedStyle.Render("No cleanable files found in SystemCare targets."))
		}
	}

	lines = append(lines, mutedStyle.Render(strings.Repeat("─", modalW-6)))
	lines = append(lines, mutedStyle.Render("[R] Re-run   [Esc/Enter] Close"))

	box := lipgloss.NewStyle().
		Width(modalW).
		Background(bgCard).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderCol).
		BorderBackground(bgCanvas).
		Padding(1, 2).
		Render(strings.Join(lines, "\n"))
	return box
}

func (m Model) renderNewsModal(winW, winH int, bgCanvas, bgCard, borderCol, gold, orange, blue, green, muted, textCol lipgloss.Color) string {
	boxW := winW - 12
	if boxW > 96 {
		boxW = 96
	}
	if boxW < 52 {
		boxW = 52
	}
	innerW := boxW - 6

	titleSt := lipgloss.NewStyle().Bold(true).Foreground(gold).Background(bgCard)
	mutedSt := lipgloss.NewStyle().Foreground(muted).Background(bgCard)
	textSt := lipgloss.NewStyle().Foreground(textCol).Background(bgCard)
	linkSt := lipgloss.NewStyle().Foreground(blue).Underline(true).Background(bgCard)
	selSt := lipgloss.NewStyle().Bold(true).Foreground(bgCanvas).Background(gold)
	tagSt := lipgloss.NewStyle().Bold(true).Foreground(bgCanvas).Background(green).Padding(0, 1)

	lines := []string{
		titleSt.Render("◆ TODAY'S NEWS BRIEFING"),
		mutedSt.Render(strings.Repeat("─", innerW)),
	}

	for i, item := range m.newsRes.Items {
		if i >= 8 {
			break
		}
		prefix := "  "
		rowSt := textSt
		if i == m.newsSelected {
			prefix = "▸ "
			rowSt = selSt
		}
		label := fmt.Sprintf("%s[%s] %s", prefix, strings.ToUpper(item.Topic), truncate(item.Title, innerW-len(item.Topic)-6))
		lines = append(lines, rowSt.Width(innerW).Render(label))
	}

	if len(m.newsRes.Items) > 0 && m.newsSelected < len(m.newsRes.Items) {
		sel := m.newsRes.Items[m.newsSelected]
		lines = append(lines, mutedSt.Render(strings.Repeat("─", innerW)))
		lines = append(lines, tagSt.Render(strings.ToUpper(sel.Topic)))
		lines = append(lines, titleSt.Width(innerW).Render(sel.Title))
		if sel.Link != "" {
			lines = append(lines, linkSt.Width(innerW).Render(sel.Link))
		}
	}

	lines = append(lines, "")
	lines = append(lines, mutedSt.Render("Enter / o: Open in browser  •  ↑/↓: Navigate  •  Esc: Close"))

	modal := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(gold).
		BorderBackground(bgCanvas).
		Background(bgCard).
		Padding(1, 2).
		Width(boxW).
		Render(strings.Join(lines, "\n"))

	return lipgloss.Place(winW, winH, lipgloss.Center, lipgloss.Center, modal,
		lipgloss.WithWhitespaceBackground(bgCanvas))
}
