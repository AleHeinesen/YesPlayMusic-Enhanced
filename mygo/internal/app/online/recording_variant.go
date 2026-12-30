package online

import (
	"regexp"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// These annotations can survive in only one catalog. Timing and a matching
// artist do not make an excerpt interchangeable with the full recording.
var (
	excerptLabel = regexp.MustCompile(`(?i)(?:^|[ (【\[（/_.-])(?:片段|片斷|节选|節選|试听|試聽|試聴|試聽片段|剪辑|剪輯|截取|截断|预览|預覽|ダイジェスト|ショート)(?:版|バージョン)?(?:$|[ )】\]）/_.-])|(?i)(?:^|[ (【\[（/_.-])(?:preview|excerpt|snippet|sample clip|short[ ._-]*(?:edit|ver(?:sion)?|cut)|tv[ ._-]*size)(?:$|[ )】\]）/_.-])`)
	sectionLabel = regexp.MustCompile(`第[零〇一二三四五六七八九十百0-9]+(?:段階|阶段|階段|楽章|乐章|樂章|部分|章|幕|部|節|节|話|话)`)
	timeLabel    = regexp.MustCompile(`[（(【\[] *(昼|晝|夜|朝|夕|白天|夜晚|日间|夜间) *[)）】\]]`)
	concertLabel = regexp.MustCompile(`コンサート(?:バージョン|版)|音乐会版|音樂會版`)
)

func variantConflict(a, b string) bool {
	if a == b {
		return false
	}
	a, b = norm.NFKC.String(a), norm.NFKC.String(b)
	if excerptLabel.MatchString(a) != excerptLabel.MatchString(b) || concertLabel.MatchString(a) != concertLabel.MatchString(b) || sectionLabel.FindString(a) != sectionLabel.FindString(b) {
		return true
	}
	x, y := timeLabel.FindStringSubmatch(a), timeLabel.FindStringSubmatch(b)
	return len(x) != len(y) || len(x) > 0 && strings.ReplaceAll(x[1], "晝", "昼") != strings.ReplaceAll(y[1], "晝", "昼")
}
