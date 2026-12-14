package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestToolClientCall(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/tools/search_docs/call" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("unexpected auth header %q", r.Header.Get("Authorization"))
		}
		w.Write([]byte(`{"content":[{"type":"text","text":"x"}],"structuredContent":{"assistant_answer":"42"}}`))
	}))
	defer server.Close()

	got, err := NewToolClient("k", server.URL+"/", "1").Call("search_docs", map[string]any{"query": "q"})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"assistant_answer":"42"}` {
		t.Errorf("got %s", got)
	}
}

func TestToolClientErrors(t *testing.T) {
	cases := map[string]struct {
		status int
		body   string
		want   string
	}{
		"isError":          {200, `{"content":[{"type":"text","text":"Error: nope"}],"isError":true}`, "nope"},
		"structured error": {200, `{"content":[{"type":"text","text":"x"}],"structuredContent":{"error":true,"message":"bad id"}}`, "bad id"},
		"http error":       {401, `{"error":"Unauthorized"}`, `401 Unauthorized: {"error":"Unauthorized"}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			}))
			defer server.Close()
			_, err := NewToolClient("k", server.URL, "1").Call("t", nil)
			if err == nil || err.Error() != tc.want {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestLookupRegion(t *testing.T) {
	if r, err := LookupRegion(""); err != nil || r.APIURL != "https://api.unified.to" {
		t.Errorf("default region = %+v, %v", r, err)
	}
	if r, err := LookupRegion("EU"); err != nil || r.MCPURL != "https://mcp-api-eu.unified.to" {
		t.Errorf("eu = %+v, %v", r, err)
	}
	if _, err := LookupRegion("mars"); err == nil {
		t.Error("expected an error for an unknown region")
	}
}
