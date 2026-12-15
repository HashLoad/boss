package domain_test

import (
	"testing"

	"github.com/hashload/boss/internal/core/domain"
)

func coverageTestDep(repo string) domain.Dependency {
	return domain.ParseDependency(repo, "1.0.0")
}

func coverageTestGraph() (*domain.GraphItem, *domain.Node, *domain.Node) {
	g := &domain.GraphItem{}
	a := domain.NewNode(ptrDep(coverageTestDep("github.com/hashload/horse")))
	b := domain.NewNode(ptrDep(coverageTestDep("github.com/hashload/other")))
	g.AddNode(a)
	g.AddNode(b)
	g.AddEdge(a, b) // horse depends on other
	return g, a, b
}

func TestGraphItem_Queue_LeafFirst(t *testing.T) {
	g, _, _ := coverageTestGraph()

	pkg := domain.NewPackage()
	pkg.Lock.Installed = map[string]domain.LockedDependency{}
	queue := g.Queue(pkg, true)
	if queue.Size() != 2 {
		t.Fatalf("Queue() size = %d, want 2", queue.Size())
	}
	// The dependency (other) must be dequeued before its consumer (horse).
	first := queue.Dequeue()
	if first.Dep.Name() != "github_com_hashload_other" {
		t.Fatalf("first dequeued = %q, want github_com_hashload_other", first.Dep.Name())
	}
	second := queue.Dequeue()
	if second.Dep.Name() != "github_com_hashload_horse" {
		t.Fatalf("second dequeued = %q, want github_com_hashload_horse", second.Dep.Name())
	}
	if !queue.IsEmpty() {
		t.Fatal("Queue() should be empty after dequeuing all nodes")
	}
}

func TestGraphItem_Queue_FiltersUnchanged(t *testing.T) {
	// NOTE: Queue works on a copy of the graph's node list (see
	// TestGraphItem_Queue_TwiceDoesNotCorruptGraph), so the same graph
	// can be queued repeatedly; the fresh graphs below are just for
	// readability of the two cases.
	pkg := domain.NewPackage()
	pkg.Lock.Installed = map[string]domain.LockedDependency{}

	// Nothing changed: the incremental queue is empty.
	g, _, _ := coverageTestGraph()
	if queue := g.Queue(pkg, false); queue.Size() != 0 {
		t.Fatalf("Queue(allDeps=false) size = %d, want 0", queue.Size())
	}

	// Only the consumer changed: only it is queued.
	g, a, _ := coverageTestGraph()
	pkg.Lock.SetInstalled(a.Dep, domain.LockedDependency{Changed: true})
	queue := g.Queue(pkg, false)
	if queue.Size() != 1 {
		t.Fatalf("Queue(allDeps=false) size = %d, want 1", queue.Size())
	}
	if got := queue.Dequeue().Dep.Name(); got != "github_com_hashload_horse" {
		t.Fatalf("queued node = %q, want github_com_hashload_horse", got)
	}
}

func TestGraphItem_Queue_ExpandsToConsumer(t *testing.T) {
	g, a, b := coverageTestGraph()

	pkg := domain.NewPackage()
	pkg.Lock.Installed = map[string]domain.LockedDependency{}
	// Only the dependency changed: the consumer must be pulled back in,
	// because it has to be rebuilt against the new dependency.
	pkg.Lock.SetInstalled(b.Dep, domain.LockedDependency{Changed: true})

	queue := g.Queue(pkg, false)
	if queue.Size() != 2 {
		t.Fatalf("Queue(allDeps=false) size = %d, want 2 (dependency + consumer)", queue.Size())
	}
	first := queue.Dequeue()
	if first.Dep.Name() != "github_com_hashload_other" {
		t.Fatalf("first dequeued = %q, want github_com_hashload_other", first.Dep.Name())
	}
	second := queue.Dequeue()
	if second.Dep.Name() != "github_com_hashload_horse" {
		t.Fatalf("second dequeued = %q, want github_com_hashload_horse", second.Dep.Name())
	}
	// The expansion marks the consumer as changed in the lock.
	if installed := pkg.Lock.GetInstalled(a.Dep); !installed.Changed {
		t.Fatal("expansion should mark the consumer as Changed in the lock")
	}
}

func TestGraphItem_Queue_TwiceDoesNotCorruptGraph(t *testing.T) {
	// Regression test for #337: Queue used to remove nodes from the slice
	// header aliasing g.nodes (slices.Delete), corrupting the graph so a
	// second Queue call on the same graph panicked on a nil entry.
	g, a, _ := coverageTestGraph()

	pkg := domain.NewPackage()
	pkg.Lock.Installed = map[string]domain.LockedDependency{}

	// Full queue twice: both calls must return the same nodes, in order.
	for i := range 2 {
		queue := g.Queue(pkg, true)
		if queue.Size() != 2 {
			t.Fatalf("Queue() call %d size = %d, want 2", i+1, queue.Size())
		}
		if got := queue.Dequeue().Dep.Name(); got != "github_com_hashload_other" {
			t.Fatalf("Queue() call %d first dequeued = %q, want github_com_hashload_other", i+1, got)
		}
		if got := queue.Dequeue().Dep.Name(); got != "github_com_hashload_horse" {
			t.Fatalf("Queue() call %d second dequeued = %q, want github_com_hashload_horse", i+1, got)
		}
	}

	// Incremental queue twice: the filtering loop also removed nodes from
	// the shared slice, so the second call must still work.
	pkg.Lock.SetInstalled(a.Dep, domain.LockedDependency{Changed: true})
	for i := range 2 {
		queue := g.Queue(pkg, false)
		if queue.Size() != 1 {
			t.Fatalf("Queue(allDeps=false) call %d size = %d, want 1", i+1, queue.Size())
		}
		if got := queue.Dequeue().Dep.Name(); got != "github_com_hashload_horse" {
			t.Fatalf("Queue(allDeps=false) call %d queued node = %q, want github_com_hashload_horse", i+1, got)
		}
	}
}

func TestGraphItem_String_DoesNotPanic(_ *testing.T) {
	g, _, _ := coverageTestGraph()
	g.String()
}

func ptrDep(dep domain.Dependency) *domain.Dependency {
	return &dep
}
