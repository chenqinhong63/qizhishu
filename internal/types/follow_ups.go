// Follow-up record: enterprise management MVP (TASK-B2). A follow-up is a
// child resource of a customer, not a standalone module group: it lives
// under POST /api/v1/customers/:customerId/follow-ups, and writing one
// stamps the parent customer (last_followed_at / next_follow_at) in the
// same transaction (see internal/application/repository/follow_ups.go).
//
// Table: migrations/versioned/000141_enterprise_mvp.up.sql (follow_ups).
// Every query must be scoped by TenantID and CustomerID; a row owned by
// another tenant behaves exactly like a missing row
// (ErrFollowUpNotFound), so cross-tenant existence is never revealed.
// tenantID comes from the authenticated context, never from the request
// body.
//
// Contact rule (spec.md:22): a follow-up must carry BOTH a result AND a
// next follow-up date. The rule is enforced in the application layer, not
// by a CHECK constraint (there is no CHECK precedent in the repo); see
// FollowUp.CheckContact and CreateFollowUpRequest.Validate. A missing
// field is reported by name, so the caller knows exactly what to fill in.
package types

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// Errors
// ---------------------------------------------------------------------------

var (
	// ErrFollowUpNotFound covers a missing follow-up AND one owned by
	// another tenant (or under another customer in the same tenant).
	ErrFollowUpNotFound = errors.New("follow-up not found")
	// ErrFollowUpInvalidInput wraps every request validation failure (400).
	ErrFollowUpInvalidInput = errors.New("invalid follow-up input")
)

func followUpInvalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrFollowUpInvalidInput, fmt.Sprintf(format, args...))
}

// ---------------------------------------------------------------------------
// Audit actions (follow-up area; constants live here, not in audit_log.go,
// so the enterprise modules do not touch shared files).
// ---------------------------------------------------------------------------

const (
	AuditActionFollowUpCreated AuditAction = "follow_up.created"
	AuditActionFollowUpUpdated AuditAction = "follow_up.updated"
	AuditActionFollowUpDeleted AuditAction = "follow_up.deleted"
)

// ---------------------------------------------------------------------------
// Entity
// ---------------------------------------------------------------------------

const (
	// FollowUpMaxResultRunes bounds result (TEXT).
	FollowUpMaxResultRunes = 5000
	// FollowUpMaxNoteRunes bounds note (TEXT).
	FollowUpMaxNoteRunes = 2000
)

// FollowUp is one follow-up record on a customer.
type FollowUp struct {
	ID         string `json:"id"          gorm:"type:varchar(36);primaryKey"`
	TenantID   uint64 `json:"-"           gorm:"not null"`
	CustomerID string `json:"customer_id" gorm:"type:varchar(36);not null"`
	AuthorID   string `json:"author_id"   gorm:"type:varchar(36);not null"`
	Result     string `json:"result"      gorm:"type:text;not null"`
	// NextFollowAt is always set on create (both fields are required);
	// it is nil only for rows written before the rule changed.
	NextFollowAt *time.Time `json:"next_follow_at,omitempty"`
	Note         string     `json:"note"        gorm:"type:text;not null"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `json:"-" gorm:"index"`
}

// TableName pins the table name.
func (FollowUp) TableName() string { return "follow_ups" }

// BeforeCreate assigns the id.
func (f *FollowUp) BeforeCreate(_ *gorm.DB) error {
	if f.ID == "" {
		f.ID = uuid.NewString()
	}
	return nil
}

// CheckContact enforces the "result AND next follow-up date" rule on the
// merged row: both Result and NextFollowAt must be present, and a missing
// field is named in the error. Exported because the service checks it
// after merging an update onto the stored row.
func (f *FollowUp) CheckContact() error {
	if strings.TrimSpace(f.Result) == "" && f.NextFollowAt == nil {
		return followUpInvalid("result and next_follow_at are required")
	}
	if strings.TrimSpace(f.Result) == "" {
		return followUpInvalid("result is required")
	}
	if f.NextFollowAt == nil {
		return followUpInvalid("next_follow_at is required")
	}
	return nil
}

// ---------------------------------------------------------------------------
// Requests
// ---------------------------------------------------------------------------

// CreateFollowUpRequest is the body of
// POST /api/v1/customers/:customerId/follow-ups. Result and NextFollowAt
// are both required (spec.md:22): a follow-up is only a 30-second update
// when the outcome and the next step are recorded together.
type CreateFollowUpRequest struct {
	Result       string     `json:"result"`
	NextFollowAt *time.Time `json:"next_follow_at"`
	Note         string     `json:"note"`
}

// Validate trims text fields and rejects a missing result or a missing
// next date (naming the missing field) and over-long text. It mutates
// the receiver.
func (r *CreateFollowUpRequest) Validate() error {
	if r == nil {
		return followUpInvalid("request body is required")
	}
	r.Result = strings.TrimSpace(r.Result)
	r.Note = strings.TrimSpace(r.Note)
	if utf8.RuneCountInString(r.Result) > FollowUpMaxResultRunes {
		return followUpInvalid("result must be at most %d characters", FollowUpMaxResultRunes)
	}
	if utf8.RuneCountInString(r.Note) > FollowUpMaxNoteRunes {
		return followUpInvalid("note must be at most %d characters", FollowUpMaxNoteRunes)
	}
	if r.Result == "" && r.NextFollowAt == nil {
		return followUpInvalid("result and next_follow_at are required")
	}
	if r.Result == "" {
		return followUpInvalid("result is required")
	}
	if r.NextFollowAt == nil {
		return followUpInvalid("next_follow_at is required")
	}
	return nil
}

// UpdateFollowUpRequest is the body of
// PUT /api/v1/customers/:customerId/follow-ups/:id. Every field is
// optional; a nil pointer means "leave it alone". Set ClearNextFollowAt
// to clear the next date (a nil NextFollowAt alone cannot express that).
type UpdateFollowUpRequest struct {
	Result            *string    `json:"result"`
	NextFollowAt      *time.Time `json:"next_follow_at"`
	ClearNextFollowAt bool       `json:"clear_next_follow_at"`
	Note              *string    `json:"note"`
}

// Validate trims the set fields and rejects over-long text. It mutates
// the receiver. The "both required" rule is checked by the service after
// merging the request onto the stored row (CheckContact), because only
// the merged row knows the final state.
func (r *UpdateFollowUpRequest) Validate() error {
	if r == nil {
		return followUpInvalid("request body is required")
	}
	if r.Result != nil {
		*r.Result = strings.TrimSpace(*r.Result)
		if utf8.RuneCountInString(*r.Result) > FollowUpMaxResultRunes {
			return followUpInvalid("result must be at most %d characters", FollowUpMaxResultRunes)
		}
	}
	if r.Note != nil {
		*r.Note = strings.TrimSpace(*r.Note)
		if utf8.RuneCountInString(*r.Note) > FollowUpMaxNoteRunes {
			return followUpInvalid("note must be at most %d characters", FollowUpMaxNoteRunes)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// List filter
// ---------------------------------------------------------------------------

const (
	// FollowUpListDefaultPageSize is the page size when the client omits it.
	FollowUpListDefaultPageSize = 20
	// FollowUpListMaxPageSize caps page_size (same cap as the list endpoints).
	FollowUpListMaxPageSize = 100
)

// FollowUpListFilter is the query of
// GET /api/v1/customers/:customerId/follow-ups.
type FollowUpListFilter struct {
	Page     int    `form:"page"      json:"page"`
	PageSize int    `form:"page_size" json:"page_size"`
	AuthorID string `form:"author_id" json:"author_id"`
}

// Validate trims text fields and applies page defaults. It mutates the
// receiver.
func (f *FollowUpListFilter) Validate() error {
	f.AuthorID = strings.TrimSpace(f.AuthorID)
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize < 1 {
		f.PageSize = FollowUpListDefaultPageSize
	}
	if f.PageSize > FollowUpListMaxPageSize {
		f.PageSize = FollowUpListMaxPageSize
	}
	return nil
}

// Offset is the SQL offset of the current page.
func (f *FollowUpListFilter) Offset() int {
	page := f.Page
	if page < 1 {
		page = 1
	}
	return (page - 1) * f.Limit()
}

// Limit is the SQL page size after defaulting and clamping.
func (f *FollowUpListFilter) Limit() int {
	switch {
	case f.PageSize < 1:
		return FollowUpListDefaultPageSize
	case f.PageSize > FollowUpListMaxPageSize:
		return FollowUpListMaxPageSize
	}
	return f.PageSize
}

// FollowUpListItem is one row of the list view.
type FollowUpListItem struct {
	ID           string     `json:"id"`
	CustomerID   string     `json:"customer_id"`
	AuthorID     string     `json:"author_id"`
	Result       string     `json:"result"`
	NextFollowAt *time.Time `json:"next_follow_at,omitempty"`
	Note         string     `json:"note"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// FollowUpListResult is the paged answer of the list API.
type FollowUpListResult struct {
	Items    []*FollowUpListItem `json:"items"`
	Total    int64               `json:"total"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"page_size"`
}
