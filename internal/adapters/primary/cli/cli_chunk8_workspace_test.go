//nolint:testpackage // exercises unexported command plumbing
package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// chunk8SetIdentity records a local git identity in dir, so git commands
// spawned with the process environment (runGitCmd) can commit there.
func chunk8SetIdentity(t *testing.T, dir string) {
	t.Helper()

	runGit(t, dir, "config", "user.email", "test@example.invalid")
	runGit(t, dir, "config", "user.name", "boss test")
}

// chunk8WorkspaceDir builds a temp working directory holding git repositories
// for the workspace commands: a root repo (with modules/) plus an unrelated
// repo next to it.
func chunk8WorkspaceDir(t *testing.T) string {
	t.Helper()
	requireGit(t)

	cwd := t.TempDir()
	root := filepath.Join(cwd, "janus")
	initRepo(t, root)
	chunk8SetIdentity(t, root)
	initRepo(t, filepath.Join(root, modulesDirName, "fluentquery"))
	initRepo(t, filepath.Join(cwd, "unrelated"))

	return cwd
}

// TestChunk8WorkspaceDiff covers the text and JSON reports of 'workspace diff'.
func TestChunk8WorkspaceDiff(t *testing.T) {
	requireGit(t)

	t.Run("clean", func(t *testing.T) {
		cwd := chunk8WorkspaceDir(t)
		t.Chdir(cwd)

		out := captureChunk8Stdout(t, func() { runWorkspaceDiff(t.Context(), false) })
		if !strings.Contains(out, "Nothing to diff") {
			t.Errorf("clean workspace should report nothing to diff, got %q", out)
		}
	})

	t.Run("dirty tracked file", func(t *testing.T) {
		cwd := chunk8WorkspaceDir(t)
		t.Chdir(cwd)
		writeFile(t, filepath.Join(cwd, "janus", "README.md"), "changed\n")

		out := captureChunk8Stdout(t, func() { runWorkspaceDiff(t.Context(), false) })
		if !strings.Contains(out, "=== janus ===") || !strings.Contains(out, "changed") {
			t.Errorf("dirty repo diff missing from output: %q", out)
		}
	})

	t.Run("untracked only", func(t *testing.T) {
		cwd := chunk8WorkspaceDir(t)
		t.Chdir(cwd)
		writeFile(t, filepath.Join(cwd, "janus", "new.pas"), "unit new;\n")

		out := captureChunk8Stdout(t, func() { runWorkspaceDiff(t.Context(), false) })
		if !strings.Contains(out, "untracked changes only") {
			t.Errorf("untracked-only repo should be listed with an empty diff, got %q", out)
		}
	})

	t.Run("json", func(t *testing.T) {
		cwd := chunk8WorkspaceDir(t)
		t.Chdir(cwd)
		writeFile(t, filepath.Join(cwd, "janus", "README.md"), "changed\n")

		out := captureChunk8Stdout(t, func() { runWorkspaceDiff(t.Context(), true) })
		var payload workspaceDiffPayload
		if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &payload); err != nil {
			t.Fatalf("diff --json is not valid JSON %q: %v", out, err)
		}
		if len(payload.Repos) != 1 || payload.Repos[0].Name != "janus" {
			t.Errorf("diff payload = %+v, want one repo named janus", payload)
		}
	})
}

// TestChunk8PrintWorkspaceDiffText covers the human-readable diff report.
func TestChunk8PrintWorkspaceDiffText(t *testing.T) {
	out := captureChunk8Stdout(t, func() {
		printWorkspaceDiffText(workspaceDiffPayload{})
	})
	if !strings.Contains(out, "Nothing to diff") {
		t.Errorf("empty payload should report nothing to diff, got %q", out)
	}

	out = captureChunk8Stdout(t, func() {
		printWorkspaceDiffText(workspaceDiffPayload{Repos: []workspaceRepoDiff{
			{Name: "janus", Diff: "@@ -1 +1 @@\n-a\n+b\n"},
			{Name: "fresh", Diff: ""},
		}})
	})
	if !strings.Contains(out, "=== janus ===") || !strings.Contains(out, "untracked changes only") {
		t.Errorf("diff text report wrong: %q", out)
	}
}

// TestChunk8PullWorkspaceRepo covers the pull outcomes: detached HEAD,
// branch without upstream, successful fast-forward and failure.
func TestChunk8PullWorkspaceRepo(t *testing.T) {
	requireGit(t)

	t.Run("detached head is skipped", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "janus")
		initRepo(t, dir)
		runGit(t, dir, "tag", "v1.0.0")
		runGit(t, dir, "checkout", "v1.0.0")

		if got := pullWorkspaceRepo(t.Context(), dir); got != pullSkipped {
			t.Errorf("detached HEAD should be skipped, got %v", got)
		}
	})

	t.Run("branch without upstream is skipped", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "janus")
		initRepo(t, dir)

		if got := pullWorkspaceRepo(t.Context(), dir); got != pullSkipped {
			t.Errorf("branch without upstream should be skipped, got %v", got)
		}
	})

	t.Run("fast-forward succeeds", func(t *testing.T) {
		root := t.TempDir()
		origin, seed := chunk8BareRemote(t, root)
		_ = origin

		work := filepath.Join(root, "work")
		runGit(t, root, "clone", origin, work)

		writeFile(t, filepath.Join(seed, "upstream.pas"), "unit upstream;\n")
		runGit(t, seed, "add", ".")
		runGit(t, seed, "commit", "-m", "upstream")
		runGit(t, seed, "push")

		if got := pullWorkspaceRepo(t.Context(), work); got != pullUpdated {
			t.Errorf("fast-forward should update, got %v", got)
		}
		if got := pullWorkspaceRepo(t.Context(), work); got != pullUpdated {
			t.Errorf("an up-to-date pull should still report updated, got %v", got)
		}
	})

	t.Run("pull failure", func(t *testing.T) {
		root := t.TempDir()
		origin, _ := chunk8BareRemote(t, root)

		work := filepath.Join(root, "work")
		runGit(t, root, "clone", origin, work)
		runGit(t, work, "remote", "set-url", "origin", filepath.Join(root, "gone.git"))

		if got := pullWorkspaceRepo(t.Context(), work); got != pullFailed {
			t.Errorf("pull from a missing remote should fail, got %v", got)
		}
	})

	t.Run("not a repository", func(t *testing.T) {
		dir := t.TempDir()
		if got := pullWorkspaceRepo(t.Context(), dir); got != pullFailed {
			t.Errorf("a non-repo should fail, got %v", got)
		}
	})

	t.Run("tally", func(t *testing.T) {
		detached := filepath.Join(t.TempDir(), "pinned")
		initRepo(t, detached)
		runGit(t, detached, "tag", "v1.0.0")
		runGit(t, detached, "checkout", "v1.0.0")

		plain := filepath.Join(t.TempDir(), "plain")
		initRepo(t, plain)

		tally := pullWorkspaceRepos(t.Context(), []string{detached, plain})
		if tally.updated != 0 || tally.skipped != 2 || tally.failed != 0 {
			t.Errorf("tally = %+v, want {0 2 0}", tally)
		}
	})
}

// TestChunk8WorkspacePull covers 'workspace pull' on a healthy workspace.
func TestChunk8WorkspacePull(t *testing.T) {
	requireGit(t)

	cwd := chunk8WorkspaceDir(t)
	t.Chdir(cwd)

	captureChunk8Stdout(t, func() { runWorkspacePull(t.Context()) })
}

// TestChunk8WorkspaceCommit covers commit outcomes: clean, done, and the
// summary when nothing was committed.
func TestChunk8WorkspaceCommit(t *testing.T) {
	requireGit(t)

	t.Run("clean workspace", func(t *testing.T) {
		cwd := chunk8WorkspaceDir(t)
		t.Chdir(cwd)

		out := captureChunk8Stdout(t, func() { runWorkspaceCommit(t.Context(), "do it") })
		if !strings.Contains(out, "Nothing to commit") {
			t.Errorf("clean workspace should report nothing to commit, got %q", out)
		}
	})

	t.Run("dirty repo is committed", func(t *testing.T) {
		cwd := chunk8WorkspaceDir(t)
		t.Chdir(cwd)
		writeFile(t, filepath.Join(cwd, "janus", "README.md"), "changed\n")

		out := captureChunk8Stdout(t, func() { runWorkspaceCommit(t.Context(), "change readme") })
		if !strings.Contains(out, "1 committed") {
			t.Errorf("dirty repo should be committed, got %q", out)
		}
		if status := readRepoGitState(t.Context(), filepath.Join(cwd, "janus")); status.dirty {
			t.Error("the repository is still dirty after the commit")
		}
	})

	t.Run("commit outcomes", func(t *testing.T) {
		clean := filepath.Join(t.TempDir(), "clean")
		initRepo(t, clean)
		if got := commitWorkspaceRepo(t.Context(), clean, "x"); got != commitClean {
			t.Errorf("clean repo should be commitClean, got %v", got)
		}

		pinned := filepath.Join(t.TempDir(), "pinned")
		initRepo(t, pinned)
		runGit(t, pinned, "tag", "v1.0.0")
		runGit(t, pinned, "checkout", "v1.0.0")
		writeFile(t, filepath.Join(pinned, "README.md"), "changed\n")
		if got := commitWorkspaceRepo(t.Context(), pinned, "x"); got != commitPinned {
			t.Errorf("pinned repo with changes should be commitPinned, got %v", got)
		}

		dirty := filepath.Join(t.TempDir(), "dirty")
		initRepo(t, dirty)
		chunk8SetIdentity(t, dirty)
		writeFile(t, filepath.Join(dirty, "README.md"), "changed\n")
		if got := commitWorkspaceRepo(t.Context(), dirty, "change"); got != commitDone {
			t.Errorf("dirty repo should be commitDone, got %v", got)
		}

		// A stale index lock makes even 'git status' fail, so the repo
		// cannot be read: commitFailed. (A pre-commit hook would cover
		// the later failure branches, but the sandbox git wrapper never
		// runs repo hooks.)
		locked := filepath.Join(t.TempDir(), "locked")
		initRepo(t, locked)
		writeFile(t, filepath.Join(locked, "README.md"), "changed\n")
		writeFile(t, filepath.Join(locked, ".git", "index.lock"), "")
		if got := commitWorkspaceRepo(t.Context(), locked, "change"); got != commitFailed {
			t.Errorf("repo with a stale index lock should be commitFailed, got %v", got)
		}

		if got := commitWorkspaceRepo(t.Context(), t.TempDir(), "x"); got != commitFailed {
			t.Errorf("a non-repo should be commitFailed, got %v", got)
		}
	})
}

// TestChunk8RequireWorkspaceRepos covers the guard that refuses an empty
// workspace.
func TestChunk8RequireWorkspaceRepos(t *testing.T) {
	requireGit(t)

	cwd := chunk8WorkspaceDir(t)
	t.Chdir(cwd)

	if repos := requireWorkspaceRepos(); len(repos) != 3 {
		t.Errorf("found %d repos, want 3", len(repos))
	}
}

// TestChunk8WorkspaceRepoStatus covers the porcelain status helper.
func TestChunk8WorkspaceRepoStatus(t *testing.T) {
	requireGit(t)

	dir := filepath.Join(t.TempDir(), "janus")
	initRepo(t, dir)

	if status, ok := workspaceRepoStatus(t.Context(), dir); !ok || status != "" {
		t.Errorf("clean repo status = %q, %v, want empty and ok", status, ok)
	}
	writeFile(t, filepath.Join(dir, "new.pas"), "unit new;\n")
	if status, ok := workspaceRepoStatus(t.Context(), dir); !ok || !strings.Contains(status, "new.pas") {
		t.Errorf("dirty repo status = %q, %v, want it to mention new.pas", status, ok)
	}
	if _, ok := workspaceRepoStatus(t.Context(), t.TempDir()); ok {
		t.Error("a non-repo should not report a status")
	}
}

// TestChunk8WorkspaceStatus covers the argument-less 'workspace status' report
// in both topologies.
func TestChunk8WorkspaceStatus(t *testing.T) {
	requireGit(t)

	t.Run("flat", func(t *testing.T) {
		cwd := t.TempDir()
		initRepo(t, filepath.Join(cwd, "janus"))
		initRepo(t, filepath.Join(cwd, "unrelated"))
		t.Chdir(cwd)

		out := captureChunk8Stdout(t, func() { runWorkspaceStatus(t.Context()) })
		if !strings.Contains(out, "No multi-repo workspace root found") {
			t.Errorf("flat workspace should fall back to the repo list, got %q", out)
		}
		if !strings.Contains(out, "janus") || !strings.Contains(out, "unrelated") {
			t.Errorf("flat status should list the repos, got %q", out)
		}
	})

	t.Run("root topology", func(t *testing.T) {
		cwd := t.TempDir()
		root := filepath.Join(cwd, "janus")
		initRepo(t, root)
		initRepo(t, filepath.Join(root, modulesDirName, "fluentquery"))
		t.Chdir(cwd)

		out := captureChunk8Stdout(t, func() { runWorkspaceStatus(t.Context()) })
		if !strings.Contains(out, "Workspace Root: janus") {
			t.Errorf("root topology should name the root, got %q", out)
		}
		if !strings.Contains(out, "fluentquery") {
			t.Errorf("root topology should list the module, got %q", out)
		}
	})

	t.Run("print repo status", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "janus")
		initRepo(t, dir)

		out := captureChunk8Stdout(t, func() { printRepoStatus(t.Context(), "janus", dir) })
		if !strings.Contains(out, "clean") || !strings.Contains(out, "main") {
			t.Errorf("clean repo should print clean/main, got %q", out)
		}

		writeFile(t, filepath.Join(dir, "README.md"), "changed\n")
		out = captureChunk8Stdout(t, func() { printRepoStatus(t.Context(), "janus", dir) })
		if !strings.Contains(out, "dirty") {
			t.Errorf("dirty repo should print dirty, got %q", out)
		}
	})
}

// TestChunk8WorkspacePush covers pushing ahead-of-remote repositories.
func TestChunk8WorkspacePush(t *testing.T) {
	requireGit(t)

	root := t.TempDir()
	origin, _ := chunk8BareRemote(t, root)

	work := filepath.Join(root, "work")
	runGit(t, root, "clone", origin, work)

	// One local commit ahead of the remote: it must be pushed.
	writeFile(t, filepath.Join(work, "local.pas"), "unit local;\n")
	runGit(t, work, "add", ".")
	runGit(t, work, "commit", "-m", "local")

	cwd := filepath.Join(root, "holder")
	if err := os.MkdirAll(cwd, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.Rename(work, filepath.Join(cwd, "work")); err != nil {
		t.Fatalf("move work: %v", err)
	}
	t.Chdir(cwd)

	captureChunk8Stdout(t, func() { runWorkspacePush(t.Context()) })

	// The bare remote must now point at the local commit.
	out, err := runGitOutput(t, origin, "rev-parse", "main")
	if err != nil {
		t.Fatalf("rev-parse origin: %v", err)
	}
	local, err := runGitOutput(t, filepath.Join(cwd, "work"), "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("rev-parse work: %v", err)
	}
	if out != local {
		t.Errorf("origin HEAD %q != local HEAD %q after push", out, local)
	}

	// A second push with nothing ahead is a no-op.
	captureChunk8Stdout(t, func() { runWorkspacePush(t.Context()) })
}

// runGitOutput runs git in dir and returns its trimmed stdout.
func runGitOutput(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()

	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = gitEnv()
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// TestChunk8WorkspaceStatusCommand covers the four shapes of
// 'boss workspace status': local text, local JSON, manifest text, manifest
// JSON, plus the node collection underneath.
func TestChunk8WorkspaceStatusCommand(t *testing.T) {
	requireGit(t)

	t.Run("local text", chunk8StatusLocalText)
	t.Run("local json", chunk8StatusLocalJSON)
	t.Run("manifest text and json", chunk8StatusManifest)
	t.Run("collect nodes", chunk8StatusCollectNodes)
}

func chunk8StatusLocalText(t *testing.T) {
	cwd := chunk8WorkspaceDir(t)
	t.Chdir(cwd)

	out := captureChunk8Stdout(t, func() {
		runWorkspaceStatusCommand(t.Context(), "", false)
	})
	// chunk8WorkspaceDir holds a root (janus owns modules/), so the
	// argument-less report takes the root topology.
	if !strings.Contains(out, "Workspace Root: janus") ||
		!strings.Contains(out, "fluentquery") {
		t.Errorf("local status should print the root topology, got %q", out)
	}
}

func chunk8StatusLocalJSON(t *testing.T) {
	cwd := chunk8WorkspaceDir(t)
	t.Chdir(cwd)

	out := captureChunk8Stdout(t, func() {
		runWorkspaceStatusCommand(t.Context(), "", true)
	})
	var payload workspaceStatusPayload
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &payload); err != nil {
		t.Fatalf("status --json is not valid JSON %q: %v", out, err)
	}
	if len(payload.Nodes) != 3 {
		t.Errorf("status payload has %d nodes, want 3", len(payload.Nodes))
	}
	if payload.Nodes[0].ID != "janus" || !payload.Nodes[0].Root {
		t.Errorf("the root node should come first: %+v", payload.Nodes[0])
	}
}

// chunk8StatusManifestFixture builds a workspace with a root repo, a pinned
// dependency, and a second dependency declared in the manifest but missing
// on disk, and returns the manifest and its server.
func chunk8StatusManifestFixture(t *testing.T) (WorkspaceManifest, *httptest.Server) {
	home := chunk8Home(t)
	cwd := t.TempDir()
	root := filepath.Join(cwd, "janus")
	initRepo(t, root)
	dep := filepath.Join(root, modulesDirName, "fluentquery")
	initRepo(t, dep)
	runGit(t, dep, "tag", "v1.4.0")
	runGit(t, dep, "checkout", "v1.4.0")

	manifest := chunk8Manifest(filepath.Join(t.TempDir(), "janus.git"),
		ManifestRepo{
			NodeID: "22222222-2222-4222-8222-222222222222",
			Name:   "fluentquery", Slug: "fluentquery",
			Ref: ManifestRef{Kind: refKindTag, Value: "v1.4.0"},
		},
		ManifestRepo{
			NodeID: "33333333-3333-4333-8333-333333333333",
			Name:   "acme/dataengine", Slug: "dataengine",
			Ref: ManifestRef{Kind: refKindTag, Value: "v3.0.0"},
		},
	)
	srv := chunk8ManifestServer(t, manifest)
	writePubPascalConfig(t, home, "token", srv.URL)
	t.Chdir(cwd)
	return manifest, srv
}

func chunk8StatusManifest(t *testing.T) {
	manifest, srv := chunk8StatusManifestFixture(t)
	defer srv.Close()

	id := manifest.Workspace.ID
	out := captureChunk8Stdout(t, func() {
		runWorkspaceStatusCommand(t.Context(), id, false)
	})
	if !strings.Contains(out, "janus (Root)") || !strings.Contains(out, "dataengine") {
		t.Errorf("manifest status text should list root and missing dep, got %q", out)
	}
	if !strings.Contains(out, "missing") {
		t.Errorf("manifest status text should flag the missing dep, got %q", out)
	}

	out = captureChunk8Stdout(t, func() {
		runWorkspaceStatusCommand(t.Context(), id, true)
	})
	var payload workspaceStatusPayload
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &payload); err != nil {
		t.Fatalf("manifest status --json is not valid JSON %q: %v", out, err)
	}
	if len(payload.Nodes) != 3 {
		t.Fatalf("manifest status payload has %d nodes, want 3", len(payload.Nodes))
	}
	if !payload.Nodes[2].Missing || payload.Nodes[2].ID != "dataengine" {
		t.Errorf("third node should be the missing dataengine: %+v", payload.Nodes[2])
	}
	if payload.Nodes[1].Ref != "v1.4.0" || payload.Nodes[1].Branch != "" {
		t.Errorf("pinned dep node wrong: %+v", payload.Nodes[1])
	}
}

func chunk8StatusCollectNodes(t *testing.T) {
	cwd := chunk8WorkspaceDir(t)
	t.Chdir(cwd)

	nodes := collectWorkspaceStatusNodes(t.Context(), "")
	if len(nodes) != 3 {
		t.Fatalf("local nodes = %d, want 3", len(nodes))
	}
	if nodes[0].ID != "janus" || !nodes[0].Root {
		t.Errorf("first node should be the root janus: %+v", nodes[0])
	}

	// manifestRepoDisplayName prefers the manifest name, then the slug,
	// then the fallback.
	if got := manifestRepoDisplayName(ManifestRepo{Name: "acme/fluentquery"}, "fallback"); got != "acme/fluentquery" {
		t.Errorf("display name = %q", got)
	}
	if got := manifestRepoDisplayName(ManifestRepo{Slug: "fluentquery"}, "fallback"); got != "fluentquery" {
		t.Errorf("display name = %q", got)
	}
	if got := manifestRepoDisplayName(ManifestRepo{}, "fallback"); got != "fallback" {
		t.Errorf("display name = %q", got)
	}
}

// TestChunk8NodeStatusText covers the human-readable status words and details.
func TestChunk8NodeStatusText(t *testing.T) {
	cases := []struct {
		node   workspaceStatusNode
		word   string
		detail string
	}{
		{workspaceStatusNode{Missing: true}, "missing", "not cloned in this directory"},
		{workspaceStatusNode{Missing: true, Ref: "v2.0.0"}, "missing", "not cloned in this directory, pinned to v2.0.0"},
		{workspaceStatusNode{Dirty: true}, "dirty", "ref: "},
		{workspaceStatusNode{Ref: "main", Branch: "main"}, "clean", "ref: main"},
		{workspaceStatusNode{Ref: "v1.0.0", Branch: "feature", Ahead: 1, Behind: 2, Writable: true},
			"clean", "ref: v1.0.0, branch: feature (ahead 1, behind 2), writable"},
	}
	for _, tc := range cases {
		if got := nodeStatusWord(tc.node); got != tc.word {
			t.Errorf("nodeStatusWord(%+v) = %q, want %q", tc.node, got, tc.word)
		}
		if got := nodeStatusDetail(tc.node); got != tc.detail {
			t.Errorf("nodeStatusDetail(%+v) = %q, want %q", tc.node, got, tc.detail)
		}
	}

	out := captureChunk8Stdout(t, func() {
		printWorkspaceStatusText(nil)
	})
	if !strings.Contains(out, "No repository found") {
		t.Errorf("empty status text should explain, got %q", out)
	}
}

// TestChunk8DetachedHeadRef covers the detached-HEAD reference resolution.
func TestChunk8DetachedHeadRef(t *testing.T) {
	requireGit(t)

	dir := filepath.Join(t.TempDir(), "janus")
	initRepo(t, dir)
	runGit(t, dir, "checkout", "HEAD~0")

	if got := detachedHeadRef(t.Context(), dir); len(got) != 7 {
		t.Errorf("detached HEAD without a tag should be a short commit id, got %q", got)
	}
	if got := detachedHeadRef(t.Context(), t.TempDir()); got != "" {
		t.Errorf("a non-repo should have no detached ref, got %q", got)
	}

	// parseAheadBehind with non-numeric fields.
	if a, b := parseAheadBehind("x y"); a != 0 || b != 0 {
		t.Errorf("non-numeric counters gave (%d,%d), want (0,0)", a, b)
	}
	if a, b := parseAheadBehind("3 nope"); a != 0 || b != 0 {
		t.Errorf("half-numeric counters gave (%d,%d), want (0,0)", a, b)
	}
}

// TestChunk8WorkspaceList covers 'workspace list' against a fake portal.
func TestChunk8WorkspaceList(t *testing.T) {
	home := chunk8Home(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"workspaces":[` +
			`{"id":"a1","name":"Alpha","extra":1},` +
			`{"id":123},` +
			`{"id":"b2","name":"Beta"}]}`))
	}))
	defer srv.Close()
	writePubPascalConfig(t, home, "token", srv.URL)

	t.Run("text skips malformed entries", func(t *testing.T) {
		out := captureChunk8Stdout(t, func() { runWorkspaceList(t.Context(), false) })
		if !strings.Contains(out, "Workspaces (3)") || !strings.Contains(out, "Alpha") ||
			!strings.Contains(out, "Beta") || !strings.Contains(out, "skipped an entry") {
			t.Errorf("list text wrong: %q", out)
		}
	})

	t.Run("json echoes the payload", func(t *testing.T) {
		out := captureChunk8Stdout(t, func() { runWorkspaceList(t.Context(), true) })
		var payload workspaceListPayload
		if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &payload); err != nil {
			t.Fatalf("list --json is not valid JSON %q: %v", out, err)
		}
		if len(payload.Workspaces) != 3 {
			t.Errorf("list payload has %d workspaces, want 3", len(payload.Workspaces))
		}
		if !strings.Contains(out, `"extra":1`) {
			t.Errorf("list --json should preserve unknown fields, got %q", out)
		}
	})

	t.Run("empty list", func(t *testing.T) {
		empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"workspaces":[]}`))
		}))
		defer empty.Close()
		writePubPascalConfig(t, home, "token", empty.URL)

		out := captureChunk8Stdout(t, func() { runWorkspaceList(t.Context(), false) })
		if !strings.Contains(out, "No workspaces found") {
			t.Errorf("empty list should say so, got %q", out)
		}
	})
}

// TestChunk8WorkspaceSearch covers the public catalog search.
func TestChunk8WorkspaceSearch(t *testing.T) {
	home := chunk8Home(t)

	var seenQuery string
	var seenAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenQuery = r.URL.Query().Get("q")
		seenAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"packages":[{"slug":"janus","name":"Janus"}]}`))
	}))
	defer srv.Close()
	writePubPascalConfig(t, home, "", srv.URL)

	out := captureChunk8Stdout(t, func() { runWorkspaceSearch(t.Context(), "janus") })
	if seenQuery != "janus" {
		t.Errorf("search sent q=%q, want janus", seenQuery)
	}
	if seenAuth != "" {
		t.Errorf("search sent Authorization %q, want none (public catalog)", seenAuth)
	}
	var payload catalogPayload
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &payload); err != nil {
		t.Fatalf("search output is not valid JSON %q: %v", out, err)
	}
	if len(payload.Packages) != 1 {
		t.Errorf("search payload has %d packages, want 1", len(payload.Packages))
	}
}

// TestChunk8GetPortalJSON covers the remaining status mapping of getPortalJSON.
func TestChunk8GetPortalJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte(`{"packages":[]}`))
		case "/bad":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":"upstream down"}`))
		}
	}))
	defer srv.Close()

	body, err := getPortalJSON(t.Context(), srv.URL+"/ok", "")
	if err != nil || string(body) != `{"packages":[]}` {
		t.Errorf("getPortalJSON ok = %q, %v", body, err)
	}
	if _, err := getPortalJSON(t.Context(), srv.URL+"/bad", ""); err == nil ||
		!strings.Contains(err.Error(), "502") || !strings.Contains(err.Error(), "upstream down") {
		t.Errorf("getPortalJSON 502 error = %v, want status and detail", err)
	}
}

// TestChunk8PrintJSONPayload covers the JSON contract writer.
func TestChunk8PrintJSONPayload(t *testing.T) {
	out := captureChunk8Stdout(t, func() {
		printJSONPayload(workspaceListPayload{Workspaces: []json.RawMessage{
			json.RawMessage(`{"id":"a","name":"Alpha"}`),
		}})
	})
	if strings.TrimSpace(out) != `{"workspaces":[{"id":"a","name":"Alpha"}]}` {
		t.Errorf("printJSONPayload wrote %q", out)
	}
}

// TestChunk8PortalErrorDetail covers the error-detail reduction.
func TestChunk8PortalErrorDetail(t *testing.T) {
	cases := []struct {
		body string
		want string
	}{
		{`{"error":"boom"}`, "boom"},
		{`{"message":"oops"}`, "oops"},
		{`plain text`, "plain text"},
		{``, "the portal returned no details"},
		{`{}`, ""},
	}
	for _, tc := range cases {
		if got := portalErrorDetail([]byte(tc.body)); got != tc.want {
			t.Errorf("portalErrorDetail(%q) = %q, want %q", tc.body, got, tc.want)
		}
	}
}
