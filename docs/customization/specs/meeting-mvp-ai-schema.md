# 会议纪要 MVP AI 结构化输出规范（AI Extraction Schema & Guardrails）

> **模型调用约束**：必须通过 WeKnora 现有 `interfaces.ModelService.GetChatModel(ctx, modelID)`（`internal/types/interfaces/model.go:46`）调用 `chat.Chat.Chat(ctx, messages, opts)`（`internal/models/chat/chat.go:64`），严禁自行编写 HTTP 客户端或绕过模型并发限流与 Langfuse 追踪。

---

## 一、输入规范（送入 LLM 前的预处理）

### 1.1 行号预处理（支撑原文证据精准溯源）
后端在将 `raw_transcript` 送入模型前，按换行符 `\n` 切分为规范行（统一 `\r\n` → `\n`），并在内存中构造带 1-based 行号前缀的文本送入 Prompt（**不修改数据库存储的 `raw_transcript` 原文**）：

```text
[L1] 张三：今天主要对齐会议纪要 MVP 的排期。
[L2] 李四：后端接口我这周五前出完。
[L3] 王五：前端还需要确认下 UI 规范，时间待定。
```

这样模型输出的 `evidence_line_start` / `evidence_line_end` 可以直接对应前端行号视图，实现 100% 确定性的原文定位。

### 1.2 Prompt 上下文输入包

| 输入字段 | 来源 | 作用 |
|---|---|---|
| `meeting_title` | `meetings.title` | 界定主题范围 |
| `meeting_date` | `meetings.meeting_date`（`YYYY-MM-DD` + 星期几，如 `2026-12-03 (周四)`） | **相对时间换算唯一基准**（如「明天」= `2026-12-04`、「下周一」= `2026-12-07`） |
| `participants` | `meetings.participants` | 协助模型辨识称呼，避免将简称/别名写错 |
| `project_name` / `customer_name` / `department_name` | `meetings.*_name` | 领域上下文消歧 |
| `numbered_transcript` | 带 `[L1]` 行号前缀的会议转写文本 | 唯一事实来源 |

### 1.3 超长文本分段处理策略
- **单次直抽阈值**：`<= 24,000` 字符（约 12k~18k tokens，在 `deepseek-chat` 128K 与大多数主流模型上下文内留足输出空间），直接单次调用抽取。
- **超长文本（`24,001 ~ 100,000` 字符）Map-Reduce 策略**：
  1. **按行切分**：按 `18,000` 字符/段、重叠 `10` 行切分，保留全局真实行号 `[L...]`；
  2. **Map 阶段**：每段分别抽取局部 `discussions`、`conclusions`、`action_items`、`risks`、`disputes`、`open_questions`；
  3. **Reduce 阶段**：将各段 JSON 汇总交给 LLM 做一次去重合并、跨段冲突识别与全局 `summary` 生成，仍受同一套 JSON Schema 校验；
  4. 超过 `100,000` 字符在 API 入口直接返回 `400 Bad Request` 拒绝。

---

## 二、严格输出 JSON Schema

> 调用 `chat.Chat.Chat` 时，将此 Schema 序列化为 `json.RawMessage` 传入 `chat.ChatOptions{Temperature: 0.1, MaxCompletionTokens: 4096, Format: meetingSchemaRaw}`（`internal/models/api/openaicompletions/request.go:235` 会自动设置 `response_format: {"type": "json_object"}` 并附带 Schema 说明；同时在 System Prompt 中显式重复 Schema 要求，兼容不支持 `SupportsResponseFormat` 的模型如部分未入目录模型）。

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "required": [
    "summary",
    "discussions",
    "conclusions",
    "action_items",
    "risks",
    "disputes",
    "open_questions"
  ],
  "properties": {
    "summary": {
      "type": "string",
      "minLength": 1,
      "maxLength": 1500,
      "description": "200-400字会议高层摘要，严格基于原文事实"
    },
    "discussions": {
      "type": "array",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["topic", "points", "evidence_quote", "evidence_line_start", "evidence_line_end"],
        "properties": {
          "topic": { "type": "string", "minLength": 1, "maxLength": 200 },
          "points": {
            "type": "array",
            "minItems": 1,
            "items": { "type": "string", "minLength": 1, "maxLength": 500 }
          },
          "evidence_quote": { "type": "string", "maxLength": 400 },
          "evidence_line_start": { "type": "integer", "minimum": 0 },
          "evidence_line_end": { "type": "integer", "minimum": 0 }
        }
      }
    },
    "conclusions": {
      "type": "array",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["content", "has_conflict", "conflict_note", "evidence_quote", "evidence_line_start", "evidence_line_end"],
        "properties": {
          "content": { "type": "string", "minLength": 1, "maxLength": 500 },
          "has_conflict": { "type": "boolean" },
          "conflict_note": { "type": "string", "maxLength": 400 },
          "evidence_quote": { "type": "string", "maxLength": 400 },
          "evidence_line_start": { "type": "integer", "minimum": 0 },
          "evidence_line_end": { "type": "integer", "minimum": 0 }
        }
      }
    },
    "action_items": {
      "type": "array",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": [
          "title",
          "detail",
          "assignee_name",
          "assignee_status",
          "due_date",
          "due_date_raw",
          "due_date_status",
          "priority",
          "evidence_quote",
          "evidence_line_start",
          "evidence_line_end"
        ],
        "properties": {
          "title": { "type": "string", "minLength": 1, "maxLength": 300 },
          "detail": { "type": "string", "maxLength": 600 },
          "assignee_name": { "type": ["string", "null"], "maxLength": 128 },
          "assignee_status": { "type": "string", "enum": ["assigned", "unassigned", "ambiguous"] },
          "due_date": { "type": ["string", "null"], "pattern": "^\\d{4}-\\d{2}-\\d{2}$" },
          "due_date_raw": { "type": ["string", "null"], "maxLength": 128 },
          "due_date_status": { "type": "string", "enum": ["specified", "unspecified", "ambiguous"] },
          "priority": { "type": "string", "enum": ["high", "medium", "low"] },
          "evidence_quote": { "type": "string", "maxLength": 400 },
          "evidence_line_start": { "type": "integer", "minimum": 0 },
          "evidence_line_end": { "type": "integer", "minimum": 0 }
        }
      }
    },
    "risks": {
      "type": "array",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["title", "description", "severity", "impact", "mitigation", "owner_name", "evidence_quote", "evidence_line_start", "evidence_line_end"],
        "properties": {
          "title": { "type": "string", "minLength": 1, "maxLength": 200 },
          "description": { "type": "string", "minLength": 1, "maxLength": 800 },
          "severity": { "type": "string", "enum": ["high", "medium", "low"] },
          "impact": { "type": "string", "maxLength": 500 },
          "mitigation": { "type": "string", "maxLength": 500 },
          "owner_name": { "type": ["string", "null"], "maxLength": 128 },
          "evidence_quote": { "type": "string", "maxLength": 400 },
          "evidence_line_start": { "type": "integer", "minimum": 0 },
          "evidence_line_end": { "type": "integer", "minimum": 0 }
        }
      }
    },
    "disputes": {
      "type": "array",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["title", "description", "severity", "positions", "suggested_resolution", "evidence_quote", "evidence_line_start", "evidence_line_end"],
        "properties": {
          "title": { "type": "string", "minLength": 1, "maxLength": 200 },
          "description": { "type": "string", "minLength": 1, "maxLength": 800 },
          "severity": { "type": "string", "enum": ["high", "medium", "low"] },
          "positions": { "type": "string", "maxLength": 600, "description": "各方不同观点与依据" },
          "suggested_resolution": { "type": "string", "maxLength": 500 },
          "evidence_quote": { "type": "string", "maxLength": 400 },
          "evidence_line_start": { "type": "integer", "minimum": 0 },
          "evidence_line_end": { "type": "integer", "minimum": 0 }
        }
      }
    },
    "open_questions": {
      "type": "array",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["title", "description", "severity", "owner_name", "evidence_quote", "evidence_line_start", "evidence_line_end"],
        "properties": {
          "title": { "type": "string", "minLength": 1, "maxLength": 200 },
          "description": { "type": "string", "minLength": 1, "maxLength": 800 },
          "severity": { "type": "string", "enum": ["high", "medium", "low"] },
          "owner_name": { "type": ["string", "null"], "maxLength": 128 },
          "evidence_quote": { "type": "string", "maxLength": 400 },
          "evidence_line_start": { "type": "integer", "minimum": 0 },
          "evidence_line_end": { "type": "integer", "minimum": 0 }
        }
      }
    }
  }
}
```

> **入库映射说明**：`risks`、`disputes`、`open_questions` 三个数组落库时统一写入 `meeting_risks` 表，分别设 `kind = "risk"`、`kind = "dispute"`（`positions` → `impact`，`suggested_resolution` → `mitigation`）、`kind = "open_question"`。

---

## 三、确定性后置校验与规范化规则（Go 服务端强约束）

LLM 输出不能直接信任，必须在 `meeting_extract.go` 中执行以下 **8 条确定性校验与归一化规则**：

1. **责任人防幻觉一致性规则**：
   - 若 `assignee_name` 为空或命中泛指词表（如 `"未知"`、`"待定"`、`"未分配"`、`"相关同学"`、`"开发"`、`"大家"`、`"TBD"`）：
     - 若原文未提任何人 → 强制归为 `assignee_status = "unassigned"`、`assignee_name = ""`；
     - 若属模糊群体指代 → 强制归为 `assignee_status = "ambiguous"`，保留原文称呼，并确保在 `open_questions` 中生成一条「待明确责任人」提示。
   - 若 `assignee_status == "unassigned"`，强制清空 `assignee_name = ""`。
2. **截止时间防幻觉与日期合法性规则**：
   - 若 `due_date` 非空，必须通过 `time.Parse("2006-01-02", dueDate)` 强校验；非法日期格式（如 `"2026-02-30"` 或 `"下周五"` 错填到 `due_date`）强制降级为 `due_date = nil`、`due_date_status = "ambiguous"`，原文移入 `due_date_raw`。
   - 若 `due_date_status == "unspecified"`，强制 `due_date = nil`。
   - 若 `due_date_status == "ambiguous"`（如 `"尽快"`、`"下阶段"`），强制 `due_date = nil`，保留 `due_date_raw`。
3. **枚举值白名单兜底**：
   - `priority` / `severity` 不在 `{high, medium, low}` 时默认归为 `medium`。
4. **证据行号范围校验**：
   - 若 `evidence_line_start > totalLines` 或 `evidence_line_end < evidence_line_start`，尝试用 `evidence_quote` 在 `numbered_transcript` 中做子串反查修复行号；反查不到时行号置为 `0`（不阻断整体入库，避免因行号误差丢弃整场纪要）。
5. **冲突结论检测规则**：
   - Prompt 显式指示：若会议前后出现相互矛盾的决定（如前半场决定周三上线，后半场改口周五上线或未达成一致），不得静默抹平，必须在对应结论标 `has_conflict = true`、填 `conflict_note`，并同步在 `disputes` 或 `open_questions` 中列出。
6. **空列表合法性**：
   - 若一段会议确实没有风险或争议点，对应数组允许返回 `[]`（禁止模型为凑数编造假风险）。
7. **防思考标签污染**：
   - 部分推理模型会输出 `<think>...</think>`，解析前先调用既有 `tools.StripThink`（`internal/agent/tools/strip_think.go`）及剥离 Markdown 代码围栏 ```` ```json ... ``` ````。
8. **待确认自动汇总**：
   - 若任意待办存在 `assignee_status != "assigned"` 或 `due_date_status != "specified"`，而模型未在 `open_questions` 列出，服务端可自动补充标注提示或由前端在待办角标聚合展示（不额外污染原文证据）。

---

## 四、JSON 格式错误与模型输出不完整的容错状态机

```mermaid
flowchart TD
    Raw["LLM 原始响应 content"] --> Clean["步骤1：剥离 &lt;think&gt; 标签与 markdown ```json 围栏"]
    Clean --> Parse1{"步骤2：标准 json.Unmarshal 解析?"}
    Parse1 -->|"成功"| Validate["步骤4：必填字段 + 类型 + 业务规则强校验"]
    Parse1 -->|"失败"| Repair["步骤3：调用 tools.RepairJSONDetail(cleaned)"]
    Repair --> CheckTrunc{"truncated == true?<br/>(输出被截断)"}
    CheckTrunc -->|"是(截断不可用)"| RetryCheck{"已重试次数 < 1?"}
    CheckTrunc -->|"否(仅尾部逗号/转义等轻微畸形)"| Parse2{"再次 json.Unmarshal?"}
    Parse2 -->|"成功"| Validate
    Parse2 -->|"失败"| RetryCheck

    Validate -->|"全部通过"| Done["落库 meetings / action_items / risks<br/>status = generated"]
    Validate -->|"关键字段缺失<br/>(如 summary 为空或顶层结构缺键)"| RetryCheck

    RetryCheck -->|"是"| RepairPrompt["发起 1 次纠偏请求<br/>(附带具体校验/截断错误，适当提高 max_tokens)"] --> Raw
    RetryCheck -->|"否(纠偏仍失败)"| Fail["标记 status = failed<br/>保存 generation_error 与截断前片段<br/>保留原始转写文本，引导切换模型重试"]
```

- **截断保护（关键）**：直接复用 `internal/agent/tools/json_repair.go:32` 的 `RepairJSONDetail`，一旦返回 `truncated == true`（说明模型触发输出上限半路截断），**绝不把残缺 JSON 静默入库**，而是提高 `MaxCompletionTokens`（或改走分段抽取）触发一次纠偏重试；若仍失败，显式落 `status = failed` 暴露错误。
- **待验证项**：本机默认模型 `tencent/Hy4-preview` 在 `cataloged=false` 下是否稳定遵守上述 Schema 及 `response_format: json_object`，需在首个集成测试中与 `deepseek-chat` 并排实测验证。
