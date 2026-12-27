package pack

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestInstallStockReplacesManagedPack(t *testing.T) {
	sourceRoot := t.TempDir()
	destinationRoot := t.TempDir()
	source := filepath.Join(sourceRoot, "example")
	writeManagedPack(t, source, 1, "old")
	if err := installStock(destinationRoot, sourceRoot); err != nil {
		t.Fatal(err)
	}

	writeManagedPack(t, source, 2, "new")
	if err := installStock(destinationRoot, sourceRoot); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(destinationRoot, "example", "commands", "status.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "new" {
		t.Fatalf("installed content = %q", raw)
	}
	assertNoInstallTemps(t, destinationRoot, "example")
}

func TestInstallStockRemovesLegacyManagedContent(t *testing.T) {
	sourceRoot := t.TempDir()
	destinationRoot := t.TempDir()
	source := filepath.Join(sourceRoot, "example")
	writeManagedPack(t, source, 1, "old")
	if err := installStock(destinationRoot, sourceRoot); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(destinationRoot, "example")
	legacyFile := filepath.Join(destination, "commands", "legacy.yaml")
	if err := os.WriteFile(legacyFile, []byte("legacy"), 0o644); err != nil {
		t.Fatal(err)
	}

	writeManagedPack(t, source, 2, "new")
	if err := installStock(destinationRoot, sourceRoot); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(legacyFile); !os.IsNotExist(err) {
		t.Fatalf("legacy content remains: %v", err)
	}
}

func TestInstallStockRejectsManagedSourceCollisionWithUnmanagedDestination(t *testing.T) {
	sourceRoot := t.TempDir()
	destinationRoot := t.TempDir()
	source := filepath.Join(sourceRoot, "example")
	writeManagedPack(t, source, 2, "new")
	destination := filepath.Join(destinationRoot, "example")
	if err := os.MkdirAll(filepath.Join(destination, "commands"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destination, "pack.yaml"), []byte("id: example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destination, "commands", "status.yaml"), []byte("custom"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := installStock(destinationRoot, sourceRoot)
	if err == nil || !strings.Contains(err.Error(), "collides with unmanaged destination") {
		t.Fatalf("install error = %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(destination, "commands", "status.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "custom" {
		t.Fatalf("unmanaged pack was replaced: %q", raw)
	}
	assertNoInstallTemps(t, destinationRoot, "example")
}

func TestInstallStockPreflightsAllCollisionsBeforeReplacingPacks(t *testing.T) {
	tests := []struct {
		name     string
		manifest string
		want     string
	}{
		{name: "unmanaged", manifest: "id: z-collision\nmanaged: false\n", want: "collides with unmanaged destination"},
		{name: "malformed", manifest: "id: [\n", want: "inspect destination manifest"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sourceRoot := t.TempDir()
			destinationRoot := t.TempDir()
			goodSource := filepath.Join(sourceRoot, "a-good")
			collisionSource := filepath.Join(sourceRoot, "z-collision")
			goodDestination := filepath.Join(destinationRoot, "a-good")
			collisionDestination := filepath.Join(destinationRoot, "z-collision")
			writeManagedPack(t, goodSource, 2, "new")
			writeManagedPack(t, collisionSource, 2, "stock")
			writeManagedPack(t, goodDestination, 1, "old")
			if err := os.MkdirAll(collisionDestination, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(collisionDestination, "pack.yaml"), []byte(tt.manifest), 0o644); err != nil {
				t.Fatal(err)
			}

			err := installStock(destinationRoot, sourceRoot)
			if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), collisionSource) {
				t.Fatalf("install error = %v", err)
			}
			raw, readErr := os.ReadFile(filepath.Join(goodDestination, "commands", "status.yaml"))
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(raw) != "old" {
				t.Fatalf("pack preceding collision was partially updated: %q", raw)
			}
			assertNoInstallTemps(t, destinationRoot, "a-good")
			assertNoInstallTemps(t, destinationRoot, "z-collision")
		})
	}
}

func TestInstallStockPreflightsMalformedSourceBeforeReplacingPacks(t *testing.T) {
	sourceRoot := t.TempDir()
	destinationRoot := t.TempDir()
	goodSource := filepath.Join(sourceRoot, "a-good")
	malformedSource := filepath.Join(sourceRoot, "z-malformed")
	goodDestination := filepath.Join(destinationRoot, "a-good")
	writeManagedPack(t, goodSource, 2, "new")
	writeManagedPack(t, goodDestination, 1, "old")
	if err := os.MkdirAll(malformedSource, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(malformedSource, "pack.yaml"), []byte("id: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := installStock(destinationRoot, sourceRoot)
	if err == nil || !strings.Contains(err.Error(), malformedSource) {
		t.Fatalf("install error = %v", err)
	}
	raw, readErr := os.ReadFile(filepath.Join(goodDestination, "commands", "status.yaml"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(raw) != "old" {
		t.Fatalf("pack preceding malformed source was partially updated: %q", raw)
	}
	assertNoInstallTemps(t, destinationRoot, "a-good")
}

func TestReplacePackRollsBackAndCleansTemporaryDirectories(t *testing.T) {
	sourceRoot := t.TempDir()
	destinationRoot := t.TempDir()
	source := filepath.Join(sourceRoot, "example")
	destination := filepath.Join(destinationRoot, "example")
	writeManagedPack(t, source, 2, "new")
	writeManagedPack(t, destination, 1, "old")

	renameCalls := 0
	err := replacePackWithRename(source, destination, func(oldPath, newPath string) error {
		renameCalls++
		if renameCalls == 2 {
			return errors.New("injected activation failure")
		}
		return os.Rename(oldPath, newPath)
	})
	if err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("replace error = %v", err)
	}
	raw, readErr := os.ReadFile(filepath.Join(destination, "commands", "status.yaml"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(raw) != "old" {
		t.Fatalf("rolled-back content = %q", raw)
	}
	assertNoInstallTemps(t, destinationRoot, "example")
}

func TestInstallStockDoesNotTouchExistingLegacyBackupName(t *testing.T) {
	sourceRoot := t.TempDir()
	destinationRoot := t.TempDir()
	source := filepath.Join(sourceRoot, "example")
	destination := filepath.Join(destinationRoot, "example")
	writeManagedPack(t, source, 2, "new")
	writeManagedPack(t, destination, 1, "old")
	legacyBackup := destination + ".upgrade-backup"
	if err := os.MkdirAll(legacyBackup, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(legacyBackup, "custom-data")
	if err := os.WriteFile(sentinel, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := installStock(destinationRoot, sourceRoot); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(sentinel)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "keep" {
		t.Fatalf("legacy backup sentinel = %q", raw)
	}
	assertNoInstallTemps(t, destinationRoot, "example")
}

func writeManagedPack(t *testing.T, dir string, version int, command string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "commands"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := []byte("id: " + filepath.Base(dir) + "\nname: Example\nmanaged: true\nversion: " + strconv.Itoa(version) + "\n")
	if err := os.WriteFile(filepath.Join(dir, "pack.yaml"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "commands", "status.yaml"), []byte(command), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertNoInstallTemps(t *testing.T, root, packName string) {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "."+packName+".install-") || strings.HasPrefix(entry.Name(), "."+packName+".backup-") {
			t.Fatalf("installer temporary path remains: %s", entry.Name())
		}
	}
}
