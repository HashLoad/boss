//go:build !windows

package installer

import (
	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/pkg/env"
	"github.com/hashload/boss/pkg/msg"
)

// GlobalInstall installs dependencies globally (Unix implementation).
func GlobalInstall(config env.ConfigProvider, options InstallOptions, pkg *domain.Package) {
	args, err := NormalizeInstallArgs(options.Args)
	if err != nil {
		msg.Die("❌ %s", err)
	}
	options.Args = args
	EnsureDependency(pkg, args)
	if err := DoInstall(config, options, pkg); err != nil {
		msg.Die("❌ %s", err)
	}
	msg.Err("❌ Cannot install global packages on this platform, only build and install local")
}
