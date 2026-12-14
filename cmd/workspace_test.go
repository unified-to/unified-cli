package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// Every REST action's path placeholders are filled by its positional arguments,
// and every action is either a REST route or a tool, never both.
func TestWorkspaceTableIsConsistent(t *testing.T) {
	placeholder := regexp.MustCompile(`\{([a-z_]+)\}`)
	for _, r := range append(append([]wsResource{}, workspaceResources...), helpResources...) {
		seen := map[string]bool{}
		for _, a := range r.Actions {
			where := r.Name + " " + a.Name
			if seen[a.Name] {
				t.Errorf("%s: duplicate action", where)
			}
			seen[a.Name] = true

			if (a.Tool == "") == (a.Path == "") {
				t.Errorf("%s: needs exactly one of Path and Tool", where)
				continue
			}
			if a.Tool != "" {
				if a.Method != "" || a.Body || a.BodyFromArgs != nil {
					t.Errorf("%s: a tool action takes no HTTP method or body", where)
				}
				continue
			}
			if a.Method == "" {
				t.Errorf("%s: REST action without a method", where)
			}
			var inPath []string
			for _, m := range placeholder.FindAllStringSubmatch(a.Path, -1) {
				inPath = append(inPath, m[1])
			}
			args := a.Args
			if a.BodyFromArgs != nil {
				args = nil
			}
			if strings.Join(inPath, ",") != strings.Join(args, ",") {
				t.Errorf("%s: path placeholders %v do not match args %v", where, inPath, args)
			}
			if a.VariadicArgs && a.BodyFromArgs == nil {
				t.Errorf("%s: variadic args only make sense with BodyFromArgs", where)
			}
		}
	}
}

func TestBuildRESTRequest(t *testing.T) {
	a := wsAction{Method: "GET", Path: "/unified/connection/{id}", Args: []string{"id"},
		Params: []wsParam{{Name: "fields"}, {Name: "env"}}}
	fields, env := "id,auth", ""
	path, query, body, err := buildRESTRequest(a, []string{"a/b"}, map[string]*string{"fields": &fields, "env": &env}, "")
	if err != nil {
		t.Fatal(err)
	}
	if path != "/unified/connection/a%2Fb" {
		t.Errorf("path = %q", path)
	}
	if len(query) != 1 || query["fields"] != "id,auth" {
		t.Errorf("query = %v", query)
	}
	if body != nil {
		t.Errorf("body = %q", body)
	}
}

func TestBuildRESTRequestRejectsBadInput(t *testing.T) {
	a := wsAction{Method: "PUT", Path: "/unified/webhook/{id}", Args: []string{"id"}, Body: true}
	if _, _, _, err := buildRESTRequest(a, []string{" "}, nil, `{}`); err == nil {
		t.Error("expected an error for an empty id")
	}
	if _, _, _, err := buildRESTRequest(a, []string{"W1"}, nil, `{nope`); err == nil {
		t.Error("expected an error for invalid JSON")
	}
}

func TestBuildToolArgs(t *testing.T) {
	a := wsAction{Tool: "activate_unified_integration", Args: []string{"integration_type"}, Params: []wsParam{
		{Name: "env"}, {Name: "categories", Kind: wsList}, {Name: "auth_type"},
		{Name: "use_unified_oauth_credentials", Kind: wsBool}, {Name: "hide_sensitive", Kind: wsBool},
	}}
	env, cats, authType := "Production", "crm, hris,", ""
	yes, no := true, false
	got, err := buildToolArgs(a, []string{"hubspot"},
		map[string]*string{"env": &env, "categories": &cats, "auth_type": &authType},
		map[string]*bool{"use_unified_oauth_credentials": &yes, "hide_sensitive": &no},
		func(name string) bool { return name == "use-unified-oauth-credentials" })
	if err != nil {
		t.Fatal(err)
	}
	want := `{"categories":["crm","hris"],"env":"Production","integration_type":"hubspot","use_unified_oauth_credentials":true}`
	if b, _ := json.Marshal(got); string(b) != want {
		t.Errorf("args = %s, want %s", b, want)
	}
}

// runCLI runs the root command with args and returns its stdout.
func runCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetArgs(args)
	defer rootCmd.SetArgs(nil)
	_, err := rootCmd.ExecuteC()
	return out.String(), err
}

func TestWorkspaceRESTCommand(t *testing.T) {
	var got *http.Request
	var gotBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		gotBody, _ = io.ReadAll(r.Body)
		w.Write([]byte(`["Production","Staging"]`))
	}))
	defer server.Close()
	t.Setenv("UNIFIED_API_URL", server.URL)
	t.Setenv("UNIFIED_API_KEY", "test-key")

	out, err := runCLI(t, "workspace", "env", "create", "Staging", "QA")
	if err != nil {
		t.Fatal(err)
	}
	if got.Method != "POST" || got.URL.Path != "/unified/environment" {
		t.Errorf("request = %s %s", got.Method, got.URL.Path)
	}
	if string(gotBody) != `["Staging","QA"]` {
		t.Errorf("body = %s", gotBody)
	}
	if got.Header.Get("Authorization") != "bearer test-key" {
		t.Errorf("auth header = %q", got.Header.Get("Authorization"))
	}
	if out != `["Production","Staging"]` {
		t.Errorf("output = %q", out)
	}

	if _, err := runCLI(t, "ws", "webhook", "list", "--is-healthy", "false", "--connection-id", "C1"); err != nil {
		t.Fatal(err)
	}
	if got.URL.Path != "/unified/webhook" || got.URL.Query().Get("is_healthy") != "false" || got.URL.Query().Get("connection_id") != "C1" {
		t.Errorf("request = %s %s", got.Method, got.URL.String())
	}
}

func TestWorkspaceRequiredParam(t *testing.T) {
	t.Setenv("UNIFIED_API_KEY", "test-key")
	t.Setenv("UNIFIED_API_URL", "http://127.0.0.1:0")
	_, err := runCLI(t, "workspace", "usage", "list", "--gte", "2026-11-01")
	if err == nil || !strings.Contains(err.Error(), "--lte is required") {
		t.Errorf("err = %v", err)
	}
}

func TestWorkspaceToolCommand(t *testing.T) {
	var gotPath string
	var gotArgs map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		json.NewDecoder(r.Body).Decode(&gotArgs)
		if strings.Contains(r.URL.Path, "deactivate") {
			w.Write([]byte(`{"content":[{"type":"text","text":"Error: not an admin"}],"isError":true}`))
			return
		}
		w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"structuredContent":{"activated":true}}`))
	}))
	defer server.Close()
	t.Setenv("UNIFIED_MCP_URL", server.URL)
	t.Setenv("UNIFIED_API_KEY", "test-key")

	out, err := runCLI(t, "workspace", "integration", "activate", "hubspot", "--env", "Production", "--categories", "crm")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/tools/activate_unified_integration/call" {
		t.Errorf("path = %q", gotPath)
	}
	if gotArgs["integration_type"] != "hubspot" || gotArgs["env"] != "Production" {
		t.Errorf("args = %v", gotArgs)
	}
	if out != `{"activated":true}` {
		t.Errorf("output = %q", out)
	}

	_, err = runCLI(t, "workspace", "integration", "deactivate", "hubspot", "--env", "Production")
	if err == nil || err.Error() != "not an admin" {
		t.Errorf("err = %v", err)
	}
}
