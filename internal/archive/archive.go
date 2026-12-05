// Package archive writes the export format's ZIP (format version 17) for
// what the CLI describes by hand: `apply` and `vars set` hand the install
// an archive of environments, variables, reverse sites and proxy users and
// let its importer match them by name, preview them and write them, so the
// CLI holds no second copy of those rules.
package archive

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// FormatVersion is the export format this CLI writes. It moves with the
// server (ExportImport.Format); there is no compatibility across versions.
const FormatVersion = 17

// Contents is what an archive carries, each document as the server's
// ExportImport.TenantResources writes it.
type Contents struct {
	Environments []map[string]any
	Variables    []map[string]any
	ReverseSites []map[string]any
	ProxyUsers   []map[string]any
}

// Empty reports whether there is nothing to import.
func (c Contents) Empty() bool {
	return len(c.Environments)+len(c.Variables)+len(c.ReverseSites)+len(c.ProxyUsers) == 0
}

var unsafe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// Build writes the ZIP.
func Build(c Contents, source string) ([]byte, error) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)

	meta := map[string]any{
		"format_version": FormatVersion,
		"exported_at":    time.Now().UTC().Format(time.RFC3339),
		"source_tenant":  source,
		"resource_counts": map[string]int{
			"tests": 0, "pipelines": 0, "recipes": 0, "schemas": 0, "api_definitions": 0,
			"settings":      0,
			"environments":  len(c.Environments),
			"variables":     len(c.Variables),
			"reverse_sites": len(c.ReverseSites),
			"proxy_users":   len(c.ProxyUsers),
		},
	}
	if err := put(w, "meta.yaml", meta); err != nil {
		return nil, err
	}

	used := map[string]bool{}
	groups := []struct {
		dir  string
		docs []map[string]any
		name func(map[string]any) string
	}{
		{"environments", c.Environments, func(d map[string]any) string { return str(d["name"]) }},
		{"variables", c.Variables, func(d map[string]any) string {
			env := str(d["environment"])
			if env == "" {
				env = "_global"
			}
			return env + "__" + str(d["key"])
		}},
		{"reverse_sites", c.ReverseSites, func(d map[string]any) string { return str(d["name"]) }},
		{"proxy_users", c.ProxyUsers, func(d map[string]any) string { return str(d["display_name"]) }},
	}
	for _, g := range groups {
		for _, doc := range g.docs {
			base := unsafe.ReplaceAllString(g.name(doc), "_")
			if base == "" {
				base = "unnamed"
			}
			entry := fmt.Sprintf("%s/%s.yaml", g.dir, base)
			for i := 2; used[entry]; i++ {
				entry = fmt.Sprintf("%s/%s_%d.yaml", g.dir, base, i)
			}
			used[entry] = true
			if err := put(w, entry, doc); err != nil {
				return nil, err
			}
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func put(w *zip.Writer, name string, doc any) error {
	data, err := yaml.Marshal(doc)
	if err != nil {
		return fmt.Errorf("writing %s: %w", name, err)
	}
	f, err := w.Create(name)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return err
}

func str(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// ZipDir packs the files under dir, at their paths relative to it, into a
// ZIP: a release directory (release.yaml and a file per pipeline, the form
// `releases export --dir` writes) goes to the install's import this way,
// which reads it back as the release. Dot files and folders (.git) are
// left out, and a link or other file inside it that is not a plain one is
// refused rather than followed out of the directory; dir itself may be a
// link to the directory.
func ZipDir(dir string) ([]byte, error) {
	// The directory itself may be reached through a link
	// (releases/current -> releases/1.4.0); the links inside it are refused.
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != dir && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a plain file (a link or a device): a directory to import holds plain files only", path)
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		f, err := w.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("packing %s: %w", dir, err)
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ReadFileOrDir reads a file, or packs a directory with ZipDir.
func ReadFileOrDir(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return ZipDir(path)
	}
	return os.ReadFile(path)
}
