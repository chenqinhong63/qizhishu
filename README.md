# 企知枢

企知枢是一个面向企业的知识库与智能问答平台：把文档、会议和团队资料沉淀成可检索、可追溯的组织知识。

> 本项目基于腾讯开源项目 [WeKnora](https://github.com/Tencent/WeKnora) v0.9.1（MIT 协议）二次开发。原始版权与许可证保留在 [`LICENSE`](./LICENSE)，第三方组件声明见 [`THIRD_PARTY_NOTICES.md`](./THIRD_PARTY_NOTICES.md)，上游 README 归档在 [`docs/upstream/`](./docs/upstream/)。

## 在上游之上新增的能力

**会议纪要（Feature A）**：会议转写文本 → AI 生成纪要、待办、风险 → 人工编辑并确认 → 归档到文档知识库，之后可以被问答检索并带出处引用。

- 15 个 REST 接口（`/api/v1/meetings`），状态机：`draft → generating → generated | failed → confirmed → archived`
- 待办负责人识别（含歧义负责人保留原话、标记待指派）、证据原文定位
- 权限：所有者 / 编辑者 / 查看者分层，归档前校验目标知识库的写权限与向量模型
- 取消确认后可再次归档，更新同一篇文档而不是新建
- 中、英、繁中、日、韩、俄 6 种界面语言

设计、任务拆分、验收与评测记录在 [`docs/customization/`](./docs/customization/)。

## 架构

| 部分 | 技术 |
| --- | --- |
| 后端 | Go + Gin，入口 `cmd/server`，业务在 `internal/` |
| 前端 | Vue 3 + Vite + Pinia + TDesign，目录 `frontend/` |
| 依赖服务 | Postgres（ParadeDB）、Redis（Asynq）、docreader（gRPC 文档解析） |
| 模型 | 内置模型见 `config/builtin_models.yaml`，密钥只放 `.env` |

## 本地运行（标准版，Windows PowerShell）

先复制 `.env.example` 为 `.env`，填入自己的模型服务密钥（`.env` 已被 `.gitignore` 排除，不会被提交）。

```powershell
# 1. 只启动基础设施
docker compose up -d postgres redis docreader

# 2. 编译并启动后端（必须带 Edition=standard）
$ldflags = "-X github.com/Tencent/WeKnora/internal/handler.Edition=standard -X google.golang.org/protobuf/reflect/protoregistry.conflictPolicy=warn"
go build -ldflags $ldflags -o WeKnora.exe ./cmd/server

New-Item -ItemType Directory -Force -Path .\.local-data\files | Out-Null
$env:ENV_FILE = (Resolve-Path .\.env).Path
$env:DB_HOST = "127.0.0.1"
$env:REDIS_ADDR = "127.0.0.1:6379"
$env:DOCREADER_ADDR = "127.0.0.1:50051"
$env:DOCREADER_TRANSPORT = "grpc"
$env:LOCAL_STORAGE_BASE_DIR = (Resolve-Path .\.local-data\files).Path
.\WeKnora.exe

# 3. 另开终端启动前端
cd frontend
npm install
npm run dev
```

前端 http://localhost:5173 ，后端 http://127.0.0.1:8080 （健康检查 `/health`）。

## 检查与测试

```powershell
go test ./internal/...                    # 后端
cd frontend
npm run type-check ; npm run build        # 类型检查与构建
npm run check-i18n                        # 6 种语言 key 一致
npx tsx --test                            # 前端单测
```

端到端验收脚本：`scripts/meeting-e2e/run.ps1`（真实模型，106 项检查）。完整检查与评测报告见 [`docs/customization/specs/qizhishu-quality-report.md`](./docs/customization/specs/qizhishu-quality-report.md)。

## 安全

请勿提交 `.env`、密钥和本地数据目录。安全问题反馈见 [`SECURITY.md`](./SECURITY.md)。

## 许可证

MIT，见 [`LICENSE`](./LICENSE)。
