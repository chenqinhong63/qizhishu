// 企业管理 MVP（TASK-C3）每小时扫描 job：纯系统扫库，不调大模型。
//
// 只做一件事：每小时整点扫三类到期事件，各写一条站内通知
// （走 C1 的 EnterpriseNoticeWriter，自动享受 24h 去重与 22:00–08:00
// 静默）。数字与日期只从数据库取；不发 IM、不发邮件。
//
// 例外（US-04）：合同到期提醒在 08:00 那次扫描暂缓，留到 08:30 写；
// 08:30 漏跑时 09:00 及以后的扫描仍会写出（暂缓不是丢弃）。
//
// 三类事件（详细计划 §4 的默认口径；边界定义与 C2 简报一致，
// "3 天未跟进" = 上次跟进满 3 整天，won/lost 的客户不进扫描）：
//   - 跟进：客户 3 天未跟进（上次跟进满 3 天，或从未跟进时按建档日
//     算），或下次跟进日就是今天；两者同时满足时只发逾期那条，
//     一个客户一次扫描最多一条跟进通知；
//   - 高价值升级：value_level = high 且 7 天未回复时，另给老板
//     （owner/admin）发一条升级通知（详细计划 §4 老板规则第 1 条，
//     US-07）；source 与普通逾期不同，互不干扰；
//   - 合同：只取 active、到期日恰好是 T-30 / T-7 / T-1 当天
//     （types.ContractReminderStage 的定义）；过期（已过到期日）
//     不进扫描，过期提醒由老板在台账里看；
//   - 入职：未完成项，截止日已过发逾期通知；否则入职日在 3 天内
//     （含入职当天）发材料未齐通知；同一项一次扫描最多一条，
//     逾期优先于材料提醒。
//
// 收件人：事件所属行的负责人（owner_id）+ 该租户全部在职的
// owner/admin（老板看全租户）；viewer/employee 不收扫描通知。
// 收件人只取本租户在职成员，跨租户不透传。
//
// 幂等：source_id 按（规则 + 行 + 日期）稳定取值，同一事件 1 小时内
// 重扫、或多实例同时触发，都被写入器的 24h 去重挡掉；
// 逾期类 source 不带日期，一天内只提醒一次，次日条件仍满足时再提醒。
// 失败不重试：某收件人写入失败只记下来、继续下一个，最后汇总成
// 一个 error 返回，调用方（调度器）不得重跑本次 Run。
//
// 本文件只有 job 本体 + 取数逻辑；怎么在整点触发它（cron 驱动的
// Start/Stop、容器接线）见合并步骤的接线清单，不在本任务里写。
// 注意：Automation 记录跑的是 Agent 会话（automation_runner.go 的
// runOnce 要求 agent executor），不能驱动这个不调模型的纯扫库 job；
// 接线应走 robfig/cron 驱动（仿 internal/datasource/scheduler.go），
// 不要建 Automation 记录。
package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// EnterpriseScanCronExpr is the wall-clock schedule of the hourly scan:
// at the top of every hour. EnterpriseScanCronExprSeconds is the same
// schedule in the 6-field (seconds first) syntax the datasource
// scheduler's robfig/cron parser uses. EnterpriseScanTimezone is its
// IANA timezone.
const (
	EnterpriseScanCronExpr        = "0 * * * *"
	EnterpriseScanCronExprSeconds = "0 0 * * * *"
	EnterpriseScanTimezone        = "Asia/Shanghai"
)

const (
	// enterpriseScanMaxScanPages bounds one table scan per tenant: 10
	// pages x 100 rows. An hourly scan never needs more; the bound keeps
	// a pathological tenant from turning the job into a full-table walk.
	enterpriseScanMaxScanPages = 10
	enterpriseScanPageSize     = 100
	// enterpriseScanFollowupOverdueDays is the "3 days without follow-up"
	// threshold, shared with the daily brief (C2): at least 3 whole days
	// since the last contact (or since creation, if never followed up).
	enterpriseScanFollowupOverdueDays = 3
	// enterpriseScanHighValueEscalationDays is the boss escalation
	// threshold for high-value prospects (detailed plan §4, US-07):
	// 7 whole days without a reply.
	enterpriseScanHighValueEscalationDays = 7
)

// EnterpriseScanRunResult is what one Run observed. Err (returned
// alongside) is non-nil when any tenant/member/write failed; the counts
// still describe what did happen, so the caller can log and move on
// without retrying.
type EnterpriseScanRunResult struct {
	RunAt             time.Time
	SkippedQuietHours bool
	TenantsScanned    int
	EventsFound       int
	NoticesWritten    int
	UsersFailed       int
}

// enterpriseScanEvent is one due event found by the scan, before fan-out
// to recipients. OwnerID is the row owner; AdminsOnly marks the
// high-value escalation, which goes to owner/admin members only.
type enterpriseScanEvent struct {
	Kind       string
	Title      string
	Body       string
	Link       string
	SourceType string
	SourceID   string
	OwnerID    string
	AdminsOnly bool
}

// EnterpriseScanJob scans the enterprise tables once an hour and writes
// one notice per due event to the row owner plus the tenant owner/admins.
type EnterpriseScanJob struct {
	tenants    interfaces.TenantRepository
	members    interfaces.TenantMemberRepository
	customers  interfaces.CustomerRepository
	contracts  interfaces.ContractRepository
	onboarding interfaces.OnboardingRepository
	writer     *EnterpriseNoticeWriter
	now        func() time.Time
}

// NewEnterpriseScanJob builds the job. All repositories are the
// tenant-scoped ones from the B modules; the writer is C1's
// EnterpriseNoticeWriter. Nothing fires until Run is called.
func NewEnterpriseScanJob(
	tenants interfaces.TenantRepository,
	members interfaces.TenantMemberRepository,
	customers interfaces.CustomerRepository,
	contracts interfaces.ContractRepository,
	onboarding interfaces.OnboardingRepository,
	writer *EnterpriseNoticeWriter,
) *EnterpriseScanJob {
	return &EnterpriseScanJob{
		tenants:    tenants,
		members:    members,
		customers:  customers,
		contracts:  contracts,
		onboarding: onboarding,
		writer:     writer,
		now:        time.Now,
	}
}

// Run scans every tenant once and writes one notice per due event.
// It never retries internally and never invents a lock: a second Run in
// the same hour is a no-op for writes because the writer dedups on
// (tenant, user, kind, source_id) within 24h.
func (j *EnterpriseScanJob) Run(ctx context.Context) (*EnterpriseScanRunResult, error) {
	if j == nil || j.tenants == nil || j.members == nil || j.customers == nil ||
		j.contracts == nil || j.onboarding == nil || j.writer == nil {
		return nil, errors.New("enterprise scan job is not configured")
	}
	now := j.now()
	res := &EnterpriseScanRunResult{RunAt: now}
	if enterpriseNoticeInQuietHours(now) {
		res.SkippedQuietHours = true
		return res, nil
	}
	shanghaiNow := now.In(enterpriseNoticeLocation)
	today := types.NewDateOnly(shanghaiNow)

	tenants, err := j.tenants.ListTenants(ctx)
	if err != nil {
		return res, fmt.Errorf("list tenants for hourly scan: %w", err)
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
		admins := enterpriseScanAdmins(members)
		active := enterpriseScanActiveMembers(members)
		if err := j.scanTenant(ctx, tenant.ID, admins, active, today, shanghaiNow, res); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return res, errors.Join(errs...)
	}
	return res, nil
}

// enterpriseScanAdmins collects the user IDs of active owner/admin
// members, in member-list order.
func enterpriseScanAdmins(members []*types.TenantMember) []string {
	var out []string
	for _, m := range members {
		if m == nil || m.Status != types.TenantMemberStatusActive {
			continue
		}
		switch m.Role {
		case types.TenantRoleOwner, types.TenantRoleAdmin:
			out = append(out, m.UserID)
		}
	}
	return out
}

// enterpriseScanActiveMembers indexes active members by user ID, so a
// row owner who left the tenant gets no notice.
func enterpriseScanActiveMembers(members []*types.TenantMember) map[string]bool {
	out := map[string]bool{}
	for _, m := range members {
		if m == nil || m.Status != types.TenantMemberStatusActive {
			continue
		}
		out[m.UserID] = true
	}
	return out
}

// scanTenant scans one tenant's three tables and writes every due event.
// Contract expiry events are held back at the 08:00 run: US-04 requires
// them to arrive at 08:30, and the 08:00 hourly scan would otherwise
// write them first (the writer's 24h dedup would then block the 08:30
// run). A later run the same day still writes them, so a missed 08:30
// run only delays, never drops, the reminders.
func (j *EnterpriseScanJob) scanTenant(
	ctx context.Context, tenantID uint64, admins []string, active map[string]bool,
	today types.DateOnly, now time.Time, res *EnterpriseScanRunResult,
) error {
	var errs []error
	for _, ev := range j.followupEvents(ctx, tenantID, today, now, &errs) {
		j.notify(ctx, tenantID, admins, active, ev, res, &errs)
	}
	if !enterpriseScanDeferContracts(now) {
		for _, ev := range j.contractEvents(ctx, tenantID, now, &errs) {
			j.notify(ctx, tenantID, admins, active, ev, res, &errs)
		}
	}
	for _, ev := range j.onboardingEvents(ctx, tenantID, today, now, &errs) {
		j.notify(ctx, tenantID, admins, active, ev, res, &errs)
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

// enterpriseScanDeferContracts reports whether the contract-expiry scan
// should be skipped for this run: at the 08:00 run the contract events
// are held back so they arrive at 08:30 (US-04). The hourly cron fires
// on the hour, so only the 08:00 run matches (hour 8, minute 0); the
// 08:30 run and every later run write them normally.
func enterpriseScanDeferContracts(now time.Time) bool {
	return now.Hour() == 8 && now.Minute() == 0
}

// notify fans one event out to its recipients: the row owner (unless
// AdminsOnly) plus every tenant owner/admin, each at most once, each
// only if still an active member. A failed write is counted and
// collected; it never stops the remaining recipients or events.
func (j *EnterpriseScanJob) notify(
	ctx context.Context, tenantID uint64, admins []string, active map[string]bool,
	ev enterpriseScanEvent, res *EnterpriseScanRunResult, errs *[]error,
) {
	res.EventsFound++
	recipients := map[string]bool{}
	if !ev.AdminsOnly && ev.OwnerID != "" && active[ev.OwnerID] {
		recipients[ev.OwnerID] = true
	}
	for _, a := range admins {
		recipients[a] = true
	}
	for userID := range recipients {
		written, err := j.writer.Write(ctx, &EnterpriseNotice{
			TenantID:   tenantID,
			UserID:     userID,
			Kind:       ev.Kind,
			Title:      ev.Title,
			Body:       ev.Body,
			Link:       ev.Link,
			SourceType: ev.SourceType,
			SourceID:   ev.SourceID,
		})
		if err != nil {
			res.UsersFailed++
			*errs = append(*errs, fmt.Errorf("write scan notice for user %s in tenant %d: %w", userID, tenantID, err))
			continue
		}
		if written {
			res.NoticesWritten++
		}
	}
}

// followupEvents returns the due follow-up events for one tenant:
// overdue (>=3 days), due-today, and the high-value 7-day escalation.
// One customer yields at most one of overdue/due-today; the escalation
// is a separate event with its own source.
func (j *EnterpriseScanJob) followupEvents(
	ctx context.Context, tenantID uint64, today types.DateOnly, now time.Time,
	errs *[]error,
) []enterpriseScanEvent {
	var out []enterpriseScanEvent
	for page := 1; page <= enterpriseScanMaxScanPages; page++ {
		rows, total, err := j.customers.ListCustomers(ctx, tenantID, &types.CustomerListFilter{
			Page: page, PageSize: enterpriseScanPageSize,
		})
		if err != nil {
			*errs = append(*errs, fmt.Errorf("list customers for hourly scan: %w", err))
			return out
		}
		for _, c := range rows {
			out = append(out, enterpriseScanFollowupEvents(c, today, now)...)
		}
		if len(rows) == 0 || page*enterpriseScanPageSize >= int(total) {
			break
		}
	}
	return out
}

// enterpriseScanFollowupEvents is the pure per-customer rule: overdue
// beats due-today, and the high-value escalation is independent of both.
func enterpriseScanFollowupEvents(c *types.CustomerListItem, today types.DateOnly, now time.Time) []enterpriseScanEvent {
	if c == nil || c.Stage == types.CustomerStageWon || c.Stage == types.CustomerStageLost {
		return nil
	}
	last := c.LastFollowedAt
	neverFollowed := last == nil
	if neverFollowed {
		last = &c.CreatedAt
	}
	overdue := int(now.Sub(*last).Hours() / 24)
	var out []enterpriseScanEvent
	switch {
	case overdue >= enterpriseScanFollowupOverdueDays:
		var detail string
		if neverFollowed {
			detail = "未跟进过，建档 " + shanghaiDate(c.CreatedAt)
		} else {
			detail = "上次跟进 " + shanghaiDate(*c.LastFollowedAt)
		}
		out = append(out, enterpriseScanEvent{
			Kind:       EnterpriseNoticeFollowupDue,
			Title:      fmt.Sprintf("跟进逾期：%s 已 %d 天未跟进", c.Name, overdue),
			Body:       fmt.Sprintf("客户 %s 已 %d 天未跟进（%s）。\n数据来源：customers 表。", c.Name, overdue, detail),
			Link:       "/platform/customers/" + c.ID,
			SourceType: "enterprise_scan",
			SourceID:   "scan:followup-overdue:" + c.ID,
			OwnerID:    c.OwnerID,
		})
		if c.ValueLevel == types.CustomerValueHigh && overdue >= enterpriseScanHighValueEscalationDays {
			out = append(out, enterpriseScanEvent{
				Kind:       EnterpriseNoticeFollowupDue,
				Title:      fmt.Sprintf("高价值商机 7 天未回复：%s", c.Name),
				Body:       fmt.Sprintf("高价值客户 %s 已 %d 天未回复（%s），请老板关注。\n数据来源：customers 表。", c.Name, overdue, detail),
				Link:       "/platform/customers/" + c.ID,
				SourceType: "enterprise_scan",
				SourceID:   "scan:followup-highvalue:" + c.ID,
				OwnerID:    c.OwnerID,
				AdminsOnly: true,
			})
		}
	case c.NextFollowAt != nil && sameShanghaiDate(*c.NextFollowAt, today):
		var lastDetail string
		if neverFollowed {
			lastDetail = "未跟进过，建档 " + shanghaiDate(c.CreatedAt)
		} else {
			lastDetail = "上次跟进 " + shanghaiDate(*c.LastFollowedAt)
		}
		out = append(out, enterpriseScanEvent{
			Kind:       EnterpriseNoticeFollowupDue,
			Title:      fmt.Sprintf("跟进到期：%s 今天到期", c.Name),
			Body:       fmt.Sprintf("客户 %s 的跟进今天到期（%s）。\n数据来源：customers 表。", c.Name, lastDetail),
			Link:       "/platform/customers/" + c.ID,
			SourceType: "enterprise_scan",
			SourceID:   "scan:followup-due:" + c.ID + ":" + today.String(),
			OwnerID:    c.OwnerID,
		})
	}
	return out
}

// contractEvents returns the T-30/T-7/T-1 events for one tenant.
func (j *EnterpriseScanJob) contractEvents(
	ctx context.Context, tenantID uint64, now time.Time,
	errs *[]error,
) []enterpriseScanEvent {
	var out []enterpriseScanEvent
	for page := 1; page <= enterpriseScanMaxScanPages; page++ {
		rows, total, err := j.contracts.ListContracts(ctx, tenantID, &types.ContractListFilter{
			Page: page, PageSize: enterpriseScanPageSize,
			Status: types.ContractStatusActive, Sort: "end_date", Order: "asc",
		})
		if err != nil {
			*errs = append(*errs, fmt.Errorf("list contracts for hourly scan: %w", err))
			return out
		}
		for _, k := range rows {
			if ev, ok := enterpriseScanContractEvent(k, now); ok {
				out = append(out, ev)
			}
		}
		if len(rows) == 0 || page*enterpriseScanPageSize >= int(total) {
			break
		}
	}
	return out
}

// enterpriseScanContractEvent is the pure per-contract rule: only active
// contracts, only on the exact T-30/T-7/T-1 day.
func enterpriseScanContractEvent(k *types.Contract, now time.Time) (enterpriseScanEvent, bool) {
	if k == nil || k.Status != types.ContractStatusActive {
		return enterpriseScanEvent{}, false
	}
	stage, ok := types.ContractReminderStage(k.EndDate, now)
	if !ok {
		return enterpriseScanEvent{}, false
	}
	days := types.ContractDaysUntilExpiry(k.EndDate, now)
	return enterpriseScanEvent{
		Kind:       EnterpriseNoticeContractExpiry,
		Title:      fmt.Sprintf("合同%s到期：%s（%d 天后到期）", stage, k.Name, days),
		Body:       fmt.Sprintf("合同 %s（对方 %s）%s 到期，到期日 %s，负责人 %s。\n数据来源：contracts 表。", k.Name, k.Counterparty, stage, k.EndDate.String(), k.OwnerID),
		Link:       "/platform/contracts/" + k.ID,
		SourceType: "enterprise_scan",
		SourceID:   "scan:contract:" + k.ID + ":" + stage,
		OwnerID:    k.OwnerID,
	}, true
}

// onboardingEvents returns the overdue / materials-missing events for
// one tenant. One item yields at most one event per scan; overdue beats
// the materials reminder.
func (j *EnterpriseScanJob) onboardingEvents(
	ctx context.Context, tenantID uint64, today types.DateOnly, now time.Time,
	errs *[]error,
) []enterpriseScanEvent {
	var out []enterpriseScanEvent
	notDone := false
	for page := 1; page <= enterpriseScanMaxScanPages; page++ {
		rows, total, err := j.onboarding.ListTasks(ctx, tenantID, &types.OnboardingTaskListFilter{
			Page: page, PageSize: enterpriseScanPageSize, Done: &notDone,
		})
		if err != nil {
			*errs = append(*errs, fmt.Errorf("list onboarding tasks for hourly scan: %w", err))
			return out
		}
		for _, t := range rows {
			if ev, ok := enterpriseScanOnboardingEvent(t, today, now); ok {
				out = append(out, ev)
			}
		}
		if len(rows) == 0 || page*enterpriseScanPageSize >= int(total) {
			break
		}
	}
	return out
}

// enterpriseScanOnboardingEvent is the pure per-item rule.
func enterpriseScanOnboardingEvent(t *types.OnboardingTask, today types.DateOnly, now time.Time) (enterpriseScanEvent, bool) {
	if t == nil || t.Done {
		return enterpriseScanEvent{}, false
	}
	base := enterpriseScanEvent{
		Kind:       EnterpriseNoticeOnboardingMaterials,
		Link:       "/platform/employee-onboarding",
		SourceType: "enterprise_scan",
		OwnerID:    t.OwnerID,
	}
	switch {
	case t.IsOverdueAt(now):
		overdue := int(today.Time.Sub(t.DueDate.Time).Hours() / 24)
		base.Title = fmt.Sprintf("入职清单逾期：%s 的「%s」已逾期 %d 天", t.EmployeeName, t.Item, overdue)
		base.Body = fmt.Sprintf("新员工 %s（入职日 %s）的「%s」已逾期 %d 天，截止 %s。\n数据来源：onboarding_tasks 表。", t.EmployeeName, t.JoinDate.String(), t.Item, overdue, t.DueDate.String())
		base.SourceID = "scan:onboarding-overdue:" + t.ID
		return base, true
	case t.NeedsMaterialReminderAt(now):
		daysToJoin := int(t.JoinDate.Time.Sub(today.Time).Hours() / 24)
		if daysToJoin == 0 {
			base.Title = fmt.Sprintf("今天入职：%s 的「%s」未完成", t.EmployeeName, t.Item)
		} else {
			base.Title = fmt.Sprintf("入职前 %d 天：%s 的「%s」未完成", daysToJoin, t.EmployeeName, t.Item)
		}
		base.Body = fmt.Sprintf("新员工 %s（入职日 %s）的「%s」未完成，截止 %s。\n数据来源：onboarding_tasks 表。", t.EmployeeName, t.JoinDate.String(), t.Item, t.DueDate.String())
		base.SourceID = "scan:onboarding-materials:" + t.ID
		return base, true
	}
	return enterpriseScanEvent{}, false
}

// shanghaiDate / sameShanghaiDate are defined in enterprise_brief.go
// (same package) and reused here, so dates are always Shanghai dates.
