// 企业管理 MVP（TASK-C3）每小时扫描 job 的测试：纯系统扫库，不调大模型。
//
// 夹具复用 C2（enterprise_brief_test.go）的 sqlite 文件库做法：两个租户、
// 各角色成员、三类业务行各覆盖一条提醒规则。now 固定在 2026-10-19
// 09:00 CST（整点、非静默时段），与 C2 的 08:30 夹具错开一小时。
package service

import (
	"context"
	"fmt"
	"strings"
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

// scanFixture is a sqlite-backed world for the hourly-scan job.
type scanFixture struct {
	db      *gorm.DB
	job     *EnterpriseScanJob
	writer  *EnterpriseNoticeWriter
	now     time.Time
	ctx     context.Context
	tenantA uint64 // 7: boss + sales s1/s2 + hr + viewer + employee
	tenantB uint64 // 8: boss8 only, proves cross-tenant isolation
}

func newScanFixture(t *testing.T, withNotificationsTable bool) *scanFixture {
	t.Helper()
	db, err := gorm.Open(
		sqlite.Open(filepath.Join(t.TempDir(), "scan.db")+"?_busy_timeout=5000&_journal_mode=WAL"),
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

	now := time.Date(2026, 10, 19, 1, 0, 0, 0, time.UTC) // 09:00 CST
	f := &scanFixture{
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
	// Customers, tenant 7. now is 2026-10-19 09:00 CST.
	customers := []*types.Customer{
		// c1: 4 days since last follow-up -> overdue rule.
		{ID: "c1", TenantID: 7, Name: "客户甲", OwnerID: "s1", Stage: types.CustomerStageFollowingUp, LastFollowedAt: at(2026, 10, 15, 0)},
		// c2: next follow-up today -> due-today rule.
		{ID: "c2", TenantID: 7, Name: "客户乙", OwnerID: "s1", Stage: types.CustomerStageFollowingUp, LastFollowedAt: at(2026, 10, 18, 12), NextFollowAt: at(2026, 10, 19, 10)},
		// c3: 4 days overdue, owned by s2.
		{ID: "c3", TenantID: 7, Name: "客户丙", OwnerID: "s2", Stage: types.CustomerStageFollowingUp, LastFollowedAt: at(2026, 10, 15, 0)},
		// c4: 1 day since last follow-up -> no rule.
		{ID: "c4", TenantID: 7, Name: "客户丁", OwnerID: "s1", Stage: types.CustomerStageFollowingUp, LastFollowedAt: at(2026, 10, 18, 0)},
		// c5: won 18 days ago -> excluded even though overdue.
		{ID: "c5", TenantID: 7, Name: "客户戊", OwnerID: "s1", Stage: types.CustomerStageWon, LastFollowedAt: at(2026, 10, 1, 0)},
		// c6: high value, 7 days since last follow-up -> overdue rule AND
		// the 7-day high-value escalation to the boss.
		{ID: "c6", TenantID: 7, Name: "客户己", OwnerID: "s1", Stage: types.CustomerStageFollowingUp, ValueLevel: types.CustomerValueHigh, LastFollowedAt: at(2026, 10, 12, 0)},
		// c7: never followed up (CreatedAt 2026-10-10) -> overdue rule.
		{ID: "c7", TenantID: 7, Name: "客户庚", OwnerID: "s1", Stage: types.CustomerStageFollowingUp},
		// c8: tenant 8, 9 days overdue -> boss8 only.
		{ID: "c8", TenantID: 8, Name: "客户外", OwnerID: "boss8", Stage: types.CustomerStageFollowingUp, LastFollowedAt: at(2026, 10, 10, 0)},
	}
	for _, c := range customers {
		c.CreatedAt = time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)
		require.NoError(t, db.Create(c).Error)
	}
	// Contracts, tenant 7. now is 2026-10-19.
	contracts := []*types.Contract{
		{ID: "k1", TenantID: 7, Name: "服务协议甲", Counterparty: "甲公司", OwnerID: "s1", Status: types.ContractStatusActive, EndDate: date(2026, 11, 18)},     // T-30
		{ID: "k2", TenantID: 7, Name: "服务协议乙", Counterparty: "乙公司", OwnerID: "s1", Status: types.ContractStatusActive, EndDate: date(2026, 10, 26)},     // T-7
		{ID: "k3", TenantID: 7, Name: "服务协议丙", Counterparty: "丙公司", OwnerID: "s2", Status: types.ContractStatusActive, EndDate: date(2026, 10, 20)},     // T-1
		{ID: "k4", TenantID: 7, Name: "服务协议丁", Counterparty: "丁公司", OwnerID: "s1", Status: types.ContractStatusActive, EndDate: date(2026, 12, 19)},     // no stage
		{ID: "k5", TenantID: 7, Name: "服务协议戊", Counterparty: "戊公司", OwnerID: "s1", Status: types.ContractStatusTerminated, EndDate: date(2026, 10, 20)}, // T-1 but terminated
		{ID: "k8", TenantID: 8, Name: "服务协议外", Counterparty: "外公司", OwnerID: "boss8", Status: types.ContractStatusActive, EndDate: date(2026, 10, 20)},  // T-1, tenant 8
	}
	for _, k := range contracts {
		require.NoError(t, db.Create(k).Error)
	}
	// Onboarding tasks, tenant 7, all owned by hr.
	notDone := false
	done := true
	tasks := []*types.OnboardingTask{
		// o1: due 2026-10-18, undone -> overdue.
		{ID: "o1", TenantID: 7, EmployeeName: "张三", JoinDate: date(2026, 10, 21), Item: "提交身份证复印件", OwnerID: "hr", Done: notDone, DueDate: date(2026, 10, 18)},
		// o2: joins in 2 days, undone -> materials reminder.
		{ID: "o2", TenantID: 7, EmployeeName: "张三", JoinDate: date(2026, 10, 21), Item: "签署劳动合同", OwnerID: "hr", Done: notDone, DueDate: date(2026, 10, 21)},
		// o3: done -> no rule.
		{ID: "o3", TenantID: 7, EmployeeName: "李四", JoinDate: date(2026, 10, 21), Item: "登记银行卡信息", OwnerID: "hr", Done: done, DueDate: date(2026, 10, 21)},
		// o4: joins in 13 days -> no rule.
		{ID: "o4", TenantID: 7, EmployeeName: "王五", JoinDate: date(2026, 11, 1), Item: "提交身份证复印件", OwnerID: "hr", Done: notDone, DueDate: date(2026, 10, 29)},
		// o5: joins today, undone -> materials reminder (join-day case).
		{ID: "o5", TenantID: 7, EmployeeName: "赵六", JoinDate: date(2026, 10, 19), Item: "领取办公设备", OwnerID: "hr", Done: notDone, DueDate: date(2026, 10, 19)},
	}
	for _, o := range tasks {
		require.NoError(t, db.Create(o).Error)
	}

	f.writer = NewEnterpriseNoticeWriter(db)
	f.writer.now = func() time.Time { return f.now }
	f.job = NewEnterpriseScanJob(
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

func scanNotices(t *testing.T, f *scanFixture, userID string) []types.Notification {
	t.Helper()
	var rows []types.Notification
	require.NoError(t, f.db.Where("user_id = ?", userID).Order("created_at ASC").Find(&rows).Error)
	return rows
}

func scanNoticeCount(t *testing.T, f *scanFixture) int64 {
	t.Helper()
	var count int64
	require.NoError(t, f.db.Model(&types.Notification{}).Count(&count).Error)
	return count
}

// TestEnterpriseScanJobWritesOneNoticePerEvent is the main scenario: one
// hourly run writes one notice per due event to the row owner plus the
// tenant owner/admins, and nobody sees another tenant's rows.
func TestEnterpriseScanJobWritesOneNoticePerEvent(t *testing.T) {
	f := newScanFixture(t, true)

	res, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	require.False(t, res.SkippedQuietHours)
	require.Equal(t, 2, res.TenantsScanned)
	// Events: 5 follow-up overdue + 1 due-today + 1 high-value escalation
	// + 4 contract stages + 3 onboarding = 14.
	require.EqualValues(t, 14, res.EventsFound)
	// Notices: boss 12, s1 6, s2 2, hr 3, boss8 2 = 25.
	require.EqualValues(t, 25, res.NoticesWritten)
	require.EqualValues(t, 0, res.UsersFailed)
	require.EqualValues(t, 25, scanNoticeCount(t, f))

	// Boss (tenant 7): 4 overdue + 1 due-today + 1 escalation + 3 contract
	// + 3 onboarding = 12.
	boss := scanNotices(t, f, "boss")
	require.Len(t, boss, 12)
	require.NotEmpty(t, boss)
	for _, want := range []string{"客户甲", "客户丙", "客户己", "客户庚", "客户乙", "服务协议甲", "服务协议乙", "服务协议丙", "提交身份证复印件", "签署劳动合同", "领取办公设备"} {
		found := false
		for _, n := range boss {
			if strings.Contains(n.Title, want) || strings.Contains(n.Body, want) {
				found = true
				break
			}
		}
		require.True(t, found, "boss notice should mention %q", want)
	}
	// The high-value escalation reaches the boss only, with its own source.
	escalations := 0
	for _, n := range boss {
		if strings.Contains(n.SourceID, "followup-highvalue:c6") {
			escalations++
			require.Equal(t, EnterpriseNoticeFollowupDue, n.Kind)
			require.Contains(t, n.Title, "高价值")
		}
	}
	require.Equal(t, 1, escalations)

	// Contract reminders name the responsible owner (spec: contract
	// name, counterparty, expiry date, owner).
	contractNotices := 0
	for _, n := range boss {
		if strings.Contains(n.SourceID, "scan:contract:k1") {
			contractNotices++
			require.Contains(t, n.Body, "负责人 s1")
		}
	}
	require.Equal(t, 1, contractNotices)

	// Sales s1: 3 overdue (甲/己/庚) + 1 due-today (乙) + 2 contract
	// (甲 T-30, 乙 T-7) = 6; no escalation, no onboarding, no tenant-8 rows.
	s1 := scanNotices(t, f, "s1")
	require.Len(t, s1, 6)
	for _, n := range s1 {
		require.NotContains(t, n.SourceID, "followup-highvalue")
		require.NotContains(t, n.Body, "身份证复印件")
		require.NotContains(t, n.Body, "客户外")
	}

	// Sales s2: 1 overdue (丙) + 1 contract (丙 T-1) = 2.
	s2 := scanNotices(t, f, "s2")
	require.Len(t, s2, 2)

	// HR: 3 onboarding items, nothing else.
	hr := scanNotices(t, f, "hr")
	require.Len(t, hr, 3)
	for _, n := range hr {
		require.Equal(t, EnterpriseNoticeOnboardingMaterials, n.Kind)
	}

	// Tenant 8 boss: 1 overdue customer + 1 T-1 contract = 2.
	boss8 := scanNotices(t, f, "boss8")
	require.Len(t, boss8, 2)
	for _, n := range boss8 {
		require.NotContains(t, n.Body, "客户甲")
	}

	// Viewer and employee get no scan notices.
	require.Empty(t, scanNotices(t, f, "v"))
	require.Empty(t, scanNotices(t, f, "e"))

	// Negative cases: won customer, terminated contract, done task and
	// far-future join produce no notice anywhere.
	var all []types.Notification
	require.NoError(t, f.db.Find(&all).Error)
	for _, n := range all {
		require.NotContains(t, n.Body, "客户戊", "won customer must not trigger")
		require.NotContains(t, n.Body, "服务协议戊", "terminated contract must not trigger")
		require.NotContains(t, n.Body, "登记银行卡信息", "done task must not trigger")
		require.NotContains(t, n.Body, "王五", "join in 13 days must not trigger")
		require.NotContains(t, n.Body, "服务协议丁", "no reminder stage must not trigger")
		require.NotContains(t, n.Body, "客户丁", "1 day since follow-up must not trigger")
	}
}

// TestEnterpriseScanFollowupOverdueAtExactlyThreeDays verifies the US-06
// boundary: a customer whose last contact was exactly 3 whole days ago
// triggers the overdue rule, while one at 2 days does not.
func TestEnterpriseScanFollowupOverdueAtExactlyThreeDays(t *testing.T) {
	f := newScanFixture(t, true)
	at := func(y, m, d, h int) *time.Time {
		v := time.Date(y, time.Month(m), d, h, 0, 0, 0, time.UTC)
		return &v
	}
	// now is 2026-10-19 09:00 CST (01:00 UTC): 2026-10-16 00:00 UTC is
	// exactly 3 whole days before, 2026-10-17 00:00 UTC is 2 days.
	extra := []*types.Customer{
		{ID: "c9", TenantID: 7, Name: "客户壬", OwnerID: "s1", Stage: types.CustomerStageFollowingUp, LastFollowedAt: at(2026, 10, 16, 0)},
		{ID: "c10", TenantID: 7, Name: "客户癸", OwnerID: "s1", Stage: types.CustomerStageFollowingUp, LastFollowedAt: at(2026, 10, 17, 0)},
	}
	for _, c := range extra {
		c.CreatedAt = time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)
		require.NoError(t, f.db.Create(c).Error)
	}

	res, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	// Base fixture: 14 events / 25 notices. The exactly-3-day customer
	// adds one overdue event (owner s1 + boss = 2 notices); the 2-day
	// customer adds nothing.
	require.EqualValues(t, 15, res.EventsFound)
	require.EqualValues(t, 27, res.NoticesWritten)

	var all []types.Notification
	require.NoError(t, f.db.Find(&all).Error)
	found3, found2 := false, false
	for _, n := range all {
		if strings.Contains(n.Body, "客户壬") {
			found3 = true
			require.Contains(t, n.Body, "3 天未跟进")
		}
		if strings.Contains(n.Body, "客户癸") {
			found2 = true
		}
	}
	require.True(t, found3, "exactly 3 days without follow-up must trigger")
	require.False(t, found2, "2 days without follow-up must not trigger")
}

// TestEnterpriseScanJobDefersContractRemindersAt0800 verifies US-04:
// contract T-30/T-7/T-1 reminders must arrive at 08:30, not at the 08:00
// hourly run. At 08:00 the scan still writes follow-up and onboarding
// notices, but no contract notice; the contract events are held back
// for the 08:30 run.
func TestEnterpriseScanJobDefersContractRemindersAt0800(t *testing.T) {
	f := newScanFixture(t, true)
	eight := time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC) // 08:00 CST
	f.job.now = func() time.Time { return eight }
	f.writer.now = func() time.Time { return eight }

	res, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	require.False(t, res.SkippedQuietHours, "08:00 is not quiet hours")
	// The same 14 events match, but the 4 contract events are deferred:
	// 5 overdue + 1 due-today + 1 escalation + 3 onboarding = 10.
	require.EqualValues(t, 10, res.EventsFound)
	// 25 - 7 contract notices (boss 3, s1 2, s2 1, boss8 1) = 18.
	require.EqualValues(t, 18, res.NoticesWritten)
	require.EqualValues(t, 18, scanNoticeCount(t, f))

	var all []types.Notification
	require.NoError(t, f.db.Find(&all).Error)
	for _, n := range all {
		require.NotEqual(t, EnterpriseNoticeContractExpiry, n.Kind, "no contract notice at 08:00")
	}
	// Follow-up and onboarding notices still go out at 08:00: boss gets
	// 4 overdue + 1 due-today + 1 escalation + 3 onboarding = 9.
	boss := scanNotices(t, f, "boss")
	require.Len(t, boss, 9)
	found := false
	for _, n := range boss {
		if strings.Contains(n.Body, "客户甲") {
			found = true
		}
	}
	require.True(t, found, "follow-up notices must still be written at 08:00")
}

// TestEnterpriseScanJobWritesContractRemindersAt0830 verifies the other
// side of US-04: at 08:30 the deferred contract reminders go out.
func TestEnterpriseScanJobWritesContractRemindersAt0830(t *testing.T) {
	f := newScanFixture(t, true)
	halfPastEight := time.Date(2026, 10, 19, 0, 30, 0, 0, time.UTC) // 08:30 CST
	f.job.now = func() time.Time { return halfPastEight }
	f.writer.now = func() time.Time { return halfPastEight }

	res, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	require.False(t, res.SkippedQuietHours)
	require.EqualValues(t, 14, res.EventsFound)
	require.EqualValues(t, 25, res.NoticesWritten)

	contractNotices := 0
	var all []types.Notification
	require.NoError(t, f.db.Find(&all).Error)
	for _, n := range all {
		if n.Kind == EnterpriseNoticeContractExpiry {
			contractNotices++
		}
	}
	require.Equal(t, 7, contractNotices, "all 7 contract notices must be written at 08:30")
}

// TestEnterpriseScanJobWritesDeferredContractsAt0900When0830Missed
// verifies deferral is not loss: if the 08:30 run is missed, the 09:00
// run still writes the held-back contract reminders (the T-day stage
// still matches), while follow-up and onboarding notices are not
// duplicated thanks to the writer's 24h dedup.
func TestEnterpriseScanJobWritesDeferredContractsAt0900When0830Missed(t *testing.T) {
	f := newScanFixture(t, true)
	eight := time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC) // 08:00 CST
	f.job.now = func() time.Time { return eight }
	f.writer.now = func() time.Time { return eight }

	res, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	require.EqualValues(t, 18, res.NoticesWritten)
	require.EqualValues(t, 18, scanNoticeCount(t, f))

	// The 08:30 run is missed; the next run is 09:00 (the fixture's
	// default now, 01:00 UTC).
	nine := time.Date(2026, 10, 19, 1, 0, 0, 0, time.UTC) // 09:00 CST
	f.job.now = func() time.Time { return nine }
	f.writer.now = func() time.Time { return nine }

	res2, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	require.EqualValues(t, 14, res2.EventsFound, "all events are found again at 09:00")
	require.EqualValues(t, 7, res2.NoticesWritten, "only the 7 deferred contract notices are new")
	require.EqualValues(t, 25, scanNoticeCount(t, f))

	contractNotices := 0
	var all []types.Notification
	require.NoError(t, f.db.Find(&all).Error)
	for _, n := range all {
		if n.Kind == EnterpriseNoticeContractExpiry {
			contractNotices++
		}
	}
	require.Equal(t, 7, contractNotices)
}

// TestEnterpriseScanJobSkipsQuietHours verifies a run inside 22:00–08:00
// Asia/Shanghai scans nothing and writes nothing.
func TestEnterpriseScanJobSkipsQuietHours(t *testing.T) {
	f := newScanFixture(t, true)
	quiet := time.Date(2026, 10, 19, 15, 0, 0, 0, time.UTC) // 23:00 CST
	f.job.now = func() time.Time { return quiet }
	f.writer.now = func() time.Time { return quiet }

	res, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	require.True(t, res.SkippedQuietHours)
	require.EqualValues(t, 0, res.EventsFound)
	require.EqualValues(t, 0, res.NoticesWritten)
	require.EqualValues(t, 0, scanNoticeCount(t, f))
}

// TestEnterpriseScanJobRerunWithinHourWritesNothing verifies idempotency:
// a second run in the same hour finds the same events but writes nothing
// (the writer dedups on (tenant, user, kind, source_id) within 24h).
func TestEnterpriseScanJobRerunWithinHourWritesNothing(t *testing.T) {
	f := newScanFixture(t, true)

	res, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	require.EqualValues(t, 25, res.NoticesWritten)

	res2, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	require.EqualValues(t, 14, res2.EventsFound, "events are still found on rerun")
	require.EqualValues(t, 0, res2.NoticesWritten, "second run same hour must write nothing")
	require.EqualValues(t, 25, scanNoticeCount(t, f))
}

// TestEnterpriseScanJobWithNoEventsWritesNothing verifies an empty scan
// writes nothing and returns no error.
func TestEnterpriseScanJobWithNoEventsWritesNothing(t *testing.T) {
	f := newScanFixture(t, true)
	for _, table := range []string{"customers", "contracts", "onboarding_tasks"} {
		require.NoError(t, f.db.Exec(fmt.Sprintf("DELETE FROM %s", table)).Error)
	}

	res, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	require.EqualValues(t, 0, res.EventsFound)
	require.EqualValues(t, 0, res.NoticesWritten)
	require.EqualValues(t, 0, scanNoticeCount(t, f))
}

// TestEnterpriseScanJobFailureLeavesNothing verifies a failed run writes
// nothing and is not retried internally: with the notifications table
// missing the run errors, and a later run (after the table exists)
// writes exactly once per event — no partial state from the failed run.
func TestEnterpriseScanJobFailureLeavesNothing(t *testing.T) {
	f := newScanFixture(t, false) // no notifications table: every write fails

	res, err := f.job.Run(f.ctx)
	require.Error(t, err, "write failures must surface, not be swallowed")
	require.NotNil(t, res)
	require.EqualValues(t, 0, res.NoticesWritten)
	require.Greater(t, res.UsersFailed, 0)

	// The table appears (e.g. migration lands) and the next run writes
	// exactly once per event: the failed run left no partial notices.
	require.NoError(t, f.db.AutoMigrate(&types.Notification{}))
	res2, err := f.job.Run(f.ctx)
	require.NoError(t, err)
	require.EqualValues(t, 25, res2.NoticesWritten)
	require.EqualValues(t, 25, scanNoticeCount(t, f))
}
