package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/types"
)

// enterpriseTestDB opens a throwaway SQLite database with the four
// enterprise tables, mirroring the repository tests (AutoMigrate, not the
// PostgreSQL-only 000141 migration file). It proves the tool SQL, not the
// migration itself.
func enterpriseTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(
		&types.Customer{}, &types.FollowUp{}, &types.Contract{}, &types.OnboardingTask{},
	))
	return db
}

// enterpriseTestNow is the fixed clock every enterprise-tool test runs on:
// 2026-12-09 08:30 UTC, the same wall-clock hour as the daily brief.
var enterpriseTestNow = time.Date(2026, 12, 9, 8, 30, 0, 0, time.UTC)

func enterpriseCtx(tenant uint64) context.Context {
	return context.WithValue(context.Background(), types.TenantIDContextKey, tenant)
}

func mustDateOnly(t *testing.T, s string) types.DateOnly {
	t.Helper()
	d, err := types.ParseDateOnly(s)
	require.NoError(t, err)
	return d
}

func seedEnterpriseCustomer(t *testing.T, db *gorm.DB, tenant uint64, c *types.Customer) {
	t.Helper()
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	c.TenantID = tenant
	require.NoError(t, db.Create(c).Error)
}

func seedEnterpriseContract(t *testing.T, db *gorm.DB, tenant uint64, c *types.Contract) {
	t.Helper()
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	c.TenantID = tenant
	require.NoError(t, db.Create(c).Error)
}

func seedEnterpriseOnboarding(t *testing.T, db *gorm.DB, tenant uint64, o *types.OnboardingTask) {
	t.Helper()
	if o.ID == "" {
		o.ID = uuid.NewString()
	}
	o.TenantID = tenant
	require.NoError(t, db.Create(o).Error)
}

// TestEnterpriseToolsRejectMissingTenant proves the tools fail closed: with
// no tenant in ctx they return an error and no rows, never an unscoped read.
func TestEnterpriseToolsRejectMissingTenant(t *testing.T) {
	db := enterpriseTestDB(t)
	ctx := context.Background()
	tools := []types.Tool{
		NewSalesFollowupOverdueTool(db),
		NewContractExpiryScanTool(db),
		NewOnboardingChecklistStatusTool(db),
		NewSalesPipelineSummaryTool(db),
	}
	for _, tool := range tools {
		res, err := tool.Execute(ctx, json.RawMessage(`{}`))
		require.Error(t, err, tool.Name())
		require.NotNil(t, res, tool.Name())
		require.False(t, res.Success, tool.Name())
		require.Contains(t, res.Error, "tenant", tool.Name())
	}
}

// TestSalesFollowupOverdueTool checks the overdue rule shared with the C2
// brief: stage won/lost never counts; overdue means last follow-up (or
// creation, when never followed) is over 3 days ago, or the next follow-up
// date is today or earlier. The other tenant's rows never leak.
func TestSalesFollowupOverdueTool(t *testing.T) {
	db := enterpriseTestDB(t)
	now := enterpriseTestNow
	days := func(n int) *time.Time { v := now.AddDate(0, 0, -n); return &v }
	today := func() *time.Time { v := now; return &v }

	seedEnterpriseCustomer(t, db, 1, &types.Customer{
		Name: "逾期5天", Stage: types.CustomerStageLead, OwnerID: "s1", LastFollowedAt: days(5),
		CreatedAt: now.AddDate(0, 0, -10),
	})
	seedEnterpriseCustomer(t, db, 1, &types.Customer{
		Name: "今日到期", Stage: types.CustomerStageFollowingUp, OwnerID: "s1", LastFollowedAt: days(1),
		NextFollowAt: today(), CreatedAt: now.AddDate(0, 0, -10),
	})
	seedEnterpriseCustomer(t, db, 1, &types.Customer{
		Name: "从未跟进", Stage: types.CustomerStageLead, OwnerID: "s2", CreatedAt: now.AddDate(0, 0, -4),
	})
	seedEnterpriseCustomer(t, db, 1, &types.Customer{
		Name: "昨天刚跟", Stage: types.CustomerStageLead, OwnerID: "s1", LastFollowedAt: days(1),
		CreatedAt: now.AddDate(0, 0, -10),
	})
	seedEnterpriseCustomer(t, db, 1, &types.Customer{
		Name: "已赢单逾期", Stage: types.CustomerStageWon, OwnerID: "s1", LastFollowedAt: days(9),
		CreatedAt: now.AddDate(0, 0, -10),
	})
	seedEnterpriseCustomer(t, db, 1, &types.Customer{
		Name: "已丢单逾期", Stage: types.CustomerStageLost, OwnerID: "s1", LastFollowedAt: days(9),
		CreatedAt: now.AddDate(0, 0, -10),
	})
	seedEnterpriseCustomer(t, db, 2, &types.Customer{
		Name: "别家逾期", Stage: types.CustomerStageLead, OwnerID: "s1", LastFollowedAt: days(9),
		CreatedAt: now.AddDate(0, 0, -10),
	})

	tool := NewSalesFollowupOverdueTool(db)
	tool.now = func() time.Time { return now }
	res, err := tool.Execute(enterpriseCtx(1), json.RawMessage(`{}`))
	require.NoError(t, err)
	require.True(t, res.Success, res.Error)
	rows, ok := res.Data["customers"].([]EnterpriseFollowupRow)
	require.True(t, ok, "Data[customers] must be []EnterpriseFollowupRow, got %T", res.Data["customers"])
	names := make([]string, 0, len(rows))
	for _, r := range rows {
		names = append(names, r.Name)
	}
	require.ElementsMatch(t, []string{"逾期5天", "今日到期", "从未跟进"}, names)
	require.Contains(t, res.Data["source"], "customers")

	// Owner scoping: s2 only sees their own overdue customer.
	res, err = tool.Execute(enterpriseCtx(1), json.RawMessage(`{"owner_id": "s2"}`))
	require.NoError(t, err)
	require.True(t, res.Success, res.Error)
	rows, _ = res.Data["customers"].([]EnterpriseFollowupRow)
	require.Len(t, rows, 1)
	require.Equal(t, "从未跟进", rows[0].Name)
}

// TestContractExpiryScanTool checks the expiry window, the derived
// days_until_expiry and the T-30/T-7/T-1 reminder stage (exact day only).
func TestContractExpiryScanTool(t *testing.T) {
	db := enterpriseTestDB(t)
	seedEnterpriseContract(t, db, 1, &types.Contract{
		Name: "十天后到期", Counterparty: "A", EndDate: mustDateOnly(t, "2026-12-19"), OwnerID: "s1",
		Status: types.ContractStatusActive,
	})
	seedEnterpriseContract(t, db, 1, &types.Contract{
		Name: "三十天整", Counterparty: "B", EndDate: mustDateOnly(t, "2027-01-08"), OwnerID: "s1",
		Status: types.ContractStatusActive,
	})
	seedEnterpriseContract(t, db, 1, &types.Contract{
		Name: "七天整", Counterparty: "C", EndDate: mustDateOnly(t, "2026-12-16"), OwnerID: "s1",
		Status: types.ContractStatusActive,
	})
	seedEnterpriseContract(t, db, 1, &types.Contract{
		Name: "明天到期", Counterparty: "D", EndDate: mustDateOnly(t, "2026-12-10"), OwnerID: "s1",
		Status: types.ContractStatusActive,
	})
	seedEnterpriseContract(t, db, 1, &types.Contract{
		Name: "已经过期", Counterparty: "E", EndDate: mustDateOnly(t, "2026-12-08"), OwnerID: "s1",
		Status: types.ContractStatusActive,
	})
	seedEnterpriseContract(t, db, 1, &types.Contract{
		Name: "已终止", Counterparty: "F", EndDate: mustDateOnly(t, "2026-12-14"), OwnerID: "s1",
		Status: types.ContractStatusTerminated,
	})
	seedEnterpriseContract(t, db, 1, &types.Contract{
		Name: "九十天外", Counterparty: "G", EndDate: mustDateOnly(t, "2027-03-15"), OwnerID: "s1",
		Status: types.ContractStatusActive,
	})
	seedEnterpriseContract(t, db, 2, &types.Contract{
		Name: "别家合同", Counterparty: "H", EndDate: mustDateOnly(t, "2026-12-12"), OwnerID: "s1",
		Status: types.ContractStatusActive,
	})

	tool := NewContractExpiryScanTool(db)
	tool.now = func() time.Time { return enterpriseTestNow }
	res, err := tool.Execute(enterpriseCtx(1), json.RawMessage(`{}`))
	require.NoError(t, err)
	require.True(t, res.Success, res.Error)
	rows, ok := res.Data["contracts"].([]EnterpriseContractRow)
	require.True(t, ok, "Data[contracts] must be []EnterpriseContractRow, got %T", res.Data["contracts"])
	byName := map[string]EnterpriseContractRow{}
	for _, r := range rows {
		byName[r.Name] = r
	}
	require.Len(t, rows, 4)
	require.Equal(t, 10, byName["十天后到期"].DaysUntilExpiry)
	require.Equal(t, "", byName["十天后到期"].ReminderStage)
	require.Equal(t, 30, byName["三十天整"].DaysUntilExpiry)
	require.Equal(t, "T-30", byName["三十天整"].ReminderStage)
	require.Equal(t, 7, byName["七天整"].DaysUntilExpiry)
	require.Equal(t, "T-7", byName["七天整"].ReminderStage)
	require.Equal(t, 1, byName["明天到期"].DaysUntilExpiry)
	require.Equal(t, "T-1", byName["明天到期"].ReminderStage)
	require.Contains(t, res.Data["source"], "contracts")
}

// TestOnboardingChecklistStatusTool checks per-employee grouping, the
// overdue count (undone past due date) and the overdue_only filter.
func TestOnboardingChecklistStatusTool(t *testing.T) {
	db := enterpriseTestDB(t)
	seedEnterpriseOnboarding(t, db, 1, &types.OnboardingTask{
		EmployeeName: "小王", JoinDate: mustDateOnly(t, "2026-12-11"), Item: "提交身份证复印件",
		OwnerID: "hr", DueDate: mustDateOnly(t, "2026-12-08"),
	})
	seedEnterpriseOnboarding(t, db, 1, &types.OnboardingTask{
		EmployeeName: "小王", JoinDate: mustDateOnly(t, "2026-12-11"), Item: "签署劳动合同", OwnerID: "hr",
		DueDate: mustDateOnly(t, "2026-12-11"),
	})
	seedEnterpriseOnboarding(t, db, 1, &types.OnboardingTask{
		EmployeeName: "小王", JoinDate: mustDateOnly(t, "2026-12-11"), Item: "开通账号", OwnerID: "hr",
		DueDate: mustDateOnly(t, "2026-12-11"), Done: true,
	})
	seedEnterpriseOnboarding(t, db, 1, &types.OnboardingTask{
		EmployeeName: "小李", JoinDate: mustDateOnly(t, "2026-12-20"), Item: "提交身份证复印件",
		OwnerID: "hr", DueDate: mustDateOnly(t, "2026-12-17"),
	})
	seedEnterpriseOnboarding(t, db, 2, &types.OnboardingTask{
		EmployeeName: "别家员工", JoinDate: mustDateOnly(t, "2026-12-11"), Item: "提交身份证复印件",
		OwnerID: "hr", DueDate: mustDateOnly(t, "2026-12-08"),
	})

	tool := NewOnboardingChecklistStatusTool(db)
	tool.now = func() time.Time { return enterpriseTestNow }
	res, err := tool.Execute(enterpriseCtx(1), json.RawMessage(`{}`))
	require.NoError(t, err)
	require.True(t, res.Success, res.Error)
	rows, ok := res.Data["employees"].([]EnterpriseOnboardingSummary)
	require.True(t, ok, "Data[employees] must be []EnterpriseOnboardingSummary, got %T", res.Data["employees"])
	require.Len(t, rows, 2)
	byName := map[string]EnterpriseOnboardingSummary{}
	for _, r := range rows {
		byName[r.EmployeeName] = r
	}
	require.Equal(t, 3, byName["小王"].Total)
	require.Equal(t, 1, byName["小王"].Done)
	require.Equal(t, 2, byName["小王"].Pending)
	require.Equal(t, 1, byName["小王"].Overdue)
	require.Equal(t, 1, byName["小李"].Total)
	require.Equal(t, 0, byName["小李"].Overdue)

	res, err = tool.Execute(enterpriseCtx(1), json.RawMessage(`{"overdue_only": true}`))
	require.NoError(t, err)
	require.True(t, res.Success, res.Error)
	rows, _ = res.Data["employees"].([]EnterpriseOnboardingSummary)
	require.Len(t, rows, 1)
	require.Equal(t, "小王", rows[0].EmployeeName)
}

// TestSalesPipelineSummaryTool checks per-stage counts and amounts, and
// that the other tenant never contributes to the totals.
func TestSalesPipelineSummaryTool(t *testing.T) {
	db := enterpriseTestDB(t)
	amt := func(v float64) *float64 { return &v }
	seedEnterpriseCustomer(t, db, 1, &types.Customer{
		Name: "A", Stage: types.CustomerStageLead, OwnerID: "s1", Amount: amt(100), CreatedAt: enterpriseTestNow,
	})
	seedEnterpriseCustomer(t, db, 1, &types.Customer{
		Name: "B", Stage: types.CustomerStageLead, OwnerID: "s1", Amount: amt(200), CreatedAt: enterpriseTestNow,
	})
	seedEnterpriseCustomer(t, db, 1, &types.Customer{
		Name: "C", Stage: types.CustomerStageWon, OwnerID: "s1", Amount: amt(500), CreatedAt: enterpriseTestNow,
	})
	seedEnterpriseCustomer(t, db, 1, &types.Customer{
		Name: "D", Stage: types.CustomerStageLost, OwnerID: "s2", CreatedAt: enterpriseTestNow,
	})
	seedEnterpriseCustomer(t, db, 2, &types.Customer{
		Name: "别家", Stage: types.CustomerStageLead, OwnerID: "s1", Amount: amt(9999),
		CreatedAt: enterpriseTestNow,
	})

	tool := NewSalesPipelineSummaryTool(db)
	tool.now = func() time.Time { return enterpriseTestNow }
	res, err := tool.Execute(enterpriseCtx(1), json.RawMessage(`{}`))
	require.NoError(t, err)
	require.True(t, res.Success, res.Error)
	summary, ok := res.Data["summary"].(EnterprisePipelineSummary)
	require.True(t, ok, "Data[summary] must be EnterprisePipelineSummary, got %T", res.Data["summary"])
	require.Equal(t, int64(4), summary.TotalCount)
	require.InDelta(t, 800.0, summary.TotalAmount, 0.001)
	require.Equal(t, int64(1), summary.WonCount)
	require.InDelta(t, 500.0, summary.WonAmount, 0.001)
	byStage := map[string]EnterprisePipelineStage{}
	for _, s := range summary.ByStage {
		byStage[s.Stage] = s
	}
	require.Equal(t, int64(2), byStage["lead"].Count)
	require.InDelta(t, 300.0, byStage["lead"].Amount, 0.001)
	require.Contains(t, res.Data["source"], "customers")
}

// TestEnterpriseToolsAreReadOnly proves the tools have no write path: the
// SQL is fixed (no model-supplied SQL), every statement is a SELECT, and a
// hostile parameter is bound as a literal, never interpolated.
func TestEnterpriseToolsAreReadOnly(t *testing.T) {
	for _, sql := range []string{
		enterpriseFollowupOverdueSQL,
		enterpriseContractExpirySQL,
		enterpriseOnboardingSQL,
		enterprisePipelineSummarySQL,
	} {
		trimmed := strings.TrimSpace(strings.ToLower(sql))
		require.True(t, strings.HasPrefix(trimmed, "select"), "tool SQL must be a single SELECT:\n%s", sql)
		for _, kw := range []string{"insert ", "update ", "delete ", "drop ", "truncate ", "alter ", "create ", ";"} {
			require.NotContains(t, trimmed, kw, "tool SQL must not contain %q:\n%s", kw, sql)
		}
	}

	db := enterpriseTestDB(t)
	seedEnterpriseCustomer(t, db, 1, &types.Customer{
		Name: "正常客户", Stage: types.CustomerStageLead, OwnerID: "s1",
		LastFollowedAt: func() *time.Time { v := enterpriseTestNow.AddDate(0, 0, -5); return &v }(),
		CreatedAt:      enterpriseTestNow.AddDate(0, 0, -10),
	})
	tool := NewSalesFollowupOverdueTool(db)
	tool.now = func() time.Time { return enterpriseTestNow }
	res, err := tool.Execute(enterpriseCtx(1), json.RawMessage(`{"owner_id": "s1' OR '1'='1"}`))
	require.NoError(t, err)
	require.True(t, res.Success, res.Error)
	rows, _ := res.Data["customers"].([]EnterpriseFollowupRow)
	require.Len(t, rows, 0, "injection string must match nobody, not everybody")
	var count int64
	require.NoError(t, db.Model(&types.Customer{}).Count(&count).Error)
	require.Equal(t, int64(1), count, "the table must be intact after the hostile call")
}

// TestEnterpriseDraftRendering proves the draft is composed only from tool
// results: every number in it comes from a DB row, each section names its
// source table, and an empty input renders a no-items draft, not numbers.
func TestEnterpriseDraftRendering(t *testing.T) {
	in := EnterpriseDraftInput{
		Date: enterpriseTestNow,
		Followups: []EnterpriseFollowupRow{
			{Name: "逾期5天", Stage: "lead", OwnerID: "s1", DaysOverdue: 5},
		},
		Contracts: []EnterpriseContractRow{
			{
				Name: "三十天整", Counterparty: "B", EndDate: mustDateOnly(t, "2027-01-08"),
				DaysUntilExpiry: 30, ReminderStage: "T-30",
			},
		},
		Onboarding: []EnterpriseOnboardingSummary{
			{EmployeeName: "小王", Total: 3, Done: 1, Pending: 2, Overdue: 1},
		},
		Pipeline: EnterprisePipelineSummary{TotalCount: 4, TotalAmount: 800, WonCount: 1, WonAmount: 500},
	}
	out := RenderEnterpriseDraft(in)
	require.Contains(t, out, "草稿")
	require.Contains(t, out, "逾期5天")
	require.Contains(t, out, "5 天")
	require.Contains(t, out, "三十天整")
	require.Contains(t, out, "T-30")
	require.Contains(t, out, "小王")
	require.Contains(t, out, "customers")
	require.Contains(t, out, "contracts")
	require.Contains(t, out, "onboarding_tasks")
	require.Contains(t, out, "不会自动发送")

	empty := RenderEnterpriseDraft(EnterpriseDraftInput{Date: enterpriseTestNow})
	require.Contains(t, empty, "暂无待办")
	require.NotContains(t, empty, "T-30")
}

// TestEnterpriseToolsRegistered proves the four tools register through the
// registry (never by calling inner Execute directly) and are safe to run
// concurrently with other reads.
func TestEnterpriseToolsRegistered(t *testing.T) {
	db := enterpriseTestDB(t)
	registry := NewToolRegistry()
	for _, tool := range []types.Tool{
		NewSalesFollowupOverdueTool(db),
		NewContractExpiryScanTool(db),
		NewOnboardingChecklistStatusTool(db),
		NewSalesPipelineSummaryTool(db),
	} {
		registry.RegisterTool(tool)
		require.True(t, CanRunConcurrently(tool.Name()), tool.Name())
	}
	for _, name := range []string{
		ToolSalesFollowupOverdue, ToolContractExpiryScan,
		ToolOnboardingChecklistStatus, ToolSalesPipelineSummary,
	} {
		_, err := registry.GetTool(name)
		require.NoError(t, err, name)
	}
}

// TestEnterpriseToolsAreSelectable proves the four tools are offered in the
// agent editor (AvailableToolDefinitions, not Danger) but are opt-in: they
// are absent from the default allowlist, like data analysis.
func TestEnterpriseToolsAreSelectable(t *testing.T) {
	defs := AvailableToolDefinitions()
	byName := map[string]AvailableTool{}
	for _, d := range defs {
		byName[d.Name] = d
	}
	for _, name := range []string{
		ToolSalesFollowupOverdue, ToolContractExpiryScan,
		ToolOnboardingChecklistStatus, ToolSalesPipelineSummary,
	} {
		def, ok := byName[name]
		require.True(t, ok, "%s must be in AvailableToolDefinitions", name)
		require.False(t, def.Danger, "%s must not be marked Danger", name)
	}
	for _, d := range DefaultAllowedTools() {
		require.NotContains(t, []string{
			ToolSalesFollowupOverdue, ToolContractExpiryScan,
			ToolOnboardingChecklistStatus, ToolSalesPipelineSummary,
		}, d, "enterprise tools must stay opt-in, not default")
	}
}
