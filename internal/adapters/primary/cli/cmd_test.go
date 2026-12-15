//nolint:testpackage // Testing internal command registration
package cli

import (
	"bytes"
	"testing"

	"github.com/spf13/cobra"
)

// TestRootCommand tests the root command structure.
func TestRootCommand(t *testing.T) {
	// We can't directly test Execute() as it calls os.Exit
	// But we can test the command registration

	// Create a mock root command to test command registration
	root := &cobra.Command{
		Use:   "boss",
		Short: "Dependency Manager for Delphi",
	}

	// Test that commands can be registered without panic
	t.Run("register commands", func(t *testing.T) {
		// These should not panic
		versionCmdRegister(root)
		pubpascalCmdRegister(root)

		// Verify command was added
		if root.Commands() == nil {
			t.Error("Expected commands to be registered")
		}
	})
}

// TestVersionCommand tests the version command.
func TestVersionCommand(t *testing.T) {
	root := &cobra.Command{Use: "boss"}
	versionCmdRegister(root)

	// Find the version command
	var versionCmd *cobra.Command
	for _, cmd := range root.Commands() {
		if cmd.Use == cmdNameVersion {
			versionCmd = cmd
			break
		}
	}

	if versionCmd == nil {
		t.Fatal("Version command not found")
	}

	// Test command properties
	if versionCmd.Short == "" {
		t.Error("Version command should have a short description")
	}

	// Test aliases
	if len(versionCmd.Aliases) == 0 {
		t.Error("Version command should have aliases")
	}

	hasVAlias := false
	for _, alias := range versionCmd.Aliases {
		if alias == "v" {
			hasVAlias = true
			break
		}
	}
	if !hasVAlias {
		t.Error("Version command should have 'v' alias")
	}
}

// TestInstallCommand tests the install command registration.
func TestInstallCommand(t *testing.T) {
	root := &cobra.Command{Use: "boss"}
	installCmdRegister(root)

	// Find the install command
	var installCmd *cobra.Command
	for _, cmd := range root.Commands() {
		if cmd.Use == "install" {
			installCmd = cmd
			break
		}
	}

	if installCmd == nil {
		t.Fatal("Install command not found")
	}

	// Test aliases
	expectedAliases := map[string]bool{"i": false, "add": false}
	for _, alias := range installCmd.Aliases {
		if _, ok := expectedAliases[alias]; ok {
			expectedAliases[alias] = true
		}
	}

	for alias, found := range expectedAliases {
		if !found {
			t.Errorf("Install command should have '%s' alias", alias)
		}
	}

	// Test flags
	noSaveFlag := installCmd.Flags().Lookup("no-save")
	if noSaveFlag == nil {
		t.Error("Install command should have --no-save flag")
	}

	quietFlag := installCmd.Flags().Lookup("quiet")
	if quietFlag == nil {
		t.Fatal("Install command should have --quiet flag")
	}
	if quietFlag.Shorthand != "q" {
		t.Errorf("Install --quiet flag should have -q shorthand, got %q", quietFlag.Shorthand)
	}
	if quietFlag.DefValue != "false" {
		t.Errorf("Install --quiet flag should default to false, got %q", quietFlag.DefValue)
	}
}

// TestInstallQuietFlagParsing tests that -q/--quiet parses to true.
func TestInstallQuietFlagParsing(t *testing.T) {
	for _, args := range [][]string{{"-q"}, {"--quiet"}} {
		root := &cobra.Command{Use: "boss"}
		installCmdRegister(root)
		installCmd := findCommand(root, "install")
		if installCmd == nil {
			t.Fatal("Install command not found")
		}

		if err := installCmd.ParseFlags(args); err != nil {
			t.Fatalf("ParseFlags(%v) should not error: %v", args, err)
		}

		quiet, err := installCmd.Flags().GetBool("quiet")
		if err != nil {
			t.Fatalf("GetBool(quiet) should not error: %v", err)
		}
		if !quiet {
			t.Errorf("ParseFlags(%v) should set quiet to true", args)
		}
	}
}

// TestUpdateCommand tests the update command registration.
func TestUpdateCommand(t *testing.T) {
	root := &cobra.Command{Use: "boss"}
	updateCmdRegister(root)

	updateCmd := findCommand(root, "update")
	if updateCmd == nil {
		t.Fatal("Update command not found")
	}

	hasUpAlias := false
	for _, alias := range updateCmd.Aliases {
		if alias == "up" {
			hasUpAlias = true
			break
		}
	}
	if !hasUpAlias {
		t.Error("Update command should have 'up' alias")
	}

	selectFlag := updateCmd.Flags().Lookup("select")
	if selectFlag == nil {
		t.Error("Update command should have --select flag")
	} else if selectFlag.Shorthand != "s" {
		t.Errorf("Update --select flag should have -s shorthand, got %q", selectFlag.Shorthand)
	}

	quietFlag := updateCmd.Flags().Lookup("quiet")
	if quietFlag == nil {
		t.Fatal("Update command should have --quiet flag")
	}
	if quietFlag.Shorthand != "q" {
		t.Errorf("Update --quiet flag should have -q shorthand, got %q", quietFlag.Shorthand)
	}
	if quietFlag.DefValue != "false" {
		t.Errorf("Update --quiet flag should default to false, got %q", quietFlag.DefValue)
	}

	if err := updateCmd.ParseFlags([]string{"-q"}); err != nil {
		t.Fatalf("ParseFlags(-q) should not error: %v", err)
	}
	quiet, err := updateCmd.Flags().GetBool("quiet")
	if err != nil {
		t.Fatalf("GetBool(quiet) should not error: %v", err)
	}
	if !quiet {
		t.Error("ParseFlags(-q) should set quiet to true")
	}
}

// TestCommandHelp tests that commands have proper help text.
func TestCommandHelp(t *testing.T) {
	root := &cobra.Command{Use: "boss"}

	// Register all commands
	versionCmdRegister(root)
	installCmdRegister(root)
	pubpascalCmdRegister(root)
	craCmdRegister(root)

	for _, cmd := range root.Commands() {
		t.Run(cmd.Use, func(t *testing.T) {
			if cmd.Short == "" {
				t.Errorf("Command %s should have a short description", cmd.Use)
			}
			if cmd.Long == "" {
				t.Errorf("Command %s should have a long description", cmd.Use)
			}
		})
	}
}

// TestCommandOutput captures command output for testing.
func captureOutput(cmd *cobra.Command, args []string) (string, error) {
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs(args)

	err := cmd.Execute()
	return buf.String(), err
}

// TestRootHelp tests that root command shows help.
func TestRootHelp(t *testing.T) {
	root := &cobra.Command{
		Use:   "boss",
		Short: "Dependency Manager for Delphi",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}

	output, err := captureOutput(root, []string{})
	if err != nil {
		t.Errorf("Root command should not error: %v", err)
	}

	if output == "" {
		t.Error("Root command should produce help output")
	}
}

// findCommand returns the direct sub-command of parent with the given name.
func findCommand(parent *cobra.Command, name string) *cobra.Command {
	for _, cmd := range parent.Commands() {
		if cmd.Name() == name {
			return cmd
		}
	}

	return nil
}

// assertSubcommands reports every expected sub-command missing from parent.
func assertSubcommands(t *testing.T, parent *cobra.Command, label string, names []string) {
	t.Helper()

	for _, name := range names {
		if findCommand(parent, name) == nil {
			t.Errorf("%s subcommand '%s' not found", label, name)
		}
	}
}

// TestPubPascalCommands tests that the PubPascal commands are registered correctly.
func TestPubPascalCommands(t *testing.T) {
	root := &cobra.Command{Use: "boss"}
	pubpascalCmdRegister(root)

	// Check workspace command and its subcommands
	workspaceCmd := findCommand(root, "workspace")
	if workspaceCmd == nil {
		t.Fatal("Workspace command not found")
	}
	// list/search/diff/pull/commit are the sub-commands the PubPascal desktop
	// app and the RAD Studio (OTA) plugin spawn. While they were missing, cobra
	// answered "boss workspace pull" by printing the workspace help and exiting
	// 0, which the app read as a successful pull.
	assertSubcommands(t, workspaceCmd, "Workspace", []string{
		"clone", "status", "update", "push",
		"list", "search", "diff", "pull", "commit",
	})

	// Check pkg command and root commands
	pkgCmd := findCommand(root, "pkg")
	if pkgCmd == nil {
		t.Fatal("Pkg command not found")
	}
	if findCommand(root, "sbom") == nil {
		t.Error("Root command 'sbom' not found")
	}

	// Check pkg subcommands
	assertSubcommands(t, pkgCmd, "Pkg", []string{"spec"})
}
