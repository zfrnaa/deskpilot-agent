package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"deskpilot/internal/agents"
	"deskpilot/internal/boot"
)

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

		freeGB, totalGB, usedPct := boot.GetDiskUsageGB("C:\\")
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

