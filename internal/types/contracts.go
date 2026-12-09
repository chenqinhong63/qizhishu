package types

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Contracts are the enterprise MVP contract ledger (TASK-B3). Field
// shapes follow migrations/versioned/000141_enterprise_mvp.up.sql:
// tenant_id BIGINT, ids VARCHAR(36), amount NUMERIC(18,2), dates DATE,
// status VARCHAR(32) validated in the application layer (no PG enum).

// ContractStatus is the ledger state of a contract. Only "active"
// contracts are counted as running; the other three are terminal states
// the owner sets by hand (no automatic transition in the MVP).
type ContractStatus string

const (
	ContractStatusActive     ContractStatus = "active"
	ContractStatusExpired    ContractStatus = "expired"
	ContractStatusRenewed    ContractStatus = "renewed"
	ContractStatusTerminated ContractStatus = "terminated"
)

// ValidContractStatus reports whether s is one of the four ledger states.
func ValidContractStatus(s ContractStatus) bool {
	switch s {
	case ContractStatusActive, ContractStatusExpired, ContractStatusRenewed, ContractStatusTerminated:
		return true
	}
	return false
}

var (
	// ErrContractNotFound covers a missing contract AND a contract owned
	// by another tenant: the repository never distinguishes the two, so
	// a caller cannot probe for other tenants' contracts.
	ErrContractNotFound = errors.New("contract not found")
	// ErrContractInvalidInput covers missing/invalid create and update fields.
	ErrContractInvalidInput = errors.New("invalid contract input")
)

// AuditScopeTypeContract is the audit_logs.scope_type of every
// contract.* action; scope_id is the contract id.
const AuditScopeTypeContract = "contract"

const (
	// AuditActionContractCreated fires on POST /api/v1/contracts.
	AuditActionContractCreated AuditAction = "contract.created"
	// AuditActionContractUpdated fires on PUT /api/v1/contracts/:id.
	AuditActionContractUpdated AuditAction = "contract.updated"
	// AuditActionContractDeleted fires on DELETE /api/v1/contracts/:id.
	AuditActionContractDeleted AuditAction = "contract.deleted"
)

// Contract is one contract ledger row. Amount is display-only in the
// MVP: it is read from the database and never invented by the model, and
// no arithmetic is done on it, so *float64 (NUMERIC(18,2) on the wire)
// is enough; do not use it for accounting. OwnerID is the responsible
// person and doubles as the "creator" for the ownership gate: the
// contracts table has no created_by column, and Create defaults an empty
// owner to the caller, so the owner is the person who may mutate the row.
type Contract struct {
	ID       string `json:"id"        gorm:"type:varchar(36);primaryKey"`
	TenantID uint64 `json:"-"         gorm:"not null"`

	Name         string         `json:"name"         gorm:"type:varchar(255);not null"`
	Counterparty string         `json:"counterparty" gorm:"type:varchar(255);not null"`
	CustomerID   *string        `json:"customer_id"  gorm:"type:varchar(36)"`
	Amount       *float64       `json:"amount,omitempty" gorm:"type:numeric(18,2)"`
	StartDate    DateOnly       `json:"start_date"   gorm:"type:date"`
	EndDate      DateOnly       `json:"end_date"     gorm:"type:date;not null"`
	OwnerID      string         `json:"owner_id"     gorm:"type:varchar(36);not null"`
	Status       ContractStatus `json:"status"       gorm:"type:varchar(32);not null"`
	FileID       *string        `json:"file_id"      gorm:"type:varchar(36)"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `json:"-" gorm:"index"`

	// Derived at read time, never stored: DaysUntilExpiry counts whole
	// calendar days from today (UTC date) to EndDate; negative once expired.
	DaysUntilExpiry *int `json:"days_until_expiry,omitempty" gorm:"-"`
	// ReminderStage is "T-30", "T-7" or "T-1" only on the exact day the
	// reminder is due; empty otherwise. The reminder job itself (TASK-C3)
	// is out of scope for B3 — this only makes the date rule observable.
	ReminderStage *string `json:"reminder_stage,omitempty" gorm:"-"`
}

// TableName pins the table name.
func (Contract) TableName() string { return "contracts" }

// BeforeCreate assigns the id and the default status.
func (c *Contract) BeforeCreate(_ *gorm.DB) error {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	if c.Status == "" {
		c.Status = ContractStatusActive
	}
	return nil
}

// ContractDaysUntilExpiry counts whole calendar days from today to the
// end date: 30 on T-30, 1 on T-1, 0 on the expiry day, negative after it.
// Both dates are truncated to calendar days so the time of day never
// flips the count.
func ContractDaysUntilExpiry(endDate DateOnly, today time.Time) int {
	end := NewDateOnly(endDate.Time)
	now := NewDateOnly(today)
	return int(end.Sub(now.Time).Hours() / 24)
}

// ContractReminderStage returns the reminder point due on today:
// "T-30", "T-7" or "T-1" on the exact day, ("", false) otherwise.
func ContractReminderStage(endDate DateOnly, today time.Time) (string, bool) {
	switch ContractDaysUntilExpiry(endDate, today) {
	case 30:
		return "T-30", true
	case 7:
		return "T-7", true
	case 1:
		return "T-1", true
	}
	return "", false
}

// FillDerived fills DaysUntilExpiry and ReminderStage from EndDate, for
// the service to call on every row it returns.
func (c *Contract) FillDerived(now time.Time) {
	days := ContractDaysUntilExpiry(c.EndDate, now)
	c.DaysUntilExpiry = &days
	if stage, ok := ContractReminderStage(c.EndDate, now); ok {
		c.ReminderStage = &stage
	} else {
		c.ReminderStage = nil
	}
}

// CreateContractRequest is the POST /api/v1/contracts body. TenantID and
// OwnerID never come from the body: the tenant comes from ctx and an empty
// owner defaults to the caller.
type CreateContractRequest struct {
	Name         string         `json:"name" binding:"required"`
	Counterparty string         `json:"counterparty" binding:"required"`
	CustomerID   *string        `json:"customer_id,omitempty"`
	Amount       *float64       `json:"amount,omitempty"`
	StartDate    DateOnly       `json:"start_date,omitempty"`
	EndDate      DateOnly       `json:"end_date" binding:"required"`
	OwnerID      string         `json:"owner_id,omitempty"`
	Status       ContractStatus `json:"status,omitempty"`
	FileID       *string        `json:"file_id,omitempty"`
}

// UpdateContractRequest is the PUT /api/v1/contracts/:id body. Pointer
// fields distinguish "not sent" from "sent empty": only non-nil fields
// are written.
type UpdateContractRequest struct {
	Name         *string         `json:"name,omitempty"`
	Counterparty *string         `json:"counterparty,omitempty"`
	CustomerID   *string         `json:"customer_id,omitempty"`
	Amount       *float64        `json:"amount,omitempty"`
	StartDate    *DateOnly       `json:"start_date,omitempty"`
	EndDate      *DateOnly       `json:"end_date,omitempty"`
	OwnerID      *string         `json:"owner_id,omitempty"`
	Status       *ContractStatus `json:"status,omitempty"`
	FileID       *string         `json:"file_id,omitempty"`
}

// ContractListFilter is the GET /api/v1/contracts query. Sort is the
// only ordering the endpoint offers: end_date (default, nearest expiry
// first) or created_at; order is asc (default) or desc. OwnerID is the
// responsible salesperson; the service forces it to the caller for
// non-admin roles (US-09), so a client-supplied value never widens the
// scope.
type ContractListFilter struct {
	Page        int            `form:"page"           json:"page"`
	PageSize    int            `form:"page_size"      json:"page_size"`
	Keyword     string         `form:"keyword"        json:"keyword"`
	Status      ContractStatus `form:"status"         json:"status"`
	OwnerID     string         `form:"owner_id"       json:"owner_id"`
	Sort        string         `form:"sort"           json:"sort"`
	Order       string         `form:"order"          json:"order"`
	EndDateFrom string         `form:"end_date_from"  json:"end_date_from"`
	EndDateTo   string         `form:"end_date_to"    json:"end_date_to"`
}

// ContractListDefaultPageSize and ContractListMaxPageSize mirror the
// meeting list pagination bounds.
const (
	ContractListDefaultPageSize = 20
	ContractListMaxPageSize     = 100
)

// Validate trims text fields, applies page/sort defaults and rejects bad
// enums or dates. It mutates the receiver.
func (f *ContractListFilter) Validate() error {
	f.Keyword = strings.TrimSpace(f.Keyword)
	f.OwnerID = strings.TrimSpace(f.OwnerID)
	f.Sort = strings.TrimSpace(f.Sort)
	f.Order = strings.TrimSpace(f.Order)
	f.EndDateFrom = strings.TrimSpace(f.EndDateFrom)
	f.EndDateTo = strings.TrimSpace(f.EndDateTo)

	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize < 1 {
		f.PageSize = ContractListDefaultPageSize
	}
	if f.PageSize > ContractListMaxPageSize {
		f.PageSize = ContractListMaxPageSize
	}
	if f.Status != "" && !ValidContractStatus(f.Status) {
		return fmt.Errorf("%w: unknown status %q", ErrContractInvalidInput, f.Status)
	}
	if f.Sort == "" {
		f.Sort = "end_date"
	}
	if f.Sort != "end_date" && f.Sort != "created_at" {
		return fmt.Errorf("%w: unknown sort %q", ErrContractInvalidInput, f.Sort)
	}
	if f.Order == "" {
		f.Order = "asc"
	}
	if f.Order != "asc" && f.Order != "desc" {
		return fmt.Errorf("%w: unknown order %q", ErrContractInvalidInput, f.Order)
	}
	for _, d := range []string{f.EndDateFrom, f.EndDateTo} {
		if d == "" {
			continue
		}
		if _, err := ParseDateOnly(d); err != nil {
			return fmt.Errorf("%w: %v", ErrContractInvalidInput, err)
		}
	}
	return nil
}

// ContractListResult is one page of the contract list plus the unpaged total.
type ContractListResult struct {
	Items    []*Contract `json:"items"`
	Total    int64       `json:"total"`
	Page     int         `json:"page"`
	PageSize int         `json:"page_size"`
}
