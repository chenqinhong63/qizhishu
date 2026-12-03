# 会议纪要 MVP 数据库设计（Meeting Assistant MVP Database）

> **迁移基准**：当前 PostgreSQL `schema_migrations.version = 138`（`dirty = false`），`migrations/versioned/` 已有 `000000` ~ `000138`。  
> **设计原则**：最小必要模型（仅建 3 张核心业务表），严禁提前过度设计未确认的未来表；完全独立于 WeKnora 原有核心表，严格遵循多租户隔离、UUID 主键与软删除规范。

---

## 一、实体关系图（ER 图）

```mermaid
erDiagram
    TENANTS ||--o{ MEETINGS : "多租户隔离(tenant_id)"
    USERS ||--o{ MEETINGS : "创建/确认(created_by/confirmed_by)"
    KNOWLEDGE_BASES ||--o{ MEETINGS : "逻辑关联目标库(archived_kb_id)"
    KNOWLEDGES ||--o| MEETINGS : "逻辑关联归档文档(archived_knowledge_id)"

    MEETINGS ||--o{ MEETING_ACTION_ITEMS : "1:N 待办事项(meeting_id)"
    MEETINGS ||--o{ MEETING_RISKS : "1:N 风险/争议/待确认(meeting_id)"

    MEETINGS {
        varchar36 id PK
        bigint tenant_id "NOT NULL"
        varchar255 title
        date meeting_date "相对时间换算基准"
        varchar128 project_name
        varchar128 customer_name
        varchar128 department_name
        jsonb participants "参会人数组"
        text raw_transcript "原始转写文本(永久保留)"
        varchar64 transcript_hash "SHA-256去重校验"
        int transcript_length "字符数"
        text summary "会议摘要"
        jsonb discussions "核心讨论议题数组"
        jsonb conclusions "会议结论数组"
        varchar32 status "draft/generating/generated/failed/confirmed/archived"
        int generation_version "防并发乐观锁"
        varchar64 model_id "本次生成使用的模型ID"
        varchar64 last_task_id "Asynq任务ID"
        text generation_error "生成失败原因"
        jsonb raw_ai_output "AI原始JSON快照"
        varchar32 archive_status "not_archived/archiving/archived/failed"
        varchar36 archived_kb_id "逻辑引用 knowledge_bases.id"
        varchar36 archived_knowledge_id "逻辑引用 knowledges.id"
        text archive_error "归档失败原因"
        varchar36 created_by
        varchar36 confirmed_by
        timestamptz confirmed_at
        timestamptz archived_at
        timestamptz created_at
        timestamptz updated_at
        timestamptz deleted_at
    }

    MEETING_ACTION_ITEMS {
        varchar36 id PK
        bigint tenant_id "NOT NULL"
        varchar36 meeting_id FK
        int sort_order
        text title "待办事项描述"
        text detail "补充说明"
        varchar36 assignee_user_id "可空:匹配到的系统用户ID"
        varchar128 assignee_name "原文责任人姓名/空"
        varchar32 assignee_status "assigned/unassigned/ambiguous"
        date due_date "可空:换算后的标准日期"
        varchar128 due_date_raw "原文时间表述"
        varchar32 due_date_status "specified/unspecified/ambiguous"
        varchar16 priority "high/medium/low"
        varchar32 status "open/in_progress/done/cancelled"
        text evidence_quote "原文证据摘录"
        int evidence_line_start "原文起始行号(1-based)"
        int evidence_line_end "原文结束行号(1-based)"
        varchar16 source "ai/manual"
        bool is_edited "是否经人工修改"
        timestamptz created_at
        timestamptz updated_at
        timestamptz deleted_at
    }

    MEETING_RISKS {
        varchar36 id PK
        bigint tenant_id "NOT NULL"
        varchar36 meeting_id FK
        int sort_order
        varchar32 kind "risk/dispute/open_question"
        varchar255 title "标题/概要"
        text description "详细描述"
        varchar16 severity "high/medium/low"
        text impact "潜在影响或各方立场"
        text mitigation "缓解建议或确认路径"
        varchar128 owner_name "跟进人(可空)"
        varchar32 status "open/confirmed/mitigated/resolved/dismissed"
        text evidence_quote "原文证据摘录"
        int evidence_line_start "原文起始行号(1-based)"
        int evidence_line_end "原文结束行号(1-based)"
        varchar16 source "ai/manual"
        bool is_edited "是否经人工修改"
        timestamptz created_at
        timestamptz updated_at
        timestamptz deleted_at
    }
```

---

## 二、逐表字段规格

### 2.1 主表：`meetings`

| 字段名 | PostgreSQL 类型 | 约束 / 默认值 | 说明 |
|---|---|---|---|
| `id` | `VARCHAR(36)` | `PRIMARY KEY` | UUID v4，对齐 `knowledges.id` / `sessions.id` 风格 |
| `tenant_id` | `BIGINT` | `NOT NULL` | 工作空间 ID（多租户强隔离键） |
| `title` | `VARCHAR(255)` | `NOT NULL` | 会议标题 |
| `meeting_date` | `DATE` | `NOT NULL` | 会议日期（**相对时间换算的唯一基准**，创建时默认当日可修改） |
| `project_name` | `VARCHAR(128)` | `NOT NULL DEFAULT ''` | 归档维度：项目名称（MVP 轻量字符串，后续可平滑关联字典表） |
| `customer_name` | `VARCHAR(128)` | `NOT NULL DEFAULT ''` | 归档维度：客户名称 |
| `department_name` | `VARCHAR(128)` | `NOT NULL DEFAULT ''` | 归档维度：部门名称 |
| `participants` | `JSONB` | `NOT NULL DEFAULT '[]'::jsonb` | 参会人名单（`[]string`，辅助 LLM 识别与对齐责任人） |
| `raw_transcript` | `TEXT` | `NOT NULL DEFAULT ''` | 原始会议转写文本（永久留存，AI 不可覆写） |
| `transcript_hash` | `VARCHAR(64)` | `NOT NULL DEFAULT ''` | `raw_transcript` 的 SHA-256 十六进制摘要（用于去重与变更判断） |
| `transcript_length` | `INTEGER` | `NOT NULL DEFAULT 0` | 转写文本字符数（rune count） |
| `summary` | `TEXT` | `NOT NULL DEFAULT ''` | 会议摘要（AI 生成，支持人工修改） |
| `discussions` | `JSONB` | `NOT NULL DEFAULT '[]'::jsonb` | 核心讨论内容数组，结构：`[{topic, points[], evidence_quote, evidence_line_start, evidence_line_end}]` |
| `conclusions` | `JSONB` | `NOT NULL DEFAULT '[]'::jsonb` | 会议结论数组，结构：`[{id, content, has_conflict, conflict_note, evidence_quote, evidence_line_start, evidence_line_end}]` |
| `status` | `VARCHAR(32)` | `NOT NULL DEFAULT 'draft'` | 主生命周期状态：`draft` \| `generating` \| `generated` \| `failed` \| `confirmed` \| `archived` |
| `generation_version` | `INTEGER` | `NOT NULL DEFAULT 0` | 生成乐观锁版本号，每次发起 AI 生成原子 `+1` |
| `model_id` | `VARCHAR(64)` | `NOT NULL DEFAULT ''` | 最近一次生成使用的 Chat 模型 ID |
| `last_task_id` | `VARCHAR(64)` | `NOT NULL DEFAULT ''` | 最近一次 Asynq 任务 ID |
| `generation_started_at` | `TIMESTAMPTZ` | `NULL` | 最近一次生成开始时间（用于僵死任务检测） |
| `generated_at` | `TIMESTAMPTZ` | `NULL` | 最近一次生成完成时间 |
| `generation_error` | `TEXT` | `NOT NULL DEFAULT ''` | 最近一次生成失败原因 |
| `raw_ai_output` | `JSONB` | `NULL` | 最近一次 AI 抽取的原始 JSON 快照（便于排障与对比人工修改） |
| `archive_status` | `VARCHAR(32)` | `NOT NULL DEFAULT 'not_archived'` | 知识库归档状态：`not_archived` \| `archiving` \| `archived` \| `failed` |
| `archived_kb_id` | `VARCHAR(36)` | `NOT NULL DEFAULT ''` | 归档目标知识库 ID（逻辑引用 `knowledge_bases.id`） |
| `archived_knowledge_id` | `VARCHAR(36)` | `NOT NULL DEFAULT ''` | 归档生成的知识文档 ID（逻辑引用 `knowledges.id`） |
| `archive_error` | `TEXT` | `NOT NULL DEFAULT ''` | 最近一次归档失败原因 |
| `archived_at` | `TIMESTAMPTZ` | `NULL` | 最近一次成功归档时间 |
| `created_by` | `VARCHAR(36)` | `NOT NULL DEFAULT ''` | 创建人 `users.id`（用于 `RequireOwnershipOrRole` 校验） |
| `updated_by` | `VARCHAR(36)` | `NOT NULL DEFAULT ''` | 最后修改人 `users.id` |
| `confirmed_by` | `VARCHAR(36)` | `NOT NULL DEFAULT ''` | 确认人 `users.id` |
| `confirmed_at` | `TIMESTAMPTZ` | `NULL` | 确认时间 |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | 创建时间 |
| `updated_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | 更新时间 |
| `deleted_at` | `TIMESTAMPTZ` | `NULL` | 软删除时间（GORM `gorm.DeletedAt`） |

#### `meetings` 索引设计
- `idx_meetings_tenant_created`：`(tenant_id, created_at DESC) WHERE deleted_at IS NULL`（默认列表分页）
- `idx_meetings_tenant_status`：`(tenant_id, status) WHERE deleted_at IS NULL`（按状态筛选）
- `idx_meetings_tenant_date`：`(tenant_id, meeting_date DESC) WHERE deleted_at IS NULL`（按会议日期筛选）
- `idx_meetings_tenant_dims`：`(tenant_id, project_name, customer_name, department_name) WHERE deleted_at IS NULL`（按归档维度筛选）
- `idx_meetings_archived_knowledge`：`(tenant_id, archived_knowledge_id) WHERE archived_knowledge_id <> '' AND deleted_at IS NULL`（从知识文档反查会议）
- `idx_meetings_deleted_at`：`(deleted_at)`

---

### 2.2 子表：`meeting_action_items`（待办事项表）

| 字段名 | PostgreSQL 类型 | 约束 / 默认值 | 说明 |
|---|---|---|---|
| `id` | `VARCHAR(36)` | `PRIMARY KEY` | UUID v4 |
| `tenant_id` | `BIGINT` | `NOT NULL` | 冗余租户 ID，保证单表查询依然强隔离 |
| `meeting_id` | `VARCHAR(36)` | `NOT NULL` | 关联 `meetings.id`（应用层校验归属，设逻辑索引） |
| `sort_order` | `INTEGER` | `NOT NULL DEFAULT 0` | 展示顺序 |
| `title` | `TEXT` | `NOT NULL` | 待办事项核心内容 |
| `detail` | `TEXT` | `NOT NULL DEFAULT ''` | 补充执行要求或验收标准 |
| `assignee_user_id` | `VARCHAR(36)` | `NOT NULL DEFAULT ''` | 若匹配到工作空间成员则填 `users.id`，否则为空 |
| `assignee_name` | `VARCHAR(128)` | `NOT NULL DEFAULT ''` | 责任人姓名/称呼；未分配时为空字符串 |
| `assignee_status` | `VARCHAR(32)` | `NOT NULL DEFAULT 'unassigned'` | 枚举：`assigned`（已明确）\| `unassigned`（未分配）\| `ambiguous`（模糊待确认） |
| `due_date` | `DATE` | `NULL` | 换算后的标准截止日期；未指定或模糊时为 `NULL` |
| `due_date_raw` | `VARCHAR(128)` | `NOT NULL DEFAULT ''` | 原始时间表述（如「下周五前」「尽快」） |
| `due_date_status` | `VARCHAR(32)` | `NOT NULL DEFAULT 'unspecified'` | 枚举：`specified`（已明确）\| `unspecified`（未指定）\| `ambiguous`（模糊待确认） |
| `priority` | `VARCHAR(16)` | `NOT NULL DEFAULT 'medium'` | 枚举：`high` \| `medium` \| `low` |
| `status` | `VARCHAR(32)` | `NOT NULL DEFAULT 'open'` | 执行状态：`open` \| `in_progress` \| `done` \| `cancelled` |
| `evidence_quote` | `TEXT` | `NOT NULL DEFAULT ''` | 原文证据摘录 |
| `evidence_line_start` | `INTEGER` | `NOT NULL DEFAULT 0` | 原文证据起始行号（1-based，`0` 表示无定位） |
| `evidence_line_end` | `INTEGER` | `NOT NULL DEFAULT 0` | 原文证据结束行号（1-based） |
| `source` | `VARCHAR(16)` | `NOT NULL DEFAULT 'ai'` | 来源：`ai` \| `manual` |
| `is_edited` | `BOOLEAN` | `NOT NULL DEFAULT FALSE` | 是否经人工编辑过 |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | 创建时间 |
| `updated_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | 更新时间 |
| `deleted_at` | `TIMESTAMPTZ` | `NULL` | 软删除 |

#### `meeting_action_items` 索引设计
- `idx_meeting_actions_meeting`：`(tenant_id, meeting_id, sort_order) WHERE deleted_at IS NULL`
- `idx_meeting_actions_status`：`(tenant_id, status, due_date) WHERE deleted_at IS NULL`（为后续待办看板与逾期筛选预留）
- `idx_meeting_actions_assignee`：`(tenant_id, assignee_status, assignee_name) WHERE deleted_at IS NULL`
- `idx_meeting_actions_deleted_at`：`(deleted_at)`

---

### 2.3 子表：`meeting_risks`（潜在风险、争议点与待确认事项表）

> **设计考量**：风险（`risk`）、争议点（`dispute`）与待确认事项（`open_question`）具有高度一致的数据结构（标题、描述、严重度、影响/立场、建议/解决路径、确认状态、原文证据定位），合并为一张 `meeting_risks` 表并通过 `kind` 枚举区分，严格践行「最小必要模型」，避免表碎片化。

| 字段名 | PostgreSQL 类型 | 约束 / 默认值 | 说明 |
|---|---|---|---|
| `id` | `VARCHAR(36)` | `PRIMARY KEY` | UUID v4 |
| `tenant_id` | `BIGINT` | `NOT NULL` | 多租户强隔离键 |
| `meeting_id` | `VARCHAR(36)` | `NOT NULL` | 关联 `meetings.id` |
| `sort_order` | `INTEGER` | `NOT NULL DEFAULT 0` | 展示顺序 |
| `kind` | `VARCHAR(32)` | `NOT NULL DEFAULT 'risk'` | 分类枚举：`risk`（潜在风险）\| `dispute`（争议点）\| `open_question`（待确认事项） |
| `title` | `VARCHAR(255)` | `NOT NULL` | 风险/争议/待确认概要 |
| `description` | `TEXT` | `NOT NULL DEFAULT ''` | 详细描述（争议点可含冲突结论说明） |
| `severity` | `VARCHAR(16)` | `NOT NULL DEFAULT 'medium'` | 严重/重要程度：`high` \| `medium` \| `low` |
| `impact` | `TEXT` | `NOT NULL DEFAULT ''` | 风险影响范围，或争议各方的不同立场 |
| `mitigation` | `TEXT` | `NOT NULL DEFAULT ''` | 缓解措施，或待确认事项的建议核实动作 |
| `owner_name` | `VARCHAR(128)` | `NOT NULL DEFAULT ''` | 风险/待确认跟进人（可空） |
| `status` | `VARCHAR(32)` | `NOT NULL DEFAULT 'open'` | 状态：`open` \| `confirmed` \| `mitigated` \| `resolved` \| `dismissed` |
| `evidence_quote` | `TEXT` | `NOT NULL DEFAULT ''` | 原文证据摘录 |
| `evidence_line_start` | `INTEGER` | `NOT NULL DEFAULT 0` | 原文起始行号（1-based） |
| `evidence_line_end` | `INTEGER` | `NOT NULL DEFAULT 0` | 原文结束行号（1-based） |
| `source` | `VARCHAR(16)` | `NOT NULL DEFAULT 'ai'` | 来源：`ai` \| `manual` |
| `is_edited` | `BOOLEAN` | `NOT NULL DEFAULT FALSE` | 是否经人工修改 |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | 创建时间 |
| `updated_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | 更新时间 |
| `deleted_at` | `TIMESTAMPTZ` | `NULL` | 软删除 |

#### `meeting_risks` 索引设计
- `idx_meeting_risks_meeting_kind`：`(tenant_id, meeting_id, kind, sort_order) WHERE deleted_at IS NULL`
- `idx_meeting_risks_status`：`(tenant_id, kind, status, severity) WHERE deleted_at IS NULL`
- `idx_meeting_risks_deleted_at`：`(deleted_at)`

---

## 三、数据生命周期与迁移规范

1. **创建阶段（`draft`）**：写入 `meetings` 基本信息与 `raw_transcript`，子表为空。
2. **AI 生成阶段（`generating` → `generated`）**：Worker 在单个事务内将 `meetings` 的纪要字段与 `meeting_action_items`、`meeting_risks` 原子落库；若用户重新生成，软删除旧子项并写入新子项（保留审计可追溯性）。
3. **编辑与确认阶段（`generated` → `confirmed`）**：用户对 `meetings`、`meeting_action_items`、`meeting_risks` 的每次修改标记 `is_edited = true` 并更新 `updated_at`；确认后写入 `confirmed_by`、`confirmed_at`。
4. **知识库归档阶段（`confirmed` → `archived`）**：通过 `archived_kb_id` 与 `archived_knowledge_id` 建立双向逻辑关联（`knowledges.custom_metadata` 同时写 `meeting_id`），**不使用数据库级联删除**——即便删除知识库文档，会议记录依然完好；反之删除会议记录默认仅软删除会议业务表（前端可提示是否一并保留知识库已沉淀文档）。
5. **迁移文件规范**（遵循 `internal/database/migration.go`）：
   - PostgreSQL 迁移文件：`migrations/versioned/000139_meetings_mvp.up.sql` 与 `000139_meetings_mvp.down.sql`，使用 `CREATE TABLE IF NOT EXISTS` 与 `CREATE INDEX IF NOT EXISTS` 保证幂等可重入；
   - SQLite 迁移文件（**必须维护**，上游约定每张版本化表都要有 SQLite 对应表，见 `internal/database/migration_sqlite_versioned_schema_test.go` 的 `versionedSQLiteTables`）：`migrations/sqlite/000054_meetings_mvp.up.sql` / `.down.sql`。类型映射：`JSONB` → `TEXT`，`TIMESTAMPTZ` → `DATETIME`，布尔默认值 `FALSE` → `0`，**`DATE` 保持 `DATE`**（go-sqlite3 会按声明类型解析为 `time.Time`，已实测 `meeting_date` 读写与 `NULL` 的 `due_date` 正常，从而同一个 Go 模型可同时兼容 PostgreSQL 与 SQLite；此处与初版规格「DATE 映射为 TEXT」不同，以本条为准）。
   - 联动测试（已落地）：`versionedSQLiteTables` 登记 `meetings`、`meeting_action_items`、`meeting_risks`，`expectedSQLiteMigrationVersion` 由 53 升至 54，并新增 `TestSQLiteMeetingsMigrationRollsBack` 校验 down/re-up 与 13 个索引。
