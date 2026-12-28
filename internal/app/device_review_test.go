package app

import (
	"testing"

	ds "mygo-music/internal/devicesync"
)

// 预览里的选边只改选择，不碰本机或网盘；空值和受保护的记录不能靠选边绕过。
func TestDeviceReviewPicks(t *testing.T) {
	p := &devicePlan{diffs: []ds.Difference{
		{Name: "pref/appearance", Here: `"light"`, There: `"dark"`, Conflict: true},
		{Name: "pref/lyricsOffsetMs", Here: "100", There: "", Choice: ds.Local},
		{Name: "pref/deleted", Here: "", There: "200", Conflict: true},
		{Name: "account/music/fake", Here: `{"ID":"A","Name":"A"}`, There: `{"ID":"B","Name":"B"}`, Choice: ds.Local},
		{Name: "source/fake", Here: `{"Repo":"owner/repo"}`, There: `{"Repo":"owner/other"}`},
		{Name: "layout/sidebarWidth", Here: "260", There: "230", Choice: ds.Remote},
	}}
	if up, down, pending := p.reviewCounts(); up != 2 || down != 1 || pending != 3 {
		t.Fatalf("counts %d %d %d", up, down, pending)
	}
	if !p.reviewCanPick(0, ds.Local) || !p.reviewCanPick(0, ds.Remote) {
		t.Fatal("two-sided conflict should take either side")
	}
	if p.reviewCanPick(1, ds.Remote) {
		t.Fatal("one-sided value offered the empty side")
	}
	if !p.reviewCanPick(2, ds.Local) || !p.reviewCanPick(2, ds.Remote) {
		t.Fatal("delete against edit should take either side")
	}
	if p.reviewCanPick(3, ds.Local) || p.reviewCanPick(3, ds.Remote) || p.reviewCanPick(4, ds.Local) || p.reviewCanPick(4, ds.Remote) {
		t.Fatal("account or source record was editable")
	}
	if p.reviewCanPick(-1, ds.Local) || p.reviewCanPick(len(p.diffs), ds.Local) || p.reviewCanPick(0, ds.Pending) {
		t.Fatal("invalid pick accepted")
	}
	p.reviewPick(0, ds.Local)
	if up, down, pending := p.reviewCounts(); up != 3 || down != 1 || pending != 2 {
		t.Fatalf("counts after pick %d %d %d", up, down, pending)
	}
	p.reviewPick(0, ds.Local)
	p.reviewPick(0, ds.Remote)
	p.reviewPick(3, ds.Remote)
	if p.diffs[3].Choice != ds.Local {
		t.Fatal("protected record changed")
	}
	p.reviewUndo()
	if p.diffs[0].Choice != ds.Local {
		t.Fatal("undo did not restore the previous choice")
	}
	p.reviewUndo()
	if p.diffs[0].Choice != ds.Pending || p.reviewCanUndo() {
		t.Fatal("undo did not restore the original pending choice")
	}
}

// 批量选边只动两端都有值的普通项，未选中的待决项和受保护记录保持原样。
func TestDeviceReviewPrefer(t *testing.T) {
	p := &devicePlan{diffs: []ds.Difference{
		{Name: "pref/a", Here: "1", There: "2", Conflict: true},
		{Name: "pref/b", Here: "1", There: "2", Choice: ds.Local},
		{Name: "pref/c", Here: "1", There: "2", Choice: ds.Remote},
		{Name: "pref/one", Here: "1", There: "", Choice: ds.Local},
		{Name: "account/music/fake", Here: `{"ID":"A"}`, There: `{"ID":"B"}`},
		{Name: "source/fake", Here: `{"Repo":"a/b"}`, There: `{"Repo":"a/c"}`},
	}}
	p.reviewPrefer(ds.Local, true)
	if p.diffs[0].Choice != ds.Local || p.diffs[1].Choice != ds.Local || p.diffs[2].Choice != ds.Remote {
		t.Fatal("pending-only batch touched resolved or ineligible rows")
	}
	p.reviewUndo()
	if p.diffs[0].Choice != ds.Pending {
		t.Fatal("batch was not undone as one step")
	}
	p.reviewPrefer(ds.Remote, false)
	if p.diffs[0].Choice != ds.Remote || p.diffs[1].Choice != ds.Remote || p.diffs[2].Choice != ds.Remote {
		t.Fatal("batch did not take the chosen side")
	}
	if p.diffs[3].Choice != ds.Local || p.diffs[4].Choice != ds.Pending || p.diffs[5].Choice != ds.Pending {
		t.Fatal("batch changed a one-sided value or a protected record")
	}
	if !p.reviewCanUndo() {
		t.Fatal("batch was not undoable")
	}
	empty := &devicePlan{diffs: []ds.Difference{{Name: "pref/one", Here: "1", Choice: ds.Local}, {Name: "account/music/fake", Here: `{"ID":"A"}`, There: `{"ID":"B"}`}}}
	empty.reviewPrefer(ds.Local, false)
	if empty.reviewCanUndo() {
		t.Fatal("empty batch created an undo step")
	}
}

// 上次同步值只在确有共同基准时返回，首次接入和重新开启的暂停分组不拿空值冒充。
func TestDeviceReviewPrevious(t *testing.T) {
	p := &devicePlan{
		base: deviceBase{Revision: 3, Common: ds.Values{"pref/appearance": `"dark"`}, Groups: syncGroups{SkipSongs: true}},
		diffs: []ds.Difference{
			{Name: "pref/appearance"},
			{Name: "pref/new"},
			{Name: "song/layers/fake"},
		},
	}
	if v, ok := p.reviewPrevious(0); v != `"dark"` || !ok {
		t.Fatal("missing baseline", v, ok)
	}
	if v, ok := p.reviewPrevious(1); v != "" || !ok {
		t.Fatal("baseline exists even when the value was unset", v, ok)
	}
	if _, ok := p.reviewPrevious(2); ok {
		t.Fatal("paused group invented a baseline")
	}
	if _, ok := p.reviewPrevious(3); ok {
		t.Fatal("invalid index invented a baseline")
	}
	p.base.Revision = 0
	if _, ok := p.reviewPrevious(0); ok {
		t.Fatal("first sync invented a baseline")
	}
	p.base.Revision, p.base.Common = 3, nil
	if _, ok := p.reviewPrevious(0); ok {
		t.Fatal("missing common state invented a baseline")
	}
}

// 真实合并产生的待决项至少有一边可选，账号和音源记录不会停在无法解决的冲突上。
func TestDeviceReviewPendingResolvable(t *testing.T) {
	check := func(p *devicePlan) {
		for i, d := range p.diffs {
			if d.Choice == ds.Pending && !p.reviewCanPick(i, ds.Local) && !p.reviewCanPick(i, ds.Remote) {
				t.Fatalf("%s stayed pending without a pickable side", d.Name)
			}
		}
	}
	base := ds.Values{"pref/a": "1", "pref/b": "2", "pref/c": "3", "account/music/fake": `{"ID":"A","Name":"A"}`, "source/fake": `{"Repo":"owner/repo"}`}
	local := ds.Values{"pref/a": "10", "pref/c": "3", "account/music/fake": `{"ID":"A","Name":"A"}`, "source/fake": `{"Repo":"owner/repo"}`}
	remote := ds.Values{"pref/a": "20", "pref/b": "22", "pref/c": "3", "account/music/fake": `{"ID":"B","Name":"B"}`, "source/fake": `{"Repo":"owner/other"}`}
	p := &devicePlan{base: deviceBase{Revision: 2, Common: base, Groups: syncGroups{}}, original: local}
	p.cloud.Items = remote
	p.compare()
	check(p)
	index := map[string]int{}
	for i, d := range p.diffs {
		index[d.Name] = i
	}
	a := index["pref/a"]
	if p.diffs[a].Choice != ds.Pending || !p.reviewCanPick(a, ds.Local) || !p.reviewCanPick(a, ds.Remote) {
		t.Fatal("two-sided conflict is not resolvable", p.diffs[a])
	}
	b := index["pref/b"]
	if p.diffs[b].Here != "" || p.diffs[b].Choice != ds.Pending || !p.reviewCanPick(b, ds.Local) {
		t.Fatal("delete against edit cannot keep the local deletion", p.diffs[b])
	}
	i, ok := index["account/music/fake"]
	if !ok || p.diffs[i].Choice == ds.Pending || p.reviewCanPick(i, ds.Local) || p.reviewCanPick(i, ds.Remote) {
		t.Fatal("account record became selectable")
	}
	if i, ok := index["source/fake"]; ok && (p.diffs[i].Choice == ds.Pending || p.reviewCanPick(i, ds.Local) || p.reviewCanPick(i, ds.Remote)) {
		t.Fatal("source record became selectable")
	}
	first := &devicePlan{original: ds.Values{"pref/a": "10"}}
	first.cloud.Items = ds.Values{"pref/a": "20"}
	first.compare()
	check(first)
	if _, ok := first.reviewPrevious(0); ok {
		t.Fatal("first comparison invented a baseline")
	}
}
