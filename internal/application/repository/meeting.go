package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// meetingRepository persists meetings, their action items and risks.
//
// It is written to behave the same on PostgreSQL and SQLite (Lite edition):
//   - every statement carries "tenant_id = ?";
//   - every state transition is ONE conditional UPDATE whose WHERE clause names
//     the allowed source states, so two concurrent callers cannot both win;
//   - a multi-statement transaction always starts with a write. On PostgreSQL
//     that write takes the meeting row lock, on SQLite it takes the database
//     write lock up front, which avoids the read-then-write upgrade that WAL
//     mode rejects with SQLITE_BUSY_SNAPSHOT;
//   - every timestamp that is compared in SQL is written and compared in UTC.
type meetingRepository struct {
	db  *gorm.DB
	now func() time.Time
}

// NewMeetingRepository constructs the production meeting repository backed by
// the shared GORM connection.
func NewMeetingRepository(db *gorm.DB) interfaces.MeetingRepository {
	return &meetingRepository{db: db, now: func() time.Time { return time.Now().UTC() }}
}

// meetingErrorTextMaxRunes bounds generation_error / archive_error so a huge
// upstream error body cannot bloat the row.
const meetingErrorTextMaxRunes = 2000

// editableMeetingStatuses are the states in which content may be edited; it
// mirrors types.Meeting.CanEditContent.
var editableMeetingStatuses = []string{
	string(types.MeetingStatusDraft),
	string(types.MeetingStatusGenerated),
	string(types.MeetingStatusFailed),
}

func truncateMeetingError(s string) string {
	if utf8.RuneCountInString(s) <= meetingErrorTextMaxRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:meetingErrorTextMaxRunes])
}

// meetingTranscriptDigest returns the SHA-256 hex digest and the rune count of
// a transcript. An empty transcript has an empty digest, matching the column
// default.
func meetingTranscriptDigest(text string) (string, int) {
	if text == "" {
		return "", 0
	}
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:]), utf8.RuneCountInString(text)
}

// escapeLike escapes the LIKE wildcards so a keyword is matched literally.
func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

func isMissing(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }

// meetingState loads the few columns needed to explain why a conditional
// UPDATE matched nothing. A missing or foreign-tenant meeting is
// ErrMeetingNotFound.
func meetingState(db *gorm.DB, tenantID uint64, id string) (*types.Meeting, error) {
	var m types.Meeting
	err := db.Select("id", "status", "archive_status", "generation_started_at", "updated_at").
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Take(&m).Error
	if isMissing(err) {
		return nil, types.ErrMeetingNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load meeting state: %w", err)
	}
	return &m, nil
}

// ---------------------------------------------------------------------------
// Meetings
// ---------------------------------------------------------------------------

func (r *meetingRepository) CreateMeeting(ctx context.Context, m *types.Meeting) error {
	if m == nil || m.TenantID == 0 {
		return fmt.Errorf("%w: tenant is required", types.ErrMeetingInvalidInput)
	}
	if m.MeetingDate.IsZero() {
		return fmt.Errorf("%w: meeting_date is required", types.ErrMeetingInvalidInput)
	}
	m.TranscriptHash, m.TranscriptLength = meetingTranscriptDigest(m.RawTranscript)
	now := r.now()
	if m.CreatedAt.IsZero() {
		m.CreatedAt = now
	}
	if m.UpdatedAt.IsZero() {
		m.UpdatedAt = now
	}
	if err := r.db.WithContext(ctx).Create(m).Error; err != nil {
		return fmt.Errorf("create meeting: %w", err)
	}
	return nil
}

func (r *meetingRepository) GetMeeting(ctx context.Context, tenantID uint64, id string) (*types.Meeting, error) {
	return getMeeting(r.db.WithContext(ctx), tenantID, id)
}

func getMeeting(db *gorm.DB, tenantID uint64, id string) (*types.Meeting, error) {
	var m types.Meeting
	err := db.Where("tenant_id = ? AND id = ?", tenantID, id).Take(&m).Error
	if isMissing(err) {
		return nil, types.ErrMeetingNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get meeting: %w", err)
	}
	return &m, nil
}

func (r *meetingRepository) GetMeetingDetail(ctx context.Context, tenantID uint64, id string) (*types.Meeting, error) {
	m, err := r.GetMeeting(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if m.ActionItems, err = r.ListActionItems(ctx, tenantID, id); err != nil {
		return nil, err
	}
	if m.Risks, err = r.ListRisks(ctx, tenantID, id); err != nil {
		return nil, err
	}
	return m, nil
}

// meetingListColumns is the list projection. It deliberately leaves out
// raw_transcript, raw_ai_output, discussions and conclusions.
const meetingListColumns = "id, title, meeting_date, project_name, customer_name, department_name, " +
	"status, archive_status, archived_kb_id, archived_knowledge_id, created_by, created_at, updated_at"

func (r *meetingRepository) ListMeetings(
	ctx context.Context,
	tenantID uint64,
	filter *types.MeetingListFilter,
) ([]*types.MeetingListItem, int64, error) {
	if filter == nil {
		filter = &types.MeetingListFilter{}
	}
	from, to, err := filter.DateRange()
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %v", types.ErrMeetingInvalidInput, err)
	}

	scoped := func() *gorm.DB {
		q := r.db.WithContext(ctx).Model(&types.Meeting{}).Where("tenant_id = ?", tenantID)
		if filter.Status != "" {
			q = q.Where("status = ?", filter.Status)
		}
		if filter.ArchiveStatus != "" {
			q = q.Where("archive_status = ?", filter.ArchiveStatus)
		}
		if filter.ProjectName != "" {
			q = q.Where("project_name = ?", filter.ProjectName)
		}
		if filter.CustomerName != "" {
			q = q.Where("customer_name = ?", filter.CustomerName)
		}
		if filter.DepartmentName != "" {
			q = q.Where("department_name = ?", filter.DepartmentName)
		}
		if from != nil {
			q = q.Where("meeting_date >= ?", from.String())
		}
		if to != nil {
			q = q.Where("meeting_date <= ?", to.String())
		}
		if kw := strings.TrimSpace(filter.Keyword); kw != "" {
			pattern := "%" + strings.ToLower(escapeLike(kw)) + "%"
			q = q.Where(`(LOWER(title) LIKE ? ESCAPE '\' OR LOWER(summary) LIKE ? ESCAPE '\')`, pattern, pattern)
		}
		return q
	}

	var total int64
	if err := scoped().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count meetings: %w", err)
	}

	items := make([]*types.MeetingListItem, 0)
	if total == 0 {
		return items, 0, nil
	}
	err = scoped().
		Select(meetingListColumns).
		Order("meeting_date DESC, created_at DESC, id DESC").
		Offset(filter.Offset()).
		Limit(filter.Limit()).
		Scan(&items).Error
	if err != nil {
		return nil, 0, fmt.Errorf("list meetings: %w", err)
	}
	if len(items) == 0 {
		return items, total, nil
	}

	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	if err := r.fillListCounts(ctx, tenantID, ids, items); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

type meetingChildCount struct {
	MeetingID  string
	Total      int
	Unassigned int
}

// fillListCounts fills the three list counters with one grouped query per
// child table, never one query per meeting.
func (r *meetingRepository) fillListCounts(
	ctx context.Context,
	tenantID uint64,
	ids []string,
	items []*types.MeetingListItem,
) error {
	var actionCounts []meetingChildCount
	err := r.db.WithContext(ctx).Model(&types.MeetingActionItem{}).
		Select("meeting_id, COUNT(*) AS total, "+
			"COALESCE(SUM(CASE WHEN assignee_status <> ? THEN 1 ELSE 0 END), 0) AS unassigned",
			string(types.MeetingAssigneeAssigned)).
		Where("tenant_id = ? AND meeting_id IN ?", tenantID, ids).
		Group("meeting_id").
		Scan(&actionCounts).Error
	if err != nil {
		return fmt.Errorf("count meeting action items: %w", err)
	}

	var riskCounts []meetingChildCount
	err = r.db.WithContext(ctx).Model(&types.MeetingRisk{}).
		Select("meeting_id, COUNT(*) AS total").
		Where("tenant_id = ? AND meeting_id IN ?", tenantID, ids).
		Group("meeting_id").
		Scan(&riskCounts).Error
	if err != nil {
		return fmt.Errorf("count meeting risks: %w", err)
	}

	actions := make(map[string]meetingChildCount, len(actionCounts))
	for _, c := range actionCounts {
		actions[c.MeetingID] = c
	}
	risks := make(map[string]meetingChildCount, len(riskCounts))
	for _, c := range riskCounts {
		risks[c.MeetingID] = c
	}
	for _, it := range items {
		it.ActionItemCount = actions[it.ID].Total
		it.UnassignedActionCount = actions[it.ID].Unassigned
		it.RiskCount = risks[it.ID].Total
	}
	return nil
}

func (r *meetingRepository) UpdateMeetingContent(ctx context.Context, m *types.Meeting) error {
	if m == nil || m.TenantID == 0 || m.ID == "" {
		return fmt.Errorf("%w: tenant and meeting id are required", types.ErrMeetingInvalidInput)
	}
	if m.MeetingDate.IsZero() {
		return fmt.Errorf("%w: meeting_date is required", types.ErrMeetingInvalidInput)
	}
	if m.Participants == nil {
		m.Participants = types.StringArray{}
	}
	hash, length := meetingTranscriptDigest(m.RawTranscript)
	m.TranscriptHash, m.TranscriptLength = hash, length
	m.UpdatedAt = r.now()

	res := r.db.WithContext(ctx).Model(&types.Meeting{}).
		Where("tenant_id = ? AND id = ? AND status IN ?", m.TenantID, m.ID, editableMeetingStatuses).
		Updates(map[string]any{
			"title":             m.Title,
			"meeting_date":      m.MeetingDate,
			"project_name":      m.ProjectName,
			"customer_name":     m.CustomerName,
			"department_name":   m.DepartmentName,
			"participants":      m.Participants,
			"raw_transcript":    m.RawTranscript,
			"transcript_hash":   hash,
			"transcript_length": length,
			"summary":           m.Summary,
			"discussions":       m.Discussions,
			"conclusions":       m.Conclusions,
			"updated_by":        m.UpdatedBy,
			"updated_at":        m.UpdatedAt,
		})
	if res.Error != nil {
		return fmt.Errorf("update meeting content: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return r.explainMiss(ctx, m.TenantID, m.ID, nil)
	}
	return nil
}

// explainMiss turns "the conditional UPDATE matched nothing" into the right
// sentinel: a missing meeting is ErrMeetingNotFound; otherwise the optional
// pick function may choose a specific error from the current state, and
// ErrMeetingInvalidState is the fallback.
func (r *meetingRepository) explainMiss(
	ctx context.Context,
	tenantID uint64,
	id string,
	pick func(*types.Meeting) error,
) error {
	return explainMiss(r.db.WithContext(ctx), tenantID, id, pick)
}

func explainMiss(db *gorm.DB, tenantID uint64, id string, pick func(*types.Meeting) error) error {
	state, err := meetingState(db, tenantID, id)
	if err != nil {
		return err
	}
	if pick != nil {
		if specific := pick(state); specific != nil {
			return specific
		}
	}
	return types.ErrMeetingInvalidState
}

func (r *meetingRepository) DeleteMeeting(ctx context.Context, tenantID uint64, id string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Where("tenant_id = ? AND id = ?", tenantID, id).Delete(&types.Meeting{})
		if res.Error != nil {
			return fmt.Errorf("delete meeting: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return types.ErrMeetingNotFound
		}
		if err := tx.Where("tenant_id = ? AND meeting_id = ?", tenantID, id).
			Delete(&types.MeetingActionItem{}).Error; err != nil {
			return fmt.Errorf("delete meeting action items: %w", err)
		}
		if err := tx.Where("tenant_id = ? AND meeting_id = ?", tenantID, id).
			Delete(&types.MeetingRisk{}).Error; err != nil {
			return fmt.Errorf("delete meeting risks: %w", err)
		}
		return nil
	})
}

// ---------------------------------------------------------------------------
// Generation
// ---------------------------------------------------------------------------

func (r *meetingRepository) BeginGeneration(
	ctx context.Context,
	start *types.MeetingGenerationStart,
) (*types.Meeting, error) {
	if start == nil || start.TenantID == 0 || start.MeetingID == "" {
		return nil, fmt.Errorf("%w: tenant and meeting id are required", types.ErrMeetingInvalidInput)
	}
	now := start.Now.UTC()
	if start.Now.IsZero() {
		now = r.now()
	}
	staleBefore := start.StaleBefore.UTC()

	var claimed *types.Meeting
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&types.Meeting{}).
			Where("tenant_id = ? AND id = ?", start.TenantID, start.MeetingID).
			Where("(status IN ? OR (status = ? AND (generation_started_at IS NULL OR generation_started_at < ?)))",
				editableMeetingStatuses, string(types.MeetingStatusGenerating), staleBefore).
			Updates(map[string]any{
				"status":                string(types.MeetingStatusGenerating),
				"generation_version":    gorm.Expr("generation_version + 1"),
				"model_id":              start.ModelID,
				"last_task_id":          "",
				"generation_started_at": now,
				"generation_error":      "",
				"updated_by":            start.UpdatedBy,
				"updated_at":            now,
			})
		if res.Error != nil {
			return fmt.Errorf("begin generation: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return explainMiss(tx, start.TenantID, start.MeetingID, func(s *types.Meeting) error {
				if s.Status == types.MeetingStatusGenerating {
					return types.ErrMeetingGenerating
				}
				return nil
			})
		}
		m, err := getMeeting(tx, start.TenantID, start.MeetingID)
		if err != nil {
			return err
		}
		claimed = m
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

func (r *meetingRepository) SetGenerationTaskID(
	ctx context.Context,
	tenantID uint64,
	id string,
	version int,
	taskID string,
) error {
	res := r.db.WithContext(ctx).Model(&types.Meeting{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND generation_version = ?",
			tenantID, id, string(types.MeetingStatusGenerating), version).
		Updates(map[string]any{"last_task_id": taskID, "updated_at": r.now()})
	if res.Error != nil {
		return fmt.Errorf("set generation task id: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return r.staleOrMissing(ctx, tenantID, id)
	}
	return nil
}

// staleOrMissing is the miss explanation of the generation fence: the meeting
// does not exist, or it has moved on from the generation that is reporting.
func (r *meetingRepository) staleOrMissing(ctx context.Context, tenantID uint64, id string) error {
	return staleOrMissing(r.db.WithContext(ctx), tenantID, id)
}

func (r *meetingRepository) ApplyGeneration(ctx context.Context, result *types.MeetingGenerationResult) error {
	if result == nil || result.TenantID == 0 || result.MeetingID == "" {
		return fmt.Errorf("%w: tenant and meeting id are required", types.ErrMeetingInvalidInput)
	}
	now := r.now()
	generatedAt := result.GeneratedAt.UTC()
	if result.GeneratedAt.IsZero() {
		generatedAt = now
	}

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The fenced meeting UPDATE is the first statement: it takes the row
		// lock, so nothing below can interleave with another transition.
		res := tx.Model(&types.Meeting{}).
			Where("tenant_id = ? AND id = ? AND status = ? AND generation_version = ?",
				result.TenantID, result.MeetingID, string(types.MeetingStatusGenerating), result.GenerationVersion).
			Updates(map[string]any{
				"status":           string(types.MeetingStatusGenerated),
				"summary":          result.Summary,
				"discussions":      result.Discussions,
				"conclusions":      result.Conclusions,
				"raw_ai_output":    result.RawAIOutput,
				"model_id":         result.ModelID,
				"generated_at":     generatedAt,
				"generation_error": "",
				"updated_at":       now,
			})
		if res.Error != nil {
			return fmt.Errorf("apply generation: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return staleOrMissing(tx, result.TenantID, result.MeetingID)
		}

		if err := tx.Where("tenant_id = ? AND meeting_id = ?", result.TenantID, result.MeetingID).
			Delete(&types.MeetingActionItem{}).Error; err != nil {
			return fmt.Errorf("replace action items: %w", err)
		}
		if err := tx.Where("tenant_id = ? AND meeting_id = ?", result.TenantID, result.MeetingID).
			Delete(&types.MeetingRisk{}).Error; err != nil {
			return fmt.Errorf("replace risks: %w", err)
		}

		for i, item := range result.ActionItems {
			item.TenantID = result.TenantID
			item.MeetingID = result.MeetingID
			item.SortOrder = i + 1
			item.ID = ""
			item.CreatedAt, item.UpdatedAt = now, now
		}
		for i, risk := range result.Risks {
			risk.TenantID = result.TenantID
			risk.MeetingID = result.MeetingID
			risk.SortOrder = i + 1
			risk.ID = ""
			risk.CreatedAt, risk.UpdatedAt = now, now
		}
		if len(result.ActionItems) > 0 {
			if err := tx.CreateInBatches(result.ActionItems, 100).Error; err != nil {
				return fmt.Errorf("insert action items: %w", err)
			}
		}
		if len(result.Risks) > 0 {
			if err := tx.CreateInBatches(result.Risks, 100).Error; err != nil {
				return fmt.Errorf("insert risks: %w", err)
			}
		}
		return nil
	})
}

func staleOrMissing(db *gorm.DB, tenantID uint64, id string) error {
	if _, err := meetingState(db, tenantID, id); err != nil {
		return err
	}
	return types.ErrMeetingStaleGeneration
}

func (r *meetingRepository) FailGeneration(
	ctx context.Context,
	tenantID uint64,
	id string,
	version int,
	reason string,
) error {
	res := r.db.WithContext(ctx).Model(&types.Meeting{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND generation_version = ?",
			tenantID, id, string(types.MeetingStatusGenerating), version).
		Updates(map[string]any{
			"status":           string(types.MeetingStatusFailed),
			"generation_error": truncateMeetingError(reason),
			"updated_at":       r.now(),
		})
	if res.Error != nil {
		return fmt.Errorf("fail generation: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return r.staleOrMissing(ctx, tenantID, id)
	}
	return nil
}

func (r *meetingRepository) HasManualEdits(ctx context.Context, tenantID uint64, meetingID string) (bool, error) {
	if _, err := meetingState(r.db.WithContext(ctx), tenantID, meetingID); err != nil {
		return false, err
	}
	for _, model := range []any{&types.MeetingActionItem{}, &types.MeetingRisk{}} {
		var n int64
		err := r.db.WithContext(ctx).Model(model).
			Where("tenant_id = ? AND meeting_id = ?", tenantID, meetingID).
			Where("is_edited = ? OR source = ?", true, string(types.MeetingItemSourceManual)).
			Limit(1).
			Count(&n).Error
		if err != nil {
			return false, fmt.Errorf("check manual edits: %w", err)
		}
		if n > 0 {
			return true, nil
		}
	}
	return false, nil
}

// ---------------------------------------------------------------------------
// Confirmation
// ---------------------------------------------------------------------------

func (r *meetingRepository) ConfirmMeeting(
	ctx context.Context,
	tenantID uint64,
	id, userID string,
	at time.Time,
) error {
	at = at.UTC()
	res := r.db.WithContext(ctx).Model(&types.Meeting{}).
		Where("tenant_id = ? AND id = ? AND status = ?", tenantID, id, string(types.MeetingStatusGenerated)).
		Updates(map[string]any{
			"status":       string(types.MeetingStatusConfirmed),
			"confirmed_by": userID,
			"confirmed_at": at,
			"updated_by":   userID,
			"updated_at":   r.now(),
		})
	if res.Error != nil {
		return fmt.Errorf("confirm meeting: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return r.explainMiss(ctx, tenantID, id, nil)
	}
	return nil
}

func (r *meetingRepository) UnconfirmMeeting(ctx context.Context, tenantID uint64, id, userID string) error {
	now := r.now()
	staleBefore := now.Add(-types.MeetingArchiveStaleAfter)
	// A fresh archive run must finish first, otherwise CompleteArchive would
	// land on a meeting that is no longer confirmed.
	res := r.db.WithContext(ctx).Model(&types.Meeting{}).
		Where("tenant_id = ? AND id = ? AND status IN ?", tenantID, id,
			[]string{string(types.MeetingStatusConfirmed), string(types.MeetingStatusArchived)}).
		Where("(archive_status <> ? OR updated_at < ?)", string(types.MeetingArchiveArchiving), staleBefore).
		Updates(map[string]any{
			"status":         string(types.MeetingStatusGenerated),
			"confirmed_by":   "",
			"confirmed_at":   nil,
			"archive_status": string(types.MeetingArchiveNotArchived),
			"archive_error":  "",
			"updated_by":     userID,
			"updated_at":     now,
		})
	if res.Error != nil {
		return fmt.Errorf("unconfirm meeting: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return r.explainMiss(ctx, tenantID, id, func(s *types.Meeting) error {
			if s.ArchiveStatus == types.MeetingArchiveArchiving {
				return types.ErrMeetingArchiving
			}
			return nil
		})
	}
	return nil
}

// ---------------------------------------------------------------------------
// Archiving
// ---------------------------------------------------------------------------

func (r *meetingRepository) BeginArchive(
	ctx context.Context,
	tenantID uint64,
	id, userID string,
	staleBefore time.Time,
) (*types.Meeting, error) {
	now := r.now()
	staleBefore = staleBefore.UTC()

	var claimed *types.Meeting
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&types.Meeting{}).
			Where("tenant_id = ? AND id = ? AND status = ?", tenantID, id, string(types.MeetingStatusConfirmed)).
			Where("(archive_status <> ? OR updated_at < ?)", string(types.MeetingArchiveArchiving), staleBefore).
			Updates(map[string]any{
				"archive_status": string(types.MeetingArchiveArchiving),
				"archive_error":  "",
				"updated_by":     userID,
				"updated_at":     now,
			})
		if res.Error != nil {
			return fmt.Errorf("begin archive: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return explainMiss(tx, tenantID, id, func(s *types.Meeting) error {
				switch s.Status {
				case types.MeetingStatusConfirmed:
					return types.ErrMeetingArchiving
				case types.MeetingStatusArchived:
					return types.ErrMeetingInvalidState
				default:
					return types.ErrMeetingNotConfirmed
				}
			})
		}
		m, err := getMeeting(tx, tenantID, id)
		if err != nil {
			return err
		}
		claimed = m
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

func (r *meetingRepository) SetArchiveTarget(
	ctx context.Context,
	tenantID uint64,
	id, kbID, knowledgeID string,
) error {
	if tenantID == 0 || id == "" || kbID == "" || knowledgeID == "" {
		return fmt.Errorf("%w: tenant, meeting, knowledge base and knowledge ids are required",
			types.ErrMeetingInvalidInput)
	}
	// updated_at doubles as the heartbeat of a running archive (see
	// types.MeetingArchiveStaleAfter), so recording progress also keeps a slow
	// run from being taken over.
	res := r.db.WithContext(ctx).Model(&types.Meeting{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND archive_status = ?",
			tenantID, id, string(types.MeetingStatusConfirmed), string(types.MeetingArchiveArchiving)).
		Updates(map[string]any{
			"archived_kb_id":        kbID,
			"archived_knowledge_id": knowledgeID,
			"updated_at":            r.now(),
		})
	if res.Error != nil {
		return fmt.Errorf("set archive target: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return r.explainMiss(ctx, tenantID, id, nil)
	}
	return nil
}

func (r *meetingRepository) CompleteArchive(ctx context.Context, c *types.MeetingArchiveCompletion) error {
	if c == nil || c.TenantID == 0 || c.MeetingID == "" {
		return fmt.Errorf("%w: tenant and meeting id are required", types.ErrMeetingInvalidInput)
	}
	archivedAt := c.ArchivedAt.UTC()
	if c.ArchivedAt.IsZero() {
		archivedAt = r.now()
	}
	res := r.db.WithContext(ctx).Model(&types.Meeting{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND archive_status = ?",
			c.TenantID, c.MeetingID, string(types.MeetingStatusConfirmed), string(types.MeetingArchiveArchiving)).
		Updates(map[string]any{
			"status":                string(types.MeetingStatusArchived),
			"archive_status":        string(types.MeetingArchiveArchived),
			"archived_kb_id":        c.KnowledgeBaseID,
			"archived_knowledge_id": c.KnowledgeID,
			"archived_at":           archivedAt,
			"archive_error":         "",
			"updated_at":            r.now(),
		})
	if res.Error != nil {
		return fmt.Errorf("complete archive: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return r.explainMiss(ctx, c.TenantID, c.MeetingID, nil)
	}
	return nil
}

func (r *meetingRepository) FailArchive(ctx context.Context, tenantID uint64, id, reason string) error {
	res := r.db.WithContext(ctx).Model(&types.Meeting{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND archive_status = ?",
			tenantID, id, string(types.MeetingStatusConfirmed), string(types.MeetingArchiveArchiving)).
		Updates(map[string]any{
			"archive_status": string(types.MeetingArchiveFailed),
			"archive_error":  truncateMeetingError(reason),
			"updated_at":     r.now(),
		})
	if res.Error != nil {
		return fmt.Errorf("fail archive: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return r.explainMiss(ctx, tenantID, id, nil)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Children (action items and risks)
// ---------------------------------------------------------------------------

// withEditableMeeting runs fn in a transaction after proving, with a write,
// that the meeting exists for the tenant and is editable. The write touches
// updated_at (so the list reflects the edit) and takes the meeting row lock,
// which serialises child edits against BeginGeneration, ApplyGeneration and
// ConfirmMeeting: an edit can no longer slip in between a status check and the
// child write.
func (r *meetingRepository) withEditableMeeting(
	ctx context.Context,
	tenantID uint64,
	meetingID string,
	fn func(tx *gorm.DB) error,
) error {
	if tenantID == 0 || meetingID == "" {
		return fmt.Errorf("%w: tenant and meeting id are required", types.ErrMeetingInvalidInput)
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&types.Meeting{}).
			Where("tenant_id = ? AND id = ? AND status IN ?", tenantID, meetingID, editableMeetingStatuses).
			Update("updated_at", r.now())
		if res.Error != nil {
			return fmt.Errorf("lock meeting: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return explainMiss(tx, tenantID, meetingID, nil)
		}
		return fn(tx)
	})
}

// nextSortOrder is max(sort_order) + 1 over the live rows of a child table.
func nextSortOrder(tx *gorm.DB, model any, tenantID uint64, meetingID string) (int, error) {
	var max int
	err := tx.Model(model).
		Select("COALESCE(MAX(sort_order), 0)").
		Where("tenant_id = ? AND meeting_id = ?", tenantID, meetingID).
		Scan(&max).Error
	if err != nil {
		return 0, fmt.Errorf("next sort order: %w", err)
	}
	return max + 1, nil
}

func (r *meetingRepository) ListActionItems(
	ctx context.Context,
	tenantID uint64,
	meetingID string,
) ([]*types.MeetingActionItem, error) {
	items := make([]*types.MeetingActionItem, 0)
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND meeting_id = ?", tenantID, meetingID).
		Order("sort_order ASC, created_at ASC, id ASC").
		Find(&items).Error
	if err != nil {
		return nil, fmt.Errorf("list action items: %w", err)
	}
	return items, nil
}

func (r *meetingRepository) GetActionItem(
	ctx context.Context,
	tenantID uint64,
	meetingID, itemID string,
) (*types.MeetingActionItem, error) {
	var item types.MeetingActionItem
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND meeting_id = ? AND id = ?", tenantID, meetingID, itemID).
		Take(&item).Error
	if isMissing(err) {
		return nil, types.ErrMeetingActionItemNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get action item: %w", err)
	}
	return &item, nil
}

func (r *meetingRepository) CreateActionItem(ctx context.Context, item *types.MeetingActionItem) error {
	if item == nil {
		return fmt.Errorf("%w: action item is required", types.ErrMeetingInvalidInput)
	}
	return r.withEditableMeeting(ctx, item.TenantID, item.MeetingID, func(tx *gorm.DB) error {
		if item.SortOrder <= 0 {
			next, err := nextSortOrder(tx, &types.MeetingActionItem{}, item.TenantID, item.MeetingID)
			if err != nil {
				return err
			}
			item.SortOrder = next
		}
		now := r.now()
		item.CreatedAt, item.UpdatedAt = now, now
		if err := tx.Create(item).Error; err != nil {
			return fmt.Errorf("create action item: %w", err)
		}
		return nil
	})
}

func (r *meetingRepository) UpdateActionItem(ctx context.Context, item *types.MeetingActionItem) error {
	if item == nil || item.ID == "" {
		return fmt.Errorf("%w: action item id is required", types.ErrMeetingInvalidInput)
	}
	return r.withEditableMeeting(ctx, item.TenantID, item.MeetingID, func(tx *gorm.DB) error {
		item.UpdatedAt = r.now()
		res := tx.Model(&types.MeetingActionItem{}).
			Where("tenant_id = ? AND meeting_id = ? AND id = ?", item.TenantID, item.MeetingID, item.ID).
			Updates(map[string]any{
				"sort_order":          item.SortOrder,
				"title":               item.Title,
				"detail":              item.Detail,
				"assignee_user_id":    item.AssigneeUserID,
				"assignee_name":       item.AssigneeName,
				"assignee_status":     item.AssigneeStatus,
				"due_date":            item.DueDate,
				"due_date_raw":        item.DueDateRaw,
				"due_date_status":     item.DueDateStatus,
				"priority":            item.Priority,
				"status":              item.Status,
				"evidence_quote":      item.EvidenceQuote,
				"evidence_line_start": item.EvidenceLineStart,
				"evidence_line_end":   item.EvidenceLineEnd,
				"is_edited":           item.IsEdited,
				"updated_at":          item.UpdatedAt,
			})
		if res.Error != nil {
			return fmt.Errorf("update action item: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return types.ErrMeetingActionItemNotFound
		}
		return nil
	})
}

// UpdateActionItemProgress changes only the execution status of an action item.
// Unlike every other child write it is allowed while the meeting is confirmed
// or archived (API contract 3.6: progress tracking must not require withdrawing
// the confirmation); only a generating meeting is refused, because the worker
// is about to replace all of its action items.
func (r *meetingRepository) UpdateActionItemProgress(
	ctx context.Context,
	tenantID uint64,
	meetingID, itemID string,
	status types.MeetingActionStatus,
) error {
	if tenantID == 0 || meetingID == "" || itemID == "" {
		return fmt.Errorf("%w: tenant, meeting and action item ids are required", types.ErrMeetingInvalidInput)
	}
	if !status.IsValid() {
		return fmt.Errorf("%w: unknown action item status %q", types.ErrMeetingInvalidInput, status)
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// A no-op write on the meeting row serialises this update with the
		// state transitions (generate, confirm, delete) the same way
		// withEditableMeeting does, without touching updated_at: progress is
		// not an edit of the confirmed minutes.
		res := tx.Model(&types.Meeting{}).
			Where("tenant_id = ? AND id = ? AND status <> ?", tenantID, meetingID, string(types.MeetingStatusGenerating)).
			UpdateColumn("updated_at", gorm.Expr("updated_at"))
		if res.Error != nil {
			return fmt.Errorf("lock meeting: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return explainMiss(tx, tenantID, meetingID, nil)
		}
		// is_edited is set so that regenerating after an unconfirm cannot
		// silently discard recorded progress.
		res = tx.Model(&types.MeetingActionItem{}).
			Where("tenant_id = ? AND meeting_id = ? AND id = ?", tenantID, meetingID, itemID).
			Updates(map[string]any{
				"status":     string(status),
				"is_edited":  true,
				"updated_at": r.now(),
			})
		if res.Error != nil {
			return fmt.Errorf("update action item progress: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return types.ErrMeetingActionItemNotFound
		}
		return nil
	})
}

func (r *meetingRepository) DeleteActionItem(ctx context.Context, tenantID uint64, meetingID, itemID string) error {
	return r.withEditableMeeting(ctx, tenantID, meetingID, func(tx *gorm.DB) error {
		res := tx.Where("tenant_id = ? AND meeting_id = ? AND id = ?", tenantID, meetingID, itemID).
			Delete(&types.MeetingActionItem{})
		if res.Error != nil {
			return fmt.Errorf("delete action item: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return types.ErrMeetingActionItemNotFound
		}
		return nil
	})
}

func (r *meetingRepository) ListRisks(
	ctx context.Context,
	tenantID uint64,
	meetingID string,
) ([]*types.MeetingRisk, error) {
	risks := make([]*types.MeetingRisk, 0)
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND meeting_id = ?", tenantID, meetingID).
		Order("sort_order ASC, created_at ASC, id ASC").
		Find(&risks).Error
	if err != nil {
		return nil, fmt.Errorf("list risks: %w", err)
	}
	return risks, nil
}

func (r *meetingRepository) GetRisk(
	ctx context.Context,
	tenantID uint64,
	meetingID, riskID string,
) (*types.MeetingRisk, error) {
	var risk types.MeetingRisk
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND meeting_id = ? AND id = ?", tenantID, meetingID, riskID).
		Take(&risk).Error
	if isMissing(err) {
		return nil, types.ErrMeetingRiskNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get risk: %w", err)
	}
	return &risk, nil
}

func (r *meetingRepository) CreateRisk(ctx context.Context, risk *types.MeetingRisk) error {
	if risk == nil {
		return fmt.Errorf("%w: risk is required", types.ErrMeetingInvalidInput)
	}
	return r.withEditableMeeting(ctx, risk.TenantID, risk.MeetingID, func(tx *gorm.DB) error {
		if risk.SortOrder <= 0 {
			next, err := nextSortOrder(tx, &types.MeetingRisk{}, risk.TenantID, risk.MeetingID)
			if err != nil {
				return err
			}
			risk.SortOrder = next
		}
		now := r.now()
		risk.CreatedAt, risk.UpdatedAt = now, now
		if err := tx.Create(risk).Error; err != nil {
			return fmt.Errorf("create risk: %w", err)
		}
		return nil
	})
}

func (r *meetingRepository) UpdateRisk(ctx context.Context, risk *types.MeetingRisk) error {
	if risk == nil || risk.ID == "" {
		return fmt.Errorf("%w: risk id is required", types.ErrMeetingInvalidInput)
	}
	return r.withEditableMeeting(ctx, risk.TenantID, risk.MeetingID, func(tx *gorm.DB) error {
		risk.UpdatedAt = r.now()
		res := tx.Model(&types.MeetingRisk{}).
			Where("tenant_id = ? AND meeting_id = ? AND id = ?", risk.TenantID, risk.MeetingID, risk.ID).
			Updates(map[string]any{
				"sort_order":          risk.SortOrder,
				"kind":                risk.Kind,
				"title":               risk.Title,
				"description":         risk.Description,
				"severity":            risk.Severity,
				"impact":              risk.Impact,
				"mitigation":          risk.Mitigation,
				"owner_name":          risk.OwnerName,
				"status":              risk.Status,
				"evidence_quote":      risk.EvidenceQuote,
				"evidence_line_start": risk.EvidenceLineStart,
				"evidence_line_end":   risk.EvidenceLineEnd,
				"is_edited":           risk.IsEdited,
				"updated_at":          risk.UpdatedAt,
			})
		if res.Error != nil {
			return fmt.Errorf("update risk: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return types.ErrMeetingRiskNotFound
		}
		return nil
	})
}

func (r *meetingRepository) DeleteRisk(ctx context.Context, tenantID uint64, meetingID, riskID string) error {
	return r.withEditableMeeting(ctx, tenantID, meetingID, func(tx *gorm.DB) error {
		res := tx.Where("tenant_id = ? AND meeting_id = ? AND id = ?", tenantID, meetingID, riskID).
			Delete(&types.MeetingRisk{})
		if res.Error != nil {
			return fmt.Errorf("delete risk: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return types.ErrMeetingRiskNotFound
		}
		return nil
	})
}
