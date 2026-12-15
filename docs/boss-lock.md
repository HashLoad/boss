# boss-lock.json

`boss-lock.json` is the lock file Boss generates next to your `boss.json` when you
run `boss install`. It records exactly which version of each dependency was
installed, and a content hash of each installed dependency, so that later
installs can tell whether anything changed and reproduce the same result.

Commit `boss-lock.json` to version control. Do not edit it by hand — delete it
and run `boss install` again to regenerate it.

> The old lock file name was `boss.lock`. When Boss loads a lock file, it
> automatically renames `boss.lock` to `boss-lock.json` if the old file exists
> (`internal/adapters/secondary/repository/lock_repository.go`,
> `MigrateOldFormat`).

## Format

```json
{
	"hash": "d41d8cd98f00b204e9800998ecf8427e",
	"updated": "2026-12-15T10:00:00-03:00",
	"installedModules": {
		"github.com/hashload/horse": {
			"name": "github_com_HashLoad_horse",
			"version": "v3.0.0",
			"hash": "9f86d081884c7d659a2feaa0c55ad015",
			"artifacts": {
				"bin": [],
				"bpl": ["Horse.bpl"],
				"dcp": ["Horse.dcp"],
				"dcu": []
			}
		}
	}
}
```

The file is written with tab indentation and `0600` permissions
(`FileLockRepository.Save`).

## Fields

### `hash` (top level)

The MD5 hex digest of the package name, computed when an empty lock is
created (`createEmptyLock` in
`internal/adapters/secondary/repository/lock_repository.go`).

In practice this is always the MD5 of the empty string,
`d41d8cd98f00b204e9800998ecf8427e`, because the only call site
(`Load`, when no lock file exists yet) passes `""` as the package name. The
field is never updated afterwards — nothing in the codebase assigns a new
value to it — so do not read any meaning into it beyond "this lock file was
created fresh".

This also answers the question "where does the first hash in
`boss-lock.json` come from?" (issue #121): it is the MD5 of `""`.

### `updated`

An [RFC 3339](https://www.rfc-editor.org/rfc/rfc3339) timestamp, refreshed to
the current time on every save.

### `installedModules`

A map of installed dependencies, keyed by the dependency's repository string
in lowercase (e.g. `"github.com/hashload/horse"`). Each entry has:

- **`name`**: the collision-free folder name of the dependency under
  `modules/`, derived from its repository URL: protocol, credentials and a
  trailing `.git` are stripped, path segments are joined with `_`, and dots
  are replaced with `_` (e.g. `github.com/HashLoad/horse` →
  `github_com_HashLoad_horse`). See `Dependency.Name()` in
  `internal/core/domain/dependency.go`.
- **`version`**: the resolved reference that was checked out — usually the
  git tag short name (e.g. `v3.0.0`), or a branch name when Boss fell back
  to a branch (see [Publishing a Package for Boss](publishing-a-package.md)).
- **`hash`**: the content hash of the installed dependency directory (see
  below).
- **`artifacts`**: the compiled artifacts Boss recorded for the dependency
  after building it — file names (not paths) grouped by kind: `bin`, `bpl`,
  `dcp`, `dcu`. The lists are collected by the compiler service after it
  builds the dependency's `projects` from its `boss.json`
  (`internal/core/services/compiler/artifacts.go`). They are empty when the
  dependency has no `projects` to compile.

## How the per-dependency `hash` is built

Each dependency's `hash` is the directory hash computed by `utils.HashDir`
(`utils/hash.go`) over the installed folder (`modules/<name>/`):

1. Walk the directory in lexical order.
2. For every file encountered, compute the MD5 hex digest of its contents.
3. Concatenate those digests onto the prefix `b:`.
4. Take the MD5 hex digest of that whole string.

Note that only file *contents* are hashed, not file names or paths, and the
hash covers everything under the installed folder. MD5 is used here purely
as a change-detection checksum, not for security.

## When Boss decides a dependency needs updating

On `boss install`, `LockService.NeedUpdate`
(`internal/core/services/lock/lock_service.go`) reinstalls a dependency when
any of these is true:

- it is not in `installedModules` yet;
- its directory under `modules/` no longer exists;
- its current directory hash differs from the locked `hash` (files were
  modified, added or removed after install);
- the requested version is newer than the locked `version` (compared with
  semver; for non-semver versions, any difference counts);
- any file listed in `artifacts` is missing from disk.

Otherwise the installed copy is reused as-is.

## See also

- [boss.json File Format](../README.md#bossjson-file-format) — the manifest
  format, including `dependencies`.
- [Publishing a Package for Boss](publishing-a-package.md) — how versions
  are resolved from git tags, and what a package author needs to provide.
