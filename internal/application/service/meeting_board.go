package service

import (
	"context"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// MeetingBoardService lists action items across a tenant's meetings.
type MeetingBoardService struct {
	db *gorm.DB
}

func NewMeetingBoardService(db *gorm.DB) *MeetingBoardService {
	return &MeetingBoardService{db: db}
}

func (s *MeetingBoardService) List(ctx context.Context, tenantID uint64, filter types.MeetingActionBoardFilter, now time.Time) ([]types.MeetingActionBoardItem, int64, error) {
	if now.IsZero() {
		now = time.Now()
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PageSize < 1 || filter.PageSize > 100 {
		filter.PageSize = 20
	}
	today := now.Format("2006-01-02")
	q := s.db.WithContext(ctx).Table("meeting_action_items AS i").
		Joins("JOIN meetings AS m ON m.id = i.meeting_id").
		Where("i.tenant_id = ? AND i.deleted_at IS NULL AND m.deleted_at IS NULL", tenantID)
	if assignee := strings.TrimSpace(filter.Assignee); assignee != "" {
		q = q.Where("i.assignee_name LIKE ? OR i.assignee_user_id = ?", "%"+assignee+"%", assignee)
	}
	if department := strings.TrimSpace(filter.Department); department != "" {
		q = q.Where("m.department_name LIKE ?", "%"+department+"%")
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		q = q.Where("i.status = ?", status)
	}
	if filter.Overdue {
		q = q.Where("i.status IN ? AND i.due_date IS NOT NULL AND i.due_date < ?",
			[]string{string(types.MeetingActionOpen), string(types.MeetingActionInProgress)}, today)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []types.MeetingActionBoardItem
	err := q.Select("i.id, i.meeting_id, m.title AS meeting_title, m.department_name, i.title, i.assignee_name, i.assignee_user_id, i.due_date, i.status").
		Order("i.due_date IS NULL, i.due_date ASC, i.updated_at DESC").
		Offset((filter.Page - 1) * filter.PageSize).
		Limit(filter.PageSize).
		Scan(&items).Error
	if err != nil {
		return nil, 0, err
	}
	if items == nil {
		items = []types.MeetingActionBoardItem{}
	}
	for i := range items {
		items[i].Overdue = actionOverdue(items[i], today)
	}
	return items, total, nil
}

func actionOverdue(item types.MeetingActionBoardItem, today string) bool {
	if item.DueDate == nil || item.DueDate.IsZero() {
		return false
	}
	if item.Status != string(types.MeetingActionOpen) && item.Status != string(types.MeetingActionInProgress) {
		return false
	}
	return item.DueDate.String() < today
}
