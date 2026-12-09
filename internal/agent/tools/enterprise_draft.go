package tools

import (
	"fmt"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Enterprise draft (TASK-C4): the deterministic draft text for enterprise
// reminder runs.
//
// Why a pure renderer instead of letting the model free-write the draft:
// the numbers in a reminder must come from the database, not from model
// text. The four tools above return structured rows; this renderer turns
// those rows into the Chinese draft, cites the source table per section, and
// never invents a figure.
//
// Where the draft comes from: an interactive agent session that calls the
// four read-only tools. The session's Automation run stores the rendered
// text in AutomationRun.Answer, and the existing runner moves the run to
// awaiting_approval with a pending agent_prompts entry (see
// automation_runner.go record()), after which NotificationService.Notify
// writes a DB-only notification. The scheduled brief/scan jobs do NOT
// produce drafts: they are pure database scans driven by robfig/cron and
// write notifications directly via the notice writer; they never call this
// renderer and never run an Automation record. Nothing here sends IM/mail
// or writes business tables — approval happens before any external send,
// by a ConfirmedTool-gated write tool, which is out of scope for this MVP.
// ---------------------------------------------------------------------------

// EnterpriseDraftInput is everything RenderEnterpriseDraft needs. Every
// field comes from a tool result, i.e. from a database row.
type EnterpriseDraftInput struct {
	Date       time.Time
	Followups  []EnterpriseFollowupRow
	Contracts  []EnterpriseContractRow
	Onboarding []EnterpriseOnboardingSummary
	Pipeline   EnterprisePipelineSummary
}

// RenderEnterpriseDraft renders the draft from tool results only. An empty
// input renders a no-items draft, never numbers.
func RenderEnterpriseDraft(in EnterpriseDraftInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "【草稿 · 仅供确认】企知枢业务提醒（%s）\n", in.Date.Format("2006-01-02"))
	b.WriteString("以下内容由只读工具从数据库生成，数字全部来自数据库；\n")
	b.WriteString("未经确认不会自动发送，也不会写库。\n")

	any := false

	if len(in.Followups) > 0 {
		any = true
		fmt.Fprintf(&b, "\n一、跟进逾期（来源：customers 表，共 %d 条）\n", len(in.Followups))
		for i, r := range in.Followups {
			fmt.Fprintf(&b, "%d. %s（负责人 %s）：", i+1, r.Name, r.OwnerID)
			if r.DaysOverdue > 0 {
				fmt.Fprintf(&b, "已逾期 %d 天", r.DaysOverdue)
			} else {
				b.WriteString("今日到期")
			}
			if r.LastFollowedAt != nil {
				fmt.Fprintf(&b, "，上次跟进 %s", r.LastFollowedAt.Format("2006-01-02"))
			} else {
				b.WriteString("，从未跟进")
			}
			b.WriteString("\n")
		}
	}

	if len(in.Contracts) > 0 {
		any = true
		fmt.Fprintf(&b, "\n二、合同到期（来源：contracts 表，共 %d 条）\n", len(in.Contracts))
		for i, r := range in.Contracts {
			fmt.Fprintf(&b, "%d. %s（对方 %s）：%s 到期，还剩 %d 天",
				i+1, r.Name, r.Counterparty, r.EndDate.String(), r.DaysUntilExpiry)
			if r.ReminderStage != "" {
				fmt.Fprintf(&b, "（%s）", r.ReminderStage)
			}
			if r.Amount != nil {
				fmt.Fprintf(&b, "，金额 %.2f", *r.Amount)
			}
			b.WriteString("\n")
		}
	}

	if len(in.Onboarding) > 0 {
		any = true
		fmt.Fprintf(&b, "\n三、入职清单（来源：onboarding_tasks 表，共 %d 人）\n", len(in.Onboarding))
		for _, s := range in.Onboarding {
			fmt.Fprintf(&b, "%s（入职 %s）：共 %d 项，已完成 %d 项，未完成 %d 项，"+
				"其中逾期 %d 项\n",
				s.EmployeeName, s.JoinDate.String(), s.Total, s.Done, s.Pending, s.Overdue)
		}
	}

	if in.Pipeline.TotalCount > 0 {
		any = true
		fmt.Fprintf(&b, "\n四、销售管道（来源：customers 表）\n")
		fmt.Fprintf(&b, "共 %d 个客户，合计金额 %.2f；已赢单 %d 个，金额 %.2f\n",
			in.Pipeline.TotalCount, in.Pipeline.TotalAmount, in.Pipeline.WonCount, in.Pipeline.WonAmount)
		for _, s := range in.Pipeline.ByStage {
			fmt.Fprintf(&b, "· %s：%d 个，金额 %.2f\n", s.Stage, s.Count, s.Amount)
		}
	}

	if !any {
		b.WriteString("\n暂无待办。\n")
	}

	b.WriteString("\n数据来源：customers、contracts、onboarding_tasks 表。")
	return b.String()
}
