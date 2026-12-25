package listening

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// Speed 只在用户主动调速时更新时钟；普通进度采样永远不产生新版本。
type Speed struct {
	Value   float64 `json:"value"`
	Updated int64   `json:"updated"`
	Device  string  `json:"device,omitempty"`
}

func Profile(user string) string { return hash(Source + "\x00" + user) }

func (v Speed) Newer(old Speed) bool {
	return v.Value >= 0.5 && v.Value <= 3 && v.Updated > 0 && v.Updated <= 253402300799999 &&
		(v.Updated > old.Updated || v.Updated == old.Updated && v.Device > old.Device)
}

// 每台设备只写自己的文件。读取失败不回写旧值，下一次同步再补，章节仍然可用。
func (f *Folder) exchangeSpeed(ctx context.Context, id string, local Speed) Speed {
	ctx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	if local.Device == "" {
		local.Device = id
	}
	best := local
	var own Speed
	for _, key := range f.speedIDs {
		data, _, err := f.request(ctx, http.MethodGet, f.relative+key+".speed.json", nil)
		var remote Speed
		if err != nil || len(data) > 1024 || json.Unmarshal(data, &remote) != nil || remote.Device != key || !remote.Newer(Speed{}) {
			if key == id {
				return best
			}
			continue
		}
		if key == id {
			own = remote
		}
		if remote.Newer(best) {
			best = remote
		}
	}
	if best.Device == id && best.Newer(own) {
		data, _ := json.Marshal(best)
		_, _, _ = f.request(ctx, http.MethodPut, f.relative+id+".speed.json", data)
	}
	return best
}
