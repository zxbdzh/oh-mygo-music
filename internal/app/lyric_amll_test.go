package app

import (
	"testing"
	"time"

	"mygo-music/internal/lyrics"
)

// 长音才强调，句尾的词更重；辉光档位先升后落，唱完停在 0.05em。
func TestAmllEmphasis(t *testing.T) {
	short := amllLineEmphasis([]lyrics.Word{{Text: "长", Start: 0, End: 900 * time.Millisecond}})[0]
	if short.glow != 0 || short.scale != 0 {
		t.Fatal("a word under a second is emphasised")
	}
	latin := amllLineEmphasis([]lyrics.Word{{Text: "elongated", Start: 0, End: 3 * time.Second}})[0]
	if latin.glow != 0 || latin.scale != 0 {
		t.Fatal("a long Latin word is emphasised")
	}
	words := []lyrics.Word{
		{Text: "唱", Start: 0, End: 300 * time.Millisecond},
		{Text: "到", Start: 300 * time.Millisecond, End: 600 * time.Millisecond},
		{Text: "长", Start: 600 * time.Millisecond, End: 900 * time.Millisecond},
		{Text: "音", Start: 900 * time.Millisecond, End: 3900 * time.Millisecond},
	}
	emphas := amllLineEmphasis(words)
	for _, e := range emphas[:3] {
		if e.glow != 0 || e.scale != 0 {
			t.Fatal("a short word is emphasised")
		}
	}
	e := emphas[3]
	if e.glow <= 0 || e.scale <= 0 || e.du != 3600*time.Millisecond {
		t.Fatalf("the last long word is not emphasised: %+v", e)
	}
	mid := amllLineEmphasis([]lyrics.Word{words[3], {Text: "啊", Start: 4 * time.Second, End: 7 * time.Second}})[0]
	if mid.scale >= e.scale || mid.glow >= e.glow {
		t.Fatalf("the last word is not stronger than one in the middle: %+v vs %+v", mid, e)
	}
	peak := int(e.glow*amllGlowSteps + 0.5)
	if e.step(e.start) != 0 || e.step(e.start+e.du/2) != peak || e.step(e.start+e.du) != 0 {
		t.Fatalf("glow does not rise and fall: %d %d %d", e.step(e.start), e.step(e.start+e.du/2), e.step(e.start+e.du))
	}
	if amllGlowKey(emphas, e.start+e.du/2) != peak || amllGlowKey(emphas, e.start) != 0 {
		t.Fatal("the line's glow key does not follow its words")
	}
	// 一行里两个长音各有各的辉光：键要跟着当前在唱的那个词变。
	two := amllLineEmphasis([]lyrics.Word{{Text: "啊", Start: 0, End: 3 * time.Second}, {Text: "哦", Start: 3 * time.Second, End: 6 * time.Second}})
	first, second := amllGlowKey(two, 1500*time.Millisecond), amllGlowKey(two, 4500*time.Millisecond)
	if first == 0 || second == 0 || first == second {
		t.Fatalf("two long notes share a glow key: %d %d", first, second)
	}
	if p := e.pose(words[3], e.start+e.du, 36); p.Y > -1.79 || p.Y < -1.81 || p.Scale != 1 {
		t.Fatalf("pose after the word: %+v", p)
	}
}

// 间奏三个点：太短不显示；入场错峰淡入；够长才呼吸；退场先放大再缩小并渐隐，到下一句开始时正好收完。
func TestAmllInterludeDots(t *testing.T) {
	if _, _, o := amllInterludeDots(time.Second, 0, 1500*time.Millisecond); o != 0 {
		t.Fatal("dots show in an interlude too short to enter and leave")
	}
	if _, _, o := amllInterludeDots(-time.Second, 0, 10*time.Second); o != 0 {
		t.Fatal("dots show before the interlude starts")
	}
	if _, _, o := amllInterludeDots(10*time.Second, 0, 10*time.Second); o != 0 {
		t.Fatal("dots outlive the interlude")
	}
	dots, scale, o := amllInterludeDots(100*time.Millisecond, 0, 10*time.Second)
	if o <= 0 || o >= 1 || dots[0] <= 0 || dots[2] != 0 || scale < 1 || scale > 1.01 {
		t.Fatalf("entering: %v %v %v", dots, scale, o)
	}
	// 主体 9 秒呼吸两次，一次 4.5 秒；半个周期时放大到最大。
	if _, scale, _ = amllInterludeDots(2250*time.Millisecond, 0, 10*time.Second); scale < 1.24 || scale > 1.25 {
		t.Fatalf("the breath does not swell: %v", scale)
	}
	// 退场：先放大蓄力，最后 250 毫秒缩小并渐隐，三颗点补齐到一样亮。
	if _, scale, o = amllInterludeDots(9375*time.Millisecond, 0, 10*time.Second); scale <= 1 || scale > 1.25 || o != 1 {
		t.Fatalf("charging up to leave: %v %v", scale, o)
	}
	if dots, scale, o = amllInterludeDots(9950*time.Millisecond, 0, 10*time.Second); o <= 0 || o >= 0.6 || scale >= 1 || dots[0] < 0.85 || dots[2] < 0.85 {
		t.Fatalf("leaving: %v %v %v", dots, scale, o)
	}
	// 主体不足 3 秒：三颗点常亮，不呼吸。
	if dots, scale, o = amllInterludeDots(time.Second, 0, 3*time.Second); scale != 1 || dots[0] != 0.9 || dots[1] != 0.9 || dots[2] != 0.9 {
		t.Fatalf("holding: %v %v %v", dots, scale, o)
	}
}
