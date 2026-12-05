package types

import "time"

// OverviewSnapshot is the admin operating summary for one time window.
type OverviewSnapshot struct {
	Days              int                    `json:"days"`
	KnowledgeBases    int64                  `json:"knowledge_bases"`
	Documents         int64                  `json:"documents"`
	Chunks            int64                  `json:"chunks"`
	Questions         int64                  `json:"questions"`
	Sessions          int64                  `json:"sessions"`
	ActiveUsers       int64                  `json:"active_users"`
	FallbackAnswers   int64                  `json:"fallback_answers"`
	FallbackRate      *float64               `json:"fallback_rate"`
	CitedAnswers      int64                  `json:"cited_answers"`
	CitedRate         *float64               `json:"cited_rate"`
	OverdueActions    int64                  `json:"overdue_actions"`
	DailyQuestions    []OverviewDailyCount   `json:"daily_questions"`
	SourceShares      []OverviewSourceShare  `json:"source_shares"`
	FallbackNote      string                 `json:"fallback_note"`
}

// OverviewDailyCount is one day's completed assistant answers.
type OverviewDailyCount struct {
	Date      string `json:"date"`
	Questions int64  `json:"questions"`
}

// OverviewSourceShare is one origin bucket of sessions that had an answer in the window.
type OverviewSourceShare struct {
	Source   string `json:"source"`
	Sessions int64  `json:"sessions"`
}

// ChannelOperatingStats is the 7-day operating view of one IM channel.
type ChannelOperatingStats struct {
	ChannelID     string     `json:"channel_id"`
	EverUsed      bool       `json:"ever_used"`
	Sessions7d    *int64     `json:"sessions_7d"`
	ActiveUsers7d *int64     `json:"active_users_7d"`
	FallbackRate  *float64   `json:"fallback_rate"`
	LastActiveAt  *time.Time `json:"last_active_at"`
	Health        string     `json:"health"`
}

const (
	ChannelHealthNormal   = "normal"
	ChannelHealthIdle     = "idle"
	ChannelHealthDisabled = "disabled"
)
