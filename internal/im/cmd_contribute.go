package im

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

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

// contributionContext carries the pseudo identity of the chat account into the
// service. The role is the lowest one: it is only ever used to list that
// same person's own submissions.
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
	return "投稿现仅限管理员在网站提交，聊天软件里不能投稿。"
}

// ContributeCommand implements /投稿 <content>. Chat accounts carry no
// workspace role, so the command cannot verify the sender is an
// administrator: every attempt is refused with a pointer to the website,
// where the Admin+ route guard enforces the rule.
func (c *ContributeCommand) Execute(ctx context.Context, cmdCtx *CommandContext, _ []string) (*CommandResult, error) {
	_, ok := contributionContext(ctx, cmdCtx)
	if !ok {
		return &CommandResult{Content: contributeUnsupported}, nil
	}
	return &CommandResult{Content: "投稿现仅限管理员在网站提交，请到网站里提交。"}, nil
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
