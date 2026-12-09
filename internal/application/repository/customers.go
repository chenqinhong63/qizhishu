package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// customerRepository persists customers.
//
// It behaves the same on PostgreSQL and SQLite (Lite edition):
//   - every statement carries "tenant_id = ?";
//   - a row owned by another tenant behaves like a missing row
//     (ErrCustomerNotFound), so cross-tenant existence is never revealed;
//   - every timestamp that is compared in SQL is written in UTC.
type customerRepository struct {
	db  *gorm.DB
	now func() time.Time
}

// NewCustomerRepository constructs the production customer repository
// backed by the shared GORM connection.
func NewCustomerRepository(db *gorm.DB) interfaces.CustomerRepository {
	return &customerRepository{db: db, now: func() time.Time { return time.Now().UTC() }}
}

func (r *customerRepository) CreateCustomer(ctx context.Context, c *types.Customer) error {
	if c == nil || c.TenantID == 0 {
		return fmt.Errorf("%w: tenant is required", types.ErrCustomerInvalidInput)
	}
	if strings.TrimSpace(c.Name) == "" {
		return fmt.Errorf("%w: name is required", types.ErrCustomerInvalidInput)
	}
	if c.Stage != "" && !c.Stage.IsValid() {
		return fmt.Errorf("%w: unknown stage %q", types.ErrCustomerInvalidInput, c.Stage)
	}
	if c.ValueLevel != "" && !c.ValueLevel.IsValid() {
		return fmt.Errorf("%w: unknown value_level %q", types.ErrCustomerInvalidInput, c.ValueLevel)
	}
	now := r.now()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	if c.UpdatedAt.IsZero() {
		c.UpdatedAt = now
	}
	if err := r.db.WithContext(ctx).Create(c).Error; err != nil {
		return fmt.Errorf("create customer: %w", err)
	}
	return nil
}

func (r *customerRepository) GetCustomer(ctx context.Context, tenantID uint64, id string) (*types.Customer, error) {
	var c types.Customer
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Take(&c).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, types.ErrCustomerNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get customer: %w", err)
	}
	return &c, nil
}

var customerListColumns = []string{
	"id", "name", "contact_name", "contact_way", "owner_id", "stage",
	"value_level", "amount", "last_followed_at", "next_follow_at",
	"created_at", "updated_at",
}

func (r *customerRepository) ListCustomers(
	ctx context.Context,
	tenantID uint64,
	filter *types.CustomerListFilter,
) ([]*types.CustomerListItem, int64, error) {
	if filter == nil {
		filter = &types.CustomerListFilter{}
	}
	scoped := func() *gorm.DB {
		q := r.db.WithContext(ctx).Model(&types.Customer{}).Where("tenant_id = ?", tenantID)
		if filter.Stage != "" {
			q = q.Where("stage = ?", filter.Stage)
		}
		if filter.ValueLevel != "" {
			q = q.Where("value_level = ?", filter.ValueLevel)
		}
		if filter.OwnerID != "" {
			q = q.Where("owner_id = ?", filter.OwnerID)
		}
		if kw := strings.TrimSpace(filter.Keyword); kw != "" {
			pattern := "%" + strings.ToLower(escapeLike(kw)) + "%"
			q = q.Where(`(LOWER(name) LIKE ? ESCAPE '\' OR LOWER(contact_name) LIKE ? ESCAPE '\')`, pattern, pattern)
		}
		return q
	}

	var total int64
	if err := scoped().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count customers: %w", err)
	}
	items := make([]*types.CustomerListItem, 0)
	if total == 0 {
		return items, 0, nil
	}
	if err := scoped().
		Select(customerListColumns).
		Order("created_at DESC, id DESC").
		Offset(filter.Offset()).
		Limit(filter.Limit()).
		Scan(&items).Error; err != nil {
		return nil, 0, fmt.Errorf("list customers: %w", err)
	}
	return items, total, nil
}

func (r *customerRepository) UpdateCustomer(ctx context.Context, c *types.Customer) error {
	if c == nil || c.TenantID == 0 {
		return fmt.Errorf("%w: tenant is required", types.ErrCustomerInvalidInput)
	}
	res := r.db.WithContext(ctx).
		Model(&types.Customer{}).
		Where("tenant_id = ? AND id = ?", c.TenantID, c.ID).
		Updates(map[string]any{
			"name":             c.Name,
			"contact_name":     c.ContactName,
			"contact_way":      c.ContactWay,
			"owner_id":         c.OwnerID,
			"stage":            c.Stage,
			"value_level":      c.ValueLevel,
			"amount":           c.Amount,
			"last_followed_at": c.LastFollowedAt,
			"next_follow_at":   c.NextFollowAt,
			"updated_at":       r.now(),
		})
	if res.Error != nil {
		return fmt.Errorf("update customer: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return types.ErrCustomerNotFound
	}
	return nil
}

func (r *customerRepository) DeleteCustomer(ctx context.Context, tenantID uint64, id string) error {
	res := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Delete(&types.Customer{})
	if res.Error != nil {
		return fmt.Errorf("delete customer: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return types.ErrCustomerNotFound
	}
	return nil
}
