# Publishing a Package for Boss

This guide is for developers who want to *provide* code through Boss — that
is, make a Delphi or Lazarus library or component available so other projects
can install it as a dependency.

There is no central registry and nothing to upload. A Boss package is a git
repository with a `boss.json` file at its root. Consumers install it straight
from the repository:

```sh
boss install github.com/<owner>/<repo>
```

or by adding it to their `boss.json` and running `boss install`.

## Requirements

### 1. A git repository with a `boss.json` at the root

Boss reads the dependency's `boss.json` from the root of the checked-out
repository (`internal/core/services/installer/core.go`,
`verifyDependencyCompatibility`). The only fields that matter for publishing
are:

```json
{
  "name": "my-library",
  "version": "1.0.0",
  "mainsrc": "src/",
  "projects": [
    "MyLibrary.dproj"
  ],
  "dependencies": {
    "github.com/HashLoad/horse": "^3.0.0"
  }
}
```

- **`name`** and **`version`**: `boss init` always sets these (defaulting to
  the folder name and `1.0.0`). They are the package's identity and the
  version declared in the manifest. Note that when consumers install your
  package, the version they actually get is resolved from your **git tags**,
  not from this field — see "Versioning" below.
- **`mainsrc`**: the folder holding your source files, relative to the
  repository root (default `./src` when created with `boss init`). When a
  consumer builds a project that depends on your package, Boss adds
  `modules/<your-package>/` and `modules/<your-package>/<mainsrc>` to the
  compiler search path — including the `mainsrc` of your transitive
  dependencies, recursively
  (`internal/core/services/compiler/executor.go`, `buildSearchPath`). Put
  your `.pas` files under `mainsrc` so consumers can find them.
- **`projects`**: the Delphi project files (`.dproj`) Boss compiles after
  installing your package, in dependency order. The compiled `.bpl`,
  `.dcp`, `.dcu` and binary artifacts are recorded in the consumer's
  `boss-lock.json` (see [boss-lock.json](boss-lock.md)). If `projects` is
  empty or absent, Boss skips compiling but still manages the dependency,
  and the sources remain usable through `mainsrc`. The build load order is
  written to `modules/.bpl/bpl_order.txt`.
- **`dependencies`**: your package's own dependencies. They are resolved
  transitively, exactly like top-level ones.

All other `boss.json` fields (`description`, `homepage`, `browsingpath`,
`scripts`, `engines`, `toolchain`) are documented in the
[boss.json File Format](../README.md#bossjson-file-format) section of the
README. `engines` lets you declare the compiler/platform your package
needs; a dependency without a `boss.json` declares no constraints.

### 2. Semantic versioning with git tags

Versions come from git tags on your repository — not from the `version`
field in `boss.json`. To publish a version, push a semver tag:

```sh
git tag v1.2.3
git push origin v1.2.3
```

How Boss resolves a consumer's version constraint
(`internal/core/services/installer/core.go`, `getVersion` /
`getVersionSemantic`, and `internal/core/domain/constraint.go`):

- The candidates are all tags **and** branches of your repository whose
  names parse as semver. A leading `v` is accepted and stripped for
  comparison (`v1.2.3` and `1.2.3` are the same version; if both exist, the
  `v`-prefixed tag wins the tie).
- Boss picks the **highest** version satisfying the consumer's constraint
  (`^1.0.0`, `~1.0.0`, `*`, an exact version, or a range such as
  `>=1.0.0 <2.0.0` — see the README section on
  [semantic versioning](../README.md#using-semantic-versioning-to-specify-update-types-your-package-can-accept)).
  Npm-style ranges (`1.0.0 - 2.0.0`) and `.x` wildcards (`1.0.x`) are
  converted automatically.
- If no tag or branch matches the constraint, Boss warns and falls back to
  the `main` (or `master`) branch; if there is no such branch, the install
  fails.

Practical consequences:

- **Tag every release**, and use plain semver (`1.2.3` or `v1.2.3`). Tags
  that are not valid semver (e.g. `release-2026`) are ignored during
  resolution.
- **Do not move or delete a tag** once consumers may have locked it in
  their `boss-lock.json` — the locked version is the tag name, and a
  missing tag forces a fallback.
- A constraint of `*` (or an install with no version at all) resolves to
  the highest available version. When installing with no version
  (`boss install github.com/<owner>/<repo>`), Boss rewrites the consumer's
  `boss.json` entry to `^<resolved version>` after resolving.

### 3. Keep the repository layout stable

Consumers install into `modules/<name>/`, where `<name>` is derived from
your repository URL (`github.com/<owner>/<repo>` →
`github_com_<owner>_<repo>`). Renaming the repository or moving the sources
out of `mainsrc` breaks existing consumers' search paths and lock entries,
so treat the repo path and the `mainsrc` folder as part of your public
interface.

## Checklist before publishing

1. `boss.json` at the repository root, with `name`, `version` and `mainsrc`.
2. Sources under `mainsrc/`; `.dproj` files listed in `projects` if the
   package needs compiling.
3. At least one semver tag pushed (e.g. `v1.0.0`).
4. Sanity check from a clean checkout:
   ```sh
   git clone https://github.com/<owner>/<repo>.git
   cd <repo>
   boss install   # installs your own dependencies, if any
   ```
   and, as a consumer, in an empty project:
   ```sh
   boss init
   boss install github.com/<owner>/<repo>
   ```

## Private repositories

Boss clones dependencies with git, using the credentials configured for the
host (see `boss logout <host>` to remove saved credentials for a private
repository or registry). No separate publishing step is needed for private
packages — the repository URL is the package address.

## See also

- [boss.json File Format](../README.md#bossjson-file-format) — the full
  manifest reference.
- [boss-lock.json](boss-lock.md) — what consumers record when they install
  your package, and how Boss detects changes.
