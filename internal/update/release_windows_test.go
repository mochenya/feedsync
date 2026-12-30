package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRollback(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "feedsync.exe")
	if err := os.WriteFile(target, []byte("old"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := replace(filepath.Join(dir, "missing.exe"), target); err == nil {
		t.Fatal("expected installation failure")
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "old" {
		t.Fatalf("failed to restore: %q, %v", data, err)
	}
}

func TestReplaceRunningExecutable(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if target := os.Getenv("FEEDSYNC_TEST_SELF_UPDATE"); target != "" {
		if target != exe {
			t.Fatalf("unexpected executable %q, want %q", exe, target)
		}
		if err := replace(filepath.Join(filepath.Dir(exe), "new.exe"), exe); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "feedsync.exe")
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, data, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.exe"), []byte("new"), 0755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), target, "-test.run=^TestReplaceRunningExecutable$")
	cmd.Env = append(os.Environ(), "FEEDSYNC_TEST_SELF_UPDATE="+target)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "new" {
		t.Fatalf("replacement failed: %v", err)
	}
}

func TestCleanRetired(t *testing.T) {
	parent := t.TempDir()
	for _, name := range []string{stagePrefix + "123", "unrelated"} {
		dir := filepath.Join(parent, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{"previous.exe", "retired.exe"} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte("old"), 0755); err != nil {
				t.Fatal(err)
			}
		}
	}
	cleanRetired(parent)
	for _, path := range []string{stagePrefix + "123/previous.exe", "unrelated/retired.exe"} {
		if _, err := os.Stat(filepath.Join(parent, path)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(parent, stagePrefix+"123", "retired.exe")); !os.IsNotExist(err) {
		t.Fatalf("retired file: %v", err)
	}
}
