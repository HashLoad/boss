//nolint:testpackage // Testing internal command registration
package config

import (
	"testing"

	"github.com/spf13/cobra"
)

// TestRegisterConfigCommand tests config command registration.
func TestRegisterConfigCommand(t *testing.T) {
	root := &cobra.Command{Use: "boss"}

	RegisterConfigCommand(root)

	// Find config command
	var configCmd *cobra.Command
	for _, cmd := range root.Commands() {
		if cmd.Use == "config" {
			configCmd = cmd
			break
		}
	}

	if configCmd == nil {
		t.Fatal("Config command not found")
	}

	if configCmd.Short == "" {
		t.Error("Config command should have a short description")
	}

	// Check subcommands exist
	subcommands := configCmd.Commands()
	if len(subcommands) == 0 {
		t.Error("Config command should have subcommands")
	}
}

// TestConfigSubcommands tests config subcommand structure.
func TestConfigSubcommands(t *testing.T) {
	root := &cobra.Command{Use: "boss"}
	RegisterConfigCommand(root)

	var configCmd *cobra.Command
	for _, cmd := range root.Commands() {
		if cmd.Use == "config" {
			configCmd = cmd
			break
		}
	}

	if configCmd == nil {
		t.Fatal("Config command not found")
	}

	expectedSubcommands := []string{"alias", "delphi", "git"}
	foundSubcommands := make(map[string]bool)

	for _, cmd := range configCmd.Commands() {
		foundSubcommands[cmd.Use] = true
	}

	for _, expected := range expectedSubcommands {
		if !foundSubcommands[expected] {
			t.Errorf("Expected subcommand '%s' not found", expected)
		}
	}
}

// TestConfigAliasSubcommands tests the alias subcommand structure.
func TestConfigAliasSubcommands(t *testing.T) {
	root := &cobra.Command{Use: "boss"}
	RegisterConfigCommand(root)

	var configCmd *cobra.Command
	for _, cmd := range root.Commands() {
		if cmd.Use == "config" {
			configCmd = cmd
			break
		}
	}

	if configCmd == nil {
		t.Fatal("Config command not found")
	}

	var aliasCmd *cobra.Command
	for _, cmd := range configCmd.Commands() {
		if cmd.Use == "alias" {
			aliasCmd = cmd
			break
		}
	}

	if aliasCmd == nil {
		t.Fatal("Alias command not found")
	}

	expectedSubcommands := []string{"add <name> <url>", "list", "remove <name>"}
	foundSubcommands := make(map[string]bool)

	for _, cmd := range aliasCmd.Commands() {
		foundSubcommands[cmd.Use] = true
	}

	for _, expected := range expectedSubcommands {
		if !foundSubcommands[expected] {
			t.Errorf("Expected alias subcommand '%s' not found", expected)
		}
	}
}

// TestMaskCredentials tests that credentials embedded in a URL are masked.
func TestMaskCredentials(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "https url with credentials is masked",
			input:    "https://user:secret@bitbucket.org/org/repo.git",
			expected: "https://***@bitbucket.org/org/repo.git",
		},
		{
			name:     "https url without credentials is unchanged",
			input:    "https://github.com/hashload/horse.git",
			expected: "https://github.com/hashload/horse.git",
		},
		{
			name:     "ssh url is unchanged",
			input:    "git@github.com:myorg/mylib.git",
			expected: "git@github.com:myorg/mylib.git",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := maskCredentials(tt.input); got != tt.expected {
				t.Errorf("maskCredentials(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}
