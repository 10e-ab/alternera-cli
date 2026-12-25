package cmd

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/10e-ab/alternera-cli/internal/archive"
	"github.com/10e-ab/alternera-cli/internal/client"
)

func (a *app) exportCommand() *cobra.Command {
	var outFile string
	var noLinked, noValues, settings bool
	var groups, sections []string
	picks := map[string]*[]string{}
	c := &cobra.Command{
		Use:   "export",
		Short: "Write the tenant's configuration, or chosen records of it, to a ZIP archive",
		Long: `export writes everything the tenant holds to one archive, as Export all in
the web application does: configuration, requests with their tasks and
conversations, specs, systems, people and alerts. Secret variables travel
without their values, clients without their credentials.

With --pipeline, --spec, --request and the like it writes only those records,
each named by its name or id (repeat the flag for more), and --group and
--settings add a whole group of the rest. A chosen pipeline brings the
pipelines it calls, and a chosen request the pipelines it links to;
--no-linked leaves them out.

One record on its own is written by its kind: alternera pipelines export NAME.`,
		Example: `  alternera export -O acme.zip
  alternera export --spec "Sales quotations" --pipeline orders-to-erp --group environments
  alternera export --request 0198c1f2-6f0e-7b1a-9d53-0d8f7a1f0c11 -O request.zip`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			body := map[string]any{}
			for key, refs := range picks {
				if len(*refs) > 0 {
					body[key] = *refs
				}
			}
			if len(groups) > 0 {
				body["groups"] = groups
			}
			switch {
			case settings:
				body["settings"] = true
			case len(sections) > 0:
				body["settings"] = sections
			}
			chosen := len(body) > 0
			if !chosen && (noLinked || noValues) {
				return usagef("--no-linked and --no-variable-values go with chosen records: name some, with --pipeline and the like")
			}
			if noLinked {
				body["linked_pipelines"] = false
			}
			if noValues {
				body["variable_values"] = false
			}

			if chosen {
				return a.exportSelection(body, outFile, "alternera-export")
			}
			base, cl, err := a.tenantPath("")
			if err != nil {
				return err
			}
			data, err := cl.Do("GET", "/api"+base+"/export", nil, "", "*/*") // the :tenant_api pipeline negotiates JSON only
			if err != nil {
				return err
			}
			return a.writeExport(data, outFile, stamped("alternera-export")+".zip")
		},
	}
	c.Flags().StringVarP(&outFile, "out", "O", "", "file to write (- for stdout; default: alternera-export-<time>.zip)")
	for _, k := range transferKinds {
		refs := new([]string)
		picks[k.selection] = refs
		c.Flags().StringArrayVar(refs, k.flag, nil, "export this "+k.noun+", by name or id (repeatable)")
	}
	c.Flags().StringArrayVar(&groups, "group", nil, "export this group whole: environments, variables, clients, … (repeatable; an unknown one lists them)")
	c.Flags().BoolVar(&settings, "settings", false, "export the tenant's settings")
	c.Flags().StringArrayVar(&sections, "settings-section", nil, "export this section of the settings (repeatable; an unknown one lists them)")
	c.Flags().BoolVar(&noLinked, "no-linked", false, "leave out the pipelines the chosen ones call and the requests link to")
	c.Flags().BoolVar(&noValues, "no-variable-values", false, "leave out the values of the plain variables the pipelines need")
	return c
}

// exportSelection writes the archive of what body picks.
func (a *app) exportSelection(body map[string]any, outFile, name string) error {
	base, cl, err := a.tenantPath("")
	if err != nil {
		return err
	}
	in, err := json.Marshal(body)
	if err != nil {
		return err
	}
	data, err := cl.Do("POST", "/api"+base+"/export/selection", bytes.NewReader(in), "application/json", "*/*")
	if err != nil {
		return err
	}
	return a.writeExport(data, outFile, stamped(name)+".zip")
}

func stamped(name string) string { return name + "-" + time.Now().Format("20060102-150405") }

// writeExport writes an export to outFile, - for stdout, or to fallback.
// Only this user may read the file: a request's documents are in it.
func (a *app) writeExport(data []byte, outFile, fallback string) error {
	if outFile == "-" {
		_, err := a.stdout.Write(data)
		return err
	}
	if outFile == "" {
		outFile = fallback
	}
	if err := os.WriteFile(outFile, data, 0o600); err != nil {
		return err
	}
	fmt.Fprintf(a.stderr, "wrote %s (%d bytes)\n", outFile, len(data))
	return nil
}

// importOptions is how an archive is imported.
type importOptions struct {
	mode     string
	dryRun   bool
	secrets  map[string]string
	only     []string        // the groups to import; none: whatever the file holds
	skip     []string        // the groups to leave out
	include  map[string]bool // what only and skip come to (runImport fills it in)
	filename string
	// ask fills in missing secrets on a terminal.
	ask bool
	// quiet applies without showing the preview or asking: the caller
	// showed and confirmed its own plan.
	quiet bool
}

func (a *app) importCommand() *cobra.Command {
	var in importInput
	var listGroups bool
	c := &cobra.Command{
		Use:   "import FILE|DIR",
		Short: "Import an export (an archive or one record's file), or a release directory, into the tenant",
		Long: `import shows what the file would change (the install's own preview),
asks, and applies it. Records are matched by name.

Modes: create_only (default) skips what the tenant has; update_existing
writes what the file states into matching records; overwrite_all replaces
them.

--only and --skip name groups of the file; --groups lists the ones the
install takes.

Secret variables need their values: --secrets FILE of KEY=value lines (a
variable of an environment as env/KEY=value). On a terminal, the CLI asks
for any that are still missing.

A directory is a release directory (releases export --dir): the CLI packs
it and the install imports it as a ready release.`,
		Args: func(cmd *cobra.Command, args []string) error {
			if listGroups {
				return cobra.NoArgs(cmd, args)
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		RunE: func(_ *cobra.Command, args []string) error {
			if listGroups {
				groups, err := a.importGroups()
				if err != nil {
					return err
				}
				rows := make([]map[string]any, len(groups))
				for i, g := range groups {
					rows[i] = map[string]any{"group": g}
				}
				return a.print(rows, []string{"group"})
			}
			return a.importFile(args[0], in)
		},
	}
	in.flags(c)
	c.Flags().BoolVar(&listGroups, "groups", false, "list the groups --only and --skip take, and stop")
	c.Flags().StringSliceVar(&in.only, "only", nil, "import only these groups")
	c.Flags().StringSliceVar(&in.skip, "skip", nil, "leave these groups out")
	return c
}

// importInput is an import command's flags.
type importInput struct {
	mode, secretsFile string
	dryRun            bool
	only, skip        []string
}

func (in *importInput) flags(c *cobra.Command) {
	c.Flags().StringVar(&in.mode, "mode", "create_only", "create_only, update_existing or overwrite_all")
	c.Flags().StringVar(&in.secretsFile, "secrets", "", "file of KEY=value lines for the secret variables")
	c.Flags().BoolVar(&in.dryRun, "dry-run", false, "show the preview and stop")
}

func (a *app) importFile(path string, in importInput) error {
	var data []byte
	var err error
	name := "stdin"
	if path == "-" {
		data, err = io.ReadAll(a.stdin)
	} else {
		name = archiveName(path)
		data, err = archive.ReadFileOrDir(path)
	}
	if err != nil {
		return usagef("reading %s: %v", path, err)
	}
	secrets := map[string]string{}
	if in.secretsFile != "" {
		if secrets, err = readSecrets(in.secretsFile); err != nil {
			return err
		}
	}
	return a.runImport(data, importOptions{
		mode: in.mode, dryRun: in.dryRun, secrets: secrets, only: in.only, skip: in.skip,
		filename: name, ask: true,
	})
}

// importGroups asks the install which groups an import can leave out: a
// list of the CLI's own fell behind it once, and what --skip named was
// imported.
func (a *app) importGroups() ([]string, error) {
	base, cl, err := a.tenantPath("")
	if err != nil {
		return nil, err
	}
	var out struct {
		Data struct {
			Groups []string `json:"groups"`
		} `json:"data"`
	}
	if err := cl.JSON("GET", "/api"+base+"/import/groups", nil, &out); err != nil {
		return nil, err
	}
	return out.Data.Groups, nil
}

// includeFlags is what --only and --skip come to for the install's groups.
func includeFlags(groups, only, skip []string) (map[string]bool, error) {
	known := map[string]bool{}
	for _, g := range groups {
		known[g] = true
	}
	include := map[string]bool{}
	for _, g := range append(append([]string{}, only...), skip...) {
		if !known[g] {
			return nil, usagef("unknown group %q: use %s", g, strings.Join(groups, ", "))
		}
	}
	if len(only) > 0 {
		for _, g := range groups {
			include[g] = false
		}
		for _, g := range only {
			include[g] = true
		}
	}
	for _, g := range skip {
		include[g] = false
	}
	return include, nil
}

// readSecrets reads KEY=value lines; # starts a comment.
func readSecrets(file string) (map[string]string, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, usagef("reading %s: %v", file, err)
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, usagef("%s:%d: expected KEY=value", file, n)
		}
		out[strings.TrimSpace(k)] = v
	}
	return out, sc.Err()
}

type preview struct {
	Valid    bool                      `json:"valid"`
	Errors   []any                     `json:"errors"`
	Warnings []any                     `json:"warnings"`
	Summary  map[string]map[string]any `json:"summary"`
	Changes  []map[string]any          `json:"changes"`
	Secrets  []struct {
		Name     string `json:"name"`
		Stored   bool   `json:"stored"`
		Supplied bool   `json:"supplied"`
	} `json:"secrets"`
	Variables []map[string]any `json:"variables"`
}

// runImport validates the archive, shows the preview, asks and applies.
func (a *app) runImport(data []byte, o importOptions) error {
	base, cl, err := a.tenantPath("")
	if err != nil {
		return err
	}
	if o.filename == "" {
		o.filename = "alternera.zip"
	}
	if o.secrets == nil {
		o.secrets = map[string]string{}
	}

	if len(o.only)+len(o.skip) > 0 {
		groups, err := a.importGroups()
		if err != nil {
			return err
		}
		if o.include, err = includeFlags(groups, o.only, o.skip); err != nil {
			return err
		}
	}

	p, err := a.validate(cl, base, data, o)
	if err != nil {
		return err
	}

	// Ask for the secrets still missing, then preview again with them.
	if o.ask && a.interactive() {
		asked := false
		for _, s := range p.Secrets {
			if !s.Supplied && !s.Stored {
				v, err := a.promptSecret("Value of secret " + s.Name)
				if err != nil {
					return err
				}
				o.secrets[s.Name] = v
				asked = true
			}
		}
		if asked {
			if p, err = a.validate(cl, base, data, o); err != nil {
				return err
			}
		}
	}

	switch {
	case o.quiet && p.Valid:
	case a.output == "json" || a.output == "yaml":
		if err := a.printOne(p); err != nil {
			return err
		}
	default:
		a.showPreview(p)
	}
	if !p.Valid {
		return fmt.Errorf("the install refused the archive")
	}
	if o.dryRun {
		return nil
	}
	if noChanges(p) {
		if !o.quiet {
			fmt.Fprintln(a.stderr, "nothing to change")
		}
		return nil
	}
	if !o.quiet {
		ok, err := a.confirm("Apply these changes")
		if err != nil || !ok {
			return orAborted(err)
		}
	}

	var applied struct {
		Data struct {
			Results map[string]any `json:"results"`
		} `json:"data"`
		Errors []any `json:"errors"`
	}
	err = cl.Upload("/api"+base+"/import/apply", o.filename, data, a.importFields(o), &applied)
	if err != nil {
		for _, e := range applied.Errors {
			fmt.Fprintln(a.stderr, "  -", message(e))
		}
		return err
	}
	if o.quiet {
		return resultErrors(applied.Data.Results, a)
	}
	return a.showResults(applied.Data.Results)
}

// resultErrors reports only what failed.
func resultErrors(results map[string]any, a *app) error {
	failed := 0
	for g, v := range results {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		if errs, ok := m["errors"].([]any); ok {
			for _, e := range errs {
				fmt.Fprintf(a.stderr, "error: %s: %s\n", g, message(e))
			}
		}
		if n, ok := m["failed"].(float64); ok {
			failed += int(n)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d records failed", failed)
	}
	return nil
}

func (a *app) validate(cl *client.Client, base string, data []byte, o importOptions) (preview, error) {
	var out struct {
		Data   preview `json:"data"`
		Errors []any   `json:"errors"`
	}
	err := cl.Upload("/api"+base+"/import/validate", o.filename, data, a.importFields(o), &out)
	var apiErr *client.APIError
	if err != nil {
		// A 422 still answers with the preview, which says why.
		if asAPI(err, &apiErr) && apiErr.Status == 422 && out.Data.Summary != nil {
			return out.Data, nil
		}
		for _, e := range out.Errors {
			fmt.Fprintln(a.stderr, "  -", message(e))
		}
		return out.Data, err
	}
	return out.Data, nil
}

func (a *app) importFields(o importOptions) map[string]string {
	fields := map[string]string{"import_mode": o.mode}
	for g, on := range o.include {
		fields["include_"+g] = fmt.Sprint(on)
	}
	if len(o.secrets) > 0 {
		js, _ := json.Marshal(o.secrets)
		fields["secrets"] = string(js)
	}
	return fields
}

func noChanges(p preview) bool {
	for _, s := range p.Summary {
		for k, v := range s {
			if k == "skip" || k == "unchanged" {
				continue
			}
			if n, ok := v.(float64); ok && n > 0 {
				return false
			}
		}
	}
	return true
}

func (a *app) showPreview(p preview) {
	groups := make([]string, 0, len(p.Summary))
	for g := range p.Summary {
		groups = append(groups, g)
	}
	sort.Strings(groups)
	rows := []map[string]any{}
	for _, g := range groups {
		row := map[string]any{"group": g}
		for k, v := range p.Summary[g] {
			row[k] = v
		}
		if !allZero(row) {
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		fmt.Fprintln(a.stdout, "The archive changes nothing.")
	} else {
		_ = a.print(rows, []string{"group", "create", "update", "skip"})
	}
	for _, c := range p.Changes {
		action := cell(c["action"])
		if action == "skip" || action == "unchanged" || action == "-" {
			continue
		}
		name := c["name"]
		if name == nil {
			name = c["key"]
		}
		fmt.Fprintf(a.stdout, "  %-8s %s %s\n", action, cell(c["resource_type"]), cell(name))
	}
	for _, s := range p.Secrets {
		state := "missing"
		switch {
		case s.Supplied:
			state = "supplied"
		case s.Stored:
			state = "keeps the stored value"
		}
		fmt.Fprintf(a.stdout, "  secret   %s: %s\n", s.Name, state)
	}
	for _, w := range p.Warnings {
		fmt.Fprintln(a.stderr, "warning:", message(w))
	}
	for _, e := range p.Errors {
		fmt.Fprintln(a.stderr, "error:", message(e))
	}
}

func allZero(row map[string]any) bool {
	for k, v := range row {
		if k == "group" {
			continue
		}
		if n, ok := v.(float64); ok && n != 0 {
			return false
		}
	}
	return true
}

func (a *app) showResults(results map[string]any) error {
	if a.output == "json" || a.output == "yaml" {
		return a.printOne(results)
	}
	groups := make([]string, 0, len(results))
	for g := range results {
		groups = append(groups, g)
	}
	sort.Strings(groups)
	rows := []map[string]any{}
	failed := 0
	for _, g := range groups {
		m, ok := results[g].(map[string]any)
		if !ok {
			continue
		}
		row := map[string]any{"group": g}
		for _, k := range []string{"created", "updated", "unchanged", "skipped", "failed"} {
			if v, ok := m[k]; ok {
				row[k] = v
			}
		}
		if n, ok := m["failed"].(float64); ok {
			failed += int(n)
		}
		if !allZero(row) {
			rows = append(rows, row)
		}
		if errs, ok := m["errors"].([]any); ok {
			for _, e := range errs {
				fmt.Fprintf(a.stderr, "error: %s: %s\n", g, message(e))
			}
		}
	}
	if err := a.print(rows, []string{"group", "created", "updated", "unchanged", "skipped", "failed"}); err != nil {
		return err
	}
	if left, ok := results["variables_left"].([]any); ok && len(left) > 0 {
		fmt.Fprintf(a.stderr, "warning: the pipelines still need %d variables: %s\n", len(left), cell(left))
	}
	if failed > 0 {
		return fmt.Errorf("%d records failed", failed)
	}
	return nil
}

// archiveName is the name an import sends: a directory goes packed, as a
// ZIP.
func archiveName(path string) string {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		return filepath.Base(path) + ".zip"
	}
	return filepath.Base(path)
}
