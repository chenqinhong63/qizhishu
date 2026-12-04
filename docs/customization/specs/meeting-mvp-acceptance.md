# 会议纪要 MVP 验收报告（T10）

> 验收日期：2026-12-04　分支：`feat/meeting-mvp`　环境：Windows 标准版（Docker：Postgres / Redis / docreader；宿主机：`WeKnora.exe` :8080 + Vite :5173）
> 依据：`meeting-mvp-test-plan.md`（TC-01 ~ TC-14）。**所有模型调用均为真实模型**，不是 Mock。

## 一、结论

| 验收门槛（test-plan 第三节） | 结果 |
|---|---|
| 1. 自动化测试全绿 | **通过**：会议相关 Go 测试（types / repository / service / handler / router / database）、前端 15 个工作台单测、`check-i18n`（17 项）、`type-check`、`build` 全部通过；既有测试集无回归（见 §四） |
| 2. TC-01 ~ TC-14 全部通过 | **通过**：脚本 106 项检查 0 失败（TC-06 由单测覆盖，见 §三）。验收过程中发现并修复 1 个真实缺陷（§五） |
| 3. 本机实跑闭环 | **通过**：新建 → 粘贴转写 → AI 生成 → 证据高亮（T9 浏览器走查）→ 编辑 → 确认 → 归档 → 聊天页自然语言提问命中并引用该会议文档 |
| 4. 审计与文档完整 | **通过**：`audit_logs` 记录 created / generation_requested / generated / updated / confirmed / unconfirmed / archived / archive_failed；未改动既有知识库、对话、智能体、设置功能 |

## 二、如何复现

脚本在 `scripts/meeting-e2e/`：

```powershell
# 后端（带本次修复的构建）和 docker 基础设施已按 project-runtime 启动
powershell -NoProfile -File scripts\meeting-e2e\run.ps1            # 全流程 + 模型对比
powershell -NoProfile -File scripts\meeting-e2e\run.ps1 -SkipCompare -SkipRedisFailure
# 清理（只按 t10-e2e-*@example.test 删除，单事务）
Get-Content scripts\meeting-e2e\cleanup.sql -Raw | docker exec -i WeKnora-postgres sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -At -v ON_ERROR_STOP=1'
```

脚本自己注册一次性用户（租户 A 所有者、租户 B、A 空间的 viewer 与 contributor）、自己建知识库；令牌只在进程内存里，不落盘。`samples.json` 放全部中文样本与期望，`run.ps1` 只含 ASCII（Windows PowerShell 5.1 对无 BOM 文件按 ANSI 读取）。输出 `out/results.json`、`out/meetings.json`（已 `.gitignore`）。

## 三、用例结果

| 用例 | 结果 | 证据（实测） |
|---|---|---|
| TC-01 正常会议 | 通过 | 3 结论 / 3 待办 / 1 风险；「本周五前」→ `2026-12-04`、「下周一前」→ `2026-12-07`，`due_date_raw` 保留原文；10/10 条证据行号与引文都能在原文中对上 |
| TC-02 无责任人 | 通过 | 「我们需要把登录接口性能优化一下，下周一完成」→ `assignee_status=unassigned`、`assignee_name=""`；没有把任何参会人或「我们/大家/主持人」当责任人 |
| TC-03 无截止时间 | 通过 | 「先排上期」→ `due_date=null`、`unspecified`；「尽快」→ `null`、`ambiguous`、`due_date_raw="尽快"` |
| TC-04 8 条混合待办 | 通过 | 恰好 8 条；`sort_order` 1~8 且与原文出现顺序一致；列表 `action_item_count=8`，`unassigned_action_count`（=`assignee_status≠assigned`）与明细一致；每条的人/日期归类全部符合预期（含 12-04、12-09、12-10、12-20） |
| TC-05 矛盾结论 | 通过 | 两条结论都带 `has_conflict=true`；产出 `dispute` 与 `open_question`；12 月 10 日与 12 月 15 日两种说法、原文两端行号都保留 |
| TC-06 畸形/截断 JSON | 通过（单测） | `TestMeetingExtract_TC06_LightMalformationsAreRepairedWithoutARetry`、`TestMeetingExtract_TC06_TruncatedOutputIsRetriedOnceThenFails` 及纯文本分支；无法在真实模型上稳定制造截断，所以不做实机 |
| TC-07 空/空白文本 | 通过 | 两种都 `400`；会议仍是 `draft`、`generation_version=0`（没有入队） |
| TC-08 超长文本 | 通过 | 35,021 字符 / 649 行：生成成功（Hy4 约 60 秒，DeepSeek 约 18 秒）；三条分布在 10% / 50% / 90% 位置的埋点待办都被抽到，**责任人、日期正确，证据行号与埋点行完全一致（65 / 325 / 584）**，说明分段后行号保持全局一致；全部证据行号与引文有效。100,001 字符创建与更新都 `400`；恰好 100,000 字符 `201` |
| TC-09 人工修改 | 通过 | 摘要/结论/待办/风险的修改、新增、删除刷新后全部保留；`is_edited`、`source=manual` 正确；未分配→已分配联动 `assignee_status`/`due_date_status`；未带 `force_overwrite` 重新生成 `409`；归档后的知识库分块里含人工改过的摘要、结论和人工新增待办，不含被删风险 |
| TC-10 未确认禁归档 | 通过 | `draft` / `generating` / `generated` / `failed` 全部 `409 "meeting must be confirmed before archiving"`；知识库里没有新文档。`failed` 状态无法自然制造，用 SQL 把一条会议改成 `failed` 作为夹具 |
| TC-11 隔离与权限 | 通过 | 租户 B 对 A 的会议/待办/风险发起 11 种请求（GET/PUT/DELETE/generate/confirm/unconfirm/archive/子项增删改）全部 `404`，列表为空；A 的数据未被改动。同空间 viewer 可读、5 种写操作 `403`；contributor 改别人的会议 `403`，创建自己的 `201`；无令牌 `401` |
| TC-12 归档失败恢复 | 通过 | 真实故障注入：停掉 Redis（文档建立索引要提交任务）→ `500`，会议 `status=confirmed`、`archive_status=failed`、`archive_error="归档到知识库失败（发布并建立索引）：…Failed to submit processing task"`，已确认内容完好；恢复 Redis 后重试成功，文档解析 `completed`，知识库里只有这一份；撤回→确认→再归档更新同一篇文档（ID 不变、无重复）；已归档会议直接再归档 `409`。另外「无向量模型的知识库」被 `400` 拒绝（§五） |
| TC-13 聊天溯源 | 通过 | 归档到带 `bge-m3` 的文档库，`parse_status=completed` 后在聊天接口提 4 个问题：压测负责人（王五）、OpenAPI 文档负责人（李四）、MVP 是否支持录音（不支持，三期）、人工新增待办的责任人（命中人工改过的内容）；4/4 答对且每次都引用该会议文档；知识文档的元数据里有 `meeting_id`，标签含类型标签与自定义标签。**没有改任何检索代码** |
| TC-14 并发 | 通过 | 并行两次 generate：`202` + `409`，最终无重复待办；并行两次 archive：`200` + `409`，知识库只新增 1 篇文档 |

## 四、自动化测试与回归

- 会议相关：`go test -run Meeting` 覆盖 types / repository / service / handler / router / database，全部通过（含本次新增的向量模型校验用例）。
- **既有 Go 测试存在 102 项失败，但与本次改动无关**：在基线提交 `11a03c3`（会议功能之前）的干净 worktree 里跑同一批包，同样是 102 项失败，名单一致（沙箱分配、数据源调度、MCP、Shell Job、SQLite 临时目录在 Windows 上无法删除被占用文件等）。两边各有 1 个互换的偶发项，单独重跑都通过。因此这是 Windows 环境上的既有问题，不是回归。
- 前端：`meetingWorkbenchState` 15 个单测、`meetingListState` 单测、`check-i18n` 17 项、`type-check`、`build`。

## 五、验收中发现的问题与处理

1. **（已修复）归档到没有向量模型的知识库被接受，文档永远解析失败。**
   实测：目标库 `vector_enabled=true` 但没有 `embedding_model_id` 时，服务端返回 `200`、会议显示「已归档」，但知识文档 `parse_status=failed`、`enable_status=disabled`——纸面成功、实际检索不到。T9 只在前端把这类库置灰，服务端没有兜底。
   修复：`archiveTargetKB` 在权限检查之后、任何状态变更之前校验，返回 `400`（`vector_enabled` 且无向量模型）；向量索引关闭的库不受影响。前端选择器同步改用同一规则（`knowledgeBaseCanIndex`）。新增服务端表驱动测试 4 例与前端 1 个单测。
2. **（设计确认，已写入文档）** 责任人属于模糊群体指代时（如「后端那边谁有空的话」）`assignee_status=ambiguous`，**`assignee_name` 保留原文称呼**（ai-schema 的既定规则），同时生成「待明确责任人」待确认事项；列表的 `unassigned_action_count` 统计所有 `assignee_status≠assigned` 的项（模糊也要人工处理）。验收脚本的期望按此校正。
3. **（说明）** 归档的「成功」指文档已创建并提交索引；索引是异步的，之后若解析失败体现在知识文档上而不是会议状态上。前置校验已堵住最常见的原因（缺向量模型）。

## 六、模型对比（`tencent/Hy4-preview` vs `deepseek-chat`）

同一批样本、各跑一次（样本量小，只用于选型判断，不是统计结论）：

| 样本 | Hy4-preview | deepseek-chat |
|---|---|---|
| TC-01 正常 | 8/8，15 s | 8/8，6 s |
| TC-02 无责任人 | 5/5，9 s | 5/5，6 s |
| TC-03 无截止时间 | 5/5，9 s | 4/5，3 s（「先排上期」判为 `ambiguous` 而非 `unspecified`，可辩护但与计划不一致） |
| TC-04 8 条待办 | 12/12，12 s（风险 2 条） | 12/12，9 s（风险 8 条，偏多） |
| TC-05 矛盾 | 6/6，12 s | 6/6，6 s |
| TC-08 35k 文本 | 8/8，60 s（结论 16 条，会把闲聊填充也记成结论） | 8/8，18 s（结论 5 条，更克制） |

- 两个模型在**核心防幻觉项**（不编造责任人、不编造日期、证据行号有效、矛盾不静默）上都没有失败，12 次生成全部一次进入 `generated`（没有出现 `failed`）。
- DeepSeek 快 2~3 倍；Hy4 更贴近计划里对「未指定」的口径，但在长文本上结论偏多。
- **结论：不改 Prompt，不改默认模型**（默认对话仍是 Hy4-preview，DeepSeek 作备选）。两者都过了全部硬性用例，口径差异属于人工审阅环节可以处理的范围。

## 七、验收时没有覆盖 / 已知限制

- 前端的「生成失败」「归档失败」横幅与非创建人只读视图没在浏览器里走查（T9 已说明）；归档失败的后端行为已用真实故障验证，横幅渲染由状态单测与类型检查覆盖。
- TC-07 没有直接数 Redis 队列长度，用「状态与版本未变 + 400」间接证明没有入队。
- 同一会议的并发 `PUT` 是后写覆盖（最后写入者胜出），没有乐观锁；对单人审阅场景可接受，多人同时编辑同一场会议时需要后续版本再处理。
- 没有 Markdown 预览接口，归档弹窗只显示条数与标签说明。
- 一个会议只能归档到一个知识库的一篇文档；跨知识库移动不在 MVP 范围。
