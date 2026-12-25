package cmd

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/10e-ab/alternera-cli/internal/client"
)

// toolResource is a kind whose verbs are operations of the install's, not
// plain writes of a record. With `routes` each is a route of the API, below
// the tenant asked for; else it is one of the install's MCP tools
// (client.Tool), which act in the key's own tenant. Records are named by
// `key`; one with no get is found in the list.
type toolResource struct {
	use     string
	aliases []string
	short   string
	long    string
	key     string // the field a record is named by
	columns []string

	// routes are the kind's on the API; the tools below are then unused.
	routes *routes

	list     string // the tool that lists them
	listKey  string // where the list's answer holds the rows
	get      string // the tool that reads one, by idArg; "" finds it in the list
	create   string
	update   string // takes idArg beside the changed fields
	delete   string
	idArg    string // the id argument of get, update and delete
	deleteBy string // delete names the record by this field instead (a store's name)
	// keyArg: the tools take the key under this argument instead (a
	// store's name as store).
	keyArg string

	// noID: they are named by key alone (a store).
	noID bool
	// createOnly are fields the update tool does not take (a system's
	// endpoints), which save leaves out when the record exists.
	createOnly []string
	// createAsUpdate: one save tool does both (a trigger's), told apart by idArg.
	createAsUpdate bool
	// row turns a listed record into the flat row the table and get show.
	row func(map[string]any) map[string]any
	// prepare fills in what the file names by name (a trigger's pipeline).
	prepare func(a *app, attrs map[string]any) error
	// extra adds the commands this resource has beyond the verbs.
	extra func(a *app, r toolResource, c *cobra.Command)
}

// routes are the API routes of a kind below /tenants/:tenant_id. The
// collection at `path` lists its records: as a JSON:API collection, whole and
// with updated_since, or, where the kind has a listKey, as an operation does.
type routes struct {
	path string
	// get is what follows /path/:id to read one whole (/details); "" finds
	// it in the list.
	get string
	// create is POST path, update PATCH path/:id and delete DELETE path/:id.
	create, update, delete bool
	// saves: POST path updates too, told apart by saveArg in the body (a
	// spec's id), or by the key when that is "" (a schema's name).
	saves   bool
	saveArg string
	// byKey: :id in the paths is the key (a schema's name).
	byKey bool
}

func (r toolResource) creates() bool {
	return r.create != "" || r.routes != nil && (r.routes.create || r.routes.saves)
}

func (r toolResource) updates() bool {
	return r.update != "" || r.routes != nil && (r.routes.update || r.routes.saves)
}

func (r toolResource) deletes() bool { return r.delete != "" || r.routes != nil && r.routes.delete }
func (r toolResource) gets() bool    { return r.get != "" || r.routes != nil && r.routes.get != "" }

// sinceable: the list takes updated_since.
func (r toolResource) sinceable() bool { return r.routes != nil && r.listKey == "" }

// client is the one the kind's verbs go through: for routes the tenant is
// in the path, for tools the key has to act in it.
func (r toolResource) client(a *app) (*client.Client, error) {
	if r.routes != nil {
		return a.client()
	}
	return a.toolClient()
}

// at is the path of one record, below the API's root.
func (r toolResource) at(a *app, rec map[string]any) (string, error) {
	ref := cell(rec["id"])
	if r.routes.byKey {
		ref = cell(rec[r.key])
	}
	base, _, err := a.tenantPath(r.routes.path + "/" + url.PathEscape(ref))
	return base, err
}

// read answers one record whole.
func (r toolResource) read(a *app, cl *client.Client, rec map[string]any) (any, error) {
	var out any
	if r.routes == nil {
		err := cl.Tool(r.get, map[string]any{r.idArg: rec["id"]}, &out)
		return out, err
	}
	path, err := r.at(a, rec)
	if err != nil {
		return nil, err
	}
	err = cl.PlainJSONAPI("GET", path+r.routes.get, nil, &out)
	return out, err
}

// put creates one, or updates `existing`.
func (r toolResource) put(a *app, cl *client.Client, existing, attrs map[string]any) error {
	if r.routes == nil {
		if existing == nil {
			return cl.Tool(r.create, attrs, nil)
		}
		attrs[r.idArg] = r.ref(existing)
		return cl.Tool(r.update, attrs, nil)
	}
	if existing != nil && !r.routes.saves {
		path, err := r.at(a, existing)
		if err != nil {
			return err
		}
		return cl.PlainJSONAPI("PATCH", path, attrs, nil)
	}
	if existing != nil {
		if r.routes.saveArg != "" {
			attrs[r.routes.saveArg] = existing["id"]
		} else {
			attrs[r.key] = existing[r.key]
		}
	}
	path, _, err := a.tenantPath(r.routes.path)
	if err != nil {
		return err
	}
	return cl.PlainJSONAPI("POST", path, attrs, nil)
}

func (r toolResource) remove(a *app, cl *client.Client, rec map[string]any) error {
	if r.routes == nil {
		return cl.Tool(r.delete, map[string]any{r.idArg: r.ref(rec)}, nil)
	}
	path, err := r.at(a, rec)
	if err != nil {
		return err
	}
	return cl.PlainJSONAPI("DELETE", path, nil, nil)
}

// noun is one of the kind, as the JSON:API kinds say theirs ("created
// pipeline x"): the first alias is the singular.
func (r toolResource) noun() string {
	if len(r.aliases) > 0 {
		return r.aliases[0]
	}
	return strings.TrimSuffix(r.use, "s")
}

var toolResources = []toolResource{
	{
		use: "auth-profiles", aliases: []string{"auth-profile", "auth"}, short: "Auth profiles: credentials the proxy signs outbound calls with",
		long: `An auth profile holds the credentials a Request step, a trusted
issuer's introspection or a test signs its calls with: OAuth client
credentials or password grant, or a static token. Secrets are write-only:
list and get show them masked.`,
		key: "name", columns: []string{"name", "grant_type", "host_pattern", "port", "enabled"},
		list: "list_auth_profiles", listKey: "auth_profiles", get: "get_auth_profile",
		create: "create_auth_profile", update: "update_auth_profile", delete: "delete_auth_profile",
		idArg: "auth_profile_id",
	},
	{
		use: "issuers", aliases: []string{"issuer", "trusted-issuers"}, short: "Trusted issuers: identity providers whose tokens reverse sites accept",
		key: "name", columns: []string{"name", "kind", "issuer", "audiences", "active"},
		list: "list_trusted_issuers", listKey: "trusted_issuers",
		create: "create_trusted_issuer", update: "update_trusted_issuer", delete: "delete_trusted_issuer",
		idArg: "trusted_issuer_id",
	},
	{
		use: "stores", aliases: []string{"store"}, short: "Pipeline stores and their settings",
		long: `A store is made by the first Store step or Lua store.* call that writes
it; these commands read and change its settings (kind, lifetime, limits,
secret) and its entries. update takes a file of the settings to change;
null puts a limit back to the tenant's default.`,
		key: "name", columns: []string{"name", "kind", "entries", "default_ttl_seconds", "max_entries", "secret", "description"},
		list: "list_stores", listKey: "stores",
		// A store's settings may be saved before anything has written it.
		create: "update_store_config", update: "update_store_config",
		idArg: "store", deleteBy: "name", keyArg: "store", noID: true,
		row: func(r map[string]any) map[string]any {
			out := map[string]any{"name": r["name"]}
			for _, part := range []string{"config", "stats"} {
				if m, ok := r[part].(map[string]any); ok {
					for k, v := range m {
						out[k] = v
					}
				}
			}
			if note, ok := r["note"]; ok {
				out["note"] = note
			}
			return out
		},
		extra: storeCommands,
	},
	{
		use: "triggers", aliases: []string{"trigger", "schedules"}, short: "Pipeline triggers: schedules, continuous runs and queue consumers",
		long: `A trigger runs a pipeline on a cron, an interval, continuously, or once
per message of a source. A file may name the pipeline by "pipeline" (its
name) instead of "pipeline_id", and the client its runs act as by
"client" (its display name) instead of "as_client_id".`,
		key: "name", columns: []string{"name", "mode", "cron", "interval_ms", "enabled", "placement"},
		list: "list_pipeline_triggers", listKey: "triggers", get: "get_pipeline_trigger",
		create: "save_pipeline_trigger", update: "save_pipeline_trigger", delete: "delete_pipeline_trigger",
		idArg: "trigger_id", createAsUpdate: true,
		prepare: pipelineByName,
		extra: func(a *app, r toolResource, c *cobra.Command) {
			c.AddCommand(&cobra.Command{
				Use: "run NAME", Short: "Run a trigger's pipeline once now",
				Args: cobra.ExactArgs(1),
				RunE: func(_ *cobra.Command, args []string) error {
					cl, err := a.toolClient()
					if err != nil {
						return err
					}
					rec, err := r.find(a, cl, args[0])
					if err != nil {
						return err
					}
					var out any
					if err := cl.Tool("run_pipeline_trigger_now", map[string]any{"trigger_id": rec["id"]}, &out); err != nil {
						return err
					}
					return a.printOne(out)
				},
			})
		},
	},
	{
		use: "usage-plans", aliases: []string{"usage-plan"}, short: "Usage plans: how many requests a client may make",
		key: "name", columns: []string{"name", "rate_requests", "rate_per_seconds", "quota_requests", "quota_period"},
		listKey: "usage_plans",
		routes:  &routes{path: "/usage-plans", create: true, update: true, delete: true},
	},
	{
		use: "recipes", aliases: []string{"recipe"}, short: "Pipeline recipes: the tenant's own",
		key: "slug", columns: []string{"slug", "title", "category", "stale", "updated_at"},
		routes: &routes{path: "/recipes", delete: true},
	},
	{
		use: "schemas", aliases: []string{"schema"}, short: "Registry schemas",
		long: `A schema is named by its place in the registry (shop/Order); a file
gives its name, its source (YAML or JSON, as text) and a description.`,
		key: "name", columns: []string{"name", "revision", "updated_at", "description"},
		routes: &routes{path: "/schemas", get: "/document", saves: true, delete: true, byKey: true},
	},
	{
		use: "specs", aliases: []string{"spec"}, short: "Specs: what happens today for each thing that flows between systems",
		long: `A file gives the name, a summary and the headings with their scenarios,
as get prints them. A scenario the file leaves out stays, unless the file
says replace: true.`,
		key: "name", columns: []string{"name", "summary", "changed_at"},
		routes: &routes{path: "/specs", get: "/details?format=json", saves: true, saveArg: "spec", delete: true},
	},
	{
		use: "requests", aliases: []string{"request"}, short: "Requests, with their tasks and conversation",
		long: `A file gives the type (a request type's key), a title and the answers;
update takes title, description, answers and the other fields of a request.`,
		key: "title", columns: []string{"title", "status", "changed_at"},
		routes:     &routes{path: "/requests", get: "/details", create: true, update: true, delete: true},
		createOnly: []string{"type", "spec"},
	},
	{
		use: "tasks", aliases: []string{"task"}, short: "Tasks, of requests and systems and on their own",
		key: "title", columns: []string{"title", "state", "due_on", "priority", "updated_at"},
		routes: &routes{path: "/tasks", create: true, update: true},
	},
	{
		use: "systems", aliases: []string{"system"}, short: "Systems: the external systems the tenant connects",
		key: "key", columns: []string{"key", "name", "kind", "changed_at"},
		routes:     &routes{path: "/systems", get: "/details", create: true, update: true, delete: true},
		createOnly: []string{"endpoints"},
	},
	{
		use: "people", aliases: []string{"person"}, short: "People and teams with a part in the systems",
		key: "name", columns: []string{"name", "kind", "title", "changed_at"},
		routes: &routes{path: "/people", get: "/details", create: true, update: true, delete: true},
	},
}

// toolClient is the client for tool calls, once the install has said the
// key acts in the tenant --tenant (or the context) names: a tool call has
// no tenant argument, so a key bound elsewhere would change another
// tenant's settings.
func (a *app) toolClient() (*client.Client, error) {
	id, err := a.tenant()
	if err != nil {
		return nil, err
	}
	var current struct {
		TenantID   string `json:"tenant_id"`
		TenantName string `json:"tenant_name"`
	}
	if err := a.cli.Tool("get_current_tenant", nil, &current); err != nil {
		return nil, err
	}
	if current.TenantID != id {
		return nil, usagef("this key acts in tenant %q, not the one asked for: sign in for it with `alternera login --for-tenant`",
			current.TenantName)
	}
	return a.cli, nil
}

// listColumns are the table's: the id, for the commands that take one, and
// the kind's own. A store has no id.
func (r toolResource) listColumns() []string {
	if r.noID {
		return r.columns
	}
	return append([]string{"id"}, r.columns...)
}

// rows lists them; q goes with a JSON:API list (updated_since).
func (r toolResource) rows(a *app, cl *client.Client, q url.Values) ([]map[string]any, error) {
	var answer map[string]any
	if r.routes != nil {
		base, _, err := a.tenantPath(r.routes.path)
		if err != nil {
			return nil, err
		}
		if r.listKey != "" {
			if err := cl.PlainJSONAPI("GET", base, nil, &answer); err != nil {
				return nil, err
			}
			return r.rowsOf(answer), nil
		}
		found, err := cl.ListQuery(base, q)
		if err != nil {
			return nil, err
		}
		rows := flatten(found)
		r.sort(rows)
		return rows, nil
	}
	if err := cl.Tool(r.list, nil, &answer); err != nil {
		return nil, err
	}
	return r.rowsOf(answer), nil
}

// rowsOf are the rows an operation's list answered.
func (r toolResource) rowsOf(answer map[string]any) []map[string]any {
	raw, _ := answer[r.listKey].([]any)
	rows := make([]map[string]any, 0, len(raw))
	for _, e := range raw {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		if r.row != nil {
			m = r.row(m)
		}
		rows = append(rows, m)
	}
	r.sort(rows)
	return rows
}

func (r toolResource) sort(rows []map[string]any) {
	sort.SliceStable(rows, func(i, j int) bool { return cell(rows[i][r.key]) < cell(rows[j][r.key]) })
}

// find finds a record by id, else by its key.
func (r toolResource) find(a *app, cl *client.Client, ref string) (map[string]any, error) {
	return r.findBy(a, cl, ref, false)
}

func (r toolResource) findBy(a *app, cl *client.Client, ref string, anyCase bool) (map[string]any, error) {
	rows, err := r.rows(a, cl, nil)
	if err != nil {
		return nil, err
	}
	found := matching(rows, ref, anyCase, func(row map[string]any) []string {
		return []string{cell(row["id"]), cell(row[r.key])}
	})
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return nil, fmt.Errorf("nothing named %q", ref)
	default:
		return nil, fmt.Errorf("%d are named %q; give the id", len(found), ref)
	}
}

// ref is how update and delete name a record to their tool.
func (r toolResource) ref(rec map[string]any) any {
	if r.deleteBy != "" {
		return rec[r.deleteBy]
	}
	return rec["id"]
}

func (a *app) toolResourceCommand(r toolResource) *cobra.Command {
	c := &cobra.Command{Use: r.use, Aliases: r.aliases, Short: r.short, Long: r.long}

	var since sinceFlag
	list := &cobra.Command{
		Use: "list", Aliases: []string{"ls"}, Short: "List them",
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			q, err := since.query()
			if err != nil {
				return err
			}
			cl, err := r.client(a)
			if err != nil {
				return err
			}
			rows, err := r.rows(a, cl, q)
			if err != nil {
				return err
			}
			return a.print(rows, r.listColumns())
		},
	}
	if r.sinceable() {
		since.flag(list)
	}
	c.AddCommand(list)

	c.AddCommand(&cobra.Command{
		Use: "get NAME", Short: "Show one, by name or id",
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cl, err := r.client(a)
			if err != nil {
				return err
			}
			// An id is asked for as it is, with no list to read.
			rec := map[string]any{"id": strings.ToLower(args[0])}
			if !r.gets() || r.routes != nil && r.routes.byKey || !uuidRE.MatchString(args[0]) {
				if rec, err = r.findBy(a, cl, args[0], true); err != nil {
					return err
				}
			}
			if !r.gets() {
				return a.printOne(rec)
			}
			out, err := r.read(a, cl, rec)
			if err != nil {
				return err
			}
			return a.printOne(out)
		},
	})

	write := func(name string, attrs map[string]any) error {
		cl, err := r.client(a)
		if err != nil {
			return err
		}
		if r.prepare != nil {
			if err := r.prepare(a, attrs); err != nil {
				return err
			}
		}
		var existing map[string]any
		if name != "" {
			if existing, err = r.find(a, cl, name); err != nil {
				return err
			}
		}
		// Read before the key moves to keyArg: a store's name is gone from
		// attrs[r.key] after it.
		label := firstNonEmpty(cell(attrs[r.key]), name)
		if r.keyArg != "" {
			if v, ok := attrs[r.key]; ok {
				delete(attrs, r.key)
				attrs[r.keyArg] = v
			}
		}
		if err := r.put(a, cl, existing, attrs); err != nil {
			return err
		}
		verb := "created"
		if existing != nil {
			verb = "updated"
		}
		fmt.Fprintf(a.stderr, "%s %s %s\n", verb, r.noun(), label)
		return nil
	}

	if r.creates() {
		var in attrInput
		create := &cobra.Command{
			Use: "create -f FILE", Short: "Create one from a YAML or JSON file of fields",
			Args: cobra.NoArgs,
			RunE: func(*cobra.Command, []string) error {
				attrs, err := in.read()
				if err != nil {
					return err
				}
				return write("", attrs)
			},
		}
		in.flags(create)
		c.AddCommand(create)
	}

	if r.updates() {
		var in attrInput
		update := &cobra.Command{
			Use: "update NAME -f FILE", Short: "Change the fields a file states",
			Args: cobra.ExactArgs(1),
			RunE: func(_ *cobra.Command, args []string) error {
				attrs, err := in.read()
				if err != nil {
					return err
				}
				return write(args[0], attrs)
			},
		}
		in.flags(update)
		c.AddCommand(update)
	}

	if r.creates() && r.updates() {
		var in attrInput
		save := &cobra.Command{
			Use:   "save -f FILE",
			Short: "Create one, or change the one the file names: safe to run again",
			Args:  cobra.NoArgs,
			RunE: func(*cobra.Command, []string) error {
				attrs, err := in.read()
				if err != nil {
					return err
				}
				name := cell(attrs[r.key])
				if attrs[r.key] == nil {
					return usagef("the file names no %s", r.key)
				}
				cl, err := r.client(a)
				if err != nil {
					return err
				}
				if _, err := r.find(a, cl, name); err != nil {
					if !strings.HasPrefix(err.Error(), "nothing named") {
						return err
					}
					name = ""
				} else {
					for _, field := range r.createOnly {
						delete(attrs, field)
					}
				}
				return write(name, attrs)
			},
		}
		in.flags(save)
		c.AddCommand(save)
	}

	if r.deletes() {
		c.AddCommand(&cobra.Command{
			Use: "delete NAME", Aliases: []string{"rm"}, Short: "Delete one",
			Args: cobra.ExactArgs(1),
			RunE: func(_ *cobra.Command, args []string) error {
				cl, err := r.client(a)
				if err != nil {
					return err
				}
				rec, err := r.find(a, cl, args[0])
				if err != nil {
					return err
				}
				ok, err := a.confirm(fmt.Sprintf("Delete %s %q", r.noun(), cell(rec[r.key])))
				if err != nil || !ok {
					return orAborted(err)
				}
				if err := r.remove(a, cl, rec); err != nil {
					return err
				}
				fmt.Fprintf(a.stderr, "deleted %s %s\n", r.noun(), cell(rec[r.key]))
				return nil
			},
		})
	}

	if k, ok := transferKindOf(r.use); ok {
		a.transferCommands(c, k)
	}
	if r.extra != nil {
		r.extra(a, r, c)
	}
	return c
}

func storeCommands(a *app, r toolResource, c *cobra.Command) {
	var limit int
	keys := &cobra.Command{
		Use: "keys STORE", Short: "List a store's keys on the instance that answers",
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cl, err := a.toolClient()
			if err != nil {
				return err
			}
			var out map[string]any
			if err := cl.Tool("list_store_keys", map[string]any{"store": args[0], "limit": limit}, &out); err != nil {
				return err
			}
			rows := []map[string]any{}
			for _, k := range listOf(out, "keys", "entries") {
				if m, ok := k.(map[string]any); ok {
					rows = append(rows, m)
				} else {
					rows = append(rows, map[string]any{"key": k})
				}
			}
			return a.print(rows, []string{"key", "bytes", "expires_at"})
		},
	}
	keys.Flags().IntVar(&limit, "limit", 100, "at most this many keys")
	c.AddCommand(keys)

	c.AddCommand(&cobra.Command{
		Use: "entry STORE KEY", Short: "Show one entry of a store",
		Args: cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			cl, err := a.toolClient()
			if err != nil {
				return err
			}
			var out any
			if err := cl.Tool("get_store_entry", map[string]any{"store": args[0], "key": args[1]}, &out); err != nil {
				return err
			}
			return a.printOne(out)
		},
	})

	c.AddCommand(&cobra.Command{
		Use: "clear STORE", Short: "Delete every entry of a store",
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cl, err := a.toolClient()
			if err != nil {
				return err
			}
			ok, err := a.confirm(fmt.Sprintf("Delete every entry of store %q", args[0]))
			if err != nil || !ok {
				return orAborted(err)
			}
			if err := cl.Tool("clear_store", map[string]any{"store": args[0]}, nil); err != nil {
				return err
			}
			fmt.Fprintf(a.stderr, "cleared store %s\n", args[0])
			return nil
		},
	})
}

// pipelineByName turns a trigger file's "pipeline" (a name) into
// "pipeline_id" and "client" (a display name) into "as_client_id".
func pipelineByName(a *app, attrs map[string]any) error {
	if _, ok := attrs["as_client"]; ok {
		return usagef(`a trigger file names its client by "client" (its display name) or "as_client_id", not "as_client"`)
	}
	return a.resolveRefs([]nameRef{
		{"pipeline", "/pipelines", "name", ""},
		{"client", "/clients", "display_name", "as_client_id"},
	}, attrs)
}

func listOf(m map[string]any, keys ...string) []any {
	for _, k := range keys {
		if l, ok := m[k].([]any); ok {
			return l
		}
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" && v != "-" {
			return v
		}
	}
	return ""
}
