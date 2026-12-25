package archive

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

type archiveEncodingCandidate struct {
	name  string
	enc   encoding.Encoding
	score func(rawNames []string) int
}

var (
	commonSimplifiedSet  = buildRuneSet(commonSimplifiedChars)
	commonTraditionalSet = buildRuneSet(commonTraditionalChars)
	commonJapaneseKanji  = buildRuneSet(commonJapaneseKanjiChars)
)

const (
	commonSimplifiedChars = "画集封面漫画图包图片照片壁纸合集风景美女人物第话卷章册页全彩无修汉化中文简体目录正文附赠特典彩页插画本子同人新刊精选系列高清原图摄影写真专辑动画游戏角色设计素材教程下载整理文件夹预览汇总" +
		"的一是不了人我在有他这为之大来以个中上们到说国和地也子时道出而要于就下得可你年生自会那后能对着事其里所去行过家十用发天如然作方成者多日都三小军二无同么经法当起与好看学进种将还分此心前面又定见只主没公从" +
		"黑白红蓝绿黄紫金银雪花月星云海山林水火风雷光影春夏秋冬昼夜前后左右内外上下大小新旧长短高低强弱快慢真假善恶美丑爱恨情缘梦境世界物语传说幻想未来物"

	commonTraditionalChars = "畫集封面漫畫圖包圖片照片壁紙合集風景美女人物第話卷章冊頁全彩無修漢化中文繁體目錄正文附贈特典彩頁插畫本子同人新刊精選系列高清原圖攝影寫真專輯動畫遊戲角色設計素材教學下載整理資料夾檔案預覽書籤繪師作品" +
		"的一是不了人我在有他這為之大來以個中上們到說國和地也子時道出而要於就下得可你年生自會那後能對著事其裡所去行過家十用發天如然作方成者多日都三小軍二無同麼經法當起與好看學進種將還分此心前面又定見只主沒公從" +
		"黑白紅藍綠黃紫金銀雪花月星雲海山林水火風雷光影春夏秋冬晝夜前後左右內外上下大小新舊長短高低強弱快慢真假善惡美醜愛恨情緣夢境世界物語傳說幻想未來"

	commonJapaneseKanjiChars = "表紙巻話頁漫画画集画像写真集同人誌新刊既刊特典付録挿絵彩色単行本完全版総集編番外編前編後編上下中初回限定設定資料集原画集壁紙風景人物背景作品一覧目次裏表紙奥付解説収録制作編集発行発売著者作者絵師日本語第章節部編回集巻冊枚点組版" +
		"一二三四五六七八九十百千万大小中高前後左右内外新旧本名月日年時分秒人男女子供学園学校先生生徒少女少年魔法世界物語伝説幻想戦記騎士王姫神魔龍竜剣星海空雲雨雪花森山川火水風光影闇黒白赤青緑黄紫金銀春夏秋冬"
)

func buildRuneSet(s string) map[rune]struct{} {
	m := make(map[rune]struct{}, utf8.RuneCountInString(s))
	for _, r := range s {
		m[r] = struct{}{}
	}
	return m
}

// normalizeEncodingKey strips case, hyphens, underscores, and spaces for lenient matching.
func normalizeEncodingKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '-' || c == '_' || c == ' ' {
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// parseEncodingOverride parses an optional encoding/codepage override string (e.g. "shift-jis",
// "932", "gb18030", "936", "big5", "950", "euc-kr", "949", "cp437", "437", "utf-8", "auto", "").
// Returns the Go encoding (if any), whether UTF-8 is explicitly forced, and the Windows codepage
// value suitable for 7-Zip/NanaZip "-mcp=<code>" (empty when automatic).
func parseEncodingOverride(spec string) (enc encoding.Encoding, forceUTF8 bool, codePage string) {
	key := normalizeEncodingKey(spec)
	switch key {
	case "", "auto":
		return nil, false, ""
	case "utf8", "65001":
		return nil, true, "65001"
	case "gb18030", "gbk", "gb2312", "cp936", "ms936", "936":
		return simplifiedchinese.GB18030, false, "936"
	case "shiftjis", "sjis", "cp932", "ms932", "windows31j", "932":
		return japanese.ShiftJIS, false, "932"
	case "big5", "cp950", "ms950", "950":
		return traditionalchinese.Big5, false, "950"
	case "euckr", "cp949", "ms949", "uhc", "ksx1001", "949":
		return korean.EUCKR, false, "949"
	case "cp437", "ibm437", "oem437", "437":
		return charmap.CodePage437, false, "437"
	default:
		// Allow raw numeric Windows code pages (e.g. "1252", "866") to flow through to 7z -mcp.
		if n, err := strconv.Atoi(key); err == nil && n > 0 && n <= 65535 {
			return nil, false, strconv.Itoa(n)
		}
		return nil, false, ""
	}
}

// selectArchiveEncoding picks one consistent legacy encoding for an archive's non-UTF-8 entries,
// honoring an explicit override when provided and otherwise jointly voting across all non-UTF-8
// raw filenames in the archive.
func selectArchiveEncoding(override string, nonUTF8RawNames []string) (encoding.Encoding, bool) {
	enc, forceUTF8, _ := parseEncodingOverride(override)
	if forceUTF8 {
		return nil, true
	}
	if enc != nil {
		return enc, false
	}
	if len(nonUTF8RawNames) == 0 {
		return nil, false
	}
	return detectArchiveEncoding(nonUTF8RawNames), false
}

// decodeArchiveEntryName decodes a single archive entry name using the archive-selected encoding.
// Valid UTF-8 strings (including pure ASCII) are preserved unless a non-UTF-8 override was explicitly
// requested and the raw string contains non-ASCII bytes.
func decodeArchiveEntryName(raw string, isExplicitUTF8 bool, enc encoding.Encoding, forceUTF8 bool, hasExplicitOverride bool) string {
	if raw == "" || isExplicitUTF8 || forceUTF8 {
		return raw
	}
	if !hasExplicitOverride && utf8.ValidString(raw) {
		return raw
	}
	if isPureASCII(raw) {
		return raw
	}
	if enc == nil {
		return raw
	}
	decoded, err := enc.NewDecoder().String(raw)
	if err != nil || !utf8.ValidString(decoded) {
		return raw
	}
	return decoded
}

func isPureASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// detectArchiveEncoding performs archive-level joint voting across all non-UTF-8 filenames
// to choose the most plausible encoding among GB18030, Shift-JIS, Big5, EUC-KR, and CP437.
func detectArchiveEncoding(nonUTF8RawNames []string) encoding.Encoding {
	if len(nonUTF8RawNames) == 0 {
		return nil
	}
	candidates := []archiveEncodingCandidate{
		{name: "gb18030", enc: simplifiedchinese.GB18030, score: scoreGB18030},
		{name: "shift-jis", enc: japanese.ShiftJIS, score: scoreShiftJIS},
		{name: "big5", enc: traditionalchinese.Big5, score: scoreBig5},
		{name: "euc-kr", enc: korean.EUCKR, score: scoreEUCKR},
		{name: "cp437", enc: charmap.CodePage437, score: scoreCP437},
	}

	bestIdx := 0
	bestScore := candidates[0].score(nonUTF8RawNames)
	for i := 1; i < len(candidates); i++ {
		sc := candidates[i].score(nonUTF8RawNames)
		if sc > bestScore {
			bestScore = sc
			bestIdx = i
		}
	}
	return candidates[bestIdx].enc
}

func isBadDecodedRune(r rune) bool {
	return r < 0x20 || (r >= 0x7F && r <= 0x9F) || (r >= 0xE000 && r <= 0xF8FF)
}

func isCJKPunctOrFullwidth(r rune) bool {
	return (r >= 0x3000 && r <= 0x303F) || (r >= 0xFF01 && r <= 0xFF5E) || (r >= 0xFE30 && r <= 0xFE4F) || r == '—' || r == '…' || r == '·' || r == '〜' || r == '・'
}

func isBoxOrMiscSymbol(r rune) bool {
	return (r >= 0x2500 && r <= 0x259F) || (r >= 0x2200 && r <= 0x23FF) || (r >= 0x0370 && r <= 0x04FF)
}

func scoreShiftJIS(rawNames []string) int {
	dec := japanese.ShiftJIS.NewDecoder()
	total := 0
	for _, raw := range rawNames {
		decoded, err := dec.String(raw)
		if err != nil {
			total -= 200
			continue
		}
		// Rune-level evaluation
		for _, r := range decoded {
			if r < 0x80 {
				if r < 0x20 || r == 0x7F {
					total -= 60
				}
				continue
			}
			switch {
			case r == unicode.ReplacementChar:
				total -= 120
			case isBadDecodedRune(r):
				total -= 60
			case r >= 0x3040 && r <= 0x309F: // Hiragana
				total += 16
			case r >= 0x30A0 && r <= 0x30FF: // Full-width Katakana
				total += 16
			case r >= 0xFF61 && r <= 0xFF9F: // Half-width Katakana (common mojibake from GBK/Big5/EUC-KR!)
				total -= 14
			case r >= 0x4E00 && r <= 0x9FFF: // Kanji
				if _, common := commonJapaneseKanji[r]; common {
					total += 5
				}
			case isCJKPunctOrFullwidth(r):
				total += 5
			case isBoxOrMiscSymbol(r):
				total -= 8
			default:
				total -= 4
			}
		}

		// Raw Shift-JIS byte-band validation (JIS Level 1 vs Level 2 vs invalid/vendor).
		b := []byte(raw)
		for i := 0; i < len(b); {
			c := b[i]
			if c < 0x80 {
				i++
				continue
			}
			if c >= 0xA1 && c <= 0xDF {
				// Single-byte half-width katakana already penalized above.
				i++
				continue
			}
			if ((c >= 0x81 && c <= 0x9F) || (c >= 0xE0 && c <= 0xFC)) && i+1 < len(b) {
				c2 := b[i+1]
				if (c2 >= 0x40 && c2 <= 0x7E) || (c2 >= 0x80 && c2 <= 0xFC) {
					code := (uint16(c) << 8) | uint16(c2)
					switch {
					case code >= 0x889F && code <= 0x9872: // JIS Level 1 Kanji (2,965 most common Kanji)
						total += 8
					case (code >= 0x989F && code <= 0x9FFC) || (code >= 0xE040 && code <= 0xEAA4): // JIS Level 2 Kanji
						total += 2
					case code >= 0xEB00: // Vendor/IBM extended
						total -= 8
					}
					i += 2
					continue
				}
			}
			i++
		}
	}
	return total
}

func scoreGB18030(rawNames []string) int {
	dec := simplifiedchinese.GB18030.NewDecoder()
	total := 0
	for _, raw := range rawNames {
		decoded, err := dec.String(raw)
		if err != nil {
			total -= 200
			continue
		}
		for _, r := range decoded {
			if r < 0x80 {
				if r < 0x20 || r == 0x7F {
					total -= 60
				}
				continue
			}
			switch {
			case r == unicode.ReplacementChar:
				total -= 120
			case isBadDecodedRune(r):
				total -= 60
			case r >= 0x3400 && r <= 0x4DBF: // CJK Extension A (very rare in filenames; frequent Shift-JIS mojibake)
				total -= 12
			case r >= 0x4E00 && r <= 0x9FFF:
				if _, common := commonSimplifiedSet[r]; common {
					total += 5
				}
			case isBoxOrMiscSymbol(r):
				total -= 8
			}
		}

		// Raw GB18030 byte-band evaluation.
		b := []byte(raw)
		for i := 0; i < len(b); {
			c1 := b[i]
			if c1 < 0x80 {
				i++
				continue
			}
			if c1 >= 0x81 && c1 <= 0xFE && i+1 < len(b) {
				c2 := b[i+1]
				// 4-byte GB18030 sequence
				if c2 >= 0x30 && c2 <= 0x39 && i+3 < len(b) && b[i+2] >= 0x81 && b[i+2] <= 0xFE && b[i+3] >= 0x30 && b[i+3] <= 0x39 {
					total -= 10
					i += 4
					continue
				}
				if (c2 >= 0x40 && c2 <= 0x7E) || (c2 >= 0x80 && c2 <= 0xFE) {
					switch {
					case c1 >= 0xB0 && c1 <= 0xD7 && c2 >= 0xA1 && c2 <= 0xFE:
						// GB2312 Level 1 Simplified Hanzi (3,755 most common Chinese chars)
						total += 9
					case c1 >= 0xD8 && c1 <= 0xF7 && c2 >= 0xA1 && c2 <= 0xFE:
						// GB2312 Level 2 Hanzi
						total += 3
					case c1 >= 0xA1 && c1 <= 0xA3 && c2 >= 0xA1 && c2 <= 0xFE:
						// GB2312 punctuation & fullwidth ASCII
						total += 4
					case c1 >= 0xA4 && c1 <= 0xA5 && c2 >= 0xA1 && c2 <= 0xFE:
						// GB2312 Hiragana/Katakana slot: major Big5 common-Hanzi collision band!
						total -= 4
					case c1 >= 0xA6 && c1 <= 0xAF && c2 >= 0xA1 && c2 <= 0xFE:
						// Greek/Cyrillic/Zhuyin/Box-drawing/unassigned: Big5/EUC-KR collision band
						total -= 10
					default:
						// GBK extension (lead 0x81..0xA0 or trail 0x40..0xA0):
						// Primary landing zone for Shift-JIS & Big5 misdecoded as GB18030.
						total -= 4
					}
					i += 2
					continue
				}
			}
			i++
		}
	}
	return total
}

func scoreBig5(rawNames []string) int {
	dec := traditionalchinese.Big5.NewDecoder()
	total := 0
	for _, raw := range rawNames {
		decoded, err := dec.String(raw)
		if err != nil {
			total -= 200
			continue
		}
		for _, r := range decoded {
			if r < 0x80 {
				if r < 0x20 || r == 0x7F {
					total -= 60
				}
				continue
			}
			switch {
			case r == unicode.ReplacementChar:
				total -= 120
			case isBadDecodedRune(r):
				total -= 60
			case r >= 0x4E00 && r <= 0x9FFF:
				if _, common := commonTraditionalSet[r]; common {
					total += 5
				}
			case isCJKPunctOrFullwidth(r):
				total += 4
			case isBoxOrMiscSymbol(r):
				total -= 8
			default:
				total -= 4
			}
		}

		// Raw Big5 byte-band evaluation.
		b := []byte(raw)
		for i := 0; i < len(b); {
			c1 := b[i]
			if c1 < 0x80 {
				i++
				continue
			}
			if c1 >= 0x81 && c1 <= 0xFE && i+1 < len(b) {
				c2 := b[i+1]
				if (c2 >= 0x40 && c2 <= 0x7E) || (c2 >= 0xA1 && c2 <= 0xFE) {
					code := (uint16(c1) << 8) | uint16(c2)
					switch {
					case code >= 0xA440 && code <= 0xC67E:
						// Big5 Common Hanzi (5,401 most frequent Traditional Chinese chars).
						// Bytes in 0xA4..0xAF or trail 0x40..0x7E are strongly distinctive vs GB2312;
						// bytes in 0xB0..0xC6 x 0xA1..0xFE overlap GB2312 Level 1 so use a slightly lower base.
						if c1 <= 0xAF || c2 <= 0x7E {
							total += 10
						} else {
							total += 7
						}
					case code >= 0xC940 && code <= 0xF9D5:
						// Big5 Secondary (less frequent) Hanzi
						total += 2
					case code >= 0xA140 && code <= 0xA3BF:
						// Big5 punctuation/symbols (handled partly via rune score)
						total += 1
					default:
						total -= 10
					}
					i += 2
					continue
				}
			}
			i++
		}
	}
	return total
}

// isCommonHangulSyllable checks whether a Hangul syllable (U+AC00..U+D7A3) uses natural,
// everyday Korean medial/final jamo rather than uniformly random KS X 1001 byte collisions.
func isCommonHangulSyllable(r rune) (common bool, rare bool) {
	idx := int(r - 0xAC00)
	cho := idx / (21 * 28)
	jung := (idx / 28) % 21
	jong := idx % 28

	// Complex double-consonant codas (ㄳ, ㄵ, ㄶ, ㄺ, ㄻ, ㄼ, ㄽ, ㄾ, ㄿ, ㅀ, ㅄ)
	// and rare single codas (ㄲ, ㄷ, ㅋ, ㅌ, ㅍ) occur rarely in filenames but dominate random bytes.
	switch jong {
	case 2, 3, 5, 6, 7, 9, 10, 11, 12, 13, 14, 15, 18, 24, 25, 26:
		return false, true
	}

	// Rare medial vowels: ㅒ(3), ㅙ(10), ㅞ(15)
	switch jung {
	case 3, 10, 15:
		return false, true
	}

	// Tense initials (ㄲ=1, ㄸ=4, ㅃ=8, ㅆ=10, ㅉ=13) combined with uncommon codas or vowels
	isTenseCho := cho == 1 || cho == 4 || cho == 8 || cho == 10 || cho == 13
	if isTenseCho && (jong != 0 && jong != 1 && jong != 4 && jong != 8 && jong != 16 && jong != 17 && jong != 19 && jong != 21) {
		return false, true
	}

	// Very common everyday finals: none(0), ㄱ(1), ㄴ(4), ㄹ(8), ㅁ(16), ㅂ(17), ㅅ(19), ㅇ(21)
	switch jong {
	case 0, 1, 4, 8, 16, 17, 19, 21:
		return true, false
	default:
		// Moderately common finals: ㅆ(20), ㅈ(22), ㅊ(23), ㅎ(27)
		return false, false
	}
}

func scoreEUCKR(rawNames []string) int {
	dec := korean.EUCKR.NewDecoder()
	total := 0
	for _, raw := range rawNames {
		decoded, err := dec.String(raw)
		if err != nil {
			total -= 200
			continue
		}
		for _, r := range decoded {
			if r < 0x80 {
				if r < 0x20 || r == 0x7F {
					total -= 60
				}
				continue
			}
			switch {
			case r == unicode.ReplacementChar:
				total -= 120
			case isBadDecodedRune(r):
				total -= 60
			case r >= 0xAC00 && r <= 0xD7A3: // Hangul Syllables
				common, rare := isCommonHangulSyllable(r)
				if common {
					total += 13
				} else if rare {
					total -= 7
				} else {
					total += 4
				}
			case r >= 0x4E00 && r <= 0x9FFF: // Hanja
				total += 1
			case isCJKPunctOrFullwidth(r):
				total += 3
			case isBoxOrMiscSymbol(r):
				total -= 8
			default:
				total -= 5
			}
		}

		// Raw EUC-KR / CP949 byte-band evaluation: heavily penalize CP949-only UHC syllables
		// (lead < 0xB0 or trail < 0xA1), which modern Korean filenames virtually never use
		// but Shift-JIS / Big5 / GBK bytes constantly trigger.
		b := []byte(raw)
		for i := 0; i < len(b); {
			c1 := b[i]
			if c1 < 0x80 {
				i++
				continue
			}
			if c1 >= 0x81 && c1 <= 0xFE && i+1 < len(b) {
				c2 := b[i+1]
				if (c2 >= 0x41 && c2 <= 0x5A) || (c2 >= 0x61 && c2 <= 0x7A) || (c2 >= 0x81 && c2 <= 0xFE) {
					if c1 >= 0xB0 && c1 <= 0xC8 && c2 >= 0xA1 && c2 <= 0xFE {
						// Standard KS X 1001 Hangul block (scored via syllable naturalness above).
						total += 2
					} else if c1 < 0xA1 || c2 < 0xA1 {
						// CP949-only UHC extension (obscure Hangul combinations).
						total -= 18
					}
					i += 2
					continue
				}
			}
			i++
		}
	}
	return total
}

func scoreCP437(rawNames []string) int {
	dec := charmap.CodePage437.NewDecoder()
	total := 0
	for _, raw := range rawNames {
		decoded, err := dec.String(raw)
		if err != nil {
			total -= 200
			continue
		}
		nonASCIIRun := 0
		for _, r := range decoded {
			if r < 0x80 {
				nonASCIIRun = 0
				if r < 0x20 || r == 0x7F {
					total -= 60
				}
				continue
			}
			nonASCIIRun++
			if nonASCIIRun >= 3 {
				// 3+ consecutive high bytes almost always indicate multi-byte CJK rather than Latin accents.
				total -= 6
			}
			switch {
			case unicode.IsLetter(r) && r >= 0x00C0 && r <= 0x00FF:
				total += 8
			case r >= 0x2500 && r <= 0x259F: // Box drawing / block elements
				total -= 14
			case isBoxOrMiscSymbol(r):
				total -= 10
			default:
				total -= 10
			}
		}
	}
	return total
}
