// Package scripts provides functionality for running custom scripts defined in boss.json.
// It executes shell commands and captures their output for display.
package scripts

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os/exec"

	"github.com/hashload/boss/pkg/msg"
	"github.com/hashload/boss/pkg/pkgmanager"
)

// RunCmd executes a command with the given arguments.
func RunCmd(name string, args ...string) {
	//nolint:lll // #nosec comment makes line long
	cmd := exec.CommandContext(context.Background(), name, args...) // #nosec G204 -- Executing user-defined script from boss.json
	cmdReader, err := cmd.StdoutPipe()
	cmdErr, _ := cmd.StderrPipe()
	if err != nil {
		msg.Err("❌ Error creating StdoutPipe for Cmd", err)
		return
	}
	merged := io.MultiReader(cmdReader, cmdErr)
	scanner := bufio.NewScanner(merged)
	go func() {
		for scanner.Scan() {
			text := scanner.Text()
			msg.Info("%s\n", text)
		}
	}()

	err = cmd.Start()
	if err != nil {
		msg.Err("❌ Error starting Cmd", err)
		return
	}

	err = cmd.Wait()
	if err != nil {
		msg.Err("❌ Error waiting for Cmd", err)
		return
	}
}

// Run executes a script defined in the package.
// It returns an error instead of exiting the process when the package
// has no scripts or the requested script does not exist.
func Run(args []string) error {
	if len(args) == 0 {
		return errors.New("no script name provided")
	}
	packageData, err := pkgmanager.LoadPackage()
	if err != nil {
		return err
	}
	if packageData.Scripts == nil {
		return errors.New("script not exists")
	}
	command, ok := packageData.Scripts[args[0]]
	if !ok {
		return errors.New("script not exists")
	}
	RunCmd(command, args[1:]...)
	return nil
}
