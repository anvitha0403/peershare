package path

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

var (
	once     sync.Once
	initErr  error
	baseDir  string
	filesDir string
	pid      string
)

// Initialize sets up the base directory structure once
func Initialize() error {
	once.Do(func() {
		dir, err := os.UserConfigDir()
		if err != nil {
			initErr = fmt.Errorf("could not get user config dir: %v", err)
			return
		}

		baseDir = filepath.Join(dir, "peershare", "internal", "storage")
		filesDir = filepath.Join(baseDir, "files")
		pid = filepath.Join(dir, "peershare", "peershare.pid")

		if err := os.MkdirAll(filesDir, 0755); err != nil {
			initErr = fmt.Errorf("failed to create directories: %v", err)
			return
		}
	})

	return initErr
}


func GetFilesPath() (string, error) {
	if err := Initialize(); err != nil {
		return "", err
	}
	return filesDir + string(filepath.Separator), nil
}


