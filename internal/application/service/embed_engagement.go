package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// EmbedEngagementService records visitor feedback and leads, and summarizes them.
type EmbedEngagementService struct {
	db *gorm.DB
}

func NewEmbedEngagementService(db *gorm.DB) *EmbedEngagementService {
	return &EmbedEngagementService{db: db}
}

func (s *EmbedEngagementService) Rate(ctx context.Context, sessionID, messageID, feedback string) error {
	feedback = strings.TrimSpace(feedback)
	if feedback != "up" && feedback != "down" {
		return fmt.Errorf("feedback must be up or down")
	}
	result := s.db.WithContext(ctx).Model(&types.Message{}).
		Where("id = ? AND session_id = ? AND role = ? AND deleted_at IS NULL", messageID, sessionID, "assistant").
		Update("feedback", feedback)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("message not found")
	}
	return nil
}

func (s *EmbedEngagementService) SaveLead(ctx context.Context, tenantID uint64, sessionID, channelID, name, phone, company string) (*types.SessionLead, error) {
	name = strings.TrimSpace(name)
	phone = strings.TrimSpace(phone)
	company = strings.TrimSpace(company)
	if name == "" && phone == "" && company == "" {
		return nil, fmt.Errorf("lead is empty")
	}
	if len([]rune(name)) > 64 || len([]rune(phone)) > 32 || len([]rune(company)) > 128 {
		return nil, fmt.Errorf("lead is too long")
	}
	row := types.SessionLead{
		ID:        uuid.NewString(),
		TenantID:  tenantID,
		SessionID: sessionID,
		ChannelID: channelID,
		Name:      name,
		Phone:     phone,
		Company:   company,
		CreatedAt: time.Now(),
	}
	err := s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "session_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"name", "phone", "company", "channel_id"}),
	}).Create(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

type EmbedEngagementStats struct {
	SessionCount   int64   `json:"session_count"`
	LeadCount      int64   `json:"lead_count"`
	ConversionRate float64 `json:"conversion_rate"`
	UpCount        int64   `json:"up_count"`
	DownCount      int64   `json:"down_count"`
	FirstReplyMs   int64   `json:"first_reply_ms"`
}

func (s *EmbedEngagementService) Stats(ctx context.Context, tenantID uint64, channelID string) (*EmbedEngagementStats, error) {
	marker := EmbedSessionDescription(channelID)
	stats := &EmbedEngagementStats{}
	if err := s.db.WithContext(ctx).Table("sessions").
		Where("tenant_id = ? AND deleted_at IS NULL AND description = ?", tenantID, marker).
		Count(&stats.SessionCount).Error; err != nil {
		return nil, err
	}
	if err := s.db.WithContext(ctx).Table("session_leads").
		Where("tenant_id = ? AND channel_id = ?", tenantID, channelID).
		Count(&stats.LeadCount).Error; err != nil {
		return nil, err
	}
	if stats.SessionCount > 0 {
		stats.ConversionRate = float64(stats.LeadCount) / float64(stats.SessionCount)
	}
	base := s.db.WithContext(ctx).Table("messages AS m").
		Joins("JOIN sessions AS s ON s.id = m.session_id").
		Where("s.tenant_id = ? AND s.deleted_at IS NULL AND s.description = ? AND m.deleted_at IS NULL AND m.role = ?", tenantID, marker, "assistant")
	if err := base.Where("m.feedback = ?", "up").Count(&stats.UpCount).Error; err != nil {
		return nil, err
	}
	if err := s.db.WithContext(ctx).Table("messages AS m").
		Joins("JOIN sessions AS s ON s.id = m.session_id").
		Where("s.tenant_id = ? AND s.deleted_at IS NULL AND s.description = ? AND m.deleted_at IS NULL AND m.role = ? AND m.feedback = ?", tenantID, marker, "assistant", "down").
		Count(&stats.DownCount).Error; err != nil {
		return nil, err
	}

	type pair struct {
		SessionID string
		Role      string
		CreatedAt time.Time
	}
	var rows []pair
	if err := s.db.WithContext(ctx).Table("messages AS m").
		Select("m.session_id, m.role, m.created_at").
		Joins("JOIN sessions AS s ON s.id = m.session_id").
		Where("s.tenant_id = ? AND s.deleted_at IS NULL AND s.description = ? AND m.deleted_at IS NULL", tenantID, marker).
		Order("m.created_at ASC").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	firstUser := map[string]time.Time{}
	var total int64
	var n int64
	for _, row := range rows {
		if row.Role == "user" {
			if _, ok := firstUser[row.SessionID]; !ok {
				firstUser[row.SessionID] = row.CreatedAt
			}
			continue
		}
		if row.Role != "assistant" {
			continue
		}
		start, ok := firstUser[row.SessionID]
		if !ok || row.CreatedAt.Before(start) {
			continue
		}
		total += row.CreatedAt.Sub(start).Milliseconds()
		n++
		delete(firstUser, row.SessionID)
	}
	if n > 0 {
		stats.FirstReplyMs = total / n
	}
	return stats, nil
}
