package devicesync

import (
	"maps"
	"slices"
)

type Choice int

const (
	Pending Choice = iota
	Local
	Remote
)

type Difference struct {
	Name, Here, There string
	Choice            Choice
	Conflict          bool
}

// 空字符串表示不存在，真实值均为非空 JSON。暂停的分组由调用端排除。
func Compare(base, local, remote, defaults Values, first bool) []Difference {
	keys := maps.Clone(local)
	if keys == nil {
		keys = Values{}
	}
	maps.Copy(keys, remote)
	var out []Difference
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		l, r := local[k], remote[k]
		if l == r {
			continue
		}
		d := Difference{Name: k, Here: l, There: r}
		switch {
		case first:
			if r == "" {
				d.Choice = Local
			} else if l == "" || l == defaults[k] {
				d.Choice = Remote
			} else {
				d.Conflict = true
			}
		case l == base[k]:
			d.Choice = Remote
		case r == base[k]:
			d.Choice = Local
		default:
			d.Conflict = true
		}
		out = append(out, d)
	}
	return out
}

func (v Values) Set(k, x string) {
	if x == "" {
		delete(v, k)
	} else {
		v[k] = x
	}
}

// 冲突项保留旧基准和两端各自的值，避免下一轮把未决冲突当作单边修改。
func Resolve(base, local, remote Values, diffs []Difference) (here, there, common Values) {
	here, there, common = maps.Clone(local), maps.Clone(remote), maps.Clone(local)
	for _, d := range diffs {
		switch d.Choice {
		case Local:
			there.Set(d.Name, d.Here)
		case Remote:
			here.Set(d.Name, d.There)
			common.Set(d.Name, d.There)
		default:
			common.Set(d.Name, base[d.Name])
		}
	}
	return
}
