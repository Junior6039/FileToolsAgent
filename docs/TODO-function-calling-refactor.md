# Function Calling 架构改造 TODO

> 改造方案：路径 B — Function Calling 意图识别 + Tool 内部保留确定性编排
> 创建日期：2026-03-23
> 最后更新：2026-03-23

---

## 改造目标

将当前 **Router（关键词匹配/LLM分类）+ Workflow + Agent** 三层架构，
改造为 **统一 Agent Function Calling** 架构：

- **意图路由**：由 Agent 主循环通过 Function Calling 自动选择 Tool（替代 Router 关键词匹配）
- **Checklist 执行**：Tool 内部保留确定性编排（extract_text → 预处理 → LLM 生成），对 Agent 透明

```
改造前:                              改造后:
User → Router(关键词/LLM)           User → Agent 主循环
       ├─ Checklist → Workflow            ├─ LLM 选择 Tool
       └─ General → Agent                 │   ├─ generate_checklist (内含完整编排)
                     ├─ Tool 1            │   ├─ extract_text
                     ├─ Tool 2            │   ├─ summarize_text
                     └─ ...               │   ├─ convert_file
                                          │   ├─ compress_image
                                          │   └─ compress_video
                                          └─ 返回结果
```

---

## ✅ 不需要动的文件（已就绪）

| 文件 | 原因 |
|------|------|
| `internal/agent/factory.go` | 已支持 Function Calling（`llmagent.WithTools(tools)`），无需修改 |
| `internal/registry/registry.go` | init() 自注册机制，无需修改 |
| `internal/tools/extract_text.go` | 标准 Tool 定义，无需修改 |
| `internal/tools/summarize_text.go` | 标准 Tool 定义，无需修改 |
| `internal/tools/convert_file.go` | 标准 Tool 定义，无需修改 |
| `internal/tools/compress_image.go` | 标准 Tool 定义，无需修改 |
| `internal/tools/compress_video.go` | 标准 Tool 定义，无需修改 |
| `cmd/server/main.go` | 入口文件，无需修改 |
| `configs/config.yaml` | 配置文件，无需修改 |

---

## TODO 1：删除 Router ✅ 已完成

- [x] 删除 `internal/router/router.go`
- [x] 删除 `internal/router/` 目录

**原因**：关键词匹配 + LLM 分类的路由逻辑全部由 Function Calling 替代

---

## TODO 2：删除 Workflow ✅ 已完成

- [x] 删除 `internal/workflow/checklist.go`
- [x] 删除 `internal/workflow/` 目录

**原因**：Workflow 的编排逻辑将下沉到 `generate_checklist` Tool 内部

---

## TODO 3：改造 `generate_checklist` Tool ✅ 已完成

将 Workflow 的 3 步编排（extract_text → 预处理 → LLM 生成）封装到 Tool 内部，
使其成为一个**端到端**的工具（输入 file_path，输出 Markdown Checklist）。

- [x] 3.1 修改入参：从 `text`（纯文本）改为 `file_path`（文件路径）+ `file_name`（文件名）
- [x] 3.2 工厂函数注入依赖：接收 `config.Config`、`storage.TempFileStore`，内部创建 `FileExtractorService` + `llmclient.Client` + `prompt.Builder`
- [x] 3.3 Tool 内部 Step 1：调用 `FileExtractorService.ExtractText()` 提取文本
- [x] 3.4 Tool 内部 Step 2：调用已有的 `ChecklistService.preprocessText()` 预处理（智能截断/关键词筛选）
- [x] 3.5 Tool 内部 Step 3：构建 Prompt + 调用 `llmclient.Client.Chat()` 生成 Checklist
- [x] 3.6 修改返回值：直接返回最终的 Markdown Checklist（而非中间态 `processed_text`）
- [x] 3.7 修改 Tool Description：更新为「从文件直接生成完整 Checklist，内部自动完成文本提取、关键段落筛选和 LLM 生成」
- [x] 3.8 保留 `ChecklistService` 的预处理逻辑不变（`handleFullText`/`handleSmartTruncate`/`handleChunkedMerge`）
- [x] 3.9 更新 `generate_checklist_test.go` 测试文件适配新的 `preprocessText` 方法

---

## TODO 4：简化 `handler/service.go` ✅ 已完成

- [x] 4.1 删除字段：移除 `router`、`checklistWorkflow`、`llmClient` 三个字段
- [x] 4.2 删除 import：移除 `router`、`workflow`、`llmclient` 包的引用
- [x] 4.3 修改 Agent Build 调用：场景参数从 `"file_analysis"` 改为 `"file_analysis", "checklist"`
- [x] 4.4 删除初始化代码：删除 `llmClient`、`intentRouter`、`checklistWf` 的创建逻辑
- [x] 4.5 更新注释：架构描述从 "Router + Workflow + Agent" 改为 "统一 Agent Function Calling"

---

## TODO 5：简化 `handler/upload_handler.go` ✅ 已完成

- [x] 5.1 删除 import：移除 `router`、`workflow` 包的引用
- [x] 5.2 HandleFileUpload（非流式）：删除意图路由 + switch 分支，所有请求统一走 `bundle.RunWithRetry()`
- [x] 5.3 HandleFileUploadStream（流式）：删除意图路由 + Checklist Workflow 分支，统一走 Agent 流式
- [x] 5.4 更新注释：删除 "Router 意图路由 → Workflow / Agent" 相关注释

---

## TODO 6：评估 `llmclient` 包 ✅ 已完成（保留）

- [x] 6.1 检查 `generate_checklist` Tool 改造后是否仍需要 `llmclient` 包
- [x] 6.2 ~~如果 Tool 内部复用了 `llmclient.Client` → 保留该包~~ ✅ Tool 内部使用了 `llmclient.Client`
- [ ] ~~6.3 如果无任何引用 → 删除 `internal/llmclient/` 目录~~ N/A

**结论**：`generate_checklist` Tool 内部需要独立调 LLM（不走 Agent 循环），
`llmclient` 包**保留**，仅供 Tool 内部使用。Router 和 Workflow 已删除，不再引用。

---

## TODO 7：更新 Prompt 模板 ✅ 已完成

- [x] 7.1 更新 `configs/prompts/checklist.tmpl`：适配 Tool Use 模式（Agent 只需知道有 `generate_checklist` 工具，直接调用即可）
- [x] 7.2 更新 `configs/prompts/base.tmpl`：新增 Checklist 生成核心能力，Checklist 意图改为直接调用 `generate_checklist` 工具
- [x] 7.3 **Prompt 拆分**：新增 `configs/prompts/checklist_tool_internal.tmpl`，包含详细的 Checklist 输出格式要求、完整 few-shot 示例和生成规则，专供 Tool 内部 LLM 调用使用
- [x] 7.4 **修改 `generate_checklist.go`**：Tool 内部不再使用 `promptBuilder.Build("checklist")`（会拼接 base.tmpl），改为直接读取 `checklist_tool_internal.tmpl` 文件作为 System Prompt

**说明**：改造后 Prompt 架构分为两层——
- Agent 层面 `checklist.tmpl`：精简版，引导 Agent 知道何时/如何调用 `generate_checklist` 工具
- Tool 内部 `checklist_tool_internal.tmpl`：完整版，含格式模板 + few-shot + 生成规则，指导 LLM 生成高质量 Checklist

---

## TODO 8：编译验证 ✅ 已完成

- [x] 8.1 `go build ./...` 编译通过
- [x] 8.2 `go vet ./...` 静态检查通过
- [x] 8.3 `go mod tidy` 依赖清理

---

## TODO 9：更新主 TODO 文件 ✅ 已完成

- [x] 9.1 在 `docs/TODO.md` 中新增 B.15 条目，标记 Function Calling 改造完成

---

## 变更记录

| 日期 | 变更内容 |
|------|---------|
| 2026-03-23 | 创建改造 TODO，共 9 个步骤 |
| 2026-03-23 | 完成 TODO 1-7（删除 Router/Workflow、改造 Tool、简化 Handler、评估 llmclient、更新 Prompt） |
| 2026-03-23 | 完成 TODO 8（编译验证：go build + go vet + go mod tidy + 11 个单元测试全通过） |
| 2026-03-23 | 修复 Prompt 问题：新增 `checklist_tool_internal.tmpl`（Tool 内部 LLM 专用），拆分为 Agent/Tool 双层 Prompt 架构 |
| 2026-03-23 | 完成 TODO 9：更新主 TODO.md 新增 B.15 条目，Function Calling 架构改造全部完成 ✅ |
