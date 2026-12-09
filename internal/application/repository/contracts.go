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

// contractRepository persists the contract ledger. It mirrors
// meetingRepository's rules: every statement carries "tenant_id = ?",
// no foreign keys, enum values are validated in the application layer,
// and every timestamp compared in SQL is written in UTC.
type contractRepository struct {
	db  *gorm.DB
	now func() time.Time
}

// NewContractRepository constructs the production contract repository
// backed by the shared GORM connection.
func NewContractRepository(db *gorm.DB) interfaces.ContractRepository {
	return &contractRepository{db: db, now: func() time.Time { return time.Now().UTC() }}
}

// contractErrorTextMaxRunes bounds nothing here (contracts carry no free
// text error field); kept as a named bound for the keyword LIKE escape.
func escapeContractLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

func (r *contractRepository) CreateContract(ctx context.Context, c *types.Contract) error {
	if c == nil || c.TenantID == 0 {
		return fmt.Errorf("%w: tenant is required", types.ErrContractInvalidInput)
	}
	if c.EndDate.IsZero() {
		return fmt.Errorf("%w: end_date is required", types.ErrContractInvalidInput)
	}
	now := r.now()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	if c.UpdatedAt.IsZero() {
		c.UpdatedAt = now
	}
	if err := r.db.WithContext(ctx).Create(c).Error; err != nil {
		return fmt.Errorf("create contract: %w", err)
	}
	return nil
}

func (r *contractRepository) GetContract(ctx context.Context, tenantID uint64, id string) (*types.Contract, error) {
	var c types.Contract
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Take(&c).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, types.ErrContractNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get contract: %w", err)
	}
	return &c, nil
}

func (r *contractRepository) ListContracts(ctx context.Context, tenantID uint64, filter *types.ContractListFilter) ([]*types.Contract, int64, error) {
	if filter == nil {
		filter = &types.ContractListFilter{}
	}
	if err := filter.Validate(); err != nil {
		return nil, 0, err
	}
	q := r.db.WithContext(ctx).Model(&types.Contract{}).
		Where("tenant_id = ?", tenantID)
	if filter.Keyword != "" {
		like := "%" + escapeContractLike(filter.Keyword) + "%"
		q = q.Where("(name LIKE ? ESCAPE '\\' OR counterparty LIKE ? ESCAPE '\\')", like, like)
	}
	if filter.Status != "" {
		q = q.Where("status = ?", string(filter.Status))
	}
	if filter.OwnerID != "" {
		q = q.Where("owner_id = ?", filter.OwnerID)
	}
	if filter.EndDateFrom != "" {
		q = q.Where("end_date >= ?", filter.EndDateFrom)
	}
	if filter.EndDateTo != "" {
		q = q.Where("end_date <= ?", filter.EndDateTo)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count contracts: %w", err)
	}
	sortColumn := "end_date"
	if filter.Sort == "created_at" {
		sortColumn = "created_at"
	}
	order := "ASC"
	if filter.Order == "desc" {
		order = "DESC"
	}
	// Tie-break on id so paging is stable when two contracts share a date.
	orderBy := fmt.Sprintf("%s %s, id %s", sortColumn, order, order)
	var items []*types.Contract
	if err := q.Order(orderBy).
		Offset((filter.Page - 1) * filter.PageSize).
		Limit(filter.PageSize).
		Find(&items).Error; err != nil {
		return nil, 0, fmt.Errorf("list contracts: %w", err)
	}
	if items == nil {
		items = []*types.Contract{}
	}
	return items, total, nil
}

func (r *contractRepository) UpdateContract(ctx context.Context, c *types.Contract) error {
	if c == nil || c.TenantID == 0 {
		return fmt.Errorf("%w: tenant is required", types.ErrContractInvalidInput)
	}
	c.UpdatedAt = r.now()
	res := r.db.WithContext(ctx).
		Model(&types.Contract{}).
		Where("tenant_id = ? AND id = ?", c.TenantID, c.ID).
		Updates(map[string]any{
			"name":         c.Name,
			"counterparty": c.Counterparty,
			"customer_id":  c.CustomerID,
			"amount":       c.Amount,
			"start_date":   c.StartDate,
			"end_date":     c.EndDate,
			"owner_id":     c.OwnerID,
			"status":       c.Status,
			"file_id":      c.FileID,
			"updated_at":   c.UpdatedAt,
		})
	if res.Error != nil {
		return fmt.Errorf("update contract: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return types.ErrContractNotFound
	}
	return nil
}

func (r *contractRepository) DeleteContract(ctx context.Context, tenantID uint64, id string) error {
	res := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Delete(&types.Contract{})
	if res.Error != nil {
		return fmt.Errorf("delete contract: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return types.ErrContractNotFound
	}
	return nil
}
