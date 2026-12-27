package online

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

// normalizeInput applies Unicode NFKC (normalizing halfwidth katakana,
// fullwidth ASCII, Roman numerals, ligatures) while preserving Japanese
// dakuten/handakuten, and strips combining diacritics on Latin letters
// (e.g. "Édith" -> "edith", "Björk" -> "bjork").
func normalizeInput(s string) string {
	s = norm.NFKC.String(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r > 0x7F && unicode.Is(unicode.Latin, r) {
			for _, dr := range norm.NFD.String(string(r)) {
				if !unicode.Is(unicode.Mn, dr) {
					b.WriteRune(foldRune(dr))
				}
			}
			continue
		}
		b.WriteRune(foldRune(r))
	}
	return b.String()
}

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
	'鄒': '邹', '賴': '赖', '龔': '龚', '龐': '庞', '粵': '粤',
}

// kanaRomaji maps hiragana syllables (and digraphs) to [Hepburn, Kunrei-shiki].
var kanaRomaji = map[string][2]string{
	"あ": {"a", "a"}, "い": {"i", "i"}, "う": {"u", "u"}, "え": {"e", "e"}, "お": {"o", "o"},
	"か": {"ka", "ka"}, "き": {"ki", "ki"}, "く": {"ku", "ku"}, "け": {"ke", "ke"}, "こ": {"ko", "ko"},
	"さ": {"sa", "sa"}, "し": {"shi", "si"}, "す": {"su", "su"}, "せ": {"se", "se"}, "そ": {"so", "so"},
	"た": {"ta", "ta"}, "ち": {"chi", "ti"}, "つ": {"tsu", "tu"}, "て": {"te", "te"}, "と": {"to", "to"},
	"な": {"na", "na"}, "に": {"ni", "ni"}, "ぬ": {"nu", "nu"}, "ね": {"ne", "ne"}, "の": {"no", "no"},
	"は": {"ha", "ha"}, "ひ": {"hi", "hi"}, "ふ": {"fu", "hu"}, "へ": {"he", "he"}, "ほ": {"ho", "ho"},
	"ま": {"ma", "ma"}, "み": {"mi", "mi"}, "む": {"mu", "mu"}, "め": {"me", "me"}, "も": {"mo", "mo"},
	"や": {"ya", "ya"}, "ゆ": {"yu", "yu"}, "よ": {"yo", "yo"},
	"ら": {"ra", "ra"}, "り": {"ri", "ri"}, "る": {"ru", "ru"}, "れ": {"re", "re"}, "ろ": {"ro", "ro"},
	"わ": {"wa", "wa"}, "を": {"o", "o"}, "ん": {"n", "n"},
	"が": {"ga", "ga"}, "ぎ": {"gi", "gi"}, "ぐ": {"gu", "gu"}, "げ": {"ge", "ge"}, "ご": {"go", "go"},
	"ざ": {"za", "za"}, "じ": {"ji", "zi"}, "ず": {"zu", "zu"}, "ぜ": {"ze", "ze"}, "ぞ": {"zo", "zo"},
	"だ": {"da", "da"}, "ぢ": {"ji", "zi"}, "づ": {"zu", "du"}, "で": {"de", "de"}, "ど": {"do", "do"},
	"ば": {"ba", "ba"}, "び": {"bi", "bi"}, "ぶ": {"bu", "bu"}, "べ": {"be", "be"}, "ぼ": {"bo", "bo"},
	"ぱ": {"pa", "pa"}, "ぴ": {"pi", "pi"}, "ぷ": {"pu", "pu"}, "ぺ": {"pe", "pe"}, "ぽ": {"po", "po"},
	"ゔ": {"vu", "vu"}, "ぁ": {"a", "a"}, "ぃ": {"i", "i"}, "ぅ": {"u", "u"}, "ぇ": {"e", "e"}, "ぉ": {"o", "o"},
	"ゃ": {"ya", "ya"}, "ゅ": {"yu", "yu"}, "ょ": {"yo", "yo"}, "ゎ": {"wa", "wa"},
	"きゃ": {"kya", "kya"}, "きゅ": {"kyu", "kyu"}, "きょ": {"kyo", "kyo"},
	"しゃ": {"sha", "sya"}, "しゅ": {"shu", "syu"}, "しょ": {"sho", "syo"},
	"ちゃ": {"cha", "tya"}, "ちゅ": {"chu", "tyu"}, "ちょ": {"cho", "tyo"},
	"にゃ": {"nya", "nya"}, "にゅ": {"nyu", "nyu"}, "にょ": {"nyo", "nyo"},
	"ひゃ": {"hya", "hya"}, "ひゅ": {"hyu", "hyu"}, "ひょ": {"hyo", "hyo"},
	"みゃ": {"mya", "mya"}, "みゅ": {"myu", "myu"}, "みょ": {"myo", "myo"},
	"りゃ": {"rya", "rya"}, "りゅ": {"ryu", "ryu"}, "りょ": {"ryo", "ryo"},
	"ぎゃ": {"gya", "gya"}, "ぎゅ": {"gyu", "gyu"}, "ぎょ": {"gyo", "gyo"},
	"じゃ": {"ja", "zya"}, "じゅ": {"ju", "zyu"}, "じょ": {"jo", "zyo"},
	"びゃ": {"bya", "bya"}, "びゅ": {"byu", "byu"}, "びょ": {"byo", "byo"},
	"ぴゃ": {"pya", "pya"}, "ぴゅ": {"pyu", "pyu"}, "ぴょ": {"pyo", "pyo"},
	"ふぁ": {"fa", "fa"}, "ふぃ": {"fi", "fi"}, "ふぇ": {"fe", "fe"}, "ふぉ": {"fo", "fo"},
	"てぃ": {"ti", "ti"}, "でぃ": {"di", "di"}, "うぃ": {"wi", "wi"}, "うぇ": {"we", "we"},
}

func isKanaRune(r rune) bool {
	return (r >= 0x3041 && r <= 0x3096) || (r >= 0x30A1 && r <= 0x30FA) || r == 0x30FC
}

func isPureKana(s string) bool {
	hasKana := false
	for _, r := range s {
		if !isKanaRune(r) {
			return false
		}
		hasKana = true
	}
	return hasKana
}

func romanizeKana(s string, kunrei bool) string {
	idx := 0
	if kunrei {
		idx = 1
	}
	runes := make([]rune, 0, len(s))
	for _, r := range s {
		if r >= 0x30A1 && r <= 0x30F6 {
			r -= 0x60 // Katakana -> Hiragana
		}
		runes = append(runes, r)
	}
	var b strings.Builder
	doubleNext := false
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		if ch == 'っ' {
			doubleNext = true
			continue
		}
		piece := ""
		if i+1 < len(runes) {
			if pair, ok := kanaRomaji[string(runes[i:i+2])]; ok {
				piece = pair[idx]
				i++
			}
		}
		if piece == "" {
			if ch == 'ー' {
				cur := b.String()
				if len(cur) > 0 {
					last := cur[len(cur)-1]
					if last == 'a' || last == 'i' || last == 'u' || last == 'e' || last == 'o' {
						piece = string(last)
					}
				}
			} else if single, ok := kanaRomaji[string(ch)]; ok {
				piece = single[idx]
			}
		}
		if doubleNext {
			doubleNext = false
			if len(piece) > 0 {
				c := piece[0]
				if c >= 'a' && c <= 'z' && c != 'a' && c != 'i' && c != 'u' && c != 'e' && c != 'o' {
					b.WriteByte(c)
				}
			}
		}
		b.WriteString(piece)
	}
	return b.String()
}

// kanaRomajiVariants returns deduplicated Hepburn & Kunrei-shiki romanizations
// for pure-kana strings (or kana runs inside a name).
func kanaRomajiVariants(s string) []string {
	s = norm.NFKC.String(s)
	var out []string
	add := func(v string) {
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	if isPureKana(s) {
		add(romanizeKana(s, false))
		add(romanizeKana(s, true))
		return out
	}
	var run []rune
	flush := func() {
		if len(run) >= 2 {
			sub := string(run)
			add(romanizeKana(sub, false))
			add(romanizeKana(sub, true))
		}
		run = run[:0]
	}
	for _, r := range s {
		if isKanaRune(r) {
			run = append(run, r)
		} else {
			flush()
		}
	}
	flush()
	return out
}

func kanaMatchesRomaji(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if isPureKana(a) && slices.Contains(kanaRomajiVariants(a), b) {
		return true
	}
	if isPureKana(b) && slices.Contains(kanaRomajiVariants(b), a) {
		return true
	}
	return false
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
	case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) || r == 'ー':
		return scriptCJK
	case unicode.IsLetter(r):
		return scriptLatin
	default:
		return scriptNone
	}
}

// harmlessNoiseTags are release annotations that do not indicate a different
// recording and should not penalize token-set overlap.
var harmlessNoiseTags = map[string]bool{
	"remaster":   true,
	"remastered": true,
	"explicit":   true,
	"clean":      true,
}

var canonicalTags = map[string]string{
	"ft":           "feat",
	"featuring":    "feat",
	"inst":         "inst",
	"instrumental": "inst",
	"offvocal":     "inst",
	"lessvocal":    "inst",
	"novocal":      "inst",
	"karaoke":      "inst",
	"カラオケ":         "inst",
	"インスト":         "inst",
	"インストゥルメンタル":   "inst",
	"オフボーカル":       "inst",
	"伴奏":           "inst",
	"伴奏版":          "inst",
	"伴奏曲":          "inst",
	"纯伴奏":          "inst",
	"原版伴奏":         "inst",
	"消音版":          "inst",
	"无人声":          "inst",
	"无人声版":         "inst",
	"纯音乐":          "inst",
	"纯音乐版":         "inst",
	"ver":          "ver",
	"version":      "ver",
	"live":         "live",
	"现场":           "live",
	"现场版":          "live",
	"演唱会":          "live",
	"演唱会版":         "live",
	"remix":        "remix",
	"混音":           "remix",
	"混音版":          "remix",
	"dj":           "dj",
	"dj版":          "dj",
	"acoustic":     "acoustic",
	"unplugged":    "acoustic",
	"不插电":          "acoustic",
	"不插电版":         "acoustic",
	"demo":         "demo",
	"cover":        "cover",
	"covered":      "cover",
	"tribute":      "cover",
	"歌ってみた":        "cover",
	"翻唱":           "cover",
	"翻唱版":          "cover",
	"翻自":           "cover",
	"国语":           "lang_zh",
	"国语版":          "lang_zh",
	"中文版":          "lang_zh",
	"普通话版":         "lang_zh",
	"mandarin":     "lang_zh",
	"粤语":           "lang_yue",
	"粤语版":          "lang_yue",
	"cantonese":    "lang_yue",
	"英语版":          "lang_en",
	"英文版":          "lang_en",
	"english":      "lang_en",
	"日语版":          "lang_ja",
	"日文版":          "lang_ja",
	"japanese":     "lang_ja",
	"韩语版":          "lang_ko",
	"韩文版":          "lang_ko",
	"korean":       "lang_ko",
	"钢琴版":          "piano",
	"钢琴曲":          "piano",
	"piano":        "piano",
	"吉他版":          "guitar",
	"guitar":       "guitar",
	"加速":           "spedup",
	"加速版":          "spedup",
	"spedup":       "spedup",
	"nightcore":    "spedup",
	"降调":           "slowed",
	"降调版":          "slowed",
	"慢速":           "slowed",
	"慢速版":          "slowed",
	"slowed":       "slowed",
	"升调":           "pitched",
	"升调版":          "pitched",
	"女声版":          "female",
	"女生版":          "female",
	"男声版":          "male",
	"男生版":          "male",
}

// qualifierTags are canonical version/language/instrument/speed tags that MUST
// match on both sides so e.g. 伴奏/粤语版/钢琴版/降调版 never cross-match originals.
var qualifierTags = map[string]bool{
	"inst":     true,
	"live":     true,
	"remix":    true,
	"dj":       true,
	"acoustic": true,
	"demo":     true,
	"cover":    true,
	"lang_zh":  true,
	"lang_yue": true,
	"lang_en":  true,
	"lang_ja":  true,
	"lang_ko":  true,
	"piano":    true,
	"guitar":   true,
	"spedup":   true,
	"slowed":   true,
	"pitched":  true,
	"female":   true,
	"male":     true,
}

var cjkVersionSuffixes = []string{
	"原版伴奏", "纯音乐版", "纯音乐", "纯伴奏", "伴奏版", "伴奏曲", "伴奏", "消音版", "无人声版", "无人声",
	"演唱会版", "演唱会", "现场版", "现场",
	"混音版", "混音", "不插电版", "不插电", "翻唱版", "翻唱",
	"普通话版", "国语版", "中文版", "粤语版", "英语版", "英文版", "日语版", "日文版", "韩语版", "韩文版",
	"钢琴版", "钢琴曲", "吉他版", "加速版", "降调版", "慢速版", "升调版", "女声版", "女生版", "男声版", "男生版",
}

// substantiveTokens extracts substantive word/script blocks from s, normalizing
// via NFKC + Latin accent stripping + Trad/Simp CJK folding, stripping only
// symbols while keeping meaningful content (including inside brackets) and
// canonicalizing equivalent version/language/instrument tags.
func substantiveTokens(s string) []string {
	s = normalizeInput(s)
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

	var out []string
	for i := 0; i < len(raw); i++ {
		tok := raw[i]
		// Collapse common two-word instrumental / backing-track phrases so
		// "Off Vocal", "Less Vocal", "Without Vocal", "No Vocal", "Minus One",
		// and "Backing Track" all normalize to the strict "inst" qualifier.
		if i+1 < len(raw) {
			next := raw[i+1]
			switch {
			case (tok == "off" || tok == "less" || tok == "without" || tok == "no") && (next == "vocal" || next == "vocals"):
				out = append(out, "inst")
				i++
				continue
			case tok == "minus" && (next == "one" || next == "1"):
				out = append(out, "inst")
				i++
				continue
			case tok == "backing" && next == "track":
				out = append(out, "inst")
				i++
				continue
			case tok == "sped" && next == "up":
				out = append(out, "spedup")
				i++
				continue
			case tok == "dj" && next == "版":
				out = append(out, "dj")
				i++
				continue
			}
		}
		if harmlessNoiseTags[tok] {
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

func extractQualifiers(tokens []string) map[string]bool {
	var out map[string]bool
	for _, tok := range tokens {
		if qualifierTags[tok] {
			if out == nil {
				out = map[string]bool{}
			}
			out[tok] = true
		}
	}
	return out
}

func qualifiersCompatible(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

// tokenSetSimilarity computes order-independent character-weighted Sørensen–Dice
// and subset-containment scores between two token lists, also recognizing
// kana <-> romaji token pairs (e.g. "キラキラ" <-> "kirakira").
func tokenSetSimilarity(a, b []string) (dice, containment float64, overlapRunes int) {
	if len(a) == 0 || len(b) == 0 {
		return 0, 0, 0
	}
	weightA := 0
	for _, tok := range a {
		weightA += len([]rune(tok))
	}
	weightB := 0
	for _, tok := range b {
		weightB += len([]rune(tok))
	}
	usedB := make([]bool, len(b))
	// First pass: exact token matches.
	matchedA := make([]bool, len(a))
	for i, ta := range a {
		for j, tb := range b {
			if !usedB[j] && ta == tb {
				matchedA[i] = true
				usedB[j] = true
				overlapRunes += len([]rune(ta))
				break
			}
		}
	}
	// Second pass: kana <-> romaji equivalents (using average rune weight so
	// dice stays <= 1.0 even though romaji is longer than kana).
	for i, ta := range a {
		if matchedA[i] {
			continue
		}
		for j, tb := range b {
			if !usedB[j] && kanaMatchesRomaji(ta, tb) {
				matchedA[i] = true
				usedB[j] = true
				overlapRunes += (len([]rune(ta)) + len([]rune(tb))) / 2
				break
			}
		}
	}
	if overlapRunes == 0 {
		return 0, 0, 0
	}
	dice = min(1.0, float64(2*overlapRunes)/float64(weightA+weightB))
	minW := min(weightA, weightB)
	containment = min(1.0, float64(overlapRunes)/float64(minW))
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

// allowedDurationDiff returns a confidence- and length-adaptive duration
// tolerance: 3% of track length with a minimum floor (8s for 3-way matches,
// 4s for artist/album matches, strict 2s for approximate Tier-1 matches).
func allowedDurationDiff(targetDur time.Duration, artistHit, albumHit bool) time.Duration {
	rel := targetDur * 3 / 100
	switch {
	case artistHit && albumHit:
		return max(maxExactAllDurationDiff, rel)
	case artistHit || albumHit:
		return max(maxAltDurationDiff, rel)
	default:
		return 2 * time.Second
	}
}

// matchTitleSimilarity scores whether two track titles refer to the same
// recording using order-independent substantive token-set overlap while
// enforcing version/language/instrument/speed qualifier compatibility.
// Returns (matched, similarityScore in (0, 1], coreRunes).
func matchTitleSimilarity(targetTitle string, targetArtists []model.ArtistRef, candTitle string, candArtists []model.ArtistRef) (bool, float64, int) {
	tClean := stripArtistPrefix(targetTitle, targetArtists)
	cClean := stripArtistPrefix(candTitle, candArtists)

	tFull := substantiveTokens(tClean)
	cFull := substantiveTokens(cClean)
	if len(tFull) == 0 || len(cFull) == 0 {
		return false, 0, 0
	}
	// Reject version/language/instrument/speed mismatches.
	if !qualifiersCompatible(extractQualifiers(tFull), extractQualifiers(cFull)) {
		return false, 0, 0
	}

	// 1. Full substantive token-set match (order-independent, preserves feat/inst/ver).
	dice, containment, overlap := tokenSetSimilarity(tFull, cFull)
	if dice >= 0.85 {
		return true, dice, overlap
	}

	// 2. Bracket-stripped core token-set match (handles bilingual/subtitle
	// parentheses like "ラブ・ストーリーは突然に (突如其来的爱情)" after qualifier
	// compatibility has already been verified above).
	tCore := substantiveTokens(stripBracketed(tClean))
	cCore := substantiveTokens(stripBracketed(cClean))
	if len(tCore) > 0 && len(cCore) > 0 {
		coreDice, _, coreOverlap := tokenSetSimilarity(tCore, cCore)
		if coreDice >= 0.90 {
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

// artistBlocks splits credited artists into individual normalized artist blocks.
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

func artistBlockEqual(a, b string) bool {
	if a == b || kanaMatchesRomaji(a, b) {
		return true
	}
	// Also check kana run romanizations against compact Latin name (e.g. "宇多田ヒカル" / "ヨルシカ").
	for _, v := range kanaRomajiVariants(a) {
		if v == b {
			return true
		}
	}
	for _, v := range kanaRomajiVariants(b) {
		if v == a {
			return true
		}
	}
	return false
}

// matchArtistSets compares two multi-artist credit lists as unordered sets of
// artist blocks, supporting kana <-> romaji (e.g. "ヨルシカ" <-> "Yorushika")
// and reversed name order within a single artist block ("Oda Kazumasa" <-> "Kazumasa Oda").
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
			if artistBlockEqual(ba, bb) {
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
// discography lookup). It supports NFKC, Trad/Simp folding, kana <-> romaji
// ("ヨルシカ" <-> "Yorushika"), and reversed name-word order ("Kazumasa Oda" <->
// "Oda Kazumasa"), while rejecting multi-artist collaboration groups.
func matchSingleArtistName(targetName, candName string) bool {
	if len(splitArtistText(candName)) > 1 && len(splitArtistText(targetName)) == 1 {
		return false
	}
	want := normMatchText(targetName)
	got := normMatchText(candName)
	if want == "" || got == "" {
		return false
	}
	if artistBlockEqual(want, got) {
		return true
	}
	dice, _, _ := tokenSetSimilarity(substantiveTokens(stripBracketed(targetName)), substantiveTokens(stripBracketed(candName)))
	return dice >= 0.90
}
