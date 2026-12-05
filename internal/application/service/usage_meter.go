package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// UsageMeterService records model calls and summarizes cost.
type UsageMeterService struct {
	db *gorm.DB
}

func NewUsageMeterService(db *gorm.DB) *UsageMeterService {
	return &UsageMeterService{db: db}
}

// Record stores one metered call for the tenant on the request context.
func (s *UsageMeterService) Record(ctx context.Context, rec api.UsageRecord) {
	if s == nil || s.db == nil {
		return
	}
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		return
	}
	sessionID, _ := types.SessionIDFromContext(ctx)
	purpose, _ := types.LLMCallMetadataFromContext(ctx)
	total := rec.Usage.TotalTokens
	if total == 0 {
		total = rec.Usage.PromptTokens + rec.Usage.CompletionTokens
	}
	kind := strings.TrimSpace(rec.Kind)
	if kind == "" {
		kind = "chat"
	}
	row := types.ModelUsageEvent{
		ID:               uuid.NewString(),
		TenantID:         tenantID,
		SessionID:        sessionID,
		Model:            strings.TrimSpace(rec.Model),
		Kind:             kind,
		Purpose:          purpose,
		PromptTokens:     rec.Usage.PromptTokens,
		CompletionTokens: rec.Usage.CompletionTokens,
		TotalTokens:      total,
		Estimated:        rec.Estimated,
		CreatedAt:        time.Now(),
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		logger.Warnf(ctx, "[Usage] record failed: %v", err)
	}
}

// Snapshot returns question volume, metered calls, and priced cost.
func (s *UsageMeterService) Snapshot(ctx context.Context, tenantID uint64, days int, now time.Time) (*types.UsageSnapshot, error) {
	if days != 7 && days != 30 {
		return nil, fmt.Errorf("days must be 7 or 30")
	}
	if now.IsZero() {
		now = time.Now()
	}
	since := now.AddDate(0, 0, -days)
	out := &types.UsageSnapshot{
		Days:   days,
		Models: []types.UsageModelRow{},
		Daily:  []types.UsageDailyRow{},
		Prices: []types.UsagePrice{},
	}

	answers := s.db.WithContext(ctx).Table("messages AS m").
		Joins("JOIN sessions AS s ON s.id = m.session_id").
		Where("s.tenant_id = ? AND s.deleted_at IS NULL AND s.kind = ?", tenantID, "").
		Where("(s.description IS NULL OR s.description NOT LIKE ?)", types.SkillMaintenanceSessionMarker+"%").
		Where("m.deleted_at IS NULL AND m.role = ? AND m.is_completed = ? AND "+sqlTimeAtOrAfter(s.db, "m.created_at"), "assistant", true, since)
	if err := answers.Count(&out.Questions).Error; err != nil {
		return nil, err
	}
	if err := s.addAnswerUsage(ctx, tenantID, since, out); err != nil {
		return nil, err
	}

	prices, err := s.listPrices(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out.Prices = prices
	priceByModel := map[string]types.UsagePrice{}
	for _, price := range prices {
		priceByModel[price.Model] = price
	}

	type modelRow struct {
		Model            string
		Kind             string
		Calls            int64
		PromptTokens     int64
		CompletionTokens int64
		TotalTokens      int64
		EstimatedCalls   int64
	}
	var models []modelRow
	if err := s.eventScope(ctx, tenantID, since).
		Select("model, kind, COUNT(*) AS calls, COALESCE(SUM(prompt_tokens),0) AS prompt_tokens, COALESCE(SUM(completion_tokens),0) AS completion_tokens, COALESCE(SUM(total_tokens),0) AS total_tokens, COALESCE(SUM(CASE WHEN estimated THEN 1 ELSE 0 END),0) AS estimated_calls").
		Group("model, kind").
		Order("total_tokens DESC").
		Scan(&models).Error; err != nil {
		return nil, err
	}

	var priced float64
	pricedAny := false
	for _, row := range models {
		item := types.UsageModelRow{
			Model: row.Model, Kind: row.Kind, Calls: row.Calls,
			PromptTokens: row.PromptTokens, CompletionTokens: row.CompletionTokens,
			TotalTokens: row.TotalTokens, EstimatedCalls: row.EstimatedCalls,
		}
		if price, ok := priceByModel[row.Model]; ok {
			cost := float64(row.PromptTokens)/1_000_000*price.InputPerMillion + float64(row.CompletionTokens)/1_000_000*price.OutputPerMillion
			item.Cost = &cost
			priced += cost
			pricedAny = true
		} else {
			out.UnpricedTokens += row.TotalTokens
		}
		out.Calls += row.Calls
		out.PromptTokens += row.PromptTokens
		out.CompletionTokens += row.CompletionTokens
		out.TotalTokens += row.TotalTokens
		out.EstimatedCalls += row.EstimatedCalls
		out.Models = append(out.Models, item)
	}
	if pricedAny {
		out.PricedCost = &priced
	}

	dayExpr := "date(created_at)"
	if s.db.Dialector.Name() == "postgres" {
		dayExpr = "to_char(created_at, 'YYYY-MM-DD')"
	}
	type dayRow struct {
		Day         string
		Calls       int64
		TotalTokens int64
	}
	var daysRows []dayRow
	if err := s.eventScope(ctx, tenantID, since).
		Select(dayExpr + " AS day, COUNT(*) AS calls, COALESCE(SUM(total_tokens),0) AS total_tokens").
		Group(dayExpr).
		Scan(&daysRows).Error; err != nil {
		return nil, err
	}
	byDay := map[string]dayRow{}
	for _, row := range daysRows {
		byDay[row.Day] = row
	}
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -(days - 1))
	for i := 0; i < days; i++ {
		day := start.AddDate(0, 0, i).Format("2006-01-02")
		row := byDay[day]
		out.Daily = append(out.Daily, types.UsageDailyRow{Date: day, Calls: row.Calls, TotalTokens: row.TotalTokens})
	}
	return out, nil
}

// SavePrice upserts one model price for the tenant.
func (s *UsageMeterService) SavePrice(ctx context.Context, tenantID uint64, model string, input, output float64) (*types.UsagePrice, error) {
	model = strings.TrimSpace(model)
	if model == "" {
		return nil, fmt.Errorf("model is required")
	}
	if input < 0 || output < 0 {
		return nil, fmt.Errorf("price must be zero or greater")
	}
	row := types.UsagePrice{
		TenantID: tenantID, Model: model,
		InputPerMillion: input, OutputPerMillion: output, UpdatedAt: time.Now(),
	}
	if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "model"}},
		DoUpdates: clause.AssignmentColumns([]string{"input_per_million", "output_per_million", "updated_at"}),
	}).Create(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *UsageMeterService) eventScope(ctx context.Context, tenantID uint64, since time.Time) *gorm.DB {
	return s.db.WithContext(ctx).Model(&types.ModelUsageEvent{}).
		Where("tenant_id = ? AND "+sqlTimeAtOrAfter(s.db, "created_at"), tenantID, since)
}

func (s *UsageMeterService) listPrices(ctx context.Context, tenantID uint64) ([]types.UsagePrice, error) {
	var rows []types.UsagePrice
	err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("model").Find(&rows).Error
	if rows == nil {
		rows = []types.UsagePrice{}
	}
	return rows, err
}

func (s *UsageMeterService) addAnswerUsage(ctx context.Context, tenantID uint64, since time.Time, out *types.UsageSnapshot) error {
	type row struct {
		Usage []byte
	}
	var rows []row
	err := s.db.WithContext(ctx).Table("messages AS m").
		Select("m.usage").
		Joins("JOIN sessions AS s ON s.id = m.session_id").
		Where("s.tenant_id = ? AND s.deleted_at IS NULL AND s.kind = ?", tenantID, "").
		Where("(s.description IS NULL OR s.description NOT LIKE ?)", types.SkillMaintenanceSessionMarker+"%").
		Where("m.deleted_at IS NULL AND m.role = ? AND m.is_completed = ? AND m.usage IS NOT NULL AND "+sqlTimeAtOrAfter(s.db, "m.created_at"), "assistant", true, since).
		Scan(&rows).Error
	if err != nil {
		return err
	}
	for _, item := range rows {
		if len(item.Usage) == 0 || string(item.Usage) == "null" {
			continue
		}
		var usage types.TokenUsage
		if json.Unmarshal(item.Usage, &usage) != nil {
			continue
		}
		out.AnswerPromptTokens += int64(usage.PromptTokens)
		out.AnswerCompletionTokens += int64(usage.CompletionTokens)
		total := usage.TotalTokens
		if total == 0 {
			total = usage.PromptTokens + usage.CompletionTokens
		}
		out.AnswerTotalTokens += int64(total)
	}
	return nil
}
