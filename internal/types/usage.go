package types

import "time"

// ModelUsageEvent is one metered model call.
type ModelUsageEvent struct {
	ID               string    `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID         uint64    `json:"tenant_id" gorm:"not null;index:idx_model_usage_events_tenant_time,priority:1"`
	SessionID        string    `json:"session_id" gorm:"type:varchar(36);not null;default:''"`
	Model            string    `json:"model" gorm:"type:varchar(128);not null;default:''"`
	Kind             string    `json:"kind" gorm:"type:varchar(32);not null;default:'chat'"`
	Purpose          string    `json:"purpose" gorm:"type:varchar(64);not null;default:''"`
	PromptTokens     int       `json:"prompt_tokens"`
	CompletionTokens int       `json:"completion_tokens"`
	TotalTokens      int       `json:"total_tokens"`
	Estimated        bool      `json:"estimated"`
	CreatedAt        time.Time `json:"created_at" gorm:"index:idx_model_usage_events_tenant_time,priority:2"`
}

func (ModelUsageEvent) TableName() string { return "model_usage_events" }

// UsagePrice is the tenant price of one model, per million tokens.
type UsagePrice struct {
	TenantID         uint64    `json:"tenant_id" gorm:"primaryKey"`
	Model            string    `json:"model" gorm:"type:varchar(128);primaryKey"`
	InputPerMillion  float64   `json:"input_per_million"`
	OutputPerMillion float64   `json:"output_per_million"`
	UpdatedAt        time.Time `json:"updated_at"`
}

func (UsagePrice) TableName() string { return "usage_prices" }

// UsageModelRow is one model's metered calls in the selected window.
type UsageModelRow struct {
	Model            string   `json:"model"`
	Kind             string   `json:"kind"`
	Calls            int64    `json:"calls"`
	PromptTokens     int64    `json:"prompt_tokens"`
	CompletionTokens int64    `json:"completion_tokens"`
	TotalTokens      int64    `json:"total_tokens"`
	EstimatedCalls   int64    `json:"estimated_calls"`
	Cost             *float64 `json:"cost"`
}

// UsageDailyRow is one day's metered calls.
type UsageDailyRow struct {
	Date        string `json:"date"`
	Calls       int64  `json:"calls"`
	TotalTokens int64  `json:"total_tokens"`
}

// UsageSnapshot is the admin cost summary.
type UsageSnapshot struct {
	Days               int             `json:"days"`
	Questions          int64           `json:"questions"`
	Calls              int64           `json:"calls"`
	PromptTokens       int64           `json:"prompt_tokens"`
	CompletionTokens   int64           `json:"completion_tokens"`
	TotalTokens        int64           `json:"total_tokens"`
	EstimatedCalls     int64           `json:"estimated_calls"`
	PricedCost         *float64        `json:"priced_cost"`
	UnpricedTokens     int64           `json:"unpriced_tokens"`
	AnswerPromptTokens int64           `json:"answer_prompt_tokens"`
	AnswerCompletionTokens int64       `json:"answer_completion_tokens"`
	AnswerTotalTokens  int64           `json:"answer_total_tokens"`
	Models             []UsageModelRow `json:"models"`
	Daily              []UsageDailyRow `json:"daily"`
	Prices             []UsagePrice    `json:"prices"`
}
