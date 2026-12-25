package cmd

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
)

// transferKind is a kind of record that moves between installs one at a
// time: its command gets export and import beside list and get.
type transferKind struct {
	use       string // the command: resources' or toolResources' use
	path      string // under /tenants/:tenant_id, before /:id/export
	selection string // its key in the export selection
	flag      string // its flag on `alternera export`
	noun      string
	ext       string // what one record is exported as
	// groups are what `import` of the kind takes from a file: the record's
	// own group, and those of what travels with it.
	groups []string
	// linked: a record may name pipelines, which --linked brings along; the
	// groups then have them.
	linked bool
}

var transferKinds = []transferKind{
	{use: "pipelines", path: "pipelines", selection: "pipelines", flag: "pipeline", noun: "pipeline", ext: "yaml",
		groups: []string{"pipelines"}, linked: true},
	{use: "tests", path: "tests", selection: "tests", flag: "test", noun: "test", ext: "yaml",
		groups: []string{"tests"}},
	{use: "recipes", path: "recipes", selection: "recipes", flag: "recipe", noun: "recipe", ext: "yaml",
		groups: []string{"recipes"}},
	{use: "schemas", path: "schemas", selection: "schemas", flag: "schema", noun: "schema", ext: "yaml",
		groups: []string{"schemas"}},
	{use: "apis", path: "api-definitions", selection: "api_definitions", flag: "api", noun: "API definition", ext: "yaml",
		groups: []string{"api_definitions"}},
	{use: "specs", path: "specs", selection: "specs", flag: "spec", noun: "spec", ext: "yaml",
		groups: []string{"specs"}},
	{use: "requests", path: "requests", selection: "requests", flag: "request", noun: "request", ext: "zip",
		groups: []string{"request_types", "work", "pipelines"}, linked: true},
	{use: "systems", path: "systems", selection: "systems", flag: "system", noun: "system", ext: "zip",
		groups: []string{"systems", "work"}},
	{use: "people", path: "people", selection: "people", flag: "person", noun: "person", ext: "zip",
		groups: []string{"people", "work"}},
}

func transferKindOf(use string) (transferKind, bool) {
	for _, k := range transferKinds {
		if k.use == use {
			return k, true
		}
	}
	return transferKind{}, false
}

// transferCommands adds export and import to a kind's command.
func (a *app) transferCommands(c *cobra.Command, k transferKind) {
	var outFile string
	var linked bool
	exp := &cobra.Command{
		Use:   "export NAME...",
		Short: "Write one to a file, by name or id; several go in one ZIP archive",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			if len(args) > 1 || linked {
				body := map[string]any{k.selection: args, "linked_pipelines": linked}
				return a.exportSelection(body, outFile, "alternera-"+k.use)
			}
			base, cl, err := a.tenantPath("")
			if err != nil {
				return err
			}
			path := "/api" + base + "/" + k.path + "/" + url.PathEscape(args[0]) + "/export"
			data, err := cl.Do("GET", path, nil, "", "*/*")
			if err != nil {
				return err
			}
			return a.writeExport(data, outFile, fileName(k.flag+"-"+args[0])+"."+k.ext)
		},
	}
	exp.Flags().StringVarP(&outFile, "out", "O", "", fmt.Sprintf("file to write (- for stdout; default: %s-NAME.%s)", k.flag, k.ext))
	if k.linked {
		exp.Flags().BoolVar(&linked, "linked", false, "bring the pipelines it calls or links to, in a ZIP archive")
	}
	c.AddCommand(exp)

	var in importInput
	imp := &cobra.Command{
		Use:   "import FILE",
		Short: "Import what `export` wrote, after showing what it would change",
		Long: fmt.Sprintf(`import takes the file `+"`export`"+` wrote, or any archive, and imports from it
only the groups %s. It previews, asks and applies as
`+"`alternera import`"+` does, which imports everything a file holds.
- reads the file from stdin (with --yes, since there is nowhere to ask).`, strings.Join(k.groups, ", ")),
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			in.only = k.groups
			return a.importFile(args[0], in)
		},
	}
	in.flags(imp)
	c.AddCommand(imp)
}

var notInFileName = regexp.MustCompile(`[^\pL\pN._-]+`)

func fileName(s string) string { return strings.Trim(notInFileName.ReplaceAllString(s, "_"), "_.") }
