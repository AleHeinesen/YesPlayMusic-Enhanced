package online

import (
	"slices"
	"strings"
	"unicode"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

// foldRune folds fullwidth ASCII, case, and common Traditional Chinese /
// Japanese Shinjitai characters to Simplified Chinese for cross-platform
// matching without altering displayed text.
func foldRune(r rune) rune {
	if r >= 0xFF01 && r <= 0xFF5E {
		r -= 0xFEE0
	}
	r = unicode.ToLower(r)
	if folded, ok := cjkFold[r]; ok {
		return folded
	}
	return r
}

var cjkFold = map[rune]rune{
	'愛': '爱', '夢': '梦', '聲': '声', '樂': '乐', '楽': '乐', '櫻': '樱', '桜': '樱',
	'澤': '泽', '沢': '泽', '國': '国', '時': '时', '無': '无', '與': '与', '為': '为',
	'對': '对', '說': '说', '聽': '听', '聴': '听', '見': '见', '開': '开', '關': '关',
	'門': '门', '風': '风', '雲': '云', '電': '电', '飛': '飞', '馬': '马', '鳥': '鸟',
	'魚': '鱼', '龍': '龙', '竜': '龙', '點': '点', '畫': '画', '絵': '绘', '書': '书',
	'語': '语', '詞': '词', '純': '纯', '實': '实', '実': '实', '現': '现', '場': '场',
	'錄': '录', '製': '制', '號': '号', '個': '个', '這': '这', '還': '还', '過': '过',
	'來': '来', '後': '后', '裡': '里', '裏': '里', '會': '会', '讓': '让', '從': '从',
	'給': '给', '樣': '样', '覺': '觉', '戀': '恋', '憶': '忆', '淚': '泪', '響': '响',
	'輝': '辉', '蒼': '苍', '紅': '红', '藍': '蓝', '綠': '绿', '銀': '银', '鐵': '铁',
	'鏽': '锈', '廣': '广', '広': '广', '劇': '剧', '邊': '边', '辺': '边', '遠': '远',
	'離': '离', '歸': '归', '歡': '欢', '嘆': '叹', '殘': '残', '壞': '坏', '壊': '坏',
	'獨': '独', '親': '亲', '節': '节', '葉': '叶', '華': '华', '萬': '万', '億': '亿',
	'雙': '双', '隻': '只', '頭': '头', '顏': '颜', '願': '愿', '類': '类', '題': '题',
	'餘': '余', '館': '馆', '鳴': '鸣', '麗': '丽', '齊': '齐', '陽': '阳', '陰': '阴',
	'際': '际', '歲': '岁', '終': '终', '結': '结', '緣': '缘', '絲': '丝', '線': '线',
	'紀': '纪', '紙': '纸', '絕': '绝', '續': '续', '總': '总', '綻': '绽', '網': '网',
	'羅': '罗', '義': '义', '習': '习', '聖': '圣', '聯': '联', '職': '职', '膽': '胆',
	'臉': '脸', '臺': '台', '舊': '旧', '艦': '舰', '藝': '艺', '藥': '药', '蘭': '兰',
	'螢': '萤', '蛍': '萤', '衛': '卫', '裝': '装', '視': '视', '計': '计', '記': '记',
	'許': '许', '詩': '诗', '話': '话', '誰': '谁', '調': '调', '論': '论', '謝': '谢',
	'證': '证', '識': '识', '譯': '译', '變': '变', '変': '变', '貝': '贝', '財': '财',
	'貴': '贵', '買': '买', '賣': '卖', '賞': '赏', '贊': '赞', '贈': '赠', '贏': '赢',
	'躍': '跃', '車': '车', '軌': '轨', '輕': '轻', '軽': '轻', '輪': '轮', '轉': '转',
	'転': '转', '載': '载', '輩': '辈', '辭': '辞', '農': '农', '運': '运', '達': '达',
	'違': '违', '遙': '遥', '選': '选', '遺': '遗', '鄰': '邻', '醫': '医', '釋': '释',
	'針': '针', '釣': '钓', '鈴': '铃', '鋼': '钢', '錯': '错', '錢': '钱', '錦': '锦',
	'鍵': '键', '鐘': '钟', '鎮': '镇', '鏡': '镜', '長': '长', '閉': '闭', '問': '问',
	'間': '间', '聞': '闻', '閱': '阅', '閃': '闪', '陣': '阵', '陳': '陈', '陸': '陆',
	'階': '阶', '隨': '随', '隱': '隐', '難': '难', '霧': '雾', '靈': '灵', '靜': '静',
	'頁': '页', '頂': '顶', '順': '顺', '須': '须', '預': '预', '頑': '顽', '領': '领',
	'頻': '频', '顆': '颗', '額': '额', '顧': '顾', '顯': '显', '飄': '飘', '飯': '饭',
	'飲': '饮', '飾': '饰', '馳': '驰', '駐': '驻', '駕': '驾', '駛': '驶', '駝': '驼',
	'驚': '惊', '驅': '驱', '驗': '验', '驟': '骤', '體': '体', '髮': '发', '鬆': '松',
	'鮮': '鲜', '鯨': '鲸', '鳳': '凤', '鴉': '鸦', '鴨': '鸭', '鴻': '鸿', '鴿': '鸽',
	'鵝': '鹅', '鵬': '鹏', '鶴': '鹤', '鷹': '鹰', '鹽': '盐', '麥': '麦', '黃': '黄',
	'黨': '党', '齒': '齿', '齡': '龄', '龜': '龟', '氣': '气', '気': '气', '劍': '剑', '剣': '剑', '曉': '晓', '暁': '晓', '黒': '黑',
	'煙': '烟', '張': '张', '學': '学',
	'鄧': '邓', '劉': '刘', '楊': '杨', '趙': '赵', '孫': '孙',
	'鄭': '郑', '韓': '韩', '馮': '冯', '蕭': '萧',
	'閻': '阎', '蔣': '蒋', '盧': '卢', '蘇': '苏', '鍾': '钟', '譚': '潭',
	'鄒': '邹', '賴': '赖', '龔': '龚', '龐': '庞',
}

type tokenScript int

const (
	scriptNone tokenScript = iota
	scriptLatin
	scriptDigit
	scriptCJK
)

func runeScript(r rune) tokenScript {
	switch {
	case unicode.IsDigit(r):
		return scriptDigit
	case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
		return scriptCJK
	case unicode.IsLetter(r):
		return scriptLatin
	default:
		return scriptNone
	}
}

var canonicalTags = map[string]string{
	"ft":           "feat",
	"featuring":    "feat",
	"inst":         "inst",
	"instrumental": "inst",
	"offvocal":     "inst",
	"karaoke":      "inst",
	"伴奏":           "inst",
	"纯音乐":          "inst",
	"纯音乐版":         "inst",
	"伴奏版":          "inst",
	"ver":          "ver",
	"version":      "ver",
	"live":         "live",
	"现场":           "live",
	"现场版":          "live",
	"remix":        "remix",
	"混音":           "remix",
	"混音版":          "remix",
	"cover":        "cover",
	"翻唱":           "cover",
	"翻唱版":          "cover",
}

var cjkVersionSuffixes = []string{
	"纯音乐版", "纯音乐", "伴奏版", "伴奏", "现场版", "现场", "混音版", "混音", "翻唱版", "翻唱",
}

// substantiveTokens extracts substantive word/script blocks from s, stripping
// symbols and punctuation while keeping all meaningful content (including
// text inside brackets) and canonicalizing equivalent version/feature tags.
func substantiveTokens(s string) []string {
	var raw []string
	var cur strings.Builder
	curScript := scriptNone
	flush := func() {
		if cur.Len() > 0 {
			raw = append(raw, cur.String())
			cur.Reset()
		}
		curScript = scriptNone
	}
	for _, r := range s {
		r = foldRune(r)
		sc := runeScript(r)
		if sc == scriptNone {
			flush()
			continue
		}
		// Split at Latin <-> CJK boundaries so e.g. "glow劇場版ver" yields
		// ["glow", "剧场版", "ver"] identically with or without spaces/brackets.
		if curScript != scriptNone && sc != curScript &&
			!((curScript == scriptLatin && sc == scriptDigit) || (curScript == scriptDigit && sc == scriptLatin)) {
			flush()
		}
		cur.WriteRune(r)
		curScript = sc
	}
	flush()

	// Peel attached CJK version suffixes (e.g. "亿万如此的星伴奏" -> "亿万如此的星", "inst")
	// and merge multi-word tags like "off" + "vocal" -> "inst".
	var out []string
	for i := 0; i < len(raw); i++ {
		tok := raw[i]
		if tok == "off" && i+1 < len(raw) && raw[i+1] == "vocal" {
			out = append(out, "inst")
			i++
			continue
		}
		if canon, ok := canonicalTags[tok]; ok {
			out = append(out, canon)
			continue
		}
		peeled := false
		for _, suf := range cjkVersionSuffixes {
			if strings.HasSuffix(tok, suf) && len(tok) > len(suf) {
				stem := strings.TrimSuffix(tok, suf)
				out = append(out, stem, canonicalTags[suf])
				peeled = true
				break
			}
		}
		if !peeled {
			out = append(out, tok)
		}
	}
	return out
}

type versionFlags struct {
	inst  bool
	live  bool
	remix bool
	cover bool
}

func extractVersionFlags(tokens []string) versionFlags {
	var vf versionFlags
	for _, tok := range tokens {
		switch tok {
		case "inst":
			vf.inst = true
		case "live":
			vf.live = true
		case "remix", "dj":
			vf.remix = true
		case "cover":
			vf.cover = true
		}
	}
	return vf
}

func (a versionFlags) compatible(b versionFlags) bool {
	return a.inst == b.inst && a.live == b.live && a.remix == b.remix && a.cover == b.cover
}

// tokenSetSimilarity computes order-independent character-weighted Sørensen–Dice
// and subset-containment scores between two token lists.
func tokenSetSimilarity(a, b []string) (dice, containment float64, overlapRunes int) {
	if len(a) == 0 || len(b) == 0 {
		return 0, 0, 0
	}
	countsA := make(map[string]int, len(a))
	weightA := 0
	for _, tok := range a {
		countsA[tok]++
		weightA += len([]rune(tok))
	}
	countsB := make(map[string]int, len(b))
	weightB := 0
	for _, tok := range b {
		countsB[tok]++
		weightB += len([]rune(tok))
	}
	for tok, ca := range countsA {
		if cb := countsB[tok]; cb > 0 {
			overlapRunes += min(ca, cb) * len([]rune(tok))
		}
	}
	if overlapRunes == 0 {
		return 0, 0, 0
	}
	dice = float64(2*overlapRunes) / float64(weightA+weightB)
	minW := min(weightA, weightB)
	containment = float64(overlapRunes) / float64(minW)
	return dice, containment, overlapRunes
}

func numericTokens(tokens []string) []string {
	var out []string
	for _, tok := range tokens {
		allDigits := len(tok) > 0
		for _, r := range tok {
			if !unicode.IsDigit(r) {
				allDigits = false
				break
			}
		}
		if allDigits && !slices.Contains(out, tok) {
			out = append(out, tok)
		}
	}
	slices.Sort(out)
	return out
}

// matchTitleSimilarity scores whether two track titles refer to the same
// recording using order-independent substantive token-set overlap while
// enforcing version compatibility (inst/live/remix/cover).
// Returns (matched, similarityScore in (0, 1], coreRunes).
func matchTitleSimilarity(targetTitle string, targetArtists []model.ArtistRef, candTitle string, candArtists []model.ArtistRef) (bool, float64, int) {
	tClean := stripArtistPrefix(targetTitle, targetArtists)
	cClean := stripArtistPrefix(candTitle, candArtists)

	tFull := substantiveTokens(tClean)
	cFull := substantiveTokens(cClean)
	if len(tFull) == 0 || len(cFull) == 0 {
		return false, 0, 0
	}
	// Reject version mismatches (e.g. vocal vs instrumental/伴奏, studio vs live).
	if !extractVersionFlags(tFull).compatible(extractVersionFlags(cFull)) {
		return false, 0, 0
	}

	// 1. Full substantive token-set match (order-independent, preserves feat/inst/ver).
	dice, containment, overlap := tokenSetSimilarity(tFull, cFull)
	if dice >= 0.85 {
		return true, dice, overlap
	}

	// 2. Bracket-stripped core token-set match (handles bilingual/subtitle
	// parentheses like "ラブ・ストーリーは突然に (突如其来的爱情)" after version
	// compatibility has already been verified above).
	tCore := substantiveTokens(stripBracketed(tClean))
	cCore := substantiveTokens(stripBracketed(cClean))
	if len(tCore) > 0 && len(cCore) > 0 {
		coreDice, _, coreOverlap := tokenSetSimilarity(tCore, cCore)
		if coreDice >= 0.90 {
			// Slightly prefer full-token alignment over bracket-dropped match.
			return true, max(dice, coreDice*0.95), coreOverlap
		}
	}

	// 3. Unbracketed subset containment (e.g. one side appends a short subtitle
	// without parentheses), guarded against short false positives like "Love" vs "Love Story".
	if containment >= 1.0 && dice >= 0.72 && overlap >= 4 {
		return true, dice, overlap
	}
	return false, 0, 0
}

// matchAlbumNameSimilarity compares two album names using substantive token-set
// overlap while rejecting conflicting numeric edition/volume numbers (e.g. Vol.1 vs Vol.2).
func matchAlbumNameSimilarity(targetName, candName string) (bool, float64, int) {
	tFull := substantiveTokens(targetName)
	cFull := substantiveTokens(candName)
	if len(tFull) == 0 || len(cFull) == 0 {
		return false, 0, 0
	}
	tNums, cNums := numericTokens(tFull), numericTokens(cFull)
	if len(tNums) > 0 && len(cNums) > 0 && !slices.Equal(tNums, cNums) {
		return false, 0, 0
	}
	dice, containment, overlap := tokenSetSimilarity(tFull, cFull)
	if dice >= 0.82 {
		return true, dice, overlap
	}
	tCore := substantiveTokens(stripBracketed(targetName))
	cCore := substantiveTokens(stripBracketed(candName))
	if len(tCore) > 0 && len(cCore) > 0 {
		coreDice, _, coreOverlap := tokenSetSimilarity(tCore, cCore)
		if coreDice >= 0.90 {
			return true, max(dice, coreDice*0.95), coreOverlap
		}
	}
	if containment >= 1.0 && dice >= 0.72 && overlap >= 4 {
		return true, dice, overlap
	}
	return false, 0, 0
}

// artistBlocks splits credited artists into individual normalized artist blocks
// (also keeping core names without parenthesized CV annotations).
func artistBlocks(artists []model.ArtistRef) []string {
	var out []string
	for _, a := range artists {
		for _, part := range splitArtistText(a.Name) {
			if n := normMatchText(part); n != "" && !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out
}

// matchArtistSets compares two multi-artist credit lists as unordered sets of
// artist blocks, also tolerating reversed Western/Eastern name order within a
// single artist block (e.g. "Oda Kazumasa" vs "Kazumasa Oda").
// Returns (anyOverlap, symmetricOverlapRatio in [0, 1]).
func matchArtistSets(a, b []model.ArtistRef) (bool, float64) {
	blocksA := artistBlocks(a)
	blocksB := artistBlocks(b)
	if len(blocksA) == 0 || len(blocksB) == 0 {
		return false, 0
	}
	matched := 0
	usedB := make([]bool, len(blocksB))
	for _, ba := range blocksA {
		toksA := substantiveTokens(ba)
		for j, bb := range blocksB {
			if usedB[j] {
				continue
			}
			if ba == bb {
				usedB[j] = true
				matched++
				break
			}
			if dice, _, _ := tokenSetSimilarity(toksA, substantiveTokens(bb)); dice >= 0.90 {
				usedB[j] = true
				matched++
				break
			}
		}
	}
	if matched == 0 {
		return false, 0
	}
	return true, float64(2*matched) / float64(len(blocksA)+len(blocksB))
}

// matchSingleArtistName matches a standalone artist name (for artist bio and
// discography lookup). It allows folded繁简/space differences and reversed
// name-word order ("Kazumasa Oda" <-> "Oda Kazumasa"), while rejecting
// multi-artist collaboration groups ("初音ミク、星乃一歌、...").
func matchSingleArtistName(targetName, candName string) bool {
	if len(splitArtistText(candName)) > 1 && len(splitArtistText(targetName)) == 1 {
		return false
	}
	want := normMatchText(targetName)
	got := normMatchText(candName)
	if want == "" || got == "" {
		return false
	}
	if want == got {
		return true
	}
	dice, _, _ := tokenSetSimilarity(substantiveTokens(stripBracketed(targetName)), substantiveTokens(stripBracketed(candName)))
	return dice >= 0.90
}
