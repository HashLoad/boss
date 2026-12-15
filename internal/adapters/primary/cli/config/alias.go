// Package config provides project alias configuration commands.
package config

import (
	"regexp"
	"sort"
	"strings"

	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
	"github.com/spf13/cobra"
)

// aliasNamePattern matches a valid alias name: a bare project name, without
// slashes, URL schemes or version separators.
var aliasNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// aliasCmd registers the alias command.
//
// Aliases are stored in the global configuration file (boss.cfg.json) and
// let `boss install <alias>` resolve to a repository URL, like the built-in
// `horse` shortcut does for github.com/hashload/horse:
//
//	boss config alias add ormbr https://gabrielbaltazar@bitbucket.org/isaquepinheiro/ormbr.git
//	boss install ormbr
//
// An alias wins over the built-in github.com/hashload/ fallback for a bare
// name. Adding an alias that already exists fails instead of overwriting it;
// remove it first. The URL is stored exactly as given, and never printed back
// with its credentials: `alias add` does not echo the URL and `alias list`
// masks the userinfo part of URLs.
func aliasCmd(root *cobra.Command) {
	aliasCmd := &cobra.Command{
		Use:   "alias",
		Short: "Manage project aliases",
		Long: `Register short names for projects, so they can be installed by alias:

  boss config alias add ormbr https://gabrielbaltazar@bitbucket.org/isaquepinheiro/ormbr.git
  boss install ormbr

Aliases are stored in the global configuration and also apply to
boss update of an aliased dependency.`,
	}

	add := &cobra.Command{
		Use:   "add <name> <url>",
		Short: "Register a project alias",
		Example: `  boss config alias add ormbr https://gabrielbaltazar@bitbucket.org/isaquepinheiro/ormbr.git
  boss config alias add mylib git@github.com:myorg/mylib.git`,
		Args: cobra.ExactArgs(2),
		Run: func(_ *cobra.Command, args []string) {
			addAlias(args[0], args[1])
		},
	}

	list := &cobra.Command{
		Use:     "list",
		Short:   "List registered project aliases",
		Aliases: []string{"ls"},
		Args:    cobra.NoArgs,
		Run: func(_ *cobra.Command, _ []string) {
			listAliases()
		},
	}

	remove := &cobra.Command{
		Use:     "remove <name>",
		Short:   "Remove a project alias",
		Aliases: []string{"rm", "delete"},
		Args:    cobra.ExactArgs(1),
		Run: func(_ *cobra.Command, args []string) {
			removeAlias(args[0])
		},
	}

	aliasCmd.AddCommand(add)
	aliasCmd.AddCommand(list)
	aliasCmd.AddCommand(remove)

	root.AddCommand(aliasCmd)
}

// addAlias registers a new alias. It fails if the name is invalid or already
// registered, so an existing alias is never silently overwritten.
func addAlias(name, url string) {
	if !aliasNamePattern.MatchString(name) {
		msg.Die("Invalid alias name %q: use a bare name, without slashes, URLs or version suffixes", name)
	}

	config := env.GlobalConfiguration()
	if _, exists := config.ResolveAlias(name); exists {
		msg.Die("Alias %q already exists. Remove it first with: boss config alias remove %s", name, name)
	}

	if config.Aliases == nil {
		config.Aliases = make(map[string]string)
	}
	config.Aliases[name] = url
	config.SaveConfiguration()

	msg.Success("Alias %q registered. Use it with: boss install %s", name, name)
}

// listAliases prints the registered aliases, sorted by name.
func listAliases() {
	aliases := env.GlobalConfiguration().Aliases
	if len(aliases) == 0 {
		msg.Info("No project aliases registered. Add one with: boss config alias add <name> <url>")
		return
	}

	names := make([]string, 0, len(aliases))
	for name := range aliases {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		msg.Info("  %s -> %s", name, maskCredentials(aliases[name]))
	}
}

// removeAlias deletes an alias. It fails if the alias does not exist.
func removeAlias(name string) {
	config := env.GlobalConfiguration()
	if _, exists := config.ResolveAlias(name); !exists {
		msg.Die("Alias %q does not exist", name)
	}

	delete(config.Aliases, name)
	config.SaveConfiguration()

	msg.Success("Alias %q removed", name)
}

// maskCredentials hides the userinfo (username/password) of a URL, so a
// credential embedded in an alias URL is never printed to the terminal.
func maskCredentials(url string) string {
	if i := strings.Index(url, "://"); i != -1 {
		rest := url[i+3:]
		if j := strings.LastIndex(rest, "@"); j != -1 {
			return url[:i+3] + "***@" + rest[j+1:]
		}
	}
	return url
}
