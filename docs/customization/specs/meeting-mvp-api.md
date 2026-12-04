# 会议纪要 MVP API 接口设计（Meeting Assistant MVP REST API）

> **基础路径**：`/api/v1/meetings`（注册于 `internal/router/routes_meeting.go`，挂载至 `internal/router/router.go` 的 `v1` 路由组）  
> **认证方式**：与现有 `/api/v1` 保持一致——`Authorization: Bearer <jwt>` 或 `X-API-Key` + `X-Tenant-ID`（`internal/middleware/auth.go`、`frontend/src/utils/request.ts`）。**实现注记（T7）**：会议接口未声明 API Key 策略，按网关默认拒绝，`X-API-Key`（含 full-access）一律 `403`，仅支持登录用户的 JWT。  
> **统一响应信封**：对齐 WeKnora 既有规范（参考 `internal/handler/session/voice_input.go:143`、`internal/handler/knowledge.go`）：
> - 成功：`{ "success": true, "data": ... }`
> - 分页：`{ "success": true, "data": [...], "total": 42, "page": 1, "page_size": 20 }`
> - 错误：通过 `c.Error(apperrors.New*Error(...))` 由 `internal/middleware/error_handler.go` 统一输出。

---

## 一、权限模型与错误码约定

### 1.1 权限要求映射（基于 `internal/middleware/rbac.go`）

| 角色（`types.TenantRole`） | 列表/详情 | 创建会议 | 生成/编辑/确认/删除 | 归档到知识库 |
|---|---|---|---|---|
| `viewer` | 允许（本空间） | 拒绝 `403` | 拒绝 `403` | 拒绝 `403` |
| `contributor` | 允许（本空间） | 允许 | 允许（**仅本人创建**，`RequireOwnershipOrRole`） | 允许（本人创建的会议 **且** 对目标知识库有写权限） |
| `admin` / `owner` | 允许（本空间） | 允许 | 允许（本空间全部） | 允许（且对目标知识库有写权限） |

### 1.2 统一错误码约定

| HTTP Status | 错误场景 | 返回消息示例 |
|---|---|---|
| `400 Bad Request` | 必填项缺失、空转写文本、超长（>100,000 字符）、非法枚举值、非法日期格式 | `"raw_transcript cannot be empty"` |
| `401 Unauthorized` | 未携带有效 JWT / API Key | `"Unauthorized: missing authentication"` |
| `403 Forbidden` | 角色不足、非创建人操作、无目标知识库写权限 | `"permission denied"` |
| `404 Not Found` | 会议 / 待办 / 风险 / 目标知识库不存在或属于其他租户（绝不泄露跨租户存在性） | `"meeting not found"` |
| `409 Conflict` | 状态机冲突：正在生成中重复触发、未确认会议禁止归档、已确认会议禁止直接覆盖生成、正在归档中 | `"meeting must be confirmed before archiving"` |
| `500 Internal Server Error` | 数据库/队列入队异常、知识库归档下游未知失败 | `"failed to enqueue meeting extraction task"` |

---

## 二、接口总览表

| # | 方法 | 路径 | 功能 | 最低权限 |
|---|---|---|---|---|
| 1 | `POST` | `/api/v1/meetings` | 创建会议（保存元信息与原始转写文本） | `contributor` |
| 2 | `GET` | `/api/v1/meetings` | 分页查询历史会议列表（多维筛选） | `viewer` |
| 3 | `GET` | `/api/v1/meetings/:id` | 查询会议详情（含原文、纪要、待办、风险） | `viewer` |
| 4 | `DELETE` | `/api/v1/meetings/:id` | 软删除会议（含子表） | `contributor`（本人）/ `admin` |
| 5 | `POST` | `/api/v1/meetings/:id/generate` | 触发 AI 异步生成会议纪要、待办与风险 | `contributor`（本人）/ `admin` |
| 6 | `PUT` | `/api/v1/meetings/:id` | 修改会议基本信息、转写文本或纪要（摘要/讨论/结论） | `contributor`（本人）/ `admin` |
| 7 | `POST` | `/api/v1/meetings/:id/action-items` | 手动新增一条待办事项 | `contributor`（本人）/ `admin` |
| 8 | `PUT` | `/api/v1/meetings/:id/action-items/:item_id` | 修改指定待办事项（内容/责任人/时间/状态） | `contributor`（本人）/ `admin` |
| 9 | `DELETE` | `/api/v1/meetings/:id/action-items/:item_id` | 软删除指定待办事项 | `contributor`（本人）/ `admin` |
| 10 | `POST` | `/api/v1/meetings/:id/risks` | 手动新增一条风险/争议/待确认事项 | `contributor`（本人）/ `admin` |
| 11 | `PUT` | `/api/v1/meetings/:id/risks/:risk_id` | 修改指定风险/争议/待确认事项 | `contributor`（本人）/ `admin` |
| 12 | `DELETE` | `/api/v1/meetings/:id/risks/:risk_id` | 软删除指定风险/争议/待确认事项 | `contributor`（本人）/ `admin` |
| 13 | `POST` | `/api/v1/meetings/:id/confirm` | 确认会议结果（解锁归档） | `contributor`（本人）/ `admin` |
| 14 | `POST` | `/api/v1/meetings/:id/unconfirm` | 撤回确认（回到 `generated` 以便重新编辑或重新生成） | `contributor`（本人）/ `admin` |
| 15 | `POST` | `/api/v1/meetings/:id/archive` | 将已确认会议归档（或重新同步）到目标知识库 | `contributor`（本人+KB写）/ `admin` |

---

## 三、核心接口详细契约

### 3.1 创建会议：`POST /api/v1/meetings`
- **请求体（JSON）**：
  ```json
  {
    "title": "Q4 企业知识库二期需求评审会",
    "meeting_date": "2026-12-03",
    "project_name": "WeKnora企业版",
    "customer_name": "内部研发",
    "department_name": "AI平台部",
    "participants": ["张三", "李四", "王五"],
    "raw_transcript": "[00:00:12] 张三：今天对齐下周交付节奏...\n[00:01:05] 李四：接口文档我周五前出完..."
  }
  ```
- **参数校验**：
  - `title`：必填，去除首尾空白后 1~255 字符；创建接口只校验长度，归档时标题会经 `secutils.ValidateInput` 校验（`CreateKnowledgeFromManual`），前端一律以文本插值渲染；
  - `meeting_date`：可选，格式 `YYYY-MM-DD`，省略时默认服务端当前日期；
  - `raw_transcript`：创建草稿时允许为空，但若非空上限 `100,000` 字符（rune）；
  - `project_name` / `customer_name` / `department_name`：可选，各最长 128 字符；
  - `participants`：可选字符串数组，最多 100 人。
- **返回（`201 Created`）**：`{ "success": true, "data": { "id": "uuid", "status": "draft", "archive_status": "not_archived", ... } }`。
- **错误**：`400` 参数非法、`403` 权限不足。

### 3.2 查询会议列表：`GET /api/v1/meetings`
- **Query 参数**：
  - `page`（默认 `1`）、`page_size`（默认 `20`，最大 `100`）；
  - `keyword`（模糊匹配 `title` / `summary`）；
  - `status`（`draft|generating|generated|failed|confirmed|archived`）；
  - `archive_status`（`not_archived|archiving|archived|failed`）；
  - `project_name`、`customer_name`、`department_name`；
  - `date_from`、`date_to`（`YYYY-MM-DD`）。
- **返回（`200 OK`）**：不含 `raw_transcript` 与 `raw_ai_output` 大字段，附带统计计数：
  ```json
  {
    "success": true,
    "data": [
      {
        "id": "uuid",
        "title": "Q4 企业知识库二期需求评审会",
        "meeting_date": "2026-12-03",
        "project_name": "WeKnora企业版",
        "customer_name": "内部研发",
        "department_name": "AI平台部",
        "status": "generated",
        "archive_status": "not_archived",
        "archived_kb_id": "",
        "archived_knowledge_id": "",
        "action_item_count": 5,
        "unassigned_action_count": 1,
        "risk_count": 2,
        "created_by": "user-uuid",
        "created_at": "2026-12-03T10:00:00Z",
        "updated_at": "2026-12-03T10:05:00Z"
      }
    ],
    "total": 1,
    "page": 1,
    "page_size": 20
  }
  ```

### 3.3 查询会议详情：`GET /api/v1/meetings/:id`
- **返回（`200 OK`）**：完整会议对象 + 排序后的 `action_items[]` + `risks[]`（含 `risk`、`dispute`、`open_question` 三类）+ 归档关联信息。
- **前端轮询**：当 `status === "generating"` 时，前端每 2 秒轮询此接口直至进入 `generated` 或 `failed`。
- **错误**：`404` 会议不存在或跨租户访问。

### 3.4 触发 AI 生成会议纪要：`POST /api/v1/meetings/:id/generate`
- **请求体（JSON，全部可选）**：
  ```json
  {
    "model_id": "builtin-deepseek-chat",
    "force_overwrite": false
  }
  ```
- **业务规则**：
  - 校验 `raw_transcript` 去除空白后非空且 `<= 100,000` 字符，否则 `400`；
  - 若当前 `status == "generating"` 且未超时，返回 `409 Conflict`（防重复提交）；
  - 若当前 `status == "confirmed"` 或 `"archived"`，返回 `409 Conflict`（必须先撤回确认）；
  - 若当前已有人工编辑记录且 `force_overwrite == false`，返回 `409 Conflict`（提示前端弹二次确认）；
  - 若 `model_id` 为空，解析空间默认 `KnowledgeQA` 模型；若无可用对话模型返回 `400`；
  - 原子更新 `status = "generating"`、`generation_version += 1`、`generation_error = ""` 并入队 `TypeMeetingExtract`。
- **返回（`202 Accepted`）**：
  ```json
  {
    "success": true,
    "data": {
      "meeting_id": "uuid",
      "status": "generating",
      "generation_version": 1,
      "model_id": "builtin-deepseek-chat",
      "task_id": "meeting-extract:uuid:v1"
    }
  }
  ```

### 3.5 修改会议纪要与基本信息：`PUT /api/v1/meetings/:id`
- **请求体（JSON，支持部分字段更新）**：
  ```json
  {
    "title": "更新后的会议标题",
    "meeting_date": "2026-12-03",
    "project_name": "WeKnora企业版",
    "customer_name": "客户A",
    "department_name": "研发部",
    "participants": ["张三", "李四"],
    "raw_transcript": "仅 draft/failed/generated 允许修改原始文本",
    "summary": "人工修订后的会议摘要",
    "discussions": [
      {
        "topic": "架构选型",
        "points": ["复用现有 KnowledgeService"],
        "evidence_quote": "我们直接复用 KnowledgeService",
        "evidence_line_start": 12,
        "evidence_line_end": 14
      }
    ],
    "conclusions": [
      {
        "id": "c-1",
        "content": "采用独立业务表 + 手工知识沉淀方案",
        "has_conflict": false,
        "conflict_note": "",
        "evidence_quote": "就按独立表加 KnowledgeService 归档走",
        "evidence_line_start": 35,
        "evidence_line_end": 36
      }
    ]
  }
  ```
- **状态限制**：
  - `generating` 状态禁止修改（`409`）；
  - `confirmed` / `archived` 状态禁止直接修改纪要内容（需先调用 `unconfirm` 撤回确认，返回 `409`）。

### 3.6 修改待办事项：`PUT /api/v1/meetings/:id/action-items/:item_id`
- **请求体（JSON，部分更新）**：
  ```json
  {
    "title": "输出会议模块 OpenAPI 规格",
    "detail": "包含错误码和权限矩阵",
    "assignee_name": "李四",
    "assignee_user_id": "",
    "assignee_status": "assigned",
    "due_date": "2026-12-05",
    "due_date_raw": "本周五前",
    "due_date_status": "specified",
    "priority": "high",
    "status": "in_progress"
  }
  ```
- **联动规则**：
  - 当人工将 `assignee_name` 填为非空且未显式传 `assignee_status` 时，服务端自动将 `assignee_status` 置为 `assigned`；清空 `assignee_name` 时自动置为 `unassigned`；
  - 同理，`due_date` 填合法日期自动置 `due_date_status = specified`，清空置 `unspecified`；
  - 每次修改标记 `is_edited = true`；
  - **注意**：允许在 `confirmed` / `archived` 状态下仅更新待办执行进度 `status`（`open → in_progress → done`），不破坏已确认纪要锁定态；修改任务正文/责任人/截止时间则要求先撤回确认或按规范记录审计。

### 3.7 修改风险 / 争议 / 待确认事项：`PUT /api/v1/meetings/:id/risks/:risk_id`
- **请求体（JSON，部分更新）**：
  ```json
  {
    "kind": "risk",
    "title": "长音频转写超时风险",
    "description": "超过25MB的录音单次上传会被厂商拒绝",
    "severity": "high",
    "impact": "1小时以上会议录音无法直接导入",
    "mitigation": "MVP 先支持转写文本粘贴，二期实现分片转写",
    "owner_name": "王五",
    "status": "mitigated"
  }
  ```
- **校验**：`kind` 仅允许 `risk | dispute | open_question`；`severity` 仅允许 `high | medium | low`；`status` 仅允许 `open | confirmed | mitigated | resolved | dismissed`。

### 3.8 确认会议结果：`POST /api/v1/meetings/:id/confirm`
- **请求体**：`{}`（可选 `confirm_note` 写入审计日志）。
- **前置校验**：
  - 仅 `status == "generated"` 允许确认；若为 `draft`/`generating`/`failed` 返回 `409 Conflict`；
  - 摘要与结论/待办/风险不可全部为空，否则返回 `400`；
  - 若存在 `unassigned` 待办或 `open_question`，**不强行阻断确认**，但在响应 `warnings` 中显式返回未分配数量与待确认数量供前端提醒。
- **返回（`200 OK`）**：更新 `status = "confirmed"`、`confirmed_by`、`confirmed_at`，并返回 `{ "meeting": {...}, "warnings": { "unassigned_action_count": 1, "open_question_count": 2 } }`。

### 3.9 归档到知识库：`POST /api/v1/meetings/:id/archive`
- **请求体（JSON）**：
  ```json
  {
    "knowledge_base_id": "kb-uuid",
    "folder_path": "会议纪要/WeKnora企业版",
    "extra_tag_names": ["需求评审"]
  }
  ```
- **前置校验**：
  - **强制门禁**：`meeting.Status` 必须为 `confirmed`（或已归档失败重试 / 已归档更新），若为 `draft`/`generating`/`generated`/`failed` **强制返回 `409 Conflict`**（`"meeting must be confirmed before archiving"`）；
  - `archive_status == "archiving"` 返回 `409 Conflict`；
  - 校验目标 `knowledge_base_id` 存在、属于当前租户（或有写权限）且 `kb.Type == "document"`，否则 `404`/`403`/`400`。
- **执行结果**：
  - 成功（`200 OK`）：
    ```json
    {
      "success": true,
      "data": {
        "meeting_id": "uuid",
        "status": "archived",
        "archive_status": "archived",
        "archived_kb_id": "kb-uuid",
        "archived_knowledge_id": "knowledge-uuid",
        "archived_at": "2026-12-03T10:20:00Z",
        "tags_attached": ["type:会议纪要", "project:WeKnora企业版", "customer:内部研发", "department:AI平台部", "需求评审"]
      }
    }
    ```
  - 失败（`500` 或 `502`）：DB 持久化 `archive_status = "failed"`、`archive_error = "..."`，保持 `status = "confirmed"` 不变，前端可直接点击「重试归档」。
