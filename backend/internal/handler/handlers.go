package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"ai-ads-studio/backend/internal/auth"
	"ai-ads-studio/backend/internal/billing"
	"ai-ads-studio/backend/internal/model"
	"ai-ads-studio/backend/internal/service"
)

const maxBackgroundMusicSize = 100 << 20

type Handler struct {
	RemixService         *service.RemixService
	TTSService           *service.TTSService
	BillingStore         *billing.Store
	PayOSGateway         *billing.Gateway
	DevTokenRefillEmail  string
	DevTokenRefillAmount int
}

type tenantServicesKey struct{}

func WithTenantServices(ctx context.Context, tenant *service.TenantServices) context.Context {
	return context.WithValue(ctx, tenantServicesKey{}, tenant)
}

func NewHandler(remixSvc *service.RemixService, ttsSvc *service.TTSService) *Handler {
	return &Handler{
		RemixService: remixSvc,
		TTSService:   ttsSvc,
	}
}

func (h *Handler) remixService(r *http.Request) *service.RemixService {
	if tenant, ok := r.Context().Value(tenantServicesKey{}).(*service.TenantServices); ok {
		return tenant.Remix
	}
	return h.RemixService
}

func (h *Handler) ttsService(r *http.Request) *service.TTSService {
	if tenant, ok := r.Context().Value(tenantServicesKey{}).(*service.TenantServices); ok {
		return tenant.TTS
	}
	return h.TTSService
}

func (h *Handler) developmentRefillAmount(user auth.User) int {
	if h.DevTokenRefillAmount > 0 && strings.EqualFold(user.Email, h.DevTokenRefillEmail) {
		return h.DevTokenRefillAmount
	}
	return 0
}

func (h *Handler) settleTaskTokens(ctx context.Context, user auth.User, taskID string, successfulVideos int) error {
	if refillAmount := h.developmentRefillAmount(user); refillAmount > 0 {
		return h.BillingStore.SettleTaskWithDevelopmentRefill(
			ctx, user.ID, taskID, successfulVideos, refillAmount,
		)
	}
	return h.BillingStore.SettleTask(ctx, user.ID, taskID, successfulVideos)
}

func (h *Handler) HealthCheck(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"service": "AI ADS Studio Backend (Go)",
	})
}

func (h *Handler) UploadVideo(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(500 << 20); err != nil { // 500 MB max
		http.Error(w, "Cannot parse form or file too large: "+err.Error(), http.StatusBadRequest)
		return
	}

	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		// fallback to single "file"
		files = r.MultipartForm.File["file"]
	}

	if len(files) == 0 {
		http.Error(w, "No files uploaded", http.StatusBadRequest)
		return
	}

	var uploaded []model.UploadedVideo
	for _, fileHeader := range files {
		item, err := h.remixService(r).SaveUpload(fileHeader)
		if err != nil {
			http.Error(w, "Error saving file "+fileHeader.Filename+": "+err.Error(), http.StatusInternalServerError)
			return
		}
		uploaded = append(uploaded, *item)
	}

	respondJSON(w, http.StatusCreated, map[string]any{
		"message": "Upload successful",
		"data":    uploaded,
	})
}

func (h *Handler) UploadBackgroundMusic(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBackgroundMusicSize+(1<<20))
	if err := r.ParseMultipartForm(maxBackgroundMusicSize); err != nil {
		status := http.StatusBadRequest
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			status = http.StatusRequestEntityTooLarge
		}
		http.Error(w, "Không thể đọc tệp nhạc nền: "+err.Error(), status)
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	files := r.MultipartForm.File["file"]
	if len(files) != 1 {
		http.Error(w, "Vui lòng tải lên đúng một tệp nhạc nền.", http.StatusBadRequest)
		return
	}
	if files[0].Size > maxBackgroundMusicSize {
		http.Error(w, "Tệp nhạc nền vượt quá giới hạn 100 MB.", http.StatusRequestEntityTooLarge)
		return
	}
	id, err := h.remixService(r).SaveBackgroundMusic(files[0])
	if err != nil {
		http.Error(w, "Không thể lưu tệp nhạc nền: "+err.Error(), http.StatusBadRequest)
		return
	}
	respondJSON(w, http.StatusCreated, map[string]any{
		"data": map[string]string{
			"id":       id,
			"filename": filepath.Base(files[0].Filename),
		},
	})
}

func (h *Handler) GetUploads(w http.ResponseWriter, r *http.Request) {
	uploads := h.remixService(r).GetUploads()
	respondJSON(w, http.StatusOK, map[string]any{
		"data": uploads,
	})
}

func (h *Handler) GetVoices(w http.ResponseWriter, r *http.Request) {
	voices, err := h.ttsService(r).GetVoices()
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"data": voices})
}

func (h *Handler) UploadCustomVoice(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, (25<<20)+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		status := http.StatusBadRequest
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			status = http.StatusRequestEntityTooLarge
		}
		http.Error(w, "Không thể đọc mẫu giọng: "+err.Error(), status)
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if r.FormValue("consent") != "true" {
		http.Error(w, "Cần xác nhận quyền sử dụng mẫu giọng trước khi tải lên.", http.StatusBadRequest)
		return
	}
	files := r.MultipartForm.File["file"]
	if len(files) != 1 {
		http.Error(w, "Vui lòng tải lên đúng một tệp mẫu giọng.", http.StatusBadRequest)
		return
	}
	voice, err := h.ttsService(r).SaveCustomVoice(files[0], r.FormValue("name"))
	if err != nil {
		http.Error(w, "Không thể lưu mẫu giọng: "+err.Error(), http.StatusBadRequest)
		return
	}
	respondJSON(w, http.StatusCreated, map[string]any{"data": voice})
}

func (h *Handler) DeleteCustomVoice(w http.ResponseWriter, r *http.Request) {
	voiceID := r.PathValue("id")
	if err := h.ttsService(r).DeleteCustomVoice(voiceID); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "Không thể xóa giọng tùy chỉnh: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) UpdateCustomVoiceName(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var request struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "Không thể đọc tên giọng: "+err.Error(), http.StatusBadRequest)
		return
	}
	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" {
		http.Error(w, "Tên giọng không được để trống.", http.StatusBadRequest)
		return
	}
	if utf8.RuneCountInString(request.Name) > 60 {
		http.Error(w, "Tên giọng không được vượt quá 60 ký tự.", http.StatusBadRequest)
		return
	}
	voice, err := h.ttsService(r).UpdateCustomVoiceName(r.PathValue("id"), request.Name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "Không thể cập nhật tên giọng: "+err.Error(), http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"data": voice})
}

func (h *Handler) GetCustomVoiceSample(w http.ResponseWriter, r *http.Request) {
	samplePath, err := h.ttsService(r).GetCustomVoiceSamplePath(r.PathValue("id"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "Không thể đọc mẫu giọng: "+err.Error(), http.StatusInternalServerError)
		return
	}
	http.ServeFile(w, r, samplePath)
}

func (h *Handler) PreviewTTS(w http.ResponseWriter, r *http.Request) {
	var req model.TTSPreviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}

	resp, err := h.ttsService(r).GeneratePreview(req)
	if err != nil {
		http.Error(w, "TTS Preview error: "+err.Error(), http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"data": resp,
	})
}

func (h *Handler) CreateRemixTask(w http.ResponseWriter, r *http.Request) {
	var req model.RemixRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}

	var task *model.RemixTask
	var err error
	if h.BillingStore != nil {
		user, ok := auth.UserFromContext(r.Context())
		if !ok {
			http.Error(w, "Vui lòng đăng nhập để tạo video.", http.StatusUnauthorized)
			return
		}
		task, err = h.remixService(r).CreateTaskWithPreflight(req, func(taskID string, count int) error {
			if refillAmount := h.developmentRefillAmount(user); refillAmount > 0 {
				return h.BillingStore.ReserveTokensWithDevelopmentRefill(
					r.Context(), user.ID, taskID, count, refillAmount,
				)
			}
			return h.BillingStore.ReserveTokens(r.Context(), user.ID, taskID, count)
		})
		if errors.Is(err, billing.ErrInsufficientTokens) {
			http.Error(w, err.Error(), http.StatusPaymentRequired)
			return
		}
	} else {
		task, err = h.remixService(r).CreateTask(req)
	}
	if err != nil {
		http.Error(w, "Error creating remix task: "+err.Error(), http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusAccepted, map[string]any{
		"message": "Remix task created",
		"data":    task,
	})
}

func (h *Handler) GetTaskStatus(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	if taskID == "" {
		taskID = r.URL.Query().Get("id")
	}

	task, ok := h.remixService(r).GetTask(taskID)
	if !ok {
		http.Error(w, "Task not found", http.StatusNotFound)
		return
	}
	if h.BillingStore != nil && task.Status != "processing" && task.Status != "pending" {
		user, ok := auth.UserFromContext(r.Context())
		if !ok {
			http.Error(w, "Vui lòng đăng nhập để kiểm tra tác vụ.", http.StatusUnauthorized)
			return
		}
		taskOutputs := h.remixService(r).GetTaskOutputs(taskID)
		if err := h.settleTaskTokens(r.Context(), user, taskID, len(taskOutputs)); err != nil {
			http.Error(w, "Không thể hoàn tất trừ token: "+err.Error(), http.StatusInternalServerError)
			return
		}
		availableOutputs, err := h.availableOutputs(r)
		if err != nil {
			http.Error(w, "Không thể đọc video đầu ra: "+err.Error(), http.StatusInternalServerError)
			return
		}
		task.OutputVideos = task.OutputVideos[:0]
		for _, output := range availableOutputs {
			if output.TaskID == taskID {
				task.OutputVideos = append(task.OutputVideos, output)
			}
		}
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"data": task,
	})
}

func (h *Handler) DownloadTaskOutputs(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	if _, err := h.availableOutputs(r); err != nil {
		http.Error(w, "Không thể cập nhật thời hạn lưu video: "+err.Error(), http.StatusInternalServerError)
		return
	}
	h.downloadOutputsZip(w, func(destination io.Writer) error {
		return h.remixService(r).WriteTaskOutputsZip(taskID, destination)
	}, "remix-videos.zip", "Không thể tải các video của tiến trình: ")
}

func (h *Handler) DownloadAllOutputs(w http.ResponseWriter, r *http.Request) {
	if _, err := h.availableOutputs(r); err != nil {
		http.Error(w, "Không thể cập nhật thời hạn lưu video: "+err.Error(), http.StatusInternalServerError)
		return
	}
	h.downloadOutputsZip(w, h.remixService(r).WriteAllOutputsZip, "all-videos.zip", "Không thể tải hàng loạt video: ")
}

func (h *Handler) DownloadSelectedOutputs(w http.ResponseWriter, r *http.Request) {
	var request struct {
		VideoIDs []string `json:"videoIds"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "Danh sách video tải xuống không hợp lệ: "+err.Error(), http.StatusBadRequest)
		return
	}
	if len(request.VideoIDs) == 0 {
		http.Error(w, "Vui lòng chọn ít nhất một video để tải.", http.StatusBadRequest)
		return
	}
	if _, err := h.availableOutputs(r); err != nil {
		http.Error(w, "Không thể cập nhật thời hạn lưu video: "+err.Error(), http.StatusInternalServerError)
		return
	}

	h.downloadOutputsZip(w, func(destination io.Writer) error {
		return h.remixService(r).WriteSelectedOutputsZip(request.VideoIDs, destination)
	}, "filtered-videos.zip", "Không thể tải các video đã lọc: ")
}

func (h *Handler) downloadOutputsZip(w http.ResponseWriter, writeArchive func(io.Writer) error, filename, errorPrefix string) {
	temporaryFile, err := os.CreateTemp("", "remix-videos-*.zip")
	if err != nil {
		http.Error(w, "Không thể tạo tệp nén video: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer os.Remove(temporaryFile.Name())
	defer temporaryFile.Close()

	if err := writeArchive(temporaryFile); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, service.ErrTaskOutputsNotFound) ||
			errors.Is(err, service.ErrOutputsNotFound) ||
			errors.Is(err, service.ErrOutputVideoNotFound) {
			status = http.StatusNotFound
		}
		http.Error(w, errorPrefix+err.Error(), status)
		return
	}
	info, err := temporaryFile.Stat()
	if err != nil {
		http.Error(w, "Không thể đọc tệp nén video: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if _, err := temporaryFile.Seek(0, io.SeekStart); err != nil {
		http.Error(w, "Không thể đọc lại tệp nén video: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{
		"filename": filename,
	}))
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	if _, err := io.Copy(w, temporaryFile); err != nil {
		log.Printf("[Handler] Could not stream task output archive: %v", err)
	}
}

func (h *Handler) GetTasks(w http.ResponseWriter, r *http.Request) {
	tasks := h.remixService(r).GetTasks()
	respondJSON(w, http.StatusOK, map[string]any{
		"data": tasks,
	})
}

func (h *Handler) GetOutputs(w http.ResponseWriter, r *http.Request) {
	outputs, err := h.availableOutputs(r)
	if err != nil {
		http.Error(w, "Không thể tải danh sách video: "+err.Error(), http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"data": outputs,
	})
}

func (h *Handler) DownloadOutput(w http.ResponseWriter, r *http.Request) {
	outputID := r.PathValue("id")
	outputs, err := h.availableOutputs(r)
	if err != nil {
		http.Error(w, "Không thể kiểm tra thời hạn video: "+err.Error(), http.StatusInternalServerError)
		return
	}
	for _, output := range outputs {
		if output.ID != outputID {
			continue
		}
		filename := filepath.Base(output.Filename)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{
			"filename": filename,
		}))
		http.ServeFile(w, r, filepath.Join(h.remixService(r).OutputDir, filename))
		return
	}
	http.NotFound(w, r)
}

func (h *Handler) ServeUpload(w http.ResponseWriter, r *http.Request) {
	serveTenantFile(w, r, h.remixService(r).UploadDir)
}

func (h *Handler) ServeOutput(w http.ResponseWriter, r *http.Request) {
	if h.BillingStore != nil {
		user, ok := auth.UserFromContext(r.Context())
		if !ok {
			http.Error(w, "Vui lòng đăng nhập để xem video.", http.StatusUnauthorized)
			return
		}
		available, err := h.BillingStore.IsFileAvailable(r.Context(), user.ID, r.PathValue("filename"), time.Now())
		if err != nil {
			http.Error(w, "Không thể kiểm tra thời hạn video.", http.StatusInternalServerError)
			return
		}
		if !available {
			http.NotFound(w, r)
			return
		}
	}
	serveTenantFile(w, r, h.remixService(r).OutputDir)
}

func (h *Handler) ServeTTSAudio(w http.ResponseWriter, r *http.Request) {
	serveTenantFile(w, r, h.ttsService(r).AudioDir)
}

func serveTenantFile(w http.ResponseWriter, r *http.Request, directory string) {
	filename := r.PathValue("filename")
	if filename == "" || filepath.Base(filename) != filename || filename == "." {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, filepath.Join(directory, filename))
}

func respondJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
