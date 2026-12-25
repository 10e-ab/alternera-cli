package cmd

import (
	"encoding/json"
	"strings"

	"github.com/spf13/cobra"
)

// callCommand reaches every route of the install's API, those no other
// command has included.
func (a *app) callCommand() *cobra.Command {
	var in attrInput
	var outside bool
	c := &cobra.Command{
		Use:   "call METHOD PATH",
		Short: "Call any route of the API",
		Long: `call sends a request to a JSON:API route of the install and prints its
answer: for what no other command does. PATH is below the tenant
(/tasks/search); with --outside it is below the API's root (/trusted-roots).
The install's /docs/reference-json-api lists the routes.

A file (-f) holds what goes under "data": an operation's arguments as they
are, or a record's {type: ..., attributes: {...}}. Arguments of a GET or a
DELETE go in PATH's query.

  alternera call GET '/tasks/search?open=true' -o json
  alternera call POST /tasks/3f0c.../finish -f minutes.yaml`,
		Args: cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			method, path := strings.ToUpper(args[0]), args[1]
			switch method {
			case "GET", "POST", "PATCH", "DELETE":
			default:
				return usagef("METHOD is GET, POST, PATCH or DELETE, not %q", args[0])
			}
			if !strings.HasPrefix(path, "/") {
				return usagef("PATH starts with /, not %q", path)
			}
			var body map[string]any
			if in.file != "" || len(in.values) > 0 || len(in.envs) > 0 {
				read, err := in.read()
				if err != nil {
					return err
				}
				body = read
			} else if method == "POST" || method == "PATCH" {
				body = map[string]any{}
			}
			if outside {
				if _, err := a.client(); err != nil {
					return err
				}
			} else {
				base, _, err := a.tenantPath(path)
				if err != nil {
					return err
				}
				path = base
			}
			var answer json.RawMessage
			if err := a.cli.PlainJSONAPI(method, path, body, &answer); err != nil {
				return err
			}
			if len(answer) == 0 {
				return nil
			}
			var out any
			if err := json.Unmarshal(answer, &out); err != nil {
				return err
			}
			return a.printOne(out)
		},
	}
	in.flags(c)
	c.Flags().BoolVar(&outside, "outside", false, "PATH is below the API's root, not the tenant")
	return c
}
