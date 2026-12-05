package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"deskpilot/internal/boot"
)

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
