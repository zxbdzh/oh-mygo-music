package app

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	ds "mygo-music/internal/devicesync"
	"mygo-music/internal/listening"
)

type syncRemote interface {
	Read(context.Context) ([]byte, string, error)
	Write(context.Context, string, []byte) error
}

var connectDevice = func(c listening.Config, pass string) (syncRemote, error) { return ds.Connect(c, pass) }

type deviceBase struct {
	Revision uint64
	Tag      string
	Common   ds.Values
	Last     time.Time
	Groups   syncGroups
}
type syncMode int

const (
	syncJoin syncMode = iota
	syncCreate
	syncReview
	syncAuto
	syncRotate
)

type devicePlan struct {
	mode                    syncMode
	cfg                     listening.Config
	pass, secret, code      string
	savingCode              bool
	key                     []byte
	groups                  syncGroups
	base                    deviceBase
	original, local, remote ds.Values
	vault                   ds.Vault
	cloud                   ds.Snapshot
	tag                     string
	dav                     syncRemote
	diffs                   []ds.Difference
	reviewSteps             [][]deviceReviewStep
}

func (p *devicePlan) read(ctx context.Context) error {
	// 复用听书连接或换密钥时，要等系统取回网盘密码后才能比较，但不必访问网盘。
	if (p.mode == syncCreate || p.mode == syncRotate) && p.secret == p.pass {
		return errors.New(N("Use a different password for sync and your drive."))
	}
	var err error
	p.dav, err = connectDevice(p.cfg, p.pass)
	if err != nil {
		return err
	}
	data, tag, err := p.dav.Read(ctx)
	if p.mode == syncCreate {
		if err == nil {
			return errors.New(N("Settings already exist in this folder. Unlock instead."))
		}
		if !errors.Is(err, ds.ErrMissing) {
			return err
		}
		p.cloud.Items = ds.Values{}
	} else {
		if err != nil {
			return err
		}
		p.vault, p.cloud, err = ds.Open(data, p.key, p.secret, p.base.Revision)
		if err != nil {
			return err
		}
		if p.cloud.Revision == p.base.Revision && tag != p.base.Tag {
			return ds.ErrVersion
		}
		if err := validateSources(p.cloud.Items); err != nil {
			return err
		}
		if _, err := syncBackup(p.cloud.Items, syncGroups{}); err != nil {
			return err
		}
		p.tag = tag
	}
	if p.mode == syncCreate || p.mode == syncRotate {
		p.vault, p.code, err = ds.New(p.secret)
		if err != nil {
			return err
		}
	}
	p.secret = ""
	return nil
}

func (p *devicePlan) compare() {
	p.reviewSteps = nil
	p.local = maps.Clone(p.original)
	p.remote = maps.Clone(p.cloud.Items)
	maps.DeleteFunc(p.remote, func(k, v string) bool { return !p.groups.includes(k) })
	defaults := defaultSettings()
	def := flattenBackup(settingsBackup{Preferences: defaults.preferencesBackup(), Layout: &backupLayout{}})
	first := p.base.Revision == 0
	// 卸载、退出、缺少插件都只改变本机。同步清单的显式移除用 null 保留，避免离线副本重新加入。
	for k, r := range p.remote {
		kind, id, _ := strings.Cut(k, "/")
		l := p.local[k]
		switch kind {
		case "account":
			if l == "" || r == "null" || p.base.Common[k] != l && l != r {
				p.local[k] = r
			}
		case "source":
			if l == "" || l != r {
				p.local[k] = r
				p.local.Set("enabled/"+id, p.remote["enabled/"+id])
			}
		}
	}
	for k := range p.local {
		if strings.HasPrefix(k, "enabled/") && p.local["source/"+strings.TrimPrefix(k, "enabled/")] == "null" {
			p.local.Set(k, p.remote[k])
		}
	}
	p.diffs = ds.Compare(p.base.Common, p.local, p.remote, def, first)
	for i, d := range p.diffs {
		if !first && !p.base.Groups.includes(d.Name) {
			p.diffs[i] = ds.Compare(nil, ds.Values{d.Name: d.Here}, ds.Values{d.Name: d.There}, def, true)[0]
		}
		if d.Name == "sources/order" && first && d.There != "" {
			p.diffs[i].Choice = ds.Remote
			p.diffs[i].Conflict = false
		}
	}
}

// 显式更换或移除只影响网盘记录。准备写入时再检查版本。
func (p *devicePlan) selectRecord(k, value string) {
	if !strings.HasPrefix(k, "account/") && !strings.HasPrefix(k, "source/") {
		return
	}
	p.local[k] = value
	p.diffs = slices.DeleteFunc(p.diffs, func(d ds.Difference) bool { return d.Name == k })
	if value != p.remote[k] {
		p.diffs = append(p.diffs, ds.Difference{Name: k, Here: value, There: p.remote[k], Choice: ds.Local})
	}
}

func (p *devicePlan) resolve() (ds.Values, ds.Values, ds.Values) {
	here, there, common := ds.Resolve(p.base.Common, p.local, p.remote, p.diffs)
	for k, x := range p.cloud.Items {
		if !p.groups.includes(k) {
			there[k] = x
		}
	}
	// 创建时即使此机暂不同步布局，也需有可读取的默认布局结构。
	if p.mode == syncCreate && p.groups.SkipLayout {
		maps.Copy(there, flattenBackup(settingsBackup{Layout: &backupLayout{}}))
	}
	return here, there, common
}

func (p *devicePlan) publish(ctx context.Context, there ds.Values) (deviceBase, error) {
	next := p.cloud
	tag := p.tag
	if !maps.Equal(next.Items, there) || p.mode == syncRotate {
		next.Items = there
		next.Revision++
		if _, err := syncBackup(there, syncGroups{}); err != nil {
			return deviceBase{}, err
		}
		if err := validateSources(there); err != nil {
			return deviceBase{}, err
		}
		data, err := p.vault.Seal(next)
		if err != nil {
			return deviceBase{}, err
		}
		if _, _, err = ds.Open(data, p.vault.Key, "", next.Revision); err != nil {
			return deviceBase{}, err
		}
		if err = p.dav.Write(ctx, tag, data); err != nil {
			return deviceBase{}, err
		}
		data2, newTag, err := p.dav.Read(ctx)
		if err != nil {
			return deviceBase{}, err
		}
		if !slices.Equal(data, data2) {
			return deviceBase{}, ds.ErrChanged
		}
		tag = newTag
	} else {
		_, current, err := p.dav.Read(ctx)
		if err != nil {
			return deviceBase{}, err
		}
		if current != tag {
			return deviceBase{}, ds.ErrChanged
		}
	}
	return deviceBase{Revision: next.Revision, Tag: tag, Groups: p.groups, Last: time.Now()}, nil
}
