package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const gapLookbackDays = 30

// KnowledgeGapService clusters fallback questions and records how they were handled.
type KnowledgeGapService struct {
	db            *gorm.DB
	contributions interfaces.ContributionService
}

func NewKnowledgeGapService(db *gorm.DB, contributions interfaces.ContributionService) *KnowledgeGapService {
	return &KnowledgeGapService{db: db, contributions: contributions}
}

type gapScanRow struct {
	MessageID string
	SessionID string
	RequestID string
	Question  string
	CreatedAt time.Time
}

type gapStateRow struct {
	QuestionKey    string
	Question       string
	Status         string
	ContributionID string
	Assignee       string
}

// List returns clustered fallback questions for the last 30 days.
func (s *KnowledgeGapService) List(ctx context.Context, tenantID uint64, status string, now time.Time) ([]types.KnowledgeGap, error) {
	if now.IsZero() {
		now = time.Now()
	}
	gaps, err := s.cluster(ctx, tenantID, now)
	if err != nil {
		return nil, err
	}
	status = strings.TrimSpace(status)
	if status == "" || status == "all" {
		return gaps, nil
	}
	out := make([]types.KnowledgeGap, 0, len(gaps))
	for _, gap := range gaps {
		if gap.Status == status {
			out = append(out, gap)
		}
	}
	return out, nil
}

// PendingCount is the number of open gaps.
func (s *KnowledgeGapService) PendingCount(ctx context.Context, tenantID uint64, now time.Time) (int, error) {
	gaps, err := s.List(ctx, tenantID, types.GapStatusOpen, now)
	if err != nil {
		return 0, err
	}
	return len(gaps), nil
}

// Draft files a contribution for one gap and marks it drafted.
func (s *KnowledgeGapService) Draft(ctx context.Context, tenantID uint64, key, userID string) (*types.KnowledgeGap, error) {
	gap, err := s.find(ctx, tenantID, key)
	if err != nil {
		return nil, err
	}
	title := gap.Question
	if len([]rune(title)) > types.ContributionTitleMaxRunes {
		title = string([]rune(title)[:types.ContributionTitleMaxRunes])
	}
	content := fmt.Sprintf("问题：%s\n出现次数：%d\n待补充答案：\n", gap.Question, gap.Count)
	created, err := s.contributions.Submit(ctx, &types.SubmitContributionRequest{
		Title:           title,
		Content:         content,
		SourceSessionID: gap.SessionID,
		SourceMessageID: gap.MessageID,
	})
	if err != nil {
		return nil, err
	}
	if err := s.saveState(ctx, tenantID, gap, types.GapStatusDrafted, created.ID, gap.Assignee, userID); err != nil {
		return nil, err
	}
	gap.Status = types.GapStatusDrafted
	gap.ContributionID = created.ID
	return gap, nil
}

// Assign records who should fill the missing knowledge.
func (s *KnowledgeGapService) Assign(ctx context.Context, tenantID uint64, key, assignee, userID string) (*types.KnowledgeGap, error) {
	assignee = strings.TrimSpace(assignee)
	if assignee == "" {
		return nil, fmt.Errorf("assignee is required")
	}
	if len([]rune(assignee)) > 128 {
		return nil, fmt.Errorf("assignee is too long")
	}
	gap, err := s.find(ctx, tenantID, key)
	if err != nil {
		return nil, err
	}
	if err := s.saveState(ctx, tenantID, gap, types.GapStatusAssigned, gap.ContributionID, assignee, userID); err != nil {
		return nil, err
	}
	gap.Status = types.GapStatusAssigned
	gap.Assignee = assignee
	return gap, nil
}

// Ignore marks a gap as intentionally left unhandled.
func (s *KnowledgeGapService) Ignore(ctx context.Context, tenantID uint64, key, userID string) (*types.KnowledgeGap, error) {
	gap, err := s.find(ctx, tenantID, key)
	if err != nil {
		return nil, err
	}
	if err := s.saveState(ctx, tenantID, gap, types.GapStatusIgnored, gap.ContributionID, gap.Assignee, userID); err != nil {
		return nil, err
	}
	gap.Status = types.GapStatusIgnored
	return gap, nil
}

func (s *KnowledgeGapService) find(ctx context.Context, tenantID uint64, key string) (*types.KnowledgeGap, error) {
	gaps, err := s.List(ctx, tenantID, "all", time.Now())
	if err != nil {
		return nil, err
	}
	for i := range gaps {
		if gaps[i].QuestionKey == key {
			return &gaps[i], nil
		}
	}
	return nil, fmt.Errorf("knowledge gap not found")
}

func (s *KnowledgeGapService) cluster(ctx context.Context, tenantID uint64, now time.Time) ([]types.KnowledgeGap, error) {
	since := now.AddDate(0, 0, -gapLookbackDays)
	var rows []gapScanRow
	err := s.db.WithContext(ctx).Raw(`
		SELECT a.id AS message_id, a.session_id, a.request_id, COALESCE(u.content, '') AS question, a.created_at
		FROM messages a
		JOIN sessions s ON s.id = a.session_id
		LEFT JOIN messages u ON u.session_id = a.session_id AND u.request_id = a.request_id AND u.role = 'user' AND u.deleted_at IS NULL
		WHERE s.tenant_id = ? AND s.deleted_at IS NULL AND s.kind = ''
		  AND (s.description IS NULL OR s.description NOT LIKE ?)
		  AND a.deleted_at IS NULL AND a.role = 'assistant' AND a.is_completed = ? AND a.is_fallback = ?
		  AND a.request_id <> ''
		  AND `+sqlTimeAtOrAfter(s.db, "a.created_at"),
		tenantID, types.SkillMaintenanceSessionMarker+"%", true, true, since,
	).Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	grouped := map[string]*types.KnowledgeGap{}
	for _, row := range rows {
		key := gapKey(row.Question)
		if key == "" {
			continue
		}
		current, ok := grouped[key]
		if !ok {
			grouped[key] = &types.KnowledgeGap{
				QuestionKey: key,
				Question:    strings.TrimSpace(row.Question),
				Count:       1,
				LastAskedAt: row.CreatedAt,
				SessionID:   row.SessionID,
				MessageID:   row.MessageID,
				Status:      types.GapStatusOpen,
			}
			continue
		}
		current.Count++
		if row.CreatedAt.After(current.LastAskedAt) {
			current.LastAskedAt = row.CreatedAt
			current.SessionID = row.SessionID
			current.MessageID = row.MessageID
			current.Question = strings.TrimSpace(row.Question)
		}
	}

	var states []gapStateRow
	if err := s.db.WithContext(ctx).Table("knowledge_gap_states").
		Select("question_key, question, status, contribution_id, assignee").
		Where("tenant_id = ?", tenantID).
		Scan(&states).Error; err != nil {
		return nil, err
	}
	for _, state := range states {
		gap, ok := grouped[state.QuestionKey]
		if !ok {
			continue
		}
		if state.Status != "" {
			gap.Status = state.Status
		}
		gap.ContributionID = state.ContributionID
		gap.Assignee = state.Assignee
	}

	out := make([]types.KnowledgeGap, 0, len(grouped))
	for _, gap := range grouped {
		out = append(out, *gap)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].LastAskedAt.After(out[j].LastAskedAt)
	})
	return out, nil
}

func (s *KnowledgeGapService) saveState(ctx context.Context, tenantID uint64, gap *types.KnowledgeGap, status, contributionID, assignee, userID string) error {
	row := map[string]any{
		"tenant_id":       tenantID,
		"question_key":    gap.QuestionKey,
		"question":        gap.Question,
		"status":          status,
		"contribution_id": contributionID,
		"assignee":        assignee,
		"updated_by":      userID,
		"updated_at":      time.Now(),
	}
	return s.db.WithContext(ctx).Table("knowledge_gap_states").Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "question_key"}},
		DoUpdates: clause.AssignmentColumns([]string{"question", "status", "contribution_id", "assignee", "updated_by", "updated_at"}),
	}).Create(row).Error
}

func gapKey(question string) string {
	question = strings.ToLower(strings.TrimSpace(question))
	var b strings.Builder
	space := false
	for _, r := range question {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	key := b.String()
	runes := []rune(key)
	if len(runes) > 512 {
		key = string(runes[:512])
	}
	return key
}
