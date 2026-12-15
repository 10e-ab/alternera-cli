package archive

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestBuild(t *testing.T) {
	data, err := Build(Contents{
		Environments: []map[string]any{{"name": "staging"}},
		Variables: []map[string]any{
			{"key": "TOKEN", "environment": "staging", "secret": true},
			{"key": "REGION", "global": true, "value": "eu"},
		},
		ReverseSites: []map[string]any{{"name": "api/v1"}, {"name": "api:v1"}},
		Clients:      []map[string]any{{"display_name": "Pipelines"}},
	}, "test")
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		files[f.Name] = b
	}
	for _, name := range []string{
		"meta.yaml", "environments/staging.yaml", "variables/staging__TOKEN.yaml",
		"variables/_global__REGION.yaml", "reverse_sites/api_v1.yaml", "reverse_sites/api_v1_2.yaml", "clients/Pipelines.yaml",
	} {
		if _, ok := files[name]; !ok {
			t.Errorf("missing %s; have %v", name, keys(files))
		}
	}
	var meta map[string]any
	if err := yaml.Unmarshal(files["meta.yaml"], &meta); err != nil {
		t.Fatal(err)
	}
	if meta["format_version"] != FormatVersion {
		t.Errorf("format_version %v", meta["format_version"])
	}
	counts := meta["resource_counts"].(map[string]any)
	if counts["variables"] != 2 || counts["reverse_sites"] != 2 || counts["clients"] != 1 {
		t.Errorf("counts %v", counts)
	}
}

func keys(m map[string][]byte) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestZipDirPacksARelease(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("release.yaml", "name: R\n")
	write("pipelines/a.yaml", "name: a\n")
	write(".git/HEAD", "ref: refs/heads/prod\n")

	data, err := ReadFileOrDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range r.File {
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != "pipelines/a.yaml,release.yaml" {
		t.Fatalf("entries: %v", names)
	}
}

func TestZipDirRefusesALink(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "release.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := ZipDir(dir); err == nil {
		t.Fatal("followed a link out of the directory")
	}
}

func TestZipDirThroughALinkedDirectory(t *testing.T) {
	real := t.TempDir()
	if err := os.WriteFile(filepath.Join(real, "release.yaml"), []byte("name: R\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "current")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	data, err := ReadFileOrDir(link)
	if err != nil {
		t.Fatal(err)
	}
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.File) != 1 || r.File[0].Name != "release.yaml" {
		t.Fatalf("entries: %v", r.File)
	}
}
