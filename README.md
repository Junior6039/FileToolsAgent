# 📄 File Agent — 智能文件处理 AI Agent

基于 **tRPC-Agent-Go** 框架构建的智能文件处理服务。采用 **统一 Agent Function Calling** 架构，所有请求均通过 Agent 主循环处理，由 LLM 自动选择合适的 Tool 完成任务，实现**简洁、灵活、可扩展**的文件处理能力。

> 💡 你只需要用自然语言告诉 Agent 你想做什么，LLM 会自动判断并调用合适的工具完成任务。

---

## ✨ 核心特性

| 特性 | 说明 |
|------|------|
| 🤖 **统一 Agent 架构** | 所有请求统一走 Agent 主循环，LLM 自动选择 Tool（Function Calling） |
| 📋 **端到端 Checklist 生成** | `generate_checklist` 工具内部完成 extract → preprocess → LLM 全流程 |
| 📄 **文本提取** | 支持 PDF、Word、Excel、PPT、TXT、Markdown 等 15+ 格式 |
| 🔄 **格式转换** | 文档→PDF、图片互转、视频→音频，共 30+ 种转换组合 |
| 🖼️ **图片压缩** | ImageMagick 驱动，支持 JPEG/PNG/WebP 质量与尺寸调节 |
| 🎬 **视频压缩** | FFmpeg 驱动，支持 CRF / 目标码率 / 两趟编码 |
| 🌊 **SSE 流式输出** | 实时展示处理进度和结果 |
| 💬 **多轮对话** | 基于 Session 的上下文记忆，支持连续对话 |
| 🔌 **多 LLM Provider** | 混元 / DeepSeek / OpenAI / Ollama / OpenRouter，一键切换 |
| 🔁 **双层重试** | Agent 级（指数退避）+ LLM Client 级（429/5xx 自动重试） |
| 🖥️ **内置 Web UI** | 暗色主题聊天界面，开箱即用 |

---

## 📐 系统架构

### 统一 Agent Function Calling 架构

```
请求 → HTTP Handler → Agent.RunWithRetry → Runner.Run → LLM 主循环
                                                           ↓
                                                LLM 自动选择 Tool → Tool 执行
                                                           ↓
                                                结果返回 LLM → 生成最终回复
```

**设计理念**：所有请求统一走 Agent 主循环，由 LLM 通过 Function Calling 自动判断并选择合适的 Tool。架构简洁清晰，扩展只需新增 Tool 文件即可。

### 整体架构图

```
┌──────────────────────────────────────────────────────────────────────┐
│                        test-ui.html (Web UI)                         │
│     统一输入框（文本 + 文件混合输入） · SSE 流式渲染 · 暗色主题       │
└─────────────────────────────┬────────────────────────────────────────┘
                              │ HTTP / SSE
                              ▼
┌──────────────────────────────────────────────────────────────────────┐
│                         HTTP Handler 层                              │
│    chat_handler.go / upload_handler.go / convert_handler.go          │
│    health_handler.go / helpers.go                                    │
│                                                                      │
│    /api/v1/stream ──────────► SSE 流式对话 (推荐)                    │
│    /api/v1/chat ────────────► 非流式对话                             │
│    /api/v1/summarize/stream ► 文件上传 + SSE 流式处理                │
│    /api/v1/summarize ───────► 文件上传 + 非流式处理                  │
│    /api/v1/convert ─────────► 直接文件格式转换（绕过 Agent）         │
│    /api/v1/convert/download ► 下载转换结果                           │
│    /health ─────────────────► 健康检查                               │
└─────────────────────────────┬────────────────────────────────────────┘
                              │
                              ▼
┌──────────────────────────────────────────────────────────────────────┐
│          AgentService → Agent 主循环（统一入口）                       │
│                                                                      │
│    ┌────────────────────────────────────────────────────────────┐    │
│    │        Agent Bundle（agent/factory.go 构建）                 │    │
│    │                                                            │    │
│    │  RunWithRetry (agent/retry.go)                             │    │
│    │    └── Runner.Run() → LLM 多轮 Function Calling           │    │
│    │          ↕ LLM 自动选择 Tool                                │    │
│    │          ↕ Tool 执行 → 结果返回 LLM                         │    │
│    │          ↕ LLM 生成最终回复                                  │    │
│    └────────────────────────────────────────────────────────────┘    │
│                              │                                       │
│                              │ Function Calling                      │
│                              ▼                                       │
│    ┌────────────────────────────────────────────────────────────┐    │
│    │                  Tool Registry（init() 自注册）              │    │
│    │  ┌────────────────────────────────────────────────────┐    │    │
│    │  │ extract_text      — 文件文本提取                      │    │    │
│    │  │ preprocess_text   — 文本预处理/截断                   │    │    │
│    │  │ generate_checklist — 端到端 Checklist 生成            │    │    │
│    │  │ convert_file      — 文件格式转换                      │    │    │
│    │  │ compress_image    — 图片压缩                          │    │    │
│    │  │ compress_video    — 视频压缩                          │    │    │
│    │  └────────────────────────────────────────────────────┘    │    │
│    └────────────────────────────────────────────────────────────┘    │
│                                                                      │
│    共享基础设施：                                                      │
│    ┌────────────────────────────────────────────────────────────┐    │
│    │ LLM Client (llmclient/client.go)                          │    │
│    │  · Chat / ChatStream · 指数退避重试                         │    │
│    │                                                            │    │
│    │ Prompt Builder (prompt/)                                   │    │
│    │  · base.tmpl + scene.tmpl 拼接 · 运行时缓存                 │    │
│    │  · checklist_tool_internal.tmpl（Tool 内部独立 Prompt）     │    │
│    │                                                            │    │
│    │ TempFileStore (storage/)                                   │    │
│    │  · 临时文件统一管理 · 30min 过期自动回收                      │    │
│    └────────────────────────────────────────────────────────────┘    │
│                                                                      │
│    ┌──────────────────────────┐    ┌────────────────────────────┐   │
│    │  Extractor Router        │    │  Converter Router           │   │
│    │  ├── TextExtractor       │    │  ├── DocxToPDF (LibreOffice)│   │
│    │  ├── PDFExtractor        │    │  ├── MdToPDF (Pandoc)       │   │
│    │  └── OfficeExtractor     │    │  ├── PPTToPDF (LibreOffice) │   │
│    │      (LibreOffice)       │    │  ├── ImageConverter         │   │
│    │                          │    │  ├── ImageCompressor        │   │
│    │                          │    │  ├── VideoCompressor        │   │
│    │                          │    │  └── VideoToAudio           │   │
│    └──────────────────────────┘    └────────────────────────────┘   │
└──────────────────────────────────────────────────────────────────────┘
```

### 请求处理流程

```
用户输入: "帮我从这个活动策划书生成一份 checklist"
  │
  ▼
┌─────────────────────────────┐
│ 1. Handler 接收请求           │
│    解析 message + file        │
│    保存文件到 temp_dir        │
└───────────┬─────────────────┘
            ▼
┌─────────────────────────────┐
│ 2. Agent.RunWithRetry()      │
│    构建用户消息（含文件路径）  │
│    发送给 LLM 主循环          │
└───────────┬─────────────────┘
            ▼
┌─────────────────────────────────────────────┐
│ 3. LLM 多轮 Function Calling                │
│                                              │
│    LLM 推理 → 决定调用 generate_checklist    │
│    ↓                                         │
│    generate_checklist 工具内部执行：           │
│      Step1: extract_text（提取文本 ~50ms）   │
│      Step2: 智能预处理（截断/筛选 ~3ms）     │
│      Step3: 独立 LLM 调用（生成 ~28s）       │
│    ↓                                         │
│    工具结果返回 LLM                           │
│    LLM 生成最终回复                           │
└───────────┬─────────────────────────────────┘
            ▼
      SSE 流式输出给用户
```

### 双层 LLM 调用路径

| 调用层 | 路径 | 说明 |
|--------|------|------|
| Agent 框架主循环 | `trpc-agent-go` Runner → LLM | 多轮推理、Tool 选择、最终回复 |
| Tool 内部独立调用 | `llmclient.Client` → LLM | `generate_checklist` 工具内部用独立 Prompt 生成内容 |

### Prompt 双层结构

| 层级 | 模板文件 | 作用 |
|------|---------|------|
| Agent 层 | `base.tmpl` + `file_analysis.tmpl` / `checklist.tmpl` | 引导 LLM 何时调用哪个 Tool |
| Tool 内部层 | `checklist_tool_internal.tmpl` | Checklist 生成的格式要求 + few-shot 示例 |

---

## 📂 项目结构

```
file-agent/
├── cmd/server/
│   └── main.go                        # 服务入口（路由注册 + tRPC 启动 + Tool 自注册触发）
├── configs/
│   ├── config.yaml                    # 业务配置（LLM / 工具路径 / 日志 / 重试）
│   ├── trpc_go.yaml                   # tRPC 框架配置（监听地址 / 超时 5 分钟）
│   └── prompts/                       # Prompt 模板目录
│       ├── base.tmpl                  #   基础 System Prompt
│       ├── checklist.tmpl             #   Checklist 场景 Prompt（Agent 层）
│       ├── file_analysis.tmpl         #   文件分析场景 Prompt（Agent 层）
│       └── checklist_tool_internal.tmpl #  Checklist Tool 内部 Prompt（格式 + few-shot）
├── internal/
│   ├── agent/                         # Agent 编排层
│   │   ├── factory.go                 #   Agent 工厂（Bundle = Runner + Agent + Tools）
│   │   ├── event_consumer.go          #   事件消费（ConsumeEvents / StreamEvents / SSE 工具）
│   │   └── retry.go                   #   Agent 重试包装（RunWithRetry，指数退避）
│   ├── config/                        # 配置模块
│   │   ├── config.go                  #   结构定义 + YAML 加载 + ${ENV} 替换
│   │   └── config_test.go             #   配置单元测试
│   ├── converter/                     # 文件格式转换（策略模式 + Router）
│   │   ├── converter.go               #   Converter 接口 + Router
│   │   ├── docx_to_pdf.go             #   Word → PDF（LibreOffice）
│   │   ├── md_to_pdf.go               #   Markdown → PDF（Pandoc，三级 fallback）
│   │   ├── ppt_to_pdf.go              #   PPT → PDF（LibreOffice）
│   │   ├── image_converter.go         #   图片格式互转（ImageMagick）
│   │   ├── image_compressor.go        #   图片压缩（ImageMagick）
│   │   ├── video_compressor.go        #   视频压缩（FFmpeg）
│   │   ├── video_to_audio.go          #   视频 → 音频（FFmpeg）
│   │   └── probe.go                   #   FFprobe 媒体信息探测
│   ├── extractor/                     # 文件文本提取（策略模式 + Router）
│   │   ├── extractor.go               #   Extractor 接口
│   │   ├── router.go                  #   按扩展名自动路由
│   │   ├── text.go                    #   纯文本提取器
│   │   ├── pdf.go                     #   PDF 提取器（pdftotext）
│   │   ├── office.go                  #   Office 提取器（LibreOffice）
│   │   └── extractor_test.go          #   提取器测试
│   ├── handler/                       # HTTP Handler 层
│   │   ├── service.go                 #   AgentService 核心服务（统一 Agent Function Calling 入口）
│   │   ├── chat_handler.go            #   对话 Handler（/chat + /stream）
│   │   ├── upload_handler.go          #   文件上传 Handler（/summarize — 统一走 Agent）
│   │   ├── convert_handler.go         #   格式转换 + 下载 Handler（/convert + /download）
│   │   ├── health_handler.go          #   健康检查 Handler
│   │   └── helpers.go                 #   公共辅助函数
│   ├── llm/                           # LLM 相关辅助
│   ├── llmclient/                     # LLM Client 抽象层
│   │   └── client.go                  #   Chat/ChatStream + 指数退避重试
│   ├── logger/                        # 日志模块
│   ├── middleware/                     # 中间件
│   │   ├── cors.go                    #   CORS 跨域
│   │   └── request_logger.go          #   请求日志
│   ├── model/                         # 请求/响应模型
│   │   ├── request.go                 #   API 请求结构
│   │   └── response.go                #   API 响应结构（含 SSE 事件）
│   ├── prompt/                        # Prompt 管理
│   │   ├── loader.go                  #   模板文件加载器（含缓存）
│   │   └── builder.go                 #   base + scene 模板拼接
│   ├── registry/                      # Tool 注册中心
│   │   └── registry.go                #   全局注册表（Register / BuildTools / BuildToolsForScene）
│   ├── storage/                       # 存储管理
│   │   └── temp_store.go              #   统一临时文件管理（30min 过期自动回收）
│   └── tools/                         # Agent Function Tools（init() 自注册）
│       ├── extract_text.go            #   文件文本提取工具
│       ├── summarize_text.go          #   文本预处理/截断工具（注册名: preprocess_text）
│       ├── generate_checklist.go      #   端到端 Checklist 生成工具（内含 extract→preprocess→LLM）
│       ├── convert_file.go            #   文件格式转换工具
│       ├── compress_image.go          #   图片压缩工具
│       ├── compress_video.go          #   视频压缩工具
│       ├── generate_checklist_test.go #   Checklist 工具单元测试
│       └── tools_test.go             #   工具单元测试
├── tests/e2e/                         # 端到端测试
├── docs/                              # 项目文档
│   ├── TODO.md                        #   待办事项追踪
│   ├── architecture.html              #   交互式架构文档
│   ├── 重构方案-架构演进.md             #   架构重构方案（三阶段）
│   ├── PRD-场景B-Checklist生成.md       #   场景B PRD
│   └── 技术方案-场景B-Checklist生成.md   #   场景B 技术方案
├── test-ui.html                       # 内置 Web UI（单文件 SPA）
├── Dockerfile                         # 多阶段构建
├── Makefile                           # 构建 / 测试 / 运行命令
├── go.mod / go.sum                    # Go 模块依赖
```

---

## 🚀 快速开始

### 1. 前置依赖

| 依赖 | 用途 | 安装方式（macOS） |
|------|------|------------------|
| **Go** ≥ 1.21 | 编译运行 | `brew install go` |
| **pdftotext** | PDF 文本提取 | `brew install poppler` |
| **LibreOffice** | Office 文档处理 | `brew install --cask libreoffice` |
| **Pandoc** | Markdown → PDF | `brew install pandoc` |
| **ImageMagick** | 图片格式转换/压缩 | `brew install imagemagick` |
| **FFmpeg** | 视频/音频处理 | `brew install ffmpeg` |

<details>
<summary>📦 Ubuntu / Debian 安装命令</summary>

```bash
sudo apt-get update
sudo apt-get install -y \
  poppler-utils \
  libreoffice-core libreoffice-writer libreoffice-calc libreoffice-impress \
  pandoc \
  imagemagick \
  ffmpeg
```

</details>

### 2. 配置 LLM Provider

编辑 `configs/config.yaml`，选择 LLM Provider 并设置对应的环境变量：

```bash
# 根据 active_provider 设置对应的 API Key
export OPENROUTER_API_KEY="your-api-key"
# 或
export DEEPSEEK_API_KEY="your-api-key"
export OPENAI_API_KEY="your-api-key"
export HUNYUAN_API_KEY="your-api-key"
# Ollama 无需 API Key，需本地启动 ollama serve
```

### 3. 编译运行

```bash
# 编译并运行
make run

# 或开发模式（go run，无需预编译）
make run-dev
```

服务启动后默认监听 `127.0.0.1:8080`。

### 4. 打开 Web UI

```bash
open test-ui.html
```

---

## 🔌 支持的 LLM Provider

所有 Provider 均通过 **OpenAI 兼容 API** 统一接入：

| Provider | 模型 | 特点 |
|----------|------|------|
| **hunyuan** | `hunyuan-standard` | 腾讯混元大模型 |
| **deepseek** | `deepseek-chat` | 性价比高，中文能力强 |
| **openai** | `gpt-4o-mini` | OpenAI 官方 |
| **ollama** | `qwen2.5:7b` | 本地部署，完全离线 |
| **openrouter** | `stepfun/step-3.5-flash:free` | 聚合多家模型，部分免费 |

---

## 📋 支持的文件格式

### 文本提取

| 分类 | 支持格式 | 提取方式 |
|------|----------|----------|
| 纯文本 | `.txt` `.log` `.csv` `.json` `.xml` `.html` `.htm` | 直接读取 |
| Markdown | `.md` `.markdown` | 直接读取 |
| PDF | `.pdf` | pdftotext（poppler-utils） |
| Office | `.doc` `.docx` `.xls` `.xlsx` `.ppt` `.pptx` `.rtf` | LibreOffice headless |

### 格式转换

| 转换类型 | 源格式 | 目标格式 | 外部工具 |
|----------|--------|----------|----------|
| 文档 → PDF | `.doc` `.docx` | `.pdf` | LibreOffice |
| Markdown → PDF | `.md` `.markdown` | `.pdf` | Pandoc（三级 fallback） |
| PPT → PDF | `.ppt` `.pptx` | `.pdf` | LibreOffice |
| 图片互转 | `.png` `.jpg` `.webp` `.bmp` `.tiff` `.svg` `.heic` | 互相转换 | ImageMagick |
| 视频 → 音频 | `.mp4` `.avi` `.mkv` `.mov` 等 | `.mp3` `.aac` `.wav` `.flac` `.ogg` | FFmpeg |

---

## 📖 API 接口文档

| 端点 | 方法 | 功能 | 推荐度 |
|------|------|------|--------|
| `/api/v1/stream` | POST | SSE 流式对话（纯文本） | ⭐⭐⭐ |
| `/api/v1/summarize/stream` | POST | 文件上传 + SSE 流式处理 | ⭐⭐⭐ |
| `/api/v1/chat` | POST | 非流式对话 | ⭐⭐ |
| `/api/v1/summarize` | POST | 文件上传 + 非流式处理 | ⭐⭐ |
| `/api/v1/convert` | POST | 直接文件格式转换（绕过 Agent） | ⭐ |
| `/api/v1/convert/download` | GET | 下载转换结果文件 | — |
| `/health` | GET | 健康检查 | — |

### 文件上传请求（multipart/form-data）

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| `file` | file | ✅ | 上传的文件（最大 500MB） |
| `message` | string | ❌ | 用户指令（如 "生成 checklist"、"转成 PDF"） |
| `user_id` | string | ❌ | 用户 ID |
| `session_id` | string | ❌ | 会话 ID |
| `language` | string | ❌ | 输出语言（默认 `zh`） |

### cURL 示例

```bash
# Checklist 生成（Agent 自动选择 generate_checklist 工具）
curl -N -X POST http://localhost:8080/api/v1/summarize/stream \
  -F "file=@活动策划书.docx" \
  -F "message=帮我生成一份准备 checklist"

# 文件摘要（Agent 自动选择 extract_text + preprocess_text 工具）
curl -N -X POST http://localhost:8080/api/v1/summarize/stream \
  -F "file=@report.pdf" \
  -F "message=帮我总结这个文件的要点"

# 格式转换（Agent 自动选择 convert_file 工具）
curl -N -X POST http://localhost:8080/api/v1/summarize/stream \
  -F "file=@report.docx" \
  -F "message=帮我把这个文件转成 PDF"
```

### SSE 事件类型

| type | 含义 | 说明 |
|------|------|------|
| `status` | 状态更新 | 文件上传成功、处理进度 |
| `tool_call` | 工具调用 | Agent/LLM 决定调用某个工具 |
| `tool_response` | 工具响应 | 工具执行结果 |
| `content` | 内容增量 | LLM 输出的文本片段（增量拼接） |
| `error` | 错误 | 处理过程中的错误信息 |

---

## 🔧 关键技术方案

### 1. 统一 Agent Function Calling 架构

```go
// upload_handler.go — 所有文件上传请求统一走 Agent
eventChan := svc.bundle.RunWithRetry(ctx, agentpkg.RunParams{
    UserID:    userID,
    SessionID: sessionID,
    Message:   userMessage,
})
```

**核心理念**：不再做意图路由分发，所有请求统一交给 Agent 主循环，由 LLM 通过 Function Calling 自动判断调用哪个 Tool。

### 2. generate_checklist 端到端工具

`generate_checklist` 是一个端到端 Tool，内部自行完成完整的 Checklist 生成流程：

```
generate_checklist 工具内部：
  Step1: extract_text（调用 Extractor 提取文件文本）
  Step2: 智能预处理（3 种策略选择）
  Step3: 独立 LLM 调用（使用 checklist_tool_internal.tmpl）
  → 返回完整 Markdown Checklist
```

三种文本预处理策略：
| 文本长度 | 策略 | 处理方式 |
|---------|------|---------|
| ≤ 30K 字符 | `full` | 全文直接送入 LLM |
| 30K ~ 100K | `smart_truncate` | 段落评分 + Top-N 筛选 |
| > 100K | `chunked_merge` | 关键词过滤 + 分段合并 |

### 3. 双层 LLM 调用

| 层级 | 使用场景 | 调用方式 |
|------|---------|---------|
| Agent 框架层 | 多轮推理、Tool 选择、最终回复 | `trpc-agent-go` Runner 管理 |
| Tool 内部层 | `generate_checklist` 内容生成 | `llmclient.Client` 独立调用 |

### 4. LLM Client 抽象层

```go
// llmclient.Client — 脱离 Agent 框架的独立 LLM 调用
client := llmclient.New(providerCfg, retryCfg)
resp, err := client.Chat(ctx, ChatRequest{...})       // 非流式
deltaCh, err := client.ChatStream(ctx, ChatRequest{...}) // 流式
```

- 内置**指数退避重试**：429/5xx/网络错误自动重试
- 供 `generate_checklist` 工具内部使用

### 5. Tool 自注册 + Agent 工厂

新增 Tool 只需 **1 个文件**：

```go
// internal/tools/my_new_tool.go
func init() {
    registry.Register(registry.ToolRegistration{
        Name:    "my_new_tool",
        Scenes:  []string{"file_analysis"},
        Factory: func(cfg *config.Config, store *storage.TempFileStore) (tool.Tool, error) { ... },
    })
}
```

### 6. 双层重试机制

| 层级 | 实现 | 策略 |
|------|------|------|
| Agent 级 | `agent/retry.go` RunWithRetry | 指数退避 + 事件流探测 |
| LLM Client 级 | `llmclient/client.go` | 429/5xx/网络错误自动重试 |

### 7. 策略模式 + 路由器

Extractor 和 Converter 均采用策略模式，按文件扩展名自动路由。新增格式支持只需实现接口并注册，无需修改已有代码（开闭原则）。

### 8. 统一临时文件管理

```
上传文件 → 保存到 temp_dir → Agent + Tool 处理 → 30 分钟后自动清理
                                                   ↑
                                  TempFileStore 后台协程每 5 分钟扫描过期文件
```

---

## ⚙️ 配置说明

### `configs/config.yaml` — 业务配置

核心配置项：

```yaml
server:
  port: 8080
  max_upload_size_mb: 500

binary:                              # 外部工具路径
  libreoffice_path: "soffice"
  pandoc_path: "pandoc"
  pdftotext_path: "pdftotext"
  imagemagick_path: "convert"
  ffmpeg_path: "ffmpeg"
  temp_dir: "/tmp/file-agent"

llm:
  active_provider: "openrouter"     # hunyuan / deepseek / openai / ollama / openrouter
  retry:
    max_retries: 3
    initial_interval_s: 2
    max_interval_s: 30
    multiplier: 2.0
```

### `configs/trpc_go.yaml` — 框架配置

```yaml
server:
  service:
    - name: trpc.fileagent.server.agent
      ip: 127.0.0.1
      port: 8080
      timeout: 300000   # 5 分钟超时
client:
  timeout: 300000
```

### 环境变量

| 变量名 | 说明 | 必填 |
|--------|------|------|
| `CONFIG_PATH` | 业务配置文件路径 | 否（默认 `configs/config.yaml`） |
| `TRPC_CONF_PATH` | tRPC 框架配置路径 | 否（默认 `configs/trpc_go.yaml`） |
| `OPENROUTER_API_KEY` | OpenRouter API Key | 取决于 active_provider |
| `DEEPSEEK_API_KEY` | DeepSeek API Key | 取决于 active_provider |
| `OPENAI_API_KEY` | OpenAI API Key | 取决于 active_provider |
| `HUNYUAN_API_KEY` | 腾讯混元 API Key | 取决于 active_provider |

---

## 📌 Makefile 命令速查

| 命令 | 说明 |
|------|------|
| `make build` | 编译到 `./bin/file-agent` |
| `make run` | 编译并运行 |
| `make run-dev` | 开发模式运行（go run） |
| `make test-unit` | 运行单元测试 |
| `make test-e2e` | 运行端到端测试 |
| `make test-all` | 运行全部测试 |
| `make test-cover` | 生成覆盖率报告 |
| `make docker-build` | 构建 Docker 镜像 |
| `make docker-run` | 运行 Docker 容器 |
| `make lint` | 代码静态检查 |
| `make fmt` | 代码格式化 |
| `make tidy` | 整理 Go 依赖 |
| `make clean` | 清理构建产物 |

---

## 🐳 Docker 部署

```bash
make docker-build
docker run -d -p 8080:8080 -e OPENROUTER_API_KEY="your-key" file-agent:latest
```

Dockerfile 使用多阶段构建：Builder（`golang:1.21-alpine`） + Runtime（`ubuntu:22.04` + 全部系统依赖 + CJK 字体）。

---

## 🧪 测试

```bash
make test-unit   # 单元测试（无需 API Key）
make test-e2e    # 端到端测试（需要 API Key + 系统依赖）
make test-all    # 全部测试
make test-cover  # 覆盖率报告
```

---

## 🗺️ 开发指南

### 新增 Tool

只需 **1 个文件**，零修改已有代码：

1. 在 `internal/tools/` 新增文件，`init()` 中调用 `registry.Register()`
2. Tool 自动注入到 Agent，LLM 会在合适的时候调用它

### 新增文件格式支持

1. **提取**：在 `internal/extractor/` 实现 `Extractor` 接口，注册到 Router
2. **转换**：在 `internal/converter/` 实现 `Converter` 接口，注册到 Router

### 新增 Prompt 场景

1. 在 `configs/prompts/` 新增 `.tmpl` 模板文件
2. Prompt Builder 会自动发现并加载（base + scene 拼接模式）

---

## 📝 License

Internal use only.
