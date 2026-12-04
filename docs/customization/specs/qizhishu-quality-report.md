# 企知枢 检查与评测报告

> 日期：2026-12-04　范围：`main`（上游 WeKnora v0.9.1 基线）→ `feat/meeting-mvp`（会议纪要功能 + 企知枢品牌化）
> 说明：用户指定的 pstack 插件在本机目录为空、无法使用，因此改用下面的替代检查，全部记录在此。

## 1. 检查项与结论

| 检查 | 方式 | 结果 |
| --- | --- | --- |
| 代码缺陷审查 | Bugbot 子代理，对 `main..HEAD` 全量 diff | 发现 2 个真实缺陷，**已修复**（见 2） |
| 安全审查 | security-review 子代理，同上，并要求检查公开仓库的密钥/个人数据泄漏 | 无严重/高危；3 低 + 2 提示，处理见 3 |
| 会议功能后端测试 | `go test -run Meeting` 覆盖 types / service / repository / handler / router / database 六个包 | 全部通过 |
| 前端类型检查与构建 | `npm run type-check`、`npm run build` | 通过 |
| 前端 i18n 一致性 | `npm run check-i18n`（6 种语言 key 一致） | 通过 |
| 前端单测 | `npx tsx --test`：3172 项，修复后仅余 3 项失败 | 余下 3 项均为 Windows 环境限制（见 4） |
| 端到端验收 | `scripts/meeting-e2e/run.ps1`，真实模型，106 项检查（T10） | 106/106 通过 |

## 2. 本次审查发现并修复的缺陷

1. **卡死的「生成中」无法重试**：后端在 `generating` 超过 10 分钟后允许重新生成，前端却一直隐藏「生成」按钮。现在前端镜像同一规则（`isGenerationStale` / `canGenerateMeeting`），按钮文案为「重试生成」。
2. **卡死的「归档中」无法重试**：后端在 `archiving` 且 `updated_at` 超过 10 分钟后允许重新归档，前端按钮始终禁用。现在 `canArchiveMeeting` 同步该规则。
3. 新增单元测试覆盖上述两条（含边界：未记录开始时间、已归档状态不得重试）。
4. **样式守卫测试失败**：会议页面里有 6 处 `var(--td-*, #hex)` 回退色和 2 处字面量圆角，超出仓库的样式基线；已改为主题令牌。该测试此前未纳入会议功能的自测，现已通过。

## 3. 安全审查处理

- `scripts/meeting-e2e/out/`：已被 `scripts/meeting-e2e/.gitignore` 排除（审查时遗漏了该文件），确认未入库。
- 提示词/语料投毒：属 RAG 通用信任边界（有编辑权限的租户成员可写入内容）。归档前必须人工确认，已在需求文档中说明。
- 会议标题校验：创建接口只校验长度；归档时标题经 `secutils.ValidateInput`，前端用文本插值渲染，不存在 XSS 路径。API 文档已改成与实现一致。
- 生产环境请确保租户开启 RBAC；Redis 不要暴露到公网（Asynq 任务带租户 ID）。
- 公开前自检：`.env`、`.env.lite`、`.local-data`、`WeKnora.exe` 均未被 git 跟踪；`config/builtin_models.yaml` 只含 `${变量名}` 占位。

## 4. 已知的环境性失败（与本项目改动无关）

全量 `go test ./...` 在本机 Windows 上有一批上游测试失败（`internal/agent/tools`、`localsandbox/*`、`handler/session`、`im`、`docs` 的 swagger 同步、`cmd/desktop` 等），原因是这些测试依赖 POSIX 的 `/bin/sh`、bash、沙箱、桌面路径或联网，在 Windows 上不成立；失败测试中**没有任何一个与会议功能相关**。前端 3 项失败同理：需要 `/bin/sh`、`bash`（WSL 未装发行版）、以及 Windows 路径分隔符。建议后续在 Linux CI 上跑全量。

编译全量测试需要 `CGO_CFLAGS=-Wno-deprecated-declarations -I<含 sqlite3.h 的目录>`（见 `scripts/build-lite.ps1`）。

## 5. 品牌化范围

- 已改：前端界面文案（6 种语言）、页面标题/描述、Logo（`frontend/src/assets/img/qizhishu.svg`）、favicon、登录页与菜单的仓库链接、根 `README.md`。
- 刻意保留：Go 模块路径、内部标识符、`WeKnora.exe`、`X-WeKnora-*` 头、localStorage 键、WeKnora Cloud / CLI / Skill 等外部产品名；上游 README 归档在 `docs/upstream/`；`LICENSE` 保留腾讯版权声明（MIT 要求）。