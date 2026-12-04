package im

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type fakeContributionService struct {
	interfaces.ContributionService

	submitCalls int
	submitted   *types.SubmitContributionRequest
	caller      types.Caller
	submitErr   error

	listResult *types.ContributionListResult
	listCaller types.Caller
}

func (f *fakeContributionService) Submit(
	ctx context.Context, req *types.SubmitContributionRequest,
) (*types.Contribution, error) {
	f.submitCalls++
	f.submitted = req
	f.caller = types.CallerFromContext(ctx)
	if f.submitErr != nil {
		return nil, f.submitErr
	}
	return &types.Contribution{ID: "c1"}, nil
}

func (f *fakeContributionService) ListMine(
	ctx context.Context, _ *types.ContributionListFilter,
) (*types.ContributionListResult, error) {
	f.listCaller = types.CallerFromContext(ctx)
	return f.listResult, nil
}

func contributeCtx(platform Platform, content string) *CommandContext {
	return &CommandContext{
		TenantID: 7,
		Incoming: &IncomingMessage{Platform: platform, UserID: "zhangsan", UserName: "张三", Content: content},
	}
}

func TestContributeCommandFilesUnderPseudoIdentity(t *testing.T) {
	svc := &fakeContributionService{}
	cmd := newContributeCommand(svc)

	res, err := cmd.Execute(context.Background(), contributeCtx(PlatformWeCom, "/投稿 第一行\n第二行  带空格"), nil)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if !strings.Contains(res.Content, "已提交") {
		t.Fatalf("reply = %q, want a confirmation", res.Content)
	}
	if svc.submitted.Content != "第一行\n第二行  带空格" {
		t.Fatalf("content = %q, line breaks and spaces must survive", svc.submitted.Content)
	}
	if svc.caller.TenantID != 7 || svc.caller.Role != types.TenantRoleEmployee {
		t.Fatalf("caller = %+v, want tenant 7 with the employee role", svc.caller)
	}
	if want := imContributorID(PlatformWeCom, "zhangsan"); svc.caller.UserID != want {
		t.Fatalf("submitter = %q, want %q", svc.caller.UserID, want)
	}
	if !strings.Contains(svc.submitted.SubmitterName, "张三") || !strings.Contains(svc.submitted.SubmitterName, "wecom") {
		t.Fatalf("submitter name = %q, want the display name and the platform", svc.submitted.SubmitterName)
	}
}

func TestContributeCommandRefusesUnstablePlatformsAndEmptyBodies(t *testing.T) {
	svc := &fakeContributionService{}
	cmd := newContributeCommand(svc)

	res, err := cmd.Execute(context.Background(), contributeCtx(PlatformTelegram, "/投稿 内容"), nil)
	if err != nil || !strings.Contains(res.Content, "暂不支持") {
		t.Fatalf("telegram: res=%v err=%v, want the unsupported notice", res, err)
	}
	res, err = cmd.Execute(context.Background(), contributeCtx(PlatformFeishu, "/投稿"), nil)
	if err != nil || !strings.Contains(res.Content, "用法") {
		t.Fatalf("empty body: res=%v err=%v, want the usage text", res, err)
	}
	if svc.submitCalls != 0 {
		t.Fatalf("service was called %d times, want 0", svc.submitCalls)
	}
}

func TestContributeCommandExplainsRefusals(t *testing.T) {
	cases := map[string]struct {
		err  error
		want string
	}{
		"disabled":  {types.ErrContributionDisabled, "还没有开启"},
		"too many":  {types.ErrContributionTooManyPending, "太多"},
		"duplicate": {types.ErrContributionDuplicate, "已经提交过"},
		"invalid":   {types.ErrContributionInvalidInput, "不符合要求"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cmd := newContributeCommand(&fakeContributionService{submitErr: tc.err})
			res, err := cmd.Execute(context.Background(), contributeCtx(PlatformFeishu, "/投稿 内容"), nil)
			if err != nil || !strings.Contains(res.Content, tc.want) {
				t.Fatalf("res=%v err=%v, want %q", res, err, tc.want)
			}
		})
	}

	boom := errors.New("db down")
	cmd := newContributeCommand(&fakeContributionService{submitErr: boom})
	if _, err := cmd.Execute(context.Background(), contributeCtx(PlatformFeishu, "/投稿 内容"), nil); !errors.Is(err, boom) {
		t.Fatalf("infrastructure error = %v, want it returned", err)
	}
}

func TestMineCommandListsOnlyTheSendersSubmissions(t *testing.T) {
	svc := &fakeContributionService{listResult: &types.ContributionListResult{Items: []*types.Contribution{
		{Title: "报销流程", Status: types.ContributionStatusPending},
		{Title: "年假规则", Status: types.ContributionStatusRejected, ReviewNote: "信息过期"},
	}}}
	res, err := newMineCommand(svc).Execute(context.Background(), contributeCtx(PlatformWeCom, "/我的投稿"), nil)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	for _, want := range []string{"待审核", "报销流程", "已拒绝", "信息过期"} {
		if !strings.Contains(res.Content, want) {
			t.Fatalf("reply = %q, want it to contain %q", res.Content, want)
		}
	}
	if want := imContributorID(PlatformWeCom, "zhangsan"); svc.listCaller.UserID != want {
		t.Fatalf("listed as %q, want %q: the list is scoped by this identity", svc.listCaller.UserID, want)
	}
}

func TestContributorIDFitsTheSubmitterColumnAndSeparatesAccounts(t *testing.T) {
	a := imContributorID(PlatformWeCom, "zhangsan")
	if len(a) > 36 {
		t.Fatalf("id %q is %d chars, the column holds 36", a, len(a))
	}
	if a != imContributorID(PlatformWeCom, "zhangsan") {
		t.Fatal("the identity must be stable")
	}
	if a == imContributorID(PlatformFeishu, "zhangsan") || a == imContributorID(PlatformWeCom, "lisi") {
		t.Fatal("different accounts must not share an identity")
	}
}
