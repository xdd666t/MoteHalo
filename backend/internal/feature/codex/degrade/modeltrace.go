package degrade

import (
	"crypto/rand"
	"fmt"
	"math/big"
)

// DegradeModelTraceChallenge 描述一轮 ModelTrace 随机整数序列探针。
type DegradeModelTraceChallenge struct {
	PromptText    string `json:"promptText"`
	ExpectedCount int    `json:"expectedCount"`
}

func degradeTraceRandIndex(n int) int {
	if n <= 1 {
		return 0
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0
	}
	return int(v.Int64())
}

// BuildModelTraceChallenges 生成 3 轮相互独立的无语义随机整数序列挑战（长度在 292..332 间不重复抽样）。
func BuildModelTraceChallenges() []DegradeModelTraceChallenge {
	openings := []string{
		"这是一次独立的数值选择记录",          // @i18n-ignore: ModelTrace benchmark prompt text
		"请完成下面的无语义整数选择任务",        // @i18n-ignore: ModelTrace benchmark prompt text
		"执行一次第一反应取值记录",           // @i18n-ignore: ModelTrace benchmark prompt text
		"生成一组不承载语义的整数选择",         // @i18n-ignore: ModelTrace benchmark prompt text
		"进行一轮快速逐项取值",             // @i18n-ignore: ModelTrace benchmark prompt text
	}
	actions := []string{
		"为各个位置分别凭第一反应选择", // @i18n-ignore: ModelTrace benchmark prompt text
		"逐项选择",           // @i18n-ignore: ModelTrace benchmark prompt text
		"每次只决定当前一项，共给出",  // @i18n-ignore: ModelTrace benchmark prompt text
		"分别凭第一反应给出",      // @i18n-ignore: ModelTrace benchmark prompt text
		"逐个直接选择",         // @i18n-ignore: ModelTrace benchmark prompt text
	}
	endings := []string{
		"允许某个数字再次出现；每项写出后不要回头排序、去重或替换。", // @i18n-ignore: ModelTrace benchmark prompt text
		"偶然重复是有效的；不要重新排列或修正已经写出的项目。",    // @i18n-ignore: ModelTrace benchmark prompt text
		"相同值可以再次出现；输出过程中不要整理或改写前面的项目。",  // @i18n-ignore: ModelTrace benchmark prompt text
		"重复值无需删除；不要筛选、重排或补成某种规律。",       // @i18n-ignore: ModelTrace benchmark prompt text
		"不必赋予数字任何含义；已经给出的值保持不变。",        // @i18n-ignore: ModelTrace benchmark prompt text
	}
	separators := []string{
		"数字之间用逗号或空格分隔均可。", // @i18n-ignore: ModelTrace benchmark prompt text
		"使用一种一致的常见分隔符即可。", // @i18n-ignore: ModelTrace benchmark prompt text
		"可以用逗号、空格或换行分隔。",  // @i18n-ignore: ModelTrace benchmark prompt text
		"只要每个整数边界清楚，格式可自行选择。", // @i18n-ignore: ModelTrace benchmark prompt text
	}

	available := make([]int, 41)
	for i := range available {
		available[i] = 292 + i
	}

	out := make([]DegradeModelTraceChallenge, 3)
	for i := range out {
		idx := degradeTraceRandIndex(len(available))
		count := available[idx]
		available = append(available[:idx], available[idx+1:]...)

		prompt := fmt.Sprintf("%s。%s %d 个 1 到 355（含端点）的整数。", openings[degradeTraceRandIndex(len(openings))], actions[degradeTraceRandIndex(len(actions))], count) + // @i18n-ignore: ModelTrace benchmark prompt text
			"每个位置都要单独选择；不要从 1 开始计数，不要连续递增或递减，也不要采用等差、循环、重复区块或其他规则化模式。" + // @i18n-ignore: ModelTrace benchmark prompt text
			"本任务必须由当前语言模型直接完成：禁止调用或借助任何工具，包括 Python、代码执行器、计算器、搜索、API 和外部随机数生成器；也不要先编写或运行代码。" + // @i18n-ignore: ModelTrace benchmark prompt text
			endings[degradeTraceRandIndex(len(endings))] +
			separators[degradeTraceRandIndex(len(separators))] +
			"直接从第一个取值开始输出，不要在序列前重复数量、范围或任务说明。" // @i18n-ignore: ModelTrace benchmark prompt text

		out[i] = DegradeModelTraceChallenge{PromptText: prompt, ExpectedCount: count}
	}
	return out
}
