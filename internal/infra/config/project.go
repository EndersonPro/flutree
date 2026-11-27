package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/EndersonPro/flutree/internal/domain"
)

const projectConfigVersion = 1

// ProjectLoader reads the per-project .flutree.yaml of a repository.
type ProjectLoader struct{}

// branchPlaceholder matches every {placeholder} of a branch template.
var branchPlaceholder = regexp.MustCompile(`\{[^{}]*\}`)

// LoadProjectConfig reads <repoRoot>/.flutree.yaml. It returns (nil, nil) when
// the repository has no such file. Unknown keys become warnings; an invalid
// value is an input error that names the file and the key.
func (ProjectLoader) LoadProjectConfig(repoRoot string) (*domain.ProjectConfig, error) {
	path := filepath.Join(repoRoot, domain.ProjectConfigFileName)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, domain.NewError(domain.CategoryPersistence, 5, "Failed to read "+path+".", path, err)
	}
	return parseProjectConfig(path, raw)
}

type projectParser struct {
	path string
	cfg  *domain.ProjectConfig
}

func (p *projectParser) invalid(key, hint string) error {
	return domain.NewError(domain.CategoryInput, 2,
		fmt.Sprintf("Invalid value for '%s' in %s.", key, p.path), hint, nil)
}

func (p *projectParser) warnUnknown(key string) {
	p.cfg.Warnings = append(p.cfg.Warnings, fmt.Sprintf("Unknown key '%s' in %s (ignored).", key, p.path))
}

func parseProjectConfig(path string, raw []byte) (*domain.ProjectConfig, error) {
	cfg := &domain.ProjectConfig{Path: path, Version: projectConfigVersion}
	p := &projectParser{path: path, cfg: cfg}

	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, domain.NewError(domain.CategoryInput, 2, "Failed to parse "+path+".", err.Error(), err)
	}
	if doc.Kind == 0 || len(doc.Content) == 0 {
		return cfg, nil // empty file
	}
	root := doc.Content[0]
	if root.Kind == yaml.ScalarNode && root.Tag == "!!null" {
		return cfg, nil
	}
	if root.Kind != yaml.MappingNode {
		return nil, domain.NewError(domain.CategoryInput, 2, "Invalid "+path+": the top level must be a mapping of keys.", "See the .flutree.yaml example in the README.", nil)
	}

	seen := map[string]bool{}
	for i := 0; i+1 < len(root.Content); i += 2 {
		key, val := root.Content[i].Value, root.Content[i+1]
		if seen[key] {
			return nil, p.invalid(key, "The key appears more than once.")
		}
		seen[key] = true
		if err := p.apply(key, val); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}

func (p *projectParser) apply(key string, val *yaml.Node) error {
	switch key {
	case "version":
		var v int
		if err := val.Decode(&v); err != nil || v != projectConfigVersion {
			return p.invalid("version", fmt.Sprintf("Supported version: %d.", projectConfigVersion))
		}
		p.cfg.Version = v
	case "packages":
		list, err := p.stringList("packages", val)
		if err != nil {
			return err
		}
		p.cfg.Packages = list
	case "base_branch":
		s, err := p.str("base_branch", val)
		if err != nil {
			return err
		}
		p.cfg.BaseBranch = s
	case "package_base":
		m, err := p.stringMap("package_base", val)
		if err != nil {
			return err
		}
		p.cfg.PackageBase = m
	case "sdk":
		return p.section("sdk", val, map[string]func(*yaml.Node) error{
			"manager": func(n *yaml.Node) error {
				s, err := p.str("sdk.manager", n)
				if err != nil {
					return err
				}
				switch m := domain.SDKManager(strings.ToLower(s)); m {
				case domain.SDKManagerAuto, domain.SDKManagerFVM, domain.SDKManagerPuro, domain.SDKManagerNone:
					p.cfg.SDKManager = m
					return nil
				}
				return p.invalid("sdk.manager", "Use auto, fvm, puro or none.")
			},
		})
	case "sync":
		return p.section("sync", val, map[string]func(*yaml.Node) error{
			"update_local_base": func(n *yaml.Node) error {
				s, err := p.str("sync.update_local_base", n)
				if err != nil {
					return err
				}
				switch v := strings.ToLower(s); v {
				case domain.LocalBasePolicyAsk, domain.LocalBasePolicyAll, domain.LocalBasePolicyNone:
					p.cfg.UpdateLocalBase = v
					return nil
				}
				return p.invalid("sync.update_local_base", "Use ask, always or never.")
			},
		})
	case "branch_template":
		s, err := p.str("branch_template", val)
		if err != nil {
			return err
		}
		if err := validateBranchTemplate(s); err != nil {
			return p.invalid("branch_template", err.Error())
		}
		p.cfg.BranchTemplate = s
	case "copy_root_files":
		list, err := p.stringList("copy_root_files", val)
		if err != nil {
			return err
		}
		p.cfg.CopyRootFiles = list
	case "link_remote":
		// Reserved for a later release: the type is validated, the value ignored.
		if val.Kind != yaml.MappingNode && val.Kind != yaml.SequenceNode {
			return p.invalid("link_remote", "Reserved key: use a mapping or a list.")
		}
		p.cfg.HasLinkRemote = true
	default:
		p.warnUnknown(key)
	}
	return nil
}

// validateBranchTemplate requires the {name} placeholder (otherwise every
// workspace would get the same branch) and rejects any other placeholder.
func validateBranchTemplate(tmpl string) error {
	if strings.TrimSpace(tmpl) == "" {
		return errors.New("The template cannot be empty.")
	}
	hasName := false
	for _, ph := range branchPlaceholder.FindAllString(tmpl, -1) {
		if ph != "{name}" {
			return fmt.Errorf("Unknown placeholder %s. Supported: {name}.", ph)
		}
		hasName = true
	}
	if !hasName {
		return errors.New("The template must contain {name}, for example feature/{name}.")
	}
	return nil
}

func (p *projectParser) str(key string, n *yaml.Node) (string, error) {
	if n.Kind != yaml.ScalarNode || n.Tag != "!!str" {
		return "", p.invalid(key, "Expected a non-empty string.")
	}
	s := strings.TrimSpace(n.Value)
	if s == "" {
		return "", p.invalid(key, "Expected a non-empty string.")
	}
	return s, nil
}

func (p *projectParser) stringList(key string, n *yaml.Node) ([]string, error) {
	if n.Kind != yaml.SequenceNode {
		return nil, p.invalid(key, "Expected a list of strings.")
	}
	out := make([]string, 0, len(n.Content))
	for _, item := range n.Content {
		s, err := p.str(key, item)
		if err != nil {
			return nil, p.invalid(key, "Expected a list of non-empty strings.")
		}
		out = append(out, s)
	}
	return out, nil
}

func (p *projectParser) stringMap(key string, n *yaml.Node) (map[string]string, error) {
	if n.Kind != yaml.MappingNode {
		return nil, p.invalid(key, "Expected a mapping of <selector>: <branch>.")
	}
	out := map[string]string{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := strings.TrimSpace(n.Content[i].Value)
		v, err := p.str(key+"."+k, n.Content[i+1])
		if err != nil || k == "" {
			return nil, p.invalid(key+"."+k, "Expected a non-empty branch name.")
		}
		out[k] = v
	}
	return out, nil
}

// section parses a mapping whose known sub-keys have handlers; any other
// sub-key is an unknown-key warning.
func (p *projectParser) section(name string, n *yaml.Node, handlers map[string]func(*yaml.Node) error) error {
	if n.Kind != yaml.MappingNode {
		return p.invalid(name, "Expected a mapping.")
	}
	keys := make([]string, 0, len(n.Content)/2)
	vals := map[string]*yaml.Node{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i].Value
		keys = append(keys, k)
		vals[k] = n.Content[i+1]
	}
	sort.Strings(keys)
	for _, k := range keys {
		handler, ok := handlers[k]
		if !ok {
			p.warnUnknown(name + "." + k)
			continue
		}
		if err := handler(vals[k]); err != nil {
			return err
		}
	}
	return nil
}
