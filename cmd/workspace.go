package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

// The workspace commands manage the Unified.to workspace itself — its
// connections, integrations, webhooks, environments, API call logs and so on —
// rather than the data behind one connection. They cover what the Core
// Workspace tools of the Unified.to MCP server do.
//
// Most of them call the workspace routes of the REST API, /unified/...; the few
// the MCP server implements itself (activating and deactivating an integration,
// a connection's MCP URL, documentation search, Agent Skills) are called
// through its REST tool API, so they apply exactly the checks the MCP tools do.

// wsParamKind is how a parameter's flag is parsed.
type wsParamKind int

const (
	wsString wsParamKind = iota
	wsBool
	wsList // comma-separated on the command line, an array in a tool call
)

// wsParam is a query parameter (REST) or a tool argument (MCP), exposed as a flag.
// The flag name is the parameter name with underscores as dashes.
type wsParam struct {
	Name     string
	Help     string
	Kind     wsParamKind
	Required bool
}

func (p wsParam) flag() string { return strings.ReplaceAll(p.Name, "_", "-") }

// wsAction is one subcommand of a workspace resource.
type wsAction struct {
	Name  string
	Short string
	// Args are the positional arguments. For a REST action each fills the
	// {placeholder} of the same name in Path; for a tool action each is sent
	// as the tool argument of that name.
	Args []string

	// REST action.
	Method string
	Path   string

	// Tool action: the MCP Core tool to call instead of a REST route.
	Tool string

	Params []wsParam

	// Body is whether the action takes a JSON body through -d; BodyRequired
	// makes it mandatory.
	Body         bool
	BodyRequired bool
	// BodyFromArgs builds the body from the positional arguments instead.
	BodyFromArgs func(args []string) ([]byte, error)
	// VariadicArgs lets the last positional argument repeat (BodyFromArgs only).
	VariadicArgs bool

	Example string
}

// wsResource is a group of actions on one kind of workspace object.
type wsResource struct {
	Name    string
	Aliases []string
	Short   string
	Actions []wsAction
}

// The standard paging and sorting parameters of the workspace list routes.
var (
	wsLimit      = wsParam{Name: "limit", Help: "Max results to return"}
	wsOffset     = wsParam{Name: "offset", Help: "Pagination offset"}
	wsUpdatedGte = wsParam{Name: "updated_gte", Help: "Only return objects updated at or after this ISO-8601 time"}
	wsSort       = wsParam{Name: "sort", Help: "Sort field"}
	wsOrder      = wsParam{Name: "order", Help: "Sort direction (asc/desc)"}
	wsEnv        = wsParam{Name: "env", Help: `Environment: "Production", "Sandbox" or a custom environment name`}
	wsCategories = wsParam{Name: "categories", Help: "Comma-separated categories, e.g. crm,hris"}

	wsPaging = []wsParam{wsLimit, wsOffset, wsUpdatedGte, wsSort, wsOrder}
)

func withPaging(params ...wsParam) []wsParam {
	return append(append([]wsParam{}, wsPaging...), params...)
}

// workspaceResources is the table the workspace commands are built from.
var workspaceResources = []wsResource{
	{
		Name:    "connection",
		Aliases: []string{"connections", "conn"},
		Short:   "Manage the workspace's connections",
		Actions: []wsAction{
			{Name: "list", Short: "List connections", Method: "GET", Path: "/unified/connection",
				Params: withPaging(
					wsParam{Name: "external_xref", Help: "Only connections with this external reference (your end user's ID)"},
					wsCategories, wsEnv,
					wsParam{Name: "fields", Help: "Comma-separated fields to return; leave out auth to omit credentials"},
				),
				Example: "unified workspace connection list --categories crm --env Production"},
			{Name: "get", Short: "Retrieve a connection", Method: "GET", Path: "/unified/connection/{id}", Args: []string{"id"},
				Params: []wsParam{{Name: "fields", Help: "Comma-separated fields to return; leave out auth to omit credentials"}}},
			{Name: "create", Short: "Create a connection from existing credentials", Method: "POST", Path: "/unified/connection",
				Body: true, BodyRequired: true,
				Example: "unified workspace connection create -d @connection.json"},
			{Name: "update", Short: "Update a connection", Method: "PUT", Path: "/unified/connection/{id}", Args: []string{"id"},
				Body: true, BodyRequired: true,
				Example: `unified workspace connection update CONN_ID -d '{"is_paused":true}'`},
			{Name: "remove", Short: "Remove a connection", Method: "DELETE", Path: "/unified/connection/{id}", Args: []string{"id"}},
			{Name: "reauth", Short: "Create a single-use token to re-authorize a connection in place", Method: "POST",
				Path: "/unified/connection/{id}/reauth", Args: []string{"id"}},
			{Name: "mcp-url", Short: "Get a short-lived MCP server URL scoped to one connection", Tool: "get_unified_connection_mcp_url",
				Args: []string{"connection_id"},
				Params: []wsParam{
					{Name: "permissions", Help: "Comma-separated permission scopes to limit the tools, e.g. crm_contact_read,crm_company_read"},
					{Name: "tools", Help: "Comma-separated tool IDs or wildcard patterns to limit the tools, e.g. 'list_*,*invoices*'"},
					{Name: "aliases", Help: "Description aliases, 'key:alt1,alt2;key2:alt3'"},
					{Name: "defer_tools", Help: "Defer tool loading: 'all' or comma-separated tool IDs"},
					{Name: "hide_sensitive", Help: "Strip PII and other sensitive fields from tool responses", Kind: wsBool},
					{Name: "include_external_tools", Help: "Also expose the vendor's raw passthrough endpoints as tools", Kind: wsBool},
					{Name: "disable_events", Help: "Do not offer MCP Events for this connection", Kind: wsBool},
				}},
		},
	},
	{
		Name:    "integration",
		Aliases: []string{"integrations"},
		Short:   "Browse integrations and activate them in the workspace",
		Actions: []wsAction{
			{Name: "list", Short: "List the integrations Unified.to supports", Method: "GET", Path: "/unified/integration",
				Params: []wsParam{
					wsLimit, wsOffset, wsUpdatedGte, wsCategories,
					{Name: "summary", Help: "Return a summary only (true/false)"},
					{Name: "active", Help: "Only integrations active in the workspace (true/false)"},
					wsEnv,
					{Name: "type", Help: "Only this integration type"},
					{Name: "types", Help: "Comma-separated integration types"},
					{Name: "object_types", Help: "Comma-separated objects to describe, e.g. crm_contact"},
				},
				Example: "unified workspace integration list --types hubspot,salesforce --object-types crm_contact"},
			{Name: "activate", Short: "Activate an integration in an environment, or change its settings", Tool: "activate_unified_integration",
				Args: []string{"integration_type"},
				Params: []wsParam{
					{Name: "env", Help: `Environment to activate it in: "Production", "Sandbox" or a custom environment name`, Required: true},
					{Name: "categories", Help: "Comma-separated categories to enable (default on first activation: all it supports)", Kind: wsList},
					{Name: "permissions", Help: "Comma-separated permissions to request, e.g. crm_contact_read", Kind: wsList},
					{Name: "auth_type", Help: "Force one authentication method when the integration supports several"},
					{Name: "use_unified_oauth_credentials", Help: "Use Unified.to's OAuth 2 credentials instead of your own", Kind: wsBool},
				},
				Example: "unified workspace integration activate hubspot --env Production --categories crm"},
			{Name: "deactivate", Short: "Deactivate an integration in an environment", Tool: "deactivate_unified_integration",
				Args:   []string{"integration_type"},
				Params: []wsParam{{Name: "env", Help: `Environment to deactivate it in: "Production", "Sandbox" or a custom environment name`, Required: true}}},
		},
	},
	{
		Name:    "workspaceintegration",
		Aliases: []string{"workspaceintegrations", "wsi"},
		Short:   "Read the workspace's integration settings",
		Actions: []wsAction{
			{Name: "list", Short: "List the workspace's integration settings", Method: "GET", Path: "/unified/workspaceintegration",
				Params: withPaging(wsEnv, wsParam{Name: "integration_type", Help: "Only this integration type"}, wsCategories)},
			{Name: "get", Short: "Retrieve one integration's settings", Method: "GET", Path: "/unified/workspaceintegration/{id}", Args: []string{"id"}},
		},
	},
	{
		Name:    "webhook",
		Aliases: []string{"webhooks"},
		Short:   "Manage webhook subscriptions",
		Actions: []wsAction{
			{Name: "list", Short: "List webhooks", Method: "GET", Path: "/unified/webhook",
				Params: withPaging(
					wsParam{Name: "object", Help: "Only webhooks on this object, e.g. crm_contact"},
					wsParam{Name: "integration_type", Help: "Only webhooks on this integration"},
					wsParam{Name: "connection_id", Help: "Only webhooks on this connection"},
					wsParam{Name: "created_lte", Help: "Only webhooks created at or before this ISO-8601 time"},
					wsEnv,
					wsParam{Name: "is_healthy", Help: "Only healthy (true) or unhealthy (false) webhooks"},
				)},
			{Name: "get", Short: "Retrieve a webhook", Method: "GET", Path: "/unified/webhook/{id}", Args: []string{"id"}},
			{Name: "create", Short: "Create a webhook subscription", Method: "POST", Path: "/unified/webhook",
				Body: true, BodyRequired: true,
				Params:  []wsParam{{Name: "include_all", Help: "Send all existing objects when the webhook is created (true/false)"}},
				Example: `unified workspace webhook create -d '{"connection_id":"CONN_ID","object_type":"crm_contact","event":"updated","hook_url":"https://example.com/hook"}'`},
			{Name: "update", Short: "Update a webhook subscription", Method: "PUT", Path: "/unified/webhook/{id}", Args: []string{"id"},
				Body: true, BodyRequired: true},
			{Name: "remove", Short: "Remove a webhook subscription", Method: "DELETE", Path: "/unified/webhook/{id}", Args: []string{"id"}},
			{Name: "trigger", Short: "Trigger a webhook now", Method: "PUT", Path: "/unified/webhook/{id}/trigger", Args: []string{"id"}},
			{Name: "resume", Short: "Resume a paused or unhealthy webhook", Method: "PUT", Path: "/unified/webhook/{id}/resume", Args: []string{"id"}},
		},
	},
	{
		Name:    "environment",
		Aliases: []string{"environments", "env"},
		Short:   "Manage the workspace's environments",
		Actions: []wsAction{
			{Name: "list", Short: "List environments", Method: "GET", Path: "/unified/environment"},
			{Name: "create", Short: "Create one or more environments", Method: "POST", Path: "/unified/environment",
				Args: []string{"name"}, VariadicArgs: true,
				BodyFromArgs: func(args []string) ([]byte, error) { return json.Marshal(args) },
				Example:      "unified workspace environment create Staging"},
			{Name: "remove", Short: "Remove an environment", Method: "DELETE", Path: "/unified/environment/{env}", Args: []string{"env"}},
		},
	},
	{
		Name:    "apicall",
		Aliases: []string{"apicalls", "logs"},
		Short:   "Read the workspace's API call logs",
		Actions: []wsAction{
			{Name: "list", Short: "List API calls", Method: "GET", Path: "/unified/apicall",
				Params: withPaging(
					wsParam{Name: "external_xref", Help: "Only calls for connections with this external reference"},
					wsParam{Name: "integration_type", Help: "Only calls to this integration"},
					wsParam{Name: "error", Help: "Only failed (true) or successful (false) calls"},
					wsParam{Name: "connection_id", Help: "Only calls on this connection"},
					wsEnv,
					wsParam{Name: "webhook_id", Help: "Only calls made for this webhook"},
					wsParam{Name: "type", Help: "Only calls of this type: login, webhook, inbound or mcp"},
					wsParam{Name: "is_billable", Help: "Only billable (true) or non-billable (false) calls"},
				),
				Example: "unified workspace apicall list --error true --limit 20"},
			{Name: "get", Short: "Retrieve an API call", Method: "GET", Path: "/unified/apicall/{id}", Args: []string{"id"}},
		},
	},
	{
		Name:    "usage",
		Aliases: []string{"apicallusage"},
		Short:   "Read API call usage",
		Actions: []wsAction{
			{Name: "list", Short: "Count API calls over a time range", Method: "GET", Path: "/unified/apicallusage",
				Params: []wsParam{
					{Name: "gte", Help: "Start of the range (ISO-8601)", Required: true},
					{Name: "lte", Help: "End of the range (ISO-8601)", Required: true},
					wsEnv,
					{Name: "group_by", Help: "Comma-separated groupings: environment (default), day"},
				},
				Example: "unified workspace usage list --gte 2026-11-01 --lte 2026-12-01"},
		},
	},
	{
		Name:    "issue",
		Aliases: []string{"issues"},
		Short:   "Read the support issues raised by the workspace",
		Actions: []wsAction{
			{Name: "list", Short: "List issues", Method: "GET", Path: "/unified/issue", Params: withPaging()},
			{Name: "get", Short: "Retrieve an issue", Method: "GET", Path: "/unified/issue/{id}", Args: []string{"id"}},
		},
	},
	{
		Name:    "notification",
		Aliases: []string{"notifications"},
		Short:   "Read the workspace's notifications",
		Actions: []wsAction{
			{Name: "list", Short: "List notifications", Method: "GET", Path: "/unified/notification", Params: withPaging()},
		},
	},
	{
		Name:    "person",
		Aliases: []string{"people"},
		Short:   "Find and remove end-user personal data held by Unified.to",
		Actions: []wsAction{
			{Name: "list", Short: "Find people by email or name", Method: "GET", Path: "/unified/person",
				Params: []wsParam{{Name: "query", Help: "Email address or name to search for", Required: true}}},
			{Name: "get", Short: "Retrieve a person", Method: "GET", Path: "/unified/person/{id}", Args: []string{"id"}},
			{Name: "remove", Short: "Remove the personal data matching a query", Method: "DELETE", Path: "/unified/person",
				Params: []wsParam{{Name: "query", Help: "Email address or name whose data to remove", Required: true}}},
		},
	},
	{
		Name:    "secretsmanager",
		Aliases: []string{"secretsmanagers", "secrets"},
		Short:   "Manage the workspace's external secrets managers",
		Actions: []wsAction{
			{Name: "list", Short: "List secrets managers", Method: "GET", Path: "/unified/secretsmanager", Params: withPaging()},
			{Name: "get", Short: "Retrieve a secrets manager", Method: "GET", Path: "/unified/secretsmanager/{id}", Args: []string{"id"}},
			{Name: "create", Short: "Create a secrets manager", Method: "POST", Path: "/unified/secretsmanager", Body: true, BodyRequired: true},
			{Name: "update", Short: "Update a secrets manager", Method: "PUT", Path: "/unified/secretsmanager/{id}", Args: []string{"id"},
				Body: true, BodyRequired: true},
			{Name: "remove", Short: "Remove a secrets manager", Method: "DELETE", Path: "/unified/secretsmanager/{id}", Args: []string{"id"}},
			{Name: "instructions", Short: "Show how to set up each supported secrets manager", Method: "GET", Path: "/unified/secretsmanager/instructions"},
			{Name: "secrets", Short: "List the secrets a secrets manager holds", Method: "GET", Path: "/unified/secretsmanager/secrets",
				Params: []wsParam{
					{Name: "secretsmanager_id", Help: "The secrets manager to list", Required: true},
					{Name: "query", Help: "Only secrets whose name contains this text"},
					wsLimit, wsOffset,
				}},
		},
	},
}

// helpResources are the Core tools that are not about the workspace itself;
// they get top-level commands.
var helpResources = []wsResource{
	{
		Name:  "docs",
		Short: "Search the Unified.to documentation",
		Actions: []wsAction{
			{Name: "search", Short: "Answer a question from the Unified.to API and MCP documentation", Tool: "search_docs",
				Args: []string{"query"}, Example: `unified docs search "how do I paginate crm contacts?"`},
		},
	},
	{
		Name:    "skills",
		Aliases: []string{"skill"},
		Short:   "Browse the Unified.to Agent Skills",
		Actions: []wsAction{
			{Name: "list", Short: "List the Agent Skills", Tool: "list_unified_skills",
				Params: []wsParam{{Name: "query", Help: "Only skills whose name or description contains this text"}}},
			{Name: "get", Short: "Show one Agent Skill's instructions", Tool: "get_unified_skill", Args: []string{"name"},
				Example: "unified skills get unified-crm"},
		},
	},
}

var workspaceCmd = &cobra.Command{
	Use:     "workspace",
	Aliases: []string{"ws"},
	Short:   "Manage the workspace: connections, integrations, webhooks, environments and logs",
	Long: `Manage the Unified.to workspace your API key belongs to: its connections,
integrations, webhooks, environments, API call logs, usage, issues,
notifications, personal-data requests and secrets managers.

A workspace and its keys live in one data center; pass --region (or set
UNIFIED_REGION) for a workspace outside the US.

Examples:
  unified workspace connection list --categories crm
  unified workspace integration activate hubspot --env Production
  unified workspace webhook list --is-healthy false
  unified workspace apicall list --error true --limit 20`,
}

func init() {
	for _, r := range workspaceResources {
		workspaceCmd.AddCommand(newResourceCmd(r))
	}
	rootCmd.AddCommand(workspaceCmd)
	for _, r := range helpResources {
		rootCmd.AddCommand(newResourceCmd(r))
	}
}

func newResourceCmd(r wsResource) *cobra.Command {
	cmd := &cobra.Command{
		Use:     r.Name,
		Aliases: r.Aliases,
		Short:   r.Short,
	}
	for _, a := range r.Actions {
		cmd.AddCommand(newActionCmd(a))
	}
	return cmd
}

func newActionCmd(a wsAction) *cobra.Command {
	use := a.Name
	for _, arg := range a.Args {
		use += " <" + arg + ">"
	}
	if a.VariadicArgs {
		use += "..."
	}

	var data string
	values := map[string]*string{}
	bools := map[string]*bool{}

	cmd := &cobra.Command{
		Use:     use,
		Short:   a.Short,
		Example: indent(a.Example),
		Args:    actionArgs(a),
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, p := range a.Params {
				if p.Required && p.Kind != wsBool && *values[p.Name] == "" {
					return fmt.Errorf("--%s is required", p.flag())
				}
			}
			key, err := getAPIKey()
			if err != nil {
				return err
			}
			if a.Tool != "" {
				return runToolAction(cmd.OutOrStdout(), key, a, args, values, bools, cmd)
			}
			return runRESTAction(cmd.OutOrStdout(), key, a, args, values, data)
		},
	}

	if a.Body {
		help := "JSON data (inline or @file.json)"
		if a.BodyRequired {
			help += " (required)"
		}
		cmd.Flags().StringVarP(&data, "data", "d", "", help)
		if a.BodyRequired {
			cmd.MarkFlagRequired("data")
		}
	}
	for _, p := range a.Params {
		help := p.Help
		if p.Required {
			help += " (required)"
		}
		if p.Kind == wsBool {
			bools[p.Name] = cmd.Flags().Bool(p.flag(), false, help)
			continue
		}
		values[p.Name] = cmd.Flags().String(p.flag(), "", help)
	}
	return cmd
}

func actionArgs(a wsAction) cobra.PositionalArgs {
	if a.VariadicArgs {
		return cobra.MinimumNArgs(len(a.Args))
	}
	return cobra.ExactArgs(len(a.Args))
}

// buildRESTRequest works out the path, query and body of a REST action.
func buildRESTRequest(a wsAction, args []string, values map[string]*string, data string) (path string, query map[string]string, body []byte, err error) {
	path = a.Path
	for i, name := range a.Args {
		if i >= len(args) {
			break
		}
		if strings.TrimSpace(args[i]) == "" {
			return "", nil, nil, fmt.Errorf("<%s> must not be empty", name)
		}
		path = strings.Replace(path, "{"+name+"}", url.PathEscape(args[i]), 1)
	}

	query = map[string]string{}
	for _, p := range a.Params {
		if v := values[p.Name]; v != nil && *v != "" {
			query[p.Name] = *v
		}
	}

	switch {
	case a.BodyFromArgs != nil:
		body, err = a.BodyFromArgs(args)
	case data != "":
		if body, err = readData(data); err == nil && !json.Valid(body) {
			err = errors.New("--data is not valid JSON")
		}
	}
	return path, query, body, err
}

func runRESTAction(out io.Writer, key string, a wsAction, args []string, values map[string]*string, data string) error {
	path, query, body, err := buildRESTRequest(a, args, values, data)
	if err != nil {
		return err
	}
	client, err := newAPIClient(key)
	if err != nil {
		return err
	}
	resp, status, err := client.DoPath(a.Method, path, body, query)
	if err != nil {
		return err
	}
	if status >= 400 {
		fmt.Fprintln(os.Stderr, string(resp))
		os.Exit(1)
	}
	if len(resp) > 0 {
		fmt.Fprint(out, string(resp))
	}
	return nil
}

// buildToolArgs works out the arguments of a tool action.
func buildToolArgs(a wsAction, args []string, values map[string]*string, bools map[string]*bool, changed func(string) bool) (map[string]any, error) {
	toolArgs := map[string]any{}
	for i, name := range a.Args {
		if i < len(args) {
			if strings.TrimSpace(args[i]) == "" {
				return nil, fmt.Errorf("<%s> must not be empty", name)
			}
			toolArgs[name] = args[i]
		}
	}
	for _, p := range a.Params {
		switch p.Kind {
		case wsBool:
			// Sent only when given, so the tool's own default applies otherwise.
			if changed(p.flag()) {
				toolArgs[p.Name] = *bools[p.Name]
			}
		case wsList:
			if v := *values[p.Name]; v != "" {
				var list []string
				for _, item := range strings.Split(v, ",") {
					if item = strings.TrimSpace(item); item != "" {
						list = append(list, item)
					}
				}
				toolArgs[p.Name] = list
			}
		default:
			if v := *values[p.Name]; v != "" {
				toolArgs[p.Name] = v
			}
		}
	}
	return toolArgs, nil
}

func runToolAction(out io.Writer, key string, a wsAction, args []string, values map[string]*string, bools map[string]*bool, cmd *cobra.Command) error {
	toolArgs, err := buildToolArgs(a, args, values, bools, func(name string) bool { return cmd.Flags().Changed(name) })
	if err != nil {
		return err
	}
	client, err := newToolClient(key)
	if err != nil {
		return err
	}
	result, err := client.Call(a.Tool, toolArgs)
	if err != nil {
		return err
	}
	fmt.Fprint(out, string(result))
	return nil
}

func indent(example string) string {
	if example == "" {
		return ""
	}
	return "  " + strings.ReplaceAll(example, "\n", "\n  ")
}
