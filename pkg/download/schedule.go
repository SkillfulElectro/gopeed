package download

import (
	"errors"
	"sync"
	"time"

	"github.com/GopeedLab/gopeed/pkg/base"
	"github.com/GopeedLab/gopeed/pkg/util"
)

const (
	// ScheduleTriggerStart is passed when a start boundary alarm fires.
	ScheduleTriggerStart = "start"
	// ScheduleTriggerStop is passed when a stop boundary alarm fires.
	ScheduleTriggerStop = "stop"
	// ScheduleTriggerReconcile is passed on clock/timezone changes or manual sync.
	ScheduleTriggerReconcile = "reconcile"

	maxScheduleTimerStep     = time.Minute
	scheduleTriggerTolerance = 15 * time.Second
)

type downloadScheduler struct {
	d         *Downloader
	mu        sync.Mutex
	now       func() time.Time
	wake      chan struct{}
	wg        sync.WaitGroup
	started   bool
	stopped   bool
	lastAt    time.Time
	lastAct   base.ScheduleAction
}

func newDownloadScheduler(d *Downloader, now func() time.Time) *downloadScheduler {
	if now == nil {
		now = time.Now
	}
	return &downloadScheduler{
		d:    d,
		now:  now,
		wake: make(chan struct{}, 1),
	}
}

func (s *downloadScheduler) currentTime() time.Time {
	s.mu.Lock()
	fn := s.now
	s.mu.Unlock()
	if fn == nil {
		return time.Now()
	}
	return fn()
}

func (s *downloadScheduler) setNow(fn func() time.Time) {
	s.mu.Lock()
	if fn == nil {
		s.now = time.Now
	} else {
		s.now = fn
	}
	s.mu.Unlock()
	s.reconfigure()
}

func (s *downloadScheduler) start() {
	s.mu.Lock()
	if s.started || s.stopped || s.d.closed.Load() {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.wg.Add(1)
	s.mu.Unlock()
	go s.loop()
}

func (s *downloadScheduler) reconfigure() {
	s.mu.Lock()
	stopped := s.stopped
	if !stopped {
		// Reset duplicate guard so an edited schedule with the same timestamp can take effect.
		s.lastAt = time.Time{}
		s.lastAct = base.ScheduleActionNone
	}
	s.mu.Unlock()
	if stopped {
		return
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *downloadScheduler) close() {
	s.mu.Lock()
	s.stopped = true
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
	s.wg.Wait()
}

func (s *downloadScheduler) loop() {
	defer s.wg.Done()
	timer := time.NewTimer(maxScheduleTimerStep)
	defer timer.Stop()

	for {
		if s.d.closed.Load() || s.d.backgroundCtx.Err() != nil {
			return
		}
		cfg := s.d.scheduleConfigSnapshot()
		now := s.currentTime()
		nextAt, nextAction, ok := cfg.NextTransition(now)

		var waitDuration time.Duration
		if !ok {
			waitDuration = time.Hour
		} else {
			delay := nextAt.Sub(now)
			if delay <= 0 {
				delay = time.Millisecond
			}
			waitDuration = min(delay, maxScheduleTimerStep)
		}

		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(waitDuration)

		select {
		case <-s.d.backgroundCtx.Done():
			return
		case <-s.wake:
			continue
		case <-timer.C:
			if !ok {
				continue
			}
			checkNow := s.currentTime()
			if checkNow.Before(nextAt) {
				continue
			}
			if s.markTransitionFired(nextAt, nextAction) {
				s.executeAction(nextAction)
			}
		}
	}
}

func (s *downloadScheduler) markTransitionFired(at time.Time, action base.ScheduleAction) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return false
	}
	if s.lastAt.Equal(at) && s.lastAct == action {
		return false
	}
	s.lastAt = at
	s.lastAct = action
	return true
}

func (s *downloadScheduler) executeAction(action base.ScheduleAction) {
	switch action {
	case base.ScheduleActionStart:
		if err := s.d.startScheduledTasks(); err != nil {
			s.d.Logger.Warn().Err(err).Msg("scheduled download start failed")
		}
	case base.ScheduleActionStop:
		if err := s.d.pauseRunningTasks(); err != nil {
			s.d.Logger.Warn().Err(err).Msg("scheduled download stop failed")
		}
	}
}

func (d *Downloader) scheduleConfigSnapshot() *base.ScheduleConfig {
	d.configLock.RLock()
	defer d.configLock.RUnlock()
	if d.cfg == nil || d.cfg.DownloaderStoreConfig == nil || d.cfg.Schedule == nil {
		return nil
	}
	return util.DeepClone(d.cfg.Schedule)
}

func (d *Downloader) shouldDeferScheduledTasks() bool {
	cfg := d.scheduleConfigSnapshot()
	if cfg == nil || !cfg.Enable || cfg.Validate() != nil {
		return false
	}
	now := time.Now()
	if d.scheduler != nil {
		now = d.scheduler.currentTime()
	}
	return !cfg.IsWithinWindow(now)
}

// SyncSchedule evaluates the active schedule window and applies the appropriate
// start or pause transition. Native Android alarm receivers and clock-change
// handlers invoke this so Doze wakeups apply even when Go timers were throttled.
func (d *Downloader) SyncSchedule(trigger string) error {
	if d.closed.Load() {
		return errors.New("downloader is closed")
	}
	cfg := d.scheduleConfigSnapshot()
	if cfg == nil || !cfg.Enable || cfg.Validate() != nil {
		return nil
	}
	now := time.Now()
	if d.scheduler != nil {
		now = d.scheduler.currentTime()
		d.scheduler.reconfigure()
	}
	inWindow := cfg.IsWithinWindow(now)
	switch trigger {
	case ScheduleTriggerStart:
		// Tolerate slightly early alarm delivery right before the start boundary.
		if inWindow || cfg.IsWithinWindow(now.Add(scheduleTriggerTolerance)) {
			return d.startScheduledTasks()
		}
		return d.pauseRunningTasks()
	case ScheduleTriggerStop:
		// Tolerate slightly early alarm delivery right before the stop boundary.
		if !inWindow || !cfg.IsWithinWindow(now.Add(scheduleTriggerTolerance)) {
			return d.pauseRunningTasks()
		}
		return d.startScheduledTasks()
	default:
		if inWindow {
			return d.startScheduledTasks()
		}
		return d.pauseRunningTasks()
	}
}

func (d *Downloader) startScheduledTasks() error {
	continuedTasks := make([]*Task, 0)
	func() {
		d.lock.Lock()
		defer d.lock.Unlock()
		remainCount := d.remainRunningCount()
		inWait := make(map[string]struct{}, len(d.waitTasks))
		for _, wt := range d.waitTasks {
			inWait[wt.ID] = struct{}{}
		}
		for _, task := range d.tasks {
			status := d.taskStatus(task)
			if status != base.DownloadStatusPause && status != base.DownloadStatusWait && status != base.DownloadStatusReady {
				continue
			}
			if len(continuedTasks) < remainCount {
				continuedTasks = append(continuedTasks, task)
				if _, queued := inWait[task.ID]; queued {
					filtered := d.waitTasks[:0]
					for _, wt := range d.waitTasks {
						if wt.ID != task.ID {
							filtered = append(filtered, wt)
						}
					}
					d.waitTasks = filtered
					delete(inWait, task.ID)
				}
			} else if _, queued := inWait[task.ID]; !queued {
				d.queueTaskForContinue(task)
				inWait[task.ID] = struct{}{}
			}
		}
	}()
	var errs []error
	for _, task := range continuedTasks {
		if err := d.doStart(task); err != nil {
			d.Logger.Warn().Err(err).Str("taskId", task.ID).Msg("scheduled download start failed for task")
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (d *Downloader) pauseRunningTasks() error {
	var tasks []*Task
	func() {
		d.lock.Lock()
		defer d.lock.Unlock()
		d.waitTasks = d.waitTasks[:0]
		tasks = append([]*Task(nil), d.tasks...)
	}()
	var errs []error
	for _, task := range tasks {
		if err := d.doPause(task); err != nil {
			d.Logger.Warn().Err(err).Str("taskId", task.ID).Msg("scheduled download pause failed for task")
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
