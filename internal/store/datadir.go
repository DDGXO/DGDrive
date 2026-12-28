package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const DataDirPointerFile = "data-dir.txt"

func ResolveDataDir(bootstrap string) (string, error) {
	abs, err := filepath.Abs(bootstrap)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(filepath.Join(abs, DataDirPointerFile))
	if errors.Is(err, os.ErrNotExist) {
		return abs, nil
	}
	if err != nil {
		return "", err
	}
	target := strings.TrimSpace(string(raw))
	if target == "" || !filepath.IsAbs(target) {
		return "", errors.New("data-dir.txt does not hold an absolute path")
	}
	return filepath.Clean(target), nil
}

func WriteDataDirPointer(bootstrap, target string) error {
	if !filepath.IsAbs(target) {
		return errors.New("data dir target must be absolute")
	}
	if err := os.MkdirAll(bootstrap, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(bootstrap, ".data-dir-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.WriteString(filepath.Clean(target) + "\n"); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, filepath.Join(bootstrap, DataDirPointerFile))
}
