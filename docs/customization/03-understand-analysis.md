# WeKnora 深度架构理解与企业级二次开发技术准备（Understand 阶段）

> **文档路径**：`docs/customization/03-understand-analysis.md`  
> **基准仓库**：`Tencent/WeKnora`（当前工作区版本 `v0.9.1`，`VERSION`）  
> **分析原则**：所有重要结论均以当前工作区真实源码为依据，明确标注相对路径、结构体、接口或函数名称；严格区分**已存在能力**、**可扩展能力**、**必须新建能力**与**尚未确认能力**；本阶段不修改任何业务代码、数据库或依赖。

---

## 一、现有资料核对与源码差异清单

在深入分析前，已检查工作区目录结构、此前编写的架构分析文档（`D:\WeKnora架构分析\WeKnora系统架构说明.md`）、项目规则（`.cursor/rules/project-runtime.mdc`）、`README.md`、`config/config.yaml`、`docker-compose.yml` 及 `internal/`、`frontend/`、`docreader/` 关键源码。

### 1.1 既有架构分析文档核对结果

`D:\WeKnora架构分析\WeKnora系统架构说明.md` 的顶层架构方向（模块化单体 + 独立辅助服务、Uber `dig` 依赖注入、RAG 流水线 + 异步队列、Standard/Lite 双形态）与源码总体一致，但对照真实代码发现以下 **6 处精度差异或重要遗漏**，后续开发均以当前源码为准：

| # | 原架构文档表述 | 当前源码真实实现与证据 | 影响说明 |
|---|---|---|---|
| 1 | `docreader/` 负责 PDF/Word/PPT/图片解析 | `internal/infrastructure/docparser/builtin_converter.go` 的 `SimpleFormatReader` 会在 Go 进程内直接处理 `md/txt/csv/json`、**图片**（`jpg/jpeg/png/gif/bmp/tiff/webp`）和**音频**（`mp3/wav/m4a/flac/ogg/aac`），**完全绕过 Python `docreader/`**；Office 文件亦可通过 `-tags anydoc` 走进程内 `anydoc_reader.go`。 | 音频和简单文本处理不依赖 `docreader/`，二次开发会议录音链路不应改 `docreader/`。 |
| 2 | 未说明音频上传与 ASR 实际归属 | 系统**已具备完整的音频上传 + ASR 转写 + 时间戳溯源链路**，但不在 `docreader/` 中，而在 Go 侧：`internal/models/asr/asr.go`（`ASR` 接口）→ `internal/application/service/knowledge_process.go`（`ProcessDocument` Step 1.5）→ `internal/application/service/knowledge_source_locators.go`（`transcriptWithSegments`）。 | 功能一可直接复用现有 ASR 运行时与时间戳定位，而非从零搭建。 |
| 3 | 文件存储为「9 种存储驱动」 | `internal/application/service/file/` 含 **8 种真实存储驱动**（`local.go`、`minio.go`、`s3.go`、`cos.go`、`oss.go`、`tos.go`、`obs.go`、`ks3.go`）+ 1 个空占位 `dummy.go`。 | 实际生产存储驱动为 8 种。 |
| 4 | 检索后端为「10 种检索后端」 | `internal/application/repository/retriever/` 下有 10 个目录，但其中 `neo4j/` 是**图谱引擎**（`RetrieveGraphRepository`），真正承担向量/全文检索的引擎为 **9 种**（`postgres`、`sqlite`、`elasticsearch`、`opensearch`、`qdrant`、`milvus`、`weaviate`、`doris`、`tencentvectordb`）。 | 向量检索与图谱检索在仓储接口上是两条独立契约。 |
| 5 | 异步队列仅笼统描述为 Redis + Asynq | `internal/router/task.go` 的 `RunAsynqServer` 实际运行 **6 个隔离 Worker Pool**（`core-pool`、`postprocess-pool`、`enrichment-pool`、`maintenance-pool`、`shared-pool`、`wiki-pool`），并挂接死信记录中间件 `asynqdl.MiddlewareWithCallback`、后台限流标记 `backgroundTaskMiddleware` 与 `langfuse.AsynqMiddleware`。 | 二次开发新增异步任务（如会议纪要提取、知识审核后索引）可直接按优先级落入对应池，避免阻塞交互式问答。 |
| 6 | 未展开权限模型与元数据/版本机制 | 源码具备**双层权限模型**（空间内四级 `TenantRole` + 跨空间 `Organization`/`KnowledgeBaseShare`）、`Knowledge.CustomMetadata` 用户自定义元数据字段、`KnowledgeBaseTypeFAQ` 专用 FAQ 知识库及 `ChunkRevision` 修订历史。 | 对功能二（岗位权限、制度/经验分层、版本审计）的复用设计至关重要。 |

---

## 二、项目整体架构

### 2.1 核心定位与解决的问题

WeKnora 是腾讯开源的**企业级多租户知识库 RAG 与 Agent 平台**（`README.md`），核心解决三类问题：

1. **企业异构文档的统一理解与精准问答（RAG）**：将 PDF、Office、图片、音频、网页及第三方平台文档（飞书/钉钉/Notion/Confluence/语雀/GitLab 等）统一解析、分块、向量化与建索引，通过混合检索 + 重排输出可溯源（页码/位置/音频时间戳）的答案。
2. **知识驱动的多步任务执行（Agent）**：基于 ReAct 框架（`internal/agent/engine.go`），结合知识检索、数据分析、Skill 技能、隔离沙箱、MCP 工具与本地浏览器扩展，完成复杂分析与操作任务，并支持人工审批（HITL）挂起/恢复。
3. **持续沉淀与结构化知识治理（Wiki / FAQ / Memory）**：在统一知识库底座上衍生出文档库（`document`）、问答库（`faq`）与自动演化的维基库（`wiki`），配合跨会话长期记忆（`internal/application/service/memory/`）。

### 2.2 系统架构模式与各组件职责

WeKnora 采用 **模块化单体（Go 核心后端）+ 独立辅助服务（Python DocReader / 沙箱 / 可选 MCP）** 的混合架构，支持 **Standard（企业标准版）** 与 **Lite（单机轻量版）** 双形态。

- **Web 前端（`frontend/`）**：Vue 3 + TypeScript + Vite + Pinia + TDesign。提供主 SPA（`index.html`）与独立嵌入式问答页（`embed.html`）；负责知识库治理、流式问答 UI、Agent/Skill/模型/组织/自动化配置、产物渲染、Web 终端（`@xterm/xterm`）与远程桌面（`@novnc/novnc`）。
- **Go 核心后端（`cmd/server` + `internal/`）**：基于 Gin + GORM + Uber `dig`。承担全部鉴权与多租户 RBAC、业务编排、RAG 流水线、Agent ReAct 推理、统一模型网关、异步任务消费、SSE 流推送、IM 回调与内置 MCP Server。
- **文档解析服务（`docreader/`）**：独立 Python 服务（入口 `docreader/main.py`），负责重型文档解析（PDF、Word/Docx、PPT/PPTX、Excel、EPUB、XMind、HTML/MHTML、网页抓取）与版面提取。Go 后端经 `internal/infrastructure/docparser/` 通过 **gRPC（默认 `50051`）或 HTTP** 调用；简单文本、图片、音频则由 Go 侧 `SimpleFormatReader` 直接处理。
- **服务间通信协议**：
  - 前端 ↔ 后端：HTTP REST（`/api/v1/*`）、SSE（对话流与进度，前端用 `@microsoft/fetch-event-source`）、WebSocket（沙箱终端/远程桌面，基于短时票据）。
  - 后端 ↔ DocReader：gRPC（`docreader/proto/`，`DOCREADER_TRANSPORT=grpc`）或 HTTP。
  - 后端 ↔ 大模型/外部 MCP/数据源/IM：HTTPS REST / OpenAI 兼容协议 / SSE / OAuth2 / Webhook。
- **存储与中间层职责**：
  - **PostgreSQL（ParadeDB）**：主关系库（业务表、元数据、会话、权限）+ **默认向量与全文混合检索库**（`pgvector` HNSW 向量索引 + `paradedb.score` / `pgsearch.score` BM25 全文检索，`internal/application/repository/retriever/postgres/repository.go`）。Lite 版替换为 SQLite（`sqlite-vec` + `FTS5`）。
  - **Redis**：标准版承担四大职责——① Asynq 异步任务队列；② 流式生成缓存与断线续传（`internal/stream/redis_manager.go`）；③ 分布式模型并发限流（`internal/container/container.go:registerModelConcurrencyLimiter`）；④ `system_settings` 集群配置变更 PubSub 与沙箱会话绑定。
  - **向量/图谱引擎**：默认复用 Postgres，可按知识库维度（`KnowledgeBase.VectorStoreID`）切换为 ES、OpenSearch、Qdrant、Milvus、Weaviate、Doris、TencentVectorDB；可选接入 Neo4j 存储知识图谱。
  - **对象存储**：默认 Local 或 MinIO，支持 S3/COS/OSS/TOS/OBS/KS3，存原始文件、提取图片、临时附件和 Agent 产物。
- **AI 模型职责分工（`internal/types/model.go`）**：
  - `KnowledgeQA`（LLM）：问答生成、查询改写/扩展、文档摘要、问题生成、实体关系抽取、Wiki 编写、Agent ReAct 决策。
  - `Embedding`：文档分块与用户查询的向量化编码，支撑语义相似度检索。
  - `Rerank`：对多路召回（向量 + BM25 + FAQ + Wiki）的候选分块进行跨编码器精排，显著提升 Top-K 精度。
  - `VLM`：多模态图片理解、OCR 与图说生成（`internal/application/service/image_multimodal.go`）。
  - `ASR`：音频转文本与带时间戳分段（`internal/models/asr/asr.go`），支撑语音输入、音频附件与知识库音频文档入库。
- **部署与启动方式**：
  - 官方标准部署：`docker compose up -d`（核心栈 `postgres`、`redis`、`docreader`、`app`、`frontend`，支持 `--profile neo4j / minio / langfuse / full`）。
  - Lite 单机版：`make build-lite`（嵌入前端静态资源到 Go 二进制，自动加载 `.env.lite`）。
  - **当前 Windows 本机开发环境**（`.cursor/rules/project-runtime.mdc`）：Docker 仅起基础设施（`postgres:5432`、`redis:6379`、`docreader:50051`），宿主机通过 `ENV_FILE=.env` + `127.0.0.1` 覆盖环境变量运行 `WeKnora.exe`（`8080`），前端在 `frontend/` 运行 `npm run dev`（`5173`，代理 `/api`、`/files`、`/mcp` 至 `8080`）。

### 2.3 项目整体架构图

```mermaid
flowchart TB
    subgraph Clients["多端入口与外部调用方"]
        WebSPA["Web 主应用 SPA<br/>frontend/index.html → src/main.ts"]
        EmbedWidget["嵌入式微件<br/>frontend/embed.html → embed-main.ts"]
        DesktopCLI["桌面端 / CLI / SDK / 小程序<br/>cmd/desktop | cli | client | miniprogram"]
        IMPlatforms["IM 协同平台<br/>企微/飞书/钉钉/Slack/TG/微信等"]
        ExtMCPClient["外部 MCP 客户端<br/>Cursor / Claude 等"]
    end

    subgraph GoBackend["WeKnora Go 核心后端 (cmd/server/main.go)"]
        subgraph EdgeLayer["接口与治理层"]
            Router["Gin Router<br/>internal/router/router.go + routes_*.go"]
            Middleware["鉴权 / 租户 / RBAC / 限流 / 审计<br/>internal/middleware/ · ratelimit/"]
            Handlers["HTTP / SSE / WS / IM / MCP 处理器<br/>internal/handler/ · mcpserver/ · im/"]
        end

        subgraph BizLayer["业务逻辑与编排层"]
            DomainSvc["核心业务服务<br/>internal/application/service/<br/>(KB/Knowledge/Chunk/FAQ/Wiki/Session/Tenant/Org)"]
            RAGPipeline["插件化 RAG 流水线<br/>service/chat_pipeline/<br/>(EventManager + PipelineBuilder)"]
            AgentEngine["ReAct Agent 与自动化引擎<br/>internal/agent/ · internal/automation/"]
            AsynqWorkers["6 池异步任务消费者<br/>internal/router/task.go<br/>(core/postprocess/enrichment/maintenance/shared/wiki)"]
        end

        subgraph AILayer["AI 能力统一运行时"]
            ModelRuntime["统一模型层 internal/models/<br/>chat | embedding | rerank | vlm | asr<br/>providers(31+) | catalog | limiter"]
            RetrieverSvc["复合混合检索器<br/>service/retriever/composite.go"]
            DocParser["文档/简单格式/音频路由<br/>infrastructure/docparser/ · chunker/"]
        end

        subgraph InfraLayer["基础设施与仓储层"]
            DIContainer["Uber dig 容器与生命周期<br/>internal/container/container.go"]
            Repos["GORM 业务仓储与检索仓储<br/>application/repository/"]
            Adapters["外部能力适配器<br/>service/file/ · datasource/ · mcp/ · sandbox/ · web_search/"]
            BaseUtil["stream/ · event/ · config/ · database/ · tracing/"]
        end
    end

    subgraph ExternalInfra["外部基础设施与云服务"]
        PG["PostgreSQL (ParadeDB)<br/>业务库 + pgvector + BM25<br/>(Lite: SQLite + sqlite-vec + FTS5)"]
        Redis["Redis<br/>Asynq队列 / Stream缓存 / 限流 / PubSub"]
        DocReader["DocReader (Python)<br/>docreader/main.py<br/>gRPC :50051 / HTTP"]
        ExtVector["可选向量/图谱引擎<br/>ES/Milvus/Qdrant/Weaviate/Doris/Neo4j"]
        ObjStore["文件/对象存储<br/>Local/MinIO/S3/COS/OSS/TOS/OBS/KS3"]
        LLMAPI["大模型 API / Ollama<br/>Chat/Embed/Rerank/VLM/ASR"]
        ExtEco["外部生态<br/>沙箱(Docker/E2B/Cube) · 外部MCP · 联网搜索 · 10种数据源 · Langfuse"]
    end

    WebSPA & EmbedWidget & DesktopCLI -->|"HTTP REST / SSE / WS"| Router
    IMPlatforms -->|"Webhook"| Router
    ExtMCPClient -->|"MCP HTTP/SSE"| Router

    Router --> Middleware --> Handlers
    Handlers --> DomainSvc & RAGPipeline & AgentEngine
    DomainSvc -->|"入队"| Redis
    Redis -->|"出队"| AsynqWorkers --> DomainSvc & DocParser & ModelRuntime

    RAGPipeline & AgentEngine --> RetrieverSvc & ModelRuntime & Adapters
    DomainSvc --> Repos & Adapters & DocParser
    RetrieverSvc --> Repos

    Repos --> PG & ExtVector
    Adapters --> ObjStore & ExtEco
    DocParser -->|"复杂文档 gRPC/HTTP"| DocReader
    ModelRuntime -->|"HTTPS"| LLMAPI
    DIContainer -.->|"统一注入"| Handlers & BizLayer & AILayer & InfraLayer
    BaseUtil -.->|"流/事件/追踪"| BizLayer & ExternalInfra
```

---

## 三、顶层目录和核心模块

### 3.1 顶层目录结构图

```mermaid
flowchart LR
    Root["WeKnora-main/"]
    Root --> CMD["cmd/<br/>server(主服务) · desktop(Wails) · milvus-migrate"]
    Root --> INT["internal/<br/>Go 后端核心（按分层与域组织）"]
    Root --> FE["frontend/<br/>Vue3 + Vite + Pinia + TDesign"]
    Root --> DR["docreader/<br/>Python 文档解析微服务"]
    Root --> CFG["config/ & migrations/<br/>YAML/模板配置 & 139个PG迁移/SQLite迁移"]
    Root --> ECO["cli/ · client/ · mcp-server/ · miniprogram/<br/>多端与外围生态"]
    Root --> OPS["deploy/ · docker/ · helm/ · scripts/ · docs/<br/>部署编排与文档"]

    INT --> L1["接口层<br/>router/ · middleware/ · handler/ · mcpserver/ · im/"]
    INT --> L2["业务逻辑层<br/>application/service/ · application/access/ · automation/"]
    INT --> L3["AI 能力层<br/>models/ · agent/ · service/chat_pipeline/ · reranking/ · infrastructure/docparser/ · chunker/"]
    INT --> L4["基础设施层<br/>container/ · database/ · application/repository/ · service/file/ · stream/ · event/ · sandbox/ · datasource/ · mcp/ · tracing/ · types/"]
```

### 3.2 核心模块职责表（按架构层次分类）

| 层次 | 目录 / 关键文件 | 核心职责 | 关键结构体 / 接口 / 函数 | 与二次开发的关系 |
|---|---|---|---|---|
| **接口层** | `internal/router/router.go`<br/>`internal/router/routes_*.go` | 注册全局中间件、`/api/v1` 业务路由、IM/Embed/MCP/WS 入口与 RBAC 路由守卫 | `NewRouter`、`RegisterKnowledgeRoutes`、`RegisterChatRoutes`、`RegisterAutomationRoutes` | 新增业务模块 API 必须在此新增 `routes_*.go` 并挂接 `rbacGuards` |
| **接口层** | `internal/middleware/` | JWT/APIKey/Embed/MCP/WS 鉴权、多租户上下文、RBAC 角色/资源归属/KB 访问控制、错误处理 | `RequireRole`、`RequireOwnershipOrRole`、`KBAccess`（`rbac.go`、`kb_access.go`、`auth.go`） | 功能二权限控制与功能一接口鉴权直接复用 |
| **接口层** | `internal/handler/`<br/>`internal/handler/session/` | 参数校验、DTO 转换、调用 Service、SSE 响应写出、音频语音输入接口 | `KnowledgeHandler`、`FAQHandler`、`session.Handler`（`KnowledgeQA`、`AgentQA`、`TranscribeVoiceInput`） | 新增业务 Handler 遵循同等薄层模式，不写业务逻辑 |
| **接口层** | `internal/im/` · `internal/mcpserver/` | 9 种 IM 平台双向消息适配；内置 MCP Server 暴露检索/问答/入库/Wiki 工具 | `im.Service`、`mcpserver.Server` | 后续可将会议纪要/岗位问答无缝触达企微/飞书/钉钉 |
| **业务逻辑层** | `internal/application/service/` | 核心业务编排：知识库/文档/分块/FAQ/标签/Wiki/会话/租户/组织/审核/凭证/自动化 | `KnowledgeService`、`KnowledgeBaseService`、`SessionService`、`WikiPageService`、`DataSourceService`、`AutomationService` | **二次开发主战场**：新业务服务放此层并定义接口于 `internal/types/interfaces/` |
| **业务逻辑层** | `internal/application/access/` | 细粒度资源访问策略（KB 读写/检索/共享/转移/所有权判断） | `KBAccess`（`kb_search.go`、`kb_write.go`、`kb_shares.go`、`ownership.go`） | 功能二设计岗位与知识库权限时必须在此对齐 |
| **业务逻辑层** | `internal/router/task.go` | Asynq 6 池 Worker 装配、20+ 任务路由、重试退避、死信回调、后台并发治理 | `RunAsynqServer`、`AsynqTaskParams`、`asynqRetryDelayFunc` | 新增异步任务（会议纪要提取、知识审核后置任务）统一在此注册 |
| **AI 能力层** | `internal/models/` | 31+ 厂商统一模型运行时，抽象 Chat/Embedding/Rerank/VLM/ASR 与目录校验、并发限流 | `chat.Chat`、`embedding.Embedder`、`rerank.Reranker`、`vlm.VLM`、`asr.ASR`、`modelruntime.Resolve` | 两个新功能调用 LLM/ASR/Embedding/Rerank 均应通过 `ModelService` 复用此层 |
| **AI 能力层** | `internal/application/service/chat_pipeline/` | 插件化 RAG 流水线（历史、记忆、理解、并行检索、重排、合并、过滤、提示拼装、流式生成） | `EventManager`、`Plugin`、`PipelineBuilder`、`types.Pipeline` | 功能二增强权威优先/状态过滤/冲突提示的核心扩展点 |
| **AI 能力层** | `internal/agent/` | ReAct 推理引擎、工具注册表、Skills 渐进披露、上下文压缩、HITL 挂起/恢复、多 Agent 协作 | `AgentEngine`、`tools.ToolRegistry`、`skills.Manager`、`compaction.Compactor` | 可通过自定义 Agent + Tool/Skill 扩展会议检索与岗位标准问答 |
| **AI 能力层** | `internal/infrastructure/docparser/`<br/>`internal/infrastructure/chunker/` | 多引擎文档解析路由（Go `SimpleFormatReader` + DocReader gRPC/HTTP + MinerU + PaddleOCR + Anydoc）与文本切分 | `SimpleFormatReader`、`IsAudioFormat`、`DocumentReader` | 音频已内建识别并透传 `AudioData` 给 Go ASR，复杂文档可复用切分与源码定位 |
| **基础设施层** | `internal/container/container.go` | Uber `dig` 全局依赖注入容器，初始化 DB、Redis、检索注册表、对象存储、DocReader、Ollama、Neo4j、Langfuse | `BuildContainer`、`initDatabase`、`initRetrieveEngineRegistry`、`initFileService`、`initDocReaderClient` | 新增 Repository / Service / Handler / TaskHandler 均须在此 `Provide` |
| **基础设施层** | `internal/application/repository/` | GORM 业务表访问 + 9 种向量/全文检索引擎 + Neo4j 图谱仓储 | `RetrieveEngineRepository`、`pgRepository`、`KnowledgeRepository`、`ChunkRepository` | 新增业务表对应的 Repository 遵循相同接口分离规范 |
| **基础设施层** | `internal/types/` & `internal/types/interfaces/` | 领域实体模型（GORM 映射）、跨层接口契约、任务 Payload、内置模型配置 | `KnowledgeBase`、`Knowledge`、`Chunk`、`WikiPage`、`Session`、`Message`、`TenantMember`、`Organization` | 跨层解耦契约中心，严禁循环依赖 |
| **基础设施层** | `internal/database/migration.go`<br/>`migrations/` | 启动时自动数据库迁移（`golang-migrate`），支持 Postgres（`versioned/`）与 SQLite（`sqlite/`） | `RunMigrationsWithOptions`、`CachedMigrationVersion` | 新增业务表必须双轨编写规范的版本化 SQL 迁移脚本 |
| **基础设施层** | `internal/stream/` · `internal/event/` · `internal/tracing/` | SSE 流状态缓存与断线续传（Redis/Memory）、进程内事件总线、Langfuse/OTel 追踪 | `StreamManager`、`event.EventBus`、`langfuse.Manager` | 新增流式交互与 LLM 可观测性直接复用 |

### 3.3 模块依赖原则

- **单向依赖**：`handler/` → `types/interfaces` ← `application/service/` → `repository/` & `models/` & `infrastructure/`。
- **零具体实现直连**：Handler 不直接操作 `*gorm.DB`、Redis 或厂商 HTTP 客户端；所有具体实现仅在 `internal/container/` 汇聚。
- **跨层解耦靠接口**：核心服务与仓储均在 `internal/types/interfaces/` 定义接口，便于单测 Mock 与 Standard/Lite 驱动替换。

---

## 四、后端业务链路

### 4.1 同步 API 请求链路

1. **请求进入**：客户端请求 `POST/GET /api/v1/...` 经 `cmd/server/main.go` 启动的 Gin Engine，由 `internal/router/router.go` 分发。
2. **中间件管道**：依次经过 Recovery、Logger、CORS、Language、Auth（`internal/middleware/auth.go`，解析 JWT / `X-API-Key` / `Embed` Token 并注入 `Caller`、用户 ID、租户 ID、角色）、RBAC/KBAccess 守卫（`rbac.go`、`kb_access.go`）、ErrorHandler。
3. **Handler 适配**：`internal/handler/*` 绑定 JSON / Multipart 参数，执行轻量参数校验，提取 `c.Request.Context()` 中的租户与用户身份，调用 `interfaces.*Service`。
4. **Service 编排**：`internal/application/service/*` 执行业务规则检查（配额、权限、状态机、模型校验），必要时开启事务或调用外部能力（文件存储、模型、异步入队）。
5. **Repository 落库**：`internal/application/repository/*` 通过 GORM 操作 PostgreSQL/SQLite，所有查询强制附带 `tenant_id` 条件实现租户隔离，使用 `gorm.DeletedAt` 实现软删除。

### 4.2 异步任务链路（文档/音频入库与后处理）

标准版由 `internal/router/task.go` 驱动 **Asynq + Redis**（Lite 版由 `internal/application/repository/task_queue.go` / 内存队列替代）：

- **6 池容量隔离**：`CoreServer`（核心解析）、`PostProcessServer`（轻量扇出）、`EnrichmentServer`（摘要/问题生成/多模态/图谱）、`MaintenanceServer`（同步/清理/删除）、`SharedServer`（弹性借调池）、`WikiServer`（独立 Wiki 池，默认并发 8）。
- **任务创建**：Service（如 `KnowledgeService`）保存初始 `Knowledge` 记录（`ParseStatusPending`）并写入原始文件后，通过 `interfaces.TaskEnqueuer`（`asynq.Client`）序列化 JSON Payload（如 `TypeDocumentProcess`、`TypeFAQImport`、`TypeWikiIngest`、`TypeDataSourceSync`、`TypeMemoryExtract`）入队。
- **执行与中间件**：出队后依次经过 ① `asynqdl.MiddlewareWithCallback`（重试耗尽时写入 `task_dead_letters` 死信表，并回调 `newDeadLetterKnowledgeFailer` 将对应 `Knowledge.parse_status` 置为 `failed`）；② `asynqdl.RecoverMiddleware`；③ `backgroundTaskMiddleware`（标记后台任务以触发模型并发限流，保护在线问答）；④ `langfuse.AsynqMiddleware`（串联异步链路追踪）。
- **重试机制**：默认使用 Asynq 指数退避，针对 Wiki 锁冲突（`ErrWikiIngestConcurrent`）在 `asynqRetryDelayFunc` 覆写为固定 15s 重试；ASR 单次传输不做客户端重试（`internal/models/asr/protocol.go:retryPolicy`），由任务级重试统一兜底。

#### 时序图 1：文档 / 音频上传与异步入库处理链路

```mermaid
sequenceDiagram
    autonumber
    actor User as 用户 / 前端
    participant Router as Gin Router + RBAC/KBAccess
    participant H as KnowledgeHandler
    participant KS as KnowledgeService
    participant FS as FileService (存储)
    participant DB as PostgreSQL (GORM)
    participant Q as Redis + Asynq (6池)
    participant DP as docparser / DocReader
    participant ASR as ModelService (ASR/Embed/LLM)
    participant Ret as RetrieverRepo (PGVector/BM25)

    User->>Router: POST /api/v1/knowledge-bases/:id/knowledge/file
    Router->>H: 鉴权 + 租户/KB写权限校验通过
    H->>KS: CreateKnowledgeFromFile(ctx, kbID, file)
    KS->>KS: 校验扩展名/VLM/ASR前置条件(knowledge_process_config.go)
    KS->>FS: SaveFile() 写入原始文件
    KS->>DB: 插入 knowledges (parse_status=pending)
    KS->>Q: Enqueue(TypeDocumentProcess, payload)
    KS-->>User: 200 OK (返回 knowledge_id，异步处理)

    Q->>KS: CorePool 消费 ProcessDocument()
    KS->>DB: 更新 parse_status=processing
    KS->>DP: 解析文档 (SimpleFormatReader / gRPC DocReader / Anydoc)
    alt 音频文件 (mp3/wav/m4a/flac/ogg/aac)
        DP-->>KS: ReadResult{IsAudio: true, AudioData}
        KS->>ASR: GetASRModel() -> Transcribe(audioBytes)
        ASR-->>KS: TranscriptionResult{Text, Segments(Start,End)}
        KS->>KS: transcriptWithSegments() 生成带 SourceLocatorTime 的文本
    else PDF/Office/Markdown/图片
        DP-->>KS: ReadResult{MarkdownContent, SourceBlocks, Images}
    end
    KS->>KS: Chunker 分块 + 附着 SourceLocators
    KS->>DB: 批量写入 chunks 表
    KS->>ASR: Embedder 批量向量化
    KS->>Ret: BatchIndex() 写入向量与 BM25 索引
    KS->>DB: 更新 parse_status=finalizing (记录 pending_subtasks_count)
    KS->>Q: 扇出后处理任务 (摘要/问题生成/多模态图片/图谱/自动标签/Wiki)
    Q->>KS: EnrichmentPool / WikiPool 执行子任务
    KS->>DB: 全部子任务终态后原子更新 parse_status=completed
```

### 4.3 在线问答链路（RAG 流水线、Agent 与 SSE 流式响应）

- **入口**：`POST /api/v1/knowledge-chat/:session_id`（`Handler.KnowledgeQA`）与 `POST /api/v1/agent-chat/:session_id`（`Handler.AgentQA`），定义于 `internal/handler/session/qa.go` 与 `internal/router/routes_chat.go`。
- **SSE 与流式断线续传**：
  1. `Handler.setupSSEStream`（`qa.go:788`）创建本次请求的 `event.EventBus`、绑定 `StreamManager`（Redis/Memory）并持久化 `user` 消息与占位 `assistant` 消息；
  2. 后台 goroutine 执行 `sessionService.KnowledgeQA` 或 `sessionService.AgentQA`，将思考过程、工具调用、引用列表（`references`）、答案分片（`answer`）、完成信号（`complete`）持续发射到 `EventBus`；
  3. 订阅器一面把事件写入 `StreamManager`（支持刷新页面后通过 `Handler.ContinueStream` 续传），一面通过 Gin `c.SSEvent` / HTTP Chunked 流实时推回前端，并在结束时将完整回答、引用、`AgentSteps`、`TokenUsage` 落库到 `messages` 表。
- **RAG 流水线（`internal/application/service/chat_pipeline/` + `internal/types/chat_manage.go`）**：
  - 通过 `PipelineBuilder` 动态组装阶段，`rag_stream` 典型顺序为：
    `LOAD_HISTORY` →（可选 `MEMORY_RECALL`）→ `QUERY_UNDERSTAND`（查询改写/扩展/实体抽取）→ `CHUNK_SEARCH_PARALLEL`（多路并发检索：向量 + BM25 + FAQ 优先 + Wiki 加权 + 可选联网搜索）→ `CHUNK_RERANK`（Rerank 精排）→ `CHUNK_MERGE`（上下文合并与父子块扩展）→ `FILTER_TOP_K` → `DATA_ANALYSIS` → `INTO_CHAT_MESSAGE`（拼装提示词与引用编号）→ `CHAT_COMPLETION_STREAM`（流式调用 LLM）。
- **Agent ReAct 推理（`internal/agent/engine.go`）**：
  - `AgentEngine` 是无状态按轮次执行的 ReAct 引擎（由 `sessionService.AgentQA` 每轮重建历史与工具集）；
  - 核心循环 `think.go` → `act.go` → `observe.go` → `finalize.go`：向 LLM 暴露 `ToolRegistry` 中允许的工具（`search_knowledge`、`read_document`、`list_documents`、`wiki_search`、`query_knowledge_graph`、`data_analysis`、`web_search`、`mcp_tool`、`shell_exec`、`ask_user` 等）；
  - 当上下文接近模型窗口上限时由 `compaction.Compactor` 压缩历史并可写检查点；遇到需人工确认的操作或 `ask_user` 时通过 `suspend.go` / `resume.go`（HITL）挂起运行（`Message.RunState = awaiting_input`），待用户提交后恢复执行。

#### 时序图 2：RAG 问答 / Agent 推理与 SSE 流式返回链路

```mermaid
sequenceDiagram
    autonumber
    actor User as 浏览器 (Vue + fetch-event-source)
    participant H as session.Handler (qa.go)
    participant SM as StreamManager (Redis/Memory)
    participant EB as event.EventBus
    participant SS as SessionService
    participant Pipe as chat_pipeline / AgentEngine
    participant Ret as CompositeRetriever + Rerank
    participant Tools as ToolRegistry (KB/Wiki/MCP/Sandbox)
    participant LLM as ModelService (Chat LLM)
    participant DB as PostgreSQL

    User->>H: POST /api/v1/knowledge-chat/:sid 或 /agent-chat/:sid
    H->>DB: 校验 Session/Agent/KB 权限，保存 user 消息与占位 assistant 消息
    H->>SM: 初始化流会话，启动 SSE 响应头 (text/event-stream)
    H->>EB: 创建 EventBus 并订阅写出到 SSE + StreamManager

    par 异步执行问答/推理
        alt 快速问答模式 (KnowledgeQA)
            H->>SS: KnowledgeQA(ctx, qaReq, eventBus)
            SS->>Pipe: EventManager.Trigger 按序执行 Pipeline
            Pipe->>Pipe: LOAD_HISTORY -> QUERY_UNDERSTAND
            Pipe->>Ret: CHUNK_SEARCH_PARALLEL (Vector + BM25 + FAQ + Wiki)
            Ret-->>Pipe: 候选 Chunks + SourceLocators
            Pipe->>Ret: CHUNK_RERANK -> CHUNK_MERGE -> FILTER_TOP_K
            Pipe->>EB: Emit(references)
            Pipe->>LLM: CHAT_COMPLETION_STREAM
            loop Token 流
                LLM-->>Pipe: delta chunk
                Pipe->>EB: Emit(answer chunk)
            end
        else 智能体模式 (AgentQA)
            H->>SS: AgentQA(ctx, qaReq, eventBus)
            SS->>Pipe: AgentEngine.Execute() ReAct 循环
            loop Think -> Act -> Observe (最多 MaxIterations 轮)
                Pipe->>LLM: ChatStream (带 Tool Definitions)
                LLM-->>Pipe: thought / tool_calls
                Pipe->>EB: Emit(thinking / tool_call)
                opt 需要调用工具
                    Pipe->>Tools: 执行 search_knowledge / wiki_search / MCP / sandbox 等
                    Tools-->>Pipe: ToolResult (或触发 HITL Suspend)
                    Pipe->>EB: Emit(tool_result)
                end
            end
            Pipe->>EB: Emit(final answer & references)
        end
    and 实时流式推送与持久化
        EB->>SM: 追加事件帧 (支持 /continue-stream 断线续传)
        EB-->>User: SSE 事件流 (thought / tool / references / answer / complete)
    end

    H->>DB: 更新 assistant message (content, knowledge_references, agent_steps, usage, is_completed=true)
```

---

## 五、前端架构

### 5.1 技术栈与双入口组织

- **技术栈**（`frontend/package.json`）：Vue 3 + TypeScript + Vite + Vue Router + Pinia + TDesign Vue Next（`tdesign-vue-next`）+ `axios` + `@microsoft/fetch-event-source` + `marked`/`katex`/`mermaid`/`highlight.js` + `pdfjs-dist`/`docx-preview`/`@vue-office/pptx` + `@xterm/xterm` + `@novnc/novnc`。
- **双应用入口**：
  - **主 SPA**：`frontend/index.html` → `frontend/src/main.ts`（离线图标拦截守卫 → 主题/字体初始化 → 注册 TDesign/Pinia/i18n → 若本地存在 `weknora_token` 先调 `authStore.refreshFromAuthMe()` 校准权限能力 → 等待 `router.isReady()` 后挂载 `#app`）。
  - **嵌入式微件**：`frontend/embed.html` → `frontend/src/embed-main.ts`（用于 `/embed/:channelId`，认证头使用 `Embed <token>`，隔离主站登录态）。

### 5.2 前端架构图

```mermaid
flowchart TB
    subgraph Entry["应用入口"]
        MainEntry["主 SPA 入口<br/>index.html → src/main.ts"]
        EmbedEntry["嵌入组件入口<br/>embed.html → src/embed-main.ts"]
    end

    subgraph Shell["路由与布局壳"]
        Router["Vue Router<br/>src/router/index.ts<br/>(认证/初始化/角色/能力守卫)"]
        PlatformShell["主平台壳<br/>views/platform/index.vue<br/>+ components/menu.vue (侧边栏)<br/>+ Settings 弹窗容器"]
    end

    subgraph Views["业务视图域 (frontend/src/views/)"]
        V_KB["knowledge/<br/>知识库列表/文档/FAQ/Wiki/图谱"]
        V_Chat["chat/ · creatChat/<br/>流式对话/引用溯源/附件/语音"]
        V_Agent["agent/ · artifacts/ · automation/<br/>智能体/产物库/自动化"]
        V_Admin["organization/ · settings/ · toolbox/ · system/ · auth/<br/>组织/设置/工具箱/系统管理"]
    end

    subgraph StateComp["状态管理与通用能力"]
        Stores["Pinia Stores (src/stores/)<br/>auth · knowledge · settings · organization<br/>deploymentCapabilities · uploadQueue · sessionActivity · menu"]
        Comps["公共组件与组合式函数<br/>src/components/ · src/composables/ · src/i18n/"]
    end

    subgraph Transport["前后端通信层"]
        ApiLayer["领域 API 模块 (src/api/)<br/>knowledge-base · chat · agent · wiki · automation · model · auth ..."]
        AxiosReq["Axios 拦截器 (src/utils/request.ts)<br/>Bearer/Embed Token · X-Tenant-ID · Accept-Language · 自动刷新"]
        StreamWS["流式与实时通道<br/>fetch-event-source (SSE) · WebSocket (xterm/noVNC)"]
    end

    MainEntry --> Router --> PlatformShell --> Views
    EmbedEntry --> StreamWS & AxiosReq
    Views --> Stores & Comps & ApiLayer
    ApiLayer --> AxiosReq & StreamWS
    AxiosReq & StreamWS -->|"Vite 代理 /api /files /mcp → :8080"| BackendAPI["Go Backend :8080"]
```

### 5.3 核心机制要点

- **路由守卫（`frontend/src/router/index.ts`）**：所有主平台页面挂载在 `/platform`（`views/platform/index.vue`）子路由下，通过 `meta` 控制 `requiresAuth`、`requiresInit`、`requiresSystemAdmin` 与 `requiredCapability`（基于 `deploymentCapabilities` store 按 Standard/Lite 与部署配置动态门控功能）。设置中心（`/platform/settings`）由 `platform/index.vue` 挂载为全局弹窗（`SettingsRouteOutlet`）。
- **请求封装（`frontend/src/utils/request.ts`）**：统一 Axios 实例，自动附加 `Authorization: Bearer <token>`（不覆盖 Embed 页的 `Embed` 头）、`X-Tenant-ID`（支持多工作空间切换）、`Accept-Language`、`X-Request-ID`，并内置 401 共享刷新（`refreshAccessTokenShared`）与 `$httpStatus` 状态附着。
- **状态管理（`frontend/src/stores/`）**：核心包括 `auth.ts`（用户、角色 `hasRole('admin'|'owner')`、当前租户、Lite 标识）、`knowledge.ts`、`settings.ts`、`organization.ts`、`uploadQueue.ts`/`uploadTasks.ts`（上传队列与进度）、`deploymentCapabilities.ts`（服务端能力探测）、`sessionActivity.ts`。

### 5.4 新增独立业务页面需要修改的确切位置

参照现有独立业务页 `automationList`（`/platform/automations`）在源码中的真实接入点，二次开发新增一个独立页面（例如「会议纪要工作台」或「企业经验审核台」）需要触达以下位置：

1. **新建 API 模块**：`frontend/src/api/<domain>.ts`，复用 `@/utils/request`（流式接口复用 `fetch-event-source`）。
2. **新建 Pinia Store（按需）**：`frontend/src/stores/<domain>.ts`。
3. **新建页面视图**：`frontend/src/views/<domain>/<Page>.vue` 及专属子组件。
4. **注册路由**：`frontend/src/router/index.ts` 在 `/platform` 的 `children` 中添加子路由（配置 `name`、`component` 懒加载、`meta: { requiresInit: true, requiresAuth: true, requiredCapability?: ... }`）。
5. **注册左侧导航菜单**：`frontend/src/components/menu.vue` 添加导航项、路由高亮匹配与图标切换。
6. **补充多语言文案**：`frontend/src/i18n/locales/` 对应语言文件（如 `zh-CN`、`en-US`）中添加菜单和页面 key。
7. **可选助手联动**（若需全局助手识别当前页面）：`frontend/src/utils/assistantRouteTitle.ts`、`frontend/src/utils/assistantPageLink.ts`、`frontend/src/components/assistant/AssistantPanel.vue`。

---

## 六、数据库和数据模型

### 6.1 核心实体关系图（ER 图）

基于 `internal/types/*.go` 中的真实 GORM 模型（`user.go`、`tenant.go`、`tenant_member.go`、`organization.go`、`knowledgebase.go`、`knowledge.go`、`tag.go`、`chunk.go`、`wiki_page.go`、`session.go`、`message.go`、`custom_agent.go`、`model.go`）绘制：

```mermaid
erDiagram
    USERS ||--o{ TENANT_MEMBERS : "加入多个工作空间"
    TENANTS ||--o{ TENANT_MEMBERS : "拥有成员与角色(owner/admin/contributor/viewer)"
    USERS ||--o{ ORGANIZATIONS : "创建(owner_id)"
    ORGANIZATIONS ||--o{ ORGANIZATION_TENANT_MEMBERS : "包含参与租户(org_role)"
    TENANTS ||--o{ ORGANIZATION_TENANT_MEMBERS : "加入组织"
    ORGANIZATIONS ||--o{ KNOWLEDGE_BASE_SHARES : "接收共享"
    KNOWLEDGE_BASES ||--o{ KNOWLEDGE_BASE_SHARES : "共享到组织"

    TENANTS ||--o{ KNOWLEDGE_BASES : "拥有(tenant_id)"
    TENANTS ||--o{ MODELS : "配置模型(含10000内置)"
    TENANTS ||--o{ CUSTOM_AGENTS : "配置智能体"
    TENANTS ||--o{ SESSIONS : "归属会话"

    KNOWLEDGE_BASES ||--o{ KNOWLEDGES : "包含文档/音频/FAQ容器"
    KNOWLEDGE_BASES ||--o{ KNOWLEDGE_TAGS : "定义分类标签"
    KNOWLEDGE_BASES ||--o{ WIKI_PAGES : "生成维基页面"

    KNOWLEDGES ||--o{ CHUNKS : "切分为检索块"
    KNOWLEDGES ||--o{ KNOWLEDGE_TAG_RELATIONS : "多对多打标"
    KNOWLEDGE_TAGS ||--o{ KNOWLEDGE_TAG_RELATIONS : "关联文档"
    KNOWLEDGE_TAGS ||--o{ CHUNKS : "FAQ条目分类(tag_id)"
    CHUNKS ||--o{ CHUNK_REVISIONS : "历史修订快照"

    SESSIONS ||--o{ MESSAGES : "包含多轮消息"
    USERS ||--o{ SESSIONS : "拥有会话(user_id)"

    USERS {
        varchar id PK
        varchar username UK
        varchar email UK
        uint64 tenant_id
        bool is_system_admin
        bool can_access_all_tenants
    }
    TENANTS {
        uint64 id PK
        varchar name
        jsonb default_settings
        jsonb retrieval_config
        jsonb storage_engine_config
        int64 storage_quota
    }
    TENANT_MEMBERS {
        uint64 id PK
        varchar user_id FK
        uint64 tenant_id FK
        varchar role "owner/admin/contributor/viewer"
        varchar status "active/invited/suspended"
    }
    KNOWLEDGE_BASES {
        varchar id PK
        uint64 tenant_id FK
        varchar creator_id
        varchar type "document/faq/wiki"
        varchar embedding_model_id
        json asr_config
        json faq_config
        varchar vector_store_id
    }
    KNOWLEDGES {
        varchar id PK
        uint64 tenant_id
        varchar knowledge_base_id FK
        varchar type "file/url/manual/faq"
        varchar channel "web/api/feishu/..."
        varchar parse_status "pending/processing/finalizing/completed/failed"
        varchar enable_status
        varchar file_path
        json metadata "内部状态"
        json custom_metadata "用户自定义元数据"
    }
    CHUNKS {
        varchar id PK
        int64 seq_id UK
        uint64 tenant_id
        varchar knowledge_id FK
        varchar knowledge_base_id FK
        varchar tag_id
        text content
        int content_revision
        bool is_enabled
        varchar chunk_type
        json metadata "FAQ/生成问题等"
        json source_locators "页码/区域/音频起止毫秒"
    }
    WIKI_PAGES {
        varchar id PK
        uint64 tenant_id
        varchar knowledge_base_id FK
        varchar slug
        varchar page_type
        varchar status "draft/published/archived"
        json source_refs
        json chunk_refs
        int version
        varchar last_editor_id
    }
    SESSIONS {
        varchar id PK
        uint64 tenant_id FK
        varchar user_id
        varchar kind
        jsonb agent_config "last_request_state"
        varchar parent_session_id
    }
    MESSAGES {
        varchar id PK
        varchar session_id FK
        varchar role "user/assistant/system"
        text content
        json knowledge_references
        jsonb agent_steps
        jsonb attachments
        varchar run_state
        bool is_completed
    }
```

### 6.2 核心实体关系要点

- **用户 ↔ 工作空间（Tenant）是多对多关系**：`users.tenant_id` 记录默认主空间，`tenant_members` 记录每个 `(user_id, tenant_id)` 的角色（`owner`/`admin`/`contributor`/`viewer`）与状态（`active`/`invited`/`suspended`），实现空间内 RBAC。
- **跨空间共享靠 Organization**：`organizations` + `organization_tenant_members`（注意：源码注释明确已将组织成员粒度从 per-user 升级为 **per-tenant**，见 `internal/types/organization.go:110`）+ `knowledge_base_shares`，实现跨工作空间共享知识库。
- **知识库 → 知识 → 分块三级结构**：
  - `knowledge_bases` 区分 `document` / `faq` / `wiki` 三种 `type`，绑定固定的 `embedding_model_id` 与可选 `vector_store_id`、`asr_config`、`vlm_config`、`faq_config`。
  - `knowledges` 记录文件/URL/手工文档/FAQ 容器，具备**双元数据列**：`metadata`（内部解析状态）与 `custom_metadata`（用户自定义属性，且 `CustomMetadataText()` 会参与摘要和文档级上下文）。
  - `chunks` 是检索和向量索引的基本单元，具备 `is_enabled` 开关、`content_revision` 版本号、`last_editor_id`、`source_locators`（含 PDF 坐标或音频 `StartMs/EndMs`），历史版本保存在 `chunk_revisions`。
  - **注意**：`knowledges` 当前结构体中**没有独立的 `created_by` / `reviewer_id` / `approval_status` 列**（仅有 `KnowledgeBase.CreatorID`、`Chunk.LastEditorID`、`WikiPage.LastEditorID`）。
- **会话与消息**：`sessions` 归属 `(tenant_id, user_id)`；`messages` 持久保存 `knowledge_references`（引用溯源）、`agent_steps`（推理过程）、`attachments`（附件含音频转写）、`usage`（Token 消耗）。

### 6.3 数据库迁移机制与二次开发建表规范

- **迁移引擎**（`internal/database/migration.go`）：使用 `golang-migrate/migrate/v4`，应用启动时自动执行 `RunMigrationsWithOptions`。
  - PostgreSQL 读取 `migrations/versioned/`（当前已有 **139 组** `000000` ~ `000138` 的 `.up.sql` / `.down.sql`）。
  - SQLite 读取 `migrations/sqlite/`。
  - 支持脏状态检测与可选自动恢复（`AutoRecoverDirty`），并将版本缓存给系统信息接口。
- **新增业务数据必须遵循的规范**：
  1. **编号递增且双库同步**：新迁移脚本须在 `migrations/versioned/` 按序号递增（如 `000139_*.up.sql` / `.down.sql`），若项目仍需兼顾 Lite 版须同步补齐 `migrations/sqlite/`，且尽量使用幂等写法（`IF NOT EXISTS`）。
  2. **多租户隔离强制字段**：每张新业务表必须包含 `tenant_id BIGINT NOT NULL` 并建立联合索引（如 `(tenant_id, ...)`），禁止跨租户无条件查询。
  3. **主键、软删除与审计字段**：主业务表统一采用 `varchar(36)` UUID 主键，附带 `created_at`、`updated_at`、`deleted_at`（`gorm.DeletedAt` 软删除）以及业务所需的 `created_by`/`updated_by`。
  4. **低耦合外键策略**：参照 `sessions.parent_session_id` 与 `wiki_pages.source_refs` 的设计原则，新业务表关联 `knowledges.id` / `knowledge_bases.id` 时优先使用逻辑引用 + 索引，避免强级联外键误删历史业务审计记录。
  5. **扩展表优先于改核心表**：除极少数确需下沉到检索过滤的字段外，会议纪要、待办、风险、知识审核流记录应独立建表，不破坏原有核心表迁移稳定性。

---

## 七、AI 核心能力全景盘点

### 7.1 AI 能力模块图

```mermaid
flowchart TB
    subgraph IngestAI["内容理解与索引能力"]
        DocParse["文档解析<br/>docparser/ + docreader/"]
        AudioASR["音频转写 ASR<br/>models/asr/ + knowledge_process.go"]
        VLMImg["图片多模态 VLM/OCR<br/>models/vlm/ + image_multimodal.go"]
        Chunking["智能分块 + 位置溯源<br/>infrastructure/chunker/ + sourceloc/"]
        Embed["向量编码 Embedding<br/>models/embedding/"]
    end

    subgraph RetrievalAI["检索与知识组织能力"]
        VecSearch["向量检索 (pgvector/ES/Milvus/Qdrant等)<br/>repository/retriever/*"]
        BM25Search["BM25 全文检索 (ParadeDB/ES/FTS5)<br/>repository/retriever/*"]
        Hybrid["复合混合检索器 + RRF/融合<br/>service/retriever/composite.go<br/>knowledgebase_search_*.go"]
        Rerank["跨编码器重排 Rerank<br/>models/rerank/ + internal/reranking/"]
        WikiGraph["Wiki 自动构建 & Neo4j 知识图谱<br/>service/wiki_*.go · graph*.go"]
    end

    subgraph ReasoningAI["生成、推理与智能体能力"]
        RAG["插件化 RAG 流水线<br/>service/chat_pipeline/"]
        ChatLLM["统一对话模型运行时<br/>models/chat/ (31+ 厂商)"]
        Agent["ReAct Agent 引擎<br/>internal/agent/engine.go"]
        Tools["Tool Calling + Skills + MCP + Sandbox<br/>agent/tools/ · agent/skills/ · mcp/ · sandbox/"]
        Memory["跨会话长期记忆<br/>service/memory/"]
    end

    DocParse & AudioASR & VLMImg --> Chunking --> Embed --> VecSearch & BM25Search
    Chunking --> WikiGraph
    VecSearch & BM25Search --> Hybrid --> Rerank --> RAG
    WikiGraph --> RAG & Agent
    Rerank & Memory & ChatLLM --> RAG
    RAG & Tools & ChatLLM & Memory --> Agent
```

### 7.2 逐项 AI 能力源码核验表

| AI 能力 | 是否已存在 | 实际源码实现位置与核心接口/函数 | 能否被新业务复用及局限说明 |
|---|---|---|---|
| **文档解析** | **已存在** | `internal/infrastructure/docparser/`（`SimpleFormatReader`、`grpc_parser.go`、`http_parser.go`、`anydoc_reader.go`、`mineru_*`、`paddleocr_*`）；`docreader/parser/`（PDF/Docx/PPTX/Excel/XMind/EPUB/HTML/Web） | **可直接复用**。复杂文档走 `docreader` / `anydoc`，纯文本/MD/图片/音频在 Go 内直通。 |
| **音频转写（ASR）** | **已存在** | `internal/models/asr/asr.go`（`ASR` 接口、`Transcribe`、`TranscriptionResult`、`Segment`）；`protocol.go`（支持 `TranscriptionOpenAI` 与 `TranscriptionChatAudio` 双协议）；11+ 厂商支持 `ModelTypeASR`；3 处已接通：① 知识库音频入库 `knowledge_process.go:4348`；② 临时音频附件 `temporary_document_parse.go:176`；③ 语音输入 `POST /sessions/transcriptions`（`voice_input.go:46`） | **可直接复用核心转写接口**。**局限**：① `internal/models/asr/` 目前**无说话人分离（Speaker Diarization）**结构字段（`Segment` 仅有 `Start/End/Text`）；② 单次上传受厂商限制（如 OpenAI 25MB、部分 base64 协议 10MB，`wire_test.go`），**未发现内置长音频自动切片/FFmpeg 分段转写逻辑**（超长会议录音需二次开发切片或接入异步长语音接口）。 |
| **文档分块** | **已存在** | `internal/infrastructure/chunker/`；`internal/application/service/knowledge_source_locators.go`（`attachStructureBlocks`、`transcriptWithSegments`） | **可直接复用**。支持自定义 `chunk_size`/`chunk_overlap`/`split_markers`，保留标题面包屑（`Chunk.ContextHeader`）与精准原文定位（`SourceLocators`，含音频 `SourceLocatorTime`）。 |
| **Embedding** | **已存在** | `internal/models/embedding/embedder.go`（`Embedder` 接口）；`internal/application/service/model.go`（`GetEmbeddingModel`） | **可直接复用**。统一屏蔽远程/Ollama 差异，支持维度配置与批量编码。 |
| **向量检索** | **已存在** | `internal/application/repository/retriever/postgres/repository.go`（`pgRepository` + `pgvector` HNSW 自动建索引）及其他 8 种驱动；统一契约 `interfaces.RetrieveEngineRepository` | **可直接复用**。支持按 `KnowledgeBaseIDs`、`KnowledgeIDs`、`TagIDs` 过滤；**局限**：当前过滤条件不含自定义的审核状态或部门/岗位等扩展字段（需评估元数据过滤或 KB/Tag 映射）。 |
| **BM25 全文检索** | **已存在** | Postgres 通过 `paradedb.score` / `pgsearch.score` 实现（`postgres/repository.go:48`）；SQLite 通过 FTS5；ES/OpenSearch/Milvus 原生支持 | **可直接复用**，与向量检索通过 `CompositeRetriever`（`service/retriever/composite.go`）及 `knowledgebase_search_*.go` 做混合融合（含 RRF）。 |
| **Rerank** | **已存在** | `internal/models/rerank/reranker.go`（`Reranker` 接口）；`internal/reranking/`；`service/chat_pipeline/rerank.go`；`knowledgebase_search_rerank.go` | **可直接复用**。可对多路候选分块重排，并支持 FAQ 优先阈值（`faq_direct_answer_threshold`、`faq_score_boost`）。 |
| **RAG** | **已存在** | `internal/application/service/chat_pipeline/`（`EventManager`、`Plugin`）；`internal/application/service/session_knowledge_qa.go`（`KnowledgeQA`）；`internal/types/chat_manage.go`（`PipelineBuilder`） | **可直接复用并插件化扩展**。新增阶段或改写排序/过滤/冲突检测提示词可做成独立 Plugin 注册，侵入极低。 |
| **Agent** | **已存在** | `internal/agent/engine.go`（`AgentEngine`、`think.go`/`act.go`/`observe.go`/`finalize.go`/`suspend.go`/`resume.go`）；`internal/application/service/session_agent_qa.go`（`AgentQA`）；`internal/types/custom_agent.go` | **可直接复用**。支持自定义 `CustomAgent` 配置独立 System Prompt、绑定知识库范围、允许工具集、思考开关、温度与最大轮次。 |
| **Tool Calling** | **已存在** | `internal/agent/tools/`（`ToolRegistry`、`tool.go`、`allowed.go`、`definitions.go` 等 90+ 文件，含 `search_knowledge`、`read_document`、`wiki_*`、`data_analysis`、`mcp_tool`、`ask_user` 等） | **可直接扩展**。新业务（如查询会议待办、创建风险条目、检索正式制度）可注册为新 Tool 或 Skill，受现有 `execution_policy.go` 与审批机制管控。 |
| **Wiki 与知识图谱** | **已存在** | Wiki：`internal/types/wiki_page.go`、`internal/application/service/wiki_*.go`、`agent/tools/wiki_*.go`（含 `WikiPage.Status`: `draft/published/archived`、`SourceRefs`/`ChunkRefs`、版本修订、`wiki_lint.go` 冲突/缺陷巡检）；图谱：`internal/application/service/graph.go`、`graph_search.go`、`repository/retriever/neo4j/` | **高度可复用**。Wiki 特别适合作为企业制度与骨干经验的「结构化综述层」，且自带版本、作者、引用回溯与 `wiki_lint` 巡检；Neo4j 图谱适合表达「项目-客户-会议-责任人-风险」或「岗位-流程-制度」关系（但需启用 Neo4j profile）。 |

---

## 八、专项架构分析：两个二次开发需求

### 8.1 功能一：沟通/会议录音一键生成纪要、待办和风险

#### 关键技术问题逐项源码分析

1. **当前项目是否已有音频上传能力？**
   - **已存在（可复用，但偏通用文件/对话场景）**。
   - 知识库文件上传接口支持 `mp3/wav/m4a/flac/ogg/aac`（`internal/infrastructure/docparser/builtin_converter.go:28`），文件通过 `FileService` 存入对象存储并在 `knowledges` 建行。
   - 对话侧也有语音输入（`POST /api/v1/sessions/transcriptions`，限 25MB，`voice_input.go:23`）和临时文档附件（`temporary_document_parse.go:176`）。
   - **缺口**：缺乏面向会议业务场景的表单上传接口（同时提交会议标题、时间、参会人、项目/客户/部门归档标签、以及「录音文件 or 粘贴转写文本」二选一输入）。

2. **是否已有 ASR 音频转写能力？**
   - **已存在（`internal/models/asr/asr.go`）**。支持 OpenAI Transcriptions 与 Chat Audio 两种协议，覆盖 11+ 厂商，返回 `TranscriptionResult{Text, Segments[]{Start, End, Text}, Duration}`。
   - **必须注意的两个现实缺口**：
     - **长音频体积限制**：OpenAI 等厂商限制单次 25MB（部分厂商 base64 限制 10MB），1 小时会议录音（尤其 WAV）极易超限。当前源码**未发现内置长音频自动切分（如 FFmpeg 分片 + 合并时间戳）**，也**未发现异步轮询式云厂商长语音转写驱动**（如腾讯云录音文件识别异步接口）——需列为**必须新开发/扩展**项。
     - **无说话人分离（Speaker Diarization）**：`asr.Segment` 当前不含 `Speaker` 字段，若要准确识别「谁承诺了什么待办」，需在 ASR 层扩展可选 `Speaker` 字段（对接支持 diarization 的服务）或在转写后通过参会人名单 + LLM 辅助归因。

3. **能否直接复用现有文档解析服务（`docreader` / `docparser`）？**
   - **部分复用且无需改动 Python `docreader/`**：
     - 音频流转本就不经过 Python `docreader/`（由 Go `SimpleFormatReader.audioToResult` 直接返回 `AudioData`）；
     - 会议纪要生成后的 Markdown 文档沉淀入库时，可**直接复用** `KnowledgeService` 的文档创建/Markdown 入库、分块、向量化、摘要与索引流水线（`knowledge_process.go` + `chunker/` + `transcriptWithSegments`）。

4. **会议纪要生成应该放在哪一层？**
   - 应放在**业务逻辑层独立领域服务**：新建 `internal/application/service/meeting_service.go`（接口定义在 `internal/types/interfaces/meeting.go`），并通过 **Asynq 异步任务**（新建任务类型如 `TypeMeetingProcess`，运行于 `EnrichmentServer` 或独立池）执行「转写 → 结构化抽取 → 写业务表 → 沉淀知识库」流水线。
   - 原因：录音转写 + 长文本 LLM 结构化抽取耗时数十秒至数分钟，不可阻塞 HTTP 请求；放在 Service 层可同时被 Web API、Agent Tool、IM 机器人、定时自动化复用。

5. **是否需要独立业务数据表？待办事项是否应该与会议记录建立关联？**
   - **必须新建独立业务表**，不能只靠 `knowledges` 一张表硬塞 JSON：
     - 原因：待办（责任人、截止时间、完成状态、逾期提醒）、风险（等级、缓解措施、关闭状态）、争议点（待确认状态）都具有独立的查询、筛选、状态流转与看板统计需求，放入 `knowledges.custom_metadata` 无法做高效条件检索、更新和权限追踪。
   - **建议的领域表组（均含 `tenant_id`、`deleted_at`）**：
     - `meetings`：会议主表（标题、会议时间、来源类型 `audio/transcript`、原始音频 `file_path`、原始转写文本/带时间戳 segments JSON、归档维度 `project_id/customer_name/department_name`、处理状态、关联沉淀的 `knowledge_base_id` 与 `knowledge_id`、摘要与结论字段、创建人）。
     - `meeting_action_items`（待办表）：外键/逻辑关联 `meeting_id`，含待办描述、`assignee_user_id`（可空）、`assignee_name`（原文姓名）、`assignee_status`（`confirmed/unassigned/ambiguous`）、`due_date`（可空）、`due_date_raw`（原文时间表述如「下周五」）、`status`（`open/in_progress/done/cancelled`）、证据定位（`source_segment_index`、`start_ms`、`end_ms`、`quote`）。
     - `meeting_risks`（风险与争议点表）：关联 `meeting_id`，区分 `kind`（`risk` / `dispute` / `open_question`）、风险描述、严重级别、影响面、应对建议、确认状态、证据时间戳引用。

6. **如何实现责任人和截止时间的结构化提取？如何处理录音中没有明确说明的情况？**
   - **结构化提取方案**：
     - 在 `MeetingService` 中调用现有 `ModelService.GetChatModel`，通过**严格 JSON Schema 提示词**（优先结合模型 Structured Output / Function Calling + `internal/agent/tools/json_repair.go` 容错修复 + Go struct 强校验 + 失败单次纠正重试）一次性或分步抽取：基本信息、核心讨论、结论、待办数组、风险数组、争议点数组。
     - 传入上下文辅助锚点：**会议基准日期**（将「下周三」「本月底」换算为绝对日期 `ISO-8601`，同时保留 `due_date_raw` 原文）与**参会人/工作空间成员列表**（辅助将口语称呼「老王/张总」匹配到真实 `user_id`）。
   - **缺失与模糊情况处理（绝不幻觉编造）**：
     - Prompt 明确规定：若录音中未提及明确责任人或截止时间，对应字段**必须返回 `null` / 空字符串**，并在 `assignee_status = "unassigned"` 或 `due_date_status = "unspecified"` 中显式标记；
     - 若存在多人可能或时间模糊（如「尽快」「下阶段」），保留原文到 `raw` 字段，标记为 `ambiguous`，并自动将该缺口作为一条「待确认事项」暴露在前端审阅界面，引导会议组织者一键补全后再同步至任务看板/知识库。

7. **如何将会议纪要、待办、风险关联到现有知识库？如何保证追溯到原始录音或转写文本？**
   - **沉淀到知识库（打通现有 RAG）**：
     - 纪要生成（或用户审核确认）后，由 `MeetingService` 将结构化会议纪要 + 结论 + 待办清单 + 风险清单渲染为规范 Markdown 文档，调用现有 `KnowledgeService`（手工/Markdown 文档入库路径）写入目标归档知识库，并将 `project`/`customer`/`department`/`meeting_id`/`meeting_date` 写入 `Knowledge.CustomMetadata` 与 `KnowledgeTag`；同时双向记录 `meetings.knowledge_id` ↔ `knowledges.custom_metadata.meeting_id`。
     - 同步支持将**原始带时间戳转写文本**作为同一知识库或关联附件/独立子文档入库，沿用 `knowledge_source_locators.go` 的 `transcriptWithSegments` 为每个分块自动附着 `SourceLocator{Type: SourceLocatorTime, StartMs, EndMs}`。
   - **全链路溯源设计**：
     - 原始录音永久保留在 `FileService`（`meetings.audio_file_path`），不随转写丢弃；
     - 每条待办、风险、结论在抽取时要求大模型输出原文片段索引（`segment_ids`），系统据此反查 `StartMs ~ EndMs` 落库；
     - 前端点击任意待办/风险或问答引用时，既能定位到转写原文高亮句，又能直接定位音频播放器跳转至 `StartMs` 播放原声复核。

#### 流程图：功能一（会议录音 → 纪要/待办/风险 → 知识库沉淀与溯源）

```mermaid
flowchart TD
    Start["用户输入入口<br/>① 上传会议录音(mp3/wav/m4a...) 或 ② 粘贴转写文本<br/>+ 填写项目/客户/部门/会议日期/参会人"] --> API["新增接口 POST /api/v1/meetings<br/>MeetingHandler (复用 Auth + RBAC)"]
    API --> SaveRaw["保存原始录音到 FileService<br/>写入 meetings 表 (status=pending)"]
    SaveRaw --> Enqueue["入队 Asynq 异步任务<br/>TypeMeetingProcess"]

    Enqueue --> CheckType{"输入类型?"}
    CheckType -->|"录音文件"| AudioSplit{"文件是否超厂商单次上限<br/>(如 25MB)?"}
    AudioSplit -->|"是 (需新建能力)"| ChunkAudio["音频分片预处理<br/>按静音/时长切片并记录偏移毫秒"]
    AudioSplit -->|"否 (复用现有)"| CallASR["调用 ModelService.GetASRModel()<br/>asrModel.Transcribe()"]
    ChunkAudio --> CallASR
    CallASR --> MergeSeg["汇总带时间戳转写文本<br/>Segments(StartMs, EndMs, Text)"]

    CheckType -->|"粘贴文本"| ParseText["标准化段落并生成段落序号"] --> MergeSeg

    MergeSeg --> ExtractLLM["调用 ModelService.GetChatModel()<br/>基于会议基准日期 + 参会人名单<br/>结构化抽取 JSON (Schema校验+容错修复)"]
    ExtractLLM --> GuardNull["缺失/模糊字段兜底校验<br/>无明确责任人 -> unassigned (绝不编造)<br/>模糊截止时间 -> 保留 raw + 标为待确认"]

    GuardNull --> SaveBiz["事务写入业务表<br/>更新 meetings 纪要/结论<br/>写入 meeting_action_items (待办+时间戳)<br/>写入 meeting_risks (风险/争议+时间戳)"]
    SaveBiz --> ReviewGate{"自动归档 或 人工确认?"}
    ReviewGate -->|"用户工作台编辑确认"| SyncKB["渲染标准 Markdown 纪要<br/>调用现有 KnowledgeService 写入目标知识库"]
    ReviewGate -->|"自动沉淀"| SyncKB

    SyncKB --> MetaTag["写入 Knowledge.CustomMetadata<br/>(project/customer/department/meeting_id)<br/>打上 KnowledgeTag + 关联原始录音路径"]
    MetaTag --> ExistingRAG["复用既有入库管道<br/>分块 + SourceLocatorTime + Embedding + 向量/BM25索引"]
    ExistingRAG --> Searchable["自然语言检索问答<br/>点击引用 -> 纪要段落 -> 原始转写 -> 原声时间戳回放"]
```

---

### 8.2 功能二：企业岗位标准问答和核心经验沉淀

#### 关键技术问题逐项源码分析

1. **现有知识库是否能够直接支持这个需求？是否已有 FAQ 知识库？能否利用 Wiki 和知识图谱？**
   - **底座已具备 70% 核心能力，但缺少企业知识治理（审批流、权威分级、冲突裁决、岗位级细粒度授权）**：
     - **文档库（`KnowledgeBaseTypeDocument`）**：已支持 PDF/Word/Markdown 制度与 SOP 入库、目录结构（`Knowledge.FolderPath`）、分块编辑与版本回滚（`ChunkRevision`）、原文位置溯源（`SourceLocators`）。
     - **FAQ 知识库（`KnowledgeBaseTypeFAQ`）**：**已原生存在**（`internal/types/knowledgebase.go:34`、`internal/types/faq.go`、`internal/application/service/knowledge_faq.go`），支持标准问、相似问、否定问、多答案策略、批量导入与 `faq_direct_answer_threshold` 高置信直出——非常适合沉淀「高频审批规则与岗位标准问答」。
     - **Wiki 知识库（`KnowledgeBaseTypeWiki`）**：**已原生存在**（`internal/types/wiki_page.go`、`service/wiki_*.go`），内置 `Status`（`draft/published/archived`）、多版本历史（`Version`/`LastEditSource`/`LastEditorID`）、`SourceRefs`/`ChunkRefs` 溯源与 `wiki_lint.go`（页面质量/冲突巡检）——非常适合把零散的骨干经验提炼成结构化「岗位操作手册/避坑专题」。
     - **知识图谱（Neo4j）**：**已原生存在**（`service/graph.go`、`graph_search.go`、`repository/retriever/neo4j/`），可用于关联「岗位 → SOP → 审批节点 → 常见踩坑」，但需部署时开启 Neo4j profile，MVP 阶段可作为可选增强。

2. **如何实现部门、岗位、项目和客户维度的知识分类？**
   - WeKnora 当前具备**三级原生分类能力**：
     1. **工作空间（Tenant） / 知识库（KnowledgeBase）**：适合做一级硬隔离（例如「公司正式制度库」「研发岗位 SOP 与经验库」「客户交付案例库」）。
     2. **知识库内目录（`Knowledge.FolderPath`）**：适合承载树状结构（如 `部门/岗位/`）。
     3. **标签（`KnowledgeTag` + `KnowledgeTagRelation`）与 `Knowledge.CustomMetadata`**：适合做多维交叉属性（部门 `dept`、岗位 `role`、项目 `project`、客户 `customer`）。
   - **推荐设计**：采用「**分类字典表（新建）+ `CustomMetadata` 规范化键 + 命名空间 `KnowledgeTag` 映射**」组合方案：
     - 新建轻量维度字典表（部门、岗位、项目、客户），避免自由输入导致标签拼写混乱；
     - 知识入库/提交时将四维编码同时写入独立治理表与 `Knowledge.CustomMetadata`，并在对应知识库自动同步标准标签（如 `dept:研发`、`role:后端工程师`、`project:P001`），直接复用现有检索器已支持的 `TagIDs` 过滤（`internal/handler/session/qa.go:72`）。

3. **如何设计岗位与知识库之间的权限关系？**
   - **源码现状核验**：
     - 空间内 `TenantRole` 仅有 4 级（`owner/admin/contributor/viewer`，`tenant_member.go:20`），属于**功能角色**，不能直接表达「销售岗可看销售话术库但不可看财务薪酬库」；
     - 跨空间 `Organization` + `KnowledgeBaseShare` 现已改为 **per-tenant 粒度**（`organization.go:110`），也不适合作为空间内的岗位矩阵；
     - 但源码已有统一的 KB 权限入口 `internal/application/access/`（`kb_search.go`、`kb_write.go`、`knowledgebase.go`）和中间件 `internal/middleware/kb_access.go`。
   - **推荐扩展方案（低耦合）**：
     - 在工作空间内新建**企业岗位/部门组与知识库授权表**：`enterprise_positions`（岗位/部门）、`user_positions`（员工-岗位映射）、`position_kb_grants`（岗位 ↔ 知识库权限：`read`/`ask`/`contribute`/`review`/`manage`）。
     - 在 `internal/application/access/` 中**扩展钩子**（保持原有 `owner/admin` 权限不变，仅在启用岗位权限策略时叠加求交集），使检索范围解析（`session_knowledge_qa.go:resolveKnowledgeBases`）与知识库列表接口自动按员工所属岗位过滤可见知识库，从根源防止越权召回。

4. **如何区分正式制度和员工经验？如何避免未经审核的员工经验直接成为企业标准答案？**
   - **核心原则：物理隔离或强状态门禁，绝不让未审核经验进入标准答案索引！**
   - **知识分层模型**（新建治理扩展表 `knowledge_governance`，1:1 关联 `knowledges.id` 或 `chunks.id`）：
     - `authority_level`（权威等级）：
       - `L1_POLICY`（正式制度 / 审批红线，最高权重）
       - `L2_SOP`（岗位标准 SOP / 官方 FAQ，高权重）
       - `L3_VERIFIED_EXP`（经审核通过的骨干经验 / 踩坑记录，参考权重）
       - `L4_DRAFT_EXP`（待审/草稿经验，**禁止进入默认问答索引**）
     - `review_status`（审核状态）：`draft` → `pending_review` → `approved` → `deprecated` / `rejected`。
   - **如何物理阻断未审核经验污染标准答案（复用 WeKnora 原生机制）**：
     - 员工提交经验时，先进入 `pending_review` 状态，写入治理表并把对应 `Knowledge.EnableStatus` 置为禁用（或对应 `Chunk.IsEnabled = false`，亦或暂存在独立「待审经验草稿区」，**审核通过前不触发向量索引 / 不置 `IsEnabled=true`**）；
     - 只有具备审核权限的岗位负责人/管理员审批通过后，才将 `review_status` 置为 `approved`、`IsEnabled = true` 并触发向量与 BM25 索引；
     - 对话回答时，在 `chat_pipeline` 扩展插件中把每条检索结果的 `authority_level` 注入上下文模板，要求 LLM 在回答中显式区分：**【正式制度/标准要求】** 与 **【骨干实战经验参考】**。

5. **如何给知识增加来源、创建人、审核人和更新时间？如何实现知识审核、更新和废弃？**
   - **源码核验**：`Knowledge` 表目前无 `created_by`、`reviewer_id`、`approved_at`、`effective_from`、`expires_at` 字段。
   - **推荐实现**：通过新建 `knowledge_governance` + `knowledge_review_logs` 两张表承载完整生命周期：
     - 字段涵盖：`source_type`（制度发文/会议沉淀/员工提报/外部同步）、`source_ref`（文号或 `meeting_id`）、`creator_id`、`owner_position_id`、`reviewer_id`、`reviewed_at`、`effective_at`、`expires_at`、`supersedes_knowledge_id`（替代的旧版知识 ID）、`status`（`draft/pending_review/approved/deprecated`）。
     - **更新与废弃流转**：
       - 制度修订时采用「新版本审核通过 → 自动将旧版 `supersedes_knowledge_id` 标记 `deprecated` 并调用现有禁用/删索引逻辑下线旧向量」，历史记录与 `ChunkRevision` 完整留存可查；
       - 结合现有 `internal/automation/` 或定时任务扫描临近 `expires_at` 的知识，向责任人发复审提醒。

6. **如何处理相互冲突的知识？**
   - **双阶段防冲突机制（入库检测 + 问答裁决）**：
     - **入库/审核前自动冲突检测**（复用现有检索 + LLM）：新提交经验或制度在进入 `pending_review` 时，异步用其内容调用现有 `CompositeRetriever` 检索同知识库/同岗位 Top-K 既有已发布知识，由 LLM 比对是否存在条款矛盾或口径冲突（类似 `wiki_lint.go` 思路），将冲突报告附在审核单上，交由审核人决定「覆盖旧版」「补充适用条件」还是「驳回」。
     - **问答时权威优先与透明披露**（扩展 `chat_pipeline`）：在重排后新增轻量化插件，依据 `authority_level`（`L1_POLICY > L2_SOP > L3_VERIFIED_EXP`）与 `updated_at` 对召回结果加权标注；并在 System Prompt（复用 WeKnora 现有冲突处理提示风格）中明确指令：若正式制度与员工经验冲突，**必须以正式制度为准**并指出差异及各自生效时间/来源，严禁自行捏造折中结论。

7. **如何利用现有 RAG 实现精准检索和引用溯源？**
   - 完整复用现有能力：
     - **高精度召回**：FAQ 优先命中（`knowledgebase_search_faq.go`）+ 向量 + BM25 混合检索（`CompositeRetriever`）+ AI 生成问题增强（`TypeQuestionGeneration`）+ Rerank 精排（`CHUNK_RERANK`）；
     - **维度过滤**：结合员工岗位权限解析出的 `KnowledgeBaseIDs` + 四维分类映射的 `TagIDs` 下推到检索层；
     - **精准溯源**：沿用 `Message.KnowledgeReferences`、`Chunk.SourceLocators`（PDF 页码区域、Office 段落、Markdown 位置、音频时间戳）以及 `WikiPage.ChunkRefs`，前端在引用卡片中一并展示「权威等级徽章、来源、审核人、生效/更新时间」。

#### 数据流转图：功能二（企业岗位标准问答与核心经验沉淀）

```mermaid
flowchart TD
    subgraph Sources["多来源知识输入"]
        S1["正式制度 / 岗位 SOP / 审批规则<br/>(管理员或合规部门上传)"]
        S2["骨干员工经验 / 踩坑记录<br/>(员工提报或从功能一会议沉淀)"]
        S3["高频标准问答 FAQ<br/>(批量导入或客服/管理维护)"]
    end

    subgraph Classify["四维分类与元数据绑定"]
        Dim["挂载部门 / 岗位 / 项目 / 客户字典<br/>写入 knowledge_governance + CustomMetadata + Tag"]
    end

    subgraph ReviewFlow["审核、冲突检测与生命周期治理 (新建核心层)"]
        Conflict["入库前异步冲突检测<br/>复用 CompositeRetriever 检索既有知识 + LLM 比对"]
        Gate{"审核审批流<br/>(草稿 -> 待审 -> 审核人裁决)"}
        Reject["驳回 / 退回修改<br/>保留草稿，不进入问答索引"]
        Approve["审核通过 (approved)<br/>记录 reviewer_id / reviewed_at / authority_level"]
        Deprecate["版本替代 / 过期废弃 (deprecated)<br/>禁用旧 Knowledge/Chunk 并移出检索索引"]
    end

    subgraph ExistingIndex["复用 WeKnora 现有知识库底座"]
        DocKB["文档库 (document) + ChunkRevision"]
        FAQKB["FAQ 知识库 (faq) + 优先直出"]
        WikiKB["Wiki 知识库 (wiki) + wiki_lint"]
        Idx["Embedding + 向量/BM25 混合索引"]
    end

    subgraph QAFlow["岗位授权问答与引用溯源"]
        Emp["员工自然语言提问"] --> PosAuth["岗位权限解析<br/>(扩展 application/access)<br/>按员工岗位收敛可见 KB 范围"]
        PosAuth --> RAG["复用 chat_pipeline + 权威分层插件<br/>仅召回 approved & enabled 知识<br/>L1正式制度 > L2 SOP > L3经验"]
        RAG --> RerankLLM["Rerank 精排 + 冲突裁决提示词 + LLM 流式生成"]
        RerankLLM --> Output["输出分层回答 (正式标准 + 经验提示)<br/>附带原文引用溯源 + 权威等级/审核人/更新时间"]
    end

    S1 & S2 & S3 --> Dim --> Conflict --> Gate
    Gate -->|"未通过"| Reject
    Gate -->|"通过"| Approve
    Approve -->|"若有旧版"| Deprecate
    Approve --> DocKB & FAQKB & WikiKB --> Idx
    Idx --> RAG
```

---

## 九、二次开发架构设计

### 9.1 十大架构接入核心决策

1. **哪些现有模块可以直接复用？**
   - 认证与多租户中间件（`internal/middleware/auth.go`、`rbac.go`）、`FileService` 对象存储、`ModelService`（Chat/Embedding/Rerank/VLM/ASR 全套）、`KnowledgeService` 入库与分块流水线、`KnowledgeBaseTypeFAQ`、`WikiPageService`、`CompositeRetriever` 混合检索与 Rerank、`chat_pipeline`、`AgentEngine`、Asynq 6 池异步框架、Langfuse 追踪、前端 `request.ts` / Pinia `auth` / 聊天与引用展示组件。
2. **哪些模块需要扩展？**
   - `internal/models/asr/`（按需扩展长音频切片/异步长语音协议与可选 `Speaker` 字段）；
   - `internal/application/access/` 与 `session_knowledge_qa.go`（叠加岗位级 KB 授权过滤钩子）；
   - `internal/application/service/chat_pipeline/`（新增「治理状态过滤 + 权威等级加权与冲突标注」Plugin，不改动原有检索与生成主流程）；
   - `internal/router/router.go` 与 `task.go`（注册新领域路由与新异步任务 Handler）；
   - `internal/container/container.go`（`Provide` 新模块实例）；
   - `frontend/src/router/index.ts`、`components/menu.vue`、`i18n/`（挂载新页面入口与引用元数据展示）。
3. **哪些功能需要新建？**
   - **功能一**：`meeting` 领域全栈模块（会议/待办/风险实体、Repository、Service、结构化抽取 Prompt 与容错校验、长音频预处理、Asynq 任务、REST Handler、前端会议纪要与待办/风险工作台）。
   - **功能二**：`governance` / `enterprise_org` 领域全栈模块（四维分类字典、岗位与 KB 授权矩阵、知识权威分级与审核工作流、入库冲突检测任务、过期复审提醒、前端经验提报与审批台/岗位权限管理页）。
4. **是否需要新增数据库表？**
   - **是，采用独立新增表策略**（按 `migrations/versioned/000139+` 及 `migrations/sqlite/` 规范追加），不破坏原有核心表：
     - 共享基础维度表：`enterprise_dimensions`（或分建 `enterprise_departments`、`enterprise_positions`、`enterprise_projects`、`enterprise_customers`）、`user_positions`、`position_kb_grants`。
     - 功能一表：`meetings`、`meeting_action_items`、`meeting_risks`。
     - 功能二表：`knowledge_governance`、`knowledge_review_logs`、`knowledge_conflict_reports`。
5. **是否需要新增 API？**
   - **是**，在 `/api/v1` 下新增独立前缀路由文件：
     - `internal/router/routes_meeting.go`：`/api/v1/meetings/*`（上传/粘贴创建、查询状态与详情、编辑确认纪要、待办 CRUD/状态变更、风险 CRUD、一键归档到知识库）。
     - `internal/router/routes_governance.go`：`/api/v1/governance/*`（四维分类管理、岗位与 KB 权限配置、经验提交、待审列表、审核通过/驳回/废弃、冲突报告查看）。
6. **是否需要新增前端页面？**
   - **是**，新增独立业务视图并挂载到 `/platform` 侧边栏：
     - `frontend/src/views/meeting/`（会议列表、录音上传/转写粘贴、纪要/待办/风险分栏审阅与音频时间戳联动播放、待办看板）；
     - `frontend/src/views/governance/`（岗位知识审核中心、经验提报表单、版本/冲突对比、部门/岗位权限配置）；
     - 轻度增强现有聊天引用卡片组件，展示权威等级、审核人与生效时间。
7. **是否需要新增 Agent 或 Skills？**
   - **建议作为二期增强（复用 `CustomAgent` + `agent/tools/`）**：
     - 预置两个企业智能体配置（无需改 Agent 引擎）：「会议助理 Agent」与「企业岗位标准问答 Agent」；
     - 注册 2~3 个轻量只读 Tool（如 `query_meeting_actions`、`query_meeting_risks`、`search_official_policy`），让员工可以在对话中直接问「某项目还有哪些逾期未关闭的高风险待办？」并与知识库联动分析。
8. **是否需要新增异步任务？**
   - **是**，在 `internal/types/task.go` 与 `internal/router/task.go` 新增 3 类任务，复用到现有 Asynq 池：
     - `TypeMeetingProcess`（音频切片/ASR 转写/LLM 结构化提取/自动沉淀，走 `EnrichmentPool` 或 `CorePool`）；
     - `TypeKnowledgeConflictCheck`（新知识提交审核前的相似召回与冲突检测，走 `EnrichmentPool`）；
     - `TypeGovernanceExpiryCheck`（定期巡检临期/过期制度并通知责任人，可结合 `internal/automation/`）。
9. **如何保证两个新功能与原有知识库打通？**
   - **统一沉淀到原生 `knowledges` + `chunks`**：会议纪要与审核通过的经验/制度最终都成为标准 `Knowledge` 对象，共享同一套分块、Embedding、混合检索、Rerank、Wiki 汇总与 RAG 引用链路；
   - **共享四维分类体系**：功能一归档的项目/客户/部门，与功能二的部门/岗位/项目/客户共用同一套维度字典 + `Knowledge.CustomMetadata` + `KnowledgeTag`，实现「会议中踩的坑 → 一键提报为员工经验 → 审核通过升级为岗位标准经验」的闭环打通。
10. **如何避免重复开发现有能力？**
    - **三条架构红线**：① 绝不自建第二套文件存储、模型 HTTP 客户端或向量检索引擎；② 绝不复制重写 RAG 检索与 SSE 推流逻辑，全部通过 `chat_pipeline.Plugin` 与 `SessionService` 复用；③ 绝不绕过 `KnowledgeService` 直接向 `pgvector` 写向量，所有知识沉淀统一经 `KnowledgeService` 走完标准生命周期。

### 9.2 现有模块复用清单（两个新功能对照）

| 现有源码模块 | 复用程度 | 功能一（会议纪要/待办/风险）复用点 | 功能二（岗位问答/经验沉淀）复用点 |
|---|---|---|---|
| `internal/models/asr/` | 直接复用 + 轻扩展 | 音频转文本、获取时间戳 `Segments` | 语音提问辅助（可选） |
| `internal/models/chat/` & `ModelService` | 直接复用 | 结构化抽取纪要/待办/风险 | 冲突比对、答案生成 |
| `internal/models/embedding/` & `rerank/` | 直接复用 | 纪要入库向量化与检索精排 | 制度/SOP/FAQ/经验向量化与精排 |
| `internal/application/service/file/` | 直接复用 | 存储原始会议录音文件 | 存储制度附件与经验截图 |
| `internal/application/service/knowledge*.go` | 直接复用 | 纪要 Markdown 沉淀入库与重建索引 | 制度/经验文档入库、启用/禁用控制 |
| `internal/application/service/knowledge_source_locators.go` | 直接复用 | `transcriptWithSegments` 绑定音频时间戳 `SourceLocatorTime` | 文档页码/段落原文定位 |
| `internal/application/service/knowledge_faq.go` | 直接复用 | — | 岗位高频标准问答与审批规则直出 |
| `internal/application/service/wiki_*.go` | 直接复用 | 项目级会议综述 Wiki（二期） | 岗位经验专题聚合、版本历史与 `wiki_lint` |
| `internal/application/service/retriever/` & `chat_pipeline/` | 复用 + 插件扩展 | 会议知识自然语言检索 | 混合检索 + 新增权威分级与状态过滤 Plugin |
| `internal/router/task.go`（Asynq 6 池） | 复用 + 注册新任务 | 异步转写与结构化提取、死信监控 | 异步冲突检测与审核后置索引 |
| `internal/middleware/` & `application/access/` | 复用 + 策略扩展 | 租户隔离、登录鉴权、RBAC | 叠加岗位-知识库权限门禁 |
| `frontend/src/utils/request.ts` & `stores/auth.ts` | 直接复用 | 统一鉴权、空间切换、错误处理 | 统一鉴权、角色与审批权限控制 |
| `frontend/src/views/chat/` & 引用组件 | 复用 + 轻扩展 | 问答引用跳转会议原声时间戳 | 问答引用展示权威等级/审核人/更新时间 |

### 9.3 需要扩展与新建的模块清单

| 分类 | 能力状态 | 目标模块 / 路径建议 | 核心变更内容 |
|---|---|---|---|
| **共享底座** | **必须新建** | `migrations/versioned/000139+`（同步 `sqlite/`） | 新增四维维度表、岗位授权表、会议/待办/风险表、知识治理/审核日志/冲突报告表 |
| **共享底座** | **必须新建** | `internal/types/enterprise_dimension.go` + `service/dimension_service.go` | 部门/岗位/项目/客户统一字典，供功能一与功能二共享 |
| **功能一** | **必须新建** | `internal/types/meeting.go` + `repository/meeting.go` + `service/meeting_service.go` + `handler/meeting.go` + `router/routes_meeting.go` | 会议录音/转写提交、结构化抽取（含缺失值兜底）、待办/风险 CRUD、知识库沉淀与双向溯源 |
| **功能一** | **需要扩展** | `internal/models/asr/`（或独立预处理组件） | 支持超长会议录音分片转写（突破单次 10~25MB 限制）；可选扩展 `Segment.Speaker` 字段 |
| **功能一** | **必须新建** | `frontend/src/views/meeting/` + `api/meeting.ts` + `stores/meeting.ts` | 会议工作台（上传/粘贴、纪要/待办/风险编辑确认、音频时间戳回放、待办跟踪） |
| **功能二** | **必须新建** | `internal/types/governance.go` + `repository/governance.go` + `service/governance_service.go` + `handler/governance.go` + `router/routes_governance.go` | 正式制度/SOP/经验分级、审核状态机、创建人/审核人/生效期管理、冲突检测与版本废弃 |
| **功能二** | **需要扩展** | `internal/application/access/`（新增岗位权限校验器） | 在不破坏原 4 级 `TenantRole` 前提下，叠加 `position_kb_grants` 岗位级知识库读写/问答范围过滤 |
| **功能二** | **需要扩展** | `internal/application/service/chat_pipeline/`（新增 1 个 Plugin） | 问答前过滤非 `approved` 知识、按权威等级加权并向 LLM 注入「正式制度优先于员工经验」及冲突披露规则 |
| **功能二** | **必须新建** | `frontend/src/views/governance/` + `api/governance.ts` | 经验提报、待审审批台、冲突对比视图、岗位-知识库权限矩阵配置页 |
| **双功能增强** | **需要扩展** | `internal/router/task.go`、`internal/container/container.go`、`frontend/src/router/index.ts`、`frontend/src/components/menu.vue` | 注册新任务类型、DI 注入、前端路由与侧边栏入口 |
| **尚未确认项** | **尚未确认** | 外部 ASR 厂商长语音/说话人分离能力；企业现有组织架构（HR/飞书/企微通讯录）是否需要自动同步岗位；是否启用 Neo4j 与独立对象存储 MinIO | 需在下一阶段 Spec 设计前由业务与运维侧明确边界 |

---

## 十、潜在技术风险与应对策略

| 风险类别 | 具体风险描述 | 缓解与架构应对策略 |
|---|---|---|
| **长录音 ASR 瓶颈** | 实测源码中 ASR 为单次同步 HTTP 上传，受厂商 10MB~25MB 与 300s 超时限制；30~120 分钟会议录音会直接失败，且当前无说话人分离。 | ① 引入 FFmpeg/纯音频分片预处理（按 5~10 分钟切片并发/顺序转写并校准时间戳偏移）或接入云厂商异步录音文件识别；② 无 diarization 时结合参会人名单做 LLM 辅助归因，不强行编造说话人。 |
| **结构化抽取幻觉与格式漂移** | 不同 LLM（如当前本机 `tencent/Hy4-preview` 或 `deepseek-chat`）在长会议文本下可能输出非标准 JSON、编造责任人或错误推算相对日期。 | ① 使用 JSON Schema 强约束 + `json_repair` + 最多 1 次带错误信息的纠偏重试；② 强制把会议日期作为锚点传入并双存 `due_date` 与 `due_date_raw`；③ 缺失责任人/时间显式落为 `unassigned/unspecified`，经人工审阅再归档。 |
| **未审核经验泄漏进 RAG 索引** | 若复用了普通文档上传接口直接建索引，再仅靠问答后过滤，容易在 Agent 工具（`search_knowledge`/`read_document`）、MCP、IM 等多入口漏过滤。 | **索引层硬门禁**：待审经验在审核通过前保持 `Knowledge.EnableStatus=disabled` / `Chunk.IsEnabled=false`（或延迟到审批通过后才入队向量化），从数据源头杜绝泄漏。 |
| **岗位权限与既有 RBAC 冲突** | WeKnora 已有 `TenantRole`（4 级）、`Organization` 共享与 `APIKeyGate` 三套门禁，若直接修改 `auth.go` 极易破坏原有 API、共享空间与单元测试。 | 采用**策略叠加 + 特性开关**设计：在 `internal/application/access/` 中新增岗位访问策略层，默认关闭或与现有 `TenantRole` 取交集，`owner`/`admin` 与 `IsCrossTenantSuperuser` 保持既有语义。 |
| **知识更新与冲突导致的索引陈旧** | 制度更新废弃旧版时，若仅改治理表状态而忘记同步禁用/清理旧版向量与缓存的 FAQ/Wiki 引用，问答仍会命中过期条款。 | 将「审核通过/废弃」封装为原子编排流程：状态切换后强制触发 `KnowledgeService` 禁用/删索引任务，并记录 `supersedes_knowledge_id` 供 Wiki/FAQ 联动巡检。 |
| **数据库双轨迁移与升级冲突** | WeKnora 上游迭代快（当前已有 139 步迁移），若直接紧跟上游版本号新建迁移且大改原表，后续合并上游更新将频繁冲突。 | ① 业务表全部独立命名（如 `ent_*` / `meeting_*` / `kb_gov_*`），不改上游核心表字段；② 在本仓库维护清晰的二开迁移区间文档，并保持 Postgres 与 SQLite 迁移同步（若不使用 Lite 则明确弃用 Lite 范围）。 |

---

## 十一、后续开发建议（迈向 Spec Driven Development）

1. **采用「共享底座 → 功能二治理闭环 → 功能一会议工作台 → 联动打通」的渐进落地顺序**：
   - **Phase 0（共享基础设施规格）**：先定稿四维分类字典与多租户表规范，确保两个功能从第一天起维度对齐。
   - **Phase 1（优先切入点）**：建议先从**功能二的最小闭环（知识分级 + 审核门禁 + 岗位知识库权限 + 权威优先问答）**或**功能一的文本转纪要 MVP（先支持粘贴转写文本与 25MB 内录音，二期再补长音频分片）**二选一快速验证端到端体验。若团队当前最缺「可落地的立即可见价值」，**功能一的会议纪要独立垂直模块**对核心代码侵入最小，最容易率先跑通 MVP；而从长期企业知识底座角度，**共享分类 + 功能二治理层**决定数据口径。
2. **严守低耦合边界**：
   - 新增领域代码全部封装在独立文件/子包内（`meeting_*`、`governance_*`），对 WeKnora 核心文件的修改控制在「路由注册、DI 注入、1 个 `chat_pipeline` 插件、1 个 `access` 权限钩子」四个极小切口内。
3. **验证环境先行补齐 ASR 模型**：
   - 当前本机 `config/builtin_models.yaml` 已配置对话（`tencent/Hy4-preview` / `deepseek-chat`）与向量（`BAAI/bge-m3`），**尚未配置 `ModelTypeASR` 与 `ModelTypeRerank` 模型**；在进入功能一开发前，建议先在硅基流动（支持 `ModelTypeASR`）或其他厂商补充一个可用的 ASR 模型与 Rerank 模型，以便完整联调。
