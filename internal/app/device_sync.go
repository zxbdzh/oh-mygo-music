package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mygo-music/internal/credential"
	ds "mygo-music/internal/devicesync"
	"mygo-music/internal/listening"
)

type deviceRecord struct {
	Config listening.Config
	Slot   string
	Data   []byte
}

type deviceKeys struct {
	Pass string
	Key  []byte
}

type deviceSync struct {
	record                         deviceRecord
	base                           deviceBase
	cfg                            listening.Config
	groups                         syncGroups
	pass, secret, message, confirm string
	busy, rotate, reuse, dirty     bool
	plan                           *devicePlan
	editKey, editValue             string
	conflicts                      int
	review                         deviceReviewUI
	result                         []deviceResultRow
	cancel                         context.CancelFunc
	timer, poll                    *time.Timer
}

func (d *deviceSync) enabled() bool   { return d.record.Slot != "" }
func (r deviceRecord) target() string { return "OhMyGoMusic/sync/" + r.Config.Binding() + "/" + r.Slot }

var errDeviceStore = errors.New(N("System keychain unavailable. Check your credential manager and try again."))
var errDeviceLocal = errors.New(N("Local sync record unavailable. Turn off sync and unlock again."))

func (a *app) devicePath() string {
	if a.settings.path == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(a.settings.path), "device-sync.json")
}

func (a *app) startDeviceSync() {
	path := a.devicePath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	d := &a.device
	var r deviceRecord
	if err != nil || json.Unmarshal(data, &r) != nil {
		d.message = T(errDeviceLocal.Error())
		return
	}
	if r.Slot == "" {
		return
	}
	c, err := r.Config.Normalize()
	if err != nil || c != r.Config {
		d.message = T(errDeviceLocal.Error())
		return
	}
	d.record, d.cfg = r, c
	d.schedule(a)
	a.beginDevice(syncAuto)
}

func (d *deviceSync) stop() {
	if d.cancel != nil {
		d.cancel()
	}
	if d.timer != nil {
		d.timer.Stop()
	}
	if d.poll != nil {
		d.poll.Stop()
	}
}

func (d *deviceSync) schedule(a *app) {
	if d.poll != nil {
		d.poll.Stop()
	}
	d.poll = time.AfterFunc(5*time.Minute, func() {
		a.post(func() {
			if !d.enabled() || a.quitting {
				return
			}
			d.schedule(a)
			if !d.busy && d.plan == nil && !d.rotate && d.confirm == "" {
				a.beginDevice(syncAuto)
			}
		})
	})
}

func (a *app) deviceChanged() {
	d := &a.device
	if !d.enabled() || a.quitting {
		return
	}
	d.dirty = true
	if d.timer != nil {
		d.timer.Stop()
	}
	d.timer = time.AfterFunc(10*time.Second, func() {
		a.post(func() {
			if d.enabled() && d.dirty && !d.busy && d.plan == nil && !d.rotate && d.confirm == "" && !a.quitting {
				a.beginDevice(syncAuto)
			}
		})
	})
}

func (r deviceRecord) unlock() (deviceKeys, deviceBase, error) {
	var keys deviceKeys
	var base deviceBase
	raw, ok, err := credential.Get(r.target())
	if err != nil || !ok || json.Unmarshal([]byte(raw), &keys) != nil || len(keys.Key) != 32 {
		return keys, base, errDeviceStore
	}
	plain, err := ds.Unprotect(keys.Key, r.Data, r.target())
	if err != nil || json.Unmarshal(plain, &base) != nil || base.Revision == 0 || base.Common == nil {
		return keys, base, errDeviceLocal
	}
	return keys, base, nil
}

func (a *app) deviceDone(err error) {
	d := &a.device
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
	d.busy = false
	if err != nil {
		d.message = T(err.Error())
		// 失败后不能让下一次自动同步代替用户提交上一次待确认的移除操作。
		d.editKey, d.editValue = "", ""
		if d.plan != nil && d.plan.mode == syncAuto {
			d.plan = nil
		}
		if d.plan == nil && d.enabled() {
			d.groups = d.base.Groups
		}
	}
	bump(a.settingsRev)
}

func (a *app) beginDevice(mode syncMode) {
	d := &a.device
	if d.busy || d.plan != nil || a.quitting {
		return
	}
	if a.devicePath() == "" {
		d.message = T(errDeviceLocal.Error())
		bump(a.settingsRev)
		return
	}
	cfg, err := d.cfg.Normalize()
	if err != nil {
		a.deviceDone(err)
		return
	}
	r := d.record
	if d.enabled() {
		cfg = r.Config
	}
	// 从设置搜索发起时切到独立预览，避免按搜索词过滤掉确认操作。
	if mode != syncAuto && a.settingsQuery != "" && a.route.page == pageSettings {
		a.open(route{page: pageSettings, id: "device-sync"})
	}
	reuse := d.reuse && a.settings.Listening != nil && cfg == *a.settings.Listening
	if !d.enabled() && !reuse && d.pass == "" {
		a.deviceDone(errors.New(N("Enter the WebDAV password")))
		return
	}
	switch mode {
	case syncCreate, syncRotate:
		if err := ds.CheckNewPassword(d.secret); err != nil {
			a.deviceDone(err)
			return
		}
	case syncJoin:
		if strings.TrimSpace(d.secret) == "" {
			a.deviceDone(errors.New(N("Enter the existing sync password or recovery code.")))
			return
		}
	}
	p := &devicePlan{mode: mode, cfg: cfg, groups: d.groups, pass: d.pass, secret: d.secret}
	// 失败时仍可在当前表单修正，不把系统取出的网盘密码反填进输入框。
	d.message, d.busy = "", true
	if d.confirm != "unlock" {
		d.confirm = ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	d.cancel = cancel
	bump(a.settingsRev)
	go func() {
		var err error
		if r.Slot != "" {
			keys, base, e := r.unlock()
			p.key, p.pass, p.base, err = keys.Key, keys.Pass, base, e
			if mode == syncJoin {
				// 保留版本下限，重新解锁必须使用用户本次提供的密码或恢复码。
				p.key = nil
			}
			if mode == syncAuto || mode == syncJoin {
				p.groups = base.Groups
			}
		} else if reuse && p.pass == "" {
			p.pass, err = cfg.SavedPassword()
		}
		if err == nil {
			err = p.read(ctx)
		}
		a.post(func() {
			if a.quitting {
				return
			}
			if err != nil {
				a.deviceDone(err)
				return
			}
			d.cfg, d.groups, d.base = cfg, p.groups, p.base
			p.original = a.deviceValues(p.groups)
			p.compare()
			if d.editKey != "" {
				if p.remote[d.editKey] != p.base.Common[d.editKey] || d.editValue != "null" && d.editValue != p.original[d.editKey] {
					d.editKey, d.editValue = "", ""
					a.deviceDone(ds.ErrChanged)
					return
				}
				p.selectRecord(d.editKey, d.editValue)
				d.editKey, d.editValue = "", ""
			}
			d.pass, d.secret, d.confirm = "", "", ""
			d.plan, d.review, d.rotate = p, deviceReviewUI{}, false
			if mode != syncAuto {
				d.result = nil
			}
			// 设置页会在信号发出时重建，先发布完整预览，避免仍显示连接表单。
			a.deviceDone(nil)
			if mode == syncAuto {
				a.confirmDevice()
			}
		})
	}()
}

func (a *app) cancelDevice() {
	d := &a.device
	d.plan, d.confirm, d.rotate, d.message, d.pass, d.secret = nil, "", false, "", "", ""
	d.review = deviceReviewUI{}
	d.groups = d.base.Groups
	d.editKey, d.editValue = "", ""
	if d.dirty {
		a.deviceChanged()
	}
	bump(a.settingsRev)
}

func (a *app) confirmDevice() {
	d := &a.device
	p := d.plan
	if d.busy || p == nil {
		return
	}
	if !maps.Equal(a.deviceValues(p.groups), p.original) {
		a.cancelDevice()
		a.deviceDone(errors.New(N("Settings changed locally. Preview again.")))
		return
	}
	_, _, conflicts := p.reviewCounts()
	if conflicts > 0 && p.mode != syncAuto {
		a.deviceDone(errors.New(N("Choose a side for every conflict first.")))
		return
	}
	here, there, common := p.resolve()
	if _, err := syncBackup(here, p.groups); err != nil {
		a.deviceDone(err)
		return
	}
	if err := validateSources(here); err != nil {
		a.deviceDone(err)
		return
	}
	old := d.record
	d.busy, d.message, d.confirm = true, "", ""
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	d.cancel = cancel
	bump(a.settingsRev)
	go func() {
		// 先在独立槽位验证新密钥可安全保存，发布失败仍能使用原来的同步记录。
		r := old
		fresh := p.mode == syncJoin || p.mode == syncCreate || p.mode == syncRotate
		var err error
		if fresh {
			r = deviceRecord{Config: p.cfg, Slot: rand.Text()}
			raw := syncJSON(deviceKeys{p.pass, p.vault.Key})
			if credential.Set(r.target(), raw) != nil {
				err = errDeviceStore
			} else if saved, ok, e := credential.Get(r.target()); e != nil || !ok || saved != raw {
				err = errDeviceStore
			}
		}
		var base deviceBase
		if err == nil {
			base, err = p.publish(ctx, there)
			if err == nil {
				base.Common = common
				r.Data, err = ds.Protect(p.vault.Key, []byte(syncJSON(base)), r.target())
			}
		}
		if err != nil && fresh {
			credential.Remove(r.target())
		}
		a.post(func() {
			if a.quitting {
				return
			}
			// 安全检查未通过时还没写配置。保留已确认的选项与恢复码，避免重试时换成另一套密钥。
			if errors.Is(err, ds.ErrUnsafe) && p.mode != syncAuto {
				a.deviceDone(err)
				return
			}
			d.plan, d.review = nil, deviceReviewUI{}
			defer func() { a.deviceDone(err) }()
			if err != nil {
				if errors.Is(err, ds.ErrChanged) && p.mode == syncAuto {
					a.deviceChanged()
				}
				return
			}
			// 上传期间的新编辑必须保留，下一次重新比较，不把旧快照套回界面。
			if !maps.Equal(a.deviceValues(p.groups), p.original) {
				err = errors.New(N("Local changes were kept. Sync again."))
			} else if needsDeviceApply(here, p.original) {
				err = a.applyDeviceValues(here, p.groups)
			}
			if err == nil && atomicWrite(a.devicePath(), []byte(syncJSON(r))) != nil {
				err = errDeviceLocal
			}
			if err != nil {
				if fresh {
					credential.Remove(r.target())
				}
				return
			}
			d.record, d.base, d.conflicts, d.dirty = r, base, conflicts, false
			d.reuse = false
			// 只在主动确认的页面展示结果，不延长密钥、恢复码和网盘连接的生命周期。
			if p.mode != syncAuto && a.route.page == pageSettings && a.settingsPage == "device-sync" && a.settingsQuery == "" {
				d.result = deviceResults(p)
			}
			d.schedule(a)
			if fresh && old.Slot != "" && credential.Remove(old.target()) != nil {
				err = errors.New(N("Key changed. Remove the old key in your credential manager."))
			}
		})
	}()
}

func needsDeviceApply(here, original ds.Values) bool {
	for _, m := range []ds.Values{here, original} {
		for k := range m {
			if strings.HasPrefix(k, "account/") || strings.HasPrefix(k, "source/") {
				continue
			}
			if strings.HasPrefix(k, "enabled/") && original[k] == "" {
				continue
			}
			if here[k] != original[k] {
				return true
			}
		}
	}
	return false
}

func (a *app) disableDevice() {
	d := &a.device
	if d.busy || !d.enabled() {
		return
	}
	d.stop()
	if credential.Remove(d.record.target()) != nil {
		a.deviceDone(errDeviceStore)
		return
	}
	cfg := d.record.Config
	*d = deviceSync{cfg: cfg}
	if atomicWrite(a.devicePath(), []byte("{}")) != nil {
		d.message = T(errDeviceLocal.Error())
	}
	bump(a.settingsRev)
}
