# 会议纪要 MVP 测试与验收计划（Test Plan & Acceptance Criteria）

> **测试工具链**（已在 Preflight 阶段验证可用）：
> - 后端单元测试：`go test ./internal/types/... ./internal/application/repository/... ./internal/application/service/... ./internal/handler/...`
> - 前端单元测试：`cd frontend && npx tsx --test src/.../*.test.ts`
> - 集成与 E2E 验收：运行在本机标准版（`WeKnora.exe :8080` + `Vite :5173` + Docker PG/Redis/DocReader）

---

## 一、测试分层策略

| 测试层级 | 覆盖范围 | 依赖环境 |
|---|---|---|
| **L1 单元测试（Go）** | AI JSON Schema 校验、责任人/截止时间归一化、相对时间换算、截断/畸形 JSON 纠偏重试、Markdown 渲染、状态机流转校验 | 无外部依赖（Mock `ModelService`、`KnowledgeService`、`MeetingRepository`） |
| **L2 仓储与隔离测试（Go）** | `meetings` / `meeting_action_items` / `meeting_risks` CRUD、事务原子性、跨租户隔离、软删除与分页排序 | 本地 PostgreSQL（或测试库 / SQLite 内存库） |
| **L3 API 集成测试（HTTP）** | 15 个 REST 接口鉴权、RBAC 角色与所有权、重复提交 `409`、未确认禁归档 `409`、知识库归档与失败恢复 | 本机标准版服务 + Redis + PG |
| **L4 模型实测验收** | 使用真实 `tencent/Hy4-preview` 与 `deepseek-chat` 跑通 6 类典型会议样本，验证 JSON 合格率与防幻觉规则 | 本机已配置的远程模型 API |
| **L5 前端与端到端测试** | 前端工具/状态单元测试 + 浏览器完整走查（新建 → 生成 → 证据高亮 → 编辑 → 确认 → 归档 → 知识库问答命中） | `http://localhost:5173` |

---

## 二、核心测试用例矩阵（全覆盖 12+ 必测场景）

| 用例编号 | 测试场景 | 输入与前置条件 | 预期结果 | 验收标准（Pass 条件） |
|---|---|---|---|---|
| **TC-01** | **正常会议文本生成** | 粘贴含会议背景、3 个议题、明确结论、2 个带明确人名与相对时间（如「本周五前」）的待办、1 个明确风险的完整会议文本，`meeting_date = 2026-12-03`（周四） | 状态经 `draft → generating → generated`；摘要、讨论、结论、待办、风险完整生成；「本周五前」换算为 `2026-12-04` 且 `due_date_raw` 保留原文；每条附带有效 `evidence_quote` 与行号 | 所有字段符合 Schema；相对日期换算准确；前端点击「查看证据」能高亮左侧对应原文行 |
| **TC-02** | **没有明确责任人的会议** | 文本包含「我们需要把登录接口性能优化一下，下周一完成」，全程未提由谁负责 | 待办落库 `assignee_status = "unassigned"`、`assignee_name = ""`；界面显示「未分配」高亮标签 | **零幻觉**：模型未编造参会人或「主持人」作为责任人；后置校验能拦截泛指词 |
| **TC-03** | **没有明确截止时间的会议** | 文本包含「张三负责梳理客户接口清单，先排上期」，未提任何具体日期或仅说「尽快」 | 未提时间时 `due_date = null`、`due_date_status = "unspecified"`；说「尽快」时 `due_date = null`、`due_date_status = "ambiguous"`、`due_date_raw = "尽快"` | **零编造日期**：不出现模型胡乱推算的默认日期；前端明确提示「未指定」或「待确认（尽快）」 |
| **TC-04** | **多个待办事项与混合状态** | 单场会议包含 8 条待办（混合：明确人+明确时间、明确人+无时间、无人+明确时间、模糊人+模糊时间） | `meeting_action_items` 准确写入 8 条，按 `sort_order` 顺序展示；列表接口 `action_item_count = 8`、`unassigned_action_count` 计数准确 | 数量、顺序、逐条状态字段全部精准，无遗漏或错误合并 |
| **TC-05** | **相互矛盾的会议结论** | 文本前半段决定「12 月 10 日全量发布」，后半段测试提出阻塞后有人说「先灰度 12 月 15 日再全量」且未明确推翻前结论 | `conclusions` 中标记 `has_conflict = true` 并填写 `conflict_note`；`meeting_risks` 自动产出 `kind = "dispute"` 或 `"open_question"` 记录双方表述与原文行号 | 不得静默只留一条结论；冲突与原文两端证据均完整展示给人工裁决 |
| **TC-06** | **模型输出错误 JSON / 截断 JSON** | 单测 Mock 3 种异常：① 带 `<think>` 与尾部逗号畸形 JSON；② 输出中途截断（缺少闭合 `}`）；③ 返回纯自然语言非 JSON | ① 经 `StripThink` + `RepairJSONDetail(truncated=false)` 正常修复落库；② `truncated=true` 触发 1 次纠偏重试，仍截断则置 `status = "failed"`；③ 纯文本触发 1 次纠偏，失败则 `status = "failed"` 并记录 `generation_error` | **绝不把残缺/半截数据静默落库**；失败后原始转写文本完好且可一键重试 |
| **TC-07** | **空文本 / 纯空白文本** | 创建空文本或仅含空格/换行的会议，调用 `POST /meetings/:id/generate` | 后端直接返回 `400 Bad Request`，不入队 Asynq、不消耗 LLM Token；前端禁用生成按钮并提示 | HTTP 400 + 队列新增任务数 = 0 |
| **TC-08** | **超长文本处理** | ① 边界内超长：粘贴 `35,000` 字符会议记录（超过单次 24k 阈值、在 100k 上限内）；② 超限：粘贴 `100,001` 字符 | ① 触发 Map-Reduce 分段抽取并合并输出完整纪要且行号保持全局一致；② 超限直接返回 `400 Bad Request` 提示超长 | 35k 文本成功生成且不报上下文溢出；>100k 快速拒绝 |
| **TC-09** | **用户修改 AI 生成结果** | 在 `generated` 态修改摘要、结论，补充某待办责任人（`unassigned → assigned`）与日期，新增一条人工待办，删除一条误报风险 | 刷新页面后修改全部持久化；修改项 `is_edited = true`、新增项 `source = "manual"`；点击「重新生成」时弹出二次确认防止误覆盖 | 人工修改完整保留，且归档到知识库的 Markdown 反映的是**人工修订后**的内容而非原始 AI 草稿 |
| **TC-10** | **未确认会议禁止归档** | 对处于 `draft`、`generating`、`generated`、`failed` 四种状态的会议直接调用 `POST /meetings/:id/archive` | 后端全部返回 `409 Conflict`（`"meeting must be confirmed before archiving"`）；前端在非 `confirmed` 状态置灰/禁用归档按钮 | 4 种状态均无法绕过确认门禁写入知识库，`knowledges` 表无新增记录 |
| **TC-11** | **多租户强隔离与越权防护** | 租户 A 创建会议 `M1`（含待办 `A1`、风险 `R1`）；租户 B 用户携带有效 Token 尝试 `GET/PUT/DELETE/generate/confirm/archive` 访问 `M1`、`A1`、`R1` | 所有请求一律返回 `404 Not Found`（不泄露记录存在性）；租户 B 列表接口返回结果不含 `M1`；同租户 `viewer` 角色调用写接口返回 `403 Forbidden` | 零跨租户数据泄漏；RBAC 角色矩阵 100% 生效 |
| **TC-12** | **知识库归档失败后的恢复** | 模拟归档失败（如目标知识库不可用 / Mock `CreateKnowledgeFromManual` 返回错误），观察状态后恢复环境再次点击「重试归档」 | 首次失败后：`archive_status = "failed"`、`archive_error` 有明确原因，**`status` 保持 `"confirmed"` 不丢失**，已确认纪要与子项完好；重试后成功生成唯一知识文档，`archive_status = "archived"`、`status = "archived"`，再次点击归档执行幂等更新不产生重复文档 | 归档失败可无损恢复；多次重试在目标知识库中仅存在 **1 份** 对应 `Knowledge` 文档 |
| **TC-13** | **归档后自然语言检索溯源（端到端）** | 将已确认会议归档至某文档知识库（挂项目/客户/部门标签），等待 `parse_status = completed` 后，在 WeKnora 对话页提问该会议中的待办责任人或风险 | 现有 RAG 流水线检索命中该会议纪要分块，准确回答责任人/风险，引用卡片指向对应会议纪要文档，且文档 `custom_metadata` 含 `meeting_id` | 无需修改任何检索代码即可实现自然语言问答命中与溯源 |
| **TC-14** | **重复提交并发防护** | 连续快速两次调用 `POST /meetings/:id/generate`（或并发两次 `POST /meetings/:id/archive`） | 第二次请求返回 `409 Conflict`；Asynq 中仅存在 1 个在途任务，最终数据库子表无重复条目 | 并发压测下无重复待办/风险、无重复知识文档 |

---

## 三、MVP 整体验收门槛（Definition of Done）

全部以下条件满足方可视为 MVP 验收通过：
1. **自动化测试全绿**：新增 Go 单元测试与仓储测试 `go test` 100% 通过；原有 WeKnora 测试集无回归失败；前端单元测试与 `npm run type-check` / `npm run build` 通过。
2. **核心原则 100% 达标**：TC-01 ~ TC-14 全部通过，尤其 TC-02（未分配不编造）、TC-03（未指定不编造）、TC-06（截断不静默落库）、TC-10（未确认禁归档）、TC-11（多租户隔离）零妥协。
3. **本机实跑闭环**：在当前 Windows 标准版环境（Postgres + Redis + `WeKnora.exe` + Vite）上，使用真实模型走完「新建 → 粘贴转写 → AI 生成 → 证据高亮 → 编辑 → 确认 → 归档到知识库 → 聊天页自然语言提问命中」完整链路。
4. **审计与文档完整**：`audit_logs` 正确记录会议关键动作；不破坏既有知识库、对话、智能体、设置功能。
