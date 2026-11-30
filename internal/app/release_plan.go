package app

import (
	"path"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// ReleasePlanSource supplies the release order of a workspace that reaches its
// packages through a hub: LinkRemoteService.WorkspaceReleasePlan. Push and
// status use it when their git adapter can.
type ReleasePlanSource interface {
	WorkspaceReleasePlan(name string, offline bool) ([]domain.ReleaseStep, error)
}

// releaseHub is the aggregator package the root reaches workspace packages
// through. member is true when it lives in a workspace repository.
type releaseHub struct {
	name   string
	member bool
}

// WorkspaceReleasePlan returns the release order of a workspace when its root
// reaches workspace packages through a hub (a workspace member or not), and nil
// otherwise. A hub that is not a member is found from its pubspec.yaml: in the
// pub cache or a local clone, and unless offline, read from its origin.
func (s *LinkRemoteService) WorkspaceReleasePlan(name string, offline bool) ([]domain.ReleaseStep, error) {
	ws, members, err := s.loadMembers(name, true)
	if err != nil {
		return nil, err
	}
	if len(members) < 2 {
		return nil, nil
	}
	graph, err := buildLinkGraph(members)
	if err != nil {
		return nil, err
	}
	return s.releasePlan(ws, members, graph, -1, offline), nil
}

// releasePlan builds the plan, or returns nil without a hub. explicit is the
// member index of a hub the caller named (--via-hub, --hub, a profile), or -1.
func (s *LinkRemoteService) releasePlan(ws string, members []linkMember, graph *linkGraph, explicit int, offline bool) []domain.ReleaseStep {
	hubs := s.releaseHubs(members, graph, explicit, offline)
	if len(hubs) == 0 {
		return nil
	}
	var names []string
	hubMembers := map[string]bool{}
	for _, h := range hubs {
		names = append(names, h.name)
		hubMembers[h.name] = h.member
	}
	hubList := strings.Join(names, ", ")
	var packages []string
	for i, m := range members[1:] {
		isHub := false
		for _, node := range m.packageNodes(i + 1) {
			isHub = isHub || hubMembers[node.name]
		}
		if !isHub {
			packages = append(packages, m.repoName)
		}
	}
	pins := ""
	for _, h := range hubs {
		pins += " --pin-dependency " + h.name + "=<tag>"
	}
	step3 := "Update the hub (" + hubList + ") on a ticket branch to the merged or tagged refs of the packages, then merge it and tag it."
	if !hubs[0].member {
		step3 += " The hub is not part of the workspace, so flutree does not manage its branch."
	} else {
		step3 += " The hub is a workspace member: its own managed block links the packages and 'flutree push " + ws + "' pushes it after them."
	}
	command4 := "flutree unlink-remote " + ws + pins + " --drop-covered"
	step := func(n int, text string, command string) domain.ReleaseStep {
		out := domain.ReleaseStep{Step: n, Description: text, Manual: command == ""}
		if command != "" {
			out.Command = &command
		}
		return out
	}
	return []domain.ReleaseStep{
		step(1, "Merge the pull requests of the packages ("+strings.Join(packages, ", ")+").", ""),
		step(2, "Tag the packages, if your team does so (flutree never creates tags).", ""),
		step(3, step3, ""),
		step(4, "Pin the hub tag in the root and remove the root's overrides that the tag now covers; 'flutree unlink-remote "+ws+"' then removes what is left of the block.", command4),
		step(5, "Merge the root (flutree check-unlinked must pass: no managed block may remain).", ""),
	}
}

// releaseHubs finds the hub the root reaches workspace packages through: the
// one the caller named, a workspace member the dependency graph points to
// (see detectHub), or else a regular git dependency of the root that is not a
// workspace package and whose pubspec.yaml declares workspace packages.
func (s *LinkRemoteService) releaseHubs(members []linkMember, graph *linkGraph, explicit int, offline bool) []releaseHub {
	idx := explicit
	if idx < 0 {
		if detected, err := graph.detectHub(); err == nil {
			idx = detected
		}
	}
	if idx >= 0 {
		return []releaseHub{{name: hubPackageName(members[0], members[idx], idx), member: true}}
	}
	rootFile := members[0].pubspec
	resolver := &siblingResolver{graph: graph, hub: -1, registry: s.registry, git: s.git, cache: pubCacheDir()}
	var hubs []releaseHub
	for _, dep := range declaredDeps(rootFile, false) {
		if _, isNode := graph.nodes[dep.name]; isNode {
			continue
		}
		url, sub, ok := gitSpec(dep.spec)
		if !ok {
			continue
		}
		deps, readable, _ := resolver.externalDeps(dep, rootFile)
		if !readable && !offline {
			if port, can := s.git.(RemoteRepoPort); can {
				if data, err := port.ReadRemoteFile(url, gitRef(dep.spec), path.Join(sub, "pubspec.yaml")); err == nil {
					for name, spec := range dependencyNodes(data) {
						deps = append(deps, declaredDep{name: name, spec: spec})
					}
				}
			}
		}
		for _, d := range deps {
			if node, known := graph.nodes[d.name]; known && node.member != 0 {
				hubs = append(hubs, releaseHub{name: dep.name})
				break
			}
		}
	}
	return hubs
}

// hubPackageName is the package name of a hub that is a workspace member: the
// one the root depends on, else its first package.
func hubPackageName(root, hub linkMember, index int) string {
	nodes := hub.packageNodes(index)
	for _, dep := range declaredDeps(root.pubspec, false) {
		for _, node := range nodes {
			if node.name == dep.name {
				return node.name
			}
		}
	}
	return nodes[0].name
}
