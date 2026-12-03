# Phase 0 开发前检查报告（Preflight Check）

> **检查时间**：2026-12-03  
> **工作区路径**：`C:\Users\lenovo\Desktop\WeKnora\WeKnora-main`  
> **基准文档**：`docs/customization/03-understand-analysis.md`  
> **检查原则**：只读核查，未修改、清理或覆盖任何已有代码、配置或数据库状态。

---

## 一、检查总览

| 检查项 | 检查结果 | 状态 | 说明 |
|---|---|---|---|
| 1. Git 分支与工作区状态 | 目录不存在 `.git`（非 Git 仓库） | **需先处理（高优先级）** | 建议在正式编码前初始化本地 Git 仓库并创建基线 commit + 特性分支 |
| 2. 项目启动与服务健康 | Docker 基础设施 + 宿主机前后端全部健康运行 | **通过** | 后端 `8080/health=ok`，前端 `5173=200`，PG/Redis/DocReader 均在线 |
| 3. 未提交的本地修改 | 存在本地部署与文档文件（非 Git 追踪） | **已确认保留** | 严禁清理或覆盖 `.env`、`config/builtin_models.yaml` 等本地产物 |
| 4. 现有单元测试运行能力 | Go 与前端单元测试均可正常运行并通过 | **通过** | `go test` 与 `npx tsx --test` 均冒烟通过 |
| 5. 当前模型配置满足度 | 对话 + 向量模型均已就绪；ASR/Rerank 未配置 | **满足文本转写 MVP** | `tencent/Hy4-preview` 的 JSON Schema 严格度标记为「待验证」 |
| 6. 数据库迁移版本 | PostgreSQL `version=138, dirty=false` | **正常** | PG 下一编号 `000139`；SQLite 当前 `000053`（54 个脚本） |
| 7. 可复用既有模块 | 无业务级会议/待办模块；底座服务高度可复用 | **已核实** | 可直接复用 `ModelService`、`KnowledgeService`、`KnowledgeTagService`、`TaskEnqueuer`、`AuditLogService`、`RepairJSONDetail` |

---

## 二、逐项详细核查结果

### 1. Git 分支与工作区状态

- **实测结果**：检查工作区根目录未发现 `.git` 目录（应为源码归档包解压获取），因此当前**无 Git 分支、无提交历史**。
- **风险与建议**：
  - 在进入编码阶段前，强烈建议先初始化本地 Git 仓库（`git init`），确认 `.gitignore` 已忽略 `.env`、`.local-data/`、`.local-deps/`、`WeKnora.exe`、`WeKnora-lite.exe` 等敏感与二进制文件后，打一个 `chore: baseline before meeting mvp` 基线提交，再切出独立分支（如 `feat/meeting-mvp`）开发，保证每一步任务可回滚、可 diff 审查。

### 2. 项目当前运行状态

当前采用本机标准版混合模式运行（依据 `.cursor/rules/project-runtime.mdc`）：

| 组件 | 运行状态 | 地址 / 端口 | 依据 |
|---|---|---|---|
| `WeKnora-postgres`（ParadeDB） | `Up (healthy)` | `127.0.0.1:5432` | `docker ps` 实测 |
| `WeKnora-redis` | `Up` | `127.0.0.1:6379` | `docker ps` 实测 |
| `WeKnora-docreader` | `Up (healthy)` | `127.0.0.1:50051` | `docker ps` 实测 |
| Go 后端 `WeKnora.exe` | 运行中（PID `34736`） | `http://127.0.0.1:8080` | `GET /health` → `{"status":"ok"}` |
| Vue 前端 Vite Dev Server | 运行中（`node.exe`） | `http://localhost:5173` | `GET /` → HTTP `200` |

### 3. 本地既有修改与新增文件清单（只读核查，严禁覆盖）

由于无 `.git`，经核对工作区根目录与配置目录，以下为本机环境已存在的本地改动/产物：
- `.env`（含模型与数据库连接密钥，敏感文件，严禁提交与打印）
- `.env.lite`（历史 Lite 配置，保留不动）
- `docker-compose.override.yml`（绑定 127.0.0.1 端口映射）
- `config/builtin_models.yaml`（内置模型配置）
- `.cursor/rules/project-runtime.mdc`（项目运行规则）
- `docs/customization/03-understand-analysis.md`（Phase 3 架构分析文档）
- `WeKnora.exe`、`WeKnora-lite.exe`、`.local-data/`、`.local-deps/`（本地运行产物）

### 4. 工具链与现有测试运行验证

- **工具链版本**：`go1.26.11 windows/amd64`、`Node v26.13.0`、`npm 11.20.0`。
- **Go 冒烟测试**：执行 `go test ./internal/envfile/... ./internal/types/ -run TestKnowledge -count=1`，结果 **PASS**（`ok github.com/Tencent/WeKnora/internal/types 1.174s`）。
- **前端冒烟测试**：在 `frontend/` 执行 `npx tsx --test src/utils/assistantRouteTitle.test.ts`，结果 **PASS**（2/2 通过，耗时 `1.5s`）。
- **结论**：本地编译与单元验证链路畅通，支持在开发阶段对每个切片任务做增量回归测试。

### 5. 当前模型配置与 MVP 适配性

查询 PostgreSQL `models` 表及 `config/builtin_models.yaml` 核实当前激活内置模型：

| 模型 ID | 模型名 | 类型 | 厂商 | 默认 | 状态 | 对会议 MVP 的作用 |
|---|---|---|---|---|---|---|
| `builtin-hunyuan-chat` | `tencent/Hy4-preview` | `KnowledgeQA` | `siliconflow` | 是 | active | 可用于会议结构化抽取；**但在目录中 `cataloged=false`，`SupportsResponseFormat` 与长文本严格 JSON 稳定性需「待验证」** |
| `builtin-deepseek-chat` | `deepseek-chat` | `KnowledgeQA` | `deepseek` | 否 | active | 已在目录中（`cataloged=true`，`context_window=128000`，`max_output_tokens=8192`），作为结构化 JSON 抽取的高稳定备选 |
| `builtin-siliconflow-embedding` | `BAAI/bge-m3` | `Embedding` | `siliconflow` | 是 | active | 1024 维，**直接支撑会议纪要归档到知识库后的向量化与检索** |
| `builtin-hunyuan-embedding` | `hunyuan-embedding` | `Embedding` | `hunyuan` | 否 | 已软删除 | 旧失效配置，不影响运行 |

- **缺失但非 MVP 阻塞项**：
  - `ModelTypeASR`（语音转写）：当前未配置。本次 MVP 核心输入为「粘贴会议转写文本」，**不阻塞 MVP**；进入二期「上传会议录音」前需补充 ASR 模型。
  - `ModelTypeRerank`（重排）：当前未配置。归档后的知识库检索可先走向量 + BM25 混合检索，后续可按需补充。

### 6. 数据库迁移版本核查

- **PostgreSQL 线上库状态**：`SELECT version, dirty FROM schema_migrations;` → **`version = 138, dirty = false`**。
- **PostgreSQL 迁移脚本目录**：`migrations/versioned/` 共 139 组（`000000` ~ `000138_agent_prompts_principal_width`），新增表迁移编号应从 **`000139`** 起编。
- **SQLite 迁移脚本目录**：`migrations/sqlite/` 共 54 组（`000000` ~ `000053_im_session_mode_indexes`），如需兼顾 Lite 构建，对应编号应从 **`000054`** 起编（本机标准版不依赖 SQLite，是否双轨同步列为架构决策项）。

### 7. 可复用既有模块核查

经全库检索 `internal/` 目录，核实结果如下：

1. **现有会议 / 待办业务模块**：**不存在**。
   - 唯一文件名含 `todo` 的是 `internal/agent/tools/todo_write.go`，它仅用于 Agent 单次推理过程中的临时步骤追踪，并非企业级持久化会议/待办模块。
2. **高度可复用的核心底座模块（均有源码依据）**：
   - **模型调用**：`internal/types/interfaces/model.go`（`ModelService.GetChatModel`）+ `internal/models/chat/chat.go`（`Chat.Chat`、`ChatOptions`）+ `internal/models/api/openaicompletions/request.go:235`（`opts.Format` 原生支持 `response_format: json_object` + schema 注入）。
   - **JSON 容错修复**：`internal/agent/tools/json_repair.go:32`（`RepairJSONDetail(s string) (repaired string, truncated bool)`，可区分普通格式修复与输出截断）。
   - **知识库沉淀与重入库**：`internal/types/interfaces/knowledge.go:54`（`CreateKnowledgeFromManual`）、`internal/application/service/knowledge_create.go:768` & `1039`（`CreateKnowledgeFromManual` / `UpdateManualKnowledge`，支持 `draft`/`publish`，单篇上限 `200,000` runes）、`internal/application/service/knowledge.go:853`（`UpdateKnowledge` 支持写入 `CustomMetadata`）。
   - **分类标签自动创建**：`internal/types/interfaces/tag.go:23`（`KnowledgeTagService.FindOrCreateTagByName(ctx, kbID, name)`）。
   - **异步任务与死信治理**：`internal/types/interfaces/task_enqueuer.go`（`TaskEnqueuer`）、`internal/types/task.go`（6 池队列拓扑）、`internal/router/task.go`（`RunAsynqServer` + `asynqdl.MiddlewareWithCallback` 死信表 + `backgroundTaskMiddleware` + `langfuse.AsynqMiddleware`）。
   - **操作审计与多租户鉴权**：`internal/types/interfaces/audit_log.go`（`AuditLogService.Log`）、`internal/middleware/auth.go`、`internal/middleware/rbac.go`、`internal/middleware/kb_access.go`。

---

## 三、开发前阻塞项与待验证项

| 类型 | 项目 | 处理建议 |
|---|---|---|
| **强烈建议前置操作** | 本地目录未初始化 Git | 编码前由用户确认是否执行 `git init` 建立基线 commit（不在本阶段自动操作） |
| **待验证项 1** | `tencent/Hy4-preview` 在 `ChatOptions.Format` 下的严格 JSON 输出表现 | 首个 AI 抽取单元测试中实测 `tencent/Hy4-preview` 与 `deepseek-chat` 对比表现，并在会议生成接口支持指定 `model_id` |
| **待验证项 2** | `KnowledgeService.MoveKnowledgeToFolder` 或 `UpdateKnowledge` 写入 `CustomMetadata` 后对已发布知识索引的影响 | 在知识库归档集成测试中验证「先 `CreateKnowledgeFromManual(draft)` → `UpdateKnowledge(CustomMetadata)` → `UpdateManualKnowledge(publish)`」的事务/顺序正确性 |
| **待验证项 3** | 是否需要为 Lite 版同步维护 `migrations/sqlite/000054_*` | 当前仅运行标准版 PostgreSQL；建议默认双轨提供等价 SQLite DDL 或在 Spec 确认仅支持 Standard |
