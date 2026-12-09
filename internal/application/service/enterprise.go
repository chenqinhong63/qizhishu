// 企业管理 MVP（TASK-A3）权限骨架：B1–B4 共用的 service 层入口。
//
// 只做两件事，不写任何业务模块：
//  1. enterpriseIdentity：service 层入口身份校验（仿 contributionIdentity）。
//  2. logEnterpriseDenied：越权审计的最小封装（复用现有 audit_logs 表）。
//
// 守卫对照表（路由守卫见 internal/router/rbac.go，service 层只做第二道检查）：
//
//	列表/详情           g.Viewer()            读是 Viewer+；employee 默认被拒
//	新建                 g.Contributor()       无归属资源，只能按角色拦
//	本人单条改/删        g.OwnedXxxOrAdmin()   配 CreatorLookup；查不到或跨租户返回 404，
//	                                         不返回 403（防租户探测）
//	审批/发布/生效       g.Admin()             Admin+ 专属
//	提醒规则/模板配置    g.Admin()；租户级设置 g.Owner()
//	员工自助             g.Employee() + service 内按 Caller.UserID 过滤
//	                                         （自己的入职清单、自己的通知已读）
//	导出/删除租户级数据  g.Owner()
//
// 租户隔离四层，缺一不可：auth 中间件解析租户 → service 从 context 取租户
// （enterpriseIdentity）→ repo 每条 SQL 拼 tenant_id = ? → 路由守卫按角色拦截。
// 绝不信任 URL / body 里的 tenant。
package service

import (
	"context"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// enterpriseIdentity is the service-layer entry check shared by the
// enterprise modules (customers, contracts, onboarding). It mirrors
// contributionIdentity: the caller comes from types.CallerFromContext,
// and a zero tenant or an empty user means "not authenticated" (401).
//
// B1–B4 call it at the top of every method, before touching any
// repository:
//
//	tenantID, userID, err := enterpriseIdentity(ctx)
//	if err != nil {
//		return nil, err
//	}
func enterpriseIdentity(ctx context.Context) (tenantID uint64, userID string, err error) {
	caller := types.CallerFromContext(ctx)
	if caller.TenantID == 0 || caller.UserID == "" {
		return 0, "", apperrors.NewUnauthorizedError("authentication required")
	}
	return caller.TenantID, caller.UserID, nil
}

// enterpriseSeesAllTenants reports whether the caller may read the whole
// tenant: owner and admin only. Every other role (contributor, viewer,
// employee, or an unrecognised role) may only read their own rows, so a
// read service must force owner_id = the caller or reject a foreign row
// with a 404. Fail closed: an unknown role never widens the scope.
func enterpriseSeesAllTenants(ctx context.Context) bool {
	role := types.CallerFromContext(ctx).Role
	return role == types.TenantRoleOwner || role == types.TenantRoleAdmin
}

// recordDeniedAccess logs a service-layer ownership denial into the
// existing audit_logs table (action rbac.access_denied, outcome denied).
// The service layer has no HTTP request to describe, so RequestPath and
// RequestMethod stay empty — the row still carries tenant, actor, role,
// action, target and outcome, which is what US-09 asks for. Best-effort:
// a failing write is ignored, audit must never break the business call.
//
// Call it only where the row is known to exist and the caller is not
// its owner (a true denial). A missing row is a plain 404 and must not
// be logged, or mistyped ids would pollute the audit log.
func recordDeniedAccess(ctx context.Context, audit interfaces.AuditLogService, targetType, targetID string) {
	_ = logEnterpriseDenied(ctx, audit, targetType, targetID, "", "")
}

// logEnterpriseDenied records a service-layer access denial into the
// existing audit_logs table (types.AuditLog, action rbac.access_denied).
// Best-effort and nil-tolerant, like tenantMemberService.emitAudit: a nil
// audit service is a no-op, and a write failure is returned for the caller
// to ignore — audit must never break the business operation.
//
// Identity (tenant, actor, role) is taken from ctx; when the ctx carries
// no tenant the denial cannot be attributed, so nothing is written.
func logEnterpriseDenied(
	ctx context.Context,
	audit interfaces.AuditLogService,
	targetType, targetID, requestPath, requestMethod string,
) error {
	if audit == nil {
		return nil
	}
	caller := types.CallerFromContext(ctx)
	if caller.TenantID == 0 {
		return nil
	}
	return audit.Log(ctx, &types.AuditLog{
		TenantID:      caller.TenantID,
		ActorUserID:   caller.UserID,
		ActorRole:     string(caller.Role),
		Action:        types.AuditActionAccessDenied,
		TargetType:    targetType,
		TargetID:      targetID,
		RequestPath:   requestPath,
		RequestMethod: requestMethod,
		Outcome:       types.AuditOutcomeDenied,
	})
}
