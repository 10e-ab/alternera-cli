package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteReleaseDirReplacesOnlyTheRelease(t *testing.T) {
	dir := t.TempDir()
	for rel, content := range map[string]string{
		"release.yaml":        "name: Old\n",
		"pipelines/gone.yaml": "name: gone\n",
		".git/HEAD":           "ref: refs/heads/prod\n",
		"README.md":           "kept\n",
	} {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	err := writeReleaseDir(dir, []releaseFile{
		{"release.yaml", "name: R\n", "utf8"},
		{"pipelines/a.yaml", "name: a\n", "utf8"},
		{"files/wasm/abc", "AAEC", "base64"},
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dir, "pipelines/gone.yaml")); !os.IsNotExist(err) {
		t.Fatal("a pipeline the release no longer holds was left behind")
	}
	for _, kept := range []string{".git/HEAD", "README.md", "pipelines/a.yaml"} {
		if _, err := os.Stat(filepath.Join(dir, kept)); err != nil {
			t.Fatalf("%s: %v", kept, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "files/wasm/abc")); string(b) != "\x00\x01\x02" {
		t.Fatalf("base64 file: %q", b)
	}
}

func TestWriteReleaseDirRefusesAPathOutsideTheRelease(t *testing.T) {
	for _, path := range []string{
		"../x", "pipelines/../.git/config", "/etc/x", "README.md", "pipelines",
		"release.yaml/x", "pipelines//a.yaml", `pipelines\..\x`,
	} {
		dir := t.TempDir()
		if err := writeReleaseDir(dir, []releaseFile{{path, "", "utf8"}}); err == nil {
			t.Errorf("wrote %q", path)
		}
	}
}

func TestArchiveNameOfTheCurrentDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "release-1")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	if got := archiveName("."); got != "release-1.zip" {
		t.Fatalf("archiveName(\".\") = %q", got)
	}
}

func TestWriteReleaseDirRefusesAnotherDirectory(t *testing.T) {
	dir := t.TempDir()
	mine := filepath.Join(dir, "pipelines", "mine.yaml")
	if err := os.MkdirAll(filepath.Dir(mine), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mine, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeReleaseDir(dir, []releaseFile{{"release.yaml", "name: R\n", "utf8"}}); err == nil {
		t.Fatal("wrote over a pipelines folder that is not a release's")
	}
	if _, err := os.Stat(mine); err != nil {
		t.Fatalf("removed a file it does not own: %v", err)
	}
}
