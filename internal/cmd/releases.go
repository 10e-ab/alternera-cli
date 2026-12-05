package cmd

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

func (a *app) releasesCommand() *cobra.Command {
	c := &cobra.Command{Use: "releases", Aliases: []string{"release"}, Short: "Pipeline releases"}

	c.AddCommand(&cobra.Command{
		Use: "list", Aliases: []string{"ls"}, Short: "List the tenant's releases",
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			base, cl, err := a.tenantPath("/pipeline-releases")
			if err != nil {
				return err
			}
			var out struct {
				Releases []map[string]any `json:"releases"`
			}
			if err := cl.PlainJSONAPI("GET", base, nil, &out); err != nil {
				return err
			}
			return a.print(out.Releases, []string{"number", "version", "name", "state", "activated_at"})
		},
	})

	c.AddCommand(&cobra.Command{
		Use: "get VERSION", Short: "Show a release, by version, #number or id",
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			id, base, err := a.findRelease(args[0])
			if err != nil {
				return err
			}
			var out map[string]any
			if err := a.cli.PlainJSONAPI("GET", base+"/"+id, nil, &out); err != nil {
				return err
			}
			return a.printOne(out)
		},
	})

	var version, name, note string
	var pipelines []string
	var activate bool
	create := &cobra.Command{
		Use: "create", Short: "Release the tenant's pipelines as they are now",
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			base, cl, err := a.tenantPath("/pipeline-releases")
			if err != nil {
				return err
			}
			body := map[string]any{}
			if version != "" {
				body["version"] = version
			}
			if name != "" {
				body["name"] = name
			}
			if note != "" {
				body["note"] = note
			}
			if len(pipelines) > 0 {
				pbase := "/tenants/" + a.tenantID + "/pipelines"
				ids := make([]string, 0, len(pipelines))
				for _, p := range pipelines {
					rec, err := findRecord(cl, pbase, "name", p)
					if err != nil {
						return fmt.Errorf("pipeline %s: %w", p, err)
					}
					ids = append(ids, rec.ID)
				}
				body["pipeline_ids"] = ids
			}
			var out map[string]any
			if err := cl.PlainJSONAPI("POST", base, body, &out); err != nil {
				return err
			}
			if activate {
				id, _ := out["id"].(string)
				if id == "" {
					return fmt.Errorf("the install answered no id for the new release")
				}
				var active map[string]any
				if err := cl.PlainJSONAPI("POST", base+"/"+id+"/activate", map[string]any{}, &active); err != nil {
					// The release exists: say so, so a rerun activates it
					// rather than making another.
					return fmt.Errorf("created release %v but could not activate it (alternera releases activate %v): %w",
						out["version"], out["version"], err)
				}
				fmt.Fprintf(a.stderr, "activated release %v\n", out["version"])
				// The release as it now stands, active, as `releases
				// activate` prints it: `out` is it as created, still ready.
				if len(active) > 0 {
					out = active
				}
			}
			return a.printOne(out)
		},
	}
	create.Flags().StringVar(&version, "version", "", "the release's version (semver)")
	create.Flags().StringVar(&name, "name", "", "a name for it")
	create.Flags().StringVar(&note, "note", "", "a note")
	create.Flags().StringSliceVar(&pipelines, "pipeline", nil, "release only these pipelines, by name (repeatable)")
	create.Flags().BoolVar(&activate, "activate", false, "make it the one the tenant runs (needs release control on)")
	c.AddCommand(create)

	var activateEnv string
	activateCmd := &cobra.Command{
		Use: "activate VERSION", Short: "Make a release the one the tenant runs, or the one an environment runs",
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			id, base, err := a.findRelease(args[0])
			if err != nil {
				return err
			}
			body, where, err := a.environmentBody(activateEnv)
			if err != nil {
				return err
			}
			ok, err := a.confirm(fmt.Sprintf("Activate release %s%s", args[0], where))
			if err != nil || !ok {
				return orAborted(err)
			}
			var out map[string]any
			if err := a.cli.PlainJSONAPI("POST", base+"/"+id+"/activate", body, &out); err != nil {
				return err
			}
			fmt.Fprintf(a.stderr, "activated release %s%s\n", args[0], where)
			return nil
		},
	}
	activateCmd.Flags().StringVar(&activateEnv, "env", "", "in this environment, by name or id (default: the tenant's default one)")
	c.AddCommand(activateCmd)

	c.AddCommand(&cobra.Command{
		Use:   "promote VERSION",
		Short: "Make a release live in the next environment after the furthest one it is live in",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			id, base, err := a.findRelease(args[0])
			if err != nil {
				return err
			}
			ok, err := a.confirm(fmt.Sprintf("Promote release %s to the next environment", args[0]))
			if err != nil || !ok {
				return orAborted(err)
			}
			var out struct {
				Environment struct {
					Name string `json:"name"`
				} `json:"environment"`
			}
			if err := a.cli.PlainJSONAPI("POST", base+"/"+id+"/promote", map[string]any{}, &out); err != nil {
				return err
			}
			fmt.Fprintf(a.stderr, "release %s is live in %s\n", args[0], out.Environment.Name)
			return nil
		},
	})

	var rollbackEnv string
	rollback := &cobra.Command{
		Use:   "rollback VERSION",
		Short: "Go back to a release, in an environment or in the default one",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			id, base, err := a.findRelease(args[0])
			if err != nil {
				return err
			}
			body, where, err := a.environmentBody(rollbackEnv)
			if err != nil {
				return err
			}
			ok, err := a.confirm(fmt.Sprintf("Roll back to release %s%s", args[0], where))
			if err != nil || !ok {
				return orAborted(err)
			}
			var out map[string]any
			if err := a.cli.PlainJSONAPI("POST", base+"/"+id+"/rollback", body, &out); err != nil {
				return err
			}
			fmt.Fprintf(a.stderr, "rolled back to release %s%s\n", args[0], where)
			return nil
		},
	}
	rollback.Flags().StringVar(&rollbackEnv, "env", "", "in this environment, by name or id (default: the tenant's default one)")
	c.AddCommand(rollback)

	c.AddCommand(&cobra.Command{
		Use: "environments", Aliases: []string{"envs"}, Short: "What each environment runs, in order, the default one (Live) last",
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			base, cl, err := a.tenantPath("/pipeline-releases")
			if err != nil {
				return err
			}
			var out struct {
				Environments []map[string]any `json:"environments"`
			}
			if err := cl.PlainJSONAPI("GET", base+"/environments", nil, &out); err != nil {
				return err
			}
			if a.output == "table" || a.output == "" {
				// The table names the release by version and counts the
				// pipelines; json and yaml carry them whole.
				for _, e := range out.Environments {
					if r, ok := e["release"].(map[string]any); ok {
						e["release"] = r["version"]
					}
					if p, ok := e["pipelines"].(map[string]any); ok {
						e["pipelines"] = len(p)
					}
				}
			}
			return a.print(out.Environments, []string{"name", "source", "release", "follows_default", "pipelines"})
		},
	})

	control := &cobra.Command{
		Use:   "control on|off",
		Short: "Turn release control on or off: with it on, the tenant runs its active release",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			if args[0] != "on" && args[0] != "off" {
				return usagef("control takes on or off")
			}
			base, cl, err := a.tenantPath("/pipeline-releases")
			if err != nil {
				return err
			}
			body := map[string]any{"release_control": args[0] == "on"}
			if args[0] == "off" {
				ok, err := a.confirm("Turn release control off (the tenant then runs its pipelines as edited)")
				if err != nil || !ok {
					return orAborted(err)
				}
			}
			var out map[string]any
			if err := cl.PlainJSONAPI("POST", base+"/control", body, &out); err != nil {
				return err
			}
			return a.printOne(out)
		},
	}
	c.AddCommand(control)

	var outFile, outDir string
	export := &cobra.Command{
		Use: "export VERSION", Short: "Write a release's YAML, or its directory",
		Long: `export writes a release as one YAML file, or with --dir as a directory:
release.yaml and a file per pipeline, without database ids or the export
time, so the same release always gives the same files. That is the form git
carries between machines; import and apply take the directory back.

--dir writes into DIR, replacing the release files already there
(release.yaml and the pipelines, schemas, api_definitions and files
folders) and leaving everything else, such as .git, alone.`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			id, base, err := a.findRelease(args[0])
			if err != nil {
				return err
			}
			if outDir != "" && outFile != "" {
				return usagef("--out and --dir cannot go together")
			}
			path := base + "/" + id + "/export"
			if outDir != "" {
				path += "?layout=directory"
			}
			var out struct {
				YAML  string `json:"yaml"`
				Files []struct {
					Path     string `json:"path"`
					Content  string `json:"content"`
					Encoding string `json:"encoding"`
				} `json:"files"`
				Masked       bool  `json:"masked"`
				FilesLeftOut []any `json:"files_left_out"`
			}
			if err := a.cli.PlainJSONAPI("GET", path, nil, &out); err != nil {
				return err
			}
			if out.Masked {
				fmt.Fprintln(a.stderr, "note: secrets in the release are masked for this key")
			}
			if len(out.FilesLeftOut) > 0 {
				fmt.Fprintf(a.stderr, "note: %d step files were left out\n", len(out.FilesLeftOut))
			}
			if outDir != "" {
				files := make([]releaseFile, 0, len(out.Files))
				for _, f := range out.Files {
					files = append(files, releaseFile{f.Path, f.Content, f.Encoding})
				}
				return writeReleaseDir(outDir, files)
			}
			if outFile == "" || outFile == "-" {
				_, err = fmt.Fprint(a.stdout, out.YAML)
				return err
			}
			return os.WriteFile(outFile, []byte(out.YAML), 0o644)
		},
	}
	export.Flags().StringVarP(&outFile, "out", "O", "", "file to write (default: stdout)")
	export.Flags().StringVar(&outDir, "dir", "", "write the release as a directory into DIR")
	c.AddCommand(export)
	return c
}

// findRelease finds a release by id, version or number.
func (a *app) findRelease(ref string) (id, base string, err error) {
	base, cl, err := a.tenantPath("/pipeline-releases")
	if err != nil {
		return "", "", err
	}
	if uuidRE.MatchString(ref) {
		return ref, base, nil
	}
	var out struct {
		Releases []map[string]any `json:"releases"`
	}
	if err := cl.PlainJSONAPI("GET", base, nil, &out); err != nil {
		return "", "", err
	}
	// "#3" is a number alone; "3" may be either, and naming two releases
	// at once is refused rather than settled by list order.
	number, byNumber := strings.CutPrefix(ref, "#")
	var hits []map[string]any
	for _, r := range out.Releases {
		if (!byNumber && cell(r["version"]) == ref) || cell(r["number"]) == number {
			hits = append(hits, r)
		}
	}
	switch len(hits) {
	case 0:
		return "", "", fmt.Errorf("no release %q", ref)
	case 1:
		return fmt.Sprint(hits[0]["id"]), base, nil
	default:
		return "", "", usagef("%q names release #%s (version %s) and release #%s (version %s): give #N or the id",
			ref, cell(hits[0]["number"]), cell(hits[0]["version"]), cell(hits[1]["number"]), cell(hits[1]["version"]))
	}
}

// environmentBody is an activate or rollback body naming an environment
// by name or id, and the words that say where (" in QA"); with no
// environment, the default one: an empty body. It runs after findRelease,
// which resolved the client and the tenant.
func (a *app) environmentBody(ref string) (map[string]any, string, error) {
	if ref == "" {
		return map[string]any{}, "", nil
	}
	rec, err := findRecord(a.cli, "/tenants/"+a.tenantID+"/environments", "name", ref)
	if err != nil {
		return nil, "", fmt.Errorf("environment %s: %w", ref, err)
	}
	return map[string]any{"environment_id": rec.ID}, " in " + nameOf(rec, "name"), nil
}

type releaseFile struct{ path, content, encoding string }

// releaseDirEntries are what a release directory owns under its root: a
// new export replaces them whole, so a pipeline dropped from the release
// leaves no file behind.
var releaseDirEntries = []string{"release.yaml", "pipelines", "schemas", "api_definitions", "files"}

// writeReleaseDir writes files under dir, replacing the release's own
// entries there and nothing else. dir must be missing, empty or a release
// directory already (it holds release.yaml): a pipelines folder of some
// other directory is not the release's to remove.
func writeReleaseDir(dir string, files []releaseFile) error {
	root, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if err := checkReleaseDir(root); err != nil {
		return err
	}
	for _, f := range files {
		if !releasePath(f.path) {
			return fmt.Errorf("the install sent a file that is not a release file: %s", f.path)
		}
	}
	for _, entry := range releaseDirEntries {
		if err := os.RemoveAll(filepath.Join(root, entry)); err != nil {
			return err
		}
	}
	for _, f := range files {
		data := []byte(f.content)
		if f.encoding == "base64" {
			if data, err = base64.StdEncoding.DecodeString(f.content); err != nil {
				return fmt.Errorf("%s: %w", f.path, err)
			}
		}
		target := filepath.Join(root, filepath.FromSlash(f.path))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// checkReleaseDir refuses a directory that holds a folder a release owns
// (pipelines, schemas, …) but no release.yaml: those folders belong to
// something else, and writing the release would remove them.
func checkReleaseDir(root string) error {
	if _, err := os.Stat(filepath.Join(root, "release.yaml")); err == nil {
		return nil
	}
	for _, entry := range releaseDirEntries[1:] {
		if _, err := os.Lstat(filepath.Join(root, entry)); err == nil {
			return fmt.Errorf("%s holds %s but no release.yaml, so it is not a release directory: export into a new or empty directory", root, entry)
		}
	}
	return nil
}

// releasePath reports whether path, as the install sent it, names one of
// the release's own entries (releaseDirEntries) with no step out of it:
// no empty, "." or ".." segment and no absolute path.
func releasePath(path string) bool {
	segments := strings.Split(path, "/")
	for _, s := range segments {
		if s == "" || s == "." || s == ".." || strings.ContainsRune(s, '\\') {
			return false
		}
	}
	for _, entry := range releaseDirEntries {
		if segments[0] == entry {
			// release.yaml is a file at the top; the rest are folders.
			return (entry == "release.yaml") == (len(segments) == 1)
		}
	}
	return false
}
