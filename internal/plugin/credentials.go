package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/MoeForge/moejs"

	"mygo-music/internal/credential"
	"mygo-music/internal/music"
)

// Windows GENERIC 凭据 blob 最多 5*512 字节，在公共边界检查以保持测试与系统一致。
const credentialBlobLimit = credential.BlobLimit

// 只允许操作系统保护的存储；测试也只在这个边界替换，不绕过真实 JS 宿主。
type credentialStore interface {
	get(target string) (string, bool, error)
	set(target, value string) error
	remove(target string) error
}

var systemCredentials credentialStore = platformCredentials{}

const qqReportKey = "qqmusicApiKey"

var qqOwner = regexp.MustCompile(`^(guest|[0-9]{1,32}):[0-9a-f]{64}$`)

func validQQOwner(owner string) bool { return qqOwner.MatchString(owner) }

func (p *Plugin) QQReportCurrent(owner string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.qqReportCurrentLocked(owner)
}

// 与插件写入登录态共用锁，防止从 JS 返回到 UI 提交之间发生换号。
func (p *Plugin) qqReportCurrentLocked(owner string) bool {
	var generation string
	if !validQQOwner(owner) || json.Unmarshal(p.storage["qqmusic.reportGeneration"], &generation) != nil {
		return false
	}
	var account struct {
		ID string `json:"musicid"`
	}
	if raw, ok := p.storage["qqmusic.auth.v1"]; ok && json.Unmarshal(raw, &account) != nil {
		return false
	}
	if account.ID == "" {
		account.ID = "guest"
	}
	id, token, _ := strings.Cut(owner, ":")
	return account.ID == id && token == generation
}

// 同一个系统凭据项原子替换 Key 和本机归属，写入失败不能留下新旧混配的记录。
func (p *Plugin) SaveQQReportKey(key, owner string) error {
	if p.manifest.ID != "qqmusic" || !p.Can("qqReportV1") || !music.ValidQQReportKey(key) || !validQQOwner(owner) {
		return errCredentialArgument
	}
	value, err := json.Marshal(map[string]string{"key": key, "owner": owner})
	if err != nil || len(value) > credentialBlobLimit {
		return errCredentialArgument
	}
	target := p.credentialTarget(qqReportKey)
	if _, _, err := systemCredentials.get(target); err != nil {
		return credentialError(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.qqReportCurrentLocked(owner) {
		return music.ErrQQReportChanged
	}
	return credentialError(systemCredentials.set(target, string(value)))
}

func (p *Plugin) RemoveQQReportKey() error {
	if p.manifest.ID != "qqmusic" || !p.Can("qqReportV1") {
		return errCredentialArgument
	}
	target := p.credentialTarget(qqReportKey)
	if _, _, err := systemCredentials.get(target); err != nil {
		return credentialError(err)
	}
	return credentialError(systemCredentials.remove(target))
}

var (
	errCredentialsUnavailable = credential.ErrUnavailable
	errCredentialsUnsupported = credential.ErrUnsupported
	errCredentialArgument     = errors.New("credentials require a nonempty string key and a string value of at most 2560 bytes")
)

// platformCredentials 让插件测试继续通过小型接口替换系统凭据。
type platformCredentials struct{}

func (platformCredentials) get(target string) (string, bool, error) { return credential.Get(target) }
func (platformCredentials) set(target, value string) error          { return credential.Set(target, value) }
func (platformCredentials) remove(target string) error              { return credential.Remove(target) }

func (p *Plugin) credentialTarget(key string) string {
	// Windows 目标名不区分大小写，分别哈希插件和键，避免大小写及分隔符跨域碰撞。
	id := sha256.Sum256([]byte(p.manifest.ID))
	name := sha256.Sum256([]byte(key))
	return "MyGo-Music/Plugin/" + hex.EncodeToString(id[:]) + "/" + hex.EncodeToString(name[:])
}

func credentialKey(args []moejs.Value) (string, error) {
	key := moejs.Arg(args, 0)
	if !key.IsString() || key.String() == "" {
		return "", errCredentialArgument
	}
	return key.String(), nil
}

func (p *Plugin) credentialGet(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	key, err := credentialKey(args)
	if err != nil {
		return moejs.Undefined(), err
	}
	value, found, err := systemCredentials.get(p.credentialTarget(key))
	if err != nil {
		return moejs.Undefined(), credentialError(err)
	}
	if !found {
		return moejs.Undefined(), nil
	}
	p.diagnostics.remember(value)
	return moejs.String(value), nil
}

func (p *Plugin) credentialSet(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	key, err := credentialKey(args)
	if err != nil {
		return moejs.Undefined(), err
	}
	value := moejs.Arg(args, 1)
	// 不把 undefined、对象等隐式转成秘密，也不在校验错误中回显用户输入。
	if !value.IsString() || len(value.String()) > credentialBlobLimit {
		return moejs.Undefined(), errCredentialArgument
	}
	// 保存失败后脚本也可能记录本次输入，诊断保护不能以持久写入成功为前提。
	p.diagnostics.remember(value.String())
	target := p.credentialTarget(key)
	// 无法确认原值时拒绝持久写入，让插件只在内存使用本次临时输入。
	if _, _, err := systemCredentials.get(target); err != nil {
		return moejs.Undefined(), credentialError(err)
	}
	err = systemCredentials.set(target, value.String())
	return moejs.Undefined(), credentialError(err)
}

func (p *Plugin) credentialRemove(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	key, err := credentialKey(args)
	if err != nil {
		return moejs.Undefined(), err
	}
	target := p.credentialTarget(key)
	// 与临时密钥的写保护一致：库不可读绝不靠删除重置，保留原值待恢复。
	if _, _, err := systemCredentials.get(target); err != nil {
		return moejs.Undefined(), credentialError(err)
	}
	err = systemCredentials.remove(target)
	return moejs.Undefined(), credentialError(err)
}

func credentialError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, errCredentialsUnsupported) {
		return errCredentialsUnsupported
	}
	// 原生错误可能带目标、账户或密钥；不将其拼入脚本异常或宿主日志。
	return errCredentialsUnavailable
}
