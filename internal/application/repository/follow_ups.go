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

// followUpRepository persists follow-ups.
//
// It behaves the same on PostgreSQL and SQLite (Lite edition):
//   - every statement carries "tenant_id = ? AND customer_id = ?";
//   - a row owned by another tenant (or under another customer) behaves
//     like a missing row (ErrFollowUpNotFound), so cross-tenant existence
//     is never revealed;
//   - every timestamp that is compared in SQL is written in UTC.
//
// CreateFollowUp runs in one transaction: it verifies the parent customer
// exists in the same tenant, inserts the follow-up, and stamps the
// customer's last_followed_at (the follow-up's creation time) and
// next_follow_at (the follow-up's next date, when one is set). The stamp
// lives here, not in the customer repository, so the insert and the stamp
// are atomic and no new method has to be added to the customer
// repository; the customer repository remains the only writer of
// customer rows in every other path.
type followUpRepository struct {
	db  *gorm.DB
	now func() time.Time
}

// NewFollowUpRepository constructs the production follow-up repository
// backed by the shared GORM connection.
func NewFollowUpRepository(db *gorm.DB) interfaces.FollowUpRepository {
	return &followUpRepository{db: db, now: func() time.Time { return time.Now().UTC() }}
}

func (r *followUpRepository) CreateFollowUp(ctx context.Context, f *types.FollowUp) error {
	if f == nil || f.TenantID == 0 {
		return fmt.Errorf("%w: tenant is required", types.ErrFollowUpInvalidInput)
	}
	if strings.TrimSpace(f.CustomerID) == "" {
		return fmt.Errorf("%w: customer_id is required", types.ErrFollowUpInvalidInput)
	}
	// Both contact fields are required (spec.md:22), mirroring
	// types.FollowUp.CheckContact; a missing field is named.
	if strings.TrimSpace(f.Result) == "" && f.NextFollowAt == nil {
		return fmt.Errorf("%w: result and next_follow_at are required", types.ErrFollowUpInvalidInput)
	}
	if strings.TrimSpace(f.Result) == "" {
		return fmt.Errorf("%w: result is required", types.ErrFollowUpInvalidInput)
	}
	if f.NextFollowAt == nil {
		return fmt.Errorf("%w: next_follow_at is required", types.ErrFollowUpInvalidInput)
	}
	now := r.now()
	if f.CreatedAt.IsZero() {
		f.CreatedAt = now
	}
	if f.UpdatedAt.IsZero() {
		f.UpdatedAt = now
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&types.Customer{}).
			Where("tenant_id = ? AND id = ?", f.TenantID, f.CustomerID).
			Count(&count).Error; err != nil {
			return fmt.Errorf("check customer: %w", err)
		}
		if count == 0 {
			return types.ErrCustomerNotFound
		}
		if err := tx.Create(f).Error; err != nil {
			return fmt.Errorf("create follow-up: %w", err)
		}
		updates := map[string]any{
			"last_followed_at": f.CreatedAt,
			"updated_at":       now,
		}
		if f.NextFollowAt != nil {
			updates["next_follow_at"] = *f.NextFollowAt
		}
		if err := tx.Model(&types.Customer{}).
			Where("tenant_id = ? AND id = ?", f.TenantID, f.CustomerID).
			Updates(updates).Error; err != nil {
			return fmt.Errorf("stamp customer follow-up: %w", err)
		}
		return nil
	})
}

func (r *followUpRepository) GetParentCustomerOwnerID(ctx context.Context, tenantID uint64, customerID string) (string, error) {
	var c types.Customer
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, customerID).
		Take(&c).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", types.ErrCustomerNotFound
	}
	if err != nil {
		return "", fmt.Errorf("get parent customer owner: %w", err)
	}
	return c.OwnerID, nil
}

func (r *followUpRepository) GetFollowUp(ctx context.Context, tenantID uint64, customerID, id string) (*types.FollowUp, error) {
	var f types.FollowUp
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND customer_id = ? AND id = ?", tenantID, customerID, id).
		Take(&f).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, types.ErrFollowUpNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get follow-up: %w", err)
	}
	return &f, nil
}

var followUpListColumns = []string{
	"id", "customer_id", "author_id", "result", "next_follow_at", "note",
	"created_at", "updated_at",
}

func (r *followUpRepository) ListFollowUps(
	ctx context.Context,
	tenantID uint64,
	customerID string,
	filter *types.FollowUpListFilter,
) ([]*types.FollowUpListItem, int64, error) {
	if filter == nil {
		filter = &types.FollowUpListFilter{}
	}
	scoped := func() *gorm.DB {
		q := r.db.WithContext(ctx).Model(&types.FollowUp{}).
			Where("tenant_id = ? AND customer_id = ?", tenantID, customerID)
		if filter.AuthorID != "" {
			q = q.Where("author_id = ?", filter.AuthorID)
		}
		return q
	}

	var total int64
	if err := scoped().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count follow-ups: %w", err)
	}
	items := make([]*types.FollowUpListItem, 0)
	if total == 0 {
		return items, 0, nil
	}
	if err := scoped().
		Select(followUpListColumns).
		Order("created_at DESC, id DESC").
		Offset(filter.Offset()).
		Limit(filter.Limit()).
		Scan(&items).Error; err != nil {
		return nil, 0, fmt.Errorf("list follow-ups: %w", err)
	}
	return items, total, nil
}

func (r *followUpRepository) UpdateFollowUp(ctx context.Context, f *types.FollowUp) error {
	if f == nil || f.TenantID == 0 {
		return fmt.Errorf("%w: tenant is required", types.ErrFollowUpInvalidInput)
	}
	// Map update (not struct update): a nil NextFollowAt must clear the
	// column instead of being skipped as a zero value.
	res := r.db.WithContext(ctx).
		Model(&types.FollowUp{}).
		Where("tenant_id = ? AND customer_id = ? AND id = ?", f.TenantID, f.CustomerID, f.ID).
		Updates(map[string]any{
			"result":         f.Result,
			"note":           f.Note,
			"next_follow_at": f.NextFollowAt,
			"updated_at":     r.now(),
		})
	if res.Error != nil {
		return fmt.Errorf("update follow-up: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return types.ErrFollowUpNotFound
	}
	return nil
}

func (r *followUpRepository) DeleteFollowUp(ctx context.Context, tenantID uint64, customerID, id string) error {
	res := r.db.WithContext(ctx).
		Where("tenant_id = ? AND customer_id = ? AND id = ?", tenantID, customerID, id).
		Delete(&types.FollowUp{})
	if res.Error != nil {
		return fmt.Errorf("delete follow-up: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return types.ErrFollowUpNotFound
	}
	return nil
}
