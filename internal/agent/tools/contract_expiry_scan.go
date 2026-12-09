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

var contractExpiryScanTool = BaseTool{
	name: ToolContractExpiryScan,
	description: "Scan active contracts expiring inside a window, so the agent can draft " +
		"expiry reminders from database facts. Each row carries days_until_expiry " +
		"and, on the exact day, the reminder stage T-30 / T-7 / T-1. Read-only: " +
		"fixed SELECT, tenant-scoped, no writes.",
	schema: utils.GenerateSchema[ContractExpiryScanInput](),
}

// ContractExpiryScanInput defines the input parameters for
// contract_expiry_scan.
type ContractExpiryScanInput struct {
	WithinDays int    `json:"within_days,omitempty" jsonschema:"Contracts expiring within this many days are listed (default 30, 1-90)"`
	OwnerID    string `json:"owner_id,omitempty" jsonschema:"Optional owner user ID; when set, only that owner's contracts are listed"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Max rows to return (default 20, max 100)"`
}

// ContractExpiryScanTool lists contracts expiring soon for the caller's tenant.
type ContractExpiryScanTool struct {
	BaseTool
	db  *gorm.DB
	now func() time.Time
}

// NewContractExpiryScanTool creates a new contract_expiry_scan tool.
func NewContractExpiryScanTool(db *gorm.DB) *ContractExpiryScanTool {
	return &ContractExpiryScanTool{
		BaseTool: contractExpiryScanTool,
		db:       db,
		now:      time.Now,
	}
}

// Execute returns the active contracts expiring inside the window.
func (t *ContractExpiryScanTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	var input ContractExpiryScanInput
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
	withinDays := input.WithinDays
	if withinDays < 1 {
		withinDays = 30
	}
	if withinDays > 90 {
		withinDays = 90
	}
	now := t.now()
	today, _ := enterpriseDayBounds(now)
	from := types.NewDateOnly(today).String()
	to := types.NewDateOnly(today.AddDate(0, 0, withinDays)).String()

	sql := enterpriseContractExpirySQL
	sqlArgs := []any{tenantID, from, to}
	sql, sqlArgs = enterpriseOwnerClause(sql, "owner_id", input.OwnerID, sqlArgs)
	sql += " ORDER BY end_date ASC, id ASC LIMIT ?"
	sqlArgs = append(sqlArgs, enterpriseClampLimit(input.Limit))

	var rows []EnterpriseContractRow
	if err := enterpriseQueryRows(t.db, ctx, &rows, sql, sqlArgs...); err != nil {
		return &types.ToolResult{Success: false, Error: fmt.Sprintf("failed to scan expiring contracts: %v", err)}, err
	}
	for i := range rows {
		rows[i].DaysUntilExpiry = types.ContractDaysUntilExpiry(rows[i].EndDate, now)
		if stage, ok := types.ContractReminderStage(rows[i].EndDate, now); ok {
			rows[i].ReminderStage = stage
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "<expiring_contracts total=\"%d\" within_days=\"%d\" source=\"contracts\">\n", len(rows), withinDays)
	for _, r := range rows {
		fmt.Fprintf(&b, "<contract id=\"%s\" name=\"%s\" counterparty=\"%s\" end_date=\"%s\" days_until_expiry=\"%d\" owner_id=\"%s\"",
			xmlEscape(r.ID), xmlEscape(r.Name), xmlEscape(r.Counterparty), r.EndDate.String(), r.DaysUntilExpiry, xmlEscape(r.OwnerID))
		if r.ReminderStage != "" {
			fmt.Fprintf(&b, " reminder_stage=\"%s\"", r.ReminderStage)
		}
		if r.Amount != nil {
			fmt.Fprintf(&b, " amount=\"%.2f\"", *r.Amount)
		}
		b.WriteString(" />\n")
	}
	b.WriteString("</expiring_contracts>")

	return &types.ToolResult{
		Success: true,
		Output:  b.String(),
		Data: map[string]interface{}{
			"display_type": ToolContractExpiryScan,
			"source":       "contracts",
			"tenant_id":    tenantID,
			"within_days":  withinDays,
			"contracts":    rows,
			"total":        len(rows),
		},
	}, nil
}
