package main

import (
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

	"ai-ads-studio/backend/internal/handler"
	"ai-ads-studio/backend/internal/service"
	"github.com/joho/godotenv"
)

func corsMiddleware(next http.Handler, allowedOrigins map[string]bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if allowedOrigins[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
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
	temporaryDir, err := os.MkdirTemp("", "ai-ads-studio-")
	if err != nil {
		log.Fatalf("Could not create temporary storage: %v", err)
	}
	defer os.RemoveAll(temporaryDir)
	uploadDir := filepath.Join(temporaryDir, "uploads")
	ttsDir := filepath.Join(temporaryDir, "tts")

	// Initialize services
	ffmpegSvc := service.NewFFmpegService(outputDir)
	modelsDir := resolveModelsDir(executablePath, workingDir)
	legacyCustomVoicesDir := filepath.Join(filepath.Dir(outputDir), "voice_profiles")
	if err := service.MigrateCustomVoiceProfiles(legacyCustomVoicesDir, modelsDir); err != nil {
		log.Fatalf("Could not migrate custom voice profiles: %v", err)
	}
	ttsSvc := service.NewTTSServiceWithVoiceDir(ttsDir, modelsDir)
	remixSvc := service.NewRemixService(uploadDir, outputDir, ffmpegSvc, ttsSvc)

	// Initialize HTTP handlers
	h := handler.NewHandler(remixSvc, ttsSvc)

	mux := http.NewServeMux()

	// API routes
	mux.HandleFunc("GET /api/health", h.HealthCheck)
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

	// Keep transient media outside persistent storage while preserving the API URLs.
	mux.Handle("GET /storage/uploads/", http.StripPrefix("/storage/uploads/", http.FileServer(http.Dir(uploadDir))))
	mux.Handle("GET /storage/outputs/", http.StripPrefix("/storage/outputs/", http.FileServer(http.Dir(outputDir))))
	mux.Handle("GET /storage/tts/", http.StripPrefix("/storage/tts/", http.FileServer(http.Dir(ttsDir))))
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
	}
	handlerWithCORS := corsMiddleware(mux, allowedOrigins)

	log.Printf("🚀 AI ADS Studio server listening on %s (%s)\n", boundAddress, serverURL)
	if err := http.Serve(listener, handlerWithCORS); err != nil {
		log.Printf("Server stopped with error: %v", err)
	}
}
