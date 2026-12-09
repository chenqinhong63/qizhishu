package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
	"gorm.io/gorm"
)

var salesFollowupOverdueTool = BaseTool{
	name: ToolSalesFollowupOverdue,
	description: "List customers whose follow-up is overdue, so the agent can draft " +
		"reminders from database facts. A customer counts when its stage is still open " +
		"(not won/lost) and its last follow-up — or its creation date when never " +
		"followed — is over days_overdue days ago, or its next follow-up date is " +
		"today or earlier. Read-only: fixed SELECT, tenant-scoped, no writes.",
	schema: utils.GenerateSchema[SalesFollowupOverdueInput](),
}

// SalesFollowupOverdueInput defines the input parameters for
// sales_followup_overdue.
type SalesFollowupOverdueInput struct {
	DaysOverdue int    `json:"days_overdue,omitempty" jsonschema:"Days since the last follow-up (or creation) that counts as overdue (default 3, 1-30)"`
	OwnerID     string `json:"owner_id,omitempty" jsonschema:"Optional owner user ID; when set, only that owner's customers are listed"`
	Limit       int    `json:"limit,omitempty" jsonschema:"Max rows to return (default 20, max 100)"`
}

// SalesFollowupOverdueTool lists overdue customers for the caller's tenant.
type SalesFollowupOverdueTool struct {
	BaseTool
	db  *gorm.DB
	now func() time.Time
}

// NewSalesFollowupOverdueTool creates a new sales_followup_overdue tool.
func NewSalesFollowupOverdueTool(db *gorm.DB) *SalesFollowupOverdueTool {
	return &SalesFollowupOverdueTool{
		BaseTool: salesFollowupOverdueTool,
		db:       db,
		now:      time.Now,
	}
}

// enterpriseFollowupDaysOverdue counts how many days a customer is past its
// follow-up due date: days past next_follow_at when that date is already
// behind today, otherwise days since the last follow-up (or creation) beyond
// the allowed window; 0 when merely due today.
func enterpriseFollowupDaysOverdue(r EnterpriseFollowupRow, now time.Time, windowDays int) int {
	today, _ := enterpriseDayBounds(now)
	if r.NextFollowAt != nil && r.NextFollowAt.Before(today) {
		if d := enterpriseDaysBetween(*r.NextFollowAt, now); d > 0 {
			return d
		}
	}
	ref := r.CreatedAt
	if r.LastFollowedAt != nil {
		ref = *r.LastFollowedAt
	}
	if d := enterpriseDaysBetween(ref, now); d > windowDays {
		return d
	}
	return 0
}

// Execute returns the overdue customers of the caller's tenant.
func (t *SalesFollowupOverdueTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	var input SalesFollowupOverdueInput
	if err := json.Unmarshal(args, &input); err != nil {
		return &types.ToolResult{Success: false, Error: fmt.Sprintf("Failed to parse args: %v", err)}, err
	}
	tenantID, err := enterpriseTenantID(ctx)
	if err != nil {
		return &types.ToolResult{Success: false, Error: err.Error()}, err
	}
	if t.db == nil {
		return &types.ToolResult{Success: false, Error: "database is unavailable"},
			fmt.Errorf("database is unavailable")
	}
	windowDays := input.DaysOverdue
	if windowDays < 1 {
		windowDays = 3
	}
	if windowDays > 30 {
		windowDays = 30
	}
	now := t.now()
	cutoff := now.AddDate(0, 0, -windowDays)
	_, dayEnd := enterpriseDayBounds(now)

	sql := enterpriseFollowupOverdueSQL
	sqlArgs := []any{tenantID, cutoff, cutoff, dayEnd}
	sql, sqlArgs = enterpriseOwnerClause(sql, "owner_id", input.OwnerID, sqlArgs)
	sql += " ORDER BY COALESCE(last_followed_at, created_at) ASC, id ASC LIMIT ?"
	sqlArgs = append(sqlArgs, enterpriseClampLimit(input.Limit))

	var rows []EnterpriseFollowupRow
	if err := enterpriseQueryRows(t.db, ctx, &rows, sql, sqlArgs...); err != nil {
		return &types.ToolResult{Success: false, Error: fmt.Sprintf("failed to list overdue customers: %v", err)}, err
	}
	for i := range rows {
		rows[i].DaysOverdue = enterpriseFollowupDaysOverdue(rows[i], now, windowDays)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "<overdue_customers total=\"%d\" days_overdue=\"%d\" source=\"customers\">\n", len(rows), windowDays)
	for _, r := range rows {
		fmt.Fprintf(&b, "<customer id=\"%s\" name=\"%s\" stage=\"%s\" owner_id=\"%s\" days_overdue=\"%d\"",
			xmlEscape(r.ID), xmlEscape(r.Name), xmlEscape(r.Stage), xmlEscape(r.OwnerID), r.DaysOverdue)
		if r.LastFollowedAt != nil {
			fmt.Fprintf(&b, " last_followed_at=\"%s\"", r.LastFollowedAt.Format("2006-01-02"))
		}
		if r.NextFollowAt != nil {
			fmt.Fprintf(&b, " next_follow_at=\"%s\"", r.NextFollowAt.Format("2006-01-02"))
		}
		b.WriteString(" />\n")
	}
	b.WriteString("</overdue_customers>")

	return &types.ToolResult{
		Success: true,
		Output:  b.String(),
		Data: map[string]interface{}{
			"display_type": ToolSalesFollowupOverdue,
			"source":       "customers",
			"tenant_id":    tenantID,
			"days_overdue": windowDays,
			"customers":    rows,
			"total":        len(rows),
		},
	}, nil
}
