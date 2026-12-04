package handler

import (
	"net/http"

	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// EmployeeAgentSummary is all an employee needs to pick an agent: no prompts,
// no knowledge base ids, no tool lists.
type EmployeeAgentSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Avatar      string `json:"avatar"`
	// AgentMode lets the chat client choose between the plain and the
	// tool-using chat endpoints.
	AgentMode string `json:"agent_mode"`
}

// employeeAgentSummaries keeps only agents the workspace opened to employees.
func employeeAgentSummaries(agents []*types.CustomAgent) []EmployeeAgentSummary {
	out := make([]EmployeeAgentSummary, 0, len(agents))
	for _, a := range agents {
		if a == nil || !a.Config.EmployeeRunnable {
			continue
		}
		out = append(out, EmployeeAgentSummary{
			ID:          a.ID,
			Name:        a.Name,
			Description: a.Description,
			Avatar:      a.Avatar,
			AgentMode:   a.Config.AgentMode,
		})
	}
	return out
}

// ListEmployeeAgents lists the agents an employee may chat with.
// GET /api/v1/employee/agents
//
// ListEmployeeAgents godoc
// @Summary      员工可用的智能体
// @Description  只返回被标记为「允许员工使用」的智能体，且只含名称、简介等展示信息
// @Tags         智能体
// @Produce      json
// @Success      200  {object}  map[string]interface{}  "智能体摘要列表"
// @Failure      500  {object}  errors.AppError         "服务器错误"
// @Security     Bearer
// @Security     ApiKeyAuth
// @Router       /employee/agents [get]
func (h *CustomAgentHandler) ListEmployeeAgents(c *gin.Context) {
	ctx := c.Request.Context()
	agents, err := h.service.ListAgents(ctx)
	if err != nil {
		logger.ErrorWithFields(ctx, err, nil)
		_ = c.Error(errors.NewInternalServerError("Failed to list agents"))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": employeeAgentSummaries(agents)})
}
