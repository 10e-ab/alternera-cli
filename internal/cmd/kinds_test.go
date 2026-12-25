package cmd

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// Every exportable kind has the same four verbs, and export asks the
// install for the record the list showed, by its id or its name.
func TestEveryKindListsGetsExportsAndImports(t *testing.T) {
	names := map[string][2]string{ // use: the id and the name the fake lists
		"pipelines": {"p1", "Nightly"}, "tests": {"te1", "Orders mock"},
		"recipes": {"rc1", "retry"}, "schemas": {"sh1", "shop/Order"},
		"apis": {"ad1", "Quotations API"}, "specs": {"sp1", "Sales quotations"},
		"requests": {"rq1", "Orders to ERP"}, "systems": {"sy1", "erp"},
		"people": {"pe1", "Sam Cole"},
	}
	for _, k := range transferKinds {
		t.Run(k.use, func(t *testing.T) {
			f, run := setup(t)
			f.groups = append(f.groups, k.groups...)
			id, name := names[k.use][0], names[k.use][1]

			code, out, errOut := run(k.use, "list")
			if code != 0 || !strings.HasPrefix(out, "ID ") || !strings.Contains(out, id) || !strings.Contains(out, name) {
				t.Fatalf("list: exit %d: %s%s", code, out, errOut)
			}
			code, out, errOut = run(k.use, "get", name)
			if code != 0 {
				t.Fatalf("get: exit %d: %s%s", code, out, errOut)
			}
			if code, _, errOut = run(k.use, "get", strings.ToUpper(name)); code != 0 {
				t.Fatalf("get in capitals: exit %d: %s", code, errOut)
			}
			for _, ref := range []string{id, name} {
				code, out, errOut = run(k.use, "export", ref, "-O", "-")
				escaped := strings.NewReplacer("/", "%2F", " ", "%20").Replace(ref)
				if want := "/" + k.path + "/" + escaped + "/export"; code != 0 || !strings.Contains(out, want) {
					t.Fatalf("export: exit %d: %s%s, want %s", code, out, errOut, want)
				}
			}
			file := writeFile(t, "one.yaml", "resource_type: x\n")
			code, _, errOut = run(k.use, "import", file, "--yes")
			if code != 0 || len(f.uploads) != 2 {
				t.Fatalf("import: exit %d: %s (%d uploads)", code, errOut, len(f.uploads))
			}
			for _, u := range f.uploads {
				if got := included(u); !reflect.DeepEqual(got, sorted(k.groups)) {
					t.Fatalf("%s imports %v, want %v", u.path, got, k.groups)
				}
			}
		})
	}
}

// What `export --linked` brings along, `import` of the same kind takes.
func TestKindsWithLinkedPipelinesImportThem(t *testing.T) {
	for _, k := range transferKinds {
		if k.linked && !strings.Contains(strings.Join(k.groups, " "), "pipelines") {
			t.Errorf("%s exports linked pipelines and does not import them: %v", k.use, k.groups)
		}
	}
}

func included(u upload) []string {
	var on []string
	for k, v := range u.fields {
		if strings.HasPrefix(k, "include_") && v == "true" {
			on = append(on, strings.TrimPrefix(k, "include_"))
		}
	}
	return sorted(on)
}

func sorted(s []string) []string {
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}

func TestExportOfOneWritesAFileNamedAfterIt(t *testing.T) {
	_, run := setup(t)
	t.Chdir(t.TempDir())
	if code, _, errOut := run("schemas", "export", "shop/Order"); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if _, err := os.Stat("schema-shop_Order.yaml"); err != nil {
		t.Fatal(err)
	}
}

func TestExportOfSeveralIsASelection(t *testing.T) {
	f, run := setup(t)
	out := filepath.Join(t.TempDir(), "p.zip")
	if code, _, errOut := run("pipelines", "export", "Nightly", "Orders", "-O", out); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	want := map[string]any{"pipelines": []any{"Nightly", "Orders"}, "linked_pipelines": false}
	if !reflect.DeepEqual(f.writes, []map[string]any{want}) {
		t.Fatalf("asked for %v", f.writes)
	}
}

func TestExportTakesChosenRecordsOfEveryKind(t *testing.T) {
	f, run := setup(t)
	args := []string{"export", "-O", "-", "--group", "environments", "--settings", "--no-linked", "--no-variable-values"}
	want := map[string]any{"groups": []any{"environments"}, "settings": true, "linked_pipelines": false, "variable_values": false}
	for _, k := range transferKinds {
		args = append(args, "--"+k.flag, "x, y")
		want[k.selection] = []any{"x, y"}
	}
	code, out, errOut := run(args...)
	if code != 0 || out != "PK-selection" {
		t.Fatalf("exit %d: %s%s", code, out, errOut)
	}
	if !reflect.DeepEqual(f.writes, []map[string]any{want}) {
		t.Fatalf("asked for %v, want %v", f.writes, want)
	}
	if code, _, _ := run("export", "--no-linked"); code != exitUsage {
		t.Fatalf("--no-linked with nothing chosen: exit %d", code)
	}
}

// The groups are the install's: one added after this CLI was built can be
// skipped, and one it does not know is refused before anything is sent.
func TestImportGroupsAreTheInstalls(t *testing.T) {
	f, run := setup(t)
	file := writeFile(t, "a.zip", "PK")

	if code, _, errOut := run("import", file, "--yes", "--skip", "added_later"); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, u := range f.uploads {
		if u.fields["include_added_later"] != "false" {
			t.Fatalf("%s: %v", u.path, u.fields)
		}
	}

	f.uploads = nil
	code, _, errOut := run("import", file, "--yes", "--skip", "proxy_users")
	if code != exitUsage || !strings.Contains(errOut, "added_later") || len(f.uploads) != 0 {
		t.Fatalf("exit %d: %s (%d uploads)", code, errOut, len(f.uploads))
	}

	code, out, errOut := run("import", "--groups")
	if code != 0 || !strings.Contains(out, "added_later") {
		t.Fatalf("exit %d: %s%s", code, out, errOut)
	}
}
