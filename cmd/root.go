package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/unified-to/unified-cli/internal/api"
)

var apiKey string
var noValidate bool
var region string

var rootCmd = &cobra.Command{
	Use:   "unified",
	Short: "CLI tool for the Unified.to API",
	Long: `A command-line interface for accessing the Unified.to API.
Perform CRUD operations on any Unified.to object.

Run "unified objects" to browse the objects the API supports and the
operations and list filters available for each one.`,
	// Errors are printed once by Execute; the messages below name the command
	// to run for more detail, which is more use than a wall of usage text.
	SilenceErrors: true,
	SilenceUsage:  true,
}

func Execute() {
	cmd, err := rootCmd.ExecuteC()
	if err == nil {
		return
	}
	fmt.Fprintln(os.Stderr, "Error:", err)
	if cmd != nil {
		fmt.Fprintf(os.Stderr, "Run \"%s --help\" for usage.\n", cmd.CommandPath())
	}
	os.Exit(1)
}

func init() {
	rootCmd.PersistentFlags().StringVarP(&apiKey, "api-key", "k", "", "API key (or set UNIFIED_API_KEY env var)")
	rootCmd.PersistentFlags().StringVar(&region, "region", "", "Data center: "+strings.Join(api.RegionNames(), ", ")+" (or set UNIFIED_REGION; default us)")
	rootCmd.PersistentFlags().BoolVar(&noValidate, "no-validate", false, "Skip the object catalog check and send the request as-is")
}

func getAPIKey() (string, error) {
	if apiKey != "" {
		return apiKey, nil
	}
	if envKey := os.Getenv("UNIFIED_API_KEY"); envKey != "" {
		return envKey, nil
	}
	return "", fmt.Errorf("API key required: use --api-key flag or set UNIFIED_API_KEY environment variable")
}

// getRegion resolves the data center from --region, then UNIFIED_REGION.
// A workspace and its API keys live in one region only.
func getRegion() (api.Region, error) {
	name := region
	if name == "" {
		name = os.Getenv("UNIFIED_REGION")
	}
	return api.LookupRegion(name)
}

// newAPIClient returns a client for the REST API of the selected region.
// UNIFIED_API_URL overrides the URL, e.g. to point at a local API.
func newAPIClient(key string) (*api.Client, error) {
	r, err := getRegion()
	if err != nil {
		return nil, err
	}
	baseURL := r.APIURL
	if override := os.Getenv("UNIFIED_API_URL"); override != "" {
		baseURL = override
	}
	return api.NewClient(key, baseURL, Version), nil
}

// newToolClient returns a client for the MCP server's REST tool API in the
// selected region. UNIFIED_MCP_URL overrides the URL.
func newToolClient(key string) (*api.ToolClient, error) {
	r, err := getRegion()
	if err != nil {
		return nil, err
	}
	baseURL := r.MCPURL
	if override := os.Getenv("UNIFIED_MCP_URL"); override != "" {
		baseURL = override
	}
	return api.NewToolClient(key, baseURL, Version), nil
}
