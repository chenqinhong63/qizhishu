// 企业管理 MVP（TASK-C2）每日 08:30 简报 job：纯系统扫库，不调大模型。
//
// 只做一件事：每天 08:30（Asia/Shanghai）为每个需要简报的用户写一条
// enterprise.daily_brief 站内通知，内容是结构化数据拼出来的 ≤5 条待办
// （每类最多 2 条），数字与日期只从数据库取。写通知走 C1 的
// EnterpriseNoticeWriter，自动享受 24h 去重与 22:00–08:00 静默。
//
// 收件范围（按详细计划 §4 的默认口径）：
//   - 老板（owner/admin）：全租户三类都看；
//   - 销售（contributor）：只看自己负责的客户/合同（owner_id = 本人）；
//   - HR：只看自己负责的入职清单（owner_id = 本人）。系统里没有 HR 角色，
//     入职清单的负责人就是 HR 的落点；一个人既负责客户又负责入职时，
//     两类都会出现在他自己的简报里；
//   - viewer/employee：不写简报（viewer 没有负责范围，employee 进不了
//     /platform，简报是行动清单不是只读浏览）。
//
// 三类待办的取数规则（全部用仓库已有的查询 + 应用层日期判断）：
//   - 跟进：排除 won/lost；上次跟进（含从未跟进时按建档日算）超过 3 天，
//     或下次跟进日就是今天；按逾期天数倒序取最多 2 条；
//   - 合同：只取 active、到期日在今天起 30 天内的，按到期日升序取最多 2 条
//     （已过期的不进简报，过期提醒是 C3 扫描的职责）；
//   - 入职：只取未完成的，逾期未做或入职日在 3 天内的，按截止日升序取最多 2 条。
//
// 失败不重试：Run 一次只扫一遍；某用户的写入失败只记下来、继续给下一个
// 用户写，最后把失败汇总成一个 error 返回，调用方（调度器）不得重跑
// 本次 Run——重跑也不会多写，因为同一天同一用户的简报 source_id
// （brief:<tenant>:<日期>）在写入器里 24h 去重。同一槽位重复认领靠
// 调度层的 AutomationRun 唯一槽位保证，本 job 不自己发明锁。
//
// 本文件只有 job 本体 + 取数逻辑；怎么在 08:30 触发它（cron 驱动的
// Start/Stop、容器接线）见合并步骤的接线清单，不在本任务里写。
// 注意：Automation 记录跑的是 Agent 会话（automation_runner.go 的
// runOnce 要求 agent executor），不能驱动这个不调模型的纯扫库 job；
// 接线应走 robfig/cron 驱动（仿 internal/datasource/scheduler.go）或
// 裸 ticker（仿 AuditLogRetentionRunner），不要建 Automation 记录。
package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// EnterpriseBriefCronExpr is the wall-clock schedule of the daily brief:
// 08:30 every day. EnterpriseBriefTimezone is its IANA timezone.
const (
	EnterpriseBriefCronExpr = "30 8 * * *"
	EnterpriseBriefTimezone = "Asia/Shanghai"
)

// Brief caps from the reminder rules (detailed plan §4): at most 5 lines
// in one brief, at most 2 lines per category.
const (
	EnterpriseBriefMaxItems       = 5
	EnterpriseBriefMaxPerCategory = 2
	// enterpriseBriefMaxScanPages bounds one table scan per user: 10
	// pages x 100 rows. A daily brief never needs more; the bound keeps
	// a pathological tenant from turning the job into a full-table walk.
	enterpriseBriefMaxScanPages = 10
	enterpriseBriefPageSize     = 100
)

// BriefCategory is one of the three to-do kinds a brief line can come from.
type BriefCategory string

const (
	BriefCategoryFollowup   BriefCategory = "followup"
	BriefCategoryContract   BriefCategory = "contract"
	BriefCategoryOnboarding BriefCategory = "onboarding"
)

// BriefItem is one to-do line of a brief. Line is the full display text
// (already rendered from structured DB values); Link jumps to the row.
type BriefItem struct {
	Category BriefCategory
	Line     string
	Link     string
}

// EnterpriseBriefRunResult is what one Run observed. Err (returned
// alongside) is non-nil when any tenant/member/write failed; the counts
// still describe what did happen, so the caller can log and move on
// without retrying.
type EnterpriseBriefRunResult struct {
	RunAt             time.Time
	SkippedQuietHours bool
	TenantsScanned    int
	UsersConsidered   int
	NoticesWritten    int
	UsersSkippedEmpty int
	UsersFailed       int
}

// EnterpriseBriefJob scans the enterprise tables once a day and writes
// one daily-brief notice per user who has anything to do.
type EnterpriseBriefJob struct {
	tenants    interfaces.TenantRepository
	members    interfaces.TenantMemberRepository
	customers  interfaces.CustomerRepository
	contracts  interfaces.ContractRepository
	onboarding interfaces.OnboardingRepository
	writer     *EnterpriseNoticeWriter
	now        func() time.Time
}

// NewEnterpriseBriefJob builds the job. All repositories are the
// tenant-scoped ones from the B modules; the writer is C1's
// EnterpriseNoticeWriter. Nothing fires until Run is called.
func NewEnterpriseBriefJob(
	tenants interfaces.TenantRepository,
	members interfaces.TenantMemberRepository,
	customers interfaces.CustomerRepository,
	contracts interfaces.ContractRepository,
	onboarding interfaces.OnboardingRepository,
	writer *EnterpriseNoticeWriter,
) *EnterpriseBriefJob {
	return &EnterpriseBriefJob{
		tenants:    tenants,
		members:    members,
		customers:  customers,
		contracts:  contracts,
		onboarding: onboarding,
		writer:     writer,
		now:        time.Now,
	}
}

// Run scans every tenant once and writes one daily-brief notice per user
// who has at least one to-do. It never retries internally and never
// invents a lock: a second Run on the same day is a no-op because the
// writer dedups on source_id brief:<tenant>:<date>.
func (j *EnterpriseBriefJob) Run(ctx context.Context) (*EnterpriseBriefRunResult, error) {
	if j == nil || j.tenants == nil || j.members == nil || j.customers == nil ||
		j.contracts == nil || j.onboarding == nil || j.writer == nil {
		return nil, errors.New("enterprise brief job is not configured")
	}
	now := j.now()
	res := &EnterpriseBriefRunResult{RunAt: now}
	if enterpriseNoticeInQuietHours(now) {
		res.SkippedQuietHours = true
		return res, nil
	}
	today := types.NewDateOnly(now.In(enterpriseNoticeLocation))

	tenants, err := j.tenants.ListTenants(ctx)
	if err != nil {
		return res, fmt.Errorf("list tenants for daily brief: %w", err)
	}
	var errs []error
	for _, tenant := range tenants {
		res.TenantsScanned++
		members, err := j.members.ListByTenant(ctx, tenant.ID)
		if err != nil {
			res.UsersFailed++
			errs = append(errs, fmt.Errorf("list members of tenant %d: %w", tenant.ID, err))
			continue
		}
		for _, m := range members {
			if m.Status != types.TenantMemberStatusActive {
				continue
			}
			switch m.Role {
			case types.TenantRoleOwner, types.TenantRoleAdmin, types.TenantRoleContributor:
			default:
				continue // viewer/employee get no brief
			}
			res.UsersConsidered++
			if err := j.briefOneUser(ctx, tenant.ID, m, today, now, res); err != nil {
				res.UsersFailed++
				errs = append(errs, err)
			}
		}
	}
	if len(errs) > 0 {
		return res, errors.Join(errs...)
	}
	return res, nil
}

// briefOneUser builds one member's brief and writes it, or skips when
// there is nothing to do.
func (j *EnterpriseBriefJob) briefOneUser(
	ctx context.Context, tenantID uint64, m *types.TenantMember,
	today types.DateOnly, now time.Time, res *EnterpriseBriefRunResult,
) error {
	items, err := j.collectItems(ctx, tenantID, m, today, now)
	if err != nil {
		return fmt.Errorf("collect brief items for user %s in tenant %d: %w", m.UserID, tenantID, err)
	}
	if len(items) == 0 {
		res.UsersSkippedEmpty++
		return nil
	}
	var lines []string
	for i, it := range items {
		lines = append(lines, fmt.Sprintf("%d. %s", i+1, it.Line))
	}
	lines = append(lines, "数据来源：customers、contracts、onboarding_tasks 表。")
	body := strings.Join(lines, "\n")
	notice := &EnterpriseNotice{
		TenantID:   tenantID,
		UserID:     m.UserID,
		Kind:       EnterpriseNoticeDailyBrief,
		Title:      fmt.Sprintf("每日简报 · %s（%d 条待办）", today.String(), len(items)),
		Body:       body,
		Link:       "/platform",
		SourceType: "enterprise_brief",
		SourceID:   fmt.Sprintf("brief:%d:%s", tenantID, today.String()),
	}
	written, err := j.writer.Write(ctx, notice)
	if err != nil {
		return fmt.Errorf("write daily brief for user %s in tenant %d: %w", m.UserID, tenantID, err)
	}
	if written {
		res.NoticesWritten++
	}
	return nil
}

// collectItems gathers at most 2 items per category, most urgent first,
// then caps the merged list at 5 in category order
// (follow-up, contract, onboarding).
func (j *EnterpriseBriefJob) collectItems(
	ctx context.Context, tenantID uint64, m *types.TenantMember,
	today types.DateOnly, now time.Time,
) ([]BriefItem, error) {
	// Admin+ sees the whole tenant; a contributor only sees rows they own.
	ownerScope := ""
	if m.Role == types.TenantRoleContributor {
		ownerScope = m.UserID
	}
	followups, err := j.followupItems(ctx, tenantID, ownerScope, m.UserID, today, now)
	if err != nil {
		return nil, err
	}
	contracts, err := j.contractItems(ctx, tenantID, ownerScope, m.UserID, today, now)
	if err != nil {
		return nil, err
	}
	onboardings, err := j.onboardingItems(ctx, tenantID, ownerScope, today, now)
	if err != nil {
		return nil, err
	}
	merged := append(append(followups, contracts...), onboardings...)
	if len(merged) > EnterpriseBriefMaxItems {
		merged = merged[:EnterpriseBriefMaxItems]
	}
	return merged, nil
}

// followupItems returns up to 2 overdue / due-today customers, most
// overdue first. A customer yields at most one line.
func (j *EnterpriseBriefJob) followupItems(
	ctx context.Context, tenantID uint64, ownerScope, recipientID string,
	today types.DateOnly, now time.Time,
) ([]BriefItem, error) {
	type candidate struct {
		item    BriefItem
		overdue int // whole days past the last contact; 0 for due-today
	}
	var candidates []candidate
	for page := 1; page <= enterpriseBriefMaxScanPages; page++ {
		rows, total, err := j.customers.ListCustomers(ctx, tenantID, &types.CustomerListFilter{
			Page: page, PageSize: enterpriseBriefPageSize, OwnerID: ownerScope,
		})
		if err != nil {
			return nil, fmt.Errorf("list customers for brief: %w", err)
		}
		for _, c := range rows {
			if c.Stage == types.CustomerStageWon || c.Stage == types.CustomerStageLost {
				continue
			}
			last := c.LastFollowedAt
			neverFollowed := last == nil
			if neverFollowed {
				last = &c.CreatedAt
			}
			overdue := int(now.Sub(*last).Hours() / 24)
			var line string
			switch {
			case overdue > 3:
				parts := []string{}
				if neverFollowed {
					parts = append(parts, "未跟进过，建档 "+shanghaiDate(c.CreatedAt))
				} else {
					parts = append(parts, "上次跟进 "+shanghaiDate(*c.LastFollowedAt))
				}
				if c.OwnerID != recipientID {
					parts = append(parts, "负责人 "+c.OwnerID)
				}
				line = fmt.Sprintf("[跟进] %s %d 天未跟进（%s）", c.Name, overdue, strings.Join(parts, "；"))
			case c.NextFollowAt != nil && sameShanghaiDate(*c.NextFollowAt, today):
				parts := []string{"今天"}
				if c.OwnerID != recipientID {
					parts = append(parts, "负责人 "+c.OwnerID)
				}
				line = fmt.Sprintf("[跟进] %s 跟进到期（%s）", c.Name, strings.Join(parts, "；"))
			default:
				continue
			}
			candidates = append(candidates, candidate{
				item:    BriefItem{Category: BriefCategoryFollowup, Line: line, Link: "/platform/customers/" + c.ID},
				overdue: overdue,
			})
		}
		if len(rows) == 0 || page*enterpriseBriefPageSize >= int(total) {
			break
		}
	}
	sort.SliceStable(candidates, func(i, k int) bool {
		if candidates[i].overdue != candidates[k].overdue {
			return candidates[i].overdue > candidates[k].overdue
		}
		return candidates[i].item.Line < candidates[k].item.Line
	})
	var out []BriefItem
	for _, c := range candidates {
		if len(out) >= EnterpriseBriefMaxPerCategory {
			break
		}
		out = append(out, c.item)
	}
	return out, nil
}

// contractItems returns up to 2 active contracts expiring within 30 days,
// nearest expiry first (the repository already sorts end_date ascending).
func (j *EnterpriseBriefJob) contractItems(
	ctx context.Context, tenantID uint64, ownerScope, recipientID string,
	today types.DateOnly, now time.Time,
) ([]BriefItem, error) {
	// The repository takes its own owner filter; contributors only see
	// their own contracts. EndDateTo is today+30d, so the window is
	// [today, today+30d]; expired contracts never enter a brief.
	endTo := today.Time.AddDate(0, 0, 30)
	var out []BriefItem
	for page := 1; page <= enterpriseBriefMaxScanPages && len(out) < EnterpriseBriefMaxPerCategory; page++ {
		rows, total, err := j.contracts.ListContracts(ctx, tenantID, &types.ContractListFilter{
			Page: page, PageSize: enterpriseBriefPageSize,
			Status:      types.ContractStatusActive,
			Sort:        "end_date",
			Order:       "asc",
			EndDateFrom: today.String(),
			EndDateTo:   types.NewDateOnly(endTo).String(),
		})
		if err != nil {
			return nil, fmt.Errorf("list contracts for brief: %w", err)
		}
		for _, k := range rows {
			// The contract repository has no OwnerID filter, so the
			// sales "only my own" scope is applied here: a contributor
			// never sees another salesperson's contracts.
			if ownerScope != "" && k.OwnerID != ownerScope {
				continue
			}
			days := types.ContractDaysUntilExpiry(k.EndDate, now.In(enterpriseNoticeLocation))
			if days < 0 || days > 30 {
				continue
			}
			when := fmt.Sprintf("%d 天后到期", days)
			if days == 0 {
				when = "今天到期"
			}
			parts := []string{"到期日 " + k.EndDate.String(), "对方 " + k.Counterparty}
			if k.OwnerID != recipientID {
				parts = append(parts, "负责人 "+k.OwnerID)
			}
			line := fmt.Sprintf("[合同] %s %s（%s）", k.Name, when, strings.Join(parts, "；"))
			out = append(out, BriefItem{Category: BriefCategoryContract, Line: line, Link: "/platform/contracts/" + k.ID})
			if len(out) >= EnterpriseBriefMaxPerCategory {
				break
			}
		}
		if len(rows) == 0 || page*enterpriseBriefPageSize >= int(total) {
			break
		}
	}
	return out, nil
}

// onboardingItems returns up to 2 undone checklist items that are either
// overdue or belong to an employee joining within 3 days, earliest due
// date first. One line per item.
func (j *EnterpriseBriefJob) onboardingItems(
	ctx context.Context, tenantID uint64, ownerScope string,
	today types.DateOnly, now time.Time,
) ([]BriefItem, error) {
	notDone := false
	var rows []*types.OnboardingTask
	for page := 1; page <= enterpriseBriefMaxScanPages; page++ {
		items, total, err := j.onboarding.ListTasks(ctx, tenantID, &types.OnboardingTaskListFilter{
			Page: page, PageSize: enterpriseBriefPageSize,
			OwnerID: ownerScope, Done: &notDone,
		})
		if err != nil {
			return nil, fmt.Errorf("list onboarding tasks for brief: %w", err)
		}
		rows = append(rows, items...)
		if len(items) == 0 || page*enterpriseBriefPageSize >= int(total) {
			break
		}
	}
	type candidate struct {
		item BriefItem
		due  time.Time // zero due date sorts last
	}
	var candidates []candidate
	for _, t := range rows {
		var line string
		switch {
		case t.IsOverdueAt(now):
			overdue := int(today.Time.Sub(t.DueDate.Time).Hours() / 24)
			line = fmt.Sprintf("[入职] %s：%s 已逾期 %d 天（入职日 %s，截止 %s）",
				t.EmployeeName, t.Item, overdue, t.JoinDate.String(), t.DueDate.String())
		case t.NeedsMaterialReminderAt(now):
			line = fmt.Sprintf("[入职] %s：%s 入职前未完成（入职日 %s，截止 %s）",
				t.EmployeeName, t.Item, t.JoinDate.String(), t.DueDate.String())
		default:
			continue
		}
		due := t.DueDate.Time
		if t.DueDate.IsZero() {
			due = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		candidates = append(candidates, candidate{
			item: BriefItem{Category: BriefCategoryOnboarding, Line: line, Link: "/platform/employee-onboarding"},
			due:  due,
		})
	}
	sort.SliceStable(candidates, func(i, k int) bool {
		if !candidates[i].due.Equal(candidates[k].due) {
			return candidates[i].due.Before(candidates[k].due)
		}
		return candidates[i].item.Line < candidates[k].item.Line
	})
	var out []BriefItem
	for _, c := range candidates {
		if len(out) >= EnterpriseBriefMaxPerCategory {
			break
		}
		out = append(out, c.item)
	}
	return out, nil
}

// sameShanghaiDate reports whether t falls on the given Shanghai calendar
// date.
func sameShanghaiDate(t time.Time, day types.DateOnly) bool {
	return types.NewDateOnly(t.In(enterpriseNoticeLocation)).String() == day.String()
}

// shanghaiDate formats t as YYYY-MM-DD in Asia/Shanghai.
func shanghaiDate(t time.Time) string {
	return t.In(enterpriseNoticeLocation).Format("2006-01-02")
}
