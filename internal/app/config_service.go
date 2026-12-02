package app

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
	infraProfile "github.com/EndersonPro/flutree/internal/infra/profile"
)

const (
	scopeRootKey         = "scope.root"
	workspaceGenerateKey = "workspace.generate"
	sdkManagerKey        = "sdk.manager"
	staleDaysKey         = "cleanup.stale_days"
)

const supportedKeysHint = "Supported keys: scope.root, workspace.generate, sdk.manager, cleanup.stale_days, sync.update_local_base, create.base_source, profile.source."

// createBaseSourceKey is create.base_source (local | origin).
const createBaseSourceKey = "create.base_source"

type ConfigService struct {
	config ConfigPort
}

func NewConfigService(config ConfigPort) *ConfigService {
	return &ConfigService{config: config}
}

// Set stores a configuration value and returns the normalized stored value.
func (s *ConfigService) Set(key, value string) (string, error) {
	switch strings.TrimSpace(key) {
	case scopeRootKey:
		return s.SetScopeRoot(key, value)
	case workspaceGenerateKey:
		enabled, err := strconv.ParseBool(strings.TrimSpace(value))
		if err != nil {
			return "", domain.NewError(domain.CategoryInput, 2, "Invalid value for workspace.generate.", "Use true or false.", err)
		}
		doc, err := s.config.Load()
		if err != nil {
			return "", err
		}
		if doc.Version == 0 {
			doc.Version = 1
		}
		doc.Workspace.Generate = &enabled
		if err := s.config.Save(doc); err != nil {
			return "", err
		}
		return strconv.FormatBool(enabled), nil
	case sdkManagerKey:
		manager, err := parseSDKManager(value)
		if err != nil {
			return "", err
		}
		doc, err := s.config.Load()
		if err != nil {
			return "", err
		}
		if doc.Version == 0 {
			doc.Version = 1
		}
		doc.SDK.Manager = manager
		if err := s.config.Save(doc); err != nil {
			return "", err
		}
		return string(manager), nil
	case staleDaysKey:
		days, err := parseStaleDays(value)
		if err != nil {
			return "", err
		}
		doc, err := s.config.Load()
		if err != nil {
			return "", err
		}
		if doc.Version == 0 {
			doc.Version = 1
		}
		if doc.Cleanup == nil {
			doc.Cleanup = &domain.UserCleanupConfig{}
		}
		doc.Cleanup.StaleDays = days
		if err := s.config.Save(doc); err != nil {
			return "", err
		}
		return strconv.Itoa(days), nil
	case updateLocalBaseKey:
		policy, err := parseLocalBasePolicy(value)
		if err != nil {
			return "", err
		}
		doc, err := s.config.Load()
		if err != nil {
			return "", err
		}
		if doc.Version == 0 {
			doc.Version = 1
		}
		if doc.Sync == nil {
			doc.Sync = &domain.UserSyncConfig{}
		}
		doc.Sync.UpdateLocalBase = policy
		if err := s.config.Save(doc); err != nil {
			return "", err
		}
		return policy, nil
	case createBaseSourceKey:
		v := strings.ToLower(strings.TrimSpace(value))
		if v != domain.CreateBaseStartLocal && v != domain.CreateBaseStartOrigin {
			return "", domain.NewError(domain.CategoryInput, 2, "Invalid value for create.base_source.", "Use local or origin.", nil)
		}
		doc, err := s.config.Load()
		if err != nil {
			return "", err
		}
		if doc.Version == 0 {
			doc.Version = 1
		}
		if doc.Create == nil {
			doc.Create = &domain.UserCreateConfig{}
		}
		doc.Create.BaseSource = v
		if err := s.config.Save(doc); err != nil {
			return "", err
		}
		return v, nil
	case profileSourceKey:
		if err := infraProfile.ValidateSource(value); err != nil {
			return "", err
		}
		doc, err := s.config.Load()
		if err != nil {
			return "", err
		}
		if doc.Version == 0 {
			doc.Version = 1
		}
		if doc.ProfileSettings == nil {
			doc.ProfileSettings = &domain.UserProfileConfig{}
		}
		doc.ProfileSettings.Source = strings.TrimSpace(value)
		if err := s.config.Save(doc); err != nil {
			return "", err
		}
		return doc.ProfileSettings.Source, nil
	default:
		return "", unsupportedKeyError(key)
	}
}

// Get returns the effective value of a configuration key.
func (s *ConfigService) Get(key string) (string, error) {
	switch strings.TrimSpace(key) {
	case scopeRootKey:
		return s.GetScopeRoot(key)
	case workspaceGenerateKey:
		enabled, err := s.GenerateWorkspace()
		if err != nil {
			return "", err
		}
		return strconv.FormatBool(enabled), nil
	case sdkManagerKey:
		manager, err := s.SDKManager()
		if err != nil {
			return "", err
		}
		return string(manager), nil
	case staleDaysKey:
		days, err := s.StaleDays()
		if err != nil {
			return "", err
		}
		return strconv.Itoa(days), nil
	case updateLocalBaseKey:
		return s.UpdateLocalBase()
	case createBaseSourceKey:
		return s.CreateBaseSource()
	case profileSourceKey:
		doc, err := s.config.Load()
		if err != nil {
			return "", err
		}
		if doc.ProfileSettings == nil {
			return "", nil
		}
		return strings.TrimSpace(doc.ProfileSettings.Source), nil
	default:
		return "", unsupportedKeyError(key)
	}
}

// GetWithSource is Get plus the layer that decided the value: the global
// config when the key was set with `config set`, else the built-in default.
func (s *ConfigService) GetWithSource(key string) (string, domain.ConfigSource, error) {
	value, err := s.Get(key)
	if err != nil {
		return "", "", err
	}
	doc, err := s.config.Load()
	if err != nil {
		return "", "", err
	}
	set := false
	switch strings.TrimSpace(key) {
	case scopeRootKey:
		set = strings.TrimSpace(doc.Scope.Root) != ""
	case workspaceGenerateKey:
		set = doc.Workspace.Generate != nil
	case sdkManagerKey:
		set = doc.SDK.Manager != ""
	case staleDaysKey:
		set = doc.Cleanup != nil && doc.Cleanup.StaleDays > 0
	case updateLocalBaseKey:
		set = doc.Sync != nil && doc.Sync.UpdateLocalBase != ""
	case createBaseSourceKey:
		set = doc.Create != nil && doc.Create.BaseSource != ""
	case profileSourceKey:
		set = doc.ProfileSettings != nil && strings.TrimSpace(doc.ProfileSettings.Source) != ""
	}
	if set {
		return value, domain.ConfigSourceGlobal, nil
	}
	return value, domain.ConfigSourceDefault, nil
}

// CreateBaseSource returns create.base_source: where a new worktree starts
// (local | origin, default local).
func (s *ConfigService) CreateBaseSource() (string, error) {
	doc, err := s.config.Load()
	if err != nil {
		return "", err
	}
	if doc.Create == nil || doc.Create.BaseSource == "" {
		return domain.CreateBaseStartLocal, nil
	}
	return doc.Create.BaseSource, nil
}

// UpdateLocalBase returns sync.update_local_base: whether a sync with origin
// also fast-forwards the local base branch (ask | always | never, default ask).
func (s *ConfigService) UpdateLocalBase() (string, error) {
	doc, err := s.config.Load()
	if err != nil {
		return "", err
	}
	if doc.Sync == nil || doc.Sync.UpdateLocalBase == "" {
		return domain.LocalBasePolicyAsk, nil
	}
	return doc.Sync.UpdateLocalBase, nil
}

func parseLocalBasePolicy(value string) (string, error) {
	switch v := strings.ToLower(strings.TrimSpace(value)); v {
	case domain.LocalBasePolicyAsk, domain.LocalBasePolicyAll, domain.LocalBasePolicyNone:
		return v, nil
	default:
		return "", domain.NewError(domain.CategoryInput, 2, "Invalid value for sync.update_local_base.", "Use ask, always or never.", nil)
	}
}

// StaleDays returns the age, in days, after which a workspace is stale
// (cleanup.stale_days, default 60).
func (s *ConfigService) StaleDays() (int, error) {
	doc, err := s.config.Load()
	if err != nil {
		return 0, err
	}
	if doc.Cleanup == nil || doc.Cleanup.StaleDays <= 0 {
		return domain.DefaultStaleDays, nil
	}
	return doc.Cleanup.StaleDays, nil
}

func parseStaleDays(value string) (int, error) {
	days, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || days < 1 {
		return 0, domain.NewError(domain.CategoryInput, 2, "Invalid value for cleanup.stale_days.", "Use a positive whole number of days (default 60).", err)
	}
	return days, nil
}

// SDKManager returns the preferred SDK manager for new worktrees (default auto).
func (s *ConfigService) SDKManager() (domain.SDKManager, error) {
	doc, err := s.config.Load()
	if err != nil {
		return "", err
	}
	if doc.SDK.Manager == "" {
		return domain.SDKManagerAuto, nil
	}
	return doc.SDK.Manager, nil
}

func parseSDKManager(value string) (domain.SDKManager, error) {
	switch m := domain.SDKManager(strings.ToLower(strings.TrimSpace(value))); m {
	case domain.SDKManagerAuto, domain.SDKManagerFVM, domain.SDKManagerPuro, domain.SDKManagerNone:
		return m, nil
	default:
		return "", domain.NewError(domain.CategoryInput, 2, "Invalid value for sdk.manager.", "Use auto, fvm, puro or none.", nil)
	}
}

// GenerateWorkspace reports whether create should write a VSCode workspace
// when neither --workspace nor --no-workspace is passed. Defaults to true.
func (s *ConfigService) GenerateWorkspace() (bool, error) {
	doc, err := s.config.Load()
	if err != nil {
		return false, err
	}
	if doc.Workspace.Generate == nil {
		return true, nil
	}
	return *doc.Workspace.Generate, nil
}

func unsupportedKeyError(key string) error {
	return domain.NewError(domain.CategoryInput, 2, "Unsupported config key '"+strings.TrimSpace(key)+"'.", supportedKeysHint, nil)
}

func (s *ConfigService) SetScopeRoot(key, value string) (string, error) {
	if err := validateScopeRootKey(key); err != nil {
		return "", err
	}

	normalized, err := normalizeAndValidateScopePath(value, domain.CategoryInput, "scope.root")
	if err != nil {
		return "", err
	}

	doc, err := s.config.Load()
	if err != nil {
		return "", err
	}
	if doc.Version == 0 {
		doc.Version = 1
	}
	doc.Scope.Root = normalized

	if err := s.config.Save(doc); err != nil {
		return "", err
	}

	return normalized, nil
}

func (s *ConfigService) GetScopeRoot(key string) (string, error) {
	if err := validateScopeRootKey(key); err != nil {
		return "", err
	}

	doc, err := s.config.Load()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(doc.Scope.Root), nil
}

func validateScopeRootKey(key string) error {
	trimmed := strings.TrimSpace(key)
	if trimmed == scopeRootKey {
		return nil
	}
	return unsupportedKeyError(trimmed)
}

func normalizeAndValidateScopePath(raw string, category domain.ErrorCategory, source string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", domain.NewError(category, 2, "Scope root path is required.", "Provide a non-empty path for "+source+".", nil)
	}

	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", domain.NewError(category, 2, "Scope root path is invalid.", "Failed to normalize path for "+source+".", err)
	}
	abs = filepath.Clean(abs)

	info, err := os.Stat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return "", domain.NewError(category, 2, "Scope root path does not exist.", abs, nil)
		}
		return "", domain.NewError(category, 2, "Scope root path is invalid.", abs, err)
	}
	if !info.IsDir() {
		return "", domain.NewError(category, 2, "Scope root path must be a directory.", abs, nil)
	}

	if _, err := os.ReadDir(abs); err != nil {
		return "", domain.NewError(category, 2, "Scope root path is not reachable.", abs, err)
	}

	return abs, nil
}
