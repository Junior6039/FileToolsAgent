# 场景 B：Checklist 生成 — 技术方案

## Tech Design Document

---

## 1. 文档信息

| 项目 | 内容 |
|------|------|
| **关联 PRD** | `docs/PRD-场景B-Checklist生成.md` v1.1 |
| **版本** | v1.0 |
| **创建日期** | 2026-03-21 |
| **状态** | 待评审 |

---

## 2. 概述

### 2.1 目标

在现有 FileToolsAgent 项目中新增 **Checklist 自动生成**能力：用户上传活动策划书（Word/PDF 等），后端 AI 自动提取"准备事项"、"所需材料"、"物料清单"等信息，输出纯 Markdown Checklist。

### 2.2 核心技术决策

| 决策项 | 结论 | 理由 |
|--------|------|------|
| 是否新增 API 端点 | **否** | 复用 `/api/v1/summarize/stream`，通过 `message` 参数区分意图 |
| 新增 Tool 方式 | **独立 `generate_checklist` Tool** | 与 `extract_text` / `preprocess_text` 职责分离，便于独立迭代 |
| LLM 调用方式 | **Tool 内部不调 LLM**，由 Agent 主循环生成 | 遵循现有架构模式：Tool 负责数据处理，LLM 推理在 Agent 层 |
| 超长文本处理 | **Tool 内部实现智能截断/分段** | `generate_checklist` Tool 负责文本预处理，返回处理后的文本 + 元数据给 Agent |
| 输出格式 | **纯 Markdown** | PRD 已确认 |

---

## 3. 现有架构评估

### 3.1 现有架构概览

```
cmd/server/main.go                    ← 入口，路由注册
  └── handler/agent_service.go         ← HTTP Handler + Agent 编排（930 行）
        ├── tools/extract_text.go       ← Tool: 文件文本提取
        ├── tools/summarize_text.go     ← Tool: 文本截断
        ├── tools/convert_file.go       ← Tool: 格式转换
        ├── tools/compress_video.go     ← Tool: 视频压缩
        ├── tools/compress_image.go     ← Tool: 图片压缩
        ├── extractor/                  ← 底层文本提取引擎 (Router + 3 实现)
        └── converter/                  ← 底层格式转换引擎 (Router + 5 类实现)
```

### 3.2 现有设计模式

| 模式 | 应用位置 | 说明 |
|------|---------|------|
| **策略模式** | `extractor.Extractor` 接口 + 3 实现 | 按文件类型分派不同提取器 |
| **路由模式** | `extractor.Router` / `converter.Router` | 扩展名 → 处理器的映射 |
| **外观模式** | `tools/` 层的 Service 类 | 封装底层 extractor/converter，暴露简洁接口 |
| **闭包模式** | `SummarizeTextHandler(maxChars)` | 通过闭包捕获配置参数，返回 Tool 处理函数 |
| **错误屏蔽** | 所有 Tool 返回 `(Result{Success:false}, nil)` | 业务失败不中断 Agent 循环 |

### 3.3 架构问题 & 影响评估

> 以下列出本次开发会触及的架构问题，以及是否需要在本次开发中修复。

#### 🔴 问题 1：`agent_service.go` 过于臃肿（930 行）

**现状：** 单文件集中了路由注册、请求解析、流式输出、工具注册、System Prompt 构建、CORS 处理、辅助函数等 7 类职责。

**影响：** 本次新增 `generate_checklist` Tool 需要修改 `createTools()` 和 `buildInstruction()` 函数，会继续增大该文件体积。

**本次是否修复：** ⚠️ **建议不修复** — 拆分 `agent_service.go` 属于重构，风险高且非功能性。但在技术方案中给出拆分建议，留待后续专项重构。

**后续重构建议：**
```
handler/
  ├── agent_service.go      ← 仅保留 AgentService 结构体 + NewAgentService + Close
  ├── chat_handler.go       ← HandleChat + HandleStream
  ├── upload_handler.go     ← HandleFileUpload + HandleFileUploadStream + parseFileUpload
  ├── health_handler.go     ← HandleHealth
  ├── instruction.go        ← buildInstruction（System Prompt 单独管理）
  ├── tools_registry.go     ← createTools（工具注册单独管理）
  └── helpers.go            ← setCORS, writeJSONError, sendSSE, sendSSEError, formatFileSize
```

#### 🔴 问题 2：`converter.Router` 每次调用重新创建

**现状：** `FileConvertService.ConvertFile()` 和 `SupportedConversions()` 中每次调用都执行 `converter.NewRouter(s.cfg)`，创建新实例。

**影响：** 对本次 Checklist 功能无直接影响（不涉及 converter）。

**本次是否修复：** ❌ **不修复**，与本次需求无关。

#### 🟡 问题 3：`preprocess_text` Tool 仅做简单截断

**现状：** `SummarizeTextHandler` 采用"前 N 字符截断"策略：`text[:maxInputChars]`，无法保证截断后保留与 Checklist 最相关的段落。

**影响：** PRD 要求对 30K~100K 文本实现**智能截断**（关键词评分 → 保留材料相关段落），现有的简单截断策略无法满足。

**本次是否修复：** ⚠️ **不修改现有 `preprocess_text`** — 该 Tool 服务于摘要场景，改动会影响其他功能。**在新 Tool `generate_checklist` 内部实现独立的智能截断逻辑**。

#### 🟡 问题 4：System Prompt 硬编码在 Go 代码中

**现状：** `buildInstruction()` 函数中用 `fmt.Sprintf` 拼接约 300 行的 System Prompt，修改 Prompt 需要重新编译。

**影响：** 本次需要在 System Prompt 中新增 Checklist 相关的意图识别规则（约 30~50 行），会进一步增大硬编码 Prompt。

**本次是否修复：** ⚠️ **建议不修复** — 将 Prompt 外置到文件/配置涉及配置加载改动，本期先在代码中新增即可。

**后续建议：** 将 System Prompt 模板外置为 `configs/instruction.tmpl` 文件，运行时加载。

#### 🟢 问题 5：VideoCompressService / ImageCompressService 并发安全

**现状：** `compressedFiles` map 无 `sync.RWMutex` 保护。

**影响：** 与本次需求无关。

**本次是否修复：** ❌ **不修复**。

### 3.4 评估结论

| 维度 | 评估 |
|------|------|
| **架构可扩展性** | ✅ 优秀 — Router + Interface 模式使新增 Tool 非常轻松 |
| **本次需求适配性** | ✅ 良好 — 遵循现有 `tools/` + `handler/` 分层模式即可 |
| **需要重构的地方** | ❌ 本次不需要重构 — 所有架构问题可延后处理 |
| **风险点** | ⚠️ `agent_service.go` 继续膨胀，建议本次结束后安排重构 |

---

## 4. 详细设计

### 4.1 新增文件清单

```
internal/
  └── tools/
      └── generate_checklist.go      ← 新增：Checklist 生成 Tool（核心）
```

**修改文件清单：**

```
internal/
  └── handler/
      └── agent_service.go           ← 修改：createTools() + buildInstruction()
configs/
  └── config.yaml                    ← 修改：新增 checklist 配置项（可选）
```

### 4.2 核心数据结构

#### 4.2.1 Tool 输入/输出结构体

```go
// internal/tools/generate_checklist.go

// GenerateChecklistArgs Checklist 生成工具的输入参数
type GenerateChecklistArgs struct {
    // 从 extract_text 获取的全文文本
    Text string `json:"text" jsonschema:"description=从文件中提取的全文文本内容"`
    // 原始文件名（用于 Checklist 标题）
    FileName string `json:"file_name,omitempty" jsonschema:"description=原始文件名，用于生成 Checklist 标题"`
}

// GenerateChecklistResult Checklist 生成工具的输出结果
type GenerateChecklistResult struct {
    // 预处理后的文本（可能经过智能截断）
    ProcessedText string `json:"processed_text"`
    // 原始文本长度
    OriginalLength int `json:"original_length"`
    // 处理后文本长度
    ProcessedLength int `json:"processed_length"`
    // 处理策略："full" | "smart_truncate" | "chunked_merge"
    Strategy string `json:"strategy"`
    // 处理说明（如截断提示）
    ProcessingNote string `json:"processing_note,omitempty"`
    // 是否成功
    Success bool `json:"success"`
    // 错误信息
    Error string `json:"error,omitempty"`
}
```

#### 4.2.2 设计说明 — 为什么 Tool 不直接输出 Markdown Checklist？

> **关键设计决策**：`generate_checklist` Tool 负责**文本预处理**（智能截断/分段合并），而非直接生成 Markdown Checklist。最终的 Checklist 由 **Agent 主循环中的 LLM** 根据 Tool 返回的 `processed_text` 生成。

**理由：**

1. **遵循现有架构模式**：现有 5 个 Tool 均不直接调用 LLM，Tool 只做数据处理，LLM 推理在 Agent 层完成。

2. **避免嵌套 LLM 调用**：如果在 Tool 内部再调 LLM API，会导致：
   - 需要在 Tool 中维护 LLM Client 实例（破坏现有的依赖注入模式）
   - 嵌套调用增加错误处理复杂度
   - Token 计费不可控

3. **利用 Agent 的 System Prompt**：通过 `buildInstruction()` 中的 Prompt 规则，Agent 看到 `generate_checklist` 返回的 `processed_text` 后，自动按照指定格式生成 Markdown Checklist。

**数据流：**
```
用户上传策划书
  → Agent 意图识别："提取 Checklist"
    → 调用 extract_text → 获取全文文本
      → 调用 generate_checklist → 智能截断/预处理 → 返回 processed_text
        → Agent LLM 根据 processed_text 生成 Markdown Checklist
          → SSE 流式输出给前端
```

### 4.3 `generate_checklist.go` 详细实现

```go
package tools

import (
    "context"
    "fmt"
    "log"
    "sort"
    "strings"
    "unicode/utf8"
)

// ---- 常量定义 ----

const (
    // 文本长度阈值
    checklistMaxFullText     = 30000   // ≤ 30K: 全文送入
    checklistMaxSmartTrunc   = 100000  // 30K ~ 100K: 智能截断
    checklistChunkSize       = 25000   // > 100K: 分段大小
    checklistMinTextLength   = 50      // 最小文本长度

    // 处理策略标识
    strategyFull          = "full"
    strategySmartTruncate = "smart_truncate"
    strategyChunkedMerge  = "chunked_merge"
)

// checklistKeywords 用于智能截断的关键词及其权重
var checklistKeywords = map[string]int{
    "材料":   5,
    "准备":   5,
    "物料":   5,
    "清单":   4,
    "采购":   4,
    "布置":   3,
    "时间":   3,
    "负责":   3,
    "分工":   3,
    "设备":   3,
    "场地":   3,
    "道具":   3,
    "用品":   3,
    "器材":   3,
    "工具":   2,
    "预算":   2,
    "费用":   2,
    "人员":   2,
    "流程":   2,
    "安排":   2,
    // 英文关键词
    "material":  5,
    "prepare":   5,
    "checklist": 4,
    "equipment": 3,
    "schedule":  3,
    "budget":    2,
    "venue":     3,
    "supplies":  4,
}

// ---- Service 定义 ----

// ChecklistService Checklist 生成服务
type ChecklistService struct {
    maxFullText   int
    maxSmartTrunc int
    chunkSize     int
}

// NewChecklistService 创建 Checklist 服务
func NewChecklistService() *ChecklistService {
    return &ChecklistService{
        maxFullText:   checklistMaxFullText,
        maxSmartTrunc: checklistMaxSmartTrunc,
        chunkSize:     checklistChunkSize,
    }
}

// GenerateChecklist Checklist 生成 Tool 处理函数
// 职责：对文本进行智能预处理（截断/分段），返回处理后文本供 Agent LLM 生成 Checklist
func (s *ChecklistService) GenerateChecklist(ctx context.Context, args GenerateChecklistArgs) (GenerateChecklistResult, error) {
    log.Printf("[GenerateChecklist Tool] 开始处理, 文本长度: %d, 文件名: %s", len(args.Text), args.FileName)

    // 1. 基本校验
    if strings.TrimSpace(args.Text) == "" {
        return GenerateChecklistResult{
            Success: false,
            Error:   "文本内容为空，无法生成 Checklist",
        }, nil
    }

    textLen := utf8.RuneCountInString(args.Text)
    if textLen < checklistMinTextLength {
        return GenerateChecklistResult{
            Success: false,
            Error:   fmt.Sprintf("文件内容过少（%d 字符），无法生成有意义的 Checklist", textLen),
        }, nil
    }

    // 2. 根据文本长度选择处理策略
    var result GenerateChecklistResult
    result.OriginalLength = textLen

    switch {
    case textLen <= s.maxFullText:
        // 策略 A: 全文
        result = s.handleFullText(args.Text, textLen)

    case textLen <= s.maxSmartTrunc:
        // 策略 B: 智能截断
        result = s.handleSmartTruncate(args.Text, textLen)

    default:
        // 策略 C: 分段合并
        result = s.handleChunkedMerge(args.Text, textLen)
    }

    log.Printf("[GenerateChecklist Tool] 处理完成, 策略: %s, 原始: %d → 处理后: %d",
        result.Strategy, result.OriginalLength, result.ProcessedLength)

    return result, nil
}

// ---- 三种处理策略 ----

// handleFullText 策略 A: 全文直接返回（≤ 30K 字符）
func (s *ChecklistService) handleFullText(text string, textLen int) GenerateChecklistResult {
    return GenerateChecklistResult{
        ProcessedText:   text,
        OriginalLength:  textLen,
        ProcessedLength: textLen,
        Strategy:        strategyFull,
        Success:         true,
    }
}

// handleSmartTruncate 策略 B: 智能截断（30K ~ 100K 字符）
// 按段落切分 → 关键词评分 → 取 Top-N 段落（总字符 ≤ 30K）
func (s *ChecklistService) handleSmartTruncate(text string, textLen int) GenerateChecklistResult {
    // 1. 按段落切分
    paragraphs := splitIntoParagraphs(text)

    // 2. 对每个段落评分
    type scoredParagraph struct {
        text  string
        score int
        index int // 保持原始顺序
    }

    scored := make([]scoredParagraph, 0, len(paragraphs))
    for i, p := range paragraphs {
        score := scoreParagraph(p)
        scored = append(scored, scoredParagraph{
            text:  p,
            score: score,
            index: i,
        })
    }

    // 3. 按评分降序排列
    sort.Slice(scored, func(i, j int) bool {
        return scored[i].score > scored[j].score
    })

    // 4. 取 Top-N 段落（总字符 ≤ maxFullText）
    var selected []scoredParagraph
    totalChars := 0
    for _, sp := range scored {
        pLen := utf8.RuneCountInString(sp.text)
        if totalChars+pLen > s.maxFullText {
            // 如果已经有段落了，跳过这个过大的段落
            if len(selected) > 0 {
                continue
            }
            // 如果第一个段落就超限，截断它
            runes := []rune(sp.text)
            sp.text = string(runes[:s.maxFullText])
            pLen = s.maxFullText
        }
        selected = append(selected, sp)
        totalChars += pLen
        if totalChars >= s.maxFullText {
            break
        }
    }

    // 5. 按原始顺序重排（保持文档结构）
    sort.Slice(selected, func(i, j int) bool {
        return selected[i].index < selected[j].index
    })

    // 6. 拼接结果
    var builder strings.Builder
    for i, sp := range selected {
        if i > 0 {
            builder.WriteString("\n\n")
        }
        builder.WriteString(sp.text)
    }

    processedText := builder.String()
    note := fmt.Sprintf("⚠️ 原文较长（%d 字符），已智能筛选关键段落提取，建议对照原文核实完整性", textLen)

    return GenerateChecklistResult{
        ProcessedText:   processedText,
        OriginalLength:  textLen,
        ProcessedLength: utf8.RuneCountInString(processedText),
        Strategy:        strategySmartTruncate,
        ProcessingNote:  note,
        Success:         true,
    }
}

// handleChunkedMerge 策略 C: 分段合并（> 100K 字符）
// 按段落切分为 Chunk → 每个 Chunk 标注 → 拼接关键段落
func (s *ChecklistService) handleChunkedMerge(text string, textLen int) GenerateChecklistResult {
    // 1. 按段落切分
    paragraphs := splitIntoParagraphs(text)

    // 2. 筛选含关键词的段落（评分 > 0）
    var relevantParagraphs []string
    totalRelevantChars := 0
    for _, p := range paragraphs {
        if scoreParagraph(p) > 0 {
            relevantParagraphs = append(relevantParagraphs, p)
            totalRelevantChars += utf8.RuneCountInString(p)
        }
    }

    // 3. 如果相关段落总量仍超 maxFullText，进一步截断
    var processedText string
    if totalRelevantChars <= s.maxFullText {
        processedText = strings.Join(relevantParagraphs, "\n\n")
    } else {
        // 对相关段落再做一次智能截断
        combinedRelevant := strings.Join(relevantParagraphs, "\n\n")
        truncResult := s.handleSmartTruncate(combinedRelevant, totalRelevantChars)
        processedText = truncResult.ProcessedText
    }

    // 4. 如果没有找到任何相关段落，fallback 到前 maxFullText 字符
    if len(relevantParagraphs) == 0 {
        runes := []rune(text)
        if len(runes) > s.maxFullText {
            processedText = string(runes[:s.maxFullText])
        } else {
            processedText = text
        }
    }

    note := fmt.Sprintf("⚠️ 原文超长（%d 字符），已分段筛选关键内容并合并，建议对照原文核实", textLen)

    return GenerateChecklistResult{
        ProcessedText:   processedText,
        OriginalLength:  textLen,
        ProcessedLength: utf8.RuneCountInString(processedText),
        Strategy:        strategyChunkedMerge,
        ProcessingNote:  note,
        Success:         true,
    }
}

// ---- 辅助函数 ----

// splitIntoParagraphs 按空行或换行切分为段落
func splitIntoParagraphs(text string) []string {
    // 先尝试按双换行（段落分隔符）切分
    parts := strings.Split(text, "\n\n")

    var paragraphs []string
    for _, p := range parts {
        trimmed := strings.TrimSpace(p)
        if trimmed != "" {
            paragraphs = append(paragraphs, trimmed)
        }
    }

    // 如果切分后段落太少（可能文档没有空行分隔），改用单换行切分
    if len(paragraphs) <= 3 {
        paragraphs = nil
        lines := strings.Split(text, "\n")
        var currentParagraph strings.Builder
        for _, line := range lines {
            trimmed := strings.TrimSpace(line)
            if trimmed == "" {
                if currentParagraph.Len() > 0 {
                    paragraphs = append(paragraphs, currentParagraph.String())
                    currentParagraph.Reset()
                }
            } else {
                if currentParagraph.Len() > 0 {
                    currentParagraph.WriteString("\n")
                }
                currentParagraph.WriteString(trimmed)
            }
        }
        if currentParagraph.Len() > 0 {
            paragraphs = append(paragraphs, currentParagraph.String())
        }
    }

    return paragraphs
}

// scoreParagraph 对段落进行关键词评分
func scoreParagraph(paragraph string) int {
    lower := strings.ToLower(paragraph)
    score := 0
    for keyword, weight := range checklistKeywords {
        count := strings.Count(lower, keyword)
        if count > 0 {
            score += weight * count
        }
    }
    return score
}
```

### 4.4 `agent_service.go` 修改

#### 4.4.1 AgentService 结构体新增字段

```go
// AgentService 基于 trpc-agent-go 的 Agent 服务
type AgentService struct {
    runner               runner.Runner
    extractorService     *tools.FileExtractorService
    convertService       *tools.FileConvertService
    videoCompressService *tools.VideoCompressService
    imageCompressService *tools.ImageCompressService
    checklistService     *tools.ChecklistService       // ← 新增
    cfg                  *config.Config
    agentName            string
}
```

#### 4.4.2 NewAgentService 新增初始化

```go
func NewAgentService(cfg *config.Config) *AgentService {
    // ... 现有代码 ...

    // 5. 创建 Checklist 服务 ← 新增
    checklistSvc := tools.NewChecklistService()

    // 6. 创建 Agent Tools ← 修改：新增 checklistSvc 参数
    agentTools := createTools(extractorSvc, convertSvc, videoCompressSvc, imageCompressSvc, checklistSvc, cfg)

    // ... 后续不变 ...

    return &AgentService{
        // ... 现有字段 ...
        checklistService: checklistSvc,  // ← 新增
    }
}
```

#### 4.4.3 createTools 新增 Tool 注册

```go
func createTools(
    extractorSvc *tools.FileExtractorService,
    convertSvc *tools.FileConvertService,
    videoCompressSvc *tools.VideoCompressService,
    imageCompressSvc *tools.ImageCompressService,
    checklistSvc *tools.ChecklistService,     // ← 新增参数
    cfg *config.Config,
) []tool.Tool {
    // ... 现有 5 个工具定义 ...

    // Checklist 生成工具 ← 新增
    checklistTool := function.NewFunctionTool(
        checklistSvc.GenerateChecklist,
        function.WithName("generate_checklist"),
        function.WithDescription(
            "从活动策划书/竞赛方案等文档的文本内容中，预处理并提取关键段落用于生成 Checklist。"+
            "输入从 extract_text 获取的全文文本，返回经过智能筛选的文本内容。"+
            "对于超长文本会自动进行智能截断（优先保留材料、准备事项等关键段落）。"+
            "返回的文本将作为你生成 Markdown Checklist 的素材。",
        ),
    )

    return []tool.Tool{
        extractTool, preprocessTool, convertTool,
        compressVideoTool, compressImageTool,
        checklistTool,  // ← 新增
    }
}
```

#### 4.4.4 buildInstruction 新增 Checklist 意图识别规则

在 `buildInstruction()` 返回的 System Prompt 中，追加以下内容：

```go
// 在 "## 意图识别" 部分追加：
`
- 当用户说"提取材料/准备事项/清单/Checklist/物料"时 → 执行 **extract_text → generate_checklist → 生成 Markdown Checklist**
- 当用户说"这个策划书需要准备什么/列出准备事项/有哪些材料"时 → 同上
- 当用户说"帮我列出物料清单/生成 Checklist/提取待办事项"时 → 同上
`

// 在 System Prompt 末尾追加完整的工作流程段落：
`
## Checklist 生成工作流程
当用户的意图是从策划书/方案文档中提取 Checklist 时：

1. 使用 extract_text 工具提取文件中的文本
2. 使用 generate_checklist 工具对文本进行预处理（智能筛选关键段落）
3. 根据 generate_checklist 返回的 processed_text，生成结构化的 Markdown Checklist

### Checklist 输出格式要求
请严格按照以下格式输出：

` + "```" + `markdown
# 📋 {活动/文档名称} 准备 Checklist

## {分类标题1}（如：🏢 场地准备）
- [ ] 具体事项1
- [ ] 具体事项2

## {分类标题2}（如：📦 物料清单）
- [ ] 物料1 × 数量
- [ ] 物料2 × 数量

## {分类标题3}（如：👥 人员分工）
- [ ] 角色/任务（负责人：xxx）

## {分类标题4}（如：⏰ 时间节点）
- [ ] 日期：事项

---
⚠️ 以上为 AI 自动提取，建议对照原文核实
` + "```" + `

### Checklist 生成规则
- 分类标题由你根据文档内容**动态生成**，常见分类包括：场地准备、物料清单、人员分工、时间节点、预算费用
- 每个 Checklist 项必须使用 ` + "`- [ ]`" + ` 语法
- 如有数量信息，标注 "× 数量"
- 如有负责人信息，标注 "（负责人：xxx）"
- 如有时间信息，在时间节点分类中按时间顺序排列
- 末尾必须添加 "⚠️ 以上为 AI 自动提取，建议对照原文核实"
- 如果 generate_checklist 返回了 processing_note（说明文本被截断/合并），将该提示附加到 Checklist 末尾
- 如果文档不像是活动策划书（如论文、报告），先提示用户："该文档似乎不是活动策划书，是否仍要提取 Checklist？"，然后仍然尝试提取
- 输出语言跟随文档原文语言
`
```

### 4.5 完整数据流 — 正常场景

```
┌─────────┐    POST /api/v1/summarize/stream
│  前端    │ ──────────────────────────────────►
│         │    file: 活动策划书.docx
│         │    message: "提取准备事项和材料清单"
└────┬────┘
     │
     ▼
┌─────────────────────────────────────────────────────┐
│ HandleFileUploadStream                               │
│                                                      │
│  1. parseFileUpload() → 保存临时文件                  │
│  2. SSE: {"type":"status", "content":"📤 文件上传成功"} │
│  3. SSE: {"type":"status", "content":"🤖 正在分析..."}  │
│  4. runner.Run(msg) → 启动 Agent 循环                 │
│                                                      │
│  ┌──────────── Agent 循环（由框架自动编排）────────────┐ │
│  │                                                    │ │
│  │  Turn 1: LLM 分析意图 → 调用 extract_text          │ │
│  │    SSE: {"type":"tool_call", "tool_name":"extract_text"} │
│  │    → FileExtractorService.ExtractText()            │ │
│  │    → extractor.Router → OfficeExtractor            │ │
│  │    → 返回全文文本（如 8000 字符）                    │ │
│  │    SSE: {"type":"tool_response", ...}              │ │
│  │                                                    │ │
│  │  Turn 2: LLM 看到文本 → 调用 generate_checklist    │ │
│  │    SSE: {"type":"tool_call", "tool_name":"generate_checklist"} │
│  │    → ChecklistService.GenerateChecklist()          │ │
│  │    → 策略 A: 全文（8000 ≤ 30000）                  │ │
│  │    → 返回 {processed_text, strategy:"full"}        │ │
│  │    SSE: {"type":"tool_response", ...}              │ │
│  │                                                    │ │
│  │  Turn 3: LLM 根据 processed_text 生成 Checklist    │ │
│  │    SSE: {"type":"content", "content":"# 📋 ..."}   │ │
│  │    SSE: {"type":"content", "content":"## 🏢 ..."}  │ │
│  │    ... (流式增量输出)                                │ │
│  │    SSE: {"type":"content", "done":true}            │ │
│  │                                                    │ │
│  └────────────────────────────────────────────────────┘ │
└─────────────────────────────────────────────────────────┘
```

### 4.6 完整数据流 — 异常场景

#### 场景 A：文件体积超限（> 100MB）

```
前端 → POST /api/v1/summarize/stream (file: 150MB.docx)
  → parseFileUpload()
    → http.MaxBytesReader 限制触发
    → r.ParseMultipartForm 返回 error
  → SSE: {"type":"error", "content":"文件超过大小限制 (100MB)"}
```

**代码位置：** 现有 `parseFileUpload()` 已实现，无需修改。

#### 场景 B：文件格式不支持

```
前端 → POST (file: photo.png, message: "提取 Checklist")
  → Agent 调用 extract_text → 返回 {success:false, error:"不支持的文件类型: .png"}
  → Agent LLM 看到错误 → 自动回复格式不支持提示
```

**代码位置：** 现有 `extractor.Router.Extract()` 已处理，Agent Instruction 中补充格式不支持的回复模板。

#### 场景 C：文本提取为空（扫描件 PDF）

```
前端 → POST (file: scan.pdf, message: "提取 Checklist")
  → Agent 调用 extract_text → 返回 {success:false, error:"文件内容为空，无法提取任何文本"}
  → Agent LLM 看到错误 → 自动回复"疑似扫描件"提示
```

**代码位置：** 现有 `ExtractText()` 已处理空文本，Instruction 中补充扫描件提示模板。

#### 场景 D：文本超长（30K~100K 字符）

```
前端 → POST (file: 50页策划书.docx, message: "提取 Checklist")
  → Agent 调用 extract_text → 返回 65,000 字符文本
  → Agent 调用 generate_checklist → 智能截断
    → scoreParagraph() 对每段评分
    → 选取 Top-N 段落（≤ 30K）
    → 返回 {processed_text, strategy:"smart_truncate", processing_note:"⚠️ 原文较长..."}
  → Agent LLM 根据截断文本生成 Checklist，末尾附加 processing_note
```

#### 场景 E：文本极长（> 100K 字符）

```
前端 → POST (file: 超长方案.docx, message: "提取 Checklist")
  → Agent 调用 extract_text → 返回 150,000 字符文本
  → Agent 调用 generate_checklist → 分段筛选 + 合并
    → 遍历所有段落，筛选评分 > 0 的段落
    → 如仍超 30K，再智能截断
    → 返回 {processed_text, strategy:"chunked_merge", processing_note:"⚠️ 原文超长..."}
  → Agent LLM 根据合并文本生成 Checklist
```

---

## 5. System Prompt 完整 Diff

以下是 `buildInstruction()` 中需要追加的完整文本，追加位置为**现有 Prompt 的 `## 意图识别` 部分和末尾**：

### 5.1 意图识别部分 — 新增规则

在现有意图识别列表中追加：

```
- 当用户说"提取材料/准备事项/清单/Checklist/物料清单"时 → 执行 **文本提取 + Checklist 预处理 + 生成 Markdown Checklist**
- 当用户说"这个策划书/方案需要准备什么"时 → 同上
- 当用户说"帮我列出物料清单/生成 Checklist/提取待办事项/有哪些准备工作"时 → 同上
```

### 5.2 新增完整工作流程段落

追加到 System Prompt 末尾（`## 注意事项` 之后）：

（内容见 4.4.4 节 buildInstruction 部分）

---

## 6. 配置变更

### 6.1 config.yaml（可选，本期不新增）

> 当前实现将阈值硬编码为常量（`checklistMaxFullText = 30000` 等）。
> 后续如需动态调整，可在 `config.yaml` 中新增 `checklist` 配置块：

```yaml
# 后续可选配置
checklist:
  max_full_text: 30000       # 全文提取上限
  max_smart_truncate: 100000 # 智能截断上限
  chunk_size: 25000          # 分段大小
  min_text_length: 50        # 最小文本长度
```

**本期决策：** 使用代码常量，不新增配置。待需求稳定后再外置到配置文件。

---

## 7. 测试方案

### 7.1 单元测试

**文件：** `internal/tools/generate_checklist_test.go`

| 测试用例 | 输入 | 期望 |
|----------|------|------|
| `TestGenerateChecklist_EmptyText` | `Text: ""` | `Success:false, Error:"文本内容为空"` |
| `TestGenerateChecklist_ShortText` | `Text: "abc"` (< 50 字符) | `Success:false, Error:"文件内容过少"` |
| `TestGenerateChecklist_FullStrategy` | 1000 字符文本 | `Strategy:"full", ProcessedText == 原文` |
| `TestGenerateChecklist_SmartTruncate` | 50,000 字符文本（含关键词段落） | `Strategy:"smart_truncate", ProcessedLength ≤ 30000` |
| `TestGenerateChecklist_ChunkedMerge` | 120,000 字符文本 | `Strategy:"chunked_merge", ProcessedLength ≤ 30000` |
| `TestScoreParagraph_Keywords` | 含"材料""准备"的段落 | 评分 > 0，含关键词的段落评分更高 |
| `TestScoreParagraph_NoKeywords` | 普通文本段落 | 评分 == 0 |
| `TestSplitIntoParagraphs` | 多段落文本 | 正确切分为段落数组 |

### 7.2 端到端测试

| 测试场景 | 文件 | Message | 期望结果 |
|----------|------|---------|----------|
| 正常策划书 | `tests/sample_plan.docx` | "提取准备事项" | SSE 输出包含 Markdown Checklist |
| 大文件 | `tests/long_plan.docx` (50K+) | "生成 Checklist" | Checklist 末尾含截断提示 |
| 格式不支持 | `tests/photo.png` | "提取 Checklist" | 返回格式不支持提示 |
| 空文档 | `tests/empty.docx` | "提取清单" | 返回"内容为空"提示 |
| 非策划书文档 | `tests/thesis.pdf` | "提取 Checklist" | 提示"不像策划书"但仍尝试提取 |
| 意图不触发 | `tests/sample_plan.docx` | "帮我总结一下" | 生成摘要而非 Checklist |

### 7.3 Prompt 调优验证

使用以下真实文件标题对应的策划书测试提取效果：

- 温暖三重奏·雷锋在身边 活动策划书.docx
- 魔方竞赛方案.docx
- 赣南医科大学2026年体育赛事活动策划案.docx

**验证维度：**
- [ ] 提取完整率 ≥ 90%（覆盖原文中的材料和准备事项）
- [ ] 分类合理性（是否按场地、物料、人员、时间等合理归类）
- [ ] 格式规范性（`- [ ]` 语法正确，标题层级正确）
- [ ] 末尾提示是否正确附加

---

## 8. 开发任务分解

| # | 任务 | 预估工时 | 文件 | 依赖 |
|---|------|----------|------|------|
| 1 | 新增 `GenerateChecklistArgs` / `GenerateChecklistResult` 结构体 | 0.5h | `tools/generate_checklist.go` | 无 |
| 2 | 实现 `ChecklistService` + `GenerateChecklist()` 主函数 | 1h | `tools/generate_checklist.go` | #1 |
| 3 | 实现 `handleFullText()` 策略 | 0.5h | `tools/generate_checklist.go` | #2 |
| 4 | 实现 `handleSmartTruncate()` 策略（关键词评分 + 截断） | 2h | `tools/generate_checklist.go` | #2 |
| 5 | 实现 `handleChunkedMerge()` 策略（分段筛选 + 合并） | 1.5h | `tools/generate_checklist.go` | #4 |
| 6 | 实现辅助函数 `splitIntoParagraphs()` + `scoreParagraph()` | 1h | `tools/generate_checklist.go` | 无 |
| 7 | 修改 `AgentService` 初始化（新增 ChecklistService） | 0.5h | `handler/agent_service.go` | #2 |
| 8 | 修改 `createTools()` 注册新 Tool | 0.5h | `handler/agent_service.go` | #7 |
| 9 | 修改 `buildInstruction()` 新增 Checklist 意图识别 + 工作流程 | 2h | `handler/agent_service.go` | #8 |
| 10 | 单元测试 | 2h | `tools/generate_checklist_test.go` | #6 |
| 11 | 端到端测试 | 2h | `tests/e2e/` | #9 |
| 12 | Prompt 调优（真实策划书测试） | 3h | `handler/agent_service.go` | #9 |
| **合计** | | **~17h（约 2 天）** | | |

### 8.1 开发顺序（关键路径）

```
#1 结构体定义
  → #6 辅助函数
    → #2 主函数
      → #3 全文策略
      → #4 智能截断策略
      → #5 分段合并策略
        → #10 单元测试
          → #7 修改 AgentService
            → #8 注册 Tool
              → #9 修改 Instruction
                → #11 端到端测试
                  → #12 Prompt 调优
```

---

## 9. 风险 & 注意事项

### 9.1 LLM 调用链路增长

**风险：** 新增 `generate_checklist` Tool 后，Checklist 场景的 Agent 循环为 3 轮（extract_text → generate_checklist → LLM 生成），比摘要场景（2 轮）多 1 轮，会增加整体响应时间。

**缓解：** 
- `generate_checklist` 本身不调 LLM，仅做字符串处理，耗时极短（< 100ms）
- SSE 流式输出保证用户不会感知到额外延迟

### 9.2 Agent 意图识别准确性

**风险：** System Prompt 新增 Checklist 意图规则后，可能与现有"摘要"意图产生冲突。例如用户说"帮我分析这个策划书"，Agent 可能误判为 Checklist 而非摘要。

**缓解：**
- Prompt 中明确区分："分析/总结/摘要" → 摘要场景，"提取材料/清单/Checklist/准备事项" → Checklist 场景
- Prompt 调优阶段重点验证边界 case

### 9.3 `agent_service.go` 继续膨胀

**风险：** 修改后该文件将从 930 行增至约 1000+ 行。

**缓解：** 本次开发完成后，建议安排一个小的重构任务，按照 3.3 节中的建议拆分该文件。

---

## 附录 A：关键词权重表

| 关键词 | 权重 | 类别 |
|--------|------|------|
| 材料 / material | 5 | 核心 |
| 准备 / prepare | 5 | 核心 |
| 物料 / supplies | 5 / 4 | 核心 |
| 清单 / checklist | 4 | 核心 |
| 采购 | 4 | 核心 |
| 布置 / 场地 / venue | 3 | 场地相关 |
| 时间 / schedule | 3 | 时间相关 |
| 负责 / 分工 | 3 | 人员相关 |
| 设备 / 器材 / equipment | 3 | 物资相关 |
| 道具 / 用品 | 3 | 物资相关 |
| 工具 / 预算 / 费用 / budget | 2 | 辅助 |
| 人员 / 流程 / 安排 | 2 | 辅助 |

---

## 附录 B：与 PRD 的对应关系

| PRD 用户故事 | 技术方案对应章节 |
|-------------|-----------------|
| Story 1: 上传策划书自动生成 Checklist | 4.5 正常场景数据流 |
| Story 2: 意图自动识别 | 4.4.4 buildInstruction 修改 + 第 5 节 |
| Story 3: Markdown 格式输出 | 4.4.4 Checklist 输出格式要求 |
| Story 4: SSE 流式输出 | 4.5 数据流图（SSE 事件序列） |
| Story 5: 多格式兼容 | 4.6 异常场景 B（格式不支持处理） |
| 7.4 大文件异常处理 | 4.3 三种处理策略 + 4.6 异常场景 D/E |

---

*文档版本：v1.0*  
*创建日期：2026-03-21*  
*状态：待评审*
