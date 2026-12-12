package base

import (
	"encoding/json"
	"testing"
	"time"
)

func TestScheduleConfig_DaytimeWindowAndBoundaries(t *testing.T) {
	cfg := &ScheduleConfig{
		Enable:    true,
		StartTime: "09:00",
		StopTime:  "17:00",
		Days:      []int{0, 1, 2, 3, 4, 5, 6},
	}

	loc := time.FixedZone("UTC+2", 2*3600)
	cases := []struct {
		name string
		at   time.Time
		want bool
	}{
		{"before start by 1s", time.Date(2026, 5, 4, 8, 59, 59, 0, loc), false},
		{"exact start", time.Date(2026, 5, 4, 9, 0, 0, 0, loc), true},
		{"midday inside", time.Date(2026, 5, 4, 13, 30, 0, 0, loc), true},
		{"before stop by 1s", time.Date(2026, 5, 4, 16, 59, 59, 0, loc), true},
		{"exact stop", time.Date(2026, 5, 4, 17, 0, 0, 0, loc), false},
		{"late night outside", time.Date(2026, 5, 4, 23, 0, 0, 0, loc), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := cfg.IsWithinWindow(tc.at); got != tc.want {
				t.Fatalf("IsWithinWindow(%v) = %v, want %v", tc.at, got, tc.want)
			}
		})
	}
}

func TestScheduleConfig_OvernightWindowAndDayFiltering(t *testing.T) {
	// Only Friday (5) enabled, overnight window 23:00 -> 06:00.
	cfg := &ScheduleConfig{
		Enable:    true,
		StartTime: "23:00",
		StopTime:  "06:00",
		Days:      []int{int(time.Friday)},
	}

	loc := time.UTC
	// 2026-05-08 is a Friday.
	cases := []struct {
		name string
		at   time.Time
		want bool
	}{
		{"thursday night outside", time.Date(2026, 5, 7, 23, 30, 0, 0, loc), false},
		{"friday before start", time.Date(2026, 5, 8, 22, 59, 59, 0, loc), false},
		{"friday exact start", time.Date(2026, 5, 8, 23, 0, 0, 0, loc), true},
		{"friday 23:59 inside", time.Date(2026, 5, 8, 23, 59, 59, 0, loc), true},
		{"saturday 00:00 spillover inside", time.Date(2026, 5, 9, 0, 0, 0, 0, loc), true},
		{"saturday 03:15 spillover inside", time.Date(2026, 5, 9, 3, 15, 0, 0, loc), true},
		{"saturday 05:59:59 spillover inside", time.Date(2026, 5, 9, 5, 59, 59, 0, loc), true},
		{"saturday exact stop", time.Date(2026, 5, 9, 6, 0, 0, 0, loc), false},
		{"saturday night not selected", time.Date(2026, 5, 9, 23, 30, 0, 0, loc), false},
		{"sunday morning not selected", time.Date(2026, 5, 10, 2, 0, 0, 0, loc), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := cfg.IsWithinWindow(tc.at); got != tc.want {
				t.Fatalf("IsWithinWindow(%v) = %v, want %v", tc.at, got, tc.want)
			}
		})
	}
}

func TestScheduleConfig_NextTransition(t *testing.T) {
	cfg := &ScheduleConfig{
		Enable:    true,
		StartTime: "23:00",
		StopTime:  "06:00",
		Days:      []int{int(time.Monday), int(time.Friday)},
	}
	loc := time.UTC

	// Monday 2026-05-04 22:00 -> next transition is Mon 23:00 start.
	at, action, ok := cfg.NextTransition(time.Date(2026, 5, 4, 22, 0, 0, 0, loc))
	if !ok || action != ScheduleActionStart || !at.Equal(time.Date(2026, 5, 4, 23, 0, 0, 0, loc)) {
		t.Fatalf("got (%v, %v, %v), want (2026-05-04 23:00, start, true)", at, action, ok)
	}

	// Monday 2026-05-04 23:00:00 -> next transition is Tue 06:00 stop.
	at, action, ok = cfg.NextTransition(time.Date(2026, 5, 4, 23, 0, 0, 0, loc))
	if !ok || action != ScheduleActionStop || !at.Equal(time.Date(2026, 5, 5, 6, 0, 0, 0, loc)) {
		t.Fatalf("got (%v, %v, %v), want (2026-05-05 06:00, stop, true)", at, action, ok)
	}

	// Tuesday 2026-05-05 06:00:00 -> next transition is Friday 2026-05-08 23:00 start.
	at, action, ok = cfg.NextTransition(time.Date(2026, 5, 5, 6, 0, 0, 0, loc))
	if !ok || action != ScheduleActionStart || !at.Equal(time.Date(2026, 5, 8, 23, 0, 0, 0, loc)) {
		t.Fatalf("got (%v, %v, %v), want (2026-05-08 23:00, start, true)", at, action, ok)
	}

	// Disabled schedule returns ok=false.
	disabled := &ScheduleConfig{Enable: false, StartTime: "23:00", StopTime: "06:00"}
	if _, _, ok := disabled.NextTransition(time.Now()); ok {
		t.Fatal("expected disabled schedule NextTransition to return ok=false")
	}
}

func TestScheduleConfig_ValidationAndNormalization(t *testing.T) {
	invalidEqual := &ScheduleConfig{Enable: true, StartTime: "09:00", StopTime: "09:00"}
	if err := invalidEqual.Validate(); err == nil {
		t.Fatal("expected error when StartTime == StopTime")
	}

	invalidFormat := &ScheduleConfig{Enable: true, StartTime: "25:00", StopTime: "06:00"}
	if err := invalidFormat.Validate(); err == nil {
		t.Fatal("expected error for invalid hour")
	}

	invalidDay := &ScheduleConfig{Enable: true, StartTime: "09:00", StopTime: "17:00", Days: []int{7}}
	if err := invalidDay.Validate(); err == nil {
		t.Fatal("expected error for weekday out of range")
	}

	dupDays := &ScheduleConfig{Enable: true, StartTime: "9:05", StopTime: "17:30", Days: []int{5, 1, 5, 0}}
	dupDays.Normalize()
	if dupDays.StartTime != "09:05" || dupDays.StopTime != "17:30" {
		t.Fatalf("unexpected normalized times: %s -> %s", dupDays.StartTime, dupDays.StopTime)
	}
	if len(dupDays.Days) != 3 || dupDays.Days[0] != 0 || dupDays.Days[1] != 1 || dupDays.Days[2] != 5 {
		t.Fatalf("unexpected normalized days: %v", dupDays.Days)
	}
	if err := dupDays.Validate(); err != nil {
		t.Fatalf("expected valid normalized schedule, got %v", err)
	}

	// Empty Days defaults to every day.
	everyDay := &ScheduleConfig{Enable: true, StartTime: "09:00", StopTime: "17:00"}
	for d := time.Sunday; d <= time.Saturday; d++ {
		if !everyDay.AllowsWeekday(d) {
			t.Fatalf("expected weekday %v to be allowed when Days is empty", d)
		}
	}
}

func TestDownloaderStoreConfig_ScheduleJSONCompatibility(t *testing.T) {
	// Legacy JSON without "schedule" field should deserialize cleanly and default to disabled.
	legacyJSON := `{"downloadDir":"/tmp/dl","maxRunning":3}`
	var cfg DownloaderStoreConfig
	if err := json.Unmarshal([]byte(legacyJSON), &cfg); err != nil {
		t.Fatalf("unmarshal legacy config failed: %v", err)
	}
	cfg.Init()
	if cfg.Schedule == nil {
		t.Fatal("expected Schedule to be initialized to default")
	}
	if cfg.Schedule.Enable {
		t.Fatal("expected default Schedule.Enable to be false")
	}
	if cfg.Schedule.StartTime != DefaultScheduleStartTime || cfg.Schedule.StopTime != DefaultScheduleStopTime {
		t.Fatalf("unexpected default schedule window: %+v", cfg.Schedule)
	}

	// Round-trip serialization with schedule enabled.
	cfg.Schedule = &ScheduleConfig{
		Enable:    true,
		StartTime: "22:30",
		StopTime:  "07:15",
		Days:      []int{1, 2, 3, 4, 5},
	}
	data, err := json.Marshal(&cfg)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var roundTrip DownloaderStoreConfig
	if err := json.Unmarshal(data, &roundTrip); err != nil {
		t.Fatalf("unmarshal round-trip failed: %v", err)
	}
	if roundTrip.Schedule == nil || !roundTrip.Schedule.Enable ||
		roundTrip.Schedule.StartTime != "22:30" || roundTrip.Schedule.StopTime != "07:15" ||
		len(roundTrip.Schedule.Days) != 5 {
		t.Fatalf("unexpected round-trip schedule: %+v", roundTrip.Schedule)
	}
}
