package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"file-agent/internal/config"
	"file-agent/internal/llmclient"
	"file-agent/internal/logger"
	"file-agent/internal/registry"
	"file-agent/internal/storage"

	"go.uber.org/zap"

	"trpc.group/trpc-go/trpc-agent-go/tool"
	"trpc.group/trpc-go/trpc-agent-go/tool/function"
)

// ---- init 自注册 ----

func init() {
	registry.Register(registry.ToolRegistration{
		Name:        "generate_checklist",
		Description: "从活动策划书/竞赛方案等文档中直接生成完整的 Markdown Checklist",
		Scenes:      []string{"checklist", "file_analysis"},
		Factory:     newGenerateChecklistTool,
	})
}

func newGenerateChecklistTool(cfg *config.Config, store *storage.TempFileStore) (tool.Tool, error) {
	// 构建端到端 Checklist 服务（内含 extract_text + 预处理 + LLM 生成）
	svc, err := NewChecklistEndToEndService(cfg)
	if err != nil {
		return nil, fmt.Errorf("创建 ChecklistEndToEndService 失败: %w", err)
	}

	return function.NewStreamableFunctionTool[GenerateChecklistE2EArgs, GenerateChecklistE2EResult](
		svc.GenerateChecklistEndToEndStream,
		function.WithName("generate_checklist"),
		function.WithDescription(
			"从文件直接生成完整的 Markdown Checklist（端到端工具）。"+
				"内部自动完成：1.文本提取 2.关键段落智能筛选 3.调用LLM生成带时间线的分类清单。"+
				"输入文件路径和文件名，返回最终的 Markdown Checklist。"+
				"适用于活动策划书、竞赛方案、会议安排等需要提取准备事项的文档。",
		),
	), nil
}

// ---- 常量定义 ----

const (
	// 文本长度阈值（按 rune 计）
	checklistMaxFullText   = 30000  // ≤ 30K: 全文送入
	checklistMaxSmartTrunc = 100000 // 30K ~ 100K: 智能截断
	checklistMinTextLength = 50     // 最小文本长度

	// 处理策略标识
	strategyFull          = "full"
	strategySmartTruncate = "smart_truncate"
	strategyChunkedMerge  = "chunked_merge"
)

// checklistKeywords 用于智能截断的关键词及其权重
var checklistKeywords = map[string]int{
	// 中文核心关键词
	"材料": 5, "准备": 5, "物料": 5,
	"清单": 4, "采购": 4,
	"布置": 3, "时间": 3, "负责": 3, "分工": 3,
	"设备": 3, "场地": 3, "道具": 3, "用品": 3, "器材": 3,
	"工具": 2, "预算": 2, "费用": 2,
	"人员": 2, "流程": 2, "安排": 2,
	// 英文关键词
	"material": 5, "prepare": 5, "supplies": 4,
	"checklist": 4, "equipment": 3, "schedule": 3,
	"budget": 2, "venue": 3,
}

// ---- 端到端 Checklist 入参/出参 ----

// GenerateChecklistE2EArgs 端到端 Checklist 生成工具的输入参数
type GenerateChecklistE2EArgs struct {
	// 文件在服务器上的路径
	FilePath string `json:"file_path" jsonschema:"description=要提取 Checklist 的文件路径（服务器上的临时文件路径）"`
	// 原始文件名（用于 Checklist 标题）
	FileName string `json:"file_name" jsonschema:"description=原始文件名，用于生成 Checklist 标题"`
}

// GenerateChecklistE2EResult 端到端 Checklist 生成工具的输出结果
type GenerateChecklistE2EResult struct {
	// 最终生成的 Markdown Checklist
	Checklist string `json:"checklist"`
	// 处理统计信息
	OriginalTextLength  int    `json:"original_text_length"`  // 原始文本长度
	ProcessedTextLength int    `json:"processed_text_length"` // 预处理后文本长度
	Strategy            string `json:"strategy"`              // 使用的预处理策略
	// 是否成功
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

// ---- 端到端 Service 定义 ----

// ChecklistEndToEndService 端到端 Checklist 生成服务
// 内部编排：extract_text → 预处理（智能截断）→ LLM 生成 Markdown Checklist
type ChecklistEndToEndService struct {
	extractorSvc *FileExtractorService
	checklistSvc *ChecklistService
	llmClient    *llmclient.Client
	systemPrompt string // Tool 内部专用的 System Prompt（从 checklist_tool_internal.tmpl 加载）
	cfg          *config.Config
	log          *zap.Logger
}

// NewChecklistEndToEndService 创建端到端 Checklist 服务
func NewChecklistEndToEndService(cfg *config.Config) (*ChecklistEndToEndService, error) {
	// 创建文本提取服务
	extractorSvc := NewFileExtractorService(cfg.Binary)

	// 创建预处理服务
	checklistSvc := NewChecklistService()

	// 创建 LLM Client
	providerCfg, err := cfg.GetActiveProvider()
	if err != nil {
		return nil, fmt.Errorf("获取 LLM Provider 配置失败: %w", err)
	}
	llmRetryCfg := llmclient.RetryConfigFromConfig(cfg.LLM.Retry)
	llmClient := llmclient.New(providerCfg, llmRetryCfg)

	// 加载 Tool 内部专用的 Checklist System Prompt
	// 注意：这里不使用 promptBuilder.Build("checklist")，因为那会拼接 base.tmpl（面向 Agent 的 System Prompt）
	// Tool 内部 LLM 只需要 Checklist 格式指令，不需要 Agent 层面的意图识别/核心能力等内容
	promptPath := filepath.Join(cfg.Prompt.Dir, "checklist_tool_internal.tmpl")
	promptBytes, err := os.ReadFile(promptPath)
	if err != nil {
		return nil, fmt.Errorf("加载 Checklist Tool 内部 Prompt 失败 [%s]: %w", promptPath, err)
	}
	systemPrompt := string(promptBytes)

	return &ChecklistEndToEndService{
		extractorSvc: extractorSvc,
		checklistSvc: checklistSvc,
		llmClient:    llmClient,
		systemPrompt: systemPrompt,
		cfg:          cfg,
		log:          logger.Named("tool.generate_checklist"),
	}, nil
}

// GenerateChecklistEndToEnd 端到端 Checklist 生成（Tool 处理函数）
// 内部确定性编排：extract_text → 预处理 → LLM 生成
func (s *ChecklistEndToEndService) GenerateChecklistEndToEnd(ctx context.Context, args GenerateChecklistE2EArgs) (GenerateChecklistE2EResult, error) {
	s.log.Info("Checklist 端到端生成开始",
		zap.String("file_path", args.FilePath),
		zap.String("file_name", args.FileName),
	)

	// Step 1: 提取文本
	s.log.Info("Step 1: 提取文本")
	extractResult, err := s.extractorSvc.ExtractText(ctx, ExtractTextArgs{
		FilePath: args.FilePath,
	})
	if err != nil {
		return GenerateChecklistE2EResult{
			Success: false,
			Error:   fmt.Sprintf("文本提取出错: %v", err),
		}, nil
	}
	if !extractResult.Success {
		return GenerateChecklistE2EResult{
			Success: false,
			Error:   fmt.Sprintf("文本提取失败: %s", extractResult.Error),
		}, nil
	}
	s.log.Info("Step 1 完成",
		zap.Int("text_len", extractResult.TextLength),
		zap.String("file_type", extractResult.FileType),
	)

	// Step 2: 预处理（智能截断/关键段落筛选）
	s.log.Info("Step 2: 预处理文本")
	preprocessResult, err := s.checklistSvc.preprocessText(ctx, extractResult.Text, args.FileName)
	if err != nil {
		return GenerateChecklistE2EResult{
			Success: false,
			Error:   fmt.Sprintf("预处理出错: %v", err),
		}, nil
	}
	if !preprocessResult.Success {
		return GenerateChecklistE2EResult{
			Success: false,
			Error:   fmt.Sprintf("预处理失败: %s", preprocessResult.Error),
		}, nil
	}
	s.log.Info("Step 2 完成",
		zap.String("strategy", preprocessResult.Strategy),
		zap.Int("processed_len", preprocessResult.ProcessedLength),
	)

	// Step 3: 构建 Prompt + 调用 LLM 生成 Checklist
	s.log.Info("Step 3: 调用 LLM 生成 Checklist")

	userMessage := buildChecklistUserMessage(args.FileName, preprocessResult)

	providerCfg, err := s.cfg.GetActiveProvider()
	if err != nil {
		return GenerateChecklistE2EResult{
			Success: false,
			Error:   fmt.Sprintf("获取 LLM 配置失败: %v", err),
		}, nil
	}

	chatResp, err := s.llmClient.Chat(ctx, llmclient.ChatRequest{
		SystemPrompt: s.systemPrompt,
		UserMessage:  userMessage,
		MaxTokens:    providerCfg.MaxTokens,
		Temperature:  providerCfg.Temperature,
	})
	if err != nil {
		return GenerateChecklistE2EResult{
			Success: false,
			Error:   fmt.Sprintf("LLM 生成失败: %v", err),
		}, nil
	}

	s.log.Info("Step 3 完成",
		zap.Int("checklist_len", len(chatResp.Content)),
	)

	s.log.Info("✅ Checklist 端到端生成完成",
		zap.Int("original_text_len", preprocessResult.OriginalLength),
		zap.Int("processed_text_len", preprocessResult.ProcessedLength),
		zap.String("strategy", preprocessResult.Strategy),
		zap.Int("checklist_len", len(chatResp.Content)),
	)

	return GenerateChecklistE2EResult{
		Checklist:           chatResp.Content,
		OriginalTextLength:  preprocessResult.OriginalLength,
		ProcessedTextLength: preprocessResult.ProcessedLength,
		Strategy:            preprocessResult.Strategy,
		Success:             true,
	}, nil
}

// GenerateChecklistEndToEndStream 端到端 Checklist 流式生成（StreamableTool 处理函数）
// Step 1/2 同步执行（文本提取+预处理），Step 3 流式输出 LLM 生成的 Checklist
func (s *ChecklistEndToEndService) GenerateChecklistEndToEndStream(ctx context.Context, args GenerateChecklistE2EArgs) (*tool.StreamReader, error) {
	s.log.Info("Checklist 端到端流式生成开始",
		zap.String("file_path", args.FilePath),
		zap.String("file_name", args.FileName),
	)

	// Step 1: 提取文本（同步）
	s.log.Info("Step 1: 提取文本")
	extractResult, err := s.extractorSvc.ExtractText(ctx, ExtractTextArgs{
		FilePath: args.FilePath,
	})
	if err != nil {
		return nil, fmt.Errorf("文本提取出错: %v", err)
	}
	if !extractResult.Success {
		return nil, fmt.Errorf("文本提取失败: %s", extractResult.Error)
	}
	s.log.Info("Step 1 完成",
		zap.Int("text_len", extractResult.TextLength),
		zap.String("file_type", extractResult.FileType),
	)

	// Step 2: 预处理（同步）
	s.log.Info("Step 2: 预处理文本")
	ppResult, err := s.checklistSvc.preprocessText(ctx, extractResult.Text, args.FileName)
	if err != nil {
		return nil, fmt.Errorf("预处理出错: %v", err)
	}
	if !ppResult.Success {
		return nil, fmt.Errorf("预处理失败: %s", ppResult.Error)
	}
	s.log.Info("Step 2 完成",
		zap.String("strategy", ppResult.Strategy),
		zap.Int("processed_len", ppResult.ProcessedLength),
	)

	// Step 3: 构建 Prompt + 流式调用 LLM
	s.log.Info("Step 3: 流式调用 LLM 生成 Checklist")

	userMessage := buildChecklistUserMessage(args.FileName, ppResult)

	providerCfg, err := s.cfg.GetActiveProvider()
	if err != nil {
		return nil, fmt.Errorf("获取 LLM 配置失败: %v", err)
	}

	deltaChan, err := s.llmClient.ChatStream(ctx, llmclient.ChatRequest{
		SystemPrompt: s.systemPrompt,
		UserMessage:  userMessage,
		MaxTokens:    providerCfg.MaxTokens,
		Temperature:  providerCfg.Temperature,
	})
	if err != nil {
		return nil, fmt.Errorf("LLM 流式调用失败: %v", err)
	}

	// 创建 Stream 管道：Writer 写入 → Reader 被框架消费
	stream := tool.NewStream(64)

	// 启动后台 goroutine：从 LLM deltaChan 读取并写入 StreamWriter
	go func() {
		defer stream.Writer.Close()

		var totalLen int
		for delta := range deltaChan {
			if delta.Error != nil {
				s.log.Error("LLM 流式输出错误", zap.Error(delta.Error))
				stream.Writer.Send(tool.StreamChunk{}, delta.Error)
				return
			}
			if delta.Content != "" {
				totalLen += len(delta.Content)
				closed := stream.Writer.Send(tool.StreamChunk{
					Content: delta.Content,
				}, nil)
				if closed {
					s.log.Warn("Stream 已被下游关闭，停止写入")
					return
				}
			}
			if delta.Done {
				break
			}
		}

		s.log.Info("✅ Checklist 流式生成完成",
			zap.Int("original_text_len", ppResult.OriginalLength),
			zap.Int("processed_text_len", ppResult.ProcessedLength),
			zap.String("strategy", ppResult.Strategy),
			zap.Int("checklist_len", totalLen),
		)
	}()

	return stream.Reader, nil
}

// buildChecklistUserMessage 构建发给 LLM 的用户消息
func buildChecklistUserMessage(fileName string, result preprocessResult) string {
	var builder strings.Builder

	builder.WriteString("请根据以下文档内容，生成一份完整的准备 Checklist。\n\n")
	builder.WriteString(fmt.Sprintf("文件名: %s\n\n", fileName))

	if result.ProcessingNote != "" {
		builder.WriteString(fmt.Sprintf("处理说明: %s\n\n", result.ProcessingNote))
	}

	builder.WriteString("文档内容:\n")
	builder.WriteString(result.ProcessedText)

	return builder.String()
}

// ---- 预处理结果（内部类型）----

// preprocessResult 预处理结果
type preprocessResult struct {
	ProcessedText   string
	OriginalLength  int
	ProcessedLength int
	Strategy        string
	ProcessingNote  string
	Success         bool
	Error           string
}

// PreprocessTestResult 公开的预处理结果（供外部测试使用）
type PreprocessTestResult struct {
	ProcessedText   string
	OriginalLength  int
	ProcessedLength int
	Strategy        string
	ProcessingNote  string
	Success         bool
	Error           string
}

// PreprocessTextForTest 公开的预处理方法（供外部测试调用）
func (s *ChecklistService) PreprocessTextForTest(ctx context.Context, text string, fileName string) (PreprocessTestResult, error) {
	result, err := s.preprocessText(ctx, text, fileName)
	if err != nil {
		return PreprocessTestResult{}, err
	}
	return PreprocessTestResult{
		ProcessedText:   result.ProcessedText,
		OriginalLength:  result.OriginalLength,
		ProcessedLength: result.ProcessedLength,
		Strategy:        result.Strategy,
		ProcessingNote:  result.ProcessingNote,
		Success:         result.Success,
		Error:           result.Error,
	}, nil
}

// ---- ChecklistService（预处理服务，保留原有逻辑）----

// ChecklistService Checklist 预处理服务
type ChecklistService struct {
	maxFullText   int
	maxSmartTrunc int
}

// NewChecklistService 创建 Checklist 预处理服务
func NewChecklistService() *ChecklistService {
	return &ChecklistService{
		maxFullText:   checklistMaxFullText,
		maxSmartTrunc: checklistMaxSmartTrunc,
	}
}

// preprocessText 对文本进行智能预处理（截断/分段），返回处理后文本
func (s *ChecklistService) preprocessText(ctx context.Context, text string, fileName string) (preprocessResult, error) {
	log := logger.Named("tool.generate_checklist.preprocess")
	log.Info("开始预处理",
		zap.Int("text_len", len(text)),
		zap.String("file_name", fileName),
	)

	// 1. 基本校验
	if strings.TrimSpace(text) == "" {
		return preprocessResult{
			Success: false,
			Error:   "文本内容为空，无法生成 Checklist",
		}, nil
	}

	textLen := utf8.RuneCountInString(text)
	if textLen < checklistMinTextLength {
		return preprocessResult{
			Success: false,
			Error:   fmt.Sprintf("文件内容过少（%d 字符），无法生成有意义的 Checklist", textLen),
		}, nil
	}

	// 2. 根据文本长度选择处理策略
	var result preprocessResult

	switch {
	case textLen <= s.maxFullText:
		result = s.handleFullText(text, textLen)
	case textLen <= s.maxSmartTrunc:
		result = s.handleSmartTruncate(text, textLen)
	default:
		result = s.handleChunkedMerge(text, textLen)
	}

	log.Info("预处理完成",
		zap.String("strategy", result.Strategy),
		zap.Int("original_len", result.OriginalLength),
		zap.Int("processed_len", result.ProcessedLength),
	)

	return result, nil
}

// ---- 三种处理策略（保留原有逻辑）----

// handleFullText 策略 A: 全文直接返回（≤ 30K 字符）
func (s *ChecklistService) handleFullText(text string, textLen int) preprocessResult {
	return preprocessResult{
		ProcessedText:   text,
		OriginalLength:  textLen,
		ProcessedLength: textLen,
		Strategy:        strategyFull,
		Success:         true,
	}
}

// handleSmartTruncate 策略 B: 智能截断（30K ~ 100K 字符）
func (s *ChecklistService) handleSmartTruncate(text string, textLen int) preprocessResult {
	paragraphs := splitIntoParagraphs(text)

	type scoredParagraph struct {
		text  string
		score int
		index int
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

	sort.Slice(scored, func(i, j int) bool {
		return scored[i].score > scored[j].score
	})

	var selected []scoredParagraph
	totalChars := 0
	for _, sp := range scored {
		pLen := utf8.RuneCountInString(sp.text)
		if totalChars+pLen > s.maxFullText {
			if len(selected) > 0 {
				continue
			}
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

	sort.Slice(selected, func(i, j int) bool {
		return selected[i].index < selected[j].index
	})

	var builder strings.Builder
	for i, sp := range selected {
		if i > 0 {
			builder.WriteString("\n\n")
		}
		builder.WriteString(sp.text)
	}

	processedText := builder.String()
	note := fmt.Sprintf("⚠️ 原文较长（%d 字符），已智能筛选关键段落提取，建议对照原文核实完整性", textLen)

	return preprocessResult{
		ProcessedText:   processedText,
		OriginalLength:  textLen,
		ProcessedLength: utf8.RuneCountInString(processedText),
		Strategy:        strategySmartTruncate,
		ProcessingNote:  note,
		Success:         true,
	}
}

// handleChunkedMerge 策略 C: 分段筛选 + 合并（> 100K 字符）
func (s *ChecklistService) handleChunkedMerge(text string, textLen int) preprocessResult {
	paragraphs := splitIntoParagraphs(text)

	var relevantParagraphs []string
	totalRelevantChars := 0
	for _, p := range paragraphs {
		if scoreParagraph(p) > 0 {
			relevantParagraphs = append(relevantParagraphs, p)
			totalRelevantChars += utf8.RuneCountInString(p)
		}
	}

	var processedText string
	if totalRelevantChars <= s.maxFullText {
		processedText = strings.Join(relevantParagraphs, "\n\n")
	} else {
		combinedRelevant := strings.Join(relevantParagraphs, "\n\n")
		truncResult := s.handleSmartTruncate(combinedRelevant, totalRelevantChars)
		processedText = truncResult.ProcessedText
	}

	if len(relevantParagraphs) == 0 {
		runes := []rune(text)
		if len(runes) > s.maxFullText {
			processedText = string(runes[:s.maxFullText])
		} else {
			processedText = text
		}
	}

	note := fmt.Sprintf("⚠️ 原文超长（%d 字符），已分段筛选关键内容并合并，建议对照原文核实", textLen)

	return preprocessResult{
		ProcessedText:   processedText,
		OriginalLength:  textLen,
		ProcessedLength: utf8.RuneCountInString(processedText),
		Strategy:        strategyChunkedMerge,
		ProcessingNote:  note,
		Success:         true,
	}
}

// ---- 辅助函数（保留原有逻辑）----

// splitIntoParagraphs 按空行或换行切分为段落
func splitIntoParagraphs(text string) []string {
	parts := strings.Split(text, "\n\n")

	var paragraphs []string
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			paragraphs = append(paragraphs, trimmed)
		}
	}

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
