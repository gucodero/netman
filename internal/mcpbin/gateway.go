package mcpbin

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

const gatewayYAML = `# Pin a local copy of each service's netman MCP manifest or OpenAPI document.
# Remove [] and uncomment the list below to add a service.
services: []
#  - name: orders
#    url: ${ORDERS_URL}
#    manifest: contracts/orders/mcp.json
#    prefix: orders
#    include: ["OrdersController*"]
#    exclude: ["OrdersControllerDelete"]
#  - name: shipping
#    url: ${SHIPPING_URL}
#    openapi: contracts/shipping/openapi.json
#    prefix: shipping
#    operations:
#      - {operationId: getShipment, id: shipment.lookup}
`

const gatewayOutput = "mcp_gateway_gen.go"

//go:embed gateway.go.tmpl
var gatewayMain string

//go:embed gateway_tools.go.tmpl
var gatewayTools string

type gatewayEntry struct {
	Name       string       `yaml:"name"`
	URL        string       `yaml:"url"`
	Manifest   string       `yaml:"manifest"`
	OpenAPI    string       `yaml:"openapi"`
	Operations []openAPIPin `yaml:"operations"`
	Prefix     string       `yaml:"prefix"`
	Include    []string     `yaml:"include"`
	Exclude    []string     `yaml:"exclude"`
}

type pinnedService struct {
	Name, URL, Prefix string
	Routes            []descriptor
	OpenAPI           bool `json:",omitempty"`
}

// InitGateway scaffolds a separate module without contacting services.
func InitGateway(cwd, target string) error {
	dir := resolveDir(cwd, target)
	src, err := renderGateway(dir, []byte(gatewayYAML))
	if err != nil {
		return err
	}
	return scaffold(dir, []scaffoldFile{
		{"main.go", []byte(gatewayMain)},
		{"tools.go", []byte(gatewayTools)},
		{"go.mod", []byte("module " + gatewayModule + "\n\ngo 1.26.0\n\nrequire github.com/gucodero/netman " + gatewayVersion() + "\n\ntool github.com/gucodero/netman/cmd/netman\n")},
		{"gateway.yaml", []byte(gatewayYAML)},
		{gatewayOutput, src},
	})
}

const gatewayModule = "example.com/mcp-gateway"

func gatewayVersion() string {
	info, ok := debug.ReadBuildInfo()
	if ok && info.Main.Path == "github.com/gucodero/netman" && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "v0.10.0"
}

func resolveDir(cwd, target string) string {
	if !filepath.IsAbs(target) {
		target = filepath.Join(cwd, target)
	}
	return filepath.Clean(target)
}

// GenerateGateway compiles gateway.yaml and pinned contracts without network access.
func GenerateGateway(cwd, target string, check bool) error {
	dir := resolveDir(cwd, target)
	data, err := os.ReadFile(filepath.Join(dir, "gateway.yaml"))
	if err != nil {
		return err
	}
	src, err := renderGateway(dir, data)
	if err != nil {
		return err
	}
	return writeGenerated(dir, gatewayOutput, "netman mcp gateway generate", src, check)
}

var gatewayPrefix = regexp.MustCompile(`^[a-z0-9_-]+$`)
var gatewayEnv = regexp.MustCompile(`^\$\{[A-Za-z_][A-Za-z0-9_]*\}$`)

func renderGateway(dir string, data []byte) ([]byte, error) {
	var cfg struct {
		Services []gatewayEntry `yaml:"services"`
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("gateway.yaml: %w", err)
	}
	if cfg.Services == nil || decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("gateway.yaml: expected one document with a services list")
	}
	services := make([]pinnedService, 0, len(cfg.Services))
	names := make(map[string]bool)
	prefixes := make(map[string]bool)
	var openAPIGuard string
	digests := fmt.Sprintf("// gateway.yaml SHA-256: %x\n", sha256.Sum256(data))
	var root *os.Root
	for _, entry := range cfg.Services {
		if !namePattern.MatchString(entry.Name) || names[entry.Name] {
			return nil, fmt.Errorf("gateway.yaml: invalid or duplicate service %q", entry.Name)
		}
		names[entry.Name] = true
		if !gatewayPrefix.MatchString(entry.Prefix) {
			return nil, fmt.Errorf("gateway.yaml: service %q: invalid prefix %q", entry.Name, entry.Prefix)
		}
		if prefixes[entry.Prefix] {
			return nil, fmt.Errorf("gateway.yaml: service %q: duplicate prefix %q", entry.Name, entry.Prefix)
		}
		prefixes[entry.Prefix] = true
		if strings.TrimSpace(entry.URL) == "" {
			return nil, fmt.Errorf("gateway.yaml: service %q: url is required", entry.Name)
		}
		if (strings.HasPrefix(strings.TrimSpace(entry.URL), "$") || strings.ContainsAny(entry.URL, "{}")) &&
			!gatewayEnv.MatchString(entry.URL) {
			return nil, fmt.Errorf("gateway.yaml: service %q: invalid url environment reference", entry.Name)
		}
		for _, patterns := range [][]string{entry.Include, entry.Exclude} {
			for _, pattern := range patterns {
				if _, err := path.Match(pattern, ""); err != nil {
					return nil, fmt.Errorf("gateway.yaml: service %q: invalid route id pattern %q", entry.Name, pattern)
				}
			}
		}
		file, kind := entry.Manifest, "Manifest"
		if entry.OpenAPI != "" {
			if file != "" || len(entry.Operations) == 0 {
				return nil, fmt.Errorf("service %q: openapi requires operations and excludes manifest", entry.Name)
			}
			file, kind = entry.OpenAPI, "OpenAPI"
		} else if entry.Operations != nil {
			return nil, fmt.Errorf("service %q: operations require openapi", entry.Name)
		}
		if !filepath.IsLocal(file) {
			return nil, fmt.Errorf("service %q: expected a local contract path", entry.Name)
		}
		if root == nil {
			var err error
			root, err = os.OpenRoot(dir)
			if err != nil {
				return nil, err
			}
			defer root.Close()
		}
		contract, err := readContract(root, file)
		if err != nil {
			return nil, fmt.Errorf("service %q (%s): %w", entry.Name, file, err)
		}
		var routes []descriptor
		if entry.OpenAPI != "" {
			routes, err = importOpenAPI(contract, entry.Operations, entry.Prefix)
			openAPIGuard = "var _ = gatewayOpenAPISupport\n"
		} else {
			routes, err = parseManifest(contract)
		}
		if err != nil {
			return nil, fmt.Errorf("service %q (%s): %w", entry.Name, file, err)
		}
		digests += fmt.Sprintf("// %s SHA-256 (%s): %x\n", kind, entry.Name, sha256.Sum256(contract))
		routes = slices.DeleteFunc(routes, func(r descriptor) bool {
			return (len(entry.Include) != 0 && !matches(entry.Include, r.RouteID)) || matches(entry.Exclude, r.RouteID)
		})
		services = append(services, pinnedService{Name: entry.Name, URL: entry.URL, Prefix: entry.Prefix, Routes: routes, OpenAPI: entry.OpenAPI != ""})
	}
	compiled, err := json.Marshal(services)
	if err != nil {
		return nil, err
	}
	return format.Source(fmt.Appendf(nil, `%s%s
package main

import (
	"encoding/json"

	"github.com/gucodero/netman/mcp"
)

%s
type pinnedService struct {
	Name, URL, Prefix string
	Routes []mcp.Route
	OpenAPI bool
}

func pinnedServices() ([]pinnedService, error) {
	var services []pinnedService
	err := json.Unmarshal([]byte(%q), &services)
	return services, err
}
`, header, digests, openAPIGuard, compiled))
}

func matches(patterns []string, id string) bool {
	for _, pattern := range patterns {
		if match, _ := path.Match(pattern, id); match {
			return true
		}
	}
	return false
}
