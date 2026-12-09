package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"path/filepath"
)

// briefFixture is a sqlite-backed world for the daily-brief job: two
// tenants, members in every role, and one row per reminder rule.
type briefFixture struct {
	db      *gorm.DB
	job     *EnterpriseBriefJob
	writer  *EnterpriseNoticeWriter
	now     time.Time
	ctx     context.Context
	tenantA uint64 // 7: boss + sales s1/s2 + hr + viewer + employee
	tenantB uint64 // 8: boss8 only, proves cross-tenant isolation
}

func newBriefFixture(t *testing.T, withNotificationsTable bool) *briefFixture {
	t.Helper()
	db, err := gorm.Open(
		sqlite.Open(filepath.Join(t.TempDir(), "brief.db")+"?_busy_timeout=5000&_journal_mode=WAL"),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)},
	)
	require.NoError(t, err)
	raw, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = raw.Close() })
	models := []any{&types.Tenant{}, &types.TenantMember{}, &types.Customer{},
		&types.Contract{}, &types.OnboardingTask{}}
	if withNotificationsTable {
		models = append(models, &types.Notification{})
	}
	require.NoError(t, db.AutoMigrate(models...))

	now := time.Date(2026, 10, 19, 0, 30, 0, 0, time.UTC) // 08:30 CST
	f := &briefFixture{
		db:      db,
		now:     now,
		ctx:     context.Background(),
		tenantA: 7,
		tenantB: 8,
	}
	require.NoError(t, db.Create(&types.Tenant{ID: 7, Name: "租户七"}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 8, Name: "租户八"}).Error)
	mustMember := func(userID string, tenantID uint64, role types.TenantRole) {
		t.Helper()
		require.NoError(t, db.Create(&types.TenantMember{
			UserID: userID, TenantID: tenantID, Role: role,
			Status: types.TenantMemberStatusActive, JoinedAt: now,
		}).Error)
	}
	mustMember("boss", 7, types.TenantRoleOwner)
	mustMember("s1", 7, types.TenantRoleContributor)
	mustMember("s2", 7, types.TenantRoleContributor)
	mustMember("hr", 7, types.TenantRoleContributor)
	mustMember("v", 7, types.TenantRoleViewer)
	mustMember("e", 7, types.TenantRoleEmployee)
	mustMember("boss8", 8, types.TenantRoleOwner)

	at := func(y, m, d, h int) *time.Time {
		v := time.Date(y, time.Month(m), d, h, 0, 0, 0, time.UTC)
		return &v
	}
	date := func(y, m, d int) types.DateOnly {
		return types.NewDateOnly(time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC))
	}
	// Customers, tenant 7.
	customers := []*types.Customer{
		{ID: "c1", TenantID: 7, Name: "客户甲", OwnerID: "s1", Stage: types.CustomerStageFollowingUp, LastFollowedAt: at(2026, 10, 15, 0)},
		{ID: "c6", TenantID: 7, Name: "客户己", OwnerID: "s1", Stage: types.CustomerStageFollowingUp, LastFollowedAt: at(2026, 10, 14, 0)},
		{ID: "c2", TenantID: 7, Name: "客户乙", OwnerID: "s1", Stage: types.CustomerStageFollowingUp, LastFollowedAt: at(2026, 10, 18, 12), NextFollowAt: at(2026, 10, 19, 10)},
		{ID: "c4", TenantID: 7, Name: "客户丁", OwnerID: "s1", Stage: types.CustomerStageFollowingUp, LastFollowedAt: at(2026, 10, 18, 0)},
		{ID: "c5", TenantID: 7, Name: "客户戊", OwnerID: "s1", Stage: types.CustomerStageWon, LastFollowedAt: at(2026, 10, 1, 0)},
		{ID: "c3", TenantID: 7, Name: "客户丙", OwnerID: "s2", Stage: types.CustomerStageFollowingUp, LastFollowedAt: at(2026, 10, 15, 0)},
		{ID: "c8", TenantID: 8, Name: "客户外", OwnerID: "boss8", Stage: types.CustomerStageFollowingUp, LastFollowedAt: at(2026, 10, 10, 0)},
	}
	for _, c := range customers {
		c.CreatedAt = time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)
		require.NoError(t, db.Create(c).Error)
	}
	// Contracts, tenant 7.
	contracts := []*types.Contract{
		{ID: "k1", TenantID: 7, Name: "服务协议甲", Counterparty: "甲公司", OwnerID: "s1", Status: types.ContractStatusActive, EndDate: date(2026, 10, 20)},
		{ID: "k2", TenantID: 7, Name: "服务协议乙", Counterparty: "乙公司", OwnerID: "s1", Status: types.ContractStatusActive, EndDate: date(2026, 11, 18)},
		{ID: "k3", TenantID: 7, Name: "服务协议丙", Counterparty: "丙公司", OwnerID: "s2", Status: types.ContractStatusActive, EndDate: date(2026, 10, 26)},
		{ID: "k4", TenantID: 7, Name: "服务协议丁", Counterparty: "丁公司", OwnerID: "s1", Status: types.ContractStatusActive, EndDate: date(2026, 12, 19)},
		{ID: "k5", TenantID: 7, Name: "服务协议戊", Counterparty: "戊公司", OwnerID: "s1", Status: types.ContractStatusTerminated, EndDate: date(2026, 10, 20)},
	}
	for _, k := range contracts {
		require.NoError(t, db.Create(k).Error)
	}
	// Onboarding tasks, tenant 7, all owned by hr.
	notDone := false
	done := true
	tasks := []*types.OnboardingTask{
		{ID: "o1", TenantID: 7, EmployeeName: "张三", JoinDate: date(2026, 10, 21), Item: "提交身份证复印件", OwnerID: "hr", Done: notDone, DueDate: date(2026, 10, 18)},
		{ID: "o2", TenantID: 7, EmployeeName: "张三", JoinDate: date(2026, 10, 21), Item: "签署劳动合同", OwnerID: "hr", Done: notDone, DueDate: date(2026, 10, 21)},
		{ID: "o3", TenantID: 7, EmployeeName: "李四", JoinDate: date(2026, 10, 21), Item: "登记银行卡信息", OwnerID: "hr", Done: done, DueDate: date(2026, 10, 21)},
		{ID: "o4", TenantID: 7, EmployeeName: "王五", JoinDate: date(2026, 11, 1), Item: "提交身份证复印件", OwnerID: "hr", Done: notDone, DueDate: date(2026, 10, 29)},
	}
	for _, o := range tasks {
		require.NoError(t, db.Create(o).Error)
	}

	f.writer = NewEnterpriseNoticeWriter(db)
	f.writer.now = func() time.Time { return f.now }
	f.job = NewEnterpriseBriefJob(
		repository.NewTenantRepository(db),
		repository.NewTenantMemberRepository(db),
		repository.NewCustomerRepository(db),
		repository.NewContractRepository(db),
		repository.NewOnboardingRepository(db),
		f.writer,
	)
	f.job.now = func() time.Time { return f.now }
	return f
}

func briefNotices(t *testing.T, f *briefFixture, userID string) []types.Notification {
	t.Helper()
	var rows []types.Notification
	require.NoError(t, f.db.Where("user_id = ?", userID).Order("created_at ASC").Find(&rows).Error)
	return rows
}

func briefNoticeCount(t *testing.T, f *briefFixture) int64 {
	t.Helper()
	var count int64
	require.NoError(t, f.db.Model(&types.Notification{}).Count(&count).Error)
	return count
}

// TestEnterpriseBriefJobWritesPerUserBriefs is the main scenario: one run
// writes one daily-brief notice per user who has anything to do, scoped
// by role (boss sees the whole tenant, sales only their own, HR only
// onboarding), and nobody sees another tenant's rows.
func TestEnterpriseBriefJobWritesPerUserBriefs(t *testing.T) {
	f := newBriefFixture(t, true)

	res, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	require.False(t, res.SkippedQuietHours)
	require.Equal(t, 2, res.TenantsScanned)
	require.EqualValues(t, 5, res.NoticesWritten, "boss, s1, s2, hr, boss8")
	require.EqualValues(t, 0, res.UsersFailed)
	require.EqualValues(t, 5, briefNoticeCount(t, f))

	// Boss (tenant 7): 2 follow-up + 2 contract + 1 onboarding = 5, capped.
	// Follow-up top-2 by overdue days: 客户己 (5d) and 客户丙 (4d; ties
	// with 客户甲 on days, name order breaks the tie), so 客户甲 and the
	// due-today 客户乙 are cut by the per-category cap.
	boss := briefNotices(t, f, "boss")
	require.Len(t, boss, 1)
	require.Equal(t, EnterpriseNoticeDailyBrief, boss[0].Kind)
	require.Contains(t, boss[0].Title, "5 条")
	for _, want := range []string{"客户己", "客户丙", "服务协议甲", "服务协议丙", "提交身份证复印件"} {
		require.Contains(t, boss[0].Body, want)
	}
	for _, notWant := range []string{"服务协议乙", "签署劳动合同", "客户甲", "客户乙", "客户外"} {
		require.NotContains(t, boss[0].Body, notWant)
	}

	// Sales s1: only their own customers/contracts, no onboarding.
	s1 := briefNotices(t, f, "s1")
	require.Len(t, s1, 1)
	require.Contains(t, s1[0].Title, "4 条")
	for _, want := range []string{"客户己", "客户甲", "服务协议甲", "服务协议乙"} {
		require.Contains(t, s1[0].Body, want)
	}
	for _, notWant := range []string{"客户丙", "客户乙", "服务协议丙", "身份证复印件", "劳动合同"} {
		require.NotContains(t, s1[0].Body, notWant)
	}

	// Sales s2: only their own one customer + one contract.
	s2 := briefNotices(t, f, "s2")
	require.Len(t, s2, 1)
	require.Contains(t, s2[0].Title, "2 条")
	require.Contains(t, s2[0].Body, "客户丙")
	require.Contains(t, s2[0].Body, "服务协议丙")
	require.NotContains(t, s2[0].Body, "客户甲")

	// HR: only onboarding items.
	hr := briefNotices(t, f, "hr")
	require.Len(t, hr, 1)
	require.Contains(t, hr[0].Title, "2 条")
	require.Contains(t, hr[0].Body, "提交身份证复印件")
	require.Contains(t, hr[0].Body, "签署劳动合同")
	require.NotContains(t, hr[0].Body, "客户")
	require.NotContains(t, hr[0].Body, "服务协议")

	// Tenant 8 boss: only tenant 8 rows.
	boss8 := briefNotices(t, f, "boss8")
	require.Len(t, boss8, 1)
	require.Contains(t, boss8[0].Body, "客户外")
	require.NotContains(t, boss8[0].Body, "客户甲")

	// Viewer and employee get no brief at all.
	require.Empty(t, briefNotices(t, f, "v"))
	require.Empty(t, briefNotices(t, f, "e"))
}

// TestEnterpriseBriefFollowupOverdueAtExactlyThreeDays verifies the US-06
// boundary in the brief: a customer whose last contact was exactly 3
// whole days ago appears in the brief, while one at 2 days does not.
func TestEnterpriseBriefFollowupOverdueAtExactlyThreeDays(t *testing.T) {
	f := newBriefFixture(t, true)
	at := func(y, m, d, h int) *time.Time {
		v := time.Date(y, time.Month(m), d, h, 0, 0, 0, time.UTC)
		return &v
	}
	// now is 2026-10-19 08:30 CST (00:30 UTC): 2026-10-16 00:00 UTC is
	// exactly 3 whole days before, 2026-10-17 00:00 UTC is 2 days.
	extra := []*types.Customer{
		{ID: "c9", TenantID: 7, Name: "客户壬", OwnerID: "s2", Stage: types.CustomerStageFollowingUp, LastFollowedAt: at(2026, 10, 16, 0)},
		{ID: "c10", TenantID: 7, Name: "客户癸", OwnerID: "s2", Stage: types.CustomerStageFollowingUp, LastFollowedAt: at(2026, 10, 17, 0)},
	}
	for _, c := range extra {
		c.CreatedAt = time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)
		require.NoError(t, f.db.Create(c).Error)
	}

	res, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	require.False(t, res.SkippedQuietHours)

	// s2's brief: follow-up top-2 is now 客户丙 (4d) and 客户壬 (3d);
	// 客户癸 (2d) must not appear.
	s2 := briefNotices(t, f, "s2")
	require.Len(t, s2, 1)
	require.Contains(t, s2[0].Body, "客户壬")
	require.Contains(t, s2[0].Body, "3 天未跟进")
	require.NotContains(t, s2[0].Body, "客户癸")
}

// TestEnterpriseBriefJobSkipsQuietHours verifies a run inside 22:00–08:00
// Asia/Shanghai scans nothing and writes nothing.
func TestEnterpriseBriefJobSkipsQuietHours(t *testing.T) {
	f := newBriefFixture(t, true)
	quiet := time.Date(2026, 10, 19, 15, 0, 0, 0, time.UTC) // 23:00 CST
	f.job.now = func() time.Time { return quiet }
	f.writer.now = func() time.Time { return quiet }

	res, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	require.True(t, res.SkippedQuietHours)
	require.EqualValues(t, 0, res.NoticesWritten)
	require.EqualValues(t, 0, briefNoticeCount(t, f))
}

// TestEnterpriseBriefJobRerunIsNoop verifies idempotency: running the job
// twice on the same day writes nothing the second time (the writer dedups
// on source_id brief:<tenant>:<date>), so a duplicate claim or a
// misfired retry converges to the same state.
func TestEnterpriseBriefJobRerunIsNoop(t *testing.T) {
	f := newBriefFixture(t, true)

	res, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	require.EqualValues(t, 5, res.NoticesWritten)

	res2, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	require.EqualValues(t, 0, res2.NoticesWritten, "second run same day must write nothing")
	require.EqualValues(t, 5, briefNoticeCount(t, f))
}

// TestEnterpriseBriefJobSkipsEmptyBriefs verifies a user with nothing to
// do gets no (empty) notice.
func TestEnterpriseBriefJobSkipsEmptyBriefs(t *testing.T) {
	f := newBriefFixture(t, true)
	// Remove every actionable row; only the members remain.
	for _, table := range []string{"customers", "contracts", "onboarding_tasks"} {
		require.NoError(t, f.db.Exec(fmt.Sprintf("DELETE FROM %s", table)).Error)
	}

	res, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	require.EqualValues(t, 0, res.NoticesWritten)
	require.EqualValues(t, 0, briefNoticeCount(t, f))
	require.EqualValues(t, 5, res.UsersSkippedEmpty, "all owner/admin/contributor members")
}

// TestEnterpriseBriefJobFailureLeavesNothing verifies a failed run writes
// nothing and is not retried internally: with the notifications table
// missing the run errors, and a later run (after the table exists)
// writes exactly once per user — no partial state from the failed run.
func TestEnterpriseBriefJobFailureLeavesNothing(t *testing.T) {
	f := newBriefFixture(t, false) // no notifications table: every write fails

	res, err := f.job.Run(f.ctx)
	require.Error(t, err, "write failures must surface, not be swallowed")
	require.NotNil(t, res)
	require.EqualValues(t, 0, res.NoticesWritten)
	require.Greater(t, res.UsersFailed, 0)

	// The table appears (e.g. migration lands) and the next run writes
	// exactly once per user: the failed run left no partial notices.
	require.NoError(t, f.db.AutoMigrate(&types.Notification{}))
	res2, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	require.EqualValues(t, 5, res2.NoticesWritten)
	require.EqualValues(t, 5, briefNoticeCount(t, f))
}
