package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ai-ads-studio/backend/internal/auth"
	"ai-ads-studio/backend/internal/billing"
	"ai-ads-studio/backend/internal/handler"
	"ai-ads-studio/backend/internal/service"
	"github.com/joho/godotenv"
)

func corsMiddleware(next http.Handler, allowedOrigins map[string]bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if allowedOrigins[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Add("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if origin != "" && !allowedOrigins[origin] {
				http.Error(w, "Origin không được phép", http.StatusForbidden)
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func resolveWebDir(configuredDir, executablePath, workingDir string) (string, error) {
	if configuredDir = strings.TrimSpace(configuredDir); configuredDir != "" {
		if _, err := os.Stat(filepath.Join(configuredDir, "index.html")); err != nil {
			return "", fmt.Errorf("could not access configured frontend entry point in %q: %w", configuredDir, err)
		}
		return configuredDir, nil
	}

	var candidates []string
	if executablePath != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(executablePath), "web"))
	}
	if workingDir != "" {
		candidates = append(candidates,
			filepath.Join(workingDir, "frontend", "dist"),
			filepath.Join(filepath.Dir(workingDir), "frontend", "dist"),
		)
	}

	for _, candidate := range candidates {
		entryPoint, err := os.Stat(filepath.Join(candidate, "index.html"))
		if err == nil {
			if entryPoint.IsDir() {
				return "", fmt.Errorf("frontend entry point in %q is a directory", candidate)
			}
			return candidate, nil
		}
		if !os.IsNotExist(err) {
			return "", fmt.Errorf("could not access frontend files in %q: %w", candidate, err)
		}
	}
	return "", nil
}

func isPackagedRoot(dir string) bool {
	if dir == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, "web", "index.html"))
	return err == nil && !info.IsDir()
}

func loadDotEnv(executablePath, workingDir string) error {
	var candidates []string
	if workingDir != "" {
		candidates = append(candidates, filepath.Join(workingDir, ".env"))
	}
	if executablePath != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(executablePath), ".env"))
	}
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() {
			return godotenv.Load(candidate)
		}
	}
	return nil
}

func configurePackagedEnvironment(executablePath string) {
	if executablePath == "" {
		return
	}
	exeDir := filepath.Dir(executablePath)
	var extraPaths []string
	for _, subdir := range []string{"ffmpeg", "runtime"} {
		candidate := filepath.Join(exeDir, subdir)
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			extraPaths = append(extraPaths, candidate)
		}
	}
	if len(extraPaths) > 0 {
		currentPath := os.Getenv("PATH")
		prefix := strings.Join(extraPaths, string(os.PathListSeparator))
		if currentPath != "" {
			_ = os.Setenv("PATH", prefix+string(os.PathListSeparator)+currentPath)
		} else {
			_ = os.Setenv("PATH", prefix)
		}
	}
	bundledPython := filepath.Join(exeDir, "runtime", "python.exe")
	if info, err := os.Stat(bundledPython); err == nil && !info.IsDir() {
		if strings.TrimSpace(os.Getenv("PIPER_PYTHON")) == "" {
			_ = os.Setenv("PIPER_PYTHON", bundledPython)
		}
		if strings.TrimSpace(os.Getenv("OPENCV_PYTHON")) == "" {
			_ = os.Setenv("OPENCV_PYTHON", bundledPython)
		}
	}
}

func resolveOutputDir(executablePath string) string {
	if executablePath != "" {
		exeDir := filepath.Dir(executablePath)
		if isPackagedRoot(exeDir) {
			return filepath.Join(exeDir, "storage", "outputs")
		}
	}
	return filepath.Join("storage", "outputs")
}

func resolveModelsDir(executablePath, workingDir string) string {
	if executablePath != "" {
		executableDir := filepath.Dir(executablePath)
		if isPackagedRoot(executableDir) {
			return filepath.Join(executableDir, "models")
		}
	}
	candidates := []string{
		filepath.Join(workingDir, "models"),
		filepath.Join(workingDir, "backend", "models"),
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}
	if workingDir == "" {
		return "models"
	}
	return candidates[0]
}

func developmentRefillSettings(appEnv, email, tokenCount string) (string, int, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	tokenCount = strings.TrimSpace(tokenCount)
	if email == "" && tokenCount == "" {
		return "", 0, nil
	}
	if !strings.EqualFold(strings.TrimSpace(appEnv), "development") {
		return "", 0, fmt.Errorf("development token refill requires APP_ENV=development")
	}
	if email == "" {
		return "", 0, fmt.Errorf("DEV_FREE_TOKEN_EMAIL is required when development token refill is enabled")
	}

	tokens := 10
	if tokenCount != "" {
		parsedTokens, err := strconv.Atoi(tokenCount)
		if err != nil || parsedTokens < 1 {
			return "", 0, fmt.Errorf("DEV_FREE_TOKENS must be a positive integer")
		}
		tokens = parsedTokens
	}
	return email, tokens, nil
}

func listenWithFallback(configuredAddr string, allowFallback bool) (net.Listener, string, error) {
	listener, err := net.Listen("tcp", configuredAddr)
	if err == nil || !allowFallback {
		return listener, configuredAddr, err
	}
	host, portStr, splitErr := net.SplitHostPort(configuredAddr)
	if splitErr != nil {
		return nil, "", err
	}
	startPort, convErr := strconv.Atoi(portStr)
	if convErr != nil || startPort <= 0 {
		startPort = 8080
	}
	for offset := 1; offset <= 20; offset++ {
		candidate := net.JoinHostPort(host, strconv.Itoa(startPort+offset))
		if fallbackListener, fallbackErr := net.Listen("tcp", candidate); fallbackErr == nil {
			log.Printf("Configured address %s unavailable (%v); bound fallback address %s", configuredAddr, err, candidate)
			return fallbackListener, candidate, nil
		}
	}
	ephemeralListener, ephemeralErr := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if ephemeralErr != nil {
		return nil, "", err
	}
	actualAddr := ephemeralListener.Addr().String()
	log.Printf("Configured address %s unavailable (%v); bound ephemeral address %s", configuredAddr, err, actualAddr)
	return ephemeralListener, actualAddr, nil
}

func main() {
	executablePath, executableErr := os.Executable()
	if executableErr != nil {
		log.Printf("Could not locate application executable: %v", executableErr)
	}
	workingDir, workingDirErr := os.Getwd()
	if workingDirErr != nil {
		log.Printf("Could not locate working directory: %v", workingDirErr)
	}
	if executablePath != "" && isPackagedRoot(filepath.Dir(executablePath)) {
		logDir := filepath.Join(filepath.Dir(executablePath), "storage")
		if err := os.MkdirAll(logDir, 0755); err == nil {
			if logFile, err := os.OpenFile(filepath.Join(logDir, "server.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644); err == nil {
				defer logFile.Close()
				log.SetOutput(io.MultiWriter(os.Stderr, logFile))
			}
		}
	}
	configurePackagedEnvironment(executablePath)
	if err := loadDotEnv(executablePath, workingDir); err != nil {
		log.Printf("Could not load .env: %v", err)
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	webDir, err := resolveWebDir(os.Getenv("APP_WEB_DIR"), executablePath, workingDir)
	if err != nil {
		log.Fatalf("Could not locate frontend files: %v", err)
	}
	outputDir := resolveOutputDir(executablePath)
	dataDir := strings.TrimSpace(os.Getenv("DATA_DIR"))
	if dataDir == "" {
		dataDir = filepath.Dir(outputDir)
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		log.Fatalf("Could not create persistent data directory: %v", err)
	}
	databasePath := strings.TrimSpace(os.Getenv("SQLITE_PATH"))
	if databasePath == "" {
		databasePath = filepath.Join(dataDir, "accounts.sqlite")
	}
	accountStore, err := auth.NewStore(databasePath)
	if err != nil {
		log.Fatalf("Could not initialize account storage: %v", err)
	}
	defer accountStore.Close()
	billingStore, err := billing.NewStore(databasePath)
	if err != nil {
		log.Fatalf("Could not initialize billing storage: %v", err)
	}
	defer billingStore.Close()
	devTokenEmail, devTokenAmount, err := developmentRefillSettings(
		os.Getenv("APP_ENV"),
		os.Getenv("DEV_FREE_TOKEN_EMAIL"),
		os.Getenv("DEV_FREE_TOKENS"),
	)
	if err != nil {
		log.Fatalf("Could not configure development token grant: %v", err)
	}
	payOSGateway, err := billing.NewGatewayFromEnv()
	if err != nil {
		log.Fatalf("Could not initialize PayOS: %v", err)
	}

	modelsDir := resolveModelsDir(executablePath, workingDir)
	tenantRegistry, err := service.NewTenantRegistry(dataDir, modelsDir)
	if err != nil {
		log.Fatalf("Could not initialize account data storage: %v", err)
	}

	// Initialize HTTP handlers
	h := handler.NewHandler(nil, nil)
	h.BillingStore = billingStore
	h.PayOSGateway = payOSGateway
	h.DevTokenRefillEmail = devTokenEmail
	h.DevTokenRefillAmount = devTokenAmount

	mux := http.NewServeMux()
	registrationLimiter := auth.NewRegistrationLimiter()

	// API routes
	mux.HandleFunc("GET /api/health", h.HealthCheck)
	mux.HandleFunc("POST /api/auth/register", func(w http.ResponseWriter, r *http.Request) {
		remoteAddress, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			remoteAddress = r.RemoteAddr
		}
		if allowed, retryAfter := registrationLimiter.Allow(remoteAddress); !allowed {
			retrySeconds := int((retryAfter + time.Second - 1) / time.Second)
			if retrySeconds < 1 {
				retrySeconds = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(retrySeconds))
			http.Error(w, "Bạn đã gửi quá nhiều yêu cầu đăng ký. Vui lòng thử lại sau.", http.StatusTooManyRequests)
			return
		}
		accountStore.RegisterWithProvisioner(w, r, func(ctx context.Context, tx *sql.Tx, user auth.User) error {
			return billing.GrantSignupFreeTokens(ctx, tx, user.ID)
		})
	})
	mux.HandleFunc("POST /api/auth/login", accountStore.Login)
	mux.HandleFunc("GET /api/auth/me", accountStore.Me)
	mux.HandleFunc("PUT /api/auth/profile", accountStore.UpdateProfile)
	mux.HandleFunc("POST /api/auth/logout", accountStore.Logout)
	mux.HandleFunc("GET /api/billing/summary", h.BillingSummary)
	mux.HandleFunc("GET /api/billing/transactions", h.BillingTransactions)
	mux.HandleFunc("POST /api/billing/checkout", h.CreateVideoPackageCheckout)
	mux.HandleFunc("POST /api/billing/storage/checkout", h.CreateStorageCheckout)
	mux.HandleFunc("GET /api/billing/orders/{orderCode}", h.GetBillingOrder)
	mux.HandleFunc("POST /api/billing/orders/{orderCode}/refresh", h.RefreshBillingOrder)
	mux.HandleFunc("POST /api/billing/payos/webhook", h.PayOSWebhook)
	mux.HandleFunc("POST /api/upload", h.UploadVideo)
	mux.HandleFunc("POST /api/upload/background-music", h.UploadBackgroundMusic)
	mux.HandleFunc("GET /api/uploads", h.GetUploads)
	mux.HandleFunc("GET /api/tts/voices", h.GetVoices)
	mux.HandleFunc("POST /api/tts/voices/custom", h.UploadCustomVoice)
	mux.HandleFunc("GET /api/tts/voices/custom/{id}/sample", h.GetCustomVoiceSample)
	mux.HandleFunc("PUT /api/tts/voices/custom/{id}/name", h.UpdateCustomVoiceName)
	mux.HandleFunc("DELETE /api/tts/voices/custom/{id}", h.DeleteCustomVoice)
	mux.HandleFunc("POST /api/tts/preview", h.PreviewTTS)
	mux.HandleFunc("POST /api/remix/tasks", h.CreateRemixTask)
	mux.HandleFunc("GET /api/remix/tasks/{id}/download", h.DownloadTaskOutputs)
	mux.HandleFunc("GET /api/remix/tasks/{id}", h.GetTaskStatus)
	mux.HandleFunc("GET /api/remix/tasks", h.GetTasks)
	mux.HandleFunc("GET /api/videos/{id}/download", h.DownloadOutput)
	mux.HandleFunc("GET /api/videos/download", h.DownloadAllOutputs)
	mux.HandleFunc("POST /api/videos/download", h.DownloadSelectedOutputs)
	mux.HandleFunc("GET /api/videos", h.GetOutputs)

	mux.HandleFunc("GET /storage/uploads/{filename}", h.ServeUpload)
	mux.HandleFunc("GET /storage/outputs/{filename}", h.ServeOutput)
	mux.HandleFunc("GET /storage/tts/{filename}", h.ServeTTSAudio)
	if webDir != "" {
		log.Printf("Serving frontend files from %q", webDir)
		staticFiles := http.FileServer(http.Dir(webDir))
		mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.NotFound(w, r)
				return
			}

			if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/storage/") {
				http.NotFound(w, r)
				return
			}
			requestedPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
			if fs.ValidPath(requestedPath) {
				requestedFile := filepath.Join(webDir, filepath.FromSlash(requestedPath))
				if info, err := os.Stat(requestedFile); err == nil && !info.IsDir() {
					staticFiles.ServeHTTP(w, r)
					return
				}
			}
			http.ServeFile(w, r, filepath.Join(webDir, "index.html"))
		}))
	} else {
		log.Printf("Frontend files not found in executable web directory or frontend\\dist; serving API only")
	}

	explicitListenAddr := strings.TrimSpace(os.Getenv("LISTEN_ADDR")) != ""
	listenAddress := strings.TrimSpace(os.Getenv("LISTEN_ADDR"))
	if listenAddress == "" {
		listenAddress = "127.0.0.1:" + port
	}
	packagedMode := executablePath != "" && isPackagedRoot(filepath.Dir(executablePath))
	listener, boundAddress, listenErr := listenWithFallback(listenAddress, packagedMode || !explicitListenAddr)
	if listenErr != nil {
		log.Fatalf("Could not bind server address %s: %v", listenAddress, listenErr)
	}
	defer listener.Close()

	actualPort := port
	if tcpAddr, ok := listener.Addr().(*net.TCPAddr); ok && tcpAddr.Port > 0 {
		actualPort = strconv.Itoa(tcpAddr.Port)
	}
	serverURL := "http://127.0.0.1:" + actualPort
	if packagedMode {
		urlFile := filepath.Join(filepath.Dir(executablePath), "storage", "server-url.txt")
		if err := os.MkdirAll(filepath.Dir(urlFile), 0755); err == nil {
			_ = os.WriteFile(urlFile, []byte(serverURL), 0644)
			defer os.Remove(urlFile)
		}
	}

	allowedOrigins := make(map[string]bool)
	for _, origin := range strings.Split(os.Getenv("FRONTEND_ORIGINS"), ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			allowedOrigins[origin] = true
		}
	}
	if len(allowedOrigins) == 0 {
		allowedOrigins["http://localhost:"+actualPort] = true
		allowedOrigins["http://127.0.0.1:"+actualPort] = true
		allowedOrigins["http://localhost:5173"] = true
		allowedOrigins["http://127.0.0.1:5173"] = true
		allowedOrigins["http://localhost:8443"] = true
		allowedOrigins["http://127.0.0.1:8443"] = true
	}
	authenticatedMux := accountMiddleware(mux, accountStore, tenantRegistry)
	handlerWithCORS := corsMiddleware(authenticatedMux, allowedOrigins)

	go func() {
		runVideoRetentionCleanup(billingStore, tenantRegistry)
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			runVideoRetentionCleanup(billingStore, tenantRegistry)
		}
	}()

	log.Printf("🚀 AI ADS Studio server listening on %s (%s)\n", boundAddress, serverURL)
	if err := http.Serve(listener, handlerWithCORS); err != nil {
		log.Printf("Server stopped with error: %v", err)
	}
}

func requiresAccount(r *http.Request) bool {
	if r.Method == http.MethodOptions {
		return false
	}
	if strings.HasPrefix(r.URL.Path, "/storage/") {
		return true
	}
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		return false
	}
	if r.URL.Path == "/api/health" ||
		(r.URL.Path == "/api/auth/register" && r.Method == http.MethodPost) ||
		(r.URL.Path == "/api/auth/login" && r.Method == http.MethodPost) ||
		(r.URL.Path == "/api/billing/payos/webhook" && r.Method == http.MethodPost) {
		return false
	}
	return true
}

func accountMiddleware(next http.Handler, accountStore *auth.Store, tenantRegistry *service.TenantRegistry) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !requiresAccount(r) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		user, err := accountStore.Authenticate(r)
		if err != nil {
			if !errors.Is(err, http.ErrNoCookie) {
				log.Printf("Could not authenticate request: %v", err)
				http.Error(w, "Không thể xác thực phiên đăng nhập.", http.StatusInternalServerError)
				return
			}
			http.Error(w, "Vui lòng đăng nhập để tiếp tục.", http.StatusUnauthorized)
			return
		}
		tenant, err := tenantRegistry.ForUser(user.ID)
		if err != nil {
			log.Printf("Could not initialize account workspace: %v", err)
			http.Error(w, "Không thể mở không gian tài khoản.", http.StatusInternalServerError)
			return
		}
		ctx := auth.WithUser(r.Context(), user)
		ctx = handler.WithTenantServices(ctx, tenant)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func runVideoRetentionCleanup(store *billing.Store, tenantRegistry *service.TenantRegistry) {
	ctx := context.Background()
	userIDs, err := tenantRegistry.UserIDs()
	if err != nil {
		log.Printf("[Billing] Could not list account workspaces for retention cleanup: %v", err)
		return
	}
	now := time.Now()
	for _, userID := range userIDs {
		tenant, err := tenantRegistry.ForUser(userID)
		if err != nil {
			log.Printf("[Billing] Could not open account %s for retention cleanup: %v", userID, err)
			continue
		}
		for _, output := range tenant.Remix.GetOutputs() {
			if _, _, err := store.EnsureVideoRetention(ctx, userID, output, now); err != nil {
				log.Printf("[Billing] Could not initialize retention for video %s: %v", output.ID, err)
			}
		}
	}

	expiredVideos, err := store.ExpiredVideos(ctx, now)
	if err != nil {
		log.Printf("[Billing] Could not list expired videos: %v", err)
		return
	}
	for _, expired := range expiredVideos {
		tenant, err := tenantRegistry.ForUser(expired.UserID)
		if err != nil {
			log.Printf("[Billing] Could not open account %s to delete expired video: %v", expired.UserID, err)
			continue
		}
		if err := tenant.Remix.DeleteOutput(expired.VideoID); err != nil {
			log.Printf("[Billing] Could not delete expired video %s: %v", expired.VideoID, err)
			continue
		}
		if err := store.MarkVideoDeleted(ctx, expired.UserID, expired.VideoID); err != nil {
			log.Printf("[Billing] Could not mark expired video %s deleted: %v", expired.VideoID, err)
		}
	}
}
