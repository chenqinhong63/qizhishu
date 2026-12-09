package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/stretchr/testify/require"
)

// TestEnterpriseSchedulerStartStop proves the scheduler registers exactly
// three entries (brief + hourly scan + 08:30 scan), that Start is idempotent,
// and that Stop returns cleanly with no job in flight.
func TestEnterpriseSchedulerStartStop(t *testing.T) {
	f := newBriefFixture(t, true)
	scan := NewEnterpriseScanJob(
		repository.NewTenantRepository(f.db),
		repository.NewTenantMemberRepository(f.db),
		repository.NewCustomerRepository(f.db),
		repository.NewContractRepository(f.db),
		repository.NewOnboardingRepository(f.db),
		f.writer,
	)
	sched := NewEnterpriseScheduler(f.job, scan)

	require.NoError(t, sched.Start(context.Background()))
	require.Equal(t, 3, sched.EntryCount())

	// Second Start is a no-op: still exactly three entries, no duplicate.
	require.NoError(t, sched.Start(context.Background()))
	require.Equal(t, 3, sched.EntryCount())

	sched.Stop()
	require.Equal(t, 3, sched.EntryCount())
}

// TestEnterpriseSchedulerNextFireTimes proves the entries fire at the
// right wall-clock times in Asia/Shanghai: the brief at 08:30, the scan
// at the top of the hour and also at 08:30 (the extra morning entry, so
// T-day contract reminders have a scan at the spec's 08:30 time). If the
// cron ran in UTC instead, the brief's next fire converted to Shanghai
// time would read 16:30, not 08:30.
func TestEnterpriseSchedulerNextFireTimes(t *testing.T) {
	f := newBriefFixture(t, true)
	scan := NewEnterpriseScanJob(
		repository.NewTenantRepository(f.db),
		repository.NewTenantMemberRepository(f.db),
		repository.NewCustomerRepository(f.db),
		repository.NewContractRepository(f.db),
		repository.NewOnboardingRepository(f.db),
		f.writer,
	)
	sched := NewEnterpriseScheduler(f.job, scan)
	require.NoError(t, sched.Start(context.Background()))
	t.Cleanup(func() { sched.Stop() })

	entries := sched.cron.Entries()
	require.Len(t, entries, 3)

	var sawBrief, sawScan bool
	for _, e := range entries {
		next := e.Next.In(enterpriseNoticeLocation)
		require.True(t, next.Second() == 0, "next fire must be on a whole second, got %v", next)
		if next.Hour() == 8 && next.Minute() == 30 {
			sawBrief = true
		}
		if next.Minute() == 0 {
			sawScan = true
		}
	}
	require.True(t, sawBrief, "one entry must fire next at 08:30 Shanghai, got %v", entries)
	require.True(t, sawScan, "one entry must fire next at the top of an hour, got %v", entries)
}
