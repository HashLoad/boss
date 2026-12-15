package crypto_test

import (
	"crypto/md5"
	"encoding/hex"
	"testing"

	"github.com/hashload/boss/utils/crypto"
)

func TestGetMachineID_NonEmpty(t *testing.T) {
	if id := crypto.GetMachineID(); id == "" {
		t.Fatal("GetMachineID() returned an empty ID")
	}
}

func TestMachineKey_DerivedFromMachineID(t *testing.T) {
	id := crypto.GetMachineID()
	key := crypto.MachineKey()
	if len(key) == 0 {
		t.Fatal("MachineKey() returned an empty key")
	}
	wantLen := len(id)
	if wantLen > 16 {
		wantLen = 16
	}
	if len(key) != wantLen {
		t.Fatalf("len(MachineKey()) = %d, want %d (machine ID length %d)", len(key), wantLen, len(id))
	}
	if string(key) != id[:wantLen] {
		t.Fatalf("MachineKey() = %q, want the first %d bytes of the machine ID", string(key), wantLen)
	}
}

func TestMd5MachineID(t *testing.T) {
	got := crypto.Md5MachineID()
	if len(got) != 32 {
		t.Fatalf("Md5MachineID() = %q (len %d), want 32 hex characters", got, len(got))
	}
	if _, err := hex.DecodeString(got); err != nil {
		t.Fatalf("Md5MachineID() = %q, not valid hex: %v", got, err)
	}
	want := md5.Sum([]byte(crypto.GetMachineID()))
	if got != hex.EncodeToString(want[:]) {
		t.Fatalf("Md5MachineID() = %q, want md5(machine ID) = %q", got, hex.EncodeToString(want[:]))
	}
}
