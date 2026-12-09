package service

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

type TenantServices struct {
	Remix *RemixService
	TTS   *TTSService
}

type TenantRegistry struct {
	dataDir   string
	modelsDir string
	mu        sync.Mutex
	tenants   map[string]*TenantServices
}

func NewTenantRegistry(dataDir, modelsDir string) (*TenantRegistry, error) {
	usersDir := filepath.Join(dataDir, "users")
	if err := os.MkdirAll(usersDir, 0700); err != nil {
		return nil, fmt.Errorf("create account data directory: %w", err)
	}
	return &TenantRegistry{
		dataDir:   usersDir,
		modelsDir: modelsDir,
		tenants:   make(map[string]*TenantServices),
	}, nil
}

func (r *TenantRegistry) ForUser(userID string) (*TenantServices, error) {
	if !validUserID(userID) {
		return nil, fmt.Errorf("invalid account identifier")
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if tenant, ok := r.tenants[userID]; ok {
		return tenant, nil
	}

	userDir := filepath.Join(r.dataDir, userID)
	uploadDir := filepath.Join(userDir, "uploads")
	outputDir := filepath.Join(userDir, "outputs")
	ttsDir := filepath.Join(userDir, "tts")
	voicesDir := filepath.Join(userDir, "voices")
	for _, directory := range []string{userDir, uploadDir, outputDir, ttsDir, voicesDir} {
		if err := os.MkdirAll(directory, 0700); err != nil {
			return nil, fmt.Errorf("create account data directory: %w", err)
		}
	}

	ttsService := NewTTSServiceWithDirectories(ttsDir, voicesDir, r.modelsDir)
	ffmpegService := NewFFmpegService(outputDir)
	remixService := NewRemixService(uploadDir, outputDir, ffmpegService, ttsService)
	tenant := &TenantServices{Remix: remixService, TTS: ttsService}
	r.tenants[userID] = tenant
	return tenant, nil
}

func (r *TenantRegistry) UserIDs() ([]string, error) {
	entries, err := os.ReadDir(r.dataDir)
	if err != nil {
		return nil, fmt.Errorf("list account workspaces: %w", err)
	}
	userIDs := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || !validUserID(entry.Name()) {
			continue
		}
		userIDs = append(userIDs, entry.Name())
	}
	return userIDs, nil
}

func validUserID(userID string) bool {
	if len(userID) != 32 {
		return false
	}
	_, err := hex.DecodeString(userID)
	return err == nil
}
