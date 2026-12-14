package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// ToolClient calls tools on the Unified.to MCP server through its REST tool API,
// POST /tools/{tool_id}/call. It is used for the workspace operations that only
// the MCP server offers (activating an integration, a connection's MCP URL,
// documentation search and Agent Skills), so the CLI applies exactly the checks
// the MCP server's Core tools do.
type ToolClient struct {
	apiKey    string
	baseURL   string
	userAgent string
	http      *http.Client
}

// NewToolClient creates a client for the MCP server at baseURL.
func NewToolClient(apiKey, baseURL, version string) *ToolClient {
	return &ToolClient{
		apiKey:    apiKey,
		baseURL:   strings.TrimRight(baseURL, "/"),
		userAgent: "UnifiedCLI/" + version,
		http:      &http.Client{},
	}
}

// ToolResult is an MCP tool call result.
type ToolResult struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent,omitempty"`
	IsError           bool            `json:"isError,omitempty"`
}

// Text is the result's first text content.
func (r *ToolResult) Text() string {
	for _, c := range r.Content {
		if c.Type == "text" {
			return c.Text
		}
	}
	return ""
}

// Call calls a tool with the given arguments and returns its result as JSON:
// the structured content when there is one, otherwise the text content.
//
// A tool reports failure either as an isError result or, for some server-side
// tools, as structured content of {"error": true, "message": ...}; both come
// back as an error carrying the tool's message.
func (c *ToolClient) Call(toolID string, args map[string]any) ([]byte, error) {
	if args == nil {
		args = map[string]any{}
	}
	payload, err := json.Marshal(args)
	if err != nil {
		return nil, fmt.Errorf("failed to encode arguments: %w", err)
	}

	u := c.baseURL + "/tools/" + url.PathEscape(toolID) + "/call"
	req, err := http.NewRequest(http.MethodPost, u, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	var result ToolResult
	if err := json.Unmarshal(body, &result); err != nil || (result.Content == nil && result.StructuredContent == nil) {
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(body)))
		}
		return nil, fmt.Errorf("unexpected response from %s: %s", toolID, strings.TrimSpace(string(body)))
	}

	if result.IsError || resp.StatusCode >= 400 {
		msg := strings.TrimPrefix(result.Text(), "Error: ")
		if msg == "" {
			msg = resp.Status
		}
		return nil, fmt.Errorf("%s", msg)
	}

	if len(result.StructuredContent) > 0 {
		var flagged struct {
			Error   any    `json:"error"`
			Message string `json:"message"`
		}
		if json.Unmarshal(result.StructuredContent, &flagged) == nil && flagged.Error == true {
			return nil, fmt.Errorf("%s", flagged.Message)
		}
		return result.StructuredContent, nil
	}
	return []byte(result.Text()), nil
}
