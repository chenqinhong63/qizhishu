// 企业管理 MVP（TASK-C1）待办通知写入器：提醒只写站内通知，不外发。
//
// 只做三件事，不碰现有 NotificationService、不建新表、不改迁移：
//  1. 去重（幂等）：写之前按 (tenant_id, user_id, kind, source_id) 查
//     24 小时内是否已写过，写过就跳过；同一客户+规则 24 小时只提醒一次。
//  2. 静默时段：22:00–08:00（Asia/Shanghai）不生成新通知，直接返回跳过。
//  3. 数字与日期只取调用方传入的结构化参数（Title/Body 由调用方在
//     C2/C3 从数据库算好再传进来）；本文件不拼模型输出、不调大模型。
//
// 复用现有 notifications 表（migration 000128）：状态只用 read_at
// （空=未读，有值=已读/已办），snoozed 不在 MVP 里做。
// CreatedAt 由写入器按注入的时钟显式赋值（生产上就是 time.Now），
// 这样去重窗口完全由同一时钟驱动，测试可拨动时间验证 24h 边界。
//
// 收件人是显式参数，不是 ctx 里的调用者：C2/C3 的 job 是代用户写通知，
// tenant 取自 job 自己扫库时读到的租户（与触发通知的那行数据同一租户），
// 不取 URL/body 里的租户。
//
// 四个 kind（沿用 automation.* 的 dotted 命名惯例）：
//
//	enterprise.followup_due          销售跟进到期（客户 3 天未跟进 / 跟进到期当天）
//	enterprise.contract_expiry       合同到期（T-30/T-7/T-1）
//	enterprise.onboarding_materials  入职材料未齐（入职前 3 天 / 入职当天未完成项）
//	enterprise.daily_brief           每日简报（08:30，≤5 条）
package service

import (
	"context"
	"strings"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// Enterprise reminder notification kinds (dotted, like automation.*).
const (
	EnterpriseNoticeFollowupDue         = "enterprise.followup_due"
	EnterpriseNoticeContractExpiry      = "enterprise.contract_expiry"
	EnterpriseNoticeOnboardingMaterials = "enterprise.onboarding_materials"
	EnterpriseNoticeDailyBrief          = "enterprise.daily_brief"
)

// enterpriseNoticeDedupWindow is the "same rule, same source, once per day" window.
const enterpriseNoticeDedupWindow = 24 * time.Hour

// enterpriseNoticeLocation is Asia/Shanghai; it falls back to a fixed
// UTC+8 zone when the system tz database is unavailable.
var enterpriseNoticeLocation = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*60*60)
}()

// EnterpriseNotice is one reminder to write. Title and Body arrive
// pre-rendered from structured data (numbers and dates already computed
// from the database by the caller); this writer never calls a model.
type EnterpriseNotice struct {
	TenantID   uint64
	UserID     string
	Kind       string
	Title      string
	Body       string
	Link       string
	SourceType string
	SourceID   string
}

// EnterpriseNoticeWriter writes enterprise reminders into the existing
// notifications table with 24h dedup and quiet-hours suppression.
type EnterpriseNoticeWriter struct {
	db  *gorm.DB
	now func() time.Time
}

// NewEnterpriseNoticeWriter builds the writer.
func NewEnterpriseNoticeWriter(db *gorm.DB) *EnterpriseNoticeWriter {
	return &EnterpriseNoticeWriter{db: db, now: time.Now}
}

// Write records n unless it is invalid (error), inside quiet hours
// (skipped, false, nil), or a duplicate of a notice written in the last
// 24h for the same (tenant, user, kind, source) (skipped, false, nil).
// A written notice is unread (ReadAt NULL); read state never lifts dedup.
func (w *EnterpriseNoticeWriter) Write(ctx context.Context, n *EnterpriseNotice) (bool, error) {
	if w == nil || w.db == nil || n == nil {
		return false, apperrors.NewBadRequestError("enterprise notice is required")
	}
	if n.TenantID == 0 || strings.TrimSpace(n.UserID) == "" || n.Kind == "" ||
		n.SourceID == "" || strings.TrimSpace(n.Title) == "" {
		return false, apperrors.NewBadRequestError(
			"enterprise notice requires tenant, user, kind, source and title")
	}
	now := w.now()
	if enterpriseNoticeInQuietHours(now) {
		return false, nil
	}
	var count int64
	if err := w.db.WithContext(ctx).Model(&types.Notification{}).
		Where("tenant_id = ? AND user_id = ? AND kind = ? AND source_id = ? AND created_at >= ?",
			n.TenantID, n.UserID, n.Kind, n.SourceID, now.Add(-enterpriseNoticeDedupWindow)).
		Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return false, nil
	}
	row := &types.Notification{
		TenantID:   n.TenantID,
		UserID:     n.UserID,
		Kind:       n.Kind,
		Title:      truncateRunesWithEllipsis(n.Title, 250),
		Body:       truncateRunesWithEllipsis(n.Body, 2000),
		Link:       n.Link,
		SourceType: n.SourceType,
		SourceID:   n.SourceID,
		CreatedAt:  now,
	}
	if err := w.db.WithContext(ctx).Create(row).Error; err != nil {
		return false, err
	}
	return true, nil
}

// enterpriseNoticeInQuietHours reports whether now falls in 22:00–08:00
// Asia/Shanghai. 22:00 is quiet, 08:00 is not.
func enterpriseNoticeInQuietHours(now time.Time) bool {
	h := now.In(enterpriseNoticeLocation).Hour()
	return h >= 22 || h < 8
}

// truncateRunesWithEllipsis mirrors NotificationService.Notify: cut to
// limit runes and mark the cut with an ellipsis. (The same-named helper
// in message_suggestion.go cuts without the marker, so this one is named
// differently on purpose.)
func truncateRunesWithEllipsis(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return s
}
