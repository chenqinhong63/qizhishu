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

var salesPipelineSummaryTool = BaseTool{
	name: ToolSalesPipelineSummary,
	description: "Summarise the sales pipeline per stage — counts and amounts, computed " +
		"by the database — so the agent can quote pipeline numbers from database " +
		"facts. Read-only: fixed SELECT with GROUP BY, tenant-scoped, no writes.",
	schema: utils.GenerateSchema[SalesPipelineSummaryInput](),
}

// SalesPipelineSummaryInput defines the input parameters for
// sales_pipeline_summary.
type SalesPipelineSummaryInput struct {
	OwnerID string `json:"owner_id,omitempty" jsonschema:"Optional owner user ID; when set, only that owner's customers are aggregated"`
}

// SalesPipelineSummaryTool aggregates the pipeline per stage for the
// caller's tenant.
type SalesPipelineSummaryTool struct {
	BaseTool
	db  *gorm.DB
	now func() time.Time
}

// NewSalesPipelineSummaryTool creates a new sales_pipeline_summary tool.
func NewSalesPipelineSummaryTool(db *gorm.DB) *SalesPipelineSummaryTool {
	return &SalesPipelineSummaryTool{
		BaseTool: salesPipelineSummaryTool,
		db:       db,
		now:      time.Now,
	}
}

// Execute returns per-stage counts and amounts, plus tenant totals.
func (t *SalesPipelineSummaryTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	var input SalesPipelineSummaryInput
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

	sql := enterprisePipelineSummarySQL
	sqlArgs := []any{tenantID}
	sql, sqlArgs = enterpriseOwnerClause(sql, "owner_id", input.OwnerID, sqlArgs)
	sql += " GROUP BY stage ORDER BY stage ASC"

	var stages []EnterprisePipelineStage
	if err := enterpriseQueryRows(t.db, ctx, &stages, sql, sqlArgs...); err != nil {
		return &types.ToolResult{Success: false, Error: fmt.Sprintf("failed to summarise pipeline: %v", err)}, err
	}
	summary := EnterprisePipelineSummary{ByStage: stages}
	for _, s := range stages {
		summary.TotalCount += s.Count
		summary.TotalAmount += s.Amount
		if s.Stage == string(types.CustomerStageWon) {
			summary.WonCount = s.Count
			summary.WonAmount = s.Amount
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "<pipeline_summary total_count=\"%d\" total_amount=\"%.2f\" won_count=\"%d\" won_amount=\"%.2f\" source=\"customers\">\n",
		summary.TotalCount, summary.TotalAmount, summary.WonCount, summary.WonAmount)
	for _, s := range stages {
		fmt.Fprintf(&b, "<stage name=\"%s\" count=\"%d\" amount=\"%.2f\" />\n",
			xmlEscape(s.Stage), s.Count, s.Amount)
	}
	b.WriteString("</pipeline_summary>")

	return &types.ToolResult{
		Success: true,
		Output:  b.String(),
		Data: map[string]interface{}{
			"display_type": ToolSalesPipelineSummary,
			"source":       "customers",
			"tenant_id":    tenantID,
			"summary":      summary,
			"total":        summary.TotalCount,
		},
	}, nil
}
