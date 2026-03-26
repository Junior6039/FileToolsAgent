package tests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"file-agent/internal/tools"
)

// ====================================================================
// Checklist 半自动化评估脚本
//
// 评估维度（满分 100 分）：
//   1. 结构完整性（30分）：分类标题、checkbox 格式、时间节点分类
//   2. 内容丰富度（30分）：分类数量、条目数量、无重复
//   3. 格式规范性（20分）：数量标注、负责人标注、截止日期标注
//   4. 元数据合规（20分）：标题、免责声明、处理说明
// ====================================================================

// ChecklistEvalResult 评估结果
type ChecklistEvalResult struct {
	TotalScore int
	MaxScore   int

	// 结构完整性（30分）
	HasTitle             bool // 5分：有一级标题
	HasTimelineSection   bool // 10分：有时间节点分类
	CategoryCount        int  // 10分：分类数量 ≥3 得满分
	HasCheckboxFormat    bool // 5分：使用 - [ ] 格式

	// 内容丰富度（30分）
	TotalItems           int  // 10分：条目数 ≥10 得满分
	AvgItemsPerCategory  float64 // 10分：平均每类 ≥3 得满分
	HasNoDuplicates      bool // 10分：无重复条目

	// 格式规范性（20分）
	HasQuantityMarks     bool // 5分：有数量标注（×）
	HasPersonMarks       bool // 5分：有负责人标注
	HasDeadlineMarks     bool // 5分：有截止日期标注
	HasBoldDates         bool // 5分：时间节点中日期加粗

	// 元数据合规（20分）
	HasMainTitle         bool // 5分：有 📋 标题
	HasDisclaimer        bool // 5分：有免责声明
	HasCategoryDesc      bool // 5分：有分类描述（> 引用）
	HasProcessingNote    bool // 5分：如有截断，包含处理说明

	// 详细信息
	Categories   []string
	Items        []string
	Duplicates   []string
	Details      []string // 评分细节说明
}

// EvaluateChecklist 对 Checklist 文本进行自动化评估
func EvaluateChecklist(checklistText string, hasProcessingNote bool) ChecklistEvalResult {
	result := ChecklistEvalResult{
		MaxScore: 100,
	}

	lines := strings.Split(checklistText, "\n")

	// ---- 1. 结构完整性（30分）----

	// 1.1 有一级标题（5分）
	h1Re := regexp.MustCompile(`^#\s+📋`)
	for _, line := range lines {
		if h1Re.MatchString(strings.TrimSpace(line)) {
			result.HasTitle = true
			break
		}
	}
	if result.HasTitle {
		result.TotalScore += 5
		result.Details = append(result.Details, "✅ 一级标题 📋 (+5)")
	} else {
		result.Details = append(result.Details, "❌ 缺少一级标题 📋 (+0)")
	}

	// 1.2 有时间节点分类（10分）
	h2Re := regexp.MustCompile(`^##\s+`)
	timelineRe := regexp.MustCompile(`(?i)(时间节点|时间线|timeline|📅)`)
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if h2Re.MatchString(trimmed) {
			result.Categories = append(result.Categories, trimmed)
			if timelineRe.MatchString(trimmed) {
				result.HasTimelineSection = true
			}
		}
	}
	result.CategoryCount = len(result.Categories)

	if result.HasTimelineSection {
		result.TotalScore += 10
		result.Details = append(result.Details, "✅ 包含时间节点分类 (+10)")
	} else {
		result.Details = append(result.Details, "❌ 缺少时间节点分类 (+0)")
	}

	// 1.3 分类数量（10分）
	switch {
	case result.CategoryCount >= 5:
		result.TotalScore += 10
		result.Details = append(result.Details, fmt.Sprintf("✅ 分类数量 %d ≥ 5 (+10)", result.CategoryCount))
	case result.CategoryCount >= 3:
		result.TotalScore += 7
		result.Details = append(result.Details, fmt.Sprintf("⚠️ 分类数量 %d (3~4) (+7)", result.CategoryCount))
	case result.CategoryCount >= 1:
		result.TotalScore += 3
		result.Details = append(result.Details, fmt.Sprintf("⚠️ 分类数量 %d (1~2) (+3)", result.CategoryCount))
	default:
		result.Details = append(result.Details, "❌ 无分类 (+0)")
	}

	// 1.4 Checkbox 格式（5分）
	checkboxRe := regexp.MustCompile(`^-\s+\[\s*\]`)
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if checkboxRe.MatchString(trimmed) {
			result.HasCheckboxFormat = true
			result.Items = append(result.Items, trimmed)
		}
	}
	if result.HasCheckboxFormat {
		result.TotalScore += 5
		result.Details = append(result.Details, "✅ 使用 checkbox 格式 (+5)")
	} else {
		result.Details = append(result.Details, "❌ 未使用 checkbox 格式 (+0)")
	}
	result.TotalItems = len(result.Items)

	// ---- 2. 内容丰富度（30分）----

	// 2.1 条目总数（10分）
	switch {
	case result.TotalItems >= 15:
		result.TotalScore += 10
		result.Details = append(result.Details, fmt.Sprintf("✅ 条目数 %d ≥ 15 (+10)", result.TotalItems))
	case result.TotalItems >= 10:
		result.TotalScore += 7
		result.Details = append(result.Details, fmt.Sprintf("⚠️ 条目数 %d (10~14) (+7)", result.TotalItems))
	case result.TotalItems >= 5:
		result.TotalScore += 4
		result.Details = append(result.Details, fmt.Sprintf("⚠️ 条目数 %d (5~9) (+4)", result.TotalItems))
	default:
		result.Details = append(result.Details, fmt.Sprintf("❌ 条目数 %d < 5 (+0)", result.TotalItems))
	}

	// 2.2 平均每类条目数（10分）
	if result.CategoryCount > 0 {
		result.AvgItemsPerCategory = float64(result.TotalItems) / float64(result.CategoryCount)
	}
	switch {
	case result.AvgItemsPerCategory >= 4:
		result.TotalScore += 10
		result.Details = append(result.Details, fmt.Sprintf("✅ 平均每类 %.1f 条 ≥ 4 (+10)", result.AvgItemsPerCategory))
	case result.AvgItemsPerCategory >= 2:
		result.TotalScore += 6
		result.Details = append(result.Details, fmt.Sprintf("⚠️ 平均每类 %.1f 条 (2~3) (+6)", result.AvgItemsPerCategory))
	default:
		result.Details = append(result.Details, fmt.Sprintf("❌ 平均每类 %.1f 条 < 2 (+0)", result.AvgItemsPerCategory))
	}

	// 2.3 无重复条目（10分）
	seen := make(map[string]int)
	for _, item := range result.Items {
		// 归一化：去掉 checkbox 前缀和空格
		normalized := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(item, "- [ ]"), "- [x]"))
		seen[normalized]++
	}
	for item, count := range seen {
		if count > 1 {
			result.Duplicates = append(result.Duplicates, item)
		}
	}
	result.HasNoDuplicates = len(result.Duplicates) == 0
	if result.HasNoDuplicates {
		result.TotalScore += 10
		result.Details = append(result.Details, "✅ 无重复条目 (+10)")
	} else {
		result.TotalScore += 5
		result.Details = append(result.Details, fmt.Sprintf("⚠️ 有 %d 条重复 (+5)", len(result.Duplicates)))
	}

	// ---- 3. 格式规范性（20分）----

	joinedItems := strings.Join(result.Items, "\n")

	// 3.1 数量标注（5分）
	quantityRe := regexp.MustCompile(`[×x]\s*\d+`)
	result.HasQuantityMarks = quantityRe.MatchString(joinedItems)
	if result.HasQuantityMarks {
		result.TotalScore += 5
		result.Details = append(result.Details, "✅ 包含数量标注（×N）(+5)")
	} else {
		result.Details = append(result.Details, "❌ 缺少数量标注 (+0)")
	}

	// 3.2 负责人标注（5分）
	personRe := regexp.MustCompile(`负责人[：:]`)
	result.HasPersonMarks = personRe.MatchString(joinedItems)
	if result.HasPersonMarks {
		result.TotalScore += 5
		result.Details = append(result.Details, "✅ 包含负责人标注 (+5)")
	} else {
		result.Details = append(result.Details, "❌ 缺少负责人标注 (+0)")
	}

	// 3.3 截止日期标注（5分）
	deadlineRe := regexp.MustCompile(`(截止[：:]|deadline)`)
	result.HasDeadlineMarks = deadlineRe.MatchString(strings.ToLower(joinedItems))
	if result.HasDeadlineMarks {
		result.TotalScore += 5
		result.Details = append(result.Details, "✅ 包含截止日期标注 (+5)")
	} else {
		result.Details = append(result.Details, "❌ 缺少截止日期标注 (+0)")
	}

	// 3.4 时间节点中日期加粗（5分）
	boldDateRe := regexp.MustCompile(`\*\*\d+月\d+日`)
	if !boldDateRe.MatchString(checklistText) {
		// 也支持 **YYYY-MM-DD** 格式
		boldDateRe2 := regexp.MustCompile(`\*\*\d{4}-\d{2}-\d{2}`)
		result.HasBoldDates = boldDateRe2.MatchString(checklistText)
	} else {
		result.HasBoldDates = true
	}
	if result.HasBoldDates {
		result.TotalScore += 5
		result.Details = append(result.Details, "✅ 时间节点日期加粗 (+5)")
	} else {
		result.Details = append(result.Details, "❌ 时间节点日期未加粗 (+0)")
	}

	// ---- 4. 元数据合规（20分）----

	// 4.1 📋 标题（5分）
	result.HasMainTitle = result.HasTitle // 已在上面检查
	// 分数已计入

	// 4.2 免责声明（5分）
	result.HasDisclaimer = strings.Contains(checklistText, "⚠️") && strings.Contains(checklistText, "核实")
	if result.HasDisclaimer {
		result.TotalScore += 5
		result.Details = append(result.Details, "✅ 包含免责声明 (+5)")
	} else {
		result.Details = append(result.Details, "❌ 缺少免责声明 (+0)")
	}

	// 4.3 分类描述（> 引用）（5分）
	quoteRe := regexp.MustCompile(`^>\s+`)
	quoteCount := 0
	for _, line := range lines {
		if quoteRe.MatchString(strings.TrimSpace(line)) {
			quoteCount++
		}
	}
	result.HasCategoryDesc = quoteCount >= 2
	if result.HasCategoryDesc {
		result.TotalScore += 5
		result.Details = append(result.Details, fmt.Sprintf("✅ 分类描述引用 %d 处 (+5)", quoteCount))
	} else {
		result.Details = append(result.Details, fmt.Sprintf("❌ 分类描述引用仅 %d 处 (+0)", quoteCount))
	}

	// 4.4 处理说明（5分）— 仅当有截断时才需要
	if hasProcessingNote {
		result.HasProcessingNote = strings.Contains(checklistText, "⚠️") &&
			(strings.Contains(checklistText, "截断") || strings.Contains(checklistText, "筛选") || strings.Contains(checklistText, "合并"))
		if result.HasProcessingNote {
			result.TotalScore += 5
			result.Details = append(result.Details, "✅ 包含处理说明 (+5)")
		} else {
			result.Details = append(result.Details, "❌ 缺少处理说明（文本有截断）(+0)")
		}
	} else {
		// 无截断，此项自动满分
		result.TotalScore += 5
		result.HasProcessingNote = true
		result.Details = append(result.Details, "✅ 无截断，处理说明不需要 (+5)")
	}

	return result
}

// PrintEvalReport 打印评估报告
func PrintEvalReport(t *testing.T, name string, result ChecklistEvalResult) {
	t.Helper()
	t.Logf("\n")
	t.Logf("╔══════════════════════════════════════════════════╗")
	t.Logf("║  Checklist 评估报告: %-28s║", name)
	t.Logf("╠══════════════════════════════════════════════════╣")
	t.Logf("║  总分: %d / %d", result.TotalScore, result.MaxScore)
	t.Logf("╠══════════════════════════════════════════════════╣")
	t.Logf("║  分类数: %d | 条目数: %d | 重复: %d", result.CategoryCount, result.TotalItems, len(result.Duplicates))
	t.Logf("╠══════════════════════════════════════════════════╣")
	for _, detail := range result.Details {
		t.Logf("║  %s", detail)
	}
	t.Logf("╠══════════════════════════════════════════════════╣")
	t.Logf("║  分类列表:")
	for _, cat := range result.Categories {
		t.Logf("║    %s", cat)
	}
	if len(result.Duplicates) > 0 {
		t.Logf("║  重复条目:")
		for _, dup := range result.Duplicates {
			t.Logf("║    ⚠️ %s", dup)
		}
	}
	t.Logf("╚══════════════════════════════════════════════════╝")
}

// ==================================================================
// 测试用例：使用 generate_checklist Tool 预处理 + 模拟评估
// ==================================================================

// TestChecklistEval_ShortPlan 测试短策划书（全文策略）
func TestChecklistEval_ShortPlan(t *testing.T) {
	data, err := os.ReadFile("testdata/event_plan_short.txt")
	if err != nil {
		t.Fatalf("读取测试文件失败: %v", err)
	}

	text := string(data)
	runeCount := utf8.RuneCountInString(text)
	t.Logf("短策划书: %d runes", runeCount)

	// 1. 通过 ChecklistService 预处理
	svc := tools.NewChecklistService()
	result, err := svc.PreprocessTextForTest(context.Background(), text, "迎新晚会策划书.docx")
	if err != nil {
		t.Fatalf("PreprocessText 失败: %v", err)
	}

	// 验证预处理结果
	if !result.Success {
		t.Fatalf("预处理失败: %s", result.Error)
	}
	t.Logf("策略: %s | 原始: %d runes | 处理后: %d runes", result.Strategy, result.OriginalLength, result.ProcessedLength)

	if result.Strategy != "full" {
		t.Errorf("短文本应使用 full 策略, 实际: %s", result.Strategy)
	}

	// 2. 模拟 Checklist 输出（真实场景下由 LLM 生成，这里用模板验证评估逻辑）
	mockChecklist := `# 📋 2026年"青春启航"春季迎新晚会 准备 Checklist

## 📅 关键时间节点
> 按时间顺序排列所有里程碑和截止日期

- [ ] **3月25日** 确定节目单初稿，启动演员招募
- [ ] **3月30日** 完成节目筛选，确定最终节目单
- [ ] **4月1日** 启动宣传（公众号推文 + 海报张贴）
- [ ] **4月5日** 所有节目完成第一次排练
- [ ] **4月8日** 宣传物料全部到位（负责人：赵丽）
- [ ] **4月10日** 完成第三次完整彩排（含灯光音响联排）
- [ ] **4月12日** 所有采购物料到位（负责人：孙浩）
- [ ] **4月14日** 舞台搭建完成（负责人：刘强）
- [ ] **4月15日 15:00** 最终走台
- [ ] **4月15日 18:00** 正式演出

## 🏢 场地与设备
> 场地预约、舞台搭建、设备调试

- [ ] LED背景屏（宽6m×高3m）× 1
- [ ] 主音箱 × 2 + 监听音箱 × 2
- [ ] 无线话筒 × 4 + 有线话筒 × 2（截止：4月14日）
- [ ] 追光灯 × 2 + LED帕灯 × 8
- [ ] 投影仪 × 1（备用）
- [ ] 摄像机 × 2 + 照相机 × 1

## 📦 物料采购
> 宣传、现场、颁奖物料

- [ ] 主横幅（8米）× 1（截止：4月8日）
- [ ] 海报（A1）× 20张
- [ ] 邀请函 × 100份 + 节目单 × 700份
- [ ] 签到表 × 5份 + 签到笔 × 10支
- [ ] 矿泉水 × 3箱 + 荧光棒 × 200根
- [ ] 奖杯 × 3 + 荣誉证书 × 10（截止：4月12日）

## 👥 人员分工
> 各角色职责与任务分配

- [ ] 节目组：王芳负责节目筛选与排练（负责人：王芳，截止：4月10日）
- [ ] 舞台组：刘强负责舞台搭建与灯光调试（负责人：刘强，截止：4月14日）
- [ ] 宣传组：赵丽负责海报、横幅设计（负责人：赵丽，截止：4月8日）
- [ ] 后勤组：孙浩负责物料采购（负责人：孙浩，截止：4月12日）
- [ ] 签到组：黄婷负责现场签到，安排6名志愿者
- [ ] 摄影组：周杰负责全程拍摄与直播

## 💰 预算与费用
> 总预算：11,000元

- [ ] 场地租赁：2,000元
- [ ] 音响灯光租赁：3,500元
- [ ] 舞台布置材料：1,500元
- [ ] 奖品采购：1,200元

## 🚨 应急准备
> 安全与应急措施

- [ ] UPS不间断电源 × 1
- [ ] 所有关键设备均有备份
- [ ] 每个节目安排1名替补演员
- [ ] 急救箱 × 1，安排4名安全员

---
⚠️ 以上为 AI 自动提取，建议对照原文核实`

	evalResult := EvaluateChecklist(mockChecklist, result.ProcessingNote != "")
	PrintEvalReport(t, "短策划书(mock)", evalResult)

	// 基准：模拟输出应该得到高分
	if evalResult.TotalScore < 80 {
		t.Errorf("模拟 Checklist 评分过低: %d/100, 期望 ≥80", evalResult.TotalScore)
	}
}

// TestChecklistEval_MediumPlan 测试中等策划书（全文策略）
func TestChecklistEval_MediumPlan(t *testing.T) {
	data, err := os.ReadFile("testdata/event_plan_medium.txt")
	if err != nil {
		t.Fatalf("读取测试文件失败: %v", err)
	}

	text := string(data)
	runeCount := utf8.RuneCountInString(text)
	t.Logf("中等策划书: %d runes", runeCount)

	// 通过 ChecklistService 预处理
	svc := tools.NewChecklistService()
	result, err := svc.PreprocessTextForTest(context.Background(), text, "星辉科技年会策划方案.docx")
	if err != nil {
		t.Fatalf("PreprocessText 失败: %v", err)
	}

	if !result.Success {
		t.Fatalf("预处理失败: %s", result.Error)
	}
	t.Logf("策略: %s | 原始: %d runes | 处理后: %d runes", result.Strategy, result.OriginalLength, result.ProcessedLength)

	// 验证策略选择
	if runeCount <= 30000 {
		if result.Strategy != "full" {
			t.Errorf("文本 %d runes ≤ 30K, 应使用 full 策略, 实际: %s", runeCount, result.Strategy)
		}
	}

	// 模拟更复杂的年会 Checklist 输出
	mockChecklist := `# 📋 星辉科技2026年度盛典 准备 Checklist

## 📅 关键时间节点
> 按时间顺序排列所有里程碑

- [ ] **2月10日** 策划方案V1.0完成，CEO审批
- [ ] **2月15日** 酒店场地确认并签约（负责人：孙丽华）
- [ ] **2月20日** 主题视觉设计定稿（负责人：刘思思）
- [ ] **3月1日** 节目征集截止（负责人：陈晓婷）
- [ ] **3月5日** 外部嘉宾邀请函发送（负责人：黄小芳）
- [ ] **3月8日** 所有供应商合同签署（负责人：李洋）
- [ ] **3月10日** 物料采购下单完成（负责人：孙丽华）
- [ ] **3月12日** 颁奖名单确认（CEO签字）
- [ ] **3月15日** 节目筛选完成 + 印刷品送印
- [ ] **3月20日** 第一次彩排 + 所有物料到位
- [ ] **3月25日** 第二次彩排（带灯光）+ 背景板到位
- [ ] **3月26日** 深圳团队出发确认
- [ ] **3月27日** 全部设备进场搭建 + 第三次完整彩排
- [ ] **3月28日 10:00** 最终技术检查
- [ ] **3月28日 14:00** 活动正式开始

## 🏢 场地与设备
> 酒店场地、舞台、灯光音响

- [ ] 万豪酒店大宴会厅预约（截止：2月15日）
- [ ] 主舞台（12m×6m）+ T台（4m）搭建（截止：3月28日 12:00）
- [ ] LED主屏 P2.5（10m×4m）× 1 + 侧屏 P3（3m×2m）× 2
- [ ] 电脑摇头灯 × 12 + LED帕灯 × 24 + 追光灯 × 2
- [ ] 线阵音箱 × 8 + 超低音箱 × 4 + 数字调音台 × 1
- [ ] 无线话筒 × 8 + 领夹麦 × 4
- [ ] 摄像机 × 3 + 摇臂 × 1 + 导播台 × 1
- [ ] 电子签到屏 × 2 + iPad备用 × 4

## 📦 物料采购
> 印刷品、奖品、装饰物料

- [ ] 邀请函（烫金卡纸）× 100份（截止：3月15日）
- [ ] 节目单 × 550份 + 菜单卡 × 550张（截止：3月22日）
- [ ] 嘉宾胸牌 × 550个（截止：3月18日）
- [ ] 背景板喷绘（8m×3.5m）× 1（截止：3月25日）
- [ ] 水晶奖杯 × 14个
- [ ] iPhone 16 Pro Max × 1（特等奖）
- [ ] iPad Air × 3（一等奖）
- [ ] AirPods Pro × 10（二等奖）
- [ ] 公司定制礼盒 × 30（三等奖）
- [ ] 纪念徽章 × 500枚
- [ ] 星空主题花艺全场 + 桌花 × 50组
- [ ] 荧光手环 × 500条
- [ ] 许愿卡 × 500张

## 👥 人员分工
> 7个工作组，共36人

- [ ] 节目组（6人）：陈晓婷负责节目征集、筛选、排练（负责人：陈晓婷）
- [ ] 舞美组（4人）：王大伟负责场地布置执行（负责人：王大伟，截止：3月28日 12:00）
- [ ] 后勤组（8人）：孙丽华负责物料采购与酒店对接（负责人：孙丽华，截止：3月20日）
- [ ] 技术组（5人）：赵明辉负责灯光音响视频调试（负责人：赵明辉，截止：3月28日 10:00）
- [ ] 接待组（6人）：黄小芳负责嘉宾接待与签到（负责人：黄小芳）
- [ ] 安保组（4人）：周强负责现场安全保障（负责人：周强）
- [ ] 摄影组（3人）：林小明负责全程拍摄与直播（负责人：林小明）

## 💰 预算与费用
> 总预算：660,636元

- [ ] 场地租赁：80,000元
- [ ] 餐饮服务（500人）：150,000元
- [ ] 舞台+LED+灯光+音响：86,000元
- [ ] 奖品礼品：198,886元
- [ ] 印刷物料：18,900元
- [ ] 花艺装饰：19,500元
- [ ] 深圳团队差旅：48,000元
- [ ] 应急备用金：30,000元

## 🍽️ 餐饮安排
> 下午茶歇 + 主题晚宴

- [ ] 下午茶歇（14:00 + 16:00）：咖啡、茶、果汁、点心（截止：3月25日确认菜单）
- [ ] 主题晚宴（19:00）：中西合璧自助餐 500人（截止：3月22日确认菜单）
- [ ] 酒水供应：红酒、白酒、啤酒、软饮无限（截止：3月25日）
- [ ] 调酒师 × 2 + 酒水服务员 × 6

## 🎨 宣传推广
> 内部预热 + 外部雇主品牌

- [ ] 倒计时海报 × 5张（截止：2月28日，负责人：刘思思）
- [ ] 节目征集海报 × 1张（截止：2月25日）
- [ ] 年度回顾视频 3分钟（截止：3月20日，负责人：林小明）
- [ ] CEO演讲PPT（截止：3月25日，负责人：刘思思）
- [ ] 颁奖PPT 1套（截止：3月22日）
- [ ] 活动后回顾推文（3天内）+ 短视频（5天内）

## ✈️ 深圳团队差旅
> 50人往返北京

- [ ] 3月27日 深圳→北京 航班预订 50人（截止：3月20日）
- [ ] 万豪酒店 25间标准间 2晚预订（截止：3月20日）
- [ ] 地面交通：2辆大巴（截止：3月25日）

## 🚨 应急准备
> 设备、人员、安全应急

- [ ] 备用投影仪+幕布（LED屏故障应急）
- [ ] 备用便携音箱 × 2
- [ ] 备用有线话筒 × 4
- [ ] 副主持人待命（主持人缺席应急）
- [ ] 候补节目 × 2（演员缺席应急）
- [ ] 急救箱 × 2，联系朝阳医院（距离2km）
- [ ] 备选日期 4月4日（极端天气应急）

---
⚠️ 以上为 AI 自动提取，建议对照原文核实`

	evalResult := EvaluateChecklist(mockChecklist, result.ProcessingNote != "")
	PrintEvalReport(t, "中等策划书(mock)", evalResult)

	if evalResult.TotalScore < 85 {
		t.Errorf("模拟 Checklist 评分过低: %d/100, 期望 ≥85", evalResult.TotalScore)
	}
}

// TestChecklistEval_ExpandedText_SmartTruncate 测试智能截断策略
func TestChecklistEval_ExpandedText_SmartTruncate(t *testing.T) {
	// 读取中等策划书作为核心内容
	data, err := os.ReadFile("testdata/event_plan_medium.txt")
	if err != nil {
		t.Fatalf("读取测试文件失败: %v", err)
	}

	// 在前面填充大量无关内容使总 rune > 30K（触发智能截断）
	var builder strings.Builder
	for i := 0; i < 700; i++ {
		builder.WriteString(fmt.Sprintf("这是公司发展历程的第%d段背景描述，讲述了公司在技术创新和市场拓展方面的持续努力与成就。\n\n", i+1))
	}
	builder.Write(data)
	text := builder.String()

	runeCount := utf8.RuneCountInString(text)
	t.Logf("扩充后文本: %d runes (应 >30K 触发智能截断)", runeCount)

	if runeCount <= 30000 {
		t.Skipf("文本 %d runes 未超过 30K，跳过智能截断测试", runeCount)
	}

	svc := tools.NewChecklistService()
	result, err := svc.PreprocessTextForTest(context.Background(), text, "星辉科技年会策划方案_完整版.docx")
	if err != nil {
		t.Fatalf("PreprocessText 失败: %v", err)
	}

	if !result.Success {
		t.Fatalf("预处理失败: %s", result.Error)
	}

	t.Logf("策略: %s | 原始: %d runes | 处理后: %d runes", result.Strategy, result.OriginalLength, result.ProcessedLength)
	if result.Strategy != "smart_truncate" {
		t.Errorf("应使用 smart_truncate 策略, 实际: %s", result.Strategy)
	}

	// 验证关键内容被保留
	keyPhrases := []string{"物料", "设备", "采购", "场地", "预算"}
	preservedCount := 0
	for _, phrase := range keyPhrases {
		if strings.Contains(result.ProcessedText, phrase) {
			preservedCount++
		}
	}
	t.Logf("关键词保留率: %d/%d", preservedCount, len(keyPhrases))
	if preservedCount < 3 {
		t.Errorf("智能截断后关键内容保留不足: %d/%d", preservedCount, len(keyPhrases))
	}

	if result.ProcessingNote == "" {
		t.Error("智能截断策略应有 ProcessingNote")
	}
}

// TestChecklistEval_ExpandedText_ChunkedMerge 测试分段合并策略
func TestChecklistEval_ExpandedText_ChunkedMerge(t *testing.T) {
	// 读取中等策划书作为核心内容
	data, err := os.ReadFile("testdata/event_plan_medium.txt")
	if err != nil {
		t.Fatalf("读取测试文件失败: %v", err)
	}

	// 在前面填充大量无关内容使总 rune > 100K（触发分段合并）
	var builder strings.Builder
	for i := 0; i < 3500; i++ {
		builder.WriteString(fmt.Sprintf("这是公司发展历程的第%d段背景描述，讲述了团队在行业研究和市场分析方面的深入探索。\n\n", i+1))
	}
	builder.Write(data)
	text := builder.String()

	runeCount := utf8.RuneCountInString(text)
	t.Logf("扩充后文本: %d runes (应 >100K 触发分段合并)", runeCount)

	if runeCount <= 100000 {
		t.Skipf("文本 %d runes 未超过 100K，跳过分段合并测试", runeCount)
	}

	svc := tools.NewChecklistService()
	result, err := svc.PreprocessTextForTest(context.Background(), text, "星辉科技年会策划方案_超长版.docx")
	if err != nil {
		t.Fatalf("PreprocessText 失败: %v", err)
	}

	if !result.Success {
		t.Fatalf("预处理失败: %s", result.Error)
	}

	t.Logf("策略: %s | 原始: %d runes | 处理后: %d runes", result.Strategy, result.OriginalLength, result.ProcessedLength)
	if result.Strategy != "chunked_merge" {
		t.Errorf("应使用 chunked_merge 策略, 实际: %s", result.Strategy)
	}

	// 验证关键内容被保留
	keyPhrases := []string{"物料", "采购", "设备", "场地"}
	preservedCount := 0
	for _, phrase := range keyPhrases {
		if strings.Contains(result.ProcessedText, phrase) {
			preservedCount++
		}
	}
	t.Logf("关键词保留率: %d/%d", preservedCount, len(keyPhrases))
	if preservedCount < 2 {
		t.Errorf("分段合并后关键内容保留不足: %d/%d", preservedCount, len(keyPhrases))
	}

	if result.ProcessingNote == "" {
		t.Error("分段合并策略应有 ProcessingNote")
	}
}

// TestChecklistEval_EvaluatorSelfCheck 评估器自检 — 验证评估逻辑正确性
func TestChecklistEval_EvaluatorSelfCheck(t *testing.T) {
	// 完美 Checklist
	perfect := `# 📋 测试活动 准备 Checklist

## 📅 关键时间节点
> 按时间顺序排列

- [ ] **3月1日** 启动准备（负责人：张三）
- [ ] **3月5日** 物料采购完成（负责人：李四）
- [ ] **3月10日** 彩排完成

## 🏢 场地与设备
> 场地预约和设备

- [ ] 预约会议室（截止：2月28日）
- [ ] 投影仪 × 1
- [ ] 音箱 × 2

## 📦 物料采购
> 需要的物料

- [ ] 横幅 × 2（截止：3月3日）
- [ ] 签到表 × 5
- [ ] 马克笔 × 10

## 👥 人员分工
> 角色分配

- [ ] 主持人：王五（负责人：王五，截止：3月8日）
- [ ] 后勤：赵六负责物料

## 💰 预算与费用
> 预算明细

- [ ] 场地：2000元
- [ ] 物料：500元

## 🚨 应急准备
> 安全措施

- [ ] 急救箱 × 1
- [ ] 备用设备准备

---
⚠️ 以上为 AI 自动提取，建议对照原文核实`

	result := EvaluateChecklist(perfect, false)
	PrintEvalReport(t, "完美Checklist", result)

	if result.TotalScore < 90 {
		t.Errorf("完美 Checklist 应得 ≥90 分, 实际: %d", result.TotalScore)
	}

	// 空 Checklist
	empty := "这是一段普通文字，没有任何结构。"
	emptyResult := EvaluateChecklist(empty, false)
	PrintEvalReport(t, "空Checklist", emptyResult)

	if emptyResult.TotalScore > 20 {
		t.Errorf("空 Checklist 应得 ≤20 分, 实际: %d", emptyResult.TotalScore)
	}
}
