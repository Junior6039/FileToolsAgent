# FileToolsAgent 待办事项

> 最后更新：2026-03-23

---

## 一、架构重构

> 来源：`docs/重构方案-架构演进.md` | 状态：✅ 三阶段全部完成

### 阶段 1：基础拆分（预估 6h）✅ 已完成

- [x] 1.1 修复循环依赖
- [x] 1.2 拆分 `agent_service.go` 为独立 Handler 文件
- [x] 1.3 创建 `model/` 层
- [x] 1.4 创建 `middleware/` 层
- [x] 1.5 全量 E2E 测试验证

### 阶段 2：核心机制（预估 12h）✅ 已完成

> 注：在阶段 1 实施过程中一并完成

- [x] 2.1 创建 `registry/registry.go` — Tool 注册中心（含 Register / BuildTools / BuildToolsForScene）
- [x] 2.2 改造所有 5 个 Tool，添加 `init()` 自注册
- [x] 2.3 创建 `prompt/loader.go` — 模板加载器（含缓存机制）
- [x] 2.4 创建 `prompt/builder.go` — Prompt 构建器（base + scene 模板拼接）
- [x] 2.5 拆分为 `configs/prompts/base.tmpl` + `file_analysis.tmpl` 场景模板
- [x] 2.6 创建 `agent/factory.go` — Agent 工厂（Factory + Bundle 模式）
- [x] 2.7 创建 `agent/event_consumer.go` — 统一事件消费（ConsumeEvents / StreamEvents / ConsumeEventsWithLog）
- [x] 2.8 重写所有 Handler，使用 Agent 工厂和事件消费器
- [x] 2.9 重写 `main.go`（空白导入 `_ "file-agent/internal/tools"` 触发自注册）
- [x] 2.10 E2E 测试验证通过

### 阶段 3：高级特性（预估 8h）✅ 已完成

- [x] 3.1 创建统一临时文件管理（`storage/temp_store.go`）
- [x] 3.2 改造 ConvertService / VideoCompress / ImageCompress 使用 TempFileStore
- [x] 3.3 简化 `HandleConvertDownload` — 只查一次 TempFileStore
- [x] 3.4 配置迁移：`ExtractorConfig` → `BinaryConfig` + 兼容处理（rawConfig 旧字段自动迁移）
- [x] 3.5 添加 `PromptConfig` 配置（`config.yaml` 已有 `prompt.dir`）
- [x] 3.6 清理 `handler/helpers.go` 中遗留的辅助函数（移除 `setCORS` 桥接，handler 直接调用 `middleware.SetCORS`）
- [x] 3.7 更新 Dockerfile（添加 prompts 模板目录拷贝） / Makefile（docker-run 环境变量、test-unit 覆盖新模块）
- [x] 3.8 运行全量 E2E 测试验证
- [x] 3.9 更新 README.md — 新架构说明（项目结构、架构图、Tool 自注册、TempFileStore、配置迁移）

---

## 二、场景B：Checklist 生成

> 来源：`docs/PRD-场景B-Checklist生成.md`（待确认）、`docs/技术方案-场景B-Checklist生成.md`（待评审）

### 前置条件

- [ ] PRD 确认（4 个开放问题待决策）
- [ ] 技术方案评审通过

### 开发任务（预估 17h）🔧 开发中（已适配新架构）

> 注：原技术方案基于旧架构（手动 createTools / buildInstruction），已按新架构模式（Tool 自注册 + Prompt 模板 + Agent 工厂）重新实现

- [x] B.1 新增 `GenerateChecklistArgs` / `GenerateChecklistResult` 结构体（0.5h）
- [x] B.2 实现 `ChecklistService` + `GenerateChecklist()` 主函数（1h）
- [x] B.3 实现 `handleFullText()` 策略（0.5h）
- [x] B.4 实现 `handleSmartTruncate()` 策略 — 关键词评分 + 截断（2h）
- [x] B.5 实现 `handleChunkedMerge()` 策略 — 分段筛选 + 合并（1.5h）
- [x] B.6 实现辅助函数 `splitIntoParagraphs()` + `scoreParagraph()`（1h）
- [x] B.7 ~~修改 AgentService 初始化~~ → 新架构：`init()` 自注册到 Registry，无需修改 AgentService
- [x] B.8 ~~修改 `createTools()` 注册新 Tool~~ → 新架构：`generate_checklist.go` 的 `init()` 自动注册
- [x] B.9 ~~修改 `buildInstruction()`~~ → 新架构：新增 `configs/prompts/checklist.tmpl` + 修改 `base.tmpl` 意图识别 + `factory.Build()` 增加 `"checklist"` 场景
- [x] B.10 单元测试（2h）— 11 个测试用例全部通过
- [ ] B.11 端到端测试（2h）
- [x] B.12 Prompt 调优 — 活动策划书场景（3h）
  - [x] B.12.1 构造测试数据 — 短策划书（校园迎新 2K rune）+ 中等策划书（公司年会 12K rune）
  - [x] B.12.2 调优 `checklist.tmpl` — 带时间线的分类清单格式 + few-shot 完整示例
  - [x] B.12.3 半自动化评估脚本 `tests/checklist_eval_test.go`（14 项评分维度，满分 100）
  - [x] B.12.4 三种策略验证 — 全文/智能截断/分段合并均通过，关键词保留率 100%
- [x] B.13 LLM 调用重试机制 — 应对 429 速率限制和 5xx 服务端错误
  - [x] B.13.1 新增 `internal/agent/retry.go` — 指数退避重试 + 事件流错误探测
  - [x] B.13.2 新增 `config.RetryConfig` + `config.yaml` retry 配置段
  - [x] B.13.3 4 个 `Runner.Run()` 调用点全部接入 `RunWithRetry()`
- [x] B.14 架构优化：方案C（Router + Workflow + Agent 兜底）— 降低 LLM 调用次数
  - [x] B.14.1 新增 `internal/llmclient/client.go` — LLM Client 抽象层（封装 openai.Model.GenerateContent + 重试 + 流式）
  - [x] B.14.2 新增 `internal/workflow/checklist.go` — Checklist 确定性工作流（extract → preprocess → 1 次 LLM 调用）
  - [x] B.14.3 新增 `internal/router/router.go` — 意图路由器（规则匹配优先 + LLM 分类兜底）
  - [x] B.14.4 改造 `handler/service.go` — 集成 LLM Client、Router、ChecklistWorkflow
  - [x] B.14.5 改造 `handler/upload_handler.go` — 按意图路由分发到 Workflow 或 Agent 主循环
  - [x] B.14.6 Agent 不再加载 checklist 场景（`factory.Build` 移除 "checklist" 参数）
- [x] B.15 架构改造：统一 Agent Function Calling（替代 Router + Workflow 方案）
  - [x] B.15.1 删除 `internal/router/` — 关键词匹配路由全部由 Function Calling 替代
  - [x] B.15.2 删除 `internal/workflow/` — Workflow 编排逻辑下沉到 `generate_checklist` Tool 内部
  - [x] B.15.3 改造 `generate_checklist` 为端到端 Tool — 输入 file_path，内部编排 extract → 预处理 → LLM，输出最终 Markdown Checklist
  - [x] B.15.4 简化 `handler/service.go` + `handler/upload_handler.go` — 删除路由逻辑，统一走 Agent 主循环
  - [x] B.15.5 Prompt 双层拆分 — Agent 层 `checklist.tmpl`（引导何时调用工具）+ Tool 内部 `checklist_tool_internal.tmpl`（格式要求 + few-shot）
  - [x] B.15.6 编译验证 — go build / go vet / go mod tidy / 11 个单元测试全通过
  - 详细 TODO 跟踪：`docs/TODO-function-calling-refactor.md`

---

## 三、图片视频压缩 Phase 2 增强功能

> 来源：`docs/技术调研-图片视频压缩与转格式方案.md`

- [ ] C.1 H.265 编码支持 — 更高压缩率
- [ ] C.2 批量压缩 — 多文件批量处理
- [ ] C.3 分辨率缩放 — 4K → 1080p 等
- [ ] C.4 压缩进度回调 — SSE 流式推送进度
- [ ] C.5 智能压缩建议 — 根据视频内容自动推荐参数

---

## 四、结构化日志系统

> 方案：使用 `zap`（go.mod 已有间接依赖）+ `lumberjack` 日志轮转写入文件 | 状态：✅ 全部完成

### 开发任务（预估 6h）✅ 已完成

- [x] D.1 引入 zap + lumberjack，创建 `internal/logger/` 模块（日志初始化、级别配置、文件输出）（1h）
- [x] D.2 `config.yaml` 新增 `log` 配置段（级别 / 输出路径 / 轮转策略 / 控制台+文件双写）（0.5h）
- [x] D.3 HTTP 请求日志中间件 — 记录方法、路径、状态码、耗时、请求ID（1h）
- [x] D.4 Agent 调用链路日志 — LLM 请求/响应摘要、Tool 调用参数与结果、单次调用耗时（1.5h）
- [x] D.5 替换全项目 `log.Printf` → 结构化 `zap.Logger`（22+ 个文件，90+ 处）（1.5h）
- [x] D.6 验证测试 — 编译通过、go mod tidy 通过（0.5h）

---

## 五、会话管理（前后端）

> 方案：后端 SQLite 持久化（`modernc.org/sqlite`，纯 Go 无 CGO）；前端增加会话列表侧边栏

### 后端任务（预估 8h）⏳ 未开始

- [ ] E.1 引入 SQLite，创建 `internal/session/` 模块 — 会话表 + 消息表 schema 设计（1h）
- [ ] E.2 实现 `SessionStore` — 适配 trpc-agent-go `SessionService` 接口，替换 inmemory（2h）
- [ ] E.3 会话管理 API — `GET /api/v1/sessions`（列表）、`DELETE /api/v1/sessions/:id`（删除）（1.5h）
- [ ] E.4 会话历史 API — `GET /api/v1/sessions/:id/messages`（拉取历史消息）（1h）
- [ ] E.5 会话标题自动生成 — 首次对话后由 LLM 生成简短标题（1h）
- [ ] E.6 会话过期清理 — 后台协程定时清理超过 N 天的旧会话（0.5h）
- [ ] E.7 单元测试 + E2E 测试（1h）

### 前端任务（预估 5h）⏳ 未开始

- [ ] E.8 侧边栏 UI — 会话列表（标题 + 时间）、新建会话按钮、删除按钮（2h）
- [ ] E.9 会话切换 — 点击历史会话加载消息、自动滚动到底部（1.5h）
- [ ] E.10 SessionID 持久化 — localStorage 存储当前 sessionId，刷新后自动恢复（0.5h）
- [ ] E.11 响应式布局适配 — 移动端侧边栏折叠/展开（1h）

---

## 变更记录

| 日期 | 变更内容 |
|------|---------|
| 2026-03-22 | 初始创建；标记架构重构阶段 1 已完成、阶段 3 的 3.1~3.3（TempFileStore）已完成 |
| 2026-03-22 | 代码审查发现阶段 2 全部 10 项任务已在阶段 1 实施时一并完成；阶段 3 的 3.4（配置迁移）、3.5（PromptConfig）也已完成 |
| 2026-03-22 | 标记 3.8 全量 E2E 测试验证已通过 |
| 2026-03-22 | 完成 3.6/3.7/3.9；架构重构三阶段全部完成 ✅ |
| 2026-03-22 | 新增「四、结构化日志系统」（zap + lumberjack，6h）和「五、会话管理」（SQLite + 前端侧边栏，13h） |
| 2026-03-22 | 完成结构化日志系统 D.1-D.6 全部任务：logger 模块、config.yaml 日志配置、HTTP 中间件、Agent 链路日志、全项目 log.Printf 替换（22+ 文件 90+ 处）、编译验证通过 |
| 2026-03-22 | 场景B Checklist 生成：按新架构实现 B.1-B.10（Tool 自注册 + checklist.tmpl + base.tmpl 意图识别 + factory.Build 增加 checklist 场景 + 单元测试 11 用例全通过），剩余 B.11 端到端测试和 B.12 Prompt 调优 |
| 2026-03-22 | B.12 Prompt 调优完成：构造 2 份活动策划书测试数据（短/中），调优 checklist.tmpl（带时间线分类清单 + few-shot 示例），新增半自动化评估脚本（14 项维度满分 100），三种策略验证通过，mock Checklist 评分 91~95 |
| 2026-03-22 | B.14 架构优化（方案C）：新增 llmclient（LLM Client 抽象层）、workflow/checklist（确定性工作流）、router（意图路由器），改造 handler 层按意图分发。Checklist 场景从 3 次 LLM 调用降至 1 次（规则匹配命中时 0 次路由开销，LLM 分类时 1+1=2 次）。编译、go vet、go mod tidy 全部通过 |
| 2026-03-23 | B.15 统一 Agent Function Calling 改造：删除 Router + Workflow，改造 generate_checklist 为端到端 Tool（内含 extract → 预处理 → LLM 编排），简化 Handler 层统一走 Agent 主循环。Prompt 拆分为 Agent 层（checklist.tmpl）+ Tool 内部（checklist_tool_internal.tmpl）双层架构。go build/vet/mod tidy 全通过，11 个单元测试全 PASS |
