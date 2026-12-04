# 会议纪要 MVP 开发任务拆解（Implementation Task Breakdown）

> **拆解原则**：严格按依赖自底向上拆分，每个任务聚焦单一职责，改动文件少、边界清晰、可独立验证，适合在 Cursor 中分批执行与逐批回归。  
> **前置约定**：本阶段仅输出任务计划，**不执行任何代码修改**；正式进入编码前建议先执行 T0（初始化本地 Git 基线）。

---

## 一、任务依赖关系图

```mermaid
flowchart LR
    T0["T0: Git 基线建立<br/>(前置保障)"] --> T1["T1: 数据库迁移脚本<br/>(meetings/actions/risks)"]
    T1 --> T2["T2: 领域实体与接口契约<br/>(types + interfaces)"]
    T2 --> T3["T3: 仓储层实现与隔离测试<br/>(repository/meeting.go)"]
    T2 --> T4["T4: AI 结构化抽取引擎<br/>(meeting_extract.go)"]
    T3 & T4 --> T5["T5: 会议核心服务与异步任务<br/>(meeting.go + task.go)"]
    T5 --> T6["T6: 知识库归档集成<br/>(meeting_archive.go)"]
    T5 & T6 --> T7["T7: REST API 与 DI 装配<br/>(handler + router + container)"]
    T7 --> T8["T8: 前端 API、路由与会议列表页"]
    T8 --> T9["T9: 前端会议纪要工作台<br/>(双栏审阅/证据高亮/编辑确认/归档)"]
    T7 & T9 --> T10["T10: 端到端实测与真实模型调优"]
```

---

## 二、逐项任务详细规格

### T0：建立本地 Git 基线（强烈建议的前置运维任务）
- **任务名称**：初始化本地 Git 仓库并创建安全基线提交（或由用户确认跳过）
- **具体修改文件**：无业务代码改动（核对 `.gitignore` 确保排除 `.env`、`.env.lite`、`.local-data/`、`.local-deps/`、`WeKnora*.exe`）
- **前置依赖**：无
- **输入 / 输出**：输入为当前工作区；输出为干净的基线 commit 与开发分支 `feat/meeting-mvp`
- **完成标准**：`git status` 干净，敏感文件未被追踪
- **测试方法**：`git status` 与 `git log -1` 检查
- **是否影响原有功能**：否

---

### T1：数据库迁移脚本（PostgreSQL + 可选 SQLite）
- **任务名称**：编写 `meetings`、`meeting_action_items`、`meeting_risks` 三表迁移脚本
- **具体修改文件**：
  - 新增 `migrations/versioned/000139_meetings_mvp.up.sql`
  - 新增 `migrations/versioned/000139_meetings_mvp.down.sql`
  - 新增 `migrations/sqlite/000054_meetings_mvp.up.sql` / `.down.sql`（已确认必须维护，遵循上游「版本化表必须有 SQLite 对应表」约定）
  - 修改 `internal/database/migration_sqlite_versioned_schema_test.go`（登记 3 张表、`expectedSQLiteMigrationVersion` 53→54、新增回滚测试）
  - 修改 `internal/database/migration_versions_test.go`、`migration_source_test.go`（`filepath.ToSlash`，修复 Windows 下 `file://` URL 解析失败，Linux 行为不变）
- **前置依赖**：T0
- **输入 / 输出**：输入为 `meeting-mvp-database.md` DDL 规格；输出为可幂等执行的版本化迁移 SQL
- **完成标准**：重启后端自动迁移后 `schema_migrations.version = 139, dirty = false`，三张表及全部索引创建成功；执行 down 再 up 可干净回滚重建
- **测试方法**：启动验证迁移日志 + `psql` 检查 `\d meetings` / `\d meeting_action_items` / `\d meeting_risks`
- **是否影响原有功能**：否（仅追加新表，不修改任何既有表）

---

### T2：领域实体、接口契约与审计/任务常量定义
- **任务名称**：定义会议域 GORM 结构体、状态枚举、仓储/服务接口及异步任务/审计常量
- **具体修改文件**：
  - 新增 `internal/types/meeting.go`
  - 新增 `internal/types/interfaces/meeting.go`
  - 修改 `internal/types/task.go`（追加 `TypeMeetingExtract`、`MeetingExtractPayload` 与队列注册）
  - 修改 `internal/types/audit_log.go`（追加 `AuditActionMeeting*` 常量）
  - 修改 `internal/types/audit_log_test.go`、`task_queue_test.go`（登记新常量与队列映射）
  - 新增 `internal/types/meeting_test.go`、`internal/database/meeting_model_test.go`（枚举/状态机/DateOnly/JSON 列/DTO 校验；模型↔真实表结构逐列比对与读写往返，SQLite 常驻、PostgreSQL 由 `WEKNORA_MIGRATION_TEST_POSTGRES_DSN` 开关）
- **设计决定（实现中确认）**：
  - 会议无「是否被人工编辑」字段，由 `MeetingRepository.HasManualEdits` 依据子表 `item_source` / `is_edited` 动态判断，不改表结构。
  - 无 `archive_started_at`，归档卡死判定复用 `updated_at` + `MeetingArchiveStaleAfter`（10 分钟），与生成卡死判定对称。
  - `due_date` 使用自定义 `DateOnly`（JSON 为 `YYYY-MM-DD`，库内保持 DATE）。
  - 验证命令使用 `go build ./internal/... ./cmd/server`，不要用 `go build ./...`（会编译 `cmd/desktop` 并下载 Wails 依赖）。
- **前置依赖**：T1
- **输入 / 输出**：输入为数据库与 API 规格；输出为可编译的 Go 类型与接口契约
- **完成标准**：`go build ./internal/types/...` 编译通过；`types.QueueForTaskType(types.TypeMeetingExtract)` 返回 `QueueSummary`
- **测试方法**：`go test ./internal/types/...`（补充队列映射单测）
- **是否影响原有功能**：极低（仅追加常量与队列注册项，不改既有队列定义）

---

### T3：会议仓储层实现与多租户事务测试
- **任务名称**：实现 `MeetingRepository`（CRUD、分页统计、子表事务替换、多租户隔离）
- **具体修改文件**：
  - 新增 `internal/application/repository/meeting.go`
  - 新增 `internal/application/repository/meeting_test.go`
- **设计决定（实现中确认）**：
  - 所有状态流转都是**单条带来源状态条件的 UPDATE**（或以写语句开头的事务），不先读后写；PostgreSQL 下该写语句即会议行锁，SQLite(WAL) 下即写锁，避免读后升级写的 `SQLITE_BUSY_SNAPSHOT`。
  - 子表增删改要求会议处于可编辑状态（`CanEditContent`），检查与写入在同一事务内并串行于会议行，因此编辑不可能插进 `confirm` / `generate` 之间。
  - `UnconfirmMeeting` 会把 `archive_status` 复位为 `not_archived`（保留 `archived_kb_id` / `archived_knowledge_id`），并在归档进行中（未超时）返回 `ErrMeetingArchiving`，保证 `CompleteArchive` 不会落到已取消确认的会议上。
  - 列表计数：`unassigned_action_count` = `assignee_status <> 'assigned'`（含 `ambiguous`）；`risk_count` = `meeting_risks` 全部类型。排序 `meeting_date, created_at, id` 全部倒序。
  - 关键词按字面匹配（转义 `%` `_` `\`），大小写不敏感，同时匹配标题与摘要。
  - `SetGenerationTaskID` 须在入队**之前**调用（task id 是确定的），否则 worker 抢先完成会返回 `ErrMeetingStaleGeneration`（T5 遵守）。
  - 所有参与比较的时间一律写入并比较 UTC。
  - 测试在真实迁移后的库上运行：SQLite 常驻，PostgreSQL 由 `WEKNORA_MIGRATION_TEST_POSTGRES_DSN` 开关（一次性库）。
  - 已知与本任务无关的既有失败：`TestSandboxAllocationOnTheMigratedSQLiteSchema` 在 Windows 上因测试未关闭 SQLite 句柄导致临时目录清理失败（未改动上游测试）。
- **前置依赖**：T2
- **输入 / 输出**：输入为 `interfaces.MeetingRepository`；输出为 GORM 持久化实现与单测
- **完成标准**：支持分页筛选（不返回大字段）、详情加载有序子项、原子替换 AI 生成子项、状态与 `generation_version` 条件更新、严格按 `tenant_id` 隔离
- **测试方法**：`go test ./internal/application/repository -run TestMeeting -v`（覆盖跨租户不可见、软删除、事务回滚）
- **是否影响原有功能**：否（纯新增文件）

---

### T4：AI 结构化抽取与校验引擎（复用 `ModelService`）
- **任务名称**：实现会议转写行号预处理、Prompt 拼装、Map-Reduce 超长分段、JSON Schema 校验、截断检测与纠偏重试
- **具体修改文件**：
  - 新增 `internal/application/service/meeting_extract.go`（调用、解析、重试、Map-Reduce、Prompt、Schema）
  - 新增 `internal/application/service/meeting_extract_normalize.go`（确定性后置校验与落库映射 `ToGenerationResult`）
  - 新增 `internal/application/service/meeting_extract_test.go`
- **设计决定（实现中确认）**：
  - 规格里的 `tools.StripThink` 实际函数名为 `tools.StripThinkBlocks`；截断判定为 `RepairJSONDetail` 的 `truncated` 或 `finish_reason == "length"`，满足其一且无法直接解析即视为截断，绝不修补后入库。
  - 调用参数与项目内既有结构化调用一致：`Thinking=false`、`Temperature=0.1`、首次 `MaxCompletionTokens=4096`、纠偏重试 `8192`（常见托管模型的输出上限，更大会被直接拒绝）。纠偏重试仅 1 次，不回灌残缺输出，只附上具体原因。
  - 错误分两类：模型调用失败（网络/限流）为普通错误，可由队列重试；`ErrMeetingExtractTruncated` / `ErrMeetingExtractInvalidOutput`（及空文本/超长）是永久错误，T5 应以 `asynq.SkipRetry` 处理。`IsMeetingExtractPermanent` 统一判断。
  - 责任人再加一道防幻觉：标为 `assigned` 的姓名若既不在转写、也不在参会人名单中，降级为 `ambiguous`（保留原文，不丢信息）并写入 warnings；泛指词降级为 `ambiguous` 并自动补一条「待明确责任人」待确认问题。
  - 证据行号：合法则保留；越界/倒置则按 `evidence_quote` 子串反查修复，查不到置 0；行号 0 且有引用时也尝试反查；引用里被模型抄进来的 `[L数字]` 标记会被剥掉。
  - 行号定义：`\r\n`、`\r` 统一为 `\n` 后按 `\n` 切分，行号 = 下标 + 1，空行不进 Prompt 但占号。前端行号视图必须使用同一规则。
  - Map-Reduce 的 Reduce 步骤失败（非法输出、超大、丢失过半待办、调用失败）时降级为「确定性合并」而不是整单失败，并设置 `Meta.Degraded` 与 warning；各段结果在此之前已逐段校验，不会混入未校验数据。任一 Map 段失败则整单失败。
  - `raw_ai_output` 存 `{"extraction": 规范化后的纪要, "meta": 调用统计与 warnings}`；T5 判断人工修改时与 `extraction` 比对摘要/讨论/结论。
  - 超长单行（无换行的粘贴文本）会按 6000 字切片，切片共用同一行号，保证可分段。
  - 既有 `service` 包测试在 Windows 上有 86 个与本任务无关的失败（TempDir 句柄、沙箱、git 等）；移走本任务文件后基线失败集合完全相同。
- **前置依赖**：T2
- **输入 / 输出**：输入为 `Meeting`（含 `meeting_date`、`participants`、`raw_transcript`）+ `interfaces.ModelService`；输出为校验归一化后的结构化结果或明确错误
- **完成标准**：完全覆盖 TC-01 ~ TC-08 的纯逻辑单测（相对时间换算、未分配/未指定零编造、冲突标记、截断 `RepairJSONDetail` 拒绝静默落库、单次纠偏重试、超长分段合并）
- **测试方法**：`go test ./internal/application/service -run TestMeetingExtract -v`（使用 Mock `chat.Chat`）
- **是否影响原有功能**：否（纯新增文件，仅只读调用 `ModelService` 与 `tools.RepairJSONDetail`）

---

### T5：会议核心业务服务、状态机与 Asynq 异步任务接入
- **任务名称**：实现 `MeetingService` 核心编排、状态机、防重复提交、审计日志及 Asynq 消费者注册
- **具体修改文件**：
  - 新增 `internal/application/service/meeting.go`
  - 新增 `internal/application/service/meeting_test.go`
  - 修改 `internal/router/task.go`（在 `AsynqTaskParams` 注入并注册 `TypeMeetingExtract` 与死信回调）
  - 新增 `internal/router/meeting_task.go`、`meeting_task_test.go`（asynq 处理器适配、死信回调、回调组合；`sync_task.go` 同步登记，供 Lite 使用）
  - 修改 `internal/application/repository/meeting.go`、`meeting_test.go`、`internal/types/interfaces/meeting.go`（新增 `UpdateActionItemProgress`）
- **设计决定（实现中确认）**：
  - **永久错误的落库在 service 内完成，SkipRetry 在 router 内包装**。原因：asynq 的死信中间件只在「最后一次重试」触发回调，`SkipRetry` 第一次就归档，回调不会触发，所以永久失败必须由 `RunExtraction` 在返回前自己调用 `FailGeneration`；临时错误（限流/网络）不落库，交给队列重试，重试耗尽后由死信回调 `MarkExtractionFailed` 置 `failed`。
  - **队列参数**：队列取 `QueueForTaskType`（enrichment 池的 summary 队列）；`MaxRetry=2`（每次尝试可能包含多次模型调用，默认 25 次会烧钱）；单次尝试超时 = `MeetingGenerationStaleAfter - 30s`，保证一次运行不可能比「允许他人接管」的时间更长。
  - **入队顺序**：`BeginGeneration` → `SetGenerationTaskID` → 入队。入队失败立即 `FailGeneration`，会议不会卡在 generating 等超时。
  - **重复投递幂等**：worker 先核对 `status=generating` 且 `generation_version` 一致，不一致（已完成、被接管、被删除）直接丢弃并返回 nil，不再调用模型；写入时仍由仓储的版本栅栏兜底。
  - **人工编辑检测**：子表看 `is_edited`/`source=manual`；摘要、讨论、结论没有标记位，与 `raw_ai_output.extraction` 逐项比较；从未生成过的会议只要写了纪要文字也算人工内容。不带 `force_overwrite` 重新生成一律 `409 ErrMeetingHasManualEdits`。
  - **用户可见的失败原因不含模型原文**（可能夹带转写片段），只给固定中文说明；完整错误进日志。审计 details 只含 id、计数、状态，不含任何转写/纪要文字（测试断言）。
  - **`raw_ai_output` 不出服务层**：详情接口不返回，仅用于编辑检测。
  - **确认警告**：未分配 = `assignee_status != assigned` 的待办数；待确认 = `kind=open_question 且 status=open` 的数量；确认前「摘要/讨论/结论/待办/风险全空」返回 400。
  - **待办联动（API 3.6）**：填姓名自动 `assigned`、清空自动 `unassigned`；`assigned` 必须有姓名，`unassigned` 与姓名互斥（同时显式传入则 400）；`specified` 必须有日期，`unspecified/ambiguous` 不带日期；`due_date` 传 `""` 清空（JSON `null` 与缺省无法区分，故不支持）。
  - **已确认/已归档时只允许改待办执行进度（API 3.6 的明文要求）**：T3 的仓储把所有子表写入都锁在「可编辑」状态，无法满足，因此新增 `UpdateActionItemProgress`——仅 generating 拒绝，不动会议 `updated_at`，并置 `is_edited=true`（避免之后重新生成悄悄丢掉进度）。已在 SQLite 与 PostgreSQL 上验证。
  - **已知限制：同一会议并发 PUT 为后写覆盖**。仓储一次写全部内容列，MVP 表没有行版本号；前端同一时刻只编辑一场会议，暂不处理。
  - **Router 依赖用 `optional:"true"` 注入 `MeetingService`**：T7 之前容器没有提供它，worker 仍能正常启动；提供之后自动注册处理器。
  - **T6 衔接（已完成）**：`ArchiveMeeting` 已在 T6 加入，`msArchiveless` 断言已删除，`NewMeetingService` 现返回 `interfaces.MeetingService`（测试用 `newMeetingService` 取具体类型）。
  - **T7 衔接（已完成）**：「仅本人创建 / 管理员」鉴权在路由层完成（`RequireOwnershipOrRole` + `MeetingHandler.MeetingCreatorLookup`，后者调 `GetMeeting` 取 `created_by`）；service 只做租户隔离。
- **验证**：`go test ./internal/application/service -run TestMeetingService`（SQLite 真实迁移 + 真实仓储，仅模型/队列/审计为假）、`go test ./internal/router -run "TestMeetingExtractHandler|TestMeetingDeadLetterFailer|TestCombineDeadLetterCallbacks"`、`go test ./internal/application/repository -run TestMeetingRepository`（设置 `WEKNORA_MIGRATION_TEST_POSTGRES_DSN` 时同时跑 PostgreSQL）。
- **前置依赖**：T3、T4
- **输入 / 输出**：输入为仓储与抽取引擎；输出为完整会议业务服务（不含知识库归档细节）及异步消费闭环
- **完成标准**：通过状态机单测（`draft → generating → generated → confirmed`、`unconfirm`、重复提交 `409`、死信自动置 `failed`）、审计日志写入验证
- **测试方法**：`go test ./internal/application/service -run TestMeetingService -v`
- **是否影响原有功能**：极低（仅在 `router/task.go` 增加 1 个 Handler 注册与死信列表条目）

---

### T6：知识库归档集成（复用 `KnowledgeService` 与 `KnowledgeTagService`）
- **任务名称**：实现已确认会议的规范 Markdown 渲染、标签自动挂载、自定义元数据写入与失败幂等恢复
- **具体修改文件**：
  - 新增 `internal/application/service/meeting_archive.go`（`ArchiveMeeting` 编排）、`meeting_archive_markdown.go`（`RenderMeetingMarkdown`）
  - 新增 `internal/application/service/meeting_archive_test.go`
  - 修改 `internal/application/service/meeting.go`（构造函数增加 KB/Knowledge/Tag 三个依赖并返回接口）、`meeting_test.go`
  - 修改 `internal/application/repository/meeting.go` + `internal/types/interfaces/meeting.go`（新增 `SetArchiveTarget`）与 `meeting_test.go`（双方言测试）
  - 修改 `internal/types/meeting.go`（新增 `MeetingKnowledgeChannel`、`MeetingKnowledgeSourceType`、`MeetingTag*` 常量）
- **前置依赖**：T5
- **输入 / 输出**：输入为已确认 `Meeting` + `targetKBID` + `KnowledgeService` + `KnowledgeTagService`；输出为 `archived_knowledge_id` 及双向元数据关联
- **完成标准**：满足 TC-10（未确认返回 `409`）、TC-12（归档失败保留 `confirmed` 且重试幂等更新不产生重复文档）、正确生成 `project:`/`customer:`/`department:` 标签与 `CustomMetadata`
- **设计决定（实现中确认）**：
  - **调用顺序已验证（解决架构文档的「待验证点」）**：新建文档先以 `draft` 创建 → `UpdateKnowledge` 写 `CustomMetadata` → （如有）`MoveKnowledgeToFolder` → `UpdateManualKnowledge(publish)` 触发索引。读源码确认：`CreateKnowledgeFromManual(publish)` 会立即入队 `TypeManualProcess`，而 `UpdateKnowledge` 是整行回写，异步任务运行后再写会有覆盖风险；`UpdateManualKnowledge` 的 payload 不带标签，所以更新路径用 `SetKnowledgeTags`。
  - **幂等靠「文档一创建就记 ID」**：新增 `SetArchiveTarget`（仅在 `confirmed + archiving` 时写 `archived_kb_id/archived_knowledge_id`，同时刷新 `updated_at` 作心跳）。任何阶段失败、进程中途崩溃、或编辑后重新归档，都会更新同一篇文档；只有原文档已被删除/不在目标 KB/不是手工文档时才新建。记录 ID 本身失败时，会尽力删除刚建的草稿，避免留下无法定位的孤儿。
  - **门禁先于一切**：先读会议并判断状态（未确认 `409`，不探测 KB、不建标签、不建文档），再校验 KB，最后才 `BeginArchive` 抢占。KB 不存在/他租户 → `404`（两者同一话术，不泄露存在性）；类型非 `document` → `400`；无写权限 → `403`。这些是调用方错误，**不会**把会议标成归档失败。
  - **KB 写权限由 HTTP 层解析、service 强制校验**：项目约定写权限是 `access.KBAccess` 解析后放进 ctx 的 grant。service 不自己铸造 grant，只用 `access.RequireKBWrite` 校验，缺失即 `403`（fail closed）。**T7 的 handler 必须**对请求体里的 `knowledge_base_id` 做 `resolveHandlerKBAccessFor(..., OrgRoleEditor)`，并把 grant 放进 ctx（`grant.WithGrant`）后调 service（T7 已按此实现）。`GetKnowledgeBaseByID` 仓储查询不按租户过滤，所以 service 另行校验 `kb.TenantID == 当前租户`；**本期不支持归档到他租户共享进来的 KB**（会议、标签、文档会跨两个空间）。
  - **失败处理**：任一阶段失败 → `FailArchive` 记录「归档到知识库失败（阶段）：原因」，`status` 保持 `confirmed`；失败写入用脱离取消的 ctx（请求被取消时也要离开 `archiving`）。审计 `meeting.archived`/`meeting.archive_failed` 只记 ID、数量、阶段，不含纪要正文。
  - **重复归档语义**：`archived` 状态不能直接再归档（`409`），需「撤销确认 → 修改 → 再确认」后归档，更新同一篇文档（比 API 文档里「已归档更新」更严，与状态机一致）。换到另一个 KB 归档会在新 KB 新建文档，旧文档保留（是否删除由人决定），审计里记 `previous_knowledge_id`。
  - **标签**：固定顺序 `type:会议纪要`、`project:`、`customer:`、`department:`、用户额外标签，去重去空。再次归档时，受管标签（上述前四类）按会议当前值替换，人工在文档上加的标签与额外标签保留。`FindOrCreateTagByName` 并发创建冲突（`409`）重试一次。
  - **文档标题** = `会议标题（YYYY-MM-DD）`，便于周期性会议在列表与引用卡片里区分；`channel = meeting`；`custom_metadata` 含 `source_type=meeting_minutes`、`meeting_id`、`meeting_date`，以及非空的 `project/customer/department/confirmed_by`（满足 `UpdateKnowledge` 的 20 字段 / 64 字节键 / 1000 字节值限制）。
  - **Markdown 渲染确定性且结构固定**（`RenderMeetingMarkdown`）：七个固定章节，空章节写「暂无」，未分配责任人明确写「待分配」；列表/表格里的自由文本压成单行并转义 `|`，标题去掉 `#`，避免人工文字破坏结构。`CreateKnowledgeFromManual` 内部还会再做 `CleanMarkdown`/`ValidateInput`。
  - **文件夹**：`folder_path` 在发布前通过 `MoveKnowledgeToFolder` 设置（它自带规范化）；为空则不移动，再次归档时也不会把人工挪过的文档搬回去。
  - **未覆盖（留给 T10 真实联调）**：本任务用假的 Knowledge/Tag/KB 服务验证调用顺序与状态机；真实 `knowledgeService` 的分块、向量化与对话命中（TC-13）在 T10 用真实服务验证。
- **测试方法**：`go test ./internal/application/service -run "TestMeetingArchive|TestRenderMeetingMarkdown" -v`；`go test ./internal/application/repository -run TestMeetingRepository`（设置 `WEKNORA_MIGRATION_TEST_POSTGRES_DSN` 时同时跑 PostgreSQL）
- **是否影响原有功能**：否（零改动 `knowledge*.go`，纯通过公开接口调用；会议仓储仅新增一个方法）

---

### T7：REST Handler、路由鉴权与 DI 容器装配
- **任务名称**：实现 `MeetingHandler`、注册 `/api/v1/meetings` 路由与 RBAC 守卫、完成 `dig` 容器装配并重编后端
- **具体修改文件**：
  - 新增 `internal/handler/meeting.go`
  - 新增 `internal/handler/meeting_test.go`
  - 新增 `internal/router/routes_meeting.go`
  - 修改 `internal/router/router.go`（注入 `MeetingHandler` 并调用 `RegisterMeetingRoutes`）
  - 修改 `internal/container/container.go`（`Provide` Repository / Service / Handler）
- **前置依赖**：T5、T6
- **输入 / 输出**：输入为 `MeetingService`；输出为全部 15 个可访问的 REST API
- **完成标准**：`go build`（带 `Edition=standard`）编译通过；Handler 测试与 `curl` 冒烟覆盖全部接口、RBAC 角色与多租户 `404` 隔离（TC-11、TC-14）
- **实际修改文件补充**：新增 `internal/router/routes_meeting_test.go`（RBAC 矩阵 / 跨租户 404 / API Key 默认拒绝）；修改 `internal/router/rbac.go`（新增 `OwnedMeetingOrAdmin(lookup)` 守卫）。
- **设计决定（实现中确认）**：
  - **Handler 很薄**：只做绑定、状态码与错误映射；校验、状态机、租户隔离都在 service。错误映射：`*AppError` 原样透传；`ErrMeeting*NotFound` → `404`；`InvalidInput/TranscriptEmpty/TranscriptTooLong` → `400`；`InvalidState/Generating/Archiving/NotConfirmed/HasManualEdits/StaleGeneration` → `409`；其余一律 `500` 且只回「meeting request failed」（细节只进日志，不泄露 DB/主机信息）。
  - **成功码**：创建会议/待办/风险 `201`；`generate` `202`；其余 `200`；删除返回 `{"success":true}`。列表信封 `data` 恒为数组（空页是 `[]` 而不是 `null`），`total/page/page_size` 在顶层。`generate`/`confirm` 的请求体可省略。
  - **鉴权分两层**：`POST /meetings` 要 Contributor；列表/详情 Viewer；`/:id` 下所有写操作用 `OwnedMeetingOrAdmin`（创建人且仍是 Contributor+，或 Admin+）。Viewer 即使是创建人也不能写。会议不存在时 lookup 放行到 handler 返回 `404`，不会出现「403 暴露存在性」。
  - **API Key 默认拒绝**：会议路由没有声明 API Key 策略，按网关的默认拒绝，连 full-access 的 Key 也访问不了（会议属于有登录身份的创建人）。已有测试固定这一行为。
  - **归档的 KB 校验在 handler**：先用 `GetKnowledgeBaseByID` 判断「不存在或不是本租户」→ 统一 `404`（话术相同、响应体一致，不泄露他租户 KB 的存在性；通用的 `resolveHandlerKBAccessFor` 对他租户 KB 会回 `403`，所以前置拦截），再 `resolveHandlerKBAccessFor(..., OrgRoleEditor)` 解析写 grant。注意顺序：**KB 校验先于会议状态门禁**，对「未确认会议 + 不存在的 KB」返回 `404` 而不是 `409`；对「未确认会议 + 合法 KB」仍返回 `409`（TC-10）。
  - **`MeetingCreatorLookup` 复用 `GetMeeting`**：每个写请求多一次读（含原文）。仅在开启 RBAC 且角色低于 Admin 时才执行；MVP 数据量下可接受，若成为热点再单独加只读 `created_by` 的轻量查询。
- **冒烟实测（本机真实服务，Edition=standard，真实 Hy4-preview 模型）**：注册两个租户；创建 → 列表筛选 → 更新 → 待办/风险 → `generate`（`202`，异步约 10 秒内变 `generated`，重复触发 `409`，覆盖人工编辑需 `force_overwrite`）→ `confirm` → 归档（`200`，生成文档、5 个标签、`channel=meeting`）→ 再次归档 `409` → `unconfirm`→`confirm`→再归档复用同一篇文档 → 删除会议后归档文档保留；租户 B 对 A 的会议读/改/删/生成/归档全部 `404`；B 的 KB 作为目标 `404`。冒烟用的租户、会议、知识库已全部清理。
  - **已知现象（非 T7 缺陷，留给 T10）**：冒烟里临时建的 KB 没有配置向量模型，归档出的文档解析状态为 `failed`（`model ID cannot be empty`）。真实 KB 带向量模型时才会正常索引；T10 用真实 KB 验证检索命中（TC-13）。是否要在归档时前置校验「KB 已配置向量模型」留待 T10 评估。
  - **已知无关失败**：`internal/handler`、`handler/session`、`middleware` 全量跑有若干 Windows 环境相关用例失败（临时目录清理、SQLite 文件占用、路径语义），与会议代码无关；会议相关与 `container`/`router` 包全部通过。
- **测试方法**：`go test ./internal/handler -run TestMeetingHandler -v`、`go test ./internal/router -run TestMeetingRoutes -v`、`go test ./internal/container -run TestRouterWiring`（DI 干跑）+ 本机 HTTP 接口冒烟测试
- **是否影响原有功能**：极低（仅追加路由组与 DI Provide，现有全部路由不动）

---

### T8：前端 API 封装、路由导航与会议列表页
- **任务名称**：实现前端 `meeting.ts` API 模块、类型定义、侧边栏入口、多语言文案与会议列表/新建页
- **具体修改文件**：
  - 新增 `frontend/src/api/meeting.ts`
  - 新增 `frontend/src/views/meeting/MeetingList.vue`
  - 新增 `frontend/src/views/meeting/CreateMeetingDialog.vue`
  - 修改 `frontend/src/router/index.ts`（在 `/platform` 下新增 `meetingList` 与 `meetingDetail`）
  - 修改 `frontend/src/components/menu.vue`（新增「会议纪要」导航项）
  - 修改 `frontend/src/i18n/locales/`（补充中英文菜单与页面文案）
- **前置依赖**：T7
- **输入 / 输出**：输入为 `meeting-mvp-api.md`；输出为可浏览、筛选、新建、删除会议的前端页面
- **完成标准**：`npm run type-check` 通过；可在左侧菜单进入「会议纪要」并完成新建与多维筛选
- **实际修改文件补充**：新增 `frontend/src/api/meetingShared.ts`（不依赖 HTTP 客户端的常量与 `buildMeetingListParams`，`meeting.ts` 再导出）、`frontend/src/views/meeting/meetingListState.ts` 与其单测 `meetingListState.test.ts`、占位页 `frontend/src/views/meeting/MeetingWorkbench.vue`（T9 替换主体，路由与加载/404/错误态已就位）、菜单图标 `assets/img/meeting.svg` / `meeting-green.svg`；修改 `stores/menu.ts`、`i18n/locales/domains.ts`、6 种语言的 `meeting.ts`（新）与 `common.ts`（`menu.meetings`）及各语言入口文件。**未改 `package.json` 与锁文件。**
- **设计决定（实现中确认）**：
  - **纯逻辑拆出便于单测**：`node:test`（`tsx --test`）不解析 `@/` 别名，且不能加载依赖 axios/浏览器环境的 `utils/request`。所以会被单测的运行时代码放在 `meetingShared.ts` / `meetingListState.ts`，后者对值导入用相对路径、对类型导入仍用 `@/`（类型导入会被擦除）。T9 新增的可测逻辑沿用这一约定。
  - **列表请求防乱序**：用递增序号，只有最新请求能写入页面，避免关键词输入或快速翻页时旧响应覆盖新响应；关键词 300ms 防抖，其余筛选立即生效并回到第 1 页；删除最后一页的最后一行后自动回退到有效页。
  - **自动刷新**：列表里存在 `generating` / `archiving` 的行时每 4 秒静默刷新一次（失败不清空列表、不弹错）；没有进行中的行时停止。
  - **删除按钮**只对创建人或 Admin 显示（仅界面可见性，授权以服务端为准）；新建按钮要求 Contributor。
  - **新建对话框**：标题必填，长度上限与服务端一致（按 Unicode 码点计数，转写文本 100000）；可导入 `.txt/.md`（已有内容时追加而不是覆盖；超限给提示不写入）；成功后直接进入该会议详情页。
  - **TDesign `t-input` 的 `id` 落在外层容器**而不是 `<input>` 上，`<label for>` 关联不到，所以表单控件用 `aria-label` 命名。
- **浏览器冒烟（本机 Vite + 真实后端，临时用户）**：侧边栏出现并高亮「会议纪要」；列表 12 条分页（10/页）；关键词过滤（4 条命中）；无匹配时显示「没有符合筛选条件的会议 / 重置筛选」；空标题提交显示「请输入会议标题」；创建后跳转详情占位页；访问不存在的会议 ID 显示「该会议不存在或已被删除」；第 2 页只剩 1 行时删除该行后自动回到第 1 页（总数 11→10）；后台触发生成后列表在无人操作下从「生成中」自动变为「待审阅」。冒烟用户/会议已清理。
  - **自动化验证**：`meetingListState` 10 个单测、`npm run check-i18n`（6 种语言键一致）、`npm run type-check`、`npm run build` 均通过；与菜单/路由相关的 50 个既有测试通过。
- **测试方法**：`cd frontend && npm run type-check && npx tsx --test` + 浏览器冒烟验证
- **是否影响原有功能**：极低（仅在侧边栏与路由追加入口）

---

### T9：前端会议纪要工作台（审阅、证据高亮、编辑、确认与归档）
- **任务名称**：实现左右双栏会议工作台，打通异步轮询、原文行号高亮、纪要/待办/风险编辑、确认门禁与知识库归档弹窗
- **具体修改文件**：
  - 新增 `frontend/src/views/meeting/MeetingWorkbench.vue`
  - 新增 `frontend/src/views/meeting/components/TranscriptViewer.vue`（支持行号与证据高亮滚动）
  - 新增 `frontend/src/views/meeting/components/MinutesSection.vue`
  - 新增 `frontend/src/views/meeting/components/ActionItemTable.vue`
  - 新增 `frontend/src/views/meeting/components/RiskDisputeList.vue`
  - 新增 `frontend/src/views/meeting/components/ArchiveKnowledgeModal.vue`
- **前置依赖**：T8
- **输入 / 输出**：输入为会议详情 API 与现有知识库列表 API（`frontend/src/api/knowledge-base/`）；输出为完整交互工作台
- **完成标准**：覆盖全部交互状态（`draft`/`generating` 轮询/`failed` 重试/`generated` 编辑/未分配提示/`confirmed` 解锁归档/`archived` 跳转知识库/归档失败重试），`npm run type-check` 与 `npm run build` 通过
- **测试方法**：前端组件/状态单测 + 浏览器全流程走查
- **是否影响原有功能**：否（纯新增页面与子组件）
- **实际修改文件补充**：除上列文件外，新增 `views/meeting/meetingWorkbenchState.ts`（纯逻辑：行拆分与证据解析、状态门禁镜像、表单校验与入参转换、归档目标库过滤）及单测 `meetingWorkbenchState.test.ts`（14 个）；子组件另有 `EvidenceButton.vue`、`ActionItemDialog.vue`、`RiskDialog.vue`、`MeetingInfoCard.vue`；重写 `MeetingWorkbench.vue`；6 种语言 `meeting.ts` 的 `workbench` 块整体替换（旧占位键 `pendingNotice`、`transcriptLength` 已删除）。**未改 `package.json` 与锁文件。**
- **设计决定（实现中确认）**：
  - **组件只负责展示**：待办/风险/纪要的保存、删除、进度修改都通过返回 `Promise<boolean>` 的 props 交给页面，成功才关闭弹窗；每次写入后整单重新拉取，不在前端拼装服务端状态。
  - **门禁镜像服务端**：编辑 `draft/generated/failed`；生成同上；确认 `generated`；撤回 `confirmed/archived`；归档 `confirmed` 且 `archive_status≠archiving`；锁定后仍允许改待办进度。界面只做可见性控制，授权以服务端为准。写权限 = Contributor 且（创建人或 Admin）。
  - **覆盖保护**：已有内容时点「重新生成」先弹确认并带 `force_overwrite`；若服务端仍返回 409（有手动编辑），再次询问后重试，避免静默丢失人工修改。
  - **证据行号**：按服务端同一规则（`\r\n`/`\r` 统一为 `\n`，空行保留行号）拆行；证据行号超出当前转写范围（转写被改过）时不再给跳转按钮，仅显示带原文摘录的提示。修改转写文本时明确提示不会自动更新已生成内容。
  - **确认弹窗**列出「无明确负责人的待办」「未处理的待确认事项」数量作为警告，但不阻止确认（与服务端 warnings 一致）。
  - **归档弹窗**：只列当前租户、`document` 类型、非临时的知识库；未配置向量模型的知识库置灰不可选（否则归档后无法被检索）；曾归档过则预选原库并提示「会更新原文档」；只有一个可用库时自动预选。**偏差**：未做 Markdown 预览，因为后端没有预览接口，改为显示将归档的结论/待办/风险条数与自动标签说明。
  - **轮询**：`generating` / `archiving` 期间每 3 秒静默刷新，离开页面停止；请求序号防乱序。
  - 撤回确认后服务端把 `archive_status` 复位为 `not_archived` 但保留已归档的 KB/文档 ID，所以界面顶部不再显示「已归档」，而再次归档时仍会更新同一篇文档。
- **浏览器冒烟（本机 Vite + 真实后端 + 真实模型 + 临时用户，已清理）**：Hy4-preview 实际生成纪要/2 项待办/2 条风险；证据按钮高亮第 5–6 行并显示摘录；编辑待办负责人后「未分配」提示消失且出现「已编辑」；重新生成弹出覆盖确认；确认弹窗给出「1 项待确认事项未处理」；确认后锁定（编辑入口消失、进度下拉仍可用）；归档弹窗中无向量模型的库置灰、仅有的可用库预选；归档成功后显示「已归档」横幅与「前往知识库/开始问答」，知识库内文档解析完成；撤回确认弹窗使用「已归档文档会保留」文案；再次确认并归档后知识库内仍只有同一篇文档；修改摘要保存成功；覆盖重新生成期间出现「正在生成」并在约 9 秒后自动恢复；用 `deepseek-chat` 重新生成同样成功。
  - **未在浏览器里走查**：生成失败横幅与归档失败横幅（没有可靠办法在不改动后端的情况下制造失败，由状态单测与类型检查覆盖）；非创建人只读视图（需要第二个用户）。T10 可补。
  - **自动化验证**：`meetingWorkbenchState` 14 个单测、`npm run check-i18n`（6 种语言键一致、消息可被 vue-i18n 编译）、`npm run type-check`、`npm run build` 均通过。
  - 实测发现并修复：状态为 `archived` 时顶部「已归档」标签重复显示（状态标签与归档状态标签），现在只显示一个。

---

### T10：真实模型联调、端到端验收与文档回写
- **任务名称**：基于 `meeting-mvp-test-plan.md` 执行 TC-01 ~ TC-14 完整验收，对比 `tencent/Hy4-preview` 与 `deepseek-chat` 的抽取质量并微调 Prompt
- **具体修改文件**：按实测结果仅微调 `meeting_extract.go` Prompt 或默认值；更新验收结论记录
- **前置依赖**：T9
- **输入 / 输出**：输入为 14 个验收用例与真实运行环境；输出为可交付的会议纪要 MVP 验收报告
- **完成标准**：TC-01 ~ TC-14 全部通过，归档后的会议纪要可在 WeKnora 对话页通过自然语言准确召回并引用溯源
- **测试方法**：按 `meeting-mvp-test-plan.md` 逐项验证并保留测试结果
- **是否影响原有功能**：否
- **实际结果（详见 `meeting-mvp-acceptance.md`）**：脚本 `scripts/meeting-e2e/run.ps1` 在本机真实模型上跑完 TC-01 ~ TC-14（TC-06 由单测覆盖），106 项检查 0 失败；TC-12 用「停掉 Redis」做了真实下游故障注入；TC-13 聊天接口 4 个问题全部答对并引用该会议文档，未改任何检索代码。
- **验收中发现并修复的缺陷**：归档到「向量索引开启但没有向量模型」的知识库时，服务端接受并报告已归档，文档却解析失败。现在服务端 `400` 拒绝（`archiveTargetKB`），前端选择器用同一规则（`knowledgeBaseCanIndex`）置灰；新增服务端表驱动测试与前端单测。
- **模型对比**：两个模型都通过全部硬性用例；不改 Prompt、不改默认模型（Hy4-preview 为默认，DeepSeek 快 2~3 倍作备选）。
- **既有测试**：整套 Go 测试在基线提交与当前提交上各有 102 项相同的 Windows 环境失败（非回归）；会议相关测试全部通过。
