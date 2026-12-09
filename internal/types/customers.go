// Customer domain model: enterprise management MVP (TASK-B1, Route A,
// generic pilot). One customer is one sales prospect / account; its
// follow-up records live in follow_ups (TASK-B2) and are not modelled here.
//
// Table: migrations/versioned/000141_enterprise_mvp.up.sql (customers).
// Every query must be scoped by TenantID; a row owned by another tenant
// behaves exactly like a missing row (ErrCustomerNotFound), so
// cross-tenant existence is never revealed. tenantID comes from the
// authenticated context, never from the request body.
//
// Ownership: the customers table has no created_by column. OwnerID is the
// responsible salesperson, and it is also the ownership key for the
// "creator or Admin+" route guard (CustomerCreatorLookup returns OwnerID).
// CreateCustomer defaults OwnerID to the caller when it is empty.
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
// Enumerations
// ---------------------------------------------------------------------------

// CustomerStage is the pipeline stage of a customer.
//
//	lead -> following_up -> quoted -> won
//	any stage -> lost
type CustomerStage string

const (
	CustomerStageLead        CustomerStage = "lead"
	CustomerStageFollowingUp CustomerStage = "following_up"
	CustomerStageQuoted      CustomerStage = "quoted"
	CustomerStageWon         CustomerStage = "won"
	CustomerStageLost        CustomerStage = "lost"
)

// IsValid reports whether s is a known customer stage.
func (s CustomerStage) IsValid() bool {
	switch s {
	case CustomerStageLead, CustomerStageFollowingUp, CustomerStageQuoted,
		CustomerStageWon, CustomerStageLost:
		return true
	}
	return false
}

// CustomerValueLevel marks how valuable a prospect is. Only "high" prospects
// trigger the 7-day no-reply escalation to the boss (US-07).
type CustomerValueLevel string

const (
	CustomerValueHigh   CustomerValueLevel = "high"
	CustomerValueMedium CustomerValueLevel = "medium"
	CustomerValueLow    CustomerValueLevel = "low"
)

// IsValid reports whether v is a known value level.
func (v CustomerValueLevel) IsValid() bool {
	switch v {
	case CustomerValueHigh, CustomerValueMedium, CustomerValueLow:
		return true
	}
	return false
}

// ---------------------------------------------------------------------------
// Errors
// ---------------------------------------------------------------------------

var (
	// ErrCustomerNotFound covers a missing customer AND a customer owned by
	// another tenant.
	ErrCustomerNotFound = errors.New("customer not found")
	// ErrCustomerInvalidInput wraps every request validation failure (400).
	ErrCustomerInvalidInput = errors.New("invalid customer input")
)

func customerInvalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrCustomerInvalidInput, fmt.Sprintf(format, args...))
}

// ---------------------------------------------------------------------------
// Audit actions (customer area; constants live here, not in audit_log.go,
// so the enterprise modules do not touch shared files).
// ---------------------------------------------------------------------------

const (
	AuditActionCustomerCreated AuditAction = "customer.created"
	AuditActionCustomerUpdated AuditAction = "customer.updated"
	AuditActionCustomerDeleted AuditAction = "customer.deleted"
)

// ---------------------------------------------------------------------------
// Entity
// ---------------------------------------------------------------------------

const (
	// CustomerMaxNameRunes bounds the customer name (VARCHAR(255)).
	CustomerMaxNameRunes = 255
	// CustomerMaxFieldRunes bounds contact_name / contact_way (VARCHAR(128)).
	CustomerMaxFieldRunes = 128
)

// Customer is one sales prospect / account.
type Customer struct {
	ID       string `json:"id"        gorm:"type:varchar(36);primaryKey"`
	TenantID uint64 `json:"-"         gorm:"not null"`

	Name        string             `json:"name"             gorm:"type:varchar(255);not null"`
	ContactName string             `json:"contact_name"     gorm:"type:varchar(128);not null"`
	ContactWay  string             `json:"contact_way"      gorm:"type:varchar(128);not null"`
	OwnerID     string             `json:"owner_id"         gorm:"type:varchar(36);not null"`
	Stage       CustomerStage      `json:"stage"            gorm:"type:varchar(32);not null"`
	ValueLevel  CustomerValueLevel `json:"value_level"      gorm:"type:varchar(16);not null"`
	Amount      *float64           `json:"amount,omitempty" gorm:"type:numeric(18,2)"`
	// LastFollowedAt is stamped by the follow-up write (TASK-B2); it is
	// never set by the customer endpoints themselves.
	LastFollowedAt *time.Time `json:"last_followed_at,omitempty"`
	NextFollowAt   *time.Time `json:"next_follow_at,omitempty"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `json:"-" gorm:"index"`
}

// TableName pins the table name.
func (Customer) TableName() string { return "customers" }

// BeforeCreate assigns the id and the defaults the NOT NULL columns expect.
func (c *Customer) BeforeCreate(_ *gorm.DB) error {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	if c.Stage == "" {
		c.Stage = CustomerStageLead
	}
	if c.ValueLevel == "" {
		c.ValueLevel = CustomerValueMedium
	}
	return nil
}

// ---------------------------------------------------------------------------
// Requests
// ---------------------------------------------------------------------------

// CreateCustomerRequest is the body of POST /api/v1/customers. Only Name is
// required: a salesperson must be able to log a prospect in seconds, and
// the remaining fields can be filled in later. Stage defaults to "lead"
// and ValueLevel to "medium" when omitted.
type CreateCustomerRequest struct {
	Name        string             `json:"name"`
	ContactName string             `json:"contact_name"`
	ContactWay  string             `json:"contact_way"`
	OwnerID     string             `json:"owner_id"`
	Stage       CustomerStage      `json:"stage"`
	ValueLevel  CustomerValueLevel `json:"value_level"`
	Amount      *float64           `json:"amount"`
}

// Validate trims text fields and rejects a missing name, unknown enums and
// a negative amount. It mutates the receiver.
func (r *CreateCustomerRequest) Validate() error {
	if r == nil {
		return customerInvalid("request body is required")
	}
	r.Name = strings.TrimSpace(r.Name)
	r.ContactName = strings.TrimSpace(r.ContactName)
	r.ContactWay = strings.TrimSpace(r.ContactWay)
	r.OwnerID = strings.TrimSpace(r.OwnerID)
	if r.Name == "" {
		return customerInvalid("name is required")
	}
	if utf8.RuneCountInString(r.Name) > CustomerMaxNameRunes {
		return customerInvalid("name must be at most %d characters", CustomerMaxNameRunes)
	}
	if utf8.RuneCountInString(r.ContactName) > CustomerMaxFieldRunes {
		return customerInvalid("contact_name must be at most %d characters", CustomerMaxFieldRunes)
	}
	if utf8.RuneCountInString(r.ContactWay) > CustomerMaxFieldRunes {
		return customerInvalid("contact_way must be at most %d characters", CustomerMaxFieldRunes)
	}
	if r.Stage != "" && !r.Stage.IsValid() {
		return customerInvalid("unknown stage %q", r.Stage)
	}
	if r.ValueLevel != "" && !r.ValueLevel.IsValid() {
		return customerInvalid("unknown value_level %q", r.ValueLevel)
	}
	if r.Amount != nil && *r.Amount < 0 {
		return customerInvalid("amount must not be negative")
	}
	return nil
}

// UpdateCustomerRequest is the body of PUT /api/v1/customers/:id. Every
// field is optional; a nil pointer means "leave it alone".
type UpdateCustomerRequest struct {
	Name        *string             `json:"name"`
	ContactName *string             `json:"contact_name"`
	ContactWay  *string             `json:"contact_way"`
	OwnerID     *string             `json:"owner_id"`
	Stage       *CustomerStage      `json:"stage"`
	ValueLevel  *CustomerValueLevel `json:"value_level"`
	Amount      *float64            `json:"amount"`
}

// Validate trims the set fields and rejects unknown enums, an empty name
// and a negative amount. It mutates the receiver.
func (r *UpdateCustomerRequest) Validate() error {
	if r == nil {
		return customerInvalid("request body is required")
	}
	if r.Name != nil {
		*r.Name = strings.TrimSpace(*r.Name)
		if *r.Name == "" {
			return customerInvalid("name must not be empty")
		}
		if utf8.RuneCountInString(*r.Name) > CustomerMaxNameRunes {
			return customerInvalid("name must be at most %d characters", CustomerMaxNameRunes)
		}
	}
	if r.ContactName != nil {
		*r.ContactName = strings.TrimSpace(*r.ContactName)
		if utf8.RuneCountInString(*r.ContactName) > CustomerMaxFieldRunes {
			return customerInvalid("contact_name must be at most %d characters", CustomerMaxFieldRunes)
		}
	}
	if r.ContactWay != nil {
		*r.ContactWay = strings.TrimSpace(*r.ContactWay)
		if utf8.RuneCountInString(*r.ContactWay) > CustomerMaxFieldRunes {
			return customerInvalid("contact_way must be at most %d characters", CustomerMaxFieldRunes)
		}
	}
	if r.OwnerID != nil {
		*r.OwnerID = strings.TrimSpace(*r.OwnerID)
	}
	if r.Stage != nil && !r.Stage.IsValid() {
		return customerInvalid("unknown stage %q", *r.Stage)
	}
	if r.ValueLevel != nil && !r.ValueLevel.IsValid() {
		return customerInvalid("unknown value_level %q", *r.ValueLevel)
	}
	if r.Amount != nil && *r.Amount < 0 {
		return customerInvalid("amount must not be negative")
	}
	return nil
}

// ---------------------------------------------------------------------------
// List filter
// ---------------------------------------------------------------------------

const (
	// CustomerListDefaultPageSize is the page size when the client omits it.
	CustomerListDefaultPageSize = 20
	// CustomerListMaxPageSize caps page_size (same cap as the list endpoints).
	CustomerListMaxPageSize = 100
	// CustomerMaxKeywordRunes bounds the keyword filter.
	CustomerMaxKeywordRunes = 200
)

// CustomerListFilter is the query of GET /api/v1/customers.
type CustomerListFilter struct {
	Page       int                `form:"page"        json:"page"`
	PageSize   int                `form:"page_size"   json:"page_size"`
	Keyword    string             `form:"keyword"     json:"keyword"`
	Stage      CustomerStage      `form:"stage"       json:"stage"`
	ValueLevel CustomerValueLevel `form:"value_level" json:"value_level"`
	OwnerID    string             `form:"owner_id"    json:"owner_id"`
}

// Validate trims text fields, applies page defaults and rejects bad enums.
// It mutates the receiver.
func (f *CustomerListFilter) Validate() error {
	f.Keyword = strings.TrimSpace(f.Keyword)
	f.OwnerID = strings.TrimSpace(f.OwnerID)
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize < 1 {
		f.PageSize = CustomerListDefaultPageSize
	}
	if f.PageSize > CustomerListMaxPageSize {
		f.PageSize = CustomerListMaxPageSize
	}
	if utf8.RuneCountInString(f.Keyword) > CustomerMaxKeywordRunes {
		return customerInvalid("keyword must be at most %d characters", CustomerMaxKeywordRunes)
	}
	if f.Stage != "" && !f.Stage.IsValid() {
		return customerInvalid("unknown stage %q", f.Stage)
	}
	if f.ValueLevel != "" && !f.ValueLevel.IsValid() {
		return customerInvalid("unknown value_level %q", f.ValueLevel)
	}
	return nil
}

// Offset is the SQL offset of the current page.
func (f *CustomerListFilter) Offset() int {
	page := f.Page
	if page < 1 {
		page = 1
	}
	return (page - 1) * f.Limit()
}

// Limit is the SQL page size after defaulting and clamping.
func (f *CustomerListFilter) Limit() int {
	switch {
	case f.PageSize < 1:
		return CustomerListDefaultPageSize
	case f.PageSize > CustomerListMaxPageSize:
		return CustomerListMaxPageSize
	}
	return f.PageSize
}

// CustomerListItem is one row of the list view.
type CustomerListItem struct {
	ID             string             `json:"id"`
	Name           string             `json:"name"`
	ContactName    string             `json:"contact_name"`
	ContactWay     string             `json:"contact_way"`
	OwnerID        string             `json:"owner_id"`
	Stage          CustomerStage      `json:"stage"`
	ValueLevel     CustomerValueLevel `json:"value_level"`
	Amount         *float64           `json:"amount,omitempty"`
	LastFollowedAt *time.Time         `json:"last_followed_at,omitempty"`
	NextFollowAt   *time.Time         `json:"next_follow_at,omitempty"`
	CreatedAt      time.Time          `json:"created_at"`
	UpdatedAt      time.Time          `json:"updated_at"`
}

// CustomerListResult is the paged answer of the list API.
type CustomerListResult struct {
	Items    []*CustomerListItem `json:"items"`
	Total    int64               `json:"total"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"page_size"`
}
