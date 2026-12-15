package consts_test

import (
	"testing"

	"github.com/hashload/boss/pkg/consts"
)

func TestPlatform_String(t *testing.T) {
	if got := consts.PlatformWin64.String(); got != "Win64" {
		t.Fatalf("PlatformWin64.String() = %q, want %q", got, "Win64")
	}
	if got := consts.Platform("Custom").String(); got != "Custom" {
		t.Fatalf("Platform(\"Custom\").String() = %q, want %q", got, "Custom")
	}
}

func TestPlatform_IsValid(t *testing.T) {
	valid := []consts.Platform{
		consts.PlatformWin32, consts.PlatformWin64,
		consts.PlatformOSX32, consts.PlatformOSX64, consts.PlatformOSXArm64,
		consts.PlatformLinux64, consts.PlatformAndroid, consts.PlatformAndroid64,
		consts.PlatformiOSDevice32, consts.PlatformiOSDevice64,
		consts.PlatformiOSSimulator, consts.PlatformiOSSimARM64,
	}
	for _, p := range valid {
		if !p.IsValid() {
			t.Errorf("Platform %q should be valid", p)
		}
	}

	invalid := []consts.Platform{"", "win32", "Win", "Windows", "Linux", "OSX", "Win32 "}
	for _, p := range invalid {
		if p.IsValid() {
			t.Errorf("Platform %q should not be valid", p)
		}
	}
}

func TestDefaultPlatform(t *testing.T) {
	if got := consts.DefaultPlatform(); got != consts.PlatformWin32 {
		t.Fatalf("DefaultPlatform() = %q, want %q", got, consts.PlatformWin32)
	}
	if !consts.DefaultPlatform().IsValid() {
		t.Fatal("DefaultPlatform() should be a valid platform")
	}
}
