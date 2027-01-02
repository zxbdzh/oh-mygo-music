package lyrics

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"mygo-music/internal/music"
)

const (
	// headerLineLimit 只看歌词头部这么多行，之外的行一律不看。
	headerLineLimit = 20
	// headerMaxLineRunes 是单行的字符上限，超长的行只看开头这么多。
	headerMaxLineRunes = 200
	// headerMaxLineBytes 是拼逐词文本的字节上限，防止无上限拼接。
	headerMaxLineBytes = 4 * headerMaxLineRunes
	// headerNameLimit 是名字的字符上限，超过就是一句话。
	headerNameLimit = 40
	// headerMaxNames 是一行最多取的名字数。
	headerMaxNames = 8
)

// headerNameMarks 出现在名字里就说明这不是人名；撇号不在其中，外文人名需要它。
const headerNameMarks = "，。！？；…「」“”()（）:："

// headerOrgWords 出现在名字里就说明这是公司或厂牌，不是词曲或制作人。
var headerOrgWords = []string{"公司", "集团", "有限", "工作室", "厂牌"}

// headerBlanks 是歌词头里常见的空署名，不当作人名展示。
var headerBlanks = map[string]bool{
	"无": true, "未知": true, "不详": true, "佚名": true, "暂无": true, "待定": true,
	"作词": true, "作曲": true, "词曲": true, "制作": true, "编曲": true,
	"unknown": true, "n/a": true, "na": true, "none": true, "null": true, "undefined": true, "tbd": true,
	"-": true, "--": true, "—": true, "——": true, "？": true, "?": true, "*": true, ".": true, "…": true,
}

// HeaderCredits 只从歌词头部明确写出的署名里取名字：冒号前必须是完整的作词、作曲、词曲或制作这类标记。
// 编曲、录音、OP 和制作公司都不算；遇到正文就停，不从歌词、句子或翻译里猜，也不留下歌词正文。
// 没有资料时返回 nil，名字不带 ID。
func HeaderCredits(l *music.Lyrics) *music.WorkCredits {
	if l == nil {
		return nil
	}
	var out music.WorkCredits
	seen := map[string]bool{}
	line := func(raw string) bool { // 返回 false 表示正文开始，后面不再看
		text, ok := headerText(raw)
		if !ok || text == "" {
			return true // 元数据头和空行不算正文，接着看
		}
		at := strings.IndexAny(text, ":：")
		if at <= 0 {
			return false // 没有冒号的行是正文
		}
		writer, producer, ok := headerRoles(strings.TrimSpace(text[:at]))
		if !ok {
			return IsCredit(text) // 编曲、录音、OP 这类别的署名行看过就算，其余是正文
		}
		_, size := utf8.DecodeRuneInString(text[at:]) // 全角冒号占多个字节，名字要从整个冒号之后取
		for _, name := range headerNames(text[at+size:]) {
			key := strings.ToLower(name) // 去重按小写名字；词曲和制作各算一次
			if writer && !seen["w:"+key] {
				seen["w:"+key] = true
				out.Writers = append(out.Writers, music.Artist{Name: name})
			}
			if producer && !seen["p:"+key] {
				seen["p:"+key] = true
				out.Producers = append(out.Producers, music.Artist{Name: name})
			}
		}
		return true
	}
	// SplitN 只切出头部那么多行，不为整段正文建切片。
	for i, raw := range strings.SplitN(l.LRC, "\n", headerLineLimit+1) {
		if i == headerLineLimit || !line(raw) {
			break
		}
	}
	for i := range l.Lines {
		if i == headerLineLimit || !line(headerLineText(&l.Lines[i])) {
			break
		}
	}
	if len(out.Writers) == 0 && len(out.Producers) == 0 {
		return nil
	}
	return &out
}

// headerLineText 取一行逐行歌词的文本；只有逐词时间时按字节上限拼出来。
func headerLineText(line *music.LyricLine) string {
	if strings.TrimSpace(line.Text) != "" {
		return line.Text
	}
	var b strings.Builder
	for _, w := range line.Words {
		if b.Len() >= headerMaxLineBytes {
			break
		}
		b.WriteString(w.Text)
	}
	return b.String()
}

// headerCut 把一行截到字符上限，数够就停，不看整行。
func headerCut(s string) string {
	n := 0
	for i := range s {
		if n == headerMaxLineRunes {
			return s[:i]
		}
		n++
	}
	return s
}

// headerText 去掉一行开头的 LRC 时间标签；整行是 [ti:] 这类元数据时 ok 为 false。
func headerText(line string) (string, bool) {
	text := strings.TrimSpace(headerCut(line))
	for strings.HasPrefix(text, "[") {
		end := strings.IndexByte(text, ']')
		if end < 0 {
			break
		}
		inner := text[1:end]
		at := strings.IndexAny(inner, ":：")
		if at <= 0 {
			break // [副歌] 这类不是标签
		}
		tag := inner[:at]
		if headerAllDigits(tag) {
			text = strings.TrimSpace(text[end+1:])
			continue
		}
		if headerAllLetters(tag) {
			return "", false // [ti:] [ar:] [offset:] 这类元数据行整行不看
		}
		break
	}
	return text, true
}

// headerAllDigits 报告 s 是否全是数字，即 LRC 时间标签的前半。
func headerAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// headerAllLetters 报告 s 是否全是 ASCII 字母，即 LRC 元数据标签的前半。
func headerAllLetters(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}

// headerRoles 认冒号前的完整角色标记：每一项都要在白名单里，否则整行不算词曲或制作署名。
// 单字「词」「曲」和编曲、录音、监制、OP 都不在白名单里。
func headerRoles(head string) (writer, producer, ok bool) {
	if head == "" {
		return false, false, false
	}
	for _, part := range headerSplit(head) {
		switch strings.ToLower(strings.Join(strings.Fields(part), " ")) {
		case "作词", "作詞", "作曲", "词曲", "詞曲", "词曲作者", "作词人", "作曲人", "填词",
			"lyrics", "lyric", "lyricist", "lyricists", "lyrics by", "words", "words by",
			"music", "music by", "composer", "composers", "composed by",
			"songwriter", "songwriters", "written by":
			writer = true
		case "制作", "製作", "制作人", "製作人",
			"producer", "producers", "produced by", "production", "プロデューサー":
			producer = true
		default:
			return false, false, false
		}
	}
	return writer, producer, writer || producer
}

// headerNames 把冒号后的值拆成名字；空值在拆分前就过滤，N/A 这类不会变成 N 和 A。
func headerNames(value string) []string {
	value = strings.TrimSpace(value)
	if value == "" || headerBlanks[strings.ToLower(value)] {
		return nil
	}
	var out []string
	for _, part := range headerSplit(value) {
		if len(out) == headerMaxNames {
			break
		}
		if name := strings.TrimSpace(part); headerName(name) {
			out = append(out, name)
		}
	}
	return out
}

// headerSplit 按常见的并列写法拆开多个名字或角色。
func headerSplit(s string) []string {
	for _, sep := range []string{" and ", " And ", " AND ", " & "} {
		s = strings.ReplaceAll(s, sep, "/")
	}
	return strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case '/', '、', ',', '，', '&', ';', '；':
			return true
		}
		return false
	})
}

// headerName 只留像人名的值：空值、占位词、公司、整句话、纯数字和单个字符都不算，外文人名照留。
func headerName(name string) bool {
	n := utf8.RuneCountInString(name)
	if n < 2 || n > headerNameLimit {
		return false
	}
	if headerBlanks[strings.ToLower(name)] || strings.ContainsAny(name, headerNameMarks) {
		return false
	}
	for _, word := range headerOrgWords {
		if strings.Contains(name, word) {
			return false
		}
	}
	return strings.IndexFunc(name, unicode.IsLetter) >= 0
}
