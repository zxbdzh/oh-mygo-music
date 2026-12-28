package app

import ds "mygo-music/internal/devicesync"

// deviceReviewStep 记录一次选择前的旧选择；撤销按步回放差量，不重新比较，索引保持预览时的顺序。
type deviceReviewStep struct {
	index  int
	choice ds.Choice
}

func (p *devicePlan) reviewCounts() (up, down, pending int) {
	for _, d := range p.diffs {
		switch d.Choice {
		case ds.Local:
			up++
		case ds.Remote:
			down++
		default:
			pending++
		}
	}
	return
}

// reviewCanPick 只允许选实际存在的值。删除对修改的冲突里，空值代表这一端删除了该项，可以单独选。
func (p *devicePlan) reviewCanPick(i int, c ds.Choice) bool {
	if i < 0 || i >= len(p.diffs) || c != ds.Local && c != ds.Remote {
		return false
	}
	d := p.diffs[i]
	// 账号身份和音源安装来源只能走明确的替换或移除，选边不能绕开权限保护。
	if recordKey(d.Name) {
		return false
	}
	if c == ds.Local {
		return d.Here != "" || d.Conflict
	}
	return d.There != "" || d.Conflict
}

func (p *devicePlan) reviewPick(i int, c ds.Choice) {
	if !p.reviewCanPick(i, c) || p.diffs[i].Choice == c {
		return
	}
	was := p.diffs[i].Choice
	p.diffs[i].Choice = c
	p.reviewSteps = append(p.reviewSteps, []deviceReviewStep{{i, was}})
}

// reviewPrefer 批量选边只处理两端都有值的普通项；账号、音源记录和单边值留给逐项选择。
func (p *devicePlan) reviewPrefer(c ds.Choice, pendingOnly bool) {
	if c != ds.Local && c != ds.Remote {
		return
	}
	var step []deviceReviewStep
	for i := range p.diffs {
		d := &p.diffs[i]
		if d.Here == "" || d.There == "" || recordKey(d.Name) || pendingOnly && d.Choice != ds.Pending {
			continue
		}
		if d.Choice != c {
			step = append(step, deviceReviewStep{i, d.Choice})
			d.Choice = c
		}
	}
	if len(step) > 0 {
		p.reviewSteps = append(p.reviewSteps, step)
	}
}

func (p *devicePlan) reviewUndo() {
	n := len(p.reviewSteps)
	if n == 0 {
		return
	}
	for _, e := range p.reviewSteps[n-1] {
		p.diffs[e.index].Choice = e.choice
	}
	p.reviewSteps[n-1] = nil
	p.reviewSteps = p.reviewSteps[:n-1]
}

func (p *devicePlan) reviewCanUndo() bool {
	return len(p.reviewSteps) > 0
}

// reviewPrevious 返回上次共同状态里的原始 JSON。首次接入和重新开启的暂停分组没有可用的基准，不能拿空值冒充。
func (p *devicePlan) reviewPrevious(i int) (string, bool) {
	if i < 0 || i >= len(p.diffs) {
		return "", false
	}
	name := p.diffs[i].Name
	if p.base.Revision == 0 || p.base.Common == nil || !p.base.Groups.includes(name) {
		return "", false
	}
	return p.base.Common[name], true
}
