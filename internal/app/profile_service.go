package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
	"github.com/EndersonPro/flutree/internal/infra/fsutil"
	"gopkg.in/yaml.v3"
)

// ProfileSourceEnv is the environment variable that names the file or https
// URL `flutree profile sync` reads (the config key profile.source is the
// persisted equivalent; the variable wins).
const ProfileSourceEnv = "FLUTREE_PROFILE_SOURCE"

const profileSourceKey = "profile.source"

// ProfileSourcePort reads the raw bytes of a profile file: a local path or an
// https URL. It never fetches on its own; the service calls it only on an
// explicit import or sync.
type ProfileSourcePort interface {
	Read(source string) ([]byte, error)
}

// ProfileMatcher finds the team profile that applies to a root repository.
// It returns (nil, nil) when none does.
type ProfileMatcher interface {
	MatchProfile(repoRoot string) (*domain.AppliedProfile, error)
}

// ProfileService keeps the team profiles of the user's local config: it
// matches them to a root repository, exports them to a standalone file and
// imports or syncs them from a file or an https URL. Nothing is ever read from
// or written into a product repository.
type ProfileService struct {
	config ConfigPort
	// origin returns the origin URL of a repository; nil disables origin matching.
	origin func(repoRoot string) (string, error)
	source ProfileSourcePort
	// env returns the value of FLUTREE_PROFILE_SOURCE; nil reads the real environment.
	env func() string
}

// NewProfileService wires the service. origin and source may be nil: the
// service then matches by package name only and cannot import.
func NewProfileService(config ConfigPort, origin func(repoRoot string) (string, error), source ProfileSourcePort) *ProfileService {
	return &ProfileService{config: config, origin: origin, source: source}
}

// WithEnv replaces the lookup of FLUTREE_PROFILE_SOURCE (tests).
func (s *ProfileService) WithEnv(env func() string) *ProfileService {
	s.env = env
	return s
}

// ExportResult renders the profile and, when path is not empty, writes it there.
func (s *ProfileService) ExportResult(name, path string) (domain.ProfileExportResult, error) {
	name = strings.TrimSpace(name)
	_, body, err := s.Export(name)
	if err != nil {
		return domain.ProfileExportResult{}, err
	}
	result := domain.ProfileExportResult{Schema: domain.ProfileExportSchema, Name: name, Content: string(body)}
	if strings.TrimSpace(path) != "" {
		if result.Path, err = s.ExportToFile(name, path); err != nil {
			return domain.ProfileExportResult{}, err
		}
	}
	return result, nil
}

// MatchProfile implements ProfileMatcher. A profile matches by the normalized
// origin URL of the root repository; only when no profile matches that way, a
// profile without an origin (or a root without one) matches by the root's
// pubspec package name.
func (s *ProfileService) MatchProfile(repoRoot string) (*domain.AppliedProfile, error) {
	if s == nil || strings.TrimSpace(repoRoot) == "" {
		return nil, nil
	}
	doc, err := s.config.Load()
	if err != nil {
		return nil, err
	}
	if len(doc.Profiles) == 0 {
		return nil, nil
	}
	names := make([]string, 0, len(doc.Profiles))
	for name := range doc.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)

	origin := ""
	if s.origin != nil {
		if raw, err := s.origin(repoRoot); err == nil {
			origin = domain.NormalizeOriginURL(raw)
		}
	}
	pick := func(name string) (*domain.AppliedProfile, error) {
		profile := doc.Profiles[name]
		if err := profile.Validate(name); err != nil {
			return nil, err
		}
		return &domain.AppliedProfile{Name: name, ConfigFile: s.configPath(), Profile: profile}, nil
	}
	if origin != "" {
		for _, name := range names {
			if doc.Profiles[name].Match.Origin == origin {
				return pick(name)
			}
		}
	}
	pkg, err := readPubspecName(repoRoot)
	if err != nil || pkg == "" {
		return nil, nil
	}
	for _, name := range names {
		m := doc.Profiles[name].Match
		if m.Package == pkg && (m.Origin == "" || origin == "") {
			return pick(name)
		}
	}
	return nil, nil
}

func (s *ProfileService) configPath() string {
	if p, ok := s.config.(interface{ ConfigPath() string }); ok {
		return p.ConfigPath()
	}
	return ""
}

// List returns every stored profile, sorted by name.
func (s *ProfileService) List() ([]domain.ProfileEntry, error) {
	doc, err := s.config.Load()
	if err != nil {
		return nil, err
	}
	out := make([]domain.ProfileEntry, 0, len(doc.Profiles))
	for name, p := range doc.Profiles {
		out = append(out, domain.ProfileEntry{Name: name, Profile: p})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func unknownProfileError(name string) error {
	return domain.NewError(domain.CategoryInput, 2, "Unknown profile '"+name+"'.",
		"Run 'flutree profile list' to see the profiles; import one with 'flutree profile import <file|https-url>'.", nil)
}

// Get returns one profile.
func (s *ProfileService) Get(name string) (domain.Profile, error) {
	name = strings.TrimSpace(name)
	doc, err := s.config.Load()
	if err != nil {
		return domain.Profile{}, err
	}
	p, ok := doc.Profiles[name]
	if !ok {
		return domain.Profile{}, unknownProfileError(name)
	}
	return p, nil
}

const profileFileHeader = "# flutree team profile. Share this file outside the product repositories (wiki, gist, internal tooling repo).\n" +
	"# Import it with: flutree profile import <file|https-url>\n"

// Export renders one profile as a standalone, versioned YAML document.
func (s *ProfileService) Export(name string) (domain.ProfileFile, []byte, error) {
	name = strings.TrimSpace(name)
	p, err := s.Get(name)
	if err != nil {
		return domain.ProfileFile{}, nil, err
	}
	file := domain.ProfileFile{Schema: domain.ProfileSchema, Name: name, Profile: p}
	body, err := yaml.Marshal(file)
	if err != nil {
		return file, nil, domain.NewError(domain.CategoryUnexpected, 1, "Failed to render the profile.", err.Error(), err)
	}
	return file, append([]byte(profileFileHeader), body...), nil
}

// ExportToFile writes the exported profile to path (atomically replacing an
// existing file) and returns the absolute path.
func (s *ProfileService) ExportToFile(name, path string) (string, error) {
	_, body, err := s.Export(name)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", domain.NewError(domain.CategoryInput, 2, "Invalid --out path.", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", domain.NewError(domain.CategoryPersistence, 5, "Failed to create the output directory.", filepath.Dir(abs), err)
	}
	tmp := abs + ".tmp"
	if err := os.WriteFile(tmp, body, 0o644); err != nil {
		return "", domain.NewError(domain.CategoryPersistence, 5, "Failed to write the profile file.", tmp, err)
	}
	if err := fsutil.ReplaceFile(tmp, abs); err != nil {
		_ = os.Remove(tmp)
		return "", domain.NewError(domain.CategoryPersistence, 5, "Failed to write the profile file.", abs, err)
	}
	return abs, nil
}

// ParseProfileFile validates the bytes of a profile file (YAML or JSON): the
// schema, the name, unknown keys, types and every value. It never touches the
// network or the disk. The returned profile is normalized.
func ParseProfileFile(data []byte) (string, domain.Profile, error) {
	invalid := func(msg, hint string, cause error) error {
		return domain.NewError(domain.CategoryInput, 2, msg, hint, cause)
	}
	var file domain.ProfileFile
	if trimmed := bytes.TrimSpace(data); len(trimmed) > 0 && trimmed[0] == '{' {
		// JSON is accepted as well; the strict JSON decoder rejects unknown keys too.
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&file); err != nil {
			return "", domain.Profile{}, invalid("The profile file is not valid: "+err.Error(),
				"Check the file against 'flutree profile export <name> --json'. Unknown keys and wrong types are rejected.", err)
		}
		if dec.More() {
			return "", domain.Profile{}, invalid("The profile file holds more than one document.", "A profile file is one document.", nil)
		}
	} else {
		dec := yaml.NewDecoder(bytes.NewReader(data))
		dec.KnownFields(true)
		if err := dec.Decode(&file); err != nil {
			if errors.Is(err, io.EOF) {
				return "", domain.Profile{}, invalid("The profile file is empty.", "Expected a YAML or JSON document with schema: "+domain.ProfileSchema+".", err)
			}
			return "", domain.Profile{}, invalid("The profile file is not valid: "+strings.TrimPrefix(err.Error(), "yaml: "),
				"Check the file against 'flutree profile export <name>'. Unknown keys and wrong types are rejected.", err)
		}
		var extra yaml.Node
		if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
			return "", domain.Profile{}, invalid("The profile file holds more than one document.", "A profile file is one document.", nil)
		}
	}
	if file.Schema != domain.ProfileSchema {
		return "", domain.Profile{}, invalid(fmt.Sprintf("Unsupported profile schema '%s'.", file.Schema),
			"Expected schema: "+domain.ProfileSchema+". Update flutree if the file comes from a newer version.", nil)
	}
	name := strings.TrimSpace(file.Name)
	if err := domain.ValidateProfileName(name); err != nil {
		return "", domain.Profile{}, err
	}
	profile := file.Profile.Normalize()
	if err := profile.Validate(name); err != nil {
		return "", domain.Profile{}, err
	}
	return name, profile, nil
}

// PlanImport reads source (a file or an https URL), validates it and computes
// the diff against the stored profile of the same name. It writes nothing; a
// failure to read or validate leaves the local profile untouched.
func (s *ProfileService) PlanImport(source string) (domain.ProfileChange, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return domain.ProfileChange{}, domain.NewError(domain.CategoryInput, 2, "Missing profile source.",
			"Usage: flutree profile import <file|https-url>", nil)
	}
	if s.source == nil {
		return domain.ProfileChange{}, domain.NewError(domain.CategoryUnexpected, 1, "Profile import is not available.", "", nil)
	}
	data, err := s.source.Read(source)
	if err != nil {
		return domain.ProfileChange{}, err
	}
	name, incoming, err := ParseProfileFile(data)
	if err != nil {
		return domain.ProfileChange{}, err
	}
	doc, err := s.config.Load()
	if err != nil {
		return domain.ProfileChange{}, err
	}
	current, exists := doc.Profiles[name]
	var base *domain.Profile
	if exists {
		base = &current
	}
	diff := domain.DiffProfiles(base, incoming)
	return domain.ProfileChange{
		Schema: domain.ProfileChangeSchema, Name: name, Source: domain.RedactURLCredentials(source),
		New: !exists, Changed: !exists || len(diff) > 0, Diff: diff, Match: incoming.Match, Incoming: incoming,
	}, nil
}

// ApplyImport writes a planned import into the user config.
func (s *ProfileService) ApplyImport(change domain.ProfileChange) (domain.ProfileChange, error) {
	doc, err := s.config.Load()
	if err != nil {
		return change, err
	}
	if doc.Version == 0 {
		doc.Version = 1
	}
	if doc.Profiles == nil {
		doc.Profiles = map[string]domain.Profile{}
	}
	doc.Profiles[change.Name] = change.Incoming
	if err := s.config.Save(doc); err != nil {
		return change, err
	}
	change.Applied = true
	return change, nil
}

// Remove deletes one stored profile.
func (s *ProfileService) Remove(name string) error {
	name = strings.TrimSpace(name)
	doc, err := s.config.Load()
	if err != nil {
		return err
	}
	if _, ok := doc.Profiles[name]; !ok {
		return unknownProfileError(name)
	}
	delete(doc.Profiles, name)
	if len(doc.Profiles) == 0 {
		doc.Profiles = nil
	}
	return s.config.Save(doc)
}

// Source returns where `profile sync` reads from and which setting decided it
// (FLUTREE_PROFILE_SOURCE, then the profile.source config key); "" when unset.
func (s *ProfileService) Source() (string, string, error) {
	env := os.Getenv(ProfileSourceEnv)
	if s.env != nil {
		env = s.env()
	}
	if v := strings.TrimSpace(env); v != "" {
		return v, ProfileSourceEnv, nil
	}
	doc, err := s.config.Load()
	if err != nil {
		return "", "", err
	}
	if doc.ProfileSettings != nil {
		if v := strings.TrimSpace(doc.ProfileSettings.Source); v != "" {
			return v, profileSourceKey, nil
		}
	}
	return "", "", nil
}

// PlanSync is PlanImport for the configured source. It never runs on its own:
// only the explicit `profile sync` (or the MCP tool) calls it.
func (s *ProfileService) PlanSync() (domain.ProfileChange, error) {
	source, _, err := s.Source()
	if err != nil {
		return domain.ProfileChange{}, err
	}
	if source == "" {
		return domain.ProfileChange{}, domain.NewError(domain.CategoryInput, 2, "No profile source is configured.",
			"Set "+ProfileSourceEnv+" or run 'flutree config set profile.source <file|https-url>', or pass a source to 'flutree profile import'.", nil)
	}
	return s.PlanImport(source)
}
