package service

import (
	"context"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/runtime"
	"github.com/robfig/cron/v3"
)

// The cron expressions live with the jobs (single source of truth):
// EnterpriseBriefCronExpr is "30 8 * * *" and EnterpriseScanCronExprSeconds
// is "0 0 * * * *" — both 5-field forms, here prefixed with a seconds field
// because this scheduler uses the 6-field parser (same as the data source
// scheduler and the housekeeping sweep). Both run in Asia/Shanghai; the
// jobs themselves also interpret "today" in that zone, so a UTC-midnight
// boundary never shifts a reminder by a day.
const enterpriseBriefCronExprSeconds = "0 " + EnterpriseBriefCronExpr

// enterpriseScanMorningCronExprSeconds is an extra 08:30 scan entry: the
// spec requires T-30/T-7/T-1 contract reminders to arrive at 08:30, but
// the hourly scan's first run after quiet hours (22:00–08:00) is 08:00.
// Registering the scan at 08:30 as well guarantees a scan fires at that
// time; the hourly entry is untouched.
const enterpriseScanMorningCronExprSeconds = "0 30 8 * * *"

// enterpriseJobRunTimeout bounds one brief/scan run so a stuck database
// call cannot hold the cron goroutine past the next tick. The jobs are
// idempotent (the notice writer dedups), so a timed-out run is simply
// retried at the next scheduled tick.
const enterpriseJobRunTimeout = 10 * time.Minute

// EnterpriseScheduler drives the two enterprise reminder jobs on a
// wall-clock cron in Asia/Shanghai. It is the only scheduler for them:
// Automation records are not used here because automation_runner runs an
// agent session (and would call a model) while both jobs are pure
// database scans. Multi-instance safety comes from the notice writer's
// 24h dedup, not from a lock.
type EnterpriseScheduler struct {
	cron  *cron.Cron
	brief *EnterpriseBriefJob
	scan  *EnterpriseScanJob

	mu      sync.Mutex
	started bool
}

// NewEnterpriseScheduler builds the scheduler. Nothing fires until Start
// is called.
func NewEnterpriseScheduler(brief *EnterpriseBriefJob, scan *EnterpriseScanJob) *EnterpriseScheduler {
	return &EnterpriseScheduler{
		cron: cron.New(cron.WithSeconds(), cron.WithLocation(enterpriseNoticeLocation), cron.WithChain(
			cron.Recover(cron.DefaultLogger),
			cron.SkipIfStillRunning(cron.DefaultLogger),
		)),
		brief: brief,
		scan:  scan,
	}
}

// Start registers the brief, hourly scan, and 08:30 scan entries and
// begins the background runner. Idempotent — repeated calls are a no-op
// so wiring code can call Start without coordinating ordering.
func (s *EnterpriseScheduler) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return nil
	}
	if _, err := s.cron.AddFunc(enterpriseBriefCronExprSeconds, func() {
		s.runJob(context.Background(), "brief", func(ctx context.Context) error {
			_, err := s.brief.Run(ctx)
			return err
		})
	}); err != nil {
		return err
	}
	if _, err := s.cron.AddFunc(EnterpriseScanCronExprSeconds, func() {
		s.runJob(context.Background(), "scan", func(ctx context.Context) error {
			_, err := s.scan.Run(ctx)
			return err
		})
	}); err != nil {
		return err
	}
	if _, err := s.cron.AddFunc(enterpriseScanMorningCronExprSeconds, func() {
		s.runJob(context.Background(), "scan", func(ctx context.Context) error {
			_, err := s.scan.Run(ctx)
			return err
		})
	}); err != nil {
		return err
	}
	s.cron.Start()
	s.started = true
	logger.Infof(ctx, "[EnterpriseScheduler] started (brief %s, scan %s, morning scan %s)",
		enterpriseBriefCronExprSeconds, EnterpriseScanCronExprSeconds, enterpriseScanMorningCronExprSeconds)
	return nil
}

// Stop gracefully stops the cron runner and waits for running jobs to finish.
func (s *EnterpriseScheduler) Stop() {
	s.StopWithin(0)
}

// StopWithin is Stop with a bound. timeout <= 0 waits until in-flight jobs
// finish. A positive timeout lets shutdown continue so one long scan cannot
// hold every later cleanup hook.
func (s *EnterpriseScheduler) StopWithin(timeout time.Duration) {
	if s == nil || s.cron == nil {
		return
	}
	if runtime.WaitFor(s.cron.Stop().Done(), timeout) {
		return
	}
	logger.Warnf(context.Background(),
		"[EnterpriseScheduler] in-flight job still running after %s; continuing shutdown", timeout)
}

// EntryCount returns the number of registered cron entries (for testing/monitoring).
func (s *EnterpriseScheduler) EntryCount() int {
	if s == nil || s.cron == nil {
		return 0
	}
	return len(s.cron.Entries())
}

// runJob runs one job with a timeout and logs the outcome. A failure is
// logged, not fatal: the next scheduled tick retries (the jobs are
// idempotent), and the Recover chain above guards against panics.
func (s *EnterpriseScheduler) runJob(ctx context.Context, name string, run func(context.Context) error) {
	ctx, cancel := context.WithTimeout(ctx, enterpriseJobRunTimeout)
	defer cancel()
	if err := run(ctx); err != nil {
		logger.Warnf(ctx, "[EnterpriseScheduler] %s job failed: %v", name, err)
		return
	}
	logger.Debugf(ctx, "[EnterpriseScheduler] %s job finished", name)
}
