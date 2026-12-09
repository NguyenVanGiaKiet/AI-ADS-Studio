package service

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestTenantRegistryKeepsAccountServicesAndFilesSeparate(t *testing.T) {
	registry, err := NewTenantRegistry(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatalf("create tenant registry: %v", err)
	}

	first, err := registry.ForUser(strings.Repeat("a", 32))
	if err != nil {
		t.Fatalf("create first tenant: %v", err)
	}
	second, err := registry.ForUser(strings.Repeat("b", 32))
	if err != nil {
		t.Fatalf("create second tenant: %v", err)
	}
	if first == second || first.Remix == second.Remix || first.TTS == second.TTS {
		t.Fatal("account services are shared between users")
	}
	if filepath.Clean(first.Remix.OutputDir) == filepath.Clean(second.Remix.OutputDir) ||
		filepath.Clean(first.Remix.UploadDir) == filepath.Clean(second.Remix.UploadDir) ||
		filepath.Clean(first.TTS.CustomVoicesDir) == filepath.Clean(second.TTS.CustomVoicesDir) {
		t.Fatal("account data directories are shared between users")
	}
}

func TestTenantRegistryRejectsUnsafeUserIDs(t *testing.T) {
	registry, err := NewTenantRegistry(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatalf("create tenant registry: %v", err)
	}
	if _, err := registry.ForUser(".."); err == nil {
		t.Fatal("unsafe user ID was accepted")
	}
}
