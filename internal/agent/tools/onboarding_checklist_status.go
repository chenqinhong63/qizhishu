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

var onboardingChecklistStatusTool = BaseTool{
	name: ToolOnboardingChecklistStatus,
	description: "Report onboarding checklist status per employee, so the agent can draft " +
		"materials reminders from database facts. Each employee carries total / done / " +
		"pending / overdue counts; overdue means an undone item whose due date has " +
		"passed. Read-only: fixed SELECT, tenant-scoped, no writes.",
	schema: utils.GenerateSchema[OnboardingChecklistStatusInput](),
}

// OnboardingChecklistStatusInput defines the input parameters for
// onboarding_checklist_status.
type OnboardingChecklistStatusInput struct {
	EmployeeName   string `json:"employee_name,omitempty" jsonschema:"Optional exact employee name; when set, only that employee is reported"`
	OverdueOnly    bool   `json:"overdue_only,omitempty" jsonschema:"When true, only employees with at least one overdue item are reported"`
	JoinWithinDays int    `json:"join_within_days,omitempty" jsonschema:"When > 0, only employees joining within this many days are reported (0 means no filter)"`
	Limit          int    `json:"limit,omitempty" jsonschema:"Max checklist rows read before grouping (default 20, max 100)"`
}

// OnboardingChecklistStatusTool reports checklist status per employee for
// the caller's tenant.
type OnboardingChecklistStatusTool struct {
	BaseTool
	db  *gorm.DB
	now func() time.Time
}

// NewOnboardingChecklistStatusTool creates a new onboarding_checklist_status tool.
func NewOnboardingChecklistStatusTool(db *gorm.DB) *OnboardingChecklistStatusTool {
	return &OnboardingChecklistStatusTool{
		BaseTool: onboardingChecklistStatusTool,
		db:       db,
		now:      time.Now,
	}
}

// Execute returns one summary per employee, ordered by employee name.
func (t *OnboardingChecklistStatusTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	var input OnboardingChecklistStatusInput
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
	joinWithinDays := input.JoinWithinDays
	if joinWithinDays < 0 {
		joinWithinDays = 0
	}
	if joinWithinDays > 30 {
		joinWithinDays = 30
	}
	now := t.now()

	sql := enterpriseOnboardingSQL
	sqlArgs := []any{tenantID}
	if name := strings.TrimSpace(input.EmployeeName); name != "" {
		sql += " AND employee_name = ?"
		sqlArgs = append(sqlArgs, name)
	}
	sql += " ORDER BY employee_name ASC, due_date ASC, id ASC LIMIT ?"
	sqlArgs = append(sqlArgs, enterpriseClampLimit(input.Limit))

	var tasks []types.OnboardingTask
	if err := enterpriseQueryRows(t.db, ctx, &tasks, sql, sqlArgs...); err != nil {
		return &types.ToolResult{Success: false, Error: fmt.Sprintf("failed to list onboarding tasks: %v", err)}, err
	}

	summaries := make([]EnterpriseOnboardingSummary, 0)
	byName := map[string]int{}
	for _, task := range tasks {
		task := task
		idx, ok := byName[task.EmployeeName]
		if !ok {
			idx = len(summaries)
			byName[task.EmployeeName] = idx
			summaries = append(summaries, EnterpriseOnboardingSummary{
				EmployeeName: task.EmployeeName,
				JoinDate:     task.JoinDate,
			})
		}
		s := &summaries[idx]
		s.Total++
		item := EnterpriseOnboardingItem{Item: task.Item, DueDate: task.DueDate, Done: task.Done}
		if task.Done {
			s.Done++
		} else {
			s.Pending++
			if task.IsOverdueAt(now) {
				s.Overdue++
				item.Overdue = true
			}
		}
		s.Items = append(s.Items, item)
	}

	today, _ := enterpriseDayBounds(now)
	filtered := summaries[:0]
	for _, s := range summaries {
		if input.OverdueOnly && s.Overdue == 0 {
			continue
		}
		if joinWithinDays > 0 {
			join := s.JoinDate.Time
			if join.Before(today) || join.After(today.AddDate(0, 0, joinWithinDays)) {
				continue
			}
		}
		filtered = append(filtered, s)
	}
	summaries = filtered

	var b strings.Builder
	fmt.Fprintf(&b, "<onboarding_status total_employees=\"%d\" source=\"onboarding_tasks\">\n", len(summaries))
	for _, s := range summaries {
		fmt.Fprintf(&b, "<employee name=\"%s\" join_date=\"%s\" total=\"%d\" done=\"%d\" pending=\"%d\" overdue=\"%d\">\n",
			xmlEscape(s.EmployeeName), s.JoinDate.String(), s.Total, s.Done, s.Pending, s.Overdue)
		for _, item := range s.Items {
			fmt.Fprintf(&b, "<item due_date=\"%s\" done=\"%t\" overdue=\"%t\">%s</item>\n",
				item.DueDate.String(), item.Done, item.Overdue, xmlEscape(item.Item))
		}
		b.WriteString("</employee>\n")
	}
	b.WriteString("</onboarding_status>")

	return &types.ToolResult{
		Success: true,
		Output:  b.String(),
		Data: map[string]interface{}{
			"display_type": ToolOnboardingChecklistStatus,
			"source":       "onboarding_tasks",
			"tenant_id":    tenantID,
			"employees":    summaries,
			"total":        len(summaries),
		},
	}, nil
}
