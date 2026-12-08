package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type tool struct {
	ID            string     `yaml:"id"`
	Name          string     `yaml:"name"`
	Logo          string     `yaml:"logo"`
	ConfigRoot    string     `yaml:"configRoot"`
	AgentProvider string     `yaml:"agentProvider"`
	Credential    credential `yaml:"credential"`
	Capability    capability `yaml:"capability"`
	Catalog       catalog    `yaml:"catalog"`
	Web           web        `yaml:"web"`
	Sandbox       sandbox    `yaml:"sandbox"`
	Const         string     `yaml:"-"`
}

type credential struct {
	Constant        string    `yaml:"constant"`
	EnvironmentKey  string    `yaml:"environmentKey"`
	RuntimeKey      string    `yaml:"runtimeKey"`
	RuntimeConstant string    `yaml:"runtimeConstant"`
	DefaultKind     string    `yaml:"defaultKind"`
	AllowedKinds    []string  `yaml:"allowedKinds"`
	ProviderAliases []string  `yaml:"providerAliases"`
	SecretFilter    []authKey `yaml:"secretFilter"`
}

type authKey struct {
	Key         string `yaml:"key"`
	ServerOrder int    `yaml:"serverOrder"`
	WebOrder    int    `yaml:"webOrder"`
}

type capability struct {
	Order             int        `yaml:"order"`
	Modes             []string   `yaml:"modes"`
	Protocols         []string   `yaml:"protocols"`
	Transport         string     `yaml:"transport"`
	VersionConstraint string     `yaml:"versionConstraint"`
	AdapterState      string     `yaml:"adapterState"`
	Verification      string     `yaml:"verification"`
	RoleNames         []string   `yaml:"roleNames"`
	RouteProfiles     []string   `yaml:"routeProfiles"`
	Evidence          []evidence `yaml:"evidence"`
	PlatformSites     []string   `yaml:"platformSites"`
}

type evidence struct {
	Kind string `yaml:"kind"`
	URL  string `yaml:"url"`
}

type catalog struct {
	Source      string             `yaml:"source" json:"source"`
	DefaultSite string             `yaml:"defaultSite" json:"defaultSite,omitempty"`
	Models      []model            `yaml:"models" json:"models,omitempty"`
	SiteModels  map[string][]model `yaml:"siteModels" json:"siteModels,omitempty"`
}

type model struct {
	ID            string   `yaml:"id" json:"id"`
	Name          string   `yaml:"name" json:"name"`
	Vendor        string   `yaml:"vendor" json:"vendor"`
	Tags          []string `yaml:"tags" json:"tags,omitempty"`
	Aliases       []string `yaml:"aliases" json:"aliases,omitempty"`
	Context       int      `yaml:"context" json:"context,omitempty"`
	Recommended   bool     `yaml:"recommended" json:"recommended,omitempty"`
	Efforts       []string `yaml:"efforts" json:"efforts,omitempty"`
	DefaultEffort string   `yaml:"defaultEffort" json:"defaultEffort,omitempty"`
	ServiceTiers  []string `yaml:"serviceTiers" json:"serviceTiers,omitempty"`
}

type web struct {
	CredentialOrder int    `yaml:"credentialOrder"`
	AuthGuideOrder  int    `yaml:"authGuideOrder"`
	AuthNote        string `yaml:"authNote"`
	Secret          string `yaml:"secret"`
	LaunchHead      string `yaml:"launchHead"`
	ModelArgument   string `yaml:"modelArgument"`
}

type sandbox struct {
	Runtime      string         `yaml:"runtime"`
	Binary       string         `yaml:"binary"`
	Protocol     string         `yaml:"protocol"`
	Process      string         `yaml:"process"`
	AuthKeys     []string       `yaml:"authKeys"`
	Models       []sandboxModel `yaml:"models"`
	Installation installation   `yaml:"installation"`
	ImageLevel   int            `yaml:"imageLevel"`
}

type sandboxModel struct {
	ID        string `yaml:"id"`
	Name      string `yaml:"name"`
	IsDefault bool   `yaml:"isDefault"`
}

type installation struct {
	Method  string `yaml:"method"`
	Package string `yaml:"package"`
	Version string `yaml:"version"`
}

type backend struct{ id, name string }

func readTools(root string) ([]tool, error) {
	backends, err := readBackends(filepath.Join(root, "server/internal/clicatalog/backend.go"))
	if err != nil {
		return nil, err
	}
	directory := filepath.Join(root, "codingtools")
	files, err := os.ReadDir(directory)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]tool)
	for _, file := range files {
		if file.IsDir() || filepath.Ext(file.Name()) != ".yaml" {
			continue
		}
		path := filepath.Join(directory, file.Name())
		item, err := readTool(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		byID[item.ID] = item
	}
	tools := make([]tool, 0, len(backends))
	for _, backend := range backends {
		item, ok := byID[backend.id]
		if !ok {
			return nil, fmt.Errorf("%s has no coding tool description", backend.name)
		}
		item.Const = backend.name
		tools = append(tools, item)
		delete(byID, backend.id)
	}
	for id := range byID {
		return nil, fmt.Errorf("coding tool %q has no Backend constant", id)
	}
	if err := checkOrders(tools); err != nil {
		return nil, err
	}
	if err := checkRepositoryInputs(root, tools); err != nil {
		return nil, err
	}
	return tools, nil
}

func readBackends(path string) ([]backend, error) {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		return nil, err
	}
	var backends []backend
	for _, decl := range file.Decls {
		generic, ok := decl.(*ast.GenDecl)
		if !ok || generic.Tok != token.CONST {
			continue
		}
		for _, spec := range generic.Specs {
			value := spec.(*ast.ValueSpec)
			typ, _ := value.Type.(*ast.Ident)
			if typ == nil || typ.Name != "Backend" {
				continue
			}
			if len(value.Names) != 1 || len(value.Values) != 1 {
				return nil, fmt.Errorf("expected a single Backend constant in %s", path)
			}
			literal, ok := value.Values[0].(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return nil, fmt.Errorf("%s must declare a Backend string literal", value.Names[0])
			}
			id, err := strconv.Unquote(literal.Value)
			if err != nil {
				return nil, err
			}
			if id != "" {
				backends = append(backends, backend{id: id, name: value.Names[0].Name})
			}
		}
	}
	if len(backends) == 0 {
		return nil, fmt.Errorf("%s declares no coding tool Backend constants", path)
	}
	return backends, nil
}

func readTool(path string) (tool, error) {
	var item tool
	b, err := os.ReadFile(path)
	if err != nil {
		return item, err
	}
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(true)
	if err := d.Decode(&item); err != nil {
		return item, err
	}
	var extra any
	if err := d.Decode(&extra); !errors.Is(err, io.EOF) {
		return item, errors.New("expected exactly one YAML document")
	}
	if filepath.Base(path) != item.ID+".yaml" || !toolID.MatchString(item.ID) {
		return item, fmt.Errorf("invalid ID or filename %q", item.ID)
	}
	return item, validateTool(item)
}

var (
	toolID      = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	envName     = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	secretKinds = []string{"api_key", "token", "login_file"}
	modelArgs   = []string{"flag", "sdk", "configuration", "override"}
	webSecrets  = []string{"apiKey", "loginFile"}
)

func validateTool(item tool) error {
	if item.Name == "" || !toolID.MatchString(item.Logo) || !strings.HasPrefix(item.ConfigRoot, "/root/") ||
		item.AgentProvider != item.ID {
		return errors.New("name, logo, /root configuration directory and matching AGENT_PROVIDER are required")
	}
	c := item.Credential
	if !token.IsIdentifier(c.Constant) || !envName.MatchString(c.EnvironmentKey) ||
		(c.RuntimeKey != "" && !envName.MatchString(c.RuntimeKey)) || !slices.Contains(c.AllowedKinds, c.DefaultKind) {
		return errors.New("invalid credential declaration")
	}
	for _, kind := range c.AllowedKinds {
		if !slices.Contains(secretKinds, kind) {
			return fmt.Errorf("invalid secret kind %q", kind)
		}
	}
	cap := item.Capability
	if len(cap.Modes) == 0 || cap.Protocols == nil || cap.Transport == "" || cap.VersionConstraint == "" ||
		cap.AdapterState == "" || cap.Verification == "" || len(cap.Evidence) == 0 {
		return errors.New("missing capability data, ordered protocols or evidence")
	}
	for _, ev := range cap.Evidence {
		if ev.Kind == "" || !strings.HasPrefix(ev.URL, "https://") {
			return fmt.Errorf("invalid evidence %q", ev.URL)
		}
	}
	if item.Web.AuthNote == "" || item.Web.LaunchHead == "" || !slices.Contains(webSecrets, item.Web.Secret) ||
		!slices.Contains(modelArgs, item.Web.ModelArgument) {
		return errors.New("invalid Web projection")
	}
	s := item.Sandbox
	if s.Runtime == "" || s.Protocol == "" || (s.Process != "long-lived" && s.Process != "one-shot") ||
		s.Installation.Method == "" || s.Installation.Package == "" || s.ImageLevel < 1 {
		return errors.New("missing sandbox runtime or installation data")
	}
	return validateCatalog(item.Catalog)
}

func validateCatalog(entry catalog) error {
	if entry.Source == "" {
		return errors.New("model source is required")
	}
	if len(entry.SiteModels) != 0 {
		if len(entry.Models) != 0 || len(entry.SiteModels[entry.DefaultSite]) == 0 {
			return errors.New("per-site model catalogs require an existing default site")
		}
	} else if entry.DefaultSite != "" {
		return errors.New("default site requires per-site models")
	}
	lists := [][]model{entry.Models}
	for _, models := range entry.SiteModels {
		lists = append(lists, models)
	}
	for _, models := range lists {
		seen := make(map[string]bool)
		for _, model := range models {
			if model.ID == "" || model.Name == "" || model.Vendor == "" || seen[model.ID] {
				return fmt.Errorf("empty or duplicate model %q", model.ID)
			}
			seen[model.ID] = true
		}
	}
	return nil
}

func checkOrders(tools []tool) error {
	names := map[string]bool{}
	keys := map[string]bool{}
	for _, item := range tools {
		c := item.Credential
		if names[c.Constant] || keys[c.EnvironmentKey] {
			return fmt.Errorf("%s reuses a workspace credential key or constant", item.ID)
		}
		names[c.Constant], keys[c.EnvironmentKey] = true, true
	}
	for _, order := range []struct {
		label string
		get   func(tool) int
	}{
		{"capabilities", func(t tool) int { return t.Capability.Order }},
		{"credentials", func(t tool) int { return t.Web.CredentialOrder }},
		{"auth guide", func(t tool) int { return t.Web.AuthGuideOrder }},
	} {
		for i, item := range ordered(tools, order.get) {
			if order.get(item) != i+1 {
				return fmt.Errorf("%s: expected unique contiguous %s order %d", item.ID, order.label, i+1)
			}
		}
	}
	return nil
}

func ordered(tools []tool, position func(tool) int) []tool {
	out := slices.Clone(tools)
	slices.SortFunc(out, func(a, b tool) int { return position(a) - position(b) })
	return out
}

func checkRepositoryInputs(root string, tools []tool) error {
	var locales []map[string]string
	for _, lang := range []string{"en", "zh-CN"} {
		data, err := os.ReadFile(filepath.Join(root, "web/src/locales", lang, "pages.json"))
		if err != nil {
			return err
		}
		var locale struct {
			Pages struct {
				AgentStudio struct {
					Env struct{ AuthNotes map[string]string }
				}
			}
		}
		if err := json.Unmarshal(data, &locale); err != nil {
			return fmt.Errorf("%s pages.json: %w", lang, err)
		}
		locales = append(locales, locale.Pages.AgentStudio.Env.AuthNotes)
	}
	level, err := os.ReadFile(filepath.Join(root, "sandbox-gateway/sandbox/IMAGE_LEVEL"))
	if err != nil {
		return err
	}
	for _, item := range tools {
		if _, err := os.Stat(filepath.Join(root, "web/src/assets/provider-logos", item.Logo+".svg")); err != nil {
			return err
		}
		if strings.TrimSpace(string(level)) != strconv.Itoa(item.Sandbox.ImageLevel) {
			return fmt.Errorf("%s does not use the declared sandbox IMAGE_LEVEL", item.ID)
		}
		for _, notes := range locales {
			if notes[item.Web.AuthNote] == "" {
				return fmt.Errorf("%s auth note %q is missing", item.ID, item.Web.AuthNote)
			}
		}
	}
	return compareSandboxLists(root, tools)
}
