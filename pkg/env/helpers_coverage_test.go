//nolint:testpackage // Testing internal functions
package env

import (
	"testing"
	"time"
)

func TestConfigAccessor(t *testing.T) {
	cfg := &Configuration{
		DelphiPath:  `C:\Embarcadero\Studio\37.0`,
		GitEmbedded: true,
	}
	acc := NewConfigAccessor(cfg)
	if got := acc.GetDelphiPath(); got != `C:\Embarcadero\Studio\37.0` {
		t.Fatalf("GetDelphiPath() = %q, want %q", got, `C:\Embarcadero\Studio\37.0`)
	}
	if got := acc.GetGitEmbedded(); !got {
		t.Fatal("GetGitEmbedded() = false, want true")
	}

	acc2 := NewConfigAccessor(&Configuration{})
	if got := acc2.GetDelphiPath(); got != "" {
		t.Fatalf("GetDelphiPath() = %q, want empty", got)
	}
	if got := acc2.GetGitEmbedded(); got {
		t.Fatal("GetGitEmbedded() = true, want false")
	}
}

func TestConfiguration_GettersAndSetters(t *testing.T) {
	cfg := &Configuration{
		PurgeTime:           30,
		InternalRefreshRate: 5,
		ConfigVersion:       7,
	}
	if got := cfg.GetPurgeTime(); got != 30 {
		t.Fatalf("GetPurgeTime() = %d, want 30", got)
	}
	if got := cfg.GetInternalRefreshRate(); got != 5 {
		t.Fatalf("GetInternalRefreshRate() = %d, want 5", got)
	}
	if got := cfg.GetConfigVersion(); got != 7 {
		t.Fatalf("GetConfigVersion() = %d, want 7", got)
	}
	if got := cfg.GetDelphiPath(); got != "" {
		t.Fatalf("GetDelphiPath() = %q, want empty", got)
	}
	if got := cfg.GetGitEmbedded(); got {
		t.Fatal("GetGitEmbedded() = true, want false")
	}

	now := time.Now().Truncate(time.Second)
	cfg.SetLastPurge(now)
	if got := cfg.GetLastPurge(); !got.Equal(now) {
		t.Fatalf("GetLastPurge() = %v, want %v", got, now)
	}
	cfg.SetLastInternalUpdate(now)
	if got := cfg.GetLastInternalUpdate(); !got.Equal(now) {
		t.Fatalf("GetLastInternalUpdate() = %v, want %v", got, now)
	}
	cfg.SetConfigVersion(8)
	if got := cfg.GetConfigVersion(); got != 8 {
		t.Fatalf("GetConfigVersion() = %d, want 8 after SetConfigVersion(8)", got)
	}
}
