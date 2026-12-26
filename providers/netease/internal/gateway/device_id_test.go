package gateway

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolvePersistentDeviceIDCreatesAndReusesRandomID(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "netease-device-id")

	first := ResolvePersistentDeviceID(path)
	if !isValidDeviceID(first) {
		t.Fatalf("expected valid generated deviceId, got %q", first)
	}

	second := ResolvePersistentDeviceID(path)
	if second != first {
		t.Fatalf("expected persisted deviceId %q, got %q", first, second)
	}

	otherPath := filepath.Join(dir, "other", "netease-device-id")
	other := ResolvePersistentDeviceID(otherPath)
	if !isValidDeviceID(other) || other == first {
		t.Fatalf("expected distinct random deviceId for another instance, got %q vs %q", other, first)
	}
}

func TestResolvePersistentDeviceIDRecoversCorruptFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "netease-device-id")
	if err := os.WriteFile(path, []byte("bad id!\n"), 0o600); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}

	recovered := ResolvePersistentDeviceID(path)
	if !isValidDeviceID(recovered) {
		t.Fatalf("expected regenerated valid deviceId, got %q", recovered)
	}
	if again := ResolvePersistentDeviceID(path); again != recovered {
		t.Fatalf("expected regenerated deviceId persisted: %q vs %q", again, recovered)
	}
}
