package im

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// Chat users are not workspace members, so a submission from the bot is filed
// under a stable pseudo identity derived from the platform account. It is
// stored in the 36-character submitter column, and only ever used to list that
// same person's own submissions.
const (
	contributeCommandName = "投稿"
	mineCommandName       = "我的投稿"
	contributeListLimit   = 5
	contributeTitleLimit  = 40
)

// contributionPlatforms lists the platforms whose user identifier is stable
// enough to attribute a submission. Personal WeChat and the rest follow later.
var contributionPlatforms = map[Platform]bool{
	PlatformWeCom:  true,
	PlatformFeishu: true,
}

// imContributorID derives the submitter identity of a chat account.
func imContributorID(platform Platform, userID string) string {
	sum := sha256.Sum256([]byte(string(platform) + "|" + userID))
	return "im-" + hex.EncodeToString(sum[:])[:32]
}

// commandBody returns the text after the command token, keeping its line
// breaks (the registry splits arguments on any whitespace).
func commandBody(content string) string {
	content = strings.TrimPrefix(strings.TrimSpace(content), "/")
	idx := strings.IndexFunc(content, unicode.IsSpace)
	if idx < 0 {
		return ""
	}
	return strings.TrimSpace(content[idx:])
}

// contributionContext carries the pseudo identity of the chat account into the
// service. The role is the lowest one: submitting needs nothing more.
func contributionContext(ctx context.Context, cmdCtx *CommandContext) (context.Context, bool) {
	msg := cmdCtx.Incoming
	if msg == nil || msg.UserID == "" || cmdCtx.TenantID == 0 || !contributionPlatforms[msg.Platform] {
		return ctx, false
	}
	ctx = context.WithValue(ctx, types.TenantIDContextKey, cmdCtx.TenantID)
	ctx = types.WithCaller(ctx, types.Caller{
		TenantID: cmdCtx.TenantID,
		UserID:   imContributorID(msg.Platform, msg.UserID),
		Role:     types.TenantRoleEmployee,
	})
	return ctx, true
}

const contributeUnsupported = "当前聊天软件暂不支持投稿，请到网站里提交。"

// ContributeCommand implements /投稿 <content>.
type ContributeCommand struct {
	service interfaces.ContributionService
}

func newContributeCommand(service interfaces.ContributionService) *ContributeCommand {
	return &ContributeCommand{service: service}
}

func (c *ContributeCommand) Name() string { return contributeCommandName }
func (c *ContributeCommand) Description() string {
	return "把一段内容提交给管理员审核，通过后收入知识库：/投稿 内容"
}

func (c *ContributeCommand) Execute(ctx context.Context, cmdCtx *CommandContext, _ []string) (*CommandResult, error) {
	ctx, ok := contributionContext(ctx, cmdCtx)
	if !ok {
		return &CommandResult{Content: contributeUnsupported}, nil
	}
	body := commandBody(cmdCtx.Incoming.Content)
	if body == "" {
		return &CommandResult{Content: "用法：/投稿 要提交的内容\n内容会先交给管理员审核，通过后才会收入知识库。"}, nil
	}

	msg := cmdCtx.Incoming
	name := strings.TrimSpace(msg.UserName)
	if name == "" {
		name = msg.UserID
	}
	_, err := c.service.Submit(ctx, &types.SubmitContributionRequest{
		Content:       body,
		SubmitterName: fmt.Sprintf("%s (%s)", name, msg.Platform),
	})
	switch {
	case err == nil:
		return &CommandResult{Content: "✅ 已提交，等待管理员审核。发送「/我的投稿」可以查看进度。"}, nil
	case errors.Is(err, types.ErrContributionDisabled):
		return &CommandResult{Content: "管理员还没有开启投稿。"}, nil
	case errors.Is(err, types.ErrContributionTooManyPending):
		return &CommandResult{Content: "你有太多投稿在等待审核，请等管理员处理后再提交。"}, nil
	case errors.Is(err, types.ErrContributionDuplicate):
		return &CommandResult{Content: "这段内容你已经提交过，正在等待审核。"}, nil
	case errors.Is(err, types.ErrContributionInvalidInput):
		return &CommandResult{Content: "内容不符合要求（不能为空，也不能过长）。"}, nil
	}
	return nil, err
}

// MineCommand implements /我的投稿: the sender's latest submissions and their
// state. Approval results are not pushed, this is how a person looks them up.
type MineCommand struct {
	service interfaces.ContributionService
}

func newMineCommand(service interfaces.ContributionService) *MineCommand {
	return &MineCommand{service: service}
}

func (c *MineCommand) Name() string        { return mineCommandName }
func (c *MineCommand) Description() string { return "查看我提交的内容的审核进度" }

func (c *MineCommand) Execute(ctx context.Context, cmdCtx *CommandContext, _ []string) (*CommandResult, error) {
	ctx, ok := contributionContext(ctx, cmdCtx)
	if !ok {
		return &CommandResult{Content: contributeUnsupported}, nil
	}
	res, err := c.service.ListMine(ctx, &types.ContributionListFilter{Page: 1, PageSize: contributeListLimit})
	if err != nil {
		return nil, err
	}
	if res == nil || len(res.Items) == 0 {
		return &CommandResult{Content: "你还没有提交过内容。发送「/投稿 内容」即可提交。"}, nil
	}

	var b strings.Builder
	b.WriteString("你最近的投稿：\n")
	for _, item := range res.Items {
		fmt.Fprintf(&b, "- [%s] %s", contributionStatusText(item.Status), shortTitle(item.Title))
		if item.Status == types.ContributionStatusRejected && strings.TrimSpace(item.ReviewNote) != "" {
			fmt.Fprintf(&b, "（意见：%s）", strings.TrimSpace(item.ReviewNote))
		}
		b.WriteString("\n")
	}
	return &CommandResult{Content: strings.TrimSpace(b.String())}, nil
}

func contributionStatusText(status types.ContributionStatus) string {
	switch status {
	case types.ContributionStatusPending:
		return "待审核"
	case types.ContributionStatusApproved:
		return "已通过"
	case types.ContributionStatusRejected:
		return "已拒绝"
	case types.ContributionStatusWithdrawn:
		return "已撤回"
	}
	return string(status)
}

func shortTitle(title string) string {
	title = strings.Join(strings.Fields(title), " ")
	if r := []rune(title); len(r) > contributeTitleLimit {
		return string(r[:contributeTitleLimit]) + "…"
	}
	return title
}
