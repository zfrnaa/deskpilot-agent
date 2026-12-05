package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"deskpilot/internal/boot"
)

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

