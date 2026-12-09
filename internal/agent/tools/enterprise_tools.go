package tools

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// Enterprise tools (TASK-C4): read-only Agent tools over the enterprise MVP
// tables (customers / follow_ups / contracts / onboarding_tasks).
//
// Shape, decided up front:
//   - Fixed SQL only. The model never supplies SQL: every statement is a
//     const starting with SELECT, parameters are bound (never interpolated),
//     and every query carries `tenant_id = ? AND deleted_at IS NULL`.
//   - Tenant comes from the caller's ctx (TenantIDContextKey); tenant 0
//     fails closed, never reads unscoped.
//   - The tools return structured rows (Data) plus a human-readable rendering
//     (Output) whose numbers are all copied from DB rows. The draft text in
//     enterprise_draft.go is built from the same rows, never from model text.
//   - Risk is read: the tools are never wrapped in ConfirmedTool, and the
//     agent engine can only turn their results into a draft (stored in
//     AutomationRun.Answer, awaiting_approval via the existing runner). No
//     tool here writes, sends IM/mail, or touches business tables.
// ---------------------------------------------------------------------------

// enterpriseTenantID extracts the caller's tenant, failing closed when the
// context carries none. Authorization uses the caller identity; a missing
// tenant is a bug in the caller, never a licence to read everything.
func enterpriseTenantID(ctx context.Context) (uint64, error) {
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		return 0, fmt.Errorf("tenant is required: no tenant in context")
	}
	return tenantID, nil
}

// enterpriseClampLimit applies the shared page-size rule: default 20, max 100.
func enterpriseClampLimit(limit int) int {
	if limit < 1 {
		return 20
	}
	if limit > 100 {
		return 100
	}
	return limit
}

// enterpriseDayBounds returns [today 00:00 UTC, tomorrow 00:00 UTC) for the
// given clock reading, so date comparisons stay portable between PostgreSQL
// and the SQLite test database (no date() functions in SQL).
func enterpriseDayBounds(now time.Time) (today, tomorrow time.Time) {
	today = types.NewDateOnly(now).Time
	return today, today.AddDate(0, 0, 1)
}

// enterpriseFollowupOverdueSQL lists open-stage customers whose follow-up is
// overdue. The rule is shared with the C2 daily brief: won/lost never
// count; overdue means the last follow-up (or creation, when never followed)
// is older than the cutoff, or the next follow-up date is today or earlier.
const enterpriseFollowupOverdueSQL = `
SELECT id, name, contact_name, owner_id, stage, value_level, amount,
       last_followed_at, next_follow_at, created_at
FROM customers
WHERE tenant_id = ? AND deleted_at IS NULL AND stage NOT IN ('won', 'lost')
  AND ((last_followed_at IS NULL AND created_at <= ?)
    OR (last_followed_at IS NOT NULL AND last_followed_at <= ?)
    OR (next_follow_at IS NOT NULL AND next_follow_at < ?))`

// EnterpriseFollowupRow is one overdue customer, as returned by
// sales_followup_overdue. DaysOverdue is derived in Go from the DB dates.
type EnterpriseFollowupRow struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	ContactName    string     `json:"contact_name"`
	OwnerID        string     `json:"owner_id"`
	Stage          string     `json:"stage"`
	ValueLevel     string     `json:"value_level"`
	Amount         *float64   `json:"amount,omitempty"`
	LastFollowedAt *time.Time `json:"last_followed_at,omitempty"`
	NextFollowAt   *time.Time `json:"next_follow_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	DaysOverdue    int        `json:"days_overdue"`
}

// enterpriseContractExpirySQL lists active contracts expiring inside the
// window [today, today+within_days].
const enterpriseContractExpirySQL = `
SELECT id, name, counterparty, customer_id, amount, end_date, owner_id, status
FROM contracts
WHERE tenant_id = ? AND deleted_at IS NULL AND status = 'active'
  AND end_date >= ? AND end_date <= ?`

// EnterpriseContractRow is one expiring contract, as returned by
// contract_expiry_scan. DaysUntilExpiry and ReminderStage are derived in Go
// with types.ContractDaysUntilExpiry / ContractReminderStage.
type EnterpriseContractRow struct {
	ID              string         `json:"id"`
	Name            string         `json:"name"`
	Counterparty    string         `json:"counterparty"`
	CustomerID      *string        `json:"customer_id,omitempty"`
	Amount          *float64       `json:"amount,omitempty"`
	EndDate         types.DateOnly `json:"end_date"`
	OwnerID         string         `json:"owner_id"`
	Status          string         `json:"status"`
	DaysUntilExpiry int            `json:"days_until_expiry"`
	ReminderStage   string         `json:"reminder_stage,omitempty"`
}

// enterpriseOnboardingSQL lists checklist items for the tenant. Grouping
// per employee and the overdue counts happen in Go (reusing
// types.OnboardingTask.IsOverdueAt), so done items stay visible for the
// totals.
const enterpriseOnboardingSQL = `
SELECT id, employee_name, join_date, item, owner_id, done, done_at, due_date
FROM onboarding_tasks
WHERE tenant_id = ? AND deleted_at IS NULL`

// EnterpriseOnboardingItem is one checklist item inside a per-employee
// summary.
type EnterpriseOnboardingItem struct {
	Item    string         `json:"item"`
	DueDate types.DateOnly `json:"due_date"`
	Done    bool           `json:"done"`
	Overdue bool           `json:"overdue"`
}

// EnterpriseOnboardingSummary groups one employee's checklist, as returned
// by onboarding_checklist_status.
type EnterpriseOnboardingSummary struct {
	EmployeeName string                     `json:"employee_name"`
	JoinDate     types.DateOnly             `json:"join_date"`
	Total        int                        `json:"total"`
	Done         int                        `json:"done"`
	Pending      int                        `json:"pending"`
	Overdue      int                        `json:"overdue"`
	Items        []EnterpriseOnboardingItem `json:"items"`
}

// enterprisePipelineSummarySQL aggregates customers per stage. Amounts are
// summed by the database; the tool only copies the numbers out.
const enterprisePipelineSummarySQL = `
SELECT stage, COUNT(*) AS count, COALESCE(SUM(amount), 0) AS amount
FROM customers
WHERE tenant_id = ? AND deleted_at IS NULL`

// EnterprisePipelineStage is one stage bucket of the pipeline summary.
type EnterprisePipelineStage struct {
	Stage  string  `json:"stage"`
	Count  int64   `json:"count"`
	Amount float64 `json:"amount"`
}

// EnterprisePipelineSummary is the whole pipeline, as returned by
// sales_pipeline_summary.
type EnterprisePipelineSummary struct {
	ByStage     []EnterprisePipelineStage `json:"by_stage"`
	TotalCount  int64                     `json:"total_count"`
	TotalAmount float64                   `json:"total_amount"`
	WonCount    int64                     `json:"won_count"`
	WonAmount   float64                   `json:"won_amount"`
}

// enterpriseDB is the minimal surface the four tools need from *gorm.DB,
// kept narrow so tests can pass a real sqlite DB without fakes.
func enterpriseQueryRows(db *gorm.DB, ctx context.Context, dest any, sql string, args ...any) error {
	return db.WithContext(ctx).Raw(sql, args...).Scan(dest).Error
}

// enterpriseDaysBetween counts whole calendar days from `from` to `to`
// (UTC dates, so the time of day never flips the count).
func enterpriseDaysBetween(from, to time.Time) int {
	return int(types.NewDateOnly(to).Sub(types.NewDateOnly(from).Time).Hours() / 24)
}

// enterpriseOwnerClause appends an optional owner filter to a fixed SQL
// string. The owner value is always bound, never interpolated.
func enterpriseOwnerClause(sql, column string, ownerID string, args []any) (string, []any) {
	ownerID = strings.TrimSpace(ownerID)
	if ownerID == "" {
		return sql, args
	}
	return sql + " AND " + column + " = ?", append(args, ownerID)
}
