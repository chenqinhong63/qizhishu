package types

// Meeting assistant domain model: a pasted transcript is turned by an LLM into
// structured minutes, action items and risks; a human reviews and edits the
// result; only a confirmed meeting may be archived into a knowledge base.
//
// Specs: docs/customization/specs/meeting-mvp-*.md
// Tables: migrations/versioned/000139_meetings_mvp.up.sql (and the SQLite
// counterpart migrations/sqlite/000054_meetings_mvp.up.sql).

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// Enumerations
// ---------------------------------------------------------------------------

// MeetingStatus is the main lifecycle state of a meeting.
//
//	draft -> generating -> generated -> confirmed -> archived
//	            \-> failed (retry via generate)
//	generated <- unconfirm <- confirmed / archived
type MeetingStatus string

const (
	MeetingStatusDraft      MeetingStatus = "draft"
	MeetingStatusGenerating MeetingStatus = "generating"
	MeetingStatusGenerated  MeetingStatus = "generated"
	MeetingStatusFailed     MeetingStatus = "failed"
	MeetingStatusConfirmed  MeetingStatus = "confirmed"
	MeetingStatusArchived   MeetingStatus = "archived"
)

// IsValid reports whether s is a known meeting status.
func (s MeetingStatus) IsValid() bool {
	switch s {
	case MeetingStatusDraft, MeetingStatusGenerating, MeetingStatusGenerated,
		MeetingStatusFailed, MeetingStatusConfirmed, MeetingStatusArchived:
		return true
	}
	return false
}

// MeetingArchiveStatus tracks the knowledge-base archive step independently of
// MeetingStatus, so a failed archive keeps the confirmed minutes retryable.
type MeetingArchiveStatus string

const (
	MeetingArchiveNotArchived MeetingArchiveStatus = "not_archived"
	MeetingArchiveArchiving   MeetingArchiveStatus = "archiving"
	MeetingArchiveArchived    MeetingArchiveStatus = "archived"
	MeetingArchiveFailed      MeetingArchiveStatus = "failed"
)

// IsValid reports whether s is a known archive status.
func (s MeetingArchiveStatus) IsValid() bool {
	switch s {
	case MeetingArchiveNotArchived, MeetingArchiveArchiving, MeetingArchiveArchived, MeetingArchiveFailed:
		return true
	}
	return false
}

// MeetingAssigneeStatus says whether an action item owner is known.
type MeetingAssigneeStatus string

const (
	MeetingAssigneeAssigned   MeetingAssigneeStatus = "assigned"
	MeetingAssigneeUnassigned MeetingAssigneeStatus = "unassigned"
	MeetingAssigneeAmbiguous  MeetingAssigneeStatus = "ambiguous"
)

// IsValid reports whether s is a known assignee status.
func (s MeetingAssigneeStatus) IsValid() bool {
	switch s {
	case MeetingAssigneeAssigned, MeetingAssigneeUnassigned, MeetingAssigneeAmbiguous:
		return true
	}
	return false
}

// MeetingDueDateStatus says whether an action item deadline is known.
type MeetingDueDateStatus string

const (
	MeetingDueDateSpecified   MeetingDueDateStatus = "specified"
	MeetingDueDateUnspecified MeetingDueDateStatus = "unspecified"
	MeetingDueDateAmbiguous   MeetingDueDateStatus = "ambiguous"
)

// IsValid reports whether s is a known due-date status.
func (s MeetingDueDateStatus) IsValid() bool {
	switch s {
	case MeetingDueDateSpecified, MeetingDueDateUnspecified, MeetingDueDateAmbiguous:
		return true
	}
	return false
}

// MeetingLevel is the shared high/medium/low scale used for action item
// priority and risk severity.
type MeetingLevel string

const (
	MeetingLevelHigh   MeetingLevel = "high"
	MeetingLevelMedium MeetingLevel = "medium"
	MeetingLevelLow    MeetingLevel = "low"
)

// IsValid reports whether l is high, medium or low.
func (l MeetingLevel) IsValid() bool {
	switch l {
	case MeetingLevelHigh, MeetingLevelMedium, MeetingLevelLow:
		return true
	}
	return false
}

// NormalizeMeetingLevel maps any unknown or empty value to medium, which is
// the fallback the AI schema mandates for out-of-range model output.
func NormalizeMeetingLevel(l MeetingLevel) MeetingLevel {
	if l.IsValid() {
		return l
	}
	return MeetingLevelMedium
}

// MeetingActionStatus is the execution progress of an action item.
type MeetingActionStatus string

const (
	MeetingActionOpen       MeetingActionStatus = "open"
	MeetingActionInProgress MeetingActionStatus = "in_progress"
	MeetingActionDone       MeetingActionStatus = "done"
	MeetingActionCancelled  MeetingActionStatus = "cancelled"
)

// IsValid reports whether s is a known action item status.
func (s MeetingActionStatus) IsValid() bool {
	switch s {
	case MeetingActionOpen, MeetingActionInProgress, MeetingActionDone, MeetingActionCancelled:
		return true
	}
	return false
}

// MeetingRiskKind distinguishes the three record types that share one table.
type MeetingRiskKind string

const (
	MeetingRiskKindRisk         MeetingRiskKind = "risk"
	MeetingRiskKindDispute      MeetingRiskKind = "dispute"
	MeetingRiskKindOpenQuestion MeetingRiskKind = "open_question"
)

// IsValid reports whether k is a known risk kind.
func (k MeetingRiskKind) IsValid() bool {
	switch k {
	case MeetingRiskKindRisk, MeetingRiskKindDispute, MeetingRiskKindOpenQuestion:
		return true
	}
	return false
}

// MeetingRiskStatus is the follow-up state of a risk, dispute or open question.
type MeetingRiskStatus string

const (
	MeetingRiskOpen      MeetingRiskStatus = "open"
	MeetingRiskConfirmed MeetingRiskStatus = "confirmed"
	MeetingRiskMitigated MeetingRiskStatus = "mitigated"
	MeetingRiskResolved  MeetingRiskStatus = "resolved"
	MeetingRiskDismissed MeetingRiskStatus = "dismissed"
)

// IsValid reports whether s is a known risk status.
func (s MeetingRiskStatus) IsValid() bool {
	switch s {
	case MeetingRiskOpen, MeetingRiskConfirmed, MeetingRiskMitigated, MeetingRiskResolved, MeetingRiskDismissed:
		return true
	}
	return false
}

// MeetingItemSource records whether a child row came from the model or a human.
type MeetingItemSource string

const (
	MeetingItemSourceAI     MeetingItemSource = "ai"
	MeetingItemSourceManual MeetingItemSource = "manual"
)

// IsValid reports whether s is ai or manual.
func (s MeetingItemSource) IsValid() bool {
	return s == MeetingItemSourceAI || s == MeetingItemSourceManual
}

// ---------------------------------------------------------------------------
// Limits and constants
// ---------------------------------------------------------------------------

const (
	// MeetingMaxTranscriptRunes is the hard cap on raw_transcript length.
	MeetingMaxTranscriptRunes = 100000
	// MeetingMaxTitleRunes mirrors meetings.title VARCHAR(255).
	MeetingMaxTitleRunes = 255
	// MeetingMaxDimensionRunes mirrors the VARCHAR(128) project/customer/
	// department/assignee/owner columns.
	MeetingMaxDimensionRunes = 128
	// MeetingMaxParticipants caps the participants list.
	MeetingMaxParticipants = 100
	// MeetingMaxTextRunes caps any single human-edited free-text field. The AI
	// schema keeps model output far below this; it only bounds request size.
	MeetingMaxTextRunes = 5000
	// MeetingMaxListItems caps discussions / conclusions sent in one update.
	MeetingMaxListItems = 200
	// MeetingMaxKeywordRunes caps the list search keyword.
	MeetingMaxKeywordRunes = 100

	// MeetingListDefaultPageSize and MeetingListMaxPageSize bound the list API.
	MeetingListDefaultPageSize = 20
	MeetingListMaxPageSize     = 100

	// MeetingGenerationStaleAfter is how long a meeting may sit in generating
	// before a new generate request is allowed to take over. It protects
	// against a worker that died without the dead-letter callback firing.
	MeetingGenerationStaleAfter = 10 * time.Minute
	// MeetingArchiveStaleAfter is the same safeguard for archiving. The table
	// has no archive_started_at column, so updated_at is the proxy.
	MeetingArchiveStaleAfter = 10 * time.Minute

	// AuditScopeTypeMeeting is the audit_logs.scope_type of every meeting.*
	// action; scope_id is the meeting id.
	AuditScopeTypeMeeting = "meeting"

	// MeetingKnowledgeChannel is the knowledges.channel of an archived meeting
	// document, MeetingKnowledgeSourceType its custom_metadata.source_type.
	MeetingKnowledgeChannel    = "meeting"
	MeetingKnowledgeSourceType = "meeting_minutes"

	// Tag names an archive attaches to the knowledge document. The type tag is
	// fixed; the dimension prefixes are followed by the meeting's own value.
	MeetingTagType           = "type:会议纪要"
	MeetingTagProjectPrefix  = "project:"
	MeetingTagCustomerPrefix = "customer:"
	MeetingTagDeptPrefix     = "department:"
)

// ---------------------------------------------------------------------------
// Errors
// ---------------------------------------------------------------------------

// Sentinel errors returned by the repository and service. Handlers map them to
// HTTP statuses (see docs/customization/specs/meeting-mvp-api.md section 1.2):
// NotFound -> 404, InvalidInput -> 400, every state conflict -> 409.
var (
	// ErrMeetingNotFound covers a missing meeting AND a meeting owned by another
	// tenant, so cross-tenant existence is never revealed.
	ErrMeetingNotFound           = errors.New("meeting not found")
	ErrMeetingActionItemNotFound = errors.New("meeting action item not found")
	ErrMeetingRiskNotFound       = errors.New("meeting risk not found")

	// ErrMeetingInvalidInput wraps every request validation failure (400).
	ErrMeetingInvalidInput = errors.New("invalid meeting input")
	// ErrMeetingTranscriptEmpty is returned when generating without text (400).
	ErrMeetingTranscriptEmpty = errors.New("raw_transcript cannot be empty")
	// ErrMeetingTranscriptTooLong is returned above MeetingMaxTranscriptRunes (400).
	ErrMeetingTranscriptTooLong = errors.New("raw_transcript exceeds the maximum length")

	// ErrMeetingInvalidState is the generic state-machine conflict (409).
	ErrMeetingInvalidState = errors.New("meeting state does not allow this operation")
	// ErrMeetingGenerating means a generation is already running (409).
	ErrMeetingGenerating = errors.New("meeting generation is already in progress")
	// ErrMeetingArchiving means an archive is already running (409).
	ErrMeetingArchiving = errors.New("meeting archive is already in progress")
	// ErrMeetingNotConfirmed blocks archiving an unconfirmed meeting (409).
	ErrMeetingNotConfirmed = errors.New("meeting must be confirmed before archiving")
	// ErrMeetingHasManualEdits asks the caller to pass force_overwrite (409).
	ErrMeetingHasManualEdits = errors.New("meeting has manual edits; set force_overwrite to regenerate")
	// ErrMeetingStaleGeneration means a worker result no longer matches the
	// current generation_version and must be dropped, not applied.
	ErrMeetingStaleGeneration = errors.New("meeting generation result is stale")
)

// meetingInvalid builds a validation error that wraps ErrMeetingInvalidInput.
func meetingInvalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrMeetingInvalidInput, fmt.Sprintf(format, args...))
}

// ---------------------------------------------------------------------------
// DateOnly
// ---------------------------------------------------------------------------

const dateOnlyLayout = "2006-01-02"

// DateOnly is a calendar date without a time of day. It serialises as
// "YYYY-MM-DD" in JSON and SQL, and reads back from either a DATE column
// (PostgreSQL) or a DATE/DATETIME text column (SQLite). The zero value means
// "no date" and is stored as NULL.
type DateOnly struct{ time.Time }

// NewDateOnly truncates t to its calendar date (in t's own location).
func NewDateOnly(t time.Time) DateOnly {
	y, m, d := t.Date()
	return DateOnly{time.Date(y, m, d, 0, 0, 0, 0, time.UTC)}
}

// ParseDateOnly parses a strict YYYY-MM-DD value.
func ParseDateOnly(s string) (DateOnly, error) {
	t, err := time.Parse(dateOnlyLayout, strings.TrimSpace(s))
	if err != nil {
		return DateOnly{}, fmt.Errorf("date must be in YYYY-MM-DD format: %w", err)
	}
	return DateOnly{t}, nil
}

// String returns YYYY-MM-DD, or "" for the zero value.
func (d DateOnly) String() string {
	if d.IsZero() {
		return ""
	}
	return d.Format(dateOnlyLayout)
}

// GormDataType lets GORM treat the struct as a single date column.
func (DateOnly) GormDataType() string { return "date" }

// MarshalJSON emits "YYYY-MM-DD", or null for the zero value.
func (d DateOnly) MarshalJSON() ([]byte, error) {
	if d.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(d.String())
}

// UnmarshalJSON accepts null, "" (both mean no date) or "YYYY-MM-DD".
func (d *DateOnly) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*d = DateOnly{}
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("date must be a string: %w", err)
	}
	if strings.TrimSpace(s) == "" {
		*d = DateOnly{}
		return nil
	}
	parsed, err := ParseDateOnly(s)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}

// Value implements driver.Valuer. The date is written as a plain string so
// range comparisons behave identically on PostgreSQL and SQLite.
func (d DateOnly) Value() (driver.Value, error) {
	if d.IsZero() {
		return nil, nil
	}
	return d.String(), nil
}

// Scan implements sql.Scanner for time.Time, string and []byte sources.
func (d *DateOnly) Scan(value any) error {
	switch v := value.(type) {
	case nil:
		*d = DateOnly{}
		return nil
	case time.Time:
		*d = NewDateOnly(v)
		return nil
	case []byte:
		return d.scanString(string(v))
	case string:
		return d.scanString(v)
	default:
		return fmt.Errorf("DateOnly: cannot scan %T", value)
	}
}

func (d *DateOnly) scanString(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		*d = DateOnly{}
		return nil
	}
	// SQLite may hand back "2026-12-03 00:00:00+00:00"; only the date matters.
	if len(s) > len(dateOnlyLayout) {
		s = s[:len(dateOnlyLayout)]
	}
	parsed, err := ParseDateOnly(s)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}

// ---------------------------------------------------------------------------
// JSON column helpers
// ---------------------------------------------------------------------------

func marshalMeetingJSONArray[T any](items []T) (driver.Value, error) {
	if len(items) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal(items)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

func scanMeetingJSON(value any, dest any) error {
	var raw []byte
	switch v := value.(type) {
	case nil:
		return nil
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	default:
		return fmt.Errorf("meeting json column: cannot scan %T", value)
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return json.Unmarshal(raw, dest)
}

// MeetingEvidence points at the transcript passage that supports a statement.
// Line numbers are 1-based; 0 means "no location". It is embedded in the JSON
// shapes so the fields stay flat, matching the AI output schema.
type MeetingEvidence struct {
	Quote     string `json:"evidence_quote"`
	LineStart int    `json:"evidence_line_start"`
	LineEnd   int    `json:"evidence_line_end"`
}

// MeetingDiscussion is one discussed topic of the minutes.
type MeetingDiscussion struct {
	Topic  string   `json:"topic"`
	Points []string `json:"points"`
	MeetingEvidence
}

// MeetingConclusion is one decision of the minutes. ID is assigned by the
// service ("c-1", "c-2", ...); the model does not produce it.
type MeetingConclusion struct {
	ID           string `json:"id"`
	Content      string `json:"content"`
	HasConflict  bool   `json:"has_conflict"`
	ConflictNote string `json:"conflict_note"`
	MeetingEvidence
}

// MeetingDiscussions is the discussions JSON column.
type MeetingDiscussions []MeetingDiscussion

// Value implements driver.Valuer; an empty list is stored as "[]" (NOT NULL).
func (d MeetingDiscussions) Value() (driver.Value, error) {
	return marshalMeetingJSONArray([]MeetingDiscussion(d))
}

// Scan implements sql.Scanner.
func (d *MeetingDiscussions) Scan(value any) error {
	*d = MeetingDiscussions{}
	return scanMeetingJSON(value, d)
}

// MeetingConclusions is the conclusions JSON column.
type MeetingConclusions []MeetingConclusion

// Value implements driver.Valuer; an empty list is stored as "[]" (NOT NULL).
func (c MeetingConclusions) Value() (driver.Value, error) {
	return marshalMeetingJSONArray([]MeetingConclusion(c))
}

// Scan implements sql.Scanner.
func (c *MeetingConclusions) Scan(value any) error {
	*c = MeetingConclusions{}
	return scanMeetingJSON(value, c)
}

// ---------------------------------------------------------------------------
// Entities
// ---------------------------------------------------------------------------

// Meeting is one meeting record. RawTranscript is the user's original text and
// is never overwritten by AI output. Every query must be scoped by TenantID.
type Meeting struct {
	ID       string `json:"id"        gorm:"type:varchar(36);primaryKey"`
	TenantID uint64 `json:"-"         gorm:"not null"`

	Title          string   `json:"title"           gorm:"type:varchar(255);not null"`
	MeetingDate    DateOnly `json:"meeting_date"    gorm:"type:date;not null"`
	ProjectName    string   `json:"project_name"    gorm:"type:varchar(128);not null"`
	CustomerName   string   `json:"customer_name"   gorm:"type:varchar(128);not null"`
	DepartmentName string   `json:"department_name" gorm:"type:varchar(128);not null"`

	Participants     StringArray `json:"participants"      gorm:"type:text;not null"`
	RawTranscript    string      `json:"raw_transcript"    gorm:"type:text;not null"`
	TranscriptHash   string      `json:"transcript_hash"   gorm:"type:varchar(64);not null"`
	TranscriptLength int         `json:"transcript_length" gorm:"not null"`

	Summary     string             `json:"summary"     gorm:"type:text;not null"`
	Discussions MeetingDiscussions `json:"discussions" gorm:"type:text;not null"`
	Conclusions MeetingConclusions `json:"conclusions" gorm:"type:text;not null"`

	Status              MeetingStatus `json:"status"                         gorm:"type:varchar(32);not null"`
	GenerationVersion   int           `json:"generation_version"             gorm:"not null"`
	ModelID             string        `json:"model_id"                       gorm:"type:varchar(64);not null"`
	LastTaskID          string        `json:"last_task_id"                   gorm:"type:varchar(64);not null"`
	GenerationStartedAt *time.Time    `json:"generation_started_at,omitempty"`
	GeneratedAt         *time.Time    `json:"generated_at,omitempty"`
	GenerationError     string        `json:"generation_error"               gorm:"type:text;not null"`
	RawAIOutput         JSON          `json:"raw_ai_output,omitempty"        gorm:"column:raw_ai_output;type:text"`

	ArchiveStatus       MeetingArchiveStatus `json:"archive_status"        gorm:"type:varchar(32);not null"`
	ArchivedKBID        string               `json:"archived_kb_id"        gorm:"column:archived_kb_id;type:varchar(36);not null"`
	ArchivedKnowledgeID string               `json:"archived_knowledge_id" gorm:"column:archived_knowledge_id;type:varchar(36);not null"`
	ArchiveError        string               `json:"archive_error"         gorm:"type:text;not null"`
	ArchivedAt          *time.Time           `json:"archived_at,omitempty"`

	CreatedBy   string     `json:"created_by"   gorm:"type:varchar(36);not null"`
	UpdatedBy   string     `json:"updated_by"   gorm:"type:varchar(36);not null"`
	ConfirmedBy string     `json:"confirmed_by" gorm:"type:varchar(36);not null"`
	ConfirmedAt *time.Time `json:"confirmed_at,omitempty"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `json:"-" gorm:"index"`

	// ActionItems and Risks are filled only by the detail query.
	ActionItems []*MeetingActionItem `json:"action_items" gorm:"-"`
	Risks       []*MeetingRisk       `json:"risks"        gorm:"-"`
}

// TableName pins the table name.
func (Meeting) TableName() string { return "meetings" }

// BeforeCreate assigns the id and the defaults the NOT NULL columns expect.
func (m *Meeting) BeforeCreate(_ *gorm.DB) error {
	if m.ID == "" {
		m.ID = uuid.NewString()
	}
	if m.Status == "" {
		m.Status = MeetingStatusDraft
	}
	if m.ArchiveStatus == "" {
		m.ArchiveStatus = MeetingArchiveNotArchived
	}
	if m.Participants == nil {
		m.Participants = StringArray{}
	}
	if m.Discussions == nil {
		m.Discussions = MeetingDiscussions{}
	}
	if m.Conclusions == nil {
		m.Conclusions = MeetingConclusions{}
	}
	return nil
}

// IsGenerationStale reports whether a meeting stuck in generating may be taken
// over by a new generate request.
func (m *Meeting) IsGenerationStale(now time.Time) bool {
	if m.Status != MeetingStatusGenerating {
		return false
	}
	if m.GenerationStartedAt == nil {
		return true
	}
	return now.Sub(*m.GenerationStartedAt) > MeetingGenerationStaleAfter
}

// CanEditContent reports whether title, transcript, minutes, action items and
// risks may be edited. Confirmed and archived meetings must be unconfirmed
// first; a generating meeting is locked so a worker result cannot be lost.
func (m *Meeting) CanEditContent() bool {
	switch m.Status {
	case MeetingStatusDraft, MeetingStatusGenerated, MeetingStatusFailed:
		return true
	}
	return false
}

// CanGenerate reports whether a generate request may start now. A generating
// meeting qualifies only once it is stale.
func (m *Meeting) CanGenerate(now time.Time) bool {
	switch m.Status {
	case MeetingStatusDraft, MeetingStatusGenerated, MeetingStatusFailed:
		return true
	case MeetingStatusGenerating:
		return m.IsGenerationStale(now)
	}
	return false
}

// CanConfirm reports whether the meeting may be confirmed: only freshly
// generated (or edited) minutes qualify.
func (m *Meeting) CanConfirm() bool { return m.Status == MeetingStatusGenerated }

// CanUnconfirm reports whether confirmation may be withdrawn. An archived
// meeting may be unconfirmed to edit and re-archive; its knowledge document
// reference is kept so the next archive updates it in place.
func (m *Meeting) CanUnconfirm() bool {
	return m.Status == MeetingStatusConfirmed || m.Status == MeetingStatusArchived
}

// CanArchive reports whether the archive step may start now. Only a confirmed
// meeting qualifies, and not while another archive is running (unless that run
// has been silent for MeetingArchiveStaleAfter).
func (m *Meeting) CanArchive(now time.Time) bool {
	if m.Status != MeetingStatusConfirmed {
		return false
	}
	if m.ArchiveStatus == MeetingArchiveArchiving {
		return now.Sub(m.UpdatedAt) > MeetingArchiveStaleAfter
	}
	return true
}

// MeetingActionItem is one follow-up task of a meeting.
type MeetingActionItem struct {
	ID        string `json:"id"         gorm:"type:varchar(36);primaryKey"`
	TenantID  uint64 `json:"-"          gorm:"not null"`
	MeetingID string `json:"meeting_id" gorm:"type:varchar(36);not null"`
	SortOrder int    `json:"sort_order" gorm:"not null"`

	Title  string `json:"title"  gorm:"type:text;not null"`
	Detail string `json:"detail" gorm:"type:text;not null"`

	AssigneeUserID string                `json:"assignee_user_id" gorm:"type:varchar(36);not null"`
	AssigneeName   string                `json:"assignee_name"    gorm:"type:varchar(128);not null"`
	AssigneeStatus MeetingAssigneeStatus `json:"assignee_status"  gorm:"type:varchar(32);not null"`

	DueDate       *DateOnly            `json:"due_date"        gorm:"type:date"`
	DueDateRaw    string               `json:"due_date_raw"    gorm:"type:varchar(128);not null"`
	DueDateStatus MeetingDueDateStatus `json:"due_date_status" gorm:"type:varchar(32);not null"`

	Priority MeetingLevel        `json:"priority" gorm:"type:varchar(16);not null"`
	Status   MeetingActionStatus `json:"status"   gorm:"type:varchar(32);not null"`

	EvidenceQuote     string `json:"evidence_quote"      gorm:"type:text;not null"`
	EvidenceLineStart int    `json:"evidence_line_start" gorm:"not null"`
	EvidenceLineEnd   int    `json:"evidence_line_end"   gorm:"not null"`

	Source   MeetingItemSource `json:"source"    gorm:"type:varchar(16);not null"`
	IsEdited bool              `json:"is_edited" gorm:"not null"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `json:"-" gorm:"index"`
}

// TableName pins the table name.
func (MeetingActionItem) TableName() string { return "meeting_action_items" }

// BeforeCreate assigns the id and the defaults the NOT NULL columns expect.
func (a *MeetingActionItem) BeforeCreate(_ *gorm.DB) error {
	if a.ID == "" {
		a.ID = uuid.NewString()
	}
	if a.AssigneeStatus == "" {
		a.AssigneeStatus = MeetingAssigneeUnassigned
	}
	if a.DueDateStatus == "" {
		a.DueDateStatus = MeetingDueDateUnspecified
	}
	if a.Priority == "" {
		a.Priority = MeetingLevelMedium
	}
	if a.Status == "" {
		a.Status = MeetingActionOpen
	}
	if a.Source == "" {
		a.Source = MeetingItemSourceAI
	}
	return nil
}

// MeetingRisk is one risk, dispute or open question of a meeting.
type MeetingRisk struct {
	ID        string `json:"id"         gorm:"type:varchar(36);primaryKey"`
	TenantID  uint64 `json:"-"          gorm:"not null"`
	MeetingID string `json:"meeting_id" gorm:"type:varchar(36);not null"`
	SortOrder int    `json:"sort_order" gorm:"not null"`

	Kind        MeetingRiskKind   `json:"kind"        gorm:"type:varchar(32);not null"`
	Title       string            `json:"title"       gorm:"type:varchar(255);not null"`
	Description string            `json:"description" gorm:"type:text;not null"`
	Severity    MeetingLevel      `json:"severity"    gorm:"type:varchar(16);not null"`
	Impact      string            `json:"impact"      gorm:"type:text;not null"`
	Mitigation  string            `json:"mitigation"  gorm:"type:text;not null"`
	OwnerName   string            `json:"owner_name"  gorm:"type:varchar(128);not null"`
	Status      MeetingRiskStatus `json:"status"    gorm:"type:varchar(32);not null"`

	EvidenceQuote     string `json:"evidence_quote"      gorm:"type:text;not null"`
	EvidenceLineStart int    `json:"evidence_line_start" gorm:"not null"`
	EvidenceLineEnd   int    `json:"evidence_line_end"   gorm:"not null"`

	Source   MeetingItemSource `json:"source"    gorm:"type:varchar(16);not null"`
	IsEdited bool              `json:"is_edited" gorm:"not null"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `json:"-" gorm:"index"`
}

// TableName pins the table name.
func (MeetingRisk) TableName() string { return "meeting_risks" }

// BeforeCreate assigns the id and the defaults the NOT NULL columns expect.
func (r *MeetingRisk) BeforeCreate(_ *gorm.DB) error {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	if r.Kind == "" {
		r.Kind = MeetingRiskKindRisk
	}
	if r.Severity == "" {
		r.Severity = MeetingLevelMedium
	}
	if r.Status == "" {
		r.Status = MeetingRiskOpen
	}
	if r.Source == "" {
		r.Source = MeetingItemSourceAI
	}
	return nil
}

// ---------------------------------------------------------------------------
// List query
// ---------------------------------------------------------------------------

// MeetingListItem is one row of the meeting list. It deliberately omits the
// large raw_transcript and raw_ai_output columns.
type MeetingListItem struct {
	ID                    string               `json:"id"`
	Title                 string               `json:"title"`
	MeetingDate           DateOnly             `json:"meeting_date"`
	ProjectName           string               `json:"project_name"`
	CustomerName          string               `json:"customer_name"`
	DepartmentName        string               `json:"department_name"`
	Status                MeetingStatus        `json:"status"`
	ArchiveStatus         MeetingArchiveStatus `json:"archive_status"`
	ArchivedKBID          string               `json:"archived_kb_id"        gorm:"column:archived_kb_id"`
	ArchivedKnowledgeID   string               `json:"archived_knowledge_id" gorm:"column:archived_knowledge_id"`
	ActionItemCount       int                  `json:"action_item_count"`
	UnassignedActionCount int                  `json:"unassigned_action_count"`
	RiskCount             int                  `json:"risk_count"`
	CreatedBy             string               `json:"created_by"`
	CreatedAt             time.Time            `json:"created_at"`
	UpdatedAt             time.Time            `json:"updated_at"`
}

// MeetingListFilter is the query of GET /api/v1/meetings. Date bounds are kept
// as strings so Gin form binding needs no custom decoder; Validate normalises
// them and DateRange returns the parsed values.
type MeetingListFilter struct {
	Page           int                  `form:"page"            json:"page"`
	PageSize       int                  `form:"page_size"       json:"page_size"`
	Keyword        string               `form:"keyword"         json:"keyword"`
	Status         MeetingStatus        `form:"status"          json:"status"`
	ArchiveStatus  MeetingArchiveStatus `form:"archive_status"  json:"archive_status"`
	ProjectName    string               `form:"project_name"    json:"project_name"`
	CustomerName   string               `form:"customer_name"   json:"customer_name"`
	DepartmentName string               `form:"department_name" json:"department_name"`
	DateFrom       string               `form:"date_from"       json:"date_from"`
	DateTo         string               `form:"date_to"         json:"date_to"`
}

// Validate trims text fields, applies page defaults and rejects bad enums or
// dates. It mutates the receiver.
func (f *MeetingListFilter) Validate() error {
	f.Keyword = strings.TrimSpace(f.Keyword)
	f.ProjectName = strings.TrimSpace(f.ProjectName)
	f.CustomerName = strings.TrimSpace(f.CustomerName)
	f.DepartmentName = strings.TrimSpace(f.DepartmentName)
	f.DateFrom = strings.TrimSpace(f.DateFrom)
	f.DateTo = strings.TrimSpace(f.DateTo)

	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize < 1 {
		f.PageSize = MeetingListDefaultPageSize
	}
	if f.PageSize > MeetingListMaxPageSize {
		f.PageSize = MeetingListMaxPageSize
	}
	if utf8.RuneCountInString(f.Keyword) > MeetingMaxKeywordRunes {
		return meetingInvalid("keyword must be at most %d characters", MeetingMaxKeywordRunes)
	}
	for field, value := range map[string]string{
		"project_name": f.ProjectName, "customer_name": f.CustomerName, "department_name": f.DepartmentName,
	} {
		if utf8.RuneCountInString(value) > MeetingMaxDimensionRunes {
			return meetingInvalid("%s must be at most %d characters", field, MeetingMaxDimensionRunes)
		}
	}
	if f.Status != "" && !f.Status.IsValid() {
		return meetingInvalid("unknown status %q", f.Status)
	}
	if f.ArchiveStatus != "" && !f.ArchiveStatus.IsValid() {
		return meetingInvalid("unknown archive_status %q", f.ArchiveStatus)
	}
	from, to, err := f.DateRange()
	if err != nil {
		return meetingInvalid("%v", err)
	}
	if from != nil && to != nil && from.After(to.Time) {
		return meetingInvalid("date_from must not be after date_to")
	}
	return nil
}

// DateRange parses date_from and date_to; an empty bound is nil.
func (f *MeetingListFilter) DateRange() (from, to *DateOnly, err error) {
	if f.DateFrom != "" {
		d, perr := ParseDateOnly(f.DateFrom)
		if perr != nil {
			return nil, nil, fmt.Errorf("date_from: %w", perr)
		}
		from = &d
	}
	if f.DateTo != "" {
		d, perr := ParseDateOnly(f.DateTo)
		if perr != nil {
			return nil, nil, fmt.Errorf("date_to: %w", perr)
		}
		to = &d
	}
	return from, to, nil
}

// Offset is the SQL offset of the current page.
func (f *MeetingListFilter) Offset() int {
	page := f.Page
	if page < 1 {
		page = 1
	}
	return (page - 1) * f.Limit()
}

// Limit is the SQL page size after defaulting and clamping.
func (f *MeetingListFilter) Limit() int {
	switch {
	case f.PageSize < 1:
		return MeetingListDefaultPageSize
	case f.PageSize > MeetingListMaxPageSize:
		return MeetingListMaxPageSize
	}
	return f.PageSize
}

// MeetingListResult is the paged answer of the list API.
type MeetingListResult struct {
	Items    []*MeetingListItem `json:"items"`
	Total    int64              `json:"total"`
	Page     int                `json:"page"`
	PageSize int                `json:"page_size"`
}

// ---------------------------------------------------------------------------
// Request / response DTOs
// ---------------------------------------------------------------------------

func checkMeetingText(field, value string, max int) error {
	if utf8.RuneCountInString(value) > max {
		return meetingInvalid("%s must be at most %d characters", field, max)
	}
	return nil
}

func normalizeParticipants(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	for _, p := range in {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if err := checkMeetingText("participants[]", p, MeetingMaxDimensionRunes); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if len(out) > MeetingMaxParticipants {
		return nil, meetingInvalid("participants must have at most %d entries", MeetingMaxParticipants)
	}
	return out, nil
}

// CreateMeetingRequest is the body of POST /api/v1/meetings. A draft may be
// created without a transcript; a non-empty one is capped.
type CreateMeetingRequest struct {
	Title          string    `json:"title"`
	MeetingDate    *DateOnly `json:"meeting_date"`
	ProjectName    string    `json:"project_name"`
	CustomerName   string    `json:"customer_name"`
	DepartmentName string    `json:"department_name"`
	Participants   []string  `json:"participants"`
	RawTranscript  string    `json:"raw_transcript"`
}

// Validate trims fields in place and checks every limit.
func (r *CreateMeetingRequest) Validate() error {
	r.Title = strings.TrimSpace(r.Title)
	r.ProjectName = strings.TrimSpace(r.ProjectName)
	r.CustomerName = strings.TrimSpace(r.CustomerName)
	r.DepartmentName = strings.TrimSpace(r.DepartmentName)
	if r.Title == "" {
		return meetingInvalid("title is required")
	}
	if err := checkMeetingText("title", r.Title, MeetingMaxTitleRunes); err != nil {
		return err
	}
	for field, value := range map[string]string{
		"project_name": r.ProjectName, "customer_name": r.CustomerName, "department_name": r.DepartmentName,
	} {
		if err := checkMeetingText(field, value, MeetingMaxDimensionRunes); err != nil {
			return err
		}
	}
	participants, err := normalizeParticipants(r.Participants)
	if err != nil {
		return err
	}
	r.Participants = participants
	if utf8.RuneCountInString(r.RawTranscript) > MeetingMaxTranscriptRunes {
		return ErrMeetingTranscriptTooLong
	}
	return nil
}

// UpdateMeetingRequest is the body of PUT /api/v1/meetings/:id. A nil field is
// left unchanged; for the slices, nil means unchanged and [] means "clear".
type UpdateMeetingRequest struct {
	Title          *string             `json:"title"`
	MeetingDate    *DateOnly           `json:"meeting_date"`
	ProjectName    *string             `json:"project_name"`
	CustomerName   *string             `json:"customer_name"`
	DepartmentName *string             `json:"department_name"`
	Participants   []string            `json:"participants"`
	RawTranscript  *string             `json:"raw_transcript"`
	Summary        *string             `json:"summary"`
	Discussions    []MeetingDiscussion `json:"discussions"`
	Conclusions    []MeetingConclusion `json:"conclusions"`
}

// Validate trims fields in place and checks every limit that was provided.
func (r *UpdateMeetingRequest) Validate() error {
	trim := func(p *string) {
		if p != nil {
			*p = strings.TrimSpace(*p)
		}
	}
	trim(r.Title)
	trim(r.ProjectName)
	trim(r.CustomerName)
	trim(r.DepartmentName)

	if r.Title != nil {
		if *r.Title == "" {
			return meetingInvalid("title cannot be empty")
		}
		if err := checkMeetingText("title", *r.Title, MeetingMaxTitleRunes); err != nil {
			return err
		}
	}
	if r.MeetingDate != nil && r.MeetingDate.IsZero() {
		return meetingInvalid("meeting_date cannot be cleared")
	}
	for field, value := range map[string]*string{
		"project_name": r.ProjectName, "customer_name": r.CustomerName, "department_name": r.DepartmentName,
	} {
		if value != nil {
			if err := checkMeetingText(field, *value, MeetingMaxDimensionRunes); err != nil {
				return err
			}
		}
	}
	if r.Participants != nil {
		participants, err := normalizeParticipants(r.Participants)
		if err != nil {
			return err
		}
		r.Participants = participants
	}
	if r.RawTranscript != nil && utf8.RuneCountInString(*r.RawTranscript) > MeetingMaxTranscriptRunes {
		return ErrMeetingTranscriptTooLong
	}
	if r.Summary != nil {
		if err := checkMeetingText("summary", *r.Summary, MeetingMaxTextRunes); err != nil {
			return err
		}
	}
	if len(r.Discussions) > MeetingMaxListItems {
		return meetingInvalid("discussions must have at most %d entries", MeetingMaxListItems)
	}
	for i, d := range r.Discussions {
		if strings.TrimSpace(d.Topic) == "" {
			return meetingInvalid("discussions[%d].topic is required", i)
		}
		if err := checkMeetingText(fmt.Sprintf("discussions[%d].topic", i), d.Topic, MeetingMaxTextRunes); err != nil {
			return err
		}
		for j, p := range d.Points {
			if err := checkMeetingText(fmt.Sprintf("discussions[%d].points[%d]", i, j), p, MeetingMaxTextRunes); err != nil {
				return err
			}
		}
	}
	if len(r.Conclusions) > MeetingMaxListItems {
		return meetingInvalid("conclusions must have at most %d entries", MeetingMaxListItems)
	}
	for i, c := range r.Conclusions {
		if strings.TrimSpace(c.Content) == "" {
			return meetingInvalid("conclusions[%d].content is required", i)
		}
		if err := checkMeetingText(fmt.Sprintf("conclusions[%d].content", i), c.Content, MeetingMaxTextRunes); err != nil {
			return err
		}
	}
	return nil
}

// MeetingActionItemPatch is the body of the action item create and update
// endpoints. A nil field is left unchanged. DueDate "" or null clears the date.
type MeetingActionItemPatch struct {
	Title             *string                `json:"title"`
	Detail            *string                `json:"detail"`
	AssigneeUserID    *string                `json:"assignee_user_id"`
	AssigneeName      *string                `json:"assignee_name"`
	AssigneeStatus    *MeetingAssigneeStatus `json:"assignee_status"`
	DueDate           *DateOnly              `json:"due_date"`
	DueDateRaw        *string                `json:"due_date_raw"`
	DueDateStatus     *MeetingDueDateStatus  `json:"due_date_status"`
	Priority          *MeetingLevel          `json:"priority"`
	Status            *MeetingActionStatus   `json:"status"`
	EvidenceQuote     *string                `json:"evidence_quote"`
	EvidenceLineStart *int                   `json:"evidence_line_start"`
	EvidenceLineEnd   *int                   `json:"evidence_line_end"`
}

// Validate checks every provided field. When forCreate is true the title is
// mandatory.
func (p *MeetingActionItemPatch) Validate(forCreate bool) error {
	if p.Title != nil {
		*p.Title = strings.TrimSpace(*p.Title)
	}
	if forCreate && (p.Title == nil || *p.Title == "") {
		return meetingInvalid("title is required")
	}
	if p.Title != nil {
		if *p.Title == "" {
			return meetingInvalid("title cannot be empty")
		}
		if err := checkMeetingText("title", *p.Title, MeetingMaxTextRunes); err != nil {
			return err
		}
	}
	for field, value := range map[string]*string{
		"detail": p.Detail, "evidence_quote": p.EvidenceQuote,
	} {
		if value != nil {
			if err := checkMeetingText(field, *value, MeetingMaxTextRunes); err != nil {
				return err
			}
		}
	}
	for field, value := range map[string]*string{
		"assignee_name": p.AssigneeName, "due_date_raw": p.DueDateRaw,
	} {
		if value != nil {
			*value = strings.TrimSpace(*value)
			if err := checkMeetingText(field, *value, MeetingMaxDimensionRunes); err != nil {
				return err
			}
		}
	}
	if p.AssigneeUserID != nil {
		if err := checkMeetingText("assignee_user_id", *p.AssigneeUserID, 36); err != nil {
			return err
		}
	}
	if p.AssigneeStatus != nil && !p.AssigneeStatus.IsValid() {
		return meetingInvalid("unknown assignee_status %q", *p.AssigneeStatus)
	}
	if p.DueDateStatus != nil && !p.DueDateStatus.IsValid() {
		return meetingInvalid("unknown due_date_status %q", *p.DueDateStatus)
	}
	if p.Priority != nil && !p.Priority.IsValid() {
		return meetingInvalid("unknown priority %q", *p.Priority)
	}
	if p.Status != nil && !p.Status.IsValid() {
		return meetingInvalid("unknown status %q", *p.Status)
	}
	return validateEvidenceLines(p.EvidenceLineStart, p.EvidenceLineEnd)
}

// MeetingRiskPatch is the body of the risk create and update endpoints. A nil
// field is left unchanged.
type MeetingRiskPatch struct {
	Kind              *MeetingRiskKind   `json:"kind"`
	Title             *string            `json:"title"`
	Description       *string            `json:"description"`
	Severity          *MeetingLevel      `json:"severity"`
	Impact            *string            `json:"impact"`
	Mitigation        *string            `json:"mitigation"`
	OwnerName         *string            `json:"owner_name"`
	Status            *MeetingRiskStatus `json:"status"`
	EvidenceQuote     *string            `json:"evidence_quote"`
	EvidenceLineStart *int               `json:"evidence_line_start"`
	EvidenceLineEnd   *int               `json:"evidence_line_end"`
}

// Validate checks every provided field. When forCreate is true the title is
// mandatory.
func (p *MeetingRiskPatch) Validate(forCreate bool) error {
	if p.Title != nil {
		*p.Title = strings.TrimSpace(*p.Title)
	}
	if forCreate && (p.Title == nil || *p.Title == "") {
		return meetingInvalid("title is required")
	}
	if p.Title != nil {
		if *p.Title == "" {
			return meetingInvalid("title cannot be empty")
		}
		if err := checkMeetingText("title", *p.Title, MeetingMaxTitleRunes); err != nil {
			return err
		}
	}
	for field, value := range map[string]*string{
		"description": p.Description, "impact": p.Impact,
		"mitigation": p.Mitigation, "evidence_quote": p.EvidenceQuote,
	} {
		if value != nil {
			if err := checkMeetingText(field, *value, MeetingMaxTextRunes); err != nil {
				return err
			}
		}
	}
	if p.OwnerName != nil {
		*p.OwnerName = strings.TrimSpace(*p.OwnerName)
		if err := checkMeetingText("owner_name", *p.OwnerName, MeetingMaxDimensionRunes); err != nil {
			return err
		}
	}
	if p.Kind != nil && !p.Kind.IsValid() {
		return meetingInvalid("unknown kind %q", *p.Kind)
	}
	if p.Severity != nil && !p.Severity.IsValid() {
		return meetingInvalid("unknown severity %q", *p.Severity)
	}
	if p.Status != nil && !p.Status.IsValid() {
		return meetingInvalid("unknown status %q", *p.Status)
	}
	return validateEvidenceLines(p.EvidenceLineStart, p.EvidenceLineEnd)
}

func validateEvidenceLines(start, end *int) error {
	if start != nil && *start < 0 {
		return meetingInvalid("evidence_line_start must be >= 0")
	}
	if end != nil && *end < 0 {
		return meetingInvalid("evidence_line_end must be >= 0")
	}
	if start != nil && end != nil && *end != 0 && *end < *start {
		return meetingInvalid("evidence_line_end must not be before evidence_line_start")
	}
	return nil
}

// GenerateMeetingRequest is the optional body of POST /meetings/:id/generate.
type GenerateMeetingRequest struct {
	// ModelID selects the chat model; empty falls back to the workspace default.
	ModelID string `json:"model_id"`
	// ForceOverwrite allows regeneration over human edits.
	ForceOverwrite bool `json:"force_overwrite"`
}

// GenerateMeetingResult is the 202 answer of the generate endpoint.
type GenerateMeetingResult struct {
	MeetingID         string        `json:"meeting_id"`
	Status            MeetingStatus `json:"status"`
	GenerationVersion int           `json:"generation_version"`
	ModelID           string        `json:"model_id"`
	TaskID            string        `json:"task_id"`
}

// ConfirmMeetingRequest is the optional body of POST /meetings/:id/confirm.
type ConfirmMeetingRequest struct {
	// ConfirmNote is written to the audit log only.
	ConfirmNote string `json:"confirm_note"`
}

// MeetingConfirmWarnings reports gaps that do not block confirmation.
type MeetingConfirmWarnings struct {
	UnassignedActionCount int `json:"unassigned_action_count"`
	OpenQuestionCount     int `json:"open_question_count"`
}

// ConfirmMeetingResult is the answer of the confirm endpoint.
type ConfirmMeetingResult struct {
	Meeting  *Meeting               `json:"meeting"`
	Warnings MeetingConfirmWarnings `json:"warnings"`
}

// ArchiveMeetingRequest is the body of POST /meetings/:id/archive.
type ArchiveMeetingRequest struct {
	KnowledgeBaseID string   `json:"knowledge_base_id"`
	FolderPath      string   `json:"folder_path"`
	ExtraTagNames   []string `json:"extra_tag_names"`
}

// Validate trims fields in place and requires a target knowledge base.
func (r *ArchiveMeetingRequest) Validate() error {
	r.KnowledgeBaseID = strings.TrimSpace(r.KnowledgeBaseID)
	r.FolderPath = strings.TrimSpace(r.FolderPath)
	if r.KnowledgeBaseID == "" {
		return meetingInvalid("knowledge_base_id is required")
	}
	if err := checkMeetingText("folder_path", r.FolderPath, MeetingMaxTitleRunes); err != nil {
		return err
	}
	tags := make([]string, 0, len(r.ExtraTagNames))
	for _, name := range r.ExtraTagNames {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if err := checkMeetingText("extra_tag_names[]", name, MeetingMaxDimensionRunes); err != nil {
			return err
		}
		tags = append(tags, name)
	}
	if len(tags) > MeetingMaxParticipants {
		return meetingInvalid("extra_tag_names must have at most %d entries", MeetingMaxParticipants)
	}
	r.ExtraTagNames = tags
	return nil
}

// ArchiveMeetingResult is the answer of a successful archive.
type ArchiveMeetingResult struct {
	MeetingID           string               `json:"meeting_id"`
	Status              MeetingStatus        `json:"status"`
	ArchiveStatus       MeetingArchiveStatus `json:"archive_status"`
	ArchivedKBID        string               `json:"archived_kb_id"`
	ArchivedKnowledgeID string               `json:"archived_knowledge_id"`
	ArchivedAt          time.Time            `json:"archived_at"`
	TagsAttached        []string             `json:"tags_attached"`
}

// ---------------------------------------------------------------------------
// AI extraction shapes (see meeting-mvp-ai-schema.md section 2)
// ---------------------------------------------------------------------------
//
// Fields the model may leave null are pointers. Dates stay strings here
// because a malformed model date must be downgraded by the post-validation
// rules instead of failing the whole decode.

// ExtractedActionItem is one action item as produced by the model.
type ExtractedActionItem struct {
	Title          string                `json:"title"`
	Detail         string                `json:"detail"`
	AssigneeName   *string               `json:"assignee_name"`
	AssigneeStatus MeetingAssigneeStatus `json:"assignee_status"`
	DueDate        *string               `json:"due_date"`
	DueDateRaw     *string               `json:"due_date_raw"`
	DueDateStatus  MeetingDueDateStatus  `json:"due_date_status"`
	Priority       MeetingLevel          `json:"priority"`
	MeetingEvidence
}

// ExtractedRisk is one risk as produced by the model.
type ExtractedRisk struct {
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Severity    MeetingLevel `json:"severity"`
	Impact      string       `json:"impact"`
	Mitigation  string       `json:"mitigation"`
	OwnerName   *string      `json:"owner_name"`
	MeetingEvidence
}

// ExtractedDispute is one dispute as produced by the model. It is stored as a
// meeting_risks row with kind=dispute (Positions -> impact,
// SuggestedResolution -> mitigation).
type ExtractedDispute struct {
	Title               string       `json:"title"`
	Description         string       `json:"description"`
	Severity            MeetingLevel `json:"severity"`
	Positions           string       `json:"positions"`
	SuggestedResolution string       `json:"suggested_resolution"`
	MeetingEvidence
}

// ExtractedOpenQuestion is one open question as produced by the model.
type ExtractedOpenQuestion struct {
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Severity    MeetingLevel `json:"severity"`
	OwnerName   *string      `json:"owner_name"`
	MeetingEvidence
}

// MeetingExtraction is the complete structured model output.
type MeetingExtraction struct {
	Summary       string                  `json:"summary"`
	Discussions   []MeetingDiscussion     `json:"discussions"`
	Conclusions   []MeetingConclusion     `json:"conclusions"`
	ActionItems   []ExtractedActionItem   `json:"action_items"`
	Risks         []ExtractedRisk         `json:"risks"`
	Disputes      []ExtractedDispute      `json:"disputes"`
	OpenQuestions []ExtractedOpenQuestion `json:"open_questions"`
}

// ---------------------------------------------------------------------------
// Repository parameter objects
// ---------------------------------------------------------------------------

// MeetingGenerationStart asks the repository to atomically move a meeting into
// generating and bump generation_version. The move succeeds only when the
// meeting is draft/generated/failed, or generating with a started-at before
// StaleBefore.
type MeetingGenerationStart struct {
	TenantID    uint64
	MeetingID   string
	ModelID     string
	UpdatedBy   string
	Now         time.Time
	StaleBefore time.Time
}

// MeetingGenerationResult is what a worker persists after a successful
// extraction. The repository applies it in one transaction and only when the
// meeting is still generating at GenerationVersion.
type MeetingGenerationResult struct {
	TenantID          uint64
	MeetingID         string
	GenerationVersion int
	ModelID           string
	Summary           string
	Discussions       MeetingDiscussions
	Conclusions       MeetingConclusions
	RawAIOutput       JSON
	ActionItems       []*MeetingActionItem
	Risks             []*MeetingRisk
	GeneratedAt       time.Time
}

// MeetingArchiveCompletion records a successful archive.
type MeetingArchiveCompletion struct {
	TenantID        uint64
	MeetingID       string
	KnowledgeBaseID string
	KnowledgeID     string
	ArchivedAt      time.Time
}

// MeetingExtractTaskID is the asynq task id that de-duplicates one generation
// of one meeting.
func MeetingExtractTaskID(meetingID string, generationVersion int) string {
	return fmt.Sprintf("meeting-extract:%s:v%d", meetingID, generationVersion)
}
