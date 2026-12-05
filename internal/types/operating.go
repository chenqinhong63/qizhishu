package types

import "time"

const (
	GapStatusOpen     = "open"
	GapStatusDrafted  = "drafted"
	GapStatusAssigned = "assigned"
	GapStatusIgnored  = "ignored"
)

// KnowledgeGap is one clustered fallback question and its handling state.
type KnowledgeGap struct {
	QuestionKey    string    `json:"question_key"`
	Question       string    `json:"question"`
	Count          int64     `json:"count"`
	LastAskedAt    time.Time `json:"last_asked_at"`
	SessionID      string    `json:"session_id"`
	MessageID      string    `json:"message_id"`
	Status         string    `json:"status"`
	ContributionID string    `json:"contribution_id"`
	Assignee       string    `json:"assignee"`
}

// DailyReportSettings is the tenant's WeCom or Feishu boss report.
type DailyReportSettings struct {
	TenantID        uint64    `json:"-" gorm:"primaryKey"`
	Enabled         bool      `json:"enabled"`
	ChannelID       string    `json:"channel_id"`
	RecipientUserID string    `json:"recipient_user_id"`
	ChatID          string    `json:"chat_id"`
	ChatType        string    `json:"chat_type"`
	LastSentDate    string    `json:"last_sent_date"`
	LastError       string    `json:"last_error"`
	UpdatedBy       string    `json:"-"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (DailyReportSettings) TableName() string { return "daily_report_settings" }

// DailyReportPreview is yesterday's numbers before they are sent.
type DailyReportPreview struct {
	Date           string   `json:"date"`
	Questions      int64    `json:"questions"`
	FallbackCount  int64    `json:"fallback_count"`
	TopQuestions   []string `json:"top_questions"`
	OverdueActions int64    `json:"overdue_actions"`
	FailedRuns     int64    `json:"failed_runs"`
	Text           string   `json:"text"`
}

// MeetingActionBoardItem is one action item with its meeting context.
type MeetingActionBoardItem struct {
	ID             string    `json:"id"`
	MeetingID      string    `json:"meeting_id"`
	MeetingTitle   string    `json:"meeting_title"`
	DepartmentName string    `json:"department_name"`
	Title          string    `json:"title"`
	AssigneeName   string    `json:"assignee_name"`
	AssigneeUserID string    `json:"assignee_user_id"`
	DueDate        *DateOnly `json:"due_date"`
	Status         string    `json:"status"`
	Overdue        bool      `json:"overdue"`
}

// SessionLead is contact information a visitor left with a session.
type SessionLead struct {
	ID        string    `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID  uint64    `json:"-"`
	SessionID string    `json:"session_id"`
	ChannelID string    `json:"channel_id"`
	Name      string    `json:"name"`
	Phone     string    `json:"phone"`
	Company   string    `json:"company"`
	CreatedAt time.Time `json:"created_at"`
}

func (SessionLead) TableName() string { return "session_leads" }

// MeetingActionBoardFilter selects the tenant action board.
type MeetingActionBoardFilter struct {
	Assignee   string `form:"assignee"`
	Department string `form:"department"`
	Status     string `form:"status"`
	Overdue    bool   `form:"overdue"`
	Page       int    `form:"page"`
	PageSize   int    `form:"page_size"`
}
