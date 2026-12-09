package types

// Employee-onboarding domain model: one row is one item on one new
// employee's onboarding checklist. A new employee's checklist is built
// from the single generic template (DefaultOnboardingChecklistTemplate)
// by CreateOnboardingChecklist; single items can also be added by hand.
//
// Table: migrations/versioned/000141_enterprise_mvp.up.sql
// (onboarding_tasks). No foreign keys: employee_name and owner_id are
// logical references only. Every query must be scoped by TenantID.
//
// The scan job (TASK-C3, not this task) finds items from these fields
// alone: an undone item whose due_date has passed is overdue, and an
// undone item whose join_date is within 3 days is a missing-material
// reminder. See IsOverdueAt / NeedsMaterialReminderAt.

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	// ErrOnboardingTaskNotFound is returned when a task does not exist in
	// the caller's tenant. A task of another tenant answers exactly the
	// same way, so cross-tenant existence is never revealed.
	ErrOnboardingTaskNotFound = errors.New("onboarding task not found")
	// ErrOnboardingInvalidInput is returned for bad request data.
	ErrOnboardingInvalidInput = errors.New("invalid onboarding task input")
)

// Audit actions for the onboarding module, in the same package as the
// other AuditAction constants (internal/types/audit_log.go). Kept here
// so this module does not need to edit that shared file.
const (
	AuditActionOnboardingTaskCreated      AuditAction = "onboarding_task.created"
	AuditActionOnboardingTaskUpdated      AuditAction = "onboarding_task.updated"
	AuditActionOnboardingTaskDeleted      AuditAction = "onboarding_task.deleted"
	AuditActionOnboardingChecklistCreated AuditAction = "onboarding_checklist.created"
)

// OnboardingTask is one checklist item for one new employee.
type OnboardingTask struct {
	ID           string     `json:"id"           gorm:"type:varchar(36);primaryKey"`
	TenantID     uint64     `json:"-"            gorm:"not null"`
	EmployeeName string     `json:"employee_name" gorm:"type:varchar(128);not null"`
	JoinDate     DateOnly   `json:"join_date"     gorm:"type:date"`
	Item         string     `json:"item"          gorm:"type:varchar(255);not null"`
	OwnerID      string     `json:"owner_id"      gorm:"type:varchar(36);not null;default:''"`
	Done         bool       `json:"done"          gorm:"not null;default:false"`
	DoneAt       *time.Time `json:"done_at,omitempty"`
	DueDate      DateOnly   `json:"due_date"      gorm:"type:date"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `json:"-" gorm:"index"`
}

// TableName pins the table name.
func (OnboardingTask) TableName() string { return "onboarding_tasks" }

// BeforeCreate assigns the id the NOT NULL columns expect.
func (t *OnboardingTask) BeforeCreate(_ *gorm.DB) error {
	if t.ID == "" {
		t.ID = uuid.NewString()
	}
	return nil
}

// IsOverdueAt reports whether the item is undone and its due date has
// passed (comparing calendar dates, so a due date of today is not
// overdue). Done items are never overdue.
func (t *OnboardingTask) IsOverdueAt(now time.Time) bool {
	if t == nil || t.Done || t.DueDate.IsZero() {
		return false
	}
	today := NewDateOnly(now)
	return t.DueDate.Time.Before(today.Time)
}

// NeedsMaterialReminderAt reports whether the item is undone and the
// employee joins within 3 days (today included): the "materials missing
// 3 days before joining" scan rule. Done items never need a reminder.
func (t *OnboardingTask) NeedsMaterialReminderAt(now time.Time) bool {
	if t == nil || t.Done || t.JoinDate.IsZero() {
		return false
	}
	today := NewDateOnly(now)
	join := t.JoinDate.Time
	if join.Before(today.Time) {
		return false
	}
	return join.Sub(today.Time) <= 3*24*time.Hour
}

// ---------------------------------------------------------------------------
// Generic checklist template (1 set, generic pilot — no boss-specific data)
// ---------------------------------------------------------------------------

// OnboardingTemplateItem is one row of the generic checklist template.
// DueOffsetDays is relative to the employee's join date: negative means
// "due that many days before joining" (materials), 0 means "due on the
// joining day", positive means "due that many days after joining".
type OnboardingTemplateItem struct {
	Item          string
	DueOffsetDays int
}

// DefaultOnboardingChecklistTemplate is the single generic onboarding
// checklist. Materials are due 3 days before joining so the C3 scan can
// remind HR in time; the rest is due on the joining day, except the
// induction training, which is due within the first week.
var DefaultOnboardingChecklistTemplate = []OnboardingTemplateItem{
	{Item: "提交身份证复印件", DueOffsetDays: -3},
	{Item: "签署劳动合同", DueOffsetDays: 0},
	{Item: "登记银行卡信息", DueOffsetDays: 0},
	{Item: "登记紧急联系人", DueOffsetDays: 0},
	{Item: "开通企知枢账号", DueOffsetDays: 0},
	{Item: "领取办公设备", DueOffsetDays: 0},
	{Item: "开通考勤打卡", DueOffsetDays: 0},
	{Item: "完成入职培训", DueOffsetDays: 7},
}

// ---------------------------------------------------------------------------
// Requests / filters / results
// ---------------------------------------------------------------------------

// CreateOnboardingTaskRequest creates one checklist item by hand.
type CreateOnboardingTaskRequest struct {
	EmployeeName string   `json:"employee_name"`
	JoinDate     DateOnly `json:"join_date"`
	Item         string   `json:"item"`
	OwnerID      string   `json:"owner_id"`
	DueDate      DateOnly `json:"due_date"`
}

// Validate checks the request at the boundary; the server stays the
// authority and re-checks the same rules.
func (r *CreateOnboardingTaskRequest) Validate() error {
	if r == nil {
		return fmt.Errorf("%w: request body is required", ErrOnboardingInvalidInput)
	}
	if strings.TrimSpace(r.EmployeeName) == "" {
		return fmt.Errorf("%w: employee_name is required", ErrOnboardingInvalidInput)
	}
	if utf8.RuneCountInString(r.EmployeeName) > 128 {
		return fmt.Errorf("%w: employee_name is too long", ErrOnboardingInvalidInput)
	}
	if strings.TrimSpace(r.Item) == "" {
		return fmt.Errorf("%w: item is required", ErrOnboardingInvalidInput)
	}
	if utf8.RuneCountInString(r.Item) > 255 {
		return fmt.Errorf("%w: item is too long", ErrOnboardingInvalidInput)
	}
	return nil
}

// CreateOnboardingChecklistRequest builds a whole checklist for one new
// employee from DefaultOnboardingChecklistTemplate. OwnerID is the HR /
// admin responsible for the checklist; when empty the caller becomes
// the owner.
type CreateOnboardingChecklistRequest struct {
	EmployeeName string   `json:"employee_name"`
	JoinDate     DateOnly `json:"join_date"`
	OwnerID      string   `json:"owner_id"`
}

// Validate checks the request at the boundary.
func (r *CreateOnboardingChecklistRequest) Validate() error {
	if r == nil {
		return fmt.Errorf("%w: request body is required", ErrOnboardingInvalidInput)
	}
	if strings.TrimSpace(r.EmployeeName) == "" {
		return fmt.Errorf("%w: employee_name is required", ErrOnboardingInvalidInput)
	}
	if utf8.RuneCountInString(r.EmployeeName) > 128 {
		return fmt.Errorf("%w: employee_name is too long", ErrOnboardingInvalidInput)
	}
	if r.JoinDate.IsZero() {
		return fmt.Errorf("%w: join_date is required", ErrOnboardingInvalidInput)
	}
	return nil
}

// UpdateOnboardingTaskRequest edits one item. Nil pointers mean "leave
// unchanged"; Done is set through SetOnboardingTaskDone, not here.
type UpdateOnboardingTaskRequest struct {
	EmployeeName *string   `json:"employee_name"`
	JoinDate     *DateOnly `json:"join_date"`
	Item         *string   `json:"item"`
	OwnerID      *string   `json:"owner_id"`
	DueDate      *DateOnly `json:"due_date"`
}

// Validate checks the fields that are present.
func (r *UpdateOnboardingTaskRequest) Validate() error {
	if r == nil {
		return fmt.Errorf("%w: request body is required", ErrOnboardingInvalidInput)
	}
	if r.EmployeeName != nil && strings.TrimSpace(*r.EmployeeName) == "" {
		return fmt.Errorf("%w: employee_name must not be empty", ErrOnboardingInvalidInput)
	}
	if r.EmployeeName != nil && utf8.RuneCountInString(*r.EmployeeName) > 128 {
		return fmt.Errorf("%w: employee_name is too long", ErrOnboardingInvalidInput)
	}
	if r.Item != nil && strings.TrimSpace(*r.Item) == "" {
		return fmt.Errorf("%w: item must not be empty", ErrOnboardingInvalidInput)
	}
	if r.Item != nil && utf8.RuneCountInString(*r.Item) > 255 {
		return fmt.Errorf("%w: item is too long", ErrOnboardingInvalidInput)
	}
	return nil
}

// OnboardingTaskListFilter scopes a list query. Empty strings mean "no
// filter". Done is a pointer so "not done" can be told apart from "no
// filter". Overdue selects undone items whose due date has passed.
type OnboardingTaskListFilter struct {
	Keyword      string `json:"keyword"`
	EmployeeName string `json:"employee_name"`
	Done         *bool  `json:"done"`
	Overdue      bool   `json:"overdue"`
	OwnerID      string `json:"owner_id"`
	JoinDateFrom string `json:"join_date_from"`
	JoinDateTo   string `json:"join_date_to"`
	Page         int    `json:"page"`
	PageSize     int    `json:"page_size"`
}

// OnboardingTaskListResult is one page of tasks plus the unpaged total.
type OnboardingTaskListResult struct {
	Items    []*OnboardingTask `json:"items"`
	Total    int64             `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
}

// OnboardingTaskSummary counts a single employee's checklist: how many
// items, how many done, how many overdue. Computed from the same rows
// the list returns, never invented.
type OnboardingTaskSummary struct {
	EmployeeName string `json:"employee_name"`
	Total        int    `json:"total"`
	DoneCount    int    `json:"done_count"`
	OverdueCount int    `json:"overdue_count"`
}

// SummarizeOnboardingTasks groups tasks by employee name and counts
// done / overdue items per employee with the given "now".
func SummarizeOnboardingTasks(tasks []*OnboardingTask, now time.Time) []*OnboardingTaskSummary {
	byEmployee := map[string]*OnboardingTaskSummary{}
	order := []string{}
	for _, t := range tasks {
		if t == nil {
			continue
		}
		s, ok := byEmployee[t.EmployeeName]
		if !ok {
			s = &OnboardingTaskSummary{EmployeeName: t.EmployeeName}
			byEmployee[t.EmployeeName] = s
			order = append(order, t.EmployeeName)
		}
		s.Total++
		if t.Done {
			s.DoneCount++
		} else if t.IsOverdueAt(now) {
			s.OverdueCount++
		}
	}
	out := make([]*OnboardingTaskSummary, 0, len(order))
	for _, name := range order {
		out = append(out, byEmployee[name])
	}
	return out
}
