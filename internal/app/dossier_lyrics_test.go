package app

import (
	"strings"
	"testing"

	"mygo-music/internal/music"
)

// dossierLyricNames 把署名按顺序列成 "W:名字/P:名字"，方便比较。
func dossierLyricNames(c *music.WorkCredits) string {
	if c == nil {
		return "<nil>"
	}
	var out []string
	for _, ar := range c.Writers {
		out = append(out, "W:"+ar.Name)
	}
	for _, ar := range c.Producers {
		out = append(out, "P:"+ar.Name)
	}
	return strings.Join(out, "|")
}

// 头部带时间标签的明确署名被取出，正文里的冒号句子和别的角色都不进署名，也不留歌词正文。
func TestDossierLyricCreditsHead(t *testing.T) {
	l := &music.Lyrics{LRC: "[ti:自造曲]\n[ar:自造歌手]\n" +
		"[00:00.00]作词：甲乙\n[00:01.00]作曲：丙丁\n[00:02.00]编曲：戊己\n[00:03.00]OP：某公司\n" +
		"[00:10.00]纸飞机掠过屋顶\n[00:14.00]他说：早上好\n[00:18.00]作曲：庚辛\n"}
	if got := dossierLyricNames(dossierLyricCredits(l)); got != "W:甲乙|W:丙丁" {
		t.Fatalf("credits = %s", got)
	}
}

// 没有歌词、没有署名或只有别的角色时返回 nil，不猜任何名字。
func TestDossierLyricCreditsNone(t *testing.T) {
	for name, l := range map[string]*music.Lyrics{
		"nil":       nil,
		"empty":     {},
		"body only": {LRC: "[00:01.00]只有正文一行\n[00:05.00]没有署名\n"},
		"other roles": {LRC: "[00:00.00]编曲：戊己\n[00:01.00]录音：庚辛\n[00:02.00]混音：壬癸\n" +
			"[00:03.00]吉他：子丑\n[00:04.00]OP：寅卯\n[00:05.00]发行：某公司\n"},
		// 单字「词」「曲」太短，不当完整角色。
		"short marks": {LRC: "[00:00.00]词：甲乙\n[00:01.00]曲：丙丁\n"},
		// 空值在按 / 拆分前就过滤，N/A 不会变成 N 和 A。
		"blank": {LRC: "[00:00.00]作词：N/A\n[00:01.00]作曲：未知\n[00:02.00]作词：\n"},
	} {
		if got := dossierLyricCredits(l); got != nil {
			t.Errorf("%s: credits = %s, want nil", name, dossierLyricNames(got))
		}
	}
}

// 同一名字重复只留一次；一个人同时写词曲和制作时两边各占一次，且都不带 ID。
func TestDossierLyricCreditsDedupe(t *testing.T) {
	l := &music.Lyrics{LRC: "[00:00.00]作词：甲乙\n[00:01.00]作曲：甲乙\n[00:02.00]作词：甲乙 / 丙丁\n" +
		"[00:03.00]作词、作曲：戊己\n[00:04.00]制作人：甲乙\n"}
	got := dossierLyricCredits(l)
	if s := dossierLyricNames(got); s != "W:甲乙|W:丙丁|W:戊己|P:甲乙" {
		t.Fatalf("credits = %s", s)
	}
	for _, ar := range append(append([]music.Artist{}, got.Writers...), got.Producers...) {
		if ar.ID != "" || ar.ImageURL != "" {
			t.Fatalf("credit carries an ID or image: %+v", ar)
		}
	}
}

// 繁体与日文角色标记同样认；制作公司被过滤，外文人名照留。
func TestDossierLyricCreditsRoles(t *testing.T) {
	l := &music.Lyrics{LRC: "[00:00.00]作詞：甲乙\n[00:01.00]製作人：某某音乐有限公司\n" +
		"[00:02.00]Producer: O'Brien\n[00:03.00]プロデューサー：丙丁\n[00:04.00]Composed by: 戊己\n"}
	if s := dossierLyricNames(dossierLyricCredits(l)); s != "W:甲乙|W:戊己|P:O'Brien|P:丙丁" {
		t.Fatalf("credits = %s", s)
	}
}

// 音源自己的逐行歌词同样只认头部明确署名；署名行之后才出现的角色不看。
func TestDossierLyricCreditsTimedLines(t *testing.T) {
	l := &music.Lyrics{Lines: []music.LyricLine{
		{Start: 0, Text: "作词 : 甲乙"},
		{Start: 1000, Words: []music.LyricWord{{Start: 1000, Text: "作曲 : "}, {Start: 1500, Text: "丙丁"}}},
		{Start: 2000, Text: "自造的第一句"},
		{Start: 6000, Text: "制作人：戊己"},
		{Start: 9000, Text: ""},
	}}
	if s := dossierLyricNames(dossierLyricCredits(l)); s != "W:甲乙|W:丙丁" {
		t.Fatalf("credits = %s", s)
	}
}

// 署名只出现在头部 20 行内才取，超出头部范围的行不看。
func TestDossierLyricCreditsBounded(t *testing.T) {
	var b strings.Builder
	for i := range 20 {
		// 别的角色行不终止扫描，只有头部行数用完才停。
		b.WriteString("[00:0" + string(rune('0'+i%10)) + ".00]编曲：戊己\n")
	}
	b.WriteString("[00:30.00]作词：甲乙\n")
	if got := dossierLyricCredits(&music.Lyrics{LRC: b.String()}); got != nil {
		t.Fatalf("credits beyond the head = %s", dossierLyricNames(got))
	}
}
