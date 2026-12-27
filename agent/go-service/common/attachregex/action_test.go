package attachregex

import (
	"regexp"
	"strings"
	"testing"
)

// #8064：好友列表 OCR 把小写 l 读成大写 I，"lxy(lgyjny#0734)" 被读成
// "Ixy(Igyjny#0734)"，逐字符精确匹配的正则无法命中，优先好友被静默跳过。
// expandConfusablePattern 应当把易混字符扩展为字符类，其余字符保持精确。
func TestExpandConfusablePattern(t *testing.T) {
	cases := []struct {
		keyword string
		want    string
	}{
		{"lgyjny", `[1IlL]gyjny`},
		{"Igyjny", `[1IlL]gyjny`},
		{"夜弥", `夜弥`},
		{"lgyjny#0734", `[1IlL]gyjny#[0Oo]734`},
	}

	for _, c := range cases {
		got := expandConfusablePattern(c.keyword)
		if got != c.want {
			t.Fatalf("%q 期望 %q，实际 %q", c.keyword, c.want, got)
		}
	}
}

// 字符类扩展后的片段必须能被 Go regexp 和 MaaFW 侧的 boost::regex 共同接受：
// 编译通过，并命中原始文本与 OCR 误读文本，不误伤无关文本。
func TestConfusablePatternMatching(t *testing.T) {
	re := regexp.MustCompile(expandConfusablePattern("lgyjny"))

	shouldMatch := []string{"lgyjny", "Igyjny", "1gyjny", "Lgyjny"}
	for _, s := range shouldMatch {
		if !re.MatchString(s) {
			t.Fatalf("%q 应当命中 %q", s, re.String())
		}
	}

	shouldNotMatch := []string{"xgyjny", "Jgyjny", "gyjny"}
	for _, s := range shouldNotMatch {
		if re.MatchString(s) {
			t.Fatalf("%q 不应当命中 %q", s, re.String())
		}
	}
}

// 多字节 CJK 字符必须原样保留：按 rune 迭代时不能破坏字节序列，
// 非 ASCII、非易混的数字与标点也保持逐字 QuoteMeta。
func TestExpandConfusablePatternKeepsCJK(t *testing.T) {
	got := expandConfusablePattern("夜弥#9483")
	if got != `夜弥#94[8B]3` {
		t.Fatalf("CJK 与非易混字符应逐字保留，实际 %q", got)
	}
	if !regexp.MustCompile(got).MatchString("夜弥#9483") {
		t.Fatalf("%q 应当命中 夜弥#9483", got)
	}
}

// buildKeywordsExpected 是 keywords 模式的最终产物，直接覆盖 OCR 节点的
// expected。用 issue 日志里的真实 OCR 文本验证三种组合：
// 子串 + 易混扩展命中误读文本；默认精确模式保持旧行为（回归守卫）。
func TestBuildKeywordsExpected(t *testing.T) {
	keywords := []string{"lgyjny", "夜弥"}

	// 子串 + 易混扩展：#8064 的修复路径。
	re := regexp.MustCompile(buildKeywordsExpected(keywords, true, true))
	if !strings.Contains(re.String(), "|") {
		t.Fatalf("多关键词应生成分支正则，实际 %q", re.String())
	}

	shouldMatch := []string{
		"Ixy(Igyjny#0734) ", // issue 日志中的真实误读文本
		"lxy(lgyjny#0734)",  // 正常识别文本
		"陌路(夜弥#9483)",       // CJK 关键词
	}
	for _, s := range shouldMatch {
		if !re.MatchString(s) {
			t.Fatalf("%q 应当命中 %q", s, re.String())
		}
	}

	if re.MatchString("Ixy(xgyjny#0734)") {
		t.Fatalf("无关好友名不应当命中 %q", re.String())
	}

	// 默认（不传 confusables）：旧行为逐字符精确，误读文本不命中。
	// 这是 #8064 的原始故障表现，防止默认路径被意外放宽。
	legacy := regexp.MustCompile(buildKeywordsExpected(keywords, true, false))
	if legacy.MatchString("Ixy(Igyjny#0734) ") {
		t.Fatalf("默认精确模式不应命中误读文本，实际 %q", legacy.String())
	}
	if !legacy.MatchString("lxy(lgyjny#0734)") {
		t.Fatalf("默认精确模式应命中原始文本，实际 %q", legacy.String())
	}

	// 精确模式 + 易混扩展：整串只差易混字符时仍命中。
	exact := regexp.MustCompile(buildKeywordsExpected([]string{"Igyjny"}, false, true))
	if !exact.MatchString("lgyjny") {
		t.Fatalf("精确模式易混扩展应命中，实际 %q", exact.String())
	}
	if exact.MatchString("Igyjnyx") {
		t.Fatalf("精确模式不应命中多余后缀，实际 %q", exact.String())
	}
}

// 空关键词列表保持 "a^" 永不匹配的既有约定。
func TestBuildKeywordsExpectedEmpty(t *testing.T) {
	if got := buildKeywordsExpected(nil, true, true); got != "a^" {
		t.Fatalf("空关键词应返回 a^，实际 %q", got)
	}
}
