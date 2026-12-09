package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ai-ads-studio/backend/internal/auth"
	"ai-ads-studio/backend/internal/billing"
	"ai-ads-studio/backend/internal/handler"
	"ai-ads-studio/backend/internal/service"
)

func TestNewAccountsReceiveSignupTokensInEveryEnvironment(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), "accounts.sqlite")
	accountStore, err := auth.NewStore(databasePath)
	if err != nil {
		t.Fatalf("create account store: %v", err)
	}
	defer accountStore.Close()
	billingStore, err := billing.NewStore(databasePath)
	if err != nil {
		t.Fatalf("create billing store: %v", err)
	}
	defer billingStore.Close()

	register := func(email string) auth.User {
		request := httptest.NewRequest(http.MethodPost, "/api/auth/register", bytes.NewBufferString(
			`{"displayName":"Dev","email":"`+email+`","password":"correct-horse-42"}`,
		))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		accountStore.RegisterWithProvisioner(response, request, func(ctx context.Context, tx *sql.Tx, user auth.User) error {
			return billing.GrantSignupFreeTokens(ctx, tx, user.ID)
		})
		if response.Code != http.StatusCreated {
			t.Fatalf("registration status = %d, want %d: %s", response.Code, http.StatusCreated, response.Body.String())
		}
		var payload struct {
			Data auth.User `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode registration response: %v", err)
		}
		return payload.Data
	}

	testUser := register("dev-test@example.com")
	otherUser := register("other@example.com")
	for _, userID := range []string{testUser.ID, otherUser.ID} {
		balance, err := billingStore.Summary(context.Background(), userID)
		if err != nil {
			t.Fatalf("read account balance: %v", err)
		}
		if balance.TokensAvailable != billing.SignupFreeTokens {
			t.Fatalf("account %s has %d tokens, want %d", userID, balance.TokensAvailable, billing.SignupFreeTokens)
		}
	}
}

func TestDevelopmentRefillSettingsRejectNonDevelopmentEnvironment(t *testing.T) {
	if _, _, err := developmentRefillSettings("production", "dev-test@example.com", "10"); err == nil {
		t.Fatal("configured development token refill was accepted outside development")
	}
	if _, _, err := developmentRefillSettings("development", "dev-test@example.com", "invalid"); err == nil {
		t.Fatal("invalid development token amount was accepted")
	}
}

func TestResolveWebDirFindsFrontendDistFromBackendDirectory(t *testing.T) {
	repositoryDir := t.TempDir()
	backendDir := filepath.Join(repositoryDir, "backend")
	frontendDistDir := filepath.Join(repositoryDir, "frontend", "dist")
	if err := os.MkdirAll(backendDir, 0755); err != nil {
		t.Fatalf("create backend directory: %v", err)
	}
	if err := os.MkdirAll(frontendDistDir, 0755); err != nil {
		t.Fatalf("create frontend directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(frontendDistDir, "index.html"), []byte("app"), 0600); err != nil {
		t.Fatalf("create frontend entry point: %v", err)
	}

	got, err := resolveWebDir("", filepath.Join(t.TempDir(), "go-build", "app.exe"), backendDir)
	if err != nil {
		t.Fatalf("resolveWebDir() error = %v", err)
	}
	if got != frontendDistDir {
		t.Fatalf("resolveWebDir() = %q, want %q", got, frontendDistDir)
	}
}

func TestResolveWebDirPrefersPackagedWebDirectory(t *testing.T) {
	executableDir := t.TempDir()
	packagedWebDir := filepath.Join(executableDir, "web")
	if err := os.MkdirAll(packagedWebDir, 0755); err != nil {
		t.Fatalf("create packaged web directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(packagedWebDir, "index.html"), []byte("app"), 0600); err != nil {
		t.Fatalf("create packaged entry point: %v", err)
	}

	got, err := resolveWebDir("", filepath.Join(executableDir, "app.exe"), t.TempDir())
	if err != nil {
		t.Fatalf("resolveWebDir() error = %v", err)
	}
	if got != packagedWebDir {
		t.Fatalf("resolveWebDir() = %q, want %q", got, packagedWebDir)
	}
}

func TestResolveWebDirUsesConfiguredDirectory(t *testing.T) {
	configuredDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(configuredDir, "index.html"), []byte("app"), 0600); err != nil {
		t.Fatalf("create configured frontend entry point: %v", err)
	}

	got, err := resolveWebDir(configuredDir, "", "")
	if err != nil {
		t.Fatalf("resolveWebDir() error = %v", err)
	}
	if got != configuredDir {
		t.Fatalf("resolveWebDir() = %q, want configured directory %q", got, configuredDir)
	}
}

func TestCORSMiddlewareRejectsUntrustedMutatingRequests(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := corsMiddleware(next, map[string]bool{"http://localhost:5173": true})

	request := httptest.NewRequest(http.MethodPost, "/api/upload", nil)
	request.Header.Set("Origin", "https://untrusted.example")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("untrusted POST status = %d, want %d", response.Code, http.StatusForbidden)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/upload", nil)
	request.Header.Set("Origin", "http://localhost:5173")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("trusted POST status = %d, want %d", response.Code, http.StatusOK)
	}
}

func TestRequiresAccountProtectsAPIAndMediaButAllowsPublicAuthEntryPoints(t *testing.T) {
	tests := []struct {
		method string
		path   string
		want   bool
	}{
		{http.MethodGet, "/api/health", false},
		{http.MethodPost, "/api/auth/register", false},
		{http.MethodPost, "/api/auth/login", false},
		{http.MethodPost, "/api/billing/payos/webhook", false},
		{http.MethodGet, "/api/billing/payos/webhook", true},
		{http.MethodPut, "/api/auth/profile", true},
		{http.MethodGet, "/api/auth/me", true},
		{http.MethodPost, "/api/auth/logout", true},
		{http.MethodGet, "/api/videos", true},
		{http.MethodGet, "/storage/outputs/video.mp4", true},
		{http.MethodOptions, "/api/videos", false},
		{http.MethodGet, "/", false},
	}
	for _, test := range tests {
		request := httptest.NewRequest(test.method, test.path, nil)
		if got := requiresAccount(request); got != test.want {
			t.Errorf("requiresAccount(%s %s) = %t, want %t", test.method, test.path, got, test.want)
		}
	}
}

func TestAccountMiddlewareRequiresLoginAndScopesMediaByAccount(t *testing.T) {
	accountStore, err := auth.NewStore(":memory:")
	if err != nil {
		t.Fatalf("create account store: %v", err)
	}
	defer accountStore.Close()

	registry, err := service.NewTenantRegistry(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatalf("create tenant registry: %v", err)
	}
	appHandler := handler.NewHandler(nil, nil)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /storage/outputs/{filename}", appHandler.ServeOutput)
	protected := accountMiddleware(mux, accountStore, registry)

	register := func(email string) *http.Cookie {
		t.Helper()
		body := `{"displayName":"Test User","email":"` + email + `","password":"correct-horse-42"}`
		request := httptest.NewRequest(http.MethodPost, "/api/auth/register", strings.NewReader(body))
		response := httptest.NewRecorder()
		accountStore.Register(response, request)
		if response.Code != http.StatusCreated {
			t.Fatalf("register status = %d, want %d", response.Code, http.StatusCreated)
		}
		return response.Result().Cookies()[0]
	}

	firstCookie := register("first@example.com")
	secondCookie := register("second@example.com")
	if _, err := accountStore.Authenticate(httptest.NewRequest(http.MethodGet, "/", nil)); err == nil {
		t.Fatal("request without cookie was authenticated")
	}
	accountRequest := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	accountRequest.AddCookie(firstCookie)
	firstUser, err := accountStore.Authenticate(accountRequest)
	if err != nil {
		t.Fatalf("authenticate first account: %v", err)
	}
	firstTenant, err := registry.ForUser(firstUser.ID)
	if err != nil {
		t.Fatalf("create first account workspace: %v", err)
	}
	if err := os.WriteFile(filepath.Join(firstTenant.Remix.OutputDir, "private.mp4"), []byte("first account"), 0600); err != nil {
		t.Fatalf("write private media: %v", err)
	}

	unauthenticated := httptest.NewRecorder()
	protected.ServeHTTP(unauthenticated, httptest.NewRequest(http.MethodGet, "/storage/outputs/private.mp4", nil))
	if unauthenticated.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated media status = %d, want %d", unauthenticated.Code, http.StatusUnauthorized)
	}

	firstResponse := httptest.NewRecorder()
	firstRequest := httptest.NewRequest(http.MethodGet, "/storage/outputs/private.mp4", nil)
	firstRequest.AddCookie(firstCookie)
	protected.ServeHTTP(firstResponse, firstRequest)
	if firstResponse.Code != http.StatusOK || firstResponse.Body.String() != "first account" {
		t.Fatalf("owner media response = %d %q", firstResponse.Code, firstResponse.Body.String())
	}

	secondResponse := httptest.NewRecorder()
	secondRequest := httptest.NewRequest(http.MethodGet, "/storage/outputs/private.mp4", nil)
	secondRequest.AddCookie(secondCookie)
	protected.ServeHTTP(secondResponse, secondRequest)
	if secondResponse.Code != http.StatusNotFound {
		t.Fatalf("other account media status = %d, want %d", secondResponse.Code, http.StatusNotFound)
	}
}

func TestResolveOutputDirUsesExecutableDirWhenPackaged(t *testing.T) {
	packagedRoot := t.TempDir()
	webDir := filepath.Join(packagedRoot, "web")
	if err := os.MkdirAll(webDir, 0755); err != nil {
		t.Fatalf("create web directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("app"), 0600); err != nil {
		t.Fatalf("create index.html: %v", err)
	}

	got := resolveOutputDir(filepath.Join(packagedRoot, "AI-ADS-Studio.exe"))
	want := filepath.Join(packagedRoot, "storage", "outputs")
	if got != want {
		t.Fatalf("resolveOutputDir(packaged) = %q, want %q", got, want)
	}

	devGot := resolveOutputDir(filepath.Join(t.TempDir(), "backend.exe"))
	devWant := filepath.Join("storage", "outputs")
	if devGot != devWant {
		t.Fatalf("resolveOutputDir(dev) = %q, want %q", devGot, devWant)
	}
}

func TestResolveModelsDirUsesBundledModelDirectory(t *testing.T) {
	repositoryDir := t.TempDir()
	backendDir := filepath.Join(repositoryDir, "backend")
	backendModelsDir := filepath.Join(backendDir, "models")
	if err := os.MkdirAll(backendModelsDir, 0755); err != nil {
		t.Fatalf("create backend models directory: %v", err)
	}

	if got := resolveModelsDir("", backendDir); got != backendModelsDir {
		t.Fatalf("resolveModelsDir(backend cwd) = %q, want %q", got, backendModelsDir)
	}
	if got := resolveModelsDir("", repositoryDir); got != backendModelsDir {
		t.Fatalf("resolveModelsDir(repository cwd) = %q, want %q", got, backendModelsDir)
	}

	packagedRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(packagedRoot, "web"), 0755); err != nil {
		t.Fatalf("create packaged web directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(packagedRoot, "web", "index.html"), []byte("app"), 0600); err != nil {
		t.Fatalf("create packaged frontend entry point: %v", err)
	}
	packagedModelsDir := filepath.Join(packagedRoot, "models")
	if err := os.MkdirAll(packagedModelsDir, 0755); err != nil {
		t.Fatalf("create packaged models directory: %v", err)
	}
	if got := resolveModelsDir(filepath.Join(packagedRoot, "AI-ADS-Studio.exe"), repositoryDir); got != packagedModelsDir {
		t.Fatalf("resolveModelsDir(packaged) = %q, want %q", got, packagedModelsDir)
	}
}

func TestListenWithFallbackSwitchesAwayFromBusyPort(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen occupied port: %v", err)
	}
	defer occupied.Close()

	fallback, boundAddr, err := listenWithFallback(occupied.Addr().String(), true)
	if err != nil {
		t.Fatalf("listenWithFallback() error = %v", err)
	}
	defer fallback.Close()

	if boundAddr == occupied.Addr().String() {
		t.Fatalf("listenWithFallback() reused occupied address %q", boundAddr)
	}
}
