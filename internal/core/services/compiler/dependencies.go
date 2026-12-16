package compiler

import (
	"path/filepath"
	"strings"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/paths"
	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/pkgmanager"
)

// DefaultGraphBuilder implements GraphBuilder using the real graph functions.
type DefaultGraphBuilder struct{}

// LoadOrderGraph loads the dependency graph for changed packages only.
func (d *DefaultGraphBuilder) LoadOrderGraph(pkg *domain.Package) *domain.NodeQueue {
	return loadOrderGraph(pkg)
}

// LoadOrderGraphAll loads the complete dependency graph.
func (d *DefaultGraphBuilder) LoadOrderGraphAll(pkg *domain.Package) *domain.NodeQueue {
	return LoadOrderGraphAll(pkg)
}

// buildDependencyGraph walks the dependency manifests once and returns the
// graph. Build builds it once and shares it between the compile step and
// the load-order save, instead of each of them rebuilding it from disk.
func buildDependencyGraph(pkg *domain.Package) *domain.GraphItem {
	graph := &domain.GraphItem{}
	loadGraph(graph, nil, pkg.GetParsedDependencies(), nil, map[string]bool{})
	return graph
}

func loadOrderGraph(pkg *domain.Package) *domain.NodeQueue {
	return buildDependencyGraph(pkg).Queue(pkg, false)
}

// LoadOrderGraphAll loads the dependency graph for all dependencies.
func LoadOrderGraphAll(pkg *domain.Package) *domain.NodeQueue {
	return buildDependencyGraph(pkg).Queue(pkg, true)
}

func loadGraph(
	graph *domain.GraphItem,
	dep *domain.Dependency,
	deps []domain.Dependency,
	father *domain.Node,
	seen map[string]bool,
) {
	var localFather *domain.Node
	if dep != nil {
		localFather = domain.NewNode(dep)
		graph.AddNode(localFather)
	}

	if father != nil {
		graph.AddEdge(father, localFather)
	}

	for _, dep := range deps {
		// A module shared by several parents is traversed once: its node
		// and its own edges were recorded on the first visit, so only the
		// edge from this parent is new. Without this, the walk re-reads
		// the module's boss.json and recurses once per path through the
		// graph, which grows far faster than the number of modules.
		key := strings.ToLower(dep.Name())
		if seen[key] {
			node := domain.NewNode(&dep)
			graph.AddNode(node)
			if localFather != nil {
				graph.AddEdge(localFather, node)
			}
			continue
		}
		seen[key] = true

		moduleDir := paths.ModuleDir(env.GetModulesDir(), dep)
		pkgModule, err := pkgmanager.LoadPackageOther(filepath.Join(moduleDir, consts.FilePackage))
		if err != nil {
			node := domain.NewNode(&dep)
			graph.AddNode(node)
			if localFather != nil {
				graph.AddEdge(localFather, node)
			}
		} else {
			loadGraph(graph, &dep, pkgModule.GetParsedDependencies(), localFather, seen)
		}
	}
}
