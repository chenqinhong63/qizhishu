package service

import (
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// TestEnterpriseNoticeWriterWritesOnce verifies the first write lands with
// read_at unset (unread) and all structured fields intact.
func TestEnterpriseNoticeWriterWritesOnce(t *testing.T) {
	f := newAutomationFixture(t)
	w := NewEnterpriseNoticeWriter(f.db)
	w.now = func() time.Time { return f.now }

	written, err := w.Write(f.ctx, &EnterpriseNotice{
		TenantID:   automationTenant,
		UserID:     "u",
		Kind:       EnterpriseNoticeFollowupDue,
		Title:      "客户 3 天未跟进",
		Body:       "客户 ACME，负责人 u，上次跟进 2026-10-16。来源：customers 表。",
		Link:       "/platform/customers/c-1",
		SourceType: "customer",
		SourceID:   "c-1",
	})
	require.NoError(t, err)
	require.True(t, written)

	var rows []types.Notification
	require.NoError(t, f.db.Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, EnterpriseNoticeFollowupDue, rows[0].Kind)
	require.Equal(t, "c-1", rows[0].SourceID)
	require.Nil(t, rows[0].ReadAt, "new notice must be unread (read_at NULL)")
}

// TestEnterpriseNoticeWriterDedupsWithin24h verifies the idempotency rule:
// the same (tenant, user, kind, source) is written at most once per 24h,
// even after the first notice has been read.
func TestEnterpriseNoticeWriterDedupsWithin24h(t *testing.T) {
	f := newAutomationFixture(t)
	w := NewEnterpriseNoticeWriter(f.db)
	w.now = func() time.Time { return f.now }

	n := &EnterpriseNotice{
		TenantID: automationTenant, UserID: "u",
		Kind: EnterpriseNoticeContractExpiry, Title: "合同 30 天后到期",
		Body: "合同 服务协议，对方 ACME，到期日 2026-11-18。来源：contracts 表。",
		Link: "/platform/contracts/k-1", SourceType: "contract", SourceID: "k-1",
	}
	written, err := w.Write(f.ctx, n)
	require.NoError(t, err)
	require.True(t, written)

	written, err = w.Write(f.ctx, n)
	require.NoError(t, err)
	require.False(t, written, "second write within 24h must be skipped")

	// Read state does not lift the dedup: a read notice still dedups.
	require.NoError(t, NewNotificationService(f.db).MarkRead(f.ctx, nil))
	written, err = w.Write(f.ctx, n)
	require.NoError(t, err)
	require.False(t, written, "read notice still dedups within 24h")

	var count int64
	require.NoError(t, f.db.Model(&types.Notification{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
}

// TestEnterpriseNoticeWriterAllowsAfter24h verifies the window is 24h,
// not forever: the same rule may fire again once the window has passed.
func TestEnterpriseNoticeWriterAllowsAfter24h(t *testing.T) {
	f := newAutomationFixture(t)
	w := NewEnterpriseNoticeWriter(f.db)
	now := f.now
	w.now = func() time.Time { return now }

	n := &EnterpriseNotice{
		TenantID: automationTenant, UserID: "u",
		Kind: EnterpriseNoticeOnboardingMaterials, Title: "入职材料未齐",
		Body: "新员工 张三，入职日 2026-10-22，缺 身份证复印件。来源：onboarding_tasks 表。",
		Link: "/platform/employee-onboarding", SourceType: "onboarding", SourceID: "o-1",
	}
	written, err := w.Write(f.ctx, n)
	require.NoError(t, err)
	require.True(t, written)

	now = now.Add(25 * time.Hour)
	written, err = w.Write(f.ctx, n)
	require.NoError(t, err)
	require.True(t, written, "same rule may fire again after 24h")

	var count int64
	require.NoError(t, f.db.Model(&types.Notification{}).Count(&count).Error)
	require.EqualValues(t, 2, count)
}

// TestEnterpriseNoticeWriterQuietHours verifies 22:00–08:00 Asia/Shanghai
// generates nothing: the call returns skipped and writes no row.
func TestEnterpriseNoticeWriterQuietHours(t *testing.T) {
	f := newAutomationFixture(t)
	w := NewEnterpriseNoticeWriter(f.db)

	cases := []struct {
		name    string
		utcHour int // hour of day in UTC; fixture date 2026-10-19, CST = UTC+8
		daytime bool
	}{
		{"23:00 CST is quiet", 15, false},
		{"07:00 CST is quiet", 23, false}, // 23:00 UTC on 10-18 = 07:00 CST on 10-19
		{"08:00 CST is daytime", 0, true},
		{"22:00 CST is quiet", 14, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			at := time.Date(2026, 10, 18, tc.utcHour, 0, 0, 0, time.UTC)
			if tc.utcHour == 15 || tc.utcHour == 14 {
				at = time.Date(2026, 10, 19, tc.utcHour, 0, 0, 0, time.UTC)
			}
			w.now = func() time.Time { return at }
			written, err := w.Write(f.ctx, &EnterpriseNotice{
				TenantID: automationTenant, UserID: "u",
				Kind: EnterpriseNoticeDailyBrief, Title: "每日简报",
				Body: "今日 3 条待办。来源：customers/contracts/onboarding_tasks 表。",
				Link: "/platform", SourceType: "brief", SourceID: "2026-10-19",
			})
			require.NoError(t, err)
			require.Equal(t, tc.daytime, written)
		})
	}

	var count int64
	require.NoError(t, f.db.Model(&types.Notification{}).Count(&count).Error)
	require.EqualValues(t, 1, count, "only the 08:00 CST call writes")
}

// TestEnterpriseNoticeWriterIsolatesUsers verifies dedup is per recipient:
// the same kind+source for a different user is a different notice.
func TestEnterpriseNoticeWriterIsolatesUsers(t *testing.T) {
	f := newAutomationFixture(t)
	w := NewEnterpriseNoticeWriter(f.db)
	w.now = func() time.Time { return f.now }

	base := &EnterpriseNotice{
		TenantID: automationTenant, Kind: EnterpriseNoticeFollowupDue,
		Title: "客户 3 天未跟进", Body: "客户 ACME。来源：customers 表。",
		Link: "/platform/customers/c-1", SourceType: "customer", SourceID: "c-1",
	}
	u1 := *base
	u1.UserID = "u"
	u2 := *base
	u2.UserID = "v"

	written, err := w.Write(f.ctx, &u1)
	require.NoError(t, err)
	require.True(t, written)
	written, err = w.Write(f.ctx, &u2)
	require.NoError(t, err)
	require.True(t, written, "different user must not be deduped")

	var count int64
	require.NoError(t, f.db.Model(&types.Notification{}).Count(&count).Error)
	require.EqualValues(t, 2, count)
}

// TestEnterpriseNoticeWriterRejectsInvalidInput verifies the boundary
// checks: a notice without tenant, user, kind, source or title is a
// caller bug and must fail loudly instead of writing a useless row.
func TestEnterpriseNoticeWriterRejectsInvalidInput(t *testing.T) {
	f := newAutomationFixture(t)
	w := NewEnterpriseNoticeWriter(f.db)
	w.now = func() time.Time { return f.now }

	valid := &EnterpriseNotice{
		TenantID: automationTenant, UserID: "u",
		Kind: EnterpriseNoticeFollowupDue, Title: "客户 3 天未跟进",
		Body: "客户 ACME。来源：customers 表。",
		Link: "/platform/customers/c-1", SourceType: "customer", SourceID: "c-1",
	}
	cases := map[string]func(*EnterpriseNotice){
		"zero tenant":  func(n *EnterpriseNotice) { n.TenantID = 0 },
		"empty user":   func(n *EnterpriseNotice) { n.UserID = "" },
		"empty kind":   func(n *EnterpriseNotice) { n.Kind = "" },
		"empty source": func(n *EnterpriseNotice) { n.SourceID = "" },
		"empty title":  func(n *EnterpriseNotice) { n.Title = "" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			n := *valid
			mutate(&n)
			written, err := w.Write(f.ctx, &n)
			require.Error(t, err)
			require.False(t, written)
		})
	}

	var count int64
	require.NoError(t, f.db.Model(&types.Notification{}).Count(&count).Error)
	require.EqualValues(t, 0, count)
}
