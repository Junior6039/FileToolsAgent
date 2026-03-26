package tools

import (
	"context"
	"strings"
	"testing"
)

// ---- preprocessText 主函数测试 ----

func TestPreprocessText_EmptyText(t *testing.T) {
	svc := NewChecklistService()
	result, err := svc.preprocessText(context.Background(), "", "test.docx")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Success {
		t.Error("expected Success=false for empty text")
	}
	if !strings.Contains(result.Error, "文本内容为空") {
		t.Errorf("expected error about empty text, got: %s", result.Error)
	}
}

func TestPreprocessText_WhitespaceOnly(t *testing.T) {
	svc := NewChecklistService()
	result, err := svc.preprocessText(context.Background(), "   \n\n  \t  ", "test.docx")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Success {
		t.Error("expected Success=false for whitespace-only text")
	}
}

func TestPreprocessText_ShortText(t *testing.T) {
	svc := NewChecklistService()
	result, err := svc.preprocessText(context.Background(), "这是一个很短的文本", "test.docx")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Success {
		t.Error("expected Success=false for short text (< 50 chars)")
	}
	if !strings.Contains(result.Error, "文件内容过少") {
		t.Errorf("expected error about short text, got: %s", result.Error)
	}
}

func TestPreprocessText_FullStrategy(t *testing.T) {
	// 生成一个 1000 字符的文本（含关键词）
	text := strings.Repeat("这是一段关于活动材料准备的内容，需要采购物料和设备。", 20)
	svc := NewChecklistService()
	result, err := svc.preprocessText(context.Background(), text, "test.docx")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Success {
		t.Fatalf("expected Success=true, got error: %s", result.Error)
	}
	if result.Strategy != strategyFull {
		t.Errorf("expected strategy=%s, got %s", strategyFull, result.Strategy)
	}
	if result.ProcessedText != text {
		t.Error("expected ProcessedText == original text for full strategy")
	}
	if result.OriginalLength != result.ProcessedLength {
		t.Errorf("expected OriginalLength==ProcessedLength, got %d vs %d", result.OriginalLength, result.ProcessedLength)
	}
	if result.ProcessingNote != "" {
		t.Error("expected no ProcessingNote for full strategy")
	}
}

func TestPreprocessText_SmartTruncateStrategy(t *testing.T) {
	// 生成一个 > 30K 但 ≤ 100K rune 的文本
	var builder strings.Builder
	for i := 0; i < 1100; i++ {
		builder.WriteString("这是一段关于项目背景和历史发展的描述文字，与材料清单无关。\n\n")
	}
	// 穿插一些含关键词的段落
	builder.WriteString("物料清单：横幅×1、签到表×2、马克笔×10。\n\n")
	builder.WriteString("场地准备：预约教学楼B201，确认使用时间。\n\n")
	builder.WriteString("人员分工：主持人负责主持稿，摄影负责准备相机。\n\n")

	text := builder.String()
	svc := NewChecklistService()
	result, err := svc.preprocessText(context.Background(), text, "long_plan.docx")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Success {
		t.Fatalf("expected Success=true, got error: %s", result.Error)
	}
	if result.Strategy != strategySmartTruncate {
		t.Errorf("expected strategy=%s, got %s", strategySmartTruncate, result.Strategy)
	}
	if result.ProcessedLength > checklistMaxFullText*110/100 { // 允许 10% 容差
		t.Errorf("expected ProcessedLength ≤ %d, got %d", checklistMaxFullText, result.ProcessedLength)
	}
	if result.ProcessingNote == "" {
		t.Error("expected ProcessingNote for smart_truncate strategy")
	}
	// 验证关键段落被保留
	if !strings.Contains(result.ProcessedText, "物料清单") {
		t.Error("expected processed text to contain '物料清单' keyword paragraph")
	}
}

func TestPreprocessText_ChunkedMergeStrategy(t *testing.T) {
	// 生成一个 > 100K rune 的文本
	var builder strings.Builder
	for i := 0; i < 3500; i++ {
		builder.WriteString("这是一段关于项目背景和历史发展的描述文字，与材料清单无关。\n\n")
	}
	// 穿插关键词段落
	builder.WriteString("需要采购的材料：横幅、签到表、马克笔、奖品等物料。\n\n")
	builder.WriteString("活动时间安排：3月1日完成物料采购，3月3日确认人员名单。\n\n")

	text := builder.String()
	svc := NewChecklistService()
	result, err := svc.preprocessText(context.Background(), text, "very_long_plan.docx")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Success {
		t.Fatalf("expected Success=true, got error: %s", result.Error)
	}
	if result.Strategy != strategyChunkedMerge {
		t.Errorf("expected strategy=%s, got %s", strategyChunkedMerge, result.Strategy)
	}
	if result.ProcessingNote == "" {
		t.Error("expected ProcessingNote for chunked_merge strategy")
	}
	// 验证关键段落被保留
	if !strings.Contains(result.ProcessedText, "材料") {
		t.Error("expected processed text to contain '材料' keyword paragraph")
	}
}

// ---- scoreParagraph 测试 ----

func TestScoreParagraph_WithKeywords(t *testing.T) {
	tests := []struct {
		name      string
		paragraph string
		minScore  int
	}{
		{
			name:      "含材料关键词",
			paragraph: "活动材料清单：横幅、马克笔、签到表",
			minScore:  9, // 材料(5) + 清单(4)
		},
		{
			name:      "含准备关键词",
			paragraph: "准备事项：场地布置、设备调试",
			minScore:  11, // 准备(5) + 场地(3) + 布置(3)
		},
		{
			name:      "含英文关键词",
			paragraph: "Material checklist for the event prepare supplies",
			minScore:  18, // material(5) + checklist(4) + prepare(5) + supplies(4)
		},
		{
			name:      "多个关键词",
			paragraph: "物料采购清单：设备、道具、用品，预算费用合计",
			minScore:  20, // 物料(5)+采购(4)+清单(4)+设备(3)+道具(3)+用品(3)+预算(2)+费用(2)
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			score := scoreParagraph(tt.paragraph)
			if score < tt.minScore {
				t.Errorf("expected score ≥ %d, got %d", tt.minScore, score)
			}
		})
	}
}

func TestScoreParagraph_NoKeywords(t *testing.T) {
	score := scoreParagraph("这是一段完全无关的文字内容，描述了项目的历史背景和发展方向。")
	if score != 0 {
		t.Errorf("expected score=0 for paragraph without keywords, got %d", score)
	}
}

// ---- splitIntoParagraphs 测试 ----

func TestSplitIntoParagraphs_DoubleNewline(t *testing.T) {
	text := "第一段内容\n\n第二段内容\n\n第三段内容\n\n第四段内容"
	paragraphs := splitIntoParagraphs(text)
	if len(paragraphs) != 4 {
		t.Errorf("expected 4 paragraphs, got %d", len(paragraphs))
	}
	if paragraphs[0] != "第一段内容" {
		t.Errorf("expected first paragraph = '第一段内容', got '%s'", paragraphs[0])
	}
}

func TestSplitIntoParagraphs_SingleNewline(t *testing.T) {
	text := "第一行\n第二行\n\n第三行\n第四行"
	paragraphs := splitIntoParagraphs(text)
	if len(paragraphs) < 2 {
		t.Errorf("expected at least 2 paragraphs, got %d", len(paragraphs))
	}
}

func TestSplitIntoParagraphs_FewParagraphs(t *testing.T) {
	text := "第一行\n第二行\n第三行\n\n第四行"
	paragraphs := splitIntoParagraphs(text)
	if len(paragraphs) < 2 {
		t.Errorf("expected at least 2 paragraphs, got %d", len(paragraphs))
	}
}

func TestSplitIntoParagraphs_EmptyLines(t *testing.T) {
	text := "\n\n\n第一段\n\n\n\n第二段\n\n\n"
	paragraphs := splitIntoParagraphs(text)
	if len(paragraphs) != 2 {
		t.Errorf("expected 2 paragraphs (ignoring empty), got %d: %v", len(paragraphs), paragraphs)
	}
}

// ---- ChunkedMerge 无关键词 fallback 测试 ----

func TestPreprocessText_ChunkedMerge_NoKeywords(t *testing.T) {
	// 生成 > 100K rune 但完全不含关键词的文本
	var builder strings.Builder
	for i := 0; i < 4200; i++ {
		builder.WriteString("这是一段完全不包含任何目标词汇的普通文字描述。\n\n")
	}

	text := builder.String()
	svc := NewChecklistService()
	result, err := svc.preprocessText(context.Background(), text, "test.docx")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Success {
		t.Fatalf("expected Success=true (fallback), got error: %s", result.Error)
	}
	if result.Strategy != strategyChunkedMerge {
		t.Errorf("expected strategy=%s, got %s", strategyChunkedMerge, result.Strategy)
	}
	// fallback 到前 maxFullText 字符
	if result.ProcessedLength > checklistMaxFullText+10 {
		t.Errorf("expected ProcessedLength ≤ %d for fallback, got %d", checklistMaxFullText, result.ProcessedLength)
	}
}
