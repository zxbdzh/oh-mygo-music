//go:build darwin

package credential

import (
	"errors"
	"strings"
	"testing"
)

// macOS Keychain store round-trips UTF-8/multiline secrets via stdin without exposing them in args, and maps exit code 44 to not-found.
func TestDarwinCredentialStore(t *testing.T) {
	orig := securityRunner
	t.Cleanup(func() { securityRunner = orig })

	stored := map[string]string{}
	securityRunner = func(stdin string, args ...string) ([]byte, int, error) {
		switch {
		case len(args) == 1 && args[0] == "-i":
			fields := strings.Fields(stdin)
			if len(fields) != 8 || fields[0] != "add-generic-password" || fields[2] != "-a" || fields[6] != "-w" {
				t.Fatalf("unexpected security -i command: %q", stdin)
			}
			stored[fields[3]] = fields[7]
			return nil, 0, nil
		case len(args) >= 4 && args[0] == "find-generic-password":
			val, ok := stored[args[3]]
			if !ok {
				return nil, errSecItemNotFound, errors.New("not found")
			}
			return []byte(val + "\n"), 0, nil
		case len(args) >= 4 && args[0] == "delete-generic-password":
			if _, ok := stored[args[3]]; !ok {
				return nil, errSecItemNotFound, errors.New("not found")
			}
			delete(stored, args[3])
			return nil, 0, nil
		default:
			t.Fatalf("unexpected security args: %v", args)
			return nil, -1, errors.New("unexpected")
		}
	}

	p := platform{}
	if _, ok, err := p.Get("audiobook:webdav"); err != nil || ok {
		t.Fatalf("Get missing: got (%v, %v), want (false, nil)", ok, err)
	}

	secret := "p@ss word\n中文\"引号"
	if err := p.Set("audiobook:webdav", secret); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, ok, err := p.Get("audiobook:webdav")
	if err != nil || !ok || got != secret {
		t.Fatalf("Get round-trip: got (%q, %v, %v), want (%q, true, nil)", got, ok, err, secret)
	}

	if err := p.Remove("audiobook:webdav"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	// Removing a missing item must remain idempotent.
	if err := p.Remove("audiobook:webdav"); err != nil {
		t.Fatalf("Remove idempotent: %v", err)
	}
	if err := p.Set("too-big", strings.Repeat("x", BlobLimit+1)); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Set over BlobLimit: got %v, want ErrUnavailable", err)
	}
}
