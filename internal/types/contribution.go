package types

import (
	"errors"
	"time"
)

// Contributions: content an employee proposes for the knowledge base. Nothing
// reaches the knowledge base until an administrator approves it.
//
// Tables: migrations/versioned/000140_contributions.up.sql (and the SQLite
// counterpart 000055).

// ContributionStatus is the review state of a contribution.
type ContributionStatus string

const (
	// ContributionStatusPending waits for a reviewer.
	ContributionStatusPending ContributionStatus = "pending"
	// ContributionStatusApproved was accepted; KnowledgeID points at the
	// document that was created from it.
	ContributionStatusApproved ContributionStatus = "approved"
	// ContributionStatusRejected was declined by a reviewer.
	ContributionStatusRejected ContributionStatus = "rejected"
	// ContributionStatusWithdrawn was taken back by its submitter.
	ContributionStatusWithdrawn ContributionStatus = "withdrawn"
)

// IsValid reports whether s is one of the defined states.
func (s ContributionStatus) IsValid() bool {
	switch s {
	case ContributionStatusPending, ContributionStatusApproved,
		ContributionStatusRejected, ContributionStatusWithdrawn:
		return true
	}
	return false
}

const (
	// ContributionKnowledgeChannel is the knowledges.channel of a document that
	// was created from an approved contribution.
	ContributionKnowledgeChannel = "contribution"
	// ContributionKnowledgeSourceType marks such a document in custom metadata.
	ContributionKnowledgeSourceType = "contribution"

	// ContributionTitleMaxRunes and ContributionContentMaxRunes bound a
	// submission. The content limit is well below the manual-knowledge limit.
	ContributionTitleMaxRunes   = 200
	ContributionContentMaxRunes = 20000
	// ContributionReviewNoteMaxRunes bounds a rejection note.
	ContributionReviewNoteMaxRunes = 1000
	// ContributionMaxPendingPerUser caps how many submissions one person can
	// have waiting at the same time.
	ContributionMaxPendingPerUser = 20
	// ContributionApprovalStaleAfter is how long an approval may stay
	// unfinished before another reviewer can take it over (the first one
	// crashed between claiming and creating the document).
	ContributionApprovalStaleAfter = 2 * time.Minute
)

// Contribution is one submission.
type Contribution struct {
	ID              string             `json:"id"                gorm:"type:varchar(36);primaryKey"`
	TenantID        uint64             `json:"tenant_id"         gorm:"not null"`
	SubmitterID     string             `json:"submitter_id"      gorm:"type:varchar(36);not null"`
	SubmitterName   string             `json:"submitter_name"    gorm:"type:varchar(128);not null"`
	Title           string             `json:"title"             gorm:"type:varchar(255);not null"`
	Content         string             `json:"content"           gorm:"type:text;not null"`
	ContentHash     string             `json:"-"                 gorm:"type:varchar(64);not null"`
	SourceSessionID string             `json:"source_session_id" gorm:"type:varchar(36);not null"`
	SourceMessageID string             `json:"source_message_id" gorm:"type:varchar(36);not null"`
	Status          ContributionStatus `json:"status"            gorm:"type:varchar(16);not null"`
	ReviewerID      string             `json:"reviewer_id"       gorm:"type:varchar(36);not null"`
	ReviewNote      string             `json:"review_note"       gorm:"type:text;not null"`
	TargetKBID      string             `json:"target_kb_id"      gorm:"column:target_kb_id;type:varchar(36);not null"`
	KnowledgeID     string             `json:"knowledge_id"      gorm:"type:varchar(36);not null"`
	ReviewedAt      *time.Time         `json:"reviewed_at"`
	CreatedAt       time.Time          `json:"created_at"`
	UpdatedAt       time.Time          `json:"updated_at"`
}

// TableName binds the model to its table.
func (Contribution) TableName() string { return "contributions" }

// ContributionSettings is the per-workspace configuration.
type ContributionSettings struct {
	TenantID   uint64    `json:"tenant_id"    gorm:"primaryKey"`
	TargetKBID string    `json:"target_kb_id" gorm:"column:target_kb_id;type:varchar(36);not null"`
	UpdatedBy  string    `json:"updated_by"   gorm:"type:varchar(36);not null"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// TableName binds the model to its table.
func (ContributionSettings) TableName() string { return "contribution_settings" }

// SubmitContributionRequest is the body of a submission.
type SubmitContributionRequest struct {
	Title           string `json:"title"`
	Content         string `json:"content"`
	SourceSessionID string `json:"source_session_id"`
	SourceMessageID string `json:"source_message_id"`
	// SubmitterName is a display name supplied by a trusted in-process caller
	// (the chat bot commands) whose submitter is not a workspace user. It is
	// never read from a request body.
	SubmitterName string `json:"-"`
}

// ReviewContributionRequest carries the optional edits of an approval and the
// note of a rejection.
type ReviewContributionRequest struct {
	Title   string `json:"title"`
	Content string `json:"content"`
	Note    string `json:"note"`
}

// ContributionListFilter selects one page. Status empty means every state.
type ContributionListFilter struct {
	Status   ContributionStatus `form:"status"`
	Page     int                `form:"page"`
	PageSize int                `form:"page_size"`
}

// ContributionListResult is one page plus the unpaged total.
type ContributionListResult struct {
	Items    []*Contribution
	Total    int64
	Page     int
	PageSize int
}

// ContributionConfig is what the client needs to decide whether to show the
// submit action.
type ContributionConfig struct {
	TargetKBID    string `json:"target_kb_id"`
	TargetKBName  string `json:"target_kb_name"`
	Enabled       bool   `json:"enabled"`
	PendingCount  int64  `json:"pending_count,omitempty"`
	MaxPending    int    `json:"max_pending"`
	MaxContentLen int    `json:"max_content_length"`
}

var (
	// ErrContributionNotFound is returned for a missing contribution; one that
	// belongs to another workspace or person behaves the same.
	ErrContributionNotFound = errors.New("contribution not found")
	// ErrContributionInvalidState is returned when the current status does not
	// allow the requested transition.
	ErrContributionInvalidState = errors.New("the contribution is no longer pending")
	// ErrContributionInvalidInput is returned for an empty or oversized body.
	ErrContributionInvalidInput = errors.New("invalid contribution")
	// ErrContributionDisabled is returned when no target knowledge base has
	// been configured, so submissions have nowhere to go.
	ErrContributionDisabled = errors.New("contributions are not enabled for this workspace")
	// ErrContributionTooManyPending is returned when the submitter has reached
	// ContributionMaxPendingPerUser.
	ErrContributionTooManyPending = errors.New("too many contributions are waiting for review")
	// ErrContributionDuplicate is returned when the same content is already
	// waiting for review from the same person.
	ErrContributionDuplicate = errors.New("this content is already waiting for review")
)
