// Package cache は前回測った容量を保存し、次の起動ですぐ表示できるようにする。
package cache

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/eai04191/ghq-tanaoroshi/internal/usage"
)

type Store struct{ file string }

func Open() (Store, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return Store{}, err
	}
	return Store{filepath.Join(dir, "ghq-tanaoroshi", "usage.json")}, nil
}

// Load は絶対パスごとの前回値を返す。再計測で必ず作り直せるので、読めなければ空とみなす。
func (s Store) Load() map[string]usage.Usage {
	var m map[string]usage.Usage
	if data, err := os.ReadFile(s.file); err == nil && json.Unmarshal(data, &m) == nil {
		return m
	}
	return nil
}

func (s Store) Save(m map[string]usage.Usage) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.file)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "usage-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.file)
}
