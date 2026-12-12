package base

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultScheduleStartTime = "23:00"
	DefaultScheduleStopTime  = "06:00"
)

// ScheduleAction describes a download scheduler boundary transition.
type ScheduleAction string

const (
	ScheduleActionNone  ScheduleAction = ""
	ScheduleActionStart ScheduleAction = "start"
	ScheduleActionStop  ScheduleAction = "stop"
)

// ScheduleConfig configures automatic download start/stop time windows.
type ScheduleConfig struct {
	Enable    bool   `json:"enable"`
	StartTime string `json:"startTime"` // "HH:MM" 24-hour local time
	StopTime  string `json:"stopTime"`  // "HH:MM" 24-hour local time
	Days      []int  `json:"days"`      // 0=Sunday..6=Saturday; empty means every day
}

// DefaultScheduleConfig returns a disabled schedule with an overnight default window.
func DefaultScheduleConfig() *ScheduleConfig {
	return &ScheduleConfig{
		Enable:    false,
		StartTime: DefaultScheduleStartTime,
		StopTime:  DefaultScheduleStopTime,
		Days:      []int{0, 1, 2, 3, 4, 5, 6},
	}
}

// ParseScheduleClock parses a 24-hour "HH:MM" time string.
func ParseScheduleClock(value string) (hour int, minute int, err error) {
	trimmed := strings.TrimSpace(value)
	parts := strings.Split(trimmed, ":")
	if len(parts) != 2 || len(parts[0]) == 0 || len(parts[1]) != 2 {
		return 0, 0, fmt.Errorf("invalid schedule time %q: expected HH:MM", value)
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil || h < 0 || h > 23 {
		return 0, 0, fmt.Errorf("invalid schedule hour in %q", value)
	}
	m, err := strconv.Atoi(parts[1])
	if err != nil || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("invalid schedule minute in %q", value)
	}
	return h, m, nil
}

// Normalize fills empty fields with defaults, canonicalizes clock strings, and deduplicates Days.
func (cfg *ScheduleConfig) Normalize() {
	if cfg == nil {
		return
	}
	if strings.TrimSpace(cfg.StartTime) == "" {
		cfg.StartTime = DefaultScheduleStartTime
	} else if h, m, err := ParseScheduleClock(cfg.StartTime); err == nil {
		cfg.StartTime = fmt.Sprintf("%02d:%02d", h, m)
	}
	if strings.TrimSpace(cfg.StopTime) == "" {
		cfg.StopTime = DefaultScheduleStopTime
	} else if h, m, err := ParseScheduleClock(cfg.StopTime); err == nil {
		cfg.StopTime = fmt.Sprintf("%02d:%02d", h, m)
	}
	if len(cfg.Days) > 0 {
		seen := make(map[int]struct{}, len(cfg.Days))
		valid := make([]int, 0, len(cfg.Days))
		for _, day := range cfg.Days {
			if day < 0 || day > 6 {
				// Keep invalid entries so Validate() can reject them cleanly.
				valid = append(valid, day)
				continue
			}
			if _, ok := seen[day]; ok {
				continue
			}
			seen[day] = struct{}{}
			valid = append(valid, day)
		}
		sort.Ints(valid)
		cfg.Days = valid
	}
}

// Validate checks that schedule times and weekdays are valid.
func (cfg *ScheduleConfig) Validate() error {
	if cfg == nil {
		return nil
	}
	for _, day := range cfg.Days {
		if day < 0 || day > 6 {
			return fmt.Errorf("invalid schedule weekday %d: expected 0..6", day)
		}
	}
	if !cfg.Enable {
		if strings.TrimSpace(cfg.StartTime) != "" {
			if _, _, err := ParseScheduleClock(cfg.StartTime); err != nil {
				return err
			}
		}
		if strings.TrimSpace(cfg.StopTime) != "" {
			if _, _, err := ParseScheduleClock(cfg.StopTime); err != nil {
				return err
			}
		}
		return nil
	}
	sh, sm, err := ParseScheduleClock(cfg.StartTime)
	if err != nil {
		return err
	}
	eh, em, err := ParseScheduleClock(cfg.StopTime)
	if err != nil {
		return err
	}
	if sh == eh && sm == em {
		return errors.New("schedule start time and stop time cannot be equal")
	}
	return nil
}

// AllowsWeekday reports whether a scheduled window is permitted to start on the given weekday.
// An empty Days slice means every day is enabled.
func (cfg *ScheduleConfig) AllowsWeekday(weekday time.Weekday) bool {
	if cfg == nil || len(cfg.Days) == 0 {
		return true
	}
	target := int(weekday)
	for _, day := range cfg.Days {
		if day == target {
			return true
		}
	}
	return false
}

// IsOvernight reports whether the configured window crosses midnight (StopTime < StartTime).
func (cfg *ScheduleConfig) IsOvernight() bool {
	if cfg == nil {
		return false
	}
	sh, sm, err := ParseScheduleClock(cfg.StartTime)
	if err != nil {
		return false
	}
	eh, em, err := ParseScheduleClock(cfg.StopTime)
	if err != nil {
		return false
	}
	return (eh*60 + em) < (sh*60 + sm)
}

func (cfg *ScheduleConfig) windowForAnchor(anchor time.Time, sh, sm, eh, em int) (start, end time.Time) {
	loc := anchor.Location()
	y, m, d := anchor.Date()
	start = time.Date(y, m, d, sh, sm, 0, 0, loc)
	if (eh*60 + em) > (sh*60 + sm) {
		end = time.Date(y, m, d, eh, em, 0, 0, loc)
	} else {
		nextDay := anchor.AddDate(0, 0, 1)
		ny, nm, nd := nextDay.Date()
		end = time.Date(ny, nm, nd, eh, em, 0, 0, loc)
	}
	return start, end
}

// IsWithinWindow reports whether now falls inside any enabled half-open [StartTime, StopTime) window.
// For overnight windows (StartTime > StopTime), a window that began on the previous allowed weekday
// remains active until StopTime on the following day.
func (cfg *ScheduleConfig) IsWithinWindow(now time.Time) bool {
	if cfg == nil || !cfg.Enable || cfg.Validate() != nil {
		return false
	}
	sh, sm, err := ParseScheduleClock(cfg.StartTime)
	if err != nil {
		return false
	}
	eh, em, err := ParseScheduleClock(cfg.StopTime)
	if err != nil {
		return false
	}
	loc := now.Location()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	for offset := -1; offset <= 0; offset++ {
		anchor := today.AddDate(0, 0, offset)
		if !cfg.AllowsWeekday(anchor.Weekday()) {
			continue
		}
		winStart, winEnd := cfg.windowForAnchor(anchor, sh, sm, eh, em)
		if !now.Before(winStart) && now.Before(winEnd) {
			return true
		}
	}
	return false
}

// NextTransition returns the earliest transition strictly after now and its action (start or stop).
func (cfg *ScheduleConfig) NextTransition(now time.Time) (at time.Time, action ScheduleAction, ok bool) {
	if cfg == nil || !cfg.Enable || cfg.Validate() != nil {
		return time.Time{}, ScheduleActionNone, false
	}
	sh, sm, err := ParseScheduleClock(cfg.StartTime)
	if err != nil {
		return time.Time{}, ScheduleActionNone, false
	}
	eh, em, err := ParseScheduleClock(cfg.StopTime)
	if err != nil {
		return time.Time{}, ScheduleActionNone, false
	}
	loc := now.Location()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	var earliest time.Time
	earliestAction := ScheduleActionNone
	consider := func(candidate time.Time, candidateAction ScheduleAction) {
		if !candidate.After(now) {
			return
		}
		if earliest.IsZero() || candidate.Before(earliest) {
			earliest = candidate
			earliestAction = candidateAction
		}
	}
	for offset := -1; offset <= 8; offset++ {
		anchor := today.AddDate(0, 0, offset)
		if !cfg.AllowsWeekday(anchor.Weekday()) {
			continue
		}
		winStart, winEnd := cfg.windowForAnchor(anchor, sh, sm, eh, em)
		consider(winStart, ScheduleActionStart)
		consider(winEnd, ScheduleActionStop)
	}
	if earliest.IsZero() {
		return time.Time{}, ScheduleActionNone, false
	}
	return earliest, earliestAction, true
}
