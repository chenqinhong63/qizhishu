package repository

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// contributionRepository persists contributions. Like the meeting repository it
// behaves the same on PostgreSQL and SQLite: every statement filters on
// tenant_id, every transition is a single conditional UPDATE, and every
// timestamp that is compared in SQL is written and compared in UTC.
type contributionRepository struct {
	db *gorm.DB
}

// NewContributionRepository constructs the repository on the shared connection.
func NewContributionRepository(db *gorm.DB) interfaces.ContributionRepository {
	return &contributionRepository{db: db}
}

const (
	contributionDefaultPageSize = 20
	contributionMaxPageSize     = 100
)

func (r *contributionRepository) Create(ctx context.Context, c *types.Contribution) error {
	return r.db.WithContext(ctx).Create(c).Error
}

func (r *contributionRepository) Get(ctx context.Context, tenantID uint64, id string) (*types.Contribution, error) {
	var c types.Contribution
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&c).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, types.ErrContributionNotFound
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *contributionRepository) List(
	ctx context.Context, tenantID uint64, submitterID string, filter *types.ContributionListFilter,
) (*types.ContributionListResult, error) {
	page, size := filter.Page, filter.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = contributionDefaultPageSize
	}
	if size > contributionMaxPageSize {
		size = contributionMaxPageSize
	}

	q := r.db.WithContext(ctx).Model(&types.Contribution{}).Where("tenant_id = ?", tenantID)
	if submitterID != "" {
		q = q.Where("submitter_id = ?", submitterID)
	}
	if filter.Status != "" {
		q = q.Where("status = ?", string(filter.Status))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}
	var items []*types.Contribution
	if err := q.Order("created_at DESC, id DESC").Limit(size).Offset((page - 1) * size).Find(&items).Error; err != nil {
		return nil, err
	}
	if items == nil {
		items = []*types.Contribution{}
	}
	return &types.ContributionListResult{Items: items, Total: total, Page: page, PageSize: size}, nil
}

func (r *contributionRepository) Count(
	ctx context.Context, tenantID uint64, submitterID string, status types.ContributionStatus,
) (int64, error) {
	q := r.db.WithContext(ctx).Model(&types.Contribution{}).
		Where("tenant_id = ? AND status = ?", tenantID, string(status))
	if submitterID != "" {
		q = q.Where("submitter_id = ?", submitterID)
	}
	var n int64
	return n, q.Count(&n).Error
}

func (r *contributionRepository) HasPendingWithHash(
	ctx context.Context, tenantID uint64, submitterID, hash string,
) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&types.Contribution{}).
		Where("tenant_id = ? AND submitter_id = ? AND content_hash = ? AND status = ?",
			tenantID, submitterID, hash, string(types.ContributionStatusPending)).
		Count(&n).Error
	return n > 0, err
}

// transition runs one conditional UPDATE. When it matches nothing it reports
// whether the contribution is missing or in the wrong state.
func (r *contributionRepository) transition(
	ctx context.Context, tenantID uint64, id string, where string, args []any, updates map[string]any,
) error {
	conds := append([]any{tenantID, id}, args...)
	res := r.db.WithContext(ctx).Model(&types.Contribution{}).
		Where("tenant_id = ? AND id = ? AND "+where, conds...).
		Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected > 0 {
		return nil
	}
	if _, err := r.Get(ctx, tenantID, id); err != nil {
		return err
	}
	return types.ErrContributionInvalidState
}

func (r *contributionRepository) Withdraw(
	ctx context.Context, tenantID uint64, id, submitterID string, now time.Time,
) error {
	return r.transition(ctx, tenantID, id,
		"submitter_id = ? AND status = ?",
		[]any{submitterID, string(types.ContributionStatusPending)},
		map[string]any{
			"status":     string(types.ContributionStatusWithdrawn),
			"updated_at": now.UTC(),
		})
}

func (r *contributionRepository) ClaimApproval(
	ctx context.Context, tenantID uint64, id, reviewerID, title, content, contentHash string,
	now, staleBefore time.Time,
) error {
	return r.transition(ctx, tenantID, id,
		"(status = ? OR (status = ? AND knowledge_id = '' AND reviewed_at < ?))",
		[]any{
			string(types.ContributionStatusPending),
			string(types.ContributionStatusApproved), staleBefore.UTC(),
		},
		map[string]any{
			"status":       string(types.ContributionStatusApproved),
			"reviewer_id":  reviewerID,
			"title":        title,
			"content":      content,
			"content_hash": contentHash,
			"reviewed_at":  now.UTC(),
			"updated_at":   now.UTC(),
		})
}

func (r *contributionRepository) CompleteApproval(
	ctx context.Context, tenantID uint64, id, kbID, knowledgeID string, now time.Time,
) error {
	return r.transition(ctx, tenantID, id,
		"status = ? AND knowledge_id = ''",
		[]any{string(types.ContributionStatusApproved)},
		map[string]any{
			"target_kb_id": kbID,
			"knowledge_id": knowledgeID,
			"updated_at":   now.UTC(),
		})
}

func (r *contributionRepository) ReleaseApproval(ctx context.Context, tenantID uint64, id string, now time.Time) error {
	return r.transition(ctx, tenantID, id,
		"status = ?",
		[]any{string(types.ContributionStatusApproved)},
		map[string]any{
			"status":       string(types.ContributionStatusPending),
			"reviewer_id":  "",
			"target_kb_id": "",
			"knowledge_id": "",
			"reviewed_at":  nil,
			"updated_at":   now.UTC(),
		})
}

func (r *contributionRepository) Reject(
	ctx context.Context, tenantID uint64, id, reviewerID, note string, now time.Time,
) error {
	return r.transition(ctx, tenantID, id,
		"status = ?",
		[]any{string(types.ContributionStatusPending)},
		map[string]any{
			"status":      string(types.ContributionStatusRejected),
			"reviewer_id": reviewerID,
			"review_note": note,
			"reviewed_at": now.UTC(),
			"updated_at":  now.UTC(),
		})
}

func (r *contributionRepository) GetSettings(ctx context.Context, tenantID uint64) (*types.ContributionSettings, error) {
	var s types.ContributionSettings
	err := r.db.WithContext(ctx).Where("tenant_id = ?", tenantID).First(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *contributionRepository) SaveSettings(ctx context.Context, s *types.ContributionSettings) error {
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"target_kb_id", "updated_by", "updated_at"}),
	}).Create(s).Error
}
