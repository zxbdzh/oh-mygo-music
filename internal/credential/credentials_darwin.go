//go:build darwin

package credential

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

const (
	keychainService = "mygo-music"
	secretPrefix    = "v1:"
)

type platform struct{}

// securityRunner abstracts /usr/bin/security so tests can verify error mapping
// and stdin payload formatting without touching the user's login keychain.
var securityRunner = func(stdin string, args ...string) ([]byte, int, error) {
	cmd := exec.Command("/usr/bin/security", args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	err := cmd.Run()
	if err == nil {
		return stdout.Bytes(), 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return stdout.Bytes(), exitErr.ExitCode(), err
	}
	return stdout.Bytes(), -1, err
}

func encodeAccount(target string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(target))
}

func encodeSecret(value string) string {
	return secretPrefix + base64.StdEncoding.EncodeToString([]byte(value))
}

func decodeSecret(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	payload, ok := strings.CutPrefix(trimmed, secretPrefix)
	if !ok {
		return "", ErrUnavailable
	}
	b, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", ErrUnavailable
	}
	defer clear(b)
	return string(b), nil
}

// errSecItemNotFound is /usr/bin/security's exit code when a keychain item does not exist.
const errSecItemNotFound = 44

func (platform) Get(target string) (string, bool, error) {
	out, code, err := securityRunner("", "find-generic-password", "-w", "-a", encodeAccount(target), "-s", keychainService)
	if err != nil {
		if code == errSecItemNotFound {
			return "", false, nil
		}
		return "", false, ErrUnavailable
	}
	val, err := decodeSecret(string(out))
	clear(out)
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

func (platform) Set(target, value string) error {
	if len(value) > BlobLimit {
		return ErrUnavailable
	}
	// Pass the secret via `security -i` stdin so it never appears in process arguments.
	line := fmt.Sprintf("add-generic-password -U -a %s -s %s -w %s\n", encodeAccount(target), keychainService, encodeSecret(value))
	_, _, err := securityRunner(line, "-i")
	if err != nil {
		return ErrUnavailable
	}
	return nil
}

func (platform) Remove(target string) error {
	_, code, err := securityRunner("", "delete-generic-password", "-a", encodeAccount(target), "-s", keychainService)
	if err != nil && code != errSecItemNotFound {
		return ErrUnavailable
	}
	return nil
}
