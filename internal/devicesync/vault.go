// Package devicesync exchanges only explicitly selected settings between desktops.
package devicesync

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"mygo-music/internal/i18n"
)

var (
	ErrUnlock  = errors.New(i18n.N("Unable to unlock or damaged data. Check your sync password or recovery code."))
	ErrVersion = errors.New(i18n.N("Incompatible or older sync data. Writes paused."))
	ErrSize    = errors.New(i18n.N("Sync data exceeds the size limit."))
)

const maxSize = 48 << 20

type Values map[string]string

type Snapshot struct {
	Revision uint64
	Items    Values
}

type Header struct {
	Version              int
	Salt, Pass, Recovery []byte
}

type Vault struct {
	Header
	Key []byte
}

type envelope struct {
	Header
	Body []byte
}

func aead(key []byte) cipher.AEAD {
	block, err := aes.NewCipher(key)
	if err != nil {
		panic(err)
	}
	g, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		panic(err)
	}
	return g
}

func derive(secret string, salt []byte) []byte {
	key, err := pbkdf2.Key(sha256.New, secret, salt, 600000, 32)
	if err != nil {
		panic(err)
	}
	return key
}

// CheckNewPassword 只校验新密码。解锁已有数据仍允许使用恢复码。
func CheckNewPassword(secret string) error {
	switch {
	case strings.TrimSpace(secret) == "":
		return errors.New(i18n.N("Set a sync password to encrypt this space."))
	case strings.HasPrefix(secret, "OMG1-"):
		return errors.New(i18n.N("Recovery codes are for unlocking only. Choose a new password without the OMG1- prefix."))
	case len(strings.TrimSpace(secret)) < 10:
		return errors.New(i18n.N("Sync password too short. Use at least 10 bytes, excluding leading and trailing spaces."))
	}
	return nil
}

func New(secret string) (Vault, string, error) {
	if err := CheckNewPassword(secret); err != nil {
		return Vault{}, "", err
	}
	v := Vault{Header: Header{Version: 1, Salt: make([]byte, 16)}, Key: make([]byte, 32)}
	rand.Read(v.Salt)
	rand.Read(v.Key)
	recovery := make([]byte, 32)
	rand.Read(recovery)
	v.Pass = aead(derive(secret, v.Salt)).Seal(nil, nil, v.Key, []byte("unlock/v1"))
	v.Recovery = aead(recovery).Seal(nil, nil, v.Key, []byte("recovery/v1"))
	return v, "OMG1-" + base64.RawURLEncoding.EncodeToString(recovery), nil
}

func (v Vault) Seal(s Snapshot) ([]byte, error) {
	if len(v.Key) != 32 || s.Items == nil || s.Revision == 0 {
		return nil, ErrVersion
	}
	plain, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	aad, _ := json.Marshal(v.Header)
	data, err := json.Marshal(envelope{v.Header, aead(v.Key).Seal(nil, nil, plain, aad)})
	if len(data) > maxSize {
		return nil, ErrSize
	}
	return data, err
}

// 头部也参与认证，任何解锁途径都不能接受被替换的另一份密钥封装。
func Open(data, key []byte, secret string, minRevision uint64) (Vault, Snapshot, error) {
	var e envelope
	var s Snapshot
	if len(data) > maxSize {
		return Vault{}, s, ErrSize
	}
	if json.Unmarshal(data, &e) != nil || len(e.Salt) != 16 {
		return Vault{}, s, ErrUnlock
	}
	if e.Version != 1 {
		return Vault{}, s, ErrVersion
	}
	if len(key) == 0 {
		if code, ok := strings.CutPrefix(secret, "OMG1-"); ok {
			raw, err := base64.RawURLEncoding.DecodeString(code)
			if err != nil || len(raw) != 32 {
				return Vault{}, s, ErrUnlock
			}
			key, _ = aead(raw).Open(nil, nil, e.Recovery, []byte("recovery/v1"))
		} else if secret != "" {
			key, _ = aead(derive(secret, e.Salt)).Open(nil, nil, e.Pass, []byte("unlock/v1"))
		}
	}
	if len(key) != 32 {
		return Vault{}, s, ErrUnlock
	}
	aad, _ := json.Marshal(e.Header)
	plain, err := aead(key).Open(nil, nil, e.Body, aad)
	if err != nil || json.Unmarshal(plain, &s) != nil || s.Items == nil {
		return Vault{}, Snapshot{}, ErrUnlock
	}
	if s.Revision == 0 || s.Revision < minRevision {
		return Vault{}, Snapshot{}, ErrVersion
	}
	return Vault{e.Header, key}, s, nil
}

// 本机共同状态独立认证，不能被网盘文件替换。
func Protect(key, plain []byte, binding string) ([]byte, error) {
	if len(key) != 32 {
		return nil, ErrUnlock
	}
	return aead(key).Seal(nil, nil, plain, []byte("local/v1/"+binding)), nil
}
func Unprotect(key, data []byte, binding string) ([]byte, error) {
	if len(key) != 32 {
		return nil, ErrUnlock
	}
	plain, err := aead(key).Open(nil, nil, data, []byte("local/v1/"+binding))
	if err != nil {
		return nil, ErrUnlock
	}
	return plain, nil
}
