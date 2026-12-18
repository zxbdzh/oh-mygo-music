//go:build darwin

package app

import (
	"os"
	"os/exec"
)

// systemHEIF decodes the HEIF/HEIC file at path to JPEG using macOS's built-in sips tool.
func systemHEIF(path string) ([]byte, error) {
	out, err := os.CreateTemp("", "mygo-heif-*.jpg")
	if err != nil {
		return nil, err
	}
	outPath := out.Name()
	out.Close()
	defer os.Remove(outPath)

	if err := exec.Command("/usr/bin/sips", "-s", "format", "jpeg", path, "--out", outPath).Run(); err != nil {
		return nil, err
	}
	return os.ReadFile(outPath)
}
