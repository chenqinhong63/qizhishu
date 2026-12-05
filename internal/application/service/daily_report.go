package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/im"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// DailyReportService builds and sends the boss daily report.
type DailyReportService struct {
	db *gorm.DB
	im *im.Service

	mu      sync.Mutex
	stop    chan struct{}
	started bool
}

func NewDailyReportService(db *gorm.DB, imService *im.Service) *DailyReportService {
	return &DailyReportService{db: db, im: imService, stop: make(chan struct{})}
}

func (s *DailyReportService) Get(ctx context.Context, tenantID uint64) (*types.DailyReportSettings, error) {
	var row types.DailyReportSettings
	err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).First(&row).Error
	if err == gorm.ErrRecordNotFound {
		return &types.DailyReportSettings{TenantID: tenantID, ChatType: "direct"}, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *DailyReportService) Save(ctx context.Context, tenantID uint64, userID string, in types.DailyReportSettings) (*types.DailyReportSettings, error) {
	in.ChannelID = strings.TrimSpace(in.ChannelID)
	in.RecipientUserID = strings.TrimSpace(in.RecipientUserID)
	in.ChatID = strings.TrimSpace(in.ChatID)
	in.ChatType = strings.TrimSpace(in.ChatType)
	if in.ChatType == "" {
		in.ChatType = "direct"
	}
	if in.ChatType != "direct" && in.ChatType != "group" {
		return nil, fmt.Errorf("chat_type must be direct or group")
	}
	if in.Enabled {
		if in.ChannelID == "" {
			return nil, fmt.Errorf("channel is required")
		}
		if in.ChatType == "direct" && in.RecipientUserID == "" {
			return nil, fmt.Errorf("recipient user is required")
		}
		if in.ChatType == "group" && in.ChatID == "" {
			return nil, fmt.Errorf("chat id is required")
		}
		channel, err := s.im.GetChannelByIDAndTenant(in.ChannelID, tenantID)
		if err != nil {
			return nil, fmt.Errorf("channel not found")
		}
		if !reportPlatform(channel.Platform) {
			return nil, fmt.Errorf("daily report supports WeCom and Feishu only")
		}
	}
	row := types.DailyReportSettings{
		TenantID:        tenantID,
		Enabled:         in.Enabled,
		ChannelID:       in.ChannelID,
		RecipientUserID: in.RecipientUserID,
		ChatID:          in.ChatID,
		ChatType:        in.ChatType,
		UpdatedBy:       userID,
		UpdatedAt:       time.Now(),
	}
	err := s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"enabled", "channel_id", "recipient_user_id", "chat_id", "chat_type", "updated_by", "updated_at"}),
	}).Create(&row).Error
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, tenantID)
}

func (s *DailyReportService) Preview(ctx context.Context, tenantID uint64, now time.Time) (*types.DailyReportPreview, error) {
	if now.IsZero() {
		now = time.Now()
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -1)
	next := day.AddDate(0, 0, 1)
	preview := &types.DailyReportPreview{Date: day.Format("2006-01-02"), TopQuestions: []string{}}

	answers := s.db.WithContext(ctx).Table("messages AS m").
		Joins("JOIN sessions AS s ON s.id = m.session_id").
		Where("s.tenant_id = ? AND s.deleted_at IS NULL AND s.kind = ?", tenantID, "").
		Where("(s.description IS NULL OR s.description NOT LIKE ?)", types.SkillMaintenanceSessionMarker+"%").
		Where("m.deleted_at IS NULL AND m.role = ? AND m.is_completed = ?", "assistant", true).
		Where(sqlTimeAtOrAfter(s.db, "m.created_at"), day).
		Where(sqlTimeBefore(s.db, "m.created_at"), next)
	if err := answers.Count(&preview.Questions).Error; err != nil {
		return nil, err
	}
	if err := s.db.WithContext(ctx).Table("messages AS m").
		Joins("JOIN sessions AS s ON s.id = m.session_id").
		Where("s.tenant_id = ? AND s.deleted_at IS NULL AND s.kind = ?", tenantID, "").
		Where("(s.description IS NULL OR s.description NOT LIKE ?)", types.SkillMaintenanceSessionMarker+"%").
		Where("m.deleted_at IS NULL AND m.role = ? AND m.is_completed = ? AND m.is_fallback = ?", "assistant", true, true).
		Where(sqlTimeAtOrAfter(s.db, "m.created_at"), day).
		Where(sqlTimeBefore(s.db, "m.created_at"), next).
		Count(&preview.FallbackCount).Error; err != nil {
		return nil, err
	}

	type questionRow struct {
		Content string
	}
	var questions []questionRow
	if err := s.db.WithContext(ctx).Table("messages AS m").
		Select("m.content").
		Joins("JOIN sessions AS s ON s.id = m.session_id").
		Where("s.tenant_id = ? AND s.deleted_at IS NULL AND s.kind = ?", tenantID, "").
		Where("(s.description IS NULL OR s.description NOT LIKE ?)", types.SkillMaintenanceSessionMarker+"%").
		Where("m.deleted_at IS NULL AND m.role = ?", "user").
		Where(sqlTimeAtOrAfter(s.db, "m.created_at"), day).
		Where(sqlTimeBefore(s.db, "m.created_at"), next).
		Scan(&questions).Error; err != nil {
		return nil, err
	}
	counts := map[string]int{}
	labels := map[string]string{}
	for _, row := range questions {
		key := gapKey(row.Content)
		if key == "" {
			continue
		}
		counts[key]++
		if labels[key] == "" {
			labels[key] = strings.TrimSpace(row.Content)
		}
	}
	type ranked struct {
		key   string
		count int
	}
	rankedRows := make([]ranked, 0, len(counts))
	for key, count := range counts {
		rankedRows = append(rankedRows, ranked{key: key, count: count})
	}
	sort.Slice(rankedRows, func(i, j int) bool {
		if rankedRows[i].count != rankedRows[j].count {
			return rankedRows[i].count > rankedRows[j].count
		}
		return rankedRows[i].key < rankedRows[j].key
	})
	for i := 0; i < len(rankedRows) && i < 3; i++ {
		preview.TopQuestions = append(preview.TopQuestions, fmt.Sprintf("%s（%d）", labels[rankedRows[i].key], rankedRows[i].count))
	}

	today := now.Format("2006-01-02")
	if err := s.db.WithContext(ctx).Table("meeting_action_items").
		Where("tenant_id = ? AND deleted_at IS NULL AND status IN ? AND due_date IS NOT NULL AND due_date < ?",
			tenantID, []string{string(types.MeetingActionOpen), string(types.MeetingActionInProgress)}, today).
		Count(&preview.OverdueActions).Error; err != nil {
		return nil, err
	}
	if err := s.db.WithContext(ctx).Table("automation_runs").
		Where("tenant_id = ? AND status = ?", tenantID, types.AutomationRunFailed).
		Where(sqlTimeAtOrAfter(s.db, "scheduled_at"), day).
		Where(sqlTimeBefore(s.db, "scheduled_at"), next).
		Count(&preview.FailedRuns).Error; err != nil {
		return nil, err
	}

	var b strings.Builder
	fmt.Fprintf(&b, "企知枢日报 %s\n", preview.Date)
	fmt.Fprintf(&b, "昨日提问：%d\n", preview.Questions)
	fmt.Fprintf(&b, "未命中知识库：%d\n", preview.FallbackCount)
	if len(preview.TopQuestions) == 0 {
		b.WriteString("热门问题：无\n")
	} else {
		b.WriteString("热门问题：\n")
		for i, question := range preview.TopQuestions {
			fmt.Fprintf(&b, "%d. %s\n", i+1, question)
		}
	}
	fmt.Fprintf(&b, "逾期待办：%d\n", preview.OverdueActions)
	fmt.Fprintf(&b, "失败的自动化：%d", preview.FailedRuns)
	preview.Text = b.String()
	return preview, nil
}

// SendNow sends yesterday's report for one tenant.
func (s *DailyReportService) SendNow(ctx context.Context, tenantID uint64, now time.Time) (*types.DailyReportPreview, error) {
	settings, err := s.Get(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	preview, err := s.Preview(ctx, tenantID, now)
	if err != nil {
		return nil, err
	}
	if err := s.deliver(ctx, settings, preview.Text); err != nil {
		_ = s.db.WithContext(ctx).Model(&types.DailyReportSettings{}).
			Where("tenant_id = ?", tenantID).
			Updates(map[string]any{"last_error": err.Error(), "updated_at": time.Now()}).Error
		return nil, err
	}
	_ = s.db.WithContext(ctx).Model(&types.DailyReportSettings{}).
		Where("tenant_id = ?", tenantID).
		Updates(map[string]any{"last_sent_date": time.Now().Format("2006-01-02"), "last_error": "", "updated_at": time.Now()}).Error
	return preview, nil
}

func (s *DailyReportService) deliver(ctx context.Context, settings *types.DailyReportSettings, text string) error {
	if settings == nil || settings.ChannelID == "" {
		return fmt.Errorf("daily report is not configured")
	}
	channel, err := s.im.GetChannelByIDAndTenant(settings.ChannelID, settings.TenantID)
	if err != nil {
		return fmt.Errorf("channel not found")
	}
	if !reportPlatform(channel.Platform) {
		return fmt.Errorf("daily report supports WeCom and Feishu only")
	}
	if channel.Platform == string(im.PlatformWeCom) && channel.Mode == "websocket" {
		return fmt.Errorf("企业微信长连接不能主动推送日报，请改用回调模式的企业微信渠道或飞书渠道")
	}
	adapter, _, err := s.im.EnsureChannelAdapter(channel.ID)
	if err != nil {
		return err
	}
	chatType := im.ChatTypeDirect
	if settings.ChatType == "group" {
		chatType = im.ChatTypeGroup
	}
	incoming := &im.IncomingMessage{
		Platform: im.Platform(channel.Platform),
		UserID:   settings.RecipientUserID,
		ChatID:   settings.ChatID,
		ChatType: chatType,
	}
	return adapter.SendReply(ctx, incoming, &im.ReplyMessage{Content: text, IsFinal: true})
}

// Start checks once a minute and sends at 08:30 local time.
func (s *DailyReportService) Start() {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.mu.Unlock()
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-s.stop:
				return
			case now := <-ticker.C:
				s.maybeSend(now)
			}
		}
	}()
}

func (s *DailyReportService) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started {
		return
	}
	select {
	case <-s.stop:
	default:
		close(s.stop)
	}
}

func (s *DailyReportService) maybeSend(now time.Time) {
	if now.Hour() != 8 || now.Minute() != 30 {
		return
	}
	today := now.Format("2006-01-02")
	var rows []types.DailyReportSettings
	if err := s.db.Where("enabled = ? AND last_sent_date <> ?", true, today).Find(&rows).Error; err != nil {
		logger.Warnf(context.Background(), "[DailyReport] list settings failed: %v", err)
		return
	}
	for i := range rows {
		if _, err := s.SendNow(context.Background(), rows[i].TenantID, now); err != nil {
			logger.Warnf(context.Background(), "[DailyReport] tenant %d send failed: %v", rows[i].TenantID, err)
		}
	}
}

func reportPlatform(platform string) bool {
	switch platform {
	case string(im.PlatformWeCom), string(im.PlatformFeishu), string(im.PlatformLark):
		return true
	default:
		return false
	}
}

func sqlTimeBefore(db *gorm.DB, column string) string {
	if db.Dialector.Name() == "postgres" {
		return column + " < ?"
	}
	return "datetime(" + column + ") < datetime(?)"
}
