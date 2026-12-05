package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

const overviewFallbackNote = "fallback_rate is the share of answers that retrieved no knowledge base match; it is not an accuracy score"

// OverviewService aggregates existing chat, knowledge, and meeting rows.
type OverviewService struct {
	db *gorm.DB
}

// NewOverviewService builds the operating summary from the application database.
func NewOverviewService(db *gorm.DB) *OverviewService {
	return &OverviewService{db: db}
}

// Snapshot returns the admin operating summary for the last days (7 or 30).
func (s *OverviewService) Snapshot(ctx context.Context, tenantID uint64, days int, now time.Time) (*types.OverviewSnapshot, error) {
	if days != 7 && days != 30 {
		return nil, fmt.Errorf("days must be 7 or 30")
	}
	if now.IsZero() {
		now = time.Now()
	}
	since := now.AddDate(0, 0, -days)
	out := &types.OverviewSnapshot{
		Days:           days,
		DailyQuestions: []types.OverviewDailyCount{},
		SourceShares:   []types.OverviewSourceShare{},
		FallbackNote:   overviewFallbackNote,
	}

	kbIDs := s.db.WithContext(ctx).Table("knowledge_bases").
		Select("id").
		Where("tenant_id = ? AND deleted_at IS NULL AND is_temporary = ?", tenantID, false)
	if err := s.db.WithContext(ctx).Table("knowledge_bases").
		Where("tenant_id = ? AND deleted_at IS NULL AND is_temporary = ?", tenantID, false).
		Count(&out.KnowledgeBases).Error; err != nil {
		return nil, err
	}
	if err := s.db.WithContext(ctx).Table("knowledges").
		Where("tenant_id = ? AND deleted_at IS NULL AND knowledge_base_id IN (?)", tenantID, kbIDs).
		Count(&out.Documents).Error; err != nil {
		return nil, err
	}
	if err := s.db.WithContext(ctx).Table("chunks").
		Where("tenant_id = ? AND deleted_at IS NULL AND knowledge_base_id IN (?)", tenantID, kbIDs).
		Count(&out.Chunks).Error; err != nil {
		return nil, err
	}

	answers := s.answerScope(ctx, tenantID, since)
	if err := answers.Count(&out.Questions).Error; err != nil {
		return nil, err
	}
	if err := s.answerScope(ctx, tenantID, since).Where("m.is_fallback = ?", true).Count(&out.FallbackAnswers).Error; err != nil {
		return nil, err
	}
	if err := s.answerScope(ctx, tenantID, since).Where(citedReferencePredicate(s.db)).Count(&out.CitedAnswers).Error; err != nil {
		return nil, err
	}
	out.FallbackRate = ratio(out.FallbackAnswers, out.Questions)
	out.CitedRate = ratio(out.CitedAnswers, out.Questions)

	if err := s.answerScope(ctx, tenantID, since).Distinct("s.id").Count(&out.Sessions).Error; err != nil {
		return nil, err
	}
	active, err := s.activeUsers(ctx, tenantID, since)
	if err != nil {
		return nil, err
	}
	out.ActiveUsers = active

	daily, err := s.dailyQuestions(ctx, tenantID, since, now, days)
	if err != nil {
		return nil, err
	}
	out.DailyQuestions = daily

	shares, err := s.sourceShares(ctx, tenantID, since)
	if err != nil {
		return nil, err
	}
	out.SourceShares = shares

	today := now.Format("2006-01-02")
	if err := s.db.WithContext(ctx).Table("meeting_action_items").
		Where("tenant_id = ? AND deleted_at IS NULL AND status IN ? AND due_date IS NOT NULL AND due_date < ?",
			tenantID, []string{string(types.MeetingActionOpen), string(types.MeetingActionInProgress)}, today).
		Count(&out.OverdueActions).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (s *OverviewService) answerScope(ctx context.Context, tenantID uint64, since time.Time) *gorm.DB {
	return s.db.WithContext(ctx).Table("messages AS m").
		Joins("JOIN sessions AS s ON s.id = m.session_id").
		Where("s.tenant_id = ? AND s.deleted_at IS NULL AND s.kind = ?", tenantID, "").
		Where("(s.description IS NULL OR s.description NOT LIKE ?)", types.SkillMaintenanceSessionMarker+"%").
		Where("m.deleted_at IS NULL AND m.role = ? AND m.is_completed = ? AND "+sqlTimeAtOrAfter(s.db, "m.created_at"), "assistant", true, since)
}

func (s *OverviewService) activeUsers(ctx context.Context, tenantID uint64, since time.Time) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).Raw(`
		SELECT COUNT(DISTINCT actor) FROM (
			SELECT CASE
				WHEN ics.user_id IS NOT NULL AND ics.user_id <> '' THEN ics.user_id
				ELSE s.user_id
			END AS actor
			FROM messages m
			JOIN sessions s ON s.id = m.session_id
			LEFT JOIN im_channel_sessions ics ON ics.session_id = s.id
			WHERE s.tenant_id = ? AND s.deleted_at IS NULL AND s.kind = ''
			  AND (s.description IS NULL OR s.description NOT LIKE ?)
			  AND m.deleted_at IS NULL AND m.role = 'assistant' AND m.is_completed = ? AND ` + sqlTimeAtOrAfter(s.db, "m.created_at") + `
		) actors
		WHERE actor IS NOT NULL AND actor <> ''
	`, tenantID, types.SkillMaintenanceSessionMarker+"%", true, since).Scan(&count).Error
	return count, err
}

func (s *OverviewService) dailyQuestions(ctx context.Context, tenantID uint64, since, now time.Time, days int) ([]types.OverviewDailyCount, error) {
	dayExpr := "date(m.created_at)"
	if s.db.Dialector.Name() == "postgres" {
		dayExpr = "to_char(m.created_at, 'YYYY-MM-DD')"
	}
	type row struct {
		Day       string
		Questions int64
	}
	var rows []row
	err := s.answerScope(ctx, tenantID, since).
		Select(dayExpr + " AS day, COUNT(*) AS questions").
		Group(dayExpr).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	byDay := map[string]int64{}
	for _, r := range rows {
		byDay[r.Day] = r.Questions
	}
	out := make([]types.OverviewDailyCount, 0, days)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -(days - 1))
	for i := 0; i < days; i++ {
		day := start.AddDate(0, 0, i).Format("2006-01-02")
		out = append(out, types.OverviewDailyCount{Date: day, Questions: byDay[day]})
	}
	return out, nil
}

func (s *OverviewService) sourceShares(ctx context.Context, tenantID uint64, since time.Time) ([]types.OverviewSourceShare, error) {
	type row struct {
		SessionID   string
		Description string
		UserID      string
		Platform    string
	}
	var rows []row
	err := s.db.WithContext(ctx).Table("sessions AS s").
		Select("s.id AS session_id, s.description, s.user_id, ics.platform").
		Joins("LEFT JOIN im_channel_sessions ics ON ics.session_id = s.id").
		Where("s.tenant_id = ? AND s.deleted_at IS NULL AND s.kind = ?", tenantID, "").
		Where("(s.description IS NULL OR s.description NOT LIKE ?)", types.SkillMaintenanceSessionMarker+"%").
		Where(`EXISTS (
			SELECT 1 FROM messages m
			WHERE m.session_id = s.id AND m.deleted_at IS NULL
			  AND m.role = 'assistant' AND m.is_completed = ? AND `+sqlTimeAtOrAfter(s.db, "m.created_at")+`
		)`, true, since).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	counts := map[string]int64{}
	seen := map[string]struct{}{}
	for _, r := range rows {
		if _, ok := seen[r.SessionID]; ok {
			continue
		}
		seen[r.SessionID] = struct{}{}
		counts[classifyOverviewSource(r.Description, r.UserID, r.Platform)]++
	}
	out := make([]types.OverviewSourceShare, 0, len(counts))
	for source, n := range counts {
		out = append(out, types.OverviewSourceShare{Source: source, Sessions: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Sessions == out[j].Sessions {
			return out[i].Source < out[j].Source
		}
		return out[i].Sessions > out[j].Sessions
	})
	return out, nil
}

func classifyOverviewSource(description, userID, platform string) string {
	if strings.TrimSpace(platform) != "" {
		return strings.ToLower(strings.TrimSpace(platform))
	}
	if strings.HasPrefix(description, types.EmbedSessionMarkerPrefix) {
		return "embed"
	}
	if types.IsAPISessionOwnerID(userID) {
		return "api"
	}
	return "web"
}

func citedReferencePredicate(db *gorm.DB) string {
	cast := "CAST(m.knowledge_references AS TEXT)"
	if db.Dialector.Name() == "postgres" {
		cast = "m.knowledge_references::text"
	}
	newline := "char(10)"
	carriage := "char(13)"
	if db.Dialector.Name() == "postgres" {
		newline = "chr(10)"
		carriage = "chr(13)"
	}
	normalized := "REPLACE(REPLACE(REPLACE(" + cast + ", ' ', ''), " + newline + ", ''), " + carriage + ", '')"
	return normalized + " LIKE '[%' AND " + normalized + " <> '[]' AND " + normalized + " <> '' AND " + cast + " IS NOT NULL"
}

func sqlTimeAtOrAfter(db *gorm.DB, column string) string {
	if db.Dialector.Name() == "postgres" {
		return column + " >= ?"
	}
	return "datetime(" + column + ") >= datetime(?)"
}

func ratio(part, total int64) *float64 {
	if total == 0 {
		return nil
	}
	v := float64(part) / float64(total)
	return &v
}
