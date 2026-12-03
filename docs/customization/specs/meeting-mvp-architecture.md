# 会议纪要 MVP 技术架构设计（Meeting Assistant MVP Architecture）

> **设计原则**：最大化复用 WeKnora 现有核心能力（`ModelService`、`KnowledgeService`、`KnowledgeTagService`、`TaskEnqueuer`/Asynq、`AuditLogService`、`middleware`）；严禁重写模型客户端、向量检索或鉴权底座；对原有核心文件的修改压缩到最小装配切口。

---

## 一、总体模块架构与分层规划

```mermaid
flowchart TB
    subgraph FE["前端新增模块 (frontend/src/)"]
        FE_Views["views/meeting/<br/>MeetingList.vue · MeetingWorkbench.vue<br/>components/ (TranscriptPanel/MinutesEditor/ActionTable/RiskPanel/ArchiveModal)"]
        FE_API["api/meeting.ts (复用 utils/request.ts)"]
        FE_Store["stores/meeting.ts (可选列表/轮询状态)"]
    end

    subgraph Edge["后端接口层 (复用 + 薄新增)"]
        Router["router/routes_meeting.go<br/>挂载到 router/router.go (/api/v1/meetings)"]
        MW["复用 middleware/<br/>Auth · RequireRole · RequireOwnershipOrRole · KBAccess"]
        Handler["handler/meeting.go<br/>参数校验 / DTO 转换 / 错误映射"]
    end

    subgraph ServiceLayer["后端业务逻辑层 (独立领域服务)"]
        MeetingSvc["application/service/meeting.go<br/>meeting_extract.go · meeting_archive.go"]
        MeetingTask["application/service/meeting_task.go<br/>(实现 interfaces.TaskHandler)"]
    end

    subgraph ReusedServices["直接复用的现有 WeKnora 服务"]
        ModelSvc["interfaces.ModelService<br/>GetChatModel() -> chat.Chat"]
        KBSvc["interfaces.KnowledgeService<br/>CreateKnowledgeFromManual / UpdateManualKnowledge / UpdateKnowledge"]
        TagSvc["interfaces.KnowledgeTagService<br/>FindOrCreateTagByName()"]
        AuditSvc["interfaces.AuditLogService<br/>Log()"]
        TaskQ["interfaces.TaskEnqueuer<br/>Redis+Asynq / Lite同步队列"]
        JSONRepair["agent/tools/json_repair.go<br/>RepairJSONDetail()"]
    end

    subgraph DataLayer["后端仓储与数据层"]
        MeetingRepo["application/repository/meeting.go<br/>GORM 事务与租户隔离查询"]
        PG["PostgreSQL<br/>meetings · meeting_action_items · meeting_risks"]
    end

    FE_Views --> FE_API --> Router --> MW --> Handler --> MeetingSvc
    MeetingSvc --> MeetingRepo --> PG
    MeetingSvc --> TaskQ
    TaskQ -->|"EnrichmentPool 消费 TypeMeetingExtract"| MeetingTask --> MeetingSvc
    MeetingSvc --> ModelSvc & JSONRepair & KBSvc & TagSvc & AuditSvc
```

---

## 二、后端新增文件与既有文件最小改动清单

### 2.1 新增 Go 文件清单（完全独立，低耦合）

| 文件路径 | 所属层级 | 职责说明 |
|---|---|---|
| `internal/types/meeting.go` | 领域实体 | 定义 `Meeting`、`MeetingActionItem`、`MeetingRisk` GORM 结构体、状态枚举常量、结构化抽取 DTO 与 Payload |
| `internal/types/interfaces/meeting.go` | 跨层契约 | 定义 `MeetingRepository` 与 `MeetingService` 接口，保持与 `internal/types/interfaces/*.go` 一致 |
| `internal/application/repository/meeting.go` | 仓储层 | 实现 `MeetingRepository`，封装 `meetings`/`meeting_action_items`/`meeting_risks` CRUD、事务替换子表、多租户过滤与分页查询 |
| `internal/application/service/meeting.go` | 业务层 | 核心会议 CRUD、权限与归属校验、状态机流转（确认/撤回确认）、待办/风险编辑与审计日志 |
| `internal/application/service/meeting_extract.go` | 业务层（AI 抽取） | 构造会议结构化抽取 Prompt、长文本分段策略、调用 `ModelService.GetChatModel`、JSON 校验/修复/单次纠偏重试、相对时间校验与证据行号回填 |
| `internal/application/service/meeting_archive.go` | 业务层（知识沉淀） | 将已确认会议渲染为规范 Markdown、调用 `KnowledgeTagService.FindOrCreateTagByName` 与 `KnowledgeService.CreateKnowledgeFromManual`/`UpdateManualKnowledge`/`UpdateKnowledge` |
| `internal/handler/meeting.go` | 接口层 | 暴露 REST API 处理器，绑定参数、提取租户/用户上下文、调用 `MeetingService` |
| `internal/router/routes_meeting.go` | 路由层 | 注册 `/api/v1/meetings` 路由组并挂接 `rbacGuards` |
| `migrations/versioned/000139_meetings_mvp.up.sql` / `.down.sql` | 数据库迁移 | 建表 `meetings`、`meeting_action_items`、`meeting_risks` 及索引 |
| `migrations/sqlite/000054_meetings_mvp.up.sql` / `.down.sql` | 数据库迁移（可选） | 如需维持 Lite 版构建兼容则同步创建（见「待验证」说明） |

### 2.2 对现有核心文件的最小切口改动（仅限注册与常量，不改原有业务逻辑）

| 现有文件 | 改动范围 | 说明 |
|---|---|---|
| `internal/types/task.go` | 追加 1 个任务类型常量 `TypeMeetingExtract = "meeting:extract"` 与 Payload 结构体，并在 `queueDefinitions` 的 `QueueSummary`（`WorkerPoolEnrichment`）中声明 | 复用现有 Enrichment 弹性池，不阻塞交互问答与核心文档解析 |
| `internal/types/audit_log.go` | 追加 `meeting.*` 命名空间常量（`meeting.created`、`meeting.generated`、`meeting.confirmed`、`meeting.archived`、`meeting.deleted`） | 遵循该文件顶部既有 dot-namespace 规范（`audit_log.go:8`） |
| `internal/router/task.go` | 在 `AsynqTaskParams` 注入 `MeetingService`（或 `TaskHandler`），并在 `RunAsynqServer` 注册 `mux.HandleFunc(types.TypeMeetingExtract, ...)` | 复用死信记录、后台并发限流、Langfuse 追踪三大中间件 |
| `internal/router/router.go` | 在 `RouterParams` 注入 `MeetingHandler`，在 `v1` 分组调用 `RegisterMeetingRoutes(...)` | 复用全部全局中间件与认证守卫 |
| `internal/container/container.go` | `Provide` `NewMeetingRepository`、`NewMeetingService`、`NewMeetingHandler` | 标准 `dig` 容器装配 |

> **说明**：不修改 `internal/models/`、`internal/application/service/knowledge*.go`、`internal/application/service/chat_pipeline/`、`internal/middleware/auth.go` 等核心业务代码。

---

## 三、核心复用与关键机制设计

### 3.1 既有 Service 复用方式

| 复用目标 | 源码位置 | 复用接口 / 方法 | 用途 |
|---|---|---|---|
| 模型服务 | `internal/types/interfaces/model.go:46` | `ModelService.GetChatModel(ctx, modelID)`、`ListModels(ctx)` | 拉起对话模型执行结构化提取；当请求未传 `model_id` 时回退到租户默认 `KnowledgeQA` 模型（复用 `types.PickDefaultModel`，`internal/types/default_settings.go`） |
| JSON 容错 | `internal/agent/tools/json_repair.go:32` | `tools.RepairJSONDetail(raw)` | 修复轻微 JSON 畸形并识别 `truncated=true` 截断情况（建议提取或直接复用，避免复制代码） |
| 知识库服务 | `internal/types/interfaces/knowledgebase.go` | `KnowledgeBaseService.GetKnowledgeBaseByID(ctx, kbID)` | 校验目标知识库存在、归属合法且为 `document` 类型 |
| 知识文档服务 | `internal/types/interfaces/knowledge.go:54,114` | `CreateKnowledgeFromManual`、`UpdateManualKnowledge`、`UpdateKnowledge` | 将规范 Markdown 纪要写入目标知识库并自动触发分块、Embedding 与混合索引 |
| 标签服务 | `internal/types/interfaces/tag.go:23` | `KnowledgeTagService.FindOrCreateTagByName(ctx, kbID, name)` | 自动在目标知识库中查找或创建 `project:xxx`、`customer:xxx`、`department:xxx` 标签 |
| 任务入队 | `internal/types/interfaces/task_enqueuer.go:7` | `TaskEnqueuer.Enqueue(task, opts...)` | 统一兼容标准版（Redis+Asynq）与 Lite 版（同步内联） |
| 审计日志 | `internal/types/interfaces/audit_log.go:55` | `AuditLogService.Log(ctx, entry)` | 记录会议创建、AI 生成、确认、归档、删除操作轨迹 |
| 权限与所有权 | `internal/middleware/rbac.go`、`kb_access.go` | `RequireRole`、`RequireOwnershipOrRole`、`access` 写校验 | 落实空间内 4 级角色 + 创建人归属 + 目标知识库写权限校验 |

### 3.2 异步任务设计、失败处理与重试策略

- **为什么必须异步**：
  - 会议转写文本可能长达 1 万 ~ 10 万字符，LLM 抽取耗时常见在 10s ~ 90s（长文本分段抽取可能达 2 分钟以上），高于前端 Axios 默认 30s 超时（`frontend/src/utils/request.ts:59`），同步调用极易超时断连并引发用户重复点击。
- **队列落点**：
  - 任务类型：`TypeMeetingExtract = "meeting:extract"`；
  - 队列分配：复用 `QueueSummary`（归属 `WorkerPoolEnrichment`，`internal/types/task.go:75`），支持 `SharedServer` 弹性借调，并由 `backgroundTaskMiddleware` 自动纳入后台模型并发治理，不会拖慢用户的在线聊天问答。
- **防重复提交与乐观锁（Generation Token）**：
  - `meetings` 表引入 `generation_version`（自增整型）与 `status`；
  - 点击「AI 生成」时，先在数据库事务中校验当前 `status != generating`（或距离 `generation_started_at` 已超僵死阈值如 10 分钟），原子更新 `status = generating`、`generation_version = generation_version + 1`、`generation_error = ''`，再将携带 `(tenant_id, meeting_id, generation_version, model_id)` 的 Payload 入队（并配合 `asynq.TaskID` 去重键 `meeting-extract:<meeting_id>:v<generation_version>`）；
  - Worker 落库前比对 `generation_version` 是否仍为最新，防止陈旧任务结果覆盖新任务。
- **失败与重试策略**：
  - **可重试错误**（网络超时、LLM 429 限流、5xx 临时故障）：返回普通 error 交由 Asynq 自动重试（`asynq.MaxRetry(3)`，指数退避）；
  - **不可重试错误**（会议已被删除、文本为空、模型配置不存在、Prompt 校验明确不可恢复）：包装为 `asynq.SkipRetry`，直接终止重试并将 `meetings.status = failed`、`generation_error` 写入可读错误原因；
  - **死信兜底**：复用 `internal/router/task.go:246` 的 `asynqdl.MiddlewareWithCallback` 机制，在回调中补充 `TypeMeetingExtract`：若任务耗尽重试进入 `task_dead_letters`，立即将 `meetings.status` 置为 `failed` 并写入最后错误摘要，绝不让会议永远卡死在 `generating` 状态。

### 3.3 数据库事务策略

所有跨表写入必须通过 GORM `db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { ... })` 执行：

1. **AI 抽取结果落库事务**：
   - 在同一事务内：① 锁定并校验 `meetings.generation_version` 未过期；② 软删除或替换该 `meeting_id` 下旧的 `meeting_action_items` 与 `meeting_risks`（`source = 'ai'` 或全量覆盖重新生成）；③ 批量插入新生成的待办与风险；④ 更新 `meetings` 的 `summary`、`discussions`、`conclusions`、`status = 'generated'`、`generated_at`、`model_id`、`raw_ai_output`。
2. **确认与归档状态切换事务**：
   - `ConfirmMeeting` 在事务中校验状态属于 `{generated, confirmed}`，更新 `status = confirmed`、`confirmed_by`、`confirmed_at`。
   - `ArchiveMeeting` 采用**两阶段状态更新**（避免在 DB 事务内长时间持有锁调用外部服务）：
     1. 阶段一（短事务）：校验 `status == confirmed` 且 `archive_status != archiving`，置 `archive_status = archiving`、`archive_error = ''`；
     2. 阶段二（外部编排）：渲染 Markdown → 查找/创建标签 → 调用 `KnowledgeService` 创建或更新文档 → 写入 `CustomMetadata`；
     3. 阶段三（短事务）：成功则置 `archive_status = archived`、`archived_kb_id`、`archived_knowledge_id`、`archived_at`、`status = archived`；失败则回滚 `archive_status = failed`、`archive_error = err.Error()`（**保留 `status = confirmed`**，用户随时可点「重试归档」）。

### 3.4 知识库集成方案（复用 `KnowledgeService`）

1. **严格准入门禁**：
   - 仅当 `meeting.Status == "confirmed"`（或 `meeting.Status == "archived"` 且用户编辑后重新确认）才允许归档；否则拒绝并返回错误。
   - 归档前调用 `KBAccess` / `KnowledgeBaseService` 验证当前用户对目标 `knowledge_base_id` 具备写权限，且目标知识库类型为 `document`（禁止误归档到 `faq` 库）。
2. **规范 Markdown 纪要模板**：
   - 由 `meeting_archive.go` 确定性渲染，包含固定结构标题以便分块器（`internal/infrastructure/chunker/`）按 Markdown 标题生成高质量 `ContextHeader` 面包屑：
     - `# <会议标题>`
     - `## 会议基本信息`（会议日期、项目、客户、部门、参会人、会议系统 ID）
     - `## 会议摘要`
     - `## 核心讨论内容`（逐议题列出 + 原文引用片段）
     - `## 会议结论`（编号列举 + 原文引用片段）
     - `## 待办事项`（Markdown 表格：任务 / 责任人 / 预计完成时间 / 优先级 / 状态 / 原文依据）
     - `## 潜在风险、争议与待确认事项`（分类列表 + 影响/建议 + 原文依据）
3. **分类标签与自定义元数据写入**：
   - 调用 `KnowledgeTagService.FindOrCreateTagByName` 在目标知识库自动生成/复用规范标签（如 `type:会议纪要`、`project:<项目名>`、`customer:<客户名>`、`department:<部门名>`），收集 `tagIDs`；
   - 首次归档调用 `KnowledgeService.CreateKnowledgeFromManual(ctx, kbID, &types.ManualKnowledgePayload{Title, Content, Status: "publish", TagIDs, Channel: "meeting"}, "meeting")`（`internal/application/service/knowledge_create.go:768`）；
   - 若 `archived_knowledge_id` 已存在（重试或更新归档），先检查原知识记录是否仍在目标 KB 中，若在则调用 `KnowledgeService.UpdateManualKnowledge(ctx, knowledgeID, payload)` 实现幂等更新，若已被人工删除则重新创建；
   - 紧接着调用 `KnowledgeService.UpdateKnowledge`（`internal/application/service/knowledge.go:853`）写入 `CustomMetadata` JSON：
     ```json
     {
       "source_type": "meeting_minutes",
       "meeting_id": "<uuid>",
       "meeting_date": "2026-12-03",
       "project": "项目A",
       "customer": "客户B",
       "department": "研发部",
       "confirmed_by": "<user_id>"
     }
     ```
   - **待验证点**：`CreateKnowledgeFromManual` 传 `Status: "publish"` 会立即入队 `TypeManualProcess`，紧随其后调用 `UpdateKnowledge` 写 `CustomMetadata` 时需验证是否存在异步摘要任务读取旧 `CustomMetadata` 的竞态；最稳妥做法是先 `Status: "draft"` 创建 → `UpdateKnowledge` 写完 `CustomMetadata` → 再 `UpdateManualKnowledge(Status: "publish")` 触发索引（将在集成测试中验证）。

---

## 四、非功能需求设计（10 项全覆盖）

| # | 非功能维度 | 具体落地设计 | 源码依据 |
|---|---|---|---|
| 1 | **多租户隔离** | 三张新表全量携带 `tenant_id BIGINT NOT NULL`；Repository 所有查询/更新/删除强制加 `WHERE tenant_id = ?`；`tenant_id` 仅从认证中间件注入的 `types.TenantIDContextKey` 获取，绝不信任前端传入。 | `internal/middleware/auth.go`、`internal/types/knowledge.go:172` |
| 2 | **用户权限** | 复用 `RequireRole` 与 `RequireOwnershipOrRole`：`viewer` 只读，`contributor` 可创建并维护自己创建的会议，`admin`/`owner` 管理空间全部会议；归档额外校验目标 KB 写权限。 | `internal/middleware/rbac.go:68`、`internal/middleware/kb_access.go` |
| 3 | **数据安全** | 原始转写文本与纪要正文存 DB（服务端持久化，不打入普通 INFO 日志以防敏感商业会议内容泄露）；Markdown 归档时经 `secutils.CleanMarkdown` 清洗防 XSS；输入标题经 `secutils.ValidateInput` 校验。 | `internal/application/service/knowledge_create.go:777` |
| 4 | **原始会议文本保存** | `meetings.raw_transcript` 永久独立保存且在 AI 生成/重新生成/编辑纪要时**永不被 AI 输出覆盖**；附带 `transcript_hash`（SHA-256）便于检测重复提交与变更追踪。 | 新建表 `meetings` |
| 5 | **重复提交防护** | ① 创建会议支持可选 `Idempotency-Key` 或短窗口内 `(tenant_id, created_by, title, transcript_hash)` 去重提示；② 触发 AI 生成受 `status != generating` + `generation_version` 乐观锁 + `asynq.TaskID` 保护；③ 归档受 `archive_status != archiving` + `archived_knowledge_id` 幂等更新保护。 | `internal/router/task.go` |
| 6 | **异步任务状态** | `meetings` 表维护 `status`、`generation_version`、`generation_started_at`、`generated_at`、`generation_error`、`task_id`；前端在 `generating` 态轮询 `GET /api/v1/meetings/:id`（间隔 2s，超时提示），同时支持在系统队列看板查看 Asynq 任务。 | `internal/router/task_inspector.go` |
| 7 | **错误恢复** | ① AI 抽取失败保留原始文本与错误详情，支持切换模型一键「重新生成」；② 归档失败保留 `status=confirmed` 与已确认的全部子项，支持一键「重试归档」；③ Worker 异常退出或死信触发回调自动退出僵死 `generating` 状态。 | `internal/router/task.go:246` |
| 8 | **操作日志** | 关键动作（创建、发起生成、编辑保存、确认、撤回确认、归档成功/失败、删除）全部调用 `AuditLogService.Log` 写入 `audit_logs` 表，仅记录 ID、动作、结果与变更摘要，不记录会议全文。 | `internal/types/interfaces/audit_log.go:55` |
| 9 | **数据备份** | 三张表位于主 PostgreSQL 数据库中，天然纳入既有数据库备份体系（`pg_dump` / 卷快照）；使用 `deleted_at` 软删除防止误删不可恢复；原始转写与历史 AI 输出（`raw_ai_output`）同库留存。 | `docker-compose.yml`（`postgres-data` 卷） |
| 10 | **性能与大文本处理** | ① `meetings` 列表查询接口通过 GORM `Omit("raw_transcript", "raw_ai_output")` 避免大文本拖慢列表；② 转写文本上限 100,000 字符；超过单次安全窗口（如 24,000 字符）时按段落切片执行「分段抽取 + 汇总归并」（详见 `meeting-mvp-ai-schema.md`）；③ 所有高频筛选列建立复合索引。 | `meeting-mvp-database.md`、`meeting-mvp-ai-schema.md` |
