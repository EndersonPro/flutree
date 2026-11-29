package app

import (
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/EndersonPro/flutree/internal/domain"
)

type ListService struct {
	git       GitPort
	registry  RegistryPort
	staleDays func() (int, error)
	now       func() time.Time
}

func NewListService(git GitPort, registry RegistryPort) *ListService {
	return &ListService{git: git, registry: registry}
}

// WithStaleDays sets where the stale threshold (cleanup.stale_days) is read
// from; without it the default of 60 days applies.
func (s *ListService) WithStaleDays(source func() (int, error)) *ListService {
	s.staleDays = source
	return s
}

func (s *ListService) Run(input domain.ListInput) ([]domain.ListRow, error) {
	currentRepo := ""
	if !input.GlobalScope {
		repo, err := s.git.EnsureRepo()
		if err == nil {
			currentRepo = repo
		}
	}

	allRecords, err := s.registry.ListRecords()
	if err != nil {
		return nil, err
	}

	records := make([]domain.RegistryRecord, 0, len(allRecords))
	if currentRepo == "" {
		records = allRecords
	} else {
		currentRepo = filepath.Clean(currentRepo)
		for _, rec := range allRecords {
			if filepath.Clean(rec.RepoRoot) == currentRepo {
				records = append(records, rec)
			}
		}
	}

	// Package worktrees of a workspace may live in other source repositories,
	// so their records come from the whole registry: a workspace is only
	// "active" when every worktree was checked.
	packagesByRoot := map[string][]domain.RegistryRecord{}
	for _, rec := range allRecords {
		if rootName, isPackage := splitPackageRecordName(rec.Name); isPackage {
			packagesByRoot[rootName] = append(packagesByRoot[rootName], rec)
		}
	}

	validator := newWorktreeValidator(s.git)
	scopedRepos := map[string]struct{}{}
	for _, rec := range records {
		root := filepath.Clean(rec.RepoRoot)
		scopedRepos[root] = struct{}{}
		validator.source(root)
	}
	managed := map[string]struct{}{}
	for _, rec := range records {
		managed[filepath.Clean(rec.Path)] = struct{}{}
	}
	// The package worktrees of a workspace live in other source repositories, so
	// they are counted from the whole registry, not from the repository list was
	// run in. package_count is the number of package repositories; member_count
	// the number of packages in them (a repository whose packages live in
	// subfolders holds several).
	packageCountByRoot := map[string]int{}
	memberCountByRoot := map[string]int{}
	for rootName, pkgs := range packagesByRoot {
		packageCountByRoot[rootName] = len(pkgs)
		for _, pkg := range pkgs {
			memberCountByRoot[rootName] += max(1, len(pkg.Subpaths))
		}
	}

	now := time.Now()
	if s.now != nil {
		now = s.now()
	}
	staleDays := resolveStaleDays(s.staleDays)

	rows := make([]domain.ListRow, 0, len(records))
	var rowRecords []domain.RegistryRecord
	for _, rec := range records {
		if _, isPackage := splitPackageRecordName(rec.Name); isPackage {
			continue
		}
		state := workspaceState(validator, rec, packagesByRoot[rec.Name])
		rowRecords = append(rowRecords, rec)
		row := domain.ListRow{
			Name:         rec.Name,
			Branch:       rec.Branch,
			Path:         rec.Path,
			RepoRoot:     rec.RepoRoot,
			Status:       state.Status,
			Reason:       state.Reason,
			PackageCount: packageCountByRoot[rec.Name],
		}
		if members := memberCountByRoot[rec.Name]; members != packageCountByRoot[rec.Name] {
			row.MemberCount = members
		}
		rows = append(rows, row)
	}

	// Size and age of each workspace; the walks run in parallel.
	parallelEach(len(rows), func(i int) {
		rec := rowRecords[i]
		if rows[i].Status == domain.StatusCompleted {
			return
		}
		size := workspaceSize(append([]domain.RegistryRecord{rec}, packagesByRoot[rec.Name]...))
		age := workspaceAgeDays(rec, now)
		rows[i].SizeBytes = &size
		rows[i].AgeDays = &age
		rows[i].Stale = age > staleDays
	})

	if input.ShowAll {
		for root := range scopedRepos {
			for _, e := range validator.source(root).entries {
				p := filepath.Clean(e.Path)
				if _, ok := managed[p]; ok {
					continue
				}
				branch := e.Branch
				if branch == "" {
					branch = "(detached)"
				}
				rows = append(rows, domain.ListRow{
					Name:     "-",
					Branch:   branch,
					Path:     e.Path,
					RepoRoot: root,
					Status:   "unmanaged",
				})
			}
		}
	}

	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Status != rows[j].Status {
			return rows[i].Status < rows[j].Status
		}
		if rows[i].Name != rows[j].Name {
			return rows[i].Name < rows[j].Name
		}
		return rows[i].Path < rows[j].Path
	})
	return rows, nil
}

// workspaceState validates the root worktree and every package worktree of a
// workspace and rolls them up. A completed workspace stays completed.
func workspaceState(v *worktreeValidator, root domain.RegistryRecord, packages []domain.RegistryRecord) worktreeState {
	if root.Status == domain.StatusCompleted {
		return worktreeState{Status: domain.StatusCompleted}
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].Name < packages[j].Name })
	states := []worktreeState{v.Validate(root)}
	for _, pkg := range packages {
		states = append(states, v.Validate(pkg))
	}
	return rollupStates(states)
}

func splitPackageRecordName(name string) (string, bool) {
	parts := strings.SplitN(name, "__pkg__", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return name, false
	}
	return parts[0], true
}
