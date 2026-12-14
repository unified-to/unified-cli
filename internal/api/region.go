package api

import (
	"fmt"
	"sort"
	"strings"
)

// Region is a Unified.to data center. Each one serves only its own workspaces,
// so an API key from one region is "not found" in another.
type Region struct {
	Name   string
	APIURL string // the REST API, e.g. https://api.unified.to
	MCPURL string // the MCP server and its REST tool API
}

// Regions are the data centers the CLI can talk to.
var Regions = map[string]Region{
	"us": {Name: "us", APIURL: "https://api.unified.to", MCPURL: "https://mcp-api.unified.to"},
	"eu": {Name: "eu", APIURL: "https://api-eu.unified.to", MCPURL: "https://mcp-api-eu.unified.to"},
	"au": {Name: "au", APIURL: "https://api-au.unified.to", MCPURL: "https://mcp-api-au.unified.to"},
}

// DefaultRegion is used when no region is given.
const DefaultRegion = "us"

// LookupRegion returns the named region; an empty name is the default region.
func LookupRegion(name string) (Region, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		name = DefaultRegion
	}
	r, ok := Regions[name]
	if !ok {
		return Region{}, fmt.Errorf("unknown region %q (supported: %s)", name, strings.Join(RegionNames(), ", "))
	}
	return r, nil
}

// RegionNames lists the supported region names, sorted.
func RegionNames() []string {
	names := make([]string, 0, len(Regions))
	for name := range Regions {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
