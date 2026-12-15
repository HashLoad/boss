// Package upgrade provides functionality for self-updating the Boss CLI.
// It downloads the latest release from GitHub and replaces the running executable.
package upgrade

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/hashload/boss/internal/version"
	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/msg"
	"github.com/minio/selfupdate"
)

const (
	githubOrganization = "HashLoad"
	githubRepository   = "boss"
)

// BossUpgrade performs the self-update of the boss executable.
// It checks for the latest release on GitHub, downloads it, and applies the update.
func BossUpgrade(preRelease bool) error {
	releases, err := getBossReleases()
	if err != nil {
		return fmt.Errorf("failed to get boss releases: %w", err)
	}

	release, err := findLatestRelease(releases, preRelease)
	if err != nil {
		return fmt.Errorf("failed to find latest boss release: %w", err)
	}

	asset, err := findAsset(release)
	if err != nil {
		return err
	} else if asset == nil {
		return errors.New("no asset found")
	}

	if release.GetTagName() == version.Get().Version {
		msg.Info(consts.StatusMsgAlreadyUpToDate)
		return nil
	}

	file, err := downloadAsset(asset)
	if err != nil {
		return err
	}

	defer func() { _ = file.Close() }()
	defer func() { _ = os.Remove(file.Name()) }()

	buff, err := getAssetFromFile(file, getAssetName())
	if err != nil {
		return fmt.Errorf("failed to get asset from zip: %w", err)
	}

	err = apply(buff)
	if err != nil {
		return fmt.Errorf("failed to apply update: %w", err)
	}

	msg.Success("✅ Update applied successfully to %s", *release.TagName)
	return nil
}

// apply applies the update.
func apply(buff []byte) error {
	ex, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to get executable path: %w", err)
	}
	exePath, _ := filepath.Abs(ex)

	return selfupdate.Apply(bytes.NewBuffer(buff), selfupdate.Options{
		OldSavePath: fmt.Sprintf("%s_bkp", exePath),
		TargetPath:  exePath,
	})
}

// goosWindows is the GOOS value for Windows, shared by the GoReleaser
// asset naming and the archive layout below.
const goosWindows = "windows"

// getAssetName returns the release asset name as produced by GoReleaser
// (see the name_template in .goreleaser.yaml).
func getAssetName() string {
	ext := "tar.gz"
	if runtime.GOOS == goosWindows {
		ext = "zip"
	}

	return fmt.Sprintf("boss_%s_%s.%s", goReleaserOS(runtime.GOOS), goReleaserArch(runtime.GOARCH), ext)
}

// goReleaserOS maps runtime.GOOS to the title-cased OS used in GoReleaser asset names.
func goReleaserOS(goos string) string {
	switch goos {
	case goosWindows:
		return "Windows"
	case "darwin":
		return "Darwin"
	case "linux":
		return "Linux"
	default:
		return goos
	}
}

// goReleaserArch maps runtime.GOARCH to the arch used in GoReleaser asset names.
func goReleaserArch(goarch string) string {
	switch goarch {
	case "amd64":
		return "x86_64"
	case "386":
		return "i386"
	default:
		return goarch
	}
}
