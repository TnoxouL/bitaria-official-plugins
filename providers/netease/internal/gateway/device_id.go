package gateway

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/go-musicfox/netease-music/util"
)

const (
	deviceIDEnvKey  = "BITARIA_NCM_DEVICE_ID_FILE"
	deviceIDAppDir  = "bitaria"
	deviceIDFile    = "netease-device-id"
	minDeviceIDLen  = 16
	maxDeviceIDLen  = 96
)

var persistDeviceIDMu sync.Mutex

func ResolvePersistentDeviceID(overridePath string) string {
	persistDeviceIDMu.Lock()
	defer persistDeviceIDMu.Unlock()

	targetPath := strings.TrimSpace(overridePath)
	if targetPath == "" {
		targetPath = strings.TrimSpace(os.Getenv(deviceIDEnvKey))
	}
	if targetPath == "" {
		if cfgDir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(cfgDir) != "" {
			targetPath = filepath.Join(cfgDir, deviceIDAppDir, deviceIDFile)
		}
	}

	if targetPath != "" {
		if raw, err := os.ReadFile(targetPath); err == nil {
			if existing := strings.TrimSpace(string(raw)); isValidDeviceID(existing) {
				return existing
			}
		}
	}

	generated := strings.TrimSpace(util.GenerateSDeviceId())
	if !isValidDeviceID(generated) {
		return generated
	}

	if targetPath != "" {
		_ = writeDeviceIDFileAtomic(targetPath, generated)
	}
	return generated
}

func isValidDeviceID(id string) bool {
	if len(id) < minDeviceIDLen || len(id) > maxDeviceIDLen {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		isSafe := isHex || c == '-' || c == '_'
		if !isSafe {
			return false
		}
	}
	return true
}

func writeDeviceIDFileAtomic(path string, value string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, []byte(value+"\n"), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
