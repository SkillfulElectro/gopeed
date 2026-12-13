package download

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/GopeedLab/gopeed/internal/fetcher"
	"github.com/GopeedLab/gopeed/pkg/base"
)

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out: %s", msg)
}

func TestDownloader_ScheduleDefersTasksOutsideWindowAndAllowsManualOverride(t *testing.T) {
	manager := &generationTestManager{holdOpen: true}
	downloader := NewDownloader(&DownloaderConfig{
		FetchManagers: []fetcher.FetcherManager{manager},
		Storage:       NewBoltStorage(t.TempDir()),
	})
	if err := downloader.Setup(); err != nil {
		t.Fatal(err)
	}
	defer downloader.Clear()

	// Set clock to 12:00 (outside 23:00 -> 06:00 window).
	clock := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	downloader.scheduler.setNow(func() time.Time { return clock })

	cfg, err := downloader.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Schedule = &base.ScheduleConfig{
		Enable:    true,
		StartTime: "23:00",
		StopTime:  "06:00",
		Days:      []int{0, 1, 2, 3, 4, 5, 6},
	}
	if err := downloader.PutConfig(cfg); err != nil {
		t.Fatal(err)
	}

	taskID, err := downloader.CreateDirect(&base.Request{URL: "generation://outside-window"}, &base.Options{
		Path: t.TempDir(),
		Name: "deferred.bin",
	})
	if err != nil {
		t.Fatal(err)
	}

	task := downloader.GetTask(taskID)
	if task == nil || downloader.taskStatus(task) != base.DownloadStatusPause {
		t.Fatalf("expected newly created task outside window to be paused, got %+v", task)
	}
	if manager.starts.Load() != 0 {
		t.Fatalf("expected 0 fetcher starts outside window, got %d", manager.starts.Load())
	}

	// Manual override via Continue should start the task immediately even outside the window.
	if err := downloader.Continue(&TaskFilter{IDs: []string{taskID}}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		return manager.starts.Load() == 1 && downloader.taskStatus(task) == base.DownloadStatusRunning
	}, "manual override did not start paused task")
}

func TestDownloader_ScheduleSyncStartStopRespectsMaxRunningAndManualPause(t *testing.T) {
	manager := &generationTestManager{holdOpen: true}
	downloader := NewDownloader(&DownloaderConfig{
		FetchManagers: []fetcher.FetcherManager{manager},
		Storage:       NewBoltStorage(t.TempDir()),
	})
	if err := downloader.Setup(); err != nil {
		t.Fatal(err)
	}
	defer downloader.Clear()

	var mu sync.Mutex
	clock := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	downloader.scheduler.setNow(func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clock
	})

	cfg, err := downloader.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxRunning = 1
	cfg.Schedule = &base.ScheduleConfig{
		Enable:    true,
		StartTime: "23:00",
		StopTime:  "06:00",
		Days:      []int{0, 1, 2, 3, 4, 5, 6},
	}
	if err := downloader.PutConfig(cfg); err != nil {
		t.Fatal(err)
	}

	dlDir := t.TempDir()
	id1, err := downloader.CreateDirect(&base.Request{URL: "generation://task-1"}, &base.Options{Path: dlDir, Name: "t1.bin"})
	if err != nil {
		t.Fatal(err)
	}
	id2, err := downloader.CreateDirect(&base.Request{URL: "generation://task-2"}, &base.Options{Path: dlDir, Name: "t2.bin"})
	if err != nil {
		t.Fatal(err)
	}

	// Move clock into active window (23:00) and trigger start sync.
	mu.Lock()
	clock = time.Date(2026, 5, 4, 23, 0, 0, 0, time.UTC)
	mu.Unlock()
	if err := downloader.SyncSchedule(ScheduleTriggerStart); err != nil {
		t.Fatal(err)
	}

	t1 := downloader.GetTask(id1)
	t2 := downloader.GetTask(id2)
	waitUntil(t, 2*time.Second, func() bool {
		return downloader.taskStatus(t1) == base.DownloadStatusRunning && downloader.taskStatus(t2) == base.DownloadStatusWait
	}, "expected task1 running and task2 waiting per MaxRunning=1")

	// Manual pause inside active window must stay paused (not aggressively restarted).
	if err := downloader.Pause(&TaskFilter{IDs: []string{id1}}); err != nil {
		t.Fatal(err)
	}
	// Pause task1 promotes wait task2, now pause task2 as well and ensure scheduler loop leaves both paused.
	waitUntil(t, 2*time.Second, func() bool {
		return downloader.taskStatus(t2) == base.DownloadStatusRunning
	}, "expected task2 to promote after task1 paused")
	if err := downloader.Pause(&TaskFilter{IDs: []string{id2}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if downloader.taskStatus(t1) != base.DownloadStatusPause || downloader.taskStatus(t2) != base.DownloadStatusPause {
		t.Fatalf("expected manually paused tasks inside window to stay paused, got t1=%s t2=%s",
			downloader.taskStatus(t1), downloader.taskStatus(t2))
	}

	// Start task1 again and then hit Stop Time (06:00 next day).
	if err := downloader.Continue(&TaskFilter{IDs: []string{id1}}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		return downloader.taskStatus(t1) == base.DownloadStatusRunning
	}, "task1 did not resume")

	mu.Lock()
	clock = time.Date(2026, 5, 5, 6, 0, 0, 0, time.UTC)
	mu.Unlock()
	if err := downloader.SyncSchedule(ScheduleTriggerStop); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		return downloader.taskStatus(t1) == base.DownloadStatusPause
	}, "expected stop sync to pause running task")
}

func TestDownloader_PutConfigValidatesScheduleAndContinueOnStartupRespectsWindow(t *testing.T) {
	manager := &generationTestManager{holdOpen: true}
	downloader := NewDownloader(&DownloaderConfig{
		FetchManagers: []fetcher.FetcherManager{manager},
		Storage:       NewBoltStorage(t.TempDir()),
	})
	if err := downloader.Setup(); err != nil {
		t.Fatal(err)
	}
	defer downloader.Clear()

	clock := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	downloader.scheduler.setNow(func() time.Time { return clock })

	cfg, err := downloader.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.AutoStartTasks = true
	cfg.Schedule = &base.ScheduleConfig{
		Enable:    true,
		StartTime: "08:00",
		StopTime:  "08:00",
	}
	if err := downloader.PutConfig(cfg); err == nil {
		t.Fatal("expected PutConfig to reject schedule with equal StartTime and StopTime")
	}

	cfg.Schedule.StartTime = "23:00"
	cfg.Schedule.StopTime = "06:00"
	if err := downloader.PutConfig(cfg); err != nil {
		t.Fatal(err)
	}

	taskID, err := downloader.CreateDirect(&base.Request{URL: "generation://startup"}, &base.Options{
		Path: t.TempDir(),
		Name: "startup.bin",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := downloader.ContinueOnStartup(); err != nil {
		t.Fatal(err)
	}
	if got := downloader.taskStatus(downloader.GetTask(taskID)); got != base.DownloadStatusPause {
		t.Fatalf("expected ContinueOnStartup outside schedule window to leave task paused, got %s", got)
	}
}

func TestDownloader_ScheduleTransitionFiresOnBoundaryAndIgnoresErroredTasks(t *testing.T) {
	manager := &generationTestManager{holdOpen: true}
	downloader := NewDownloader(&DownloaderConfig{
		FetchManagers: []fetcher.FetcherManager{manager},
		Storage:       NewBoltStorage(t.TempDir()),
	})
	if err := downloader.Setup(); err != nil {
		t.Fatal(err)
	}
	defer downloader.Clear()

	// Start with a frozen clock safely outside the window while creating tasks on BoltDB.
	frozen := time.Date(2026, 5, 4, 22, 59, 0, 0, time.UTC)
	downloader.scheduler.setNow(func() time.Time { return frozen })

	cfg, err := downloader.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Schedule = &base.ScheduleConfig{
		Enable:    true,
		StartTime: "23:00",
		StopTime:  "06:00",
		Days:      []int{0, 1, 2, 3, 4, 5, 6},
	}
	if err := downloader.PutConfig(cfg); err != nil {
		t.Fatal(err)
	}

	dlDir := t.TempDir()
	pausedID, err := downloader.CreateDirect(&base.Request{URL: "generation://paused"}, &base.Options{Path: dlDir, Name: "p.bin"})
	if err != nil {
		t.Fatal(err)
	}
	erroredID, err := downloader.CreateDirect(&base.Request{URL: "generation://err"}, &base.Options{Path: dlDir, Name: "e.bin"})
	if err != nil {
		t.Fatal(err)
	}
	erroredTask := downloader.GetTask(erroredID)
	erroredTask.statusLock.Lock()
	erroredTask.fail(errors.New("simulated failure"))
	erroredTask.statusLock.Unlock()

	pausedTask := downloader.GetTask(pausedID)
	if got := downloader.taskStatus(pausedTask); got != base.DownloadStatusPause {
		t.Fatalf("expected task to start paused before boundary, got %s", got)
	}

	// Now advance the clock to 50ms before the 23:00:00 transition.
	nearBoundary := time.Date(2026, 5, 4, 22, 59, 59, 950_000_000, time.UTC)
	realStart := time.Now()
	downloader.scheduler.setNow(func() time.Time {
		return nearBoundary.Add(time.Since(realStart))
	})

	waitUntil(t, 2*time.Second, func() bool {
		return downloader.taskStatus(pausedTask) == base.DownloadStatusRunning
	}, "expected background scheduler to start paused task at 23:00 boundary")

	if got := downloader.taskStatus(erroredTask); got != base.DownloadStatusError {
		t.Fatalf("expected errored task to remain error, got %s", got)
	}
}

func TestDownloader_ScheduleSyncHandlesSlightlyEarlyAlarm(t *testing.T) {
	manager := &generationTestManager{holdOpen: true}
	downloader := NewDownloader(&DownloaderConfig{
		FetchManagers: []fetcher.FetcherManager{manager},
		Storage:       NewBoltStorage(t.TempDir()),
	})
	if err := downloader.Setup(); err != nil {
		t.Fatal(err)
	}
	defer downloader.Clear()

	var mu sync.Mutex
	clock := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	downloader.scheduler.setNow(func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clock
	})

	cfg, err := downloader.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Schedule = &base.ScheduleConfig{
		Enable:    true,
		StartTime: "23:00",
		StopTime:  "06:00",
		Days:      []int{0, 1, 2, 3, 4, 5, 6},
	}
	if err := downloader.PutConfig(cfg); err != nil {
		t.Fatal(err)
	}

	taskID, err := downloader.CreateDirect(&base.Request{URL: "generation://early-alarm"}, &base.Options{
		Path: t.TempDir(),
		Name: "early.bin",
	})
	if err != nil {
		t.Fatal(err)
	}
	task := downloader.GetTask(taskID)

	// Start alarm delivered 500ms early (22:59:59.500) must still start the task.
	mu.Lock()
	clock = time.Date(2026, 5, 4, 22, 59, 59, 500_000_000, time.UTC)
	mu.Unlock()
	if err := downloader.SyncSchedule(ScheduleTriggerStart); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		return downloader.taskStatus(task) == base.DownloadStatusRunning
	}, "expected slightly early start alarm to start task")

	// Stop alarm delivered 500ms early (05:59:59.500) must still pause the task.
	mu.Lock()
	clock = time.Date(2026, 5, 5, 5, 59, 59, 500_000_000, time.UTC)
	mu.Unlock()
	if err := downloader.SyncSchedule(ScheduleTriggerStop); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		return downloader.taskStatus(task) == base.DownloadStatusPause
	}, "expected slightly early stop alarm to pause task")
}
