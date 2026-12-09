package service

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"ai-ads-studio/backend/internal/model"
)

const (
	freeVietnameseVoiceID  = "free-vi-vn"
	vietnameseVoiceModel   = "vi_VN-vais1000-medium.onnx"
	vietnamese25HoursModel = "vi_VN-25hours_single-low.onnx"
	vietnameseCSAModel     = "vi_VN-csa-voice-piper-v3-medium.onnx"
	voicePreviewText       = "Xin chào, đây là AI ADS Studio, nền tảng AI giúp tự động hóa quy trình tạo video quảng cáo chuyên nghiệp từ hình ảnh và thông tin sản phẩm, nhanh chóng, dễ dàng và tiết kiệm chi phí."
	voiceCalibrationText   = "Hôm nay chúng ta cùng khám phá sản phẩm mới, tiện lợi và phù hợp cho cả gia đình."
)

var vietnameseCSASpeakers = []string{"Ngọc Lan", "Minh Anh", "Quang Huy", "Thu Hà", "Yến Nhi"}

type TTSService struct {
	AudioDir           string
	CustomVoicesDir    string
	ModelsDir          string
	GroqAPIKey         string
	GroqModel          string
	PiperPython        string
	VoiceModelPath     string
	calibrationMu      sync.Mutex
	customSpeechMu     sync.Mutex
	customVoiceMu      sync.RWMutex
	customVoices       map[string]string
	syllablesPerSecond map[string]float64
}

func NewTTSService(audioDir string) *TTSService {
	return NewTTSServiceWithVoiceDir(audioDir, filepath.Join(audioDir, "custom-voices"))
}

func NewTTSServiceWithVoiceDir(audioDir, customVoicesDir string) *TTSService {
	return NewTTSServiceWithDirectories(audioDir, customVoicesDir, filepath.Dir(findBundledVoiceModel()))
}

func NewTTSServiceWithDirectories(audioDir, customVoicesDir, modelsDir string) *TTSService {
	groqModel := os.Getenv("GROQ_MODEL")
	if groqModel == "" {
		groqModel = "qwen/qwen3.8-27b"
	}
	piperPython := resolvePythonExecutable("PIPER_PYTHON")
	voiceModelPath := strings.TrimSpace(os.Getenv("PIPER_MODEL_PATH"))
	if voiceModelPath == "" {
		voiceModelPath = filepath.Join(modelsDir, vietnameseVoiceModel)
	}
	service := &TTSService{
		AudioDir:        audioDir,
		CustomVoicesDir: customVoicesDir,
		ModelsDir:       modelsDir,
		GroqAPIKey:      os.Getenv("GROQ_API_KEY"),
		GroqModel:       groqModel,
		PiperPython:     piperPython,
		VoiceModelPath:  voiceModelPath,
		customVoices:    make(map[string]string),
	}
	return service
}

func resolvePackagedAsset(parts ...string) (string, bool) {
	candidates := []string{
		filepath.Join(parts...),
		filepath.Join(append([]string{"backend"}, parts...)...),
	}
	if executablePath, err := os.Executable(); err == nil && executablePath != "" {
		candidates = append(candidates, filepath.Join(append([]string{filepath.Dir(executablePath)}, parts...)...))
	}
	if _, sourcePath, _, ok := runtime.Caller(0); ok {
		candidates = append(candidates, filepath.Join(append([]string{filepath.Dir(sourcePath), "..", ".."}, parts...)...))
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			if absolutePath, err := filepath.Abs(candidate); err == nil {
				return absolutePath, true
			}
			return candidate, true
		}
	}
	return "", false
}

func resolvePythonExecutable(envKeys ...string) string {
	for _, key := range envKeys {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
	}
	if bundledPython, ok := resolvePackagedAsset("runtime", "python.exe"); ok {
		return bundledPython
	}
	return "python"
}

func findBundledVoiceModel() string {
	if resolved, ok := resolvePackagedAsset("models", vietnameseVoiceModel); ok {
		return resolved
	}
	return filepath.Join("models", vietnameseVoiceModel)
}

func freeVietnameseVoice(modelPath string) model.VoiceOption {
	name := "Tiếng Việt — Giọng mặc định"
	if filepath.Base(modelPath) == vietnameseVoiceModel {
		name = "Tiếng Việt — VAI 1000"
	}
	return model.VoiceOption{
		ID:          freeVietnameseVoiceID,
		Name:        name,
		Description: "Giọng đọc tiếng Việt tự nhiên, phù hợp cho nội dung quảng cáo.",
		Gender:      "neutral",
		Style:       "Vietnamese",
	}
}

func (s *TTSService) GetVoices() ([]model.VoiceOption, error) {
	voices := make([]model.VoiceOption, 0, 7)
	primaryModelPath := s.VoiceModelPath
	if primaryModelPath == "" {
		primaryModelPath = findBundledVoiceModel()
	}
	if _, err := os.Stat(primaryModelPath); err == nil {
		voices = append(voices, freeVietnameseVoice(primaryModelPath))
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("không thể kiểm tra model giọng Piper mặc định %q: %w", primaryModelPath, err)
	}

	modelsDir := s.ModelsDir
	if modelsDir == "" {
		modelsDir = filepath.Dir(findBundledVoiceModel())
	}
	hoursModelPath := filepath.Join(modelsDir, vietnamese25HoursModel)
	if _, err := os.Stat(hoursModelPath); err == nil {
		voices = append(voices, model.VoiceOption{
			ID:          "vi-vn-25hours-single",
			Name:        "Tiếng Việt — 25Hours",
			Description: "Giọng đọc tiếng Việt rõ ràng, dễ nghe.",
			Gender:      "neutral",
			Style:       "Vietnamese",
		})
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("không thể kiểm tra model Piper 25Hours %q: %w", hoursModelPath, err)
	}

	csaModelPath := filepath.Join(modelsDir, vietnameseCSAModel)
	if _, err := os.Stat(csaModelPath); err == nil {
		for speakerID, speakerName := range vietnameseCSASpeakers {
			voices = append(voices, model.VoiceOption{
				ID:          fmt.Sprintf("vi-vn-csa-%d", speakerID),
				Name:        fmt.Sprintf("Tiếng Việt — %s", speakerName),
				Description: "Giọng đọc tiếng Việt tự nhiên.",
				Gender:      "neutral",
				Style:       "Vietnamese",
			})
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("không thể kiểm tra model Piper v3 %q: %w", csaModelPath, err)
	}

	if len(voices) == 0 {
		return nil, fmt.Errorf("không tìm thấy model Piper tiếng Việt; hãy kiểm tra thư mục backend/models")
	}
	customVoices, err := s.GetCustomVoices()
	if err != nil {
		return nil, err
	}
	return append(voices, customVoices...), nil
}

func (s *TTSService) GetCustomVoices() ([]model.VoiceOption, error) {
	entries, err := os.ReadDir(s.CustomVoicesDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("không thể đọc danh sách giọng tùy chỉnh: %w", err)
	}

	voices := make([]model.VoiceOption, 0)
	s.customVoiceMu.Lock()
	defer s.customVoiceMu.Unlock()
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if !isSupportedVoiceSampleExtension(ext) {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		if !strings.HasPrefix(id, "custom-") {
			continue
		}
		path := filepath.Join(s.CustomVoicesDir, entry.Name())
		name := defaultCustomVoiceName(id)
		metadata, err := os.ReadFile(customVoiceMetadataPath(path))
		if err == nil {
			var profile customVoiceMetadata
			if err := json.Unmarshal(metadata, &profile); err != nil {
				return nil, fmt.Errorf("không thể đọc tên giọng tùy chỉnh %q: %w", id, err)
			}
			if strings.TrimSpace(profile.Name) != "" {
				name = profile.Name
			}
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("không thể đọc tên giọng tùy chỉnh %q: %w", id, err)
		}
		s.customVoices[id] = path
		voices = append(voices, customVoiceOption(id, name))
	}
	sort.Slice(voices, func(i, j int) bool {
		return voices[i].ID < voices[j].ID
	})
	return voices, nil
}

func defaultCustomVoiceName(id string) string {
	shortID := strings.TrimPrefix(id, "custom-")
	if len(shortID) > 4 {
		shortID = shortID[len(shortID)-4:]
	}
	return "Giọng của tôi · " + shortID
}

func customVoiceOption(id, name string) model.VoiceOption {
	return model.VoiceOption{
		ID:          id,
		Name:        name,
		Description: "Clone từ mẫu giọng lưu trên thiết bị này.",
		Gender:      "neutral",
		Style:       "Vietnamese",
	}
}

type customVoiceMetadata struct {
	Name string `json:"name"`
}

func customVoiceMetadataPath(voicePath string) string {
	return strings.TrimSuffix(voicePath, filepath.Ext(voicePath)) + ".json"
}

func (s *TTSService) UpdateCustomVoiceName(id, name string) (model.VoiceOption, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return model.VoiceOption{}, fmt.Errorf("tên giọng không được để trống")
	}
	if utf8.RuneCountInString(name) > 60 {
		return model.VoiceOption{}, fmt.Errorf("tên giọng không được vượt quá 60 ký tự")
	}

	s.customVoiceMu.Lock()
	defer s.customVoiceMu.Unlock()
	path, exists := s.customVoices[id]
	if !strings.HasPrefix(id, "custom-") || !exists {
		return model.VoiceOption{}, os.ErrNotExist
	}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return model.VoiceOption{}, os.ErrNotExist
		}
		return model.VoiceOption{}, fmt.Errorf("không thể kiểm tra mẫu giọng: %w", err)
	}
	metadata, err := json.Marshal(customVoiceMetadata{Name: name})
	if err != nil {
		return model.VoiceOption{}, fmt.Errorf("không thể mã hóa tên giọng tùy chỉnh: %w", err)
	}
	if err := os.WriteFile(customVoiceMetadataPath(path), metadata, 0600); err != nil {
		return model.VoiceOption{}, fmt.Errorf("không thể lưu tên giọng tùy chỉnh: %w", err)
	}
	return customVoiceOption(id, name), nil
}

func isSupportedVoiceSampleExtension(ext string) bool {
	switch ext {
	case ".wav", ".mp3", ".m4a", ".aac", ".ogg", ".flac":
		return true
	default:
		return false
	}
}

func MigrateCustomVoiceProfiles(sourceDir, destinationDir string) error {
	sourcePath, err := filepath.Abs(sourceDir)
	if err != nil {
		return fmt.Errorf("không thể xác định thư mục mẫu giọng cũ: %w", err)
	}
	destinationPath, err := filepath.Abs(destinationDir)
	if err != nil {
		return fmt.Errorf("không thể xác định thư mục model giọng: %w", err)
	}
	if filepath.Clean(sourcePath) == filepath.Clean(destinationPath) {
		return nil
	}

	entries, err := os.ReadDir(sourcePath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("không thể đọc thư mục mẫu giọng cũ: %w", err)
	}
	if err := os.MkdirAll(destinationPath, 0755); err != nil {
		return fmt.Errorf("không thể tạo thư mục model để lưu giọng: %w", err)
	}
	for _, entry := range entries {
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		isVoiceSample := isSupportedVoiceSampleExtension(ext)
		isMetadata := ext == ".json"
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "custom-") || (!isVoiceSample && !isMetadata) {
			continue
		}
		source := filepath.Join(sourcePath, entry.Name())
		destination := filepath.Join(destinationPath, entry.Name())
		if _, err := os.Stat(destination); err == nil {
			return fmt.Errorf("không thể di chuyển mẫu giọng %q vì tệp đích đã tồn tại", entry.Name())
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("không thể kiểm tra vị trí lưu mẫu giọng %q: %w", entry.Name(), err)
		}
		if err := os.Rename(source, destination); err != nil {
			return fmt.Errorf("không thể di chuyển mẫu giọng %q sang thư mục model: %w", entry.Name(), err)
		}
	}
	return nil
}

const (
	minCustomVoiceDuration = 3.0
	maxCustomVoiceDuration = 30.0
)

func (s *TTSService) SaveCustomVoice(fileHeader *multipart.FileHeader, displayName string) (model.VoiceOption, error) {
	displayName = strings.TrimSpace(displayName)
	if utf8.RuneCountInString(displayName) > 60 {
		return model.VoiceOption{}, fmt.Errorf("tên giọng không được vượt quá 60 ký tự")
	}
	ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
	if !isSupportedVoiceSampleExtension(ext) {
		return model.VoiceOption{}, fmt.Errorf("định dạng mẫu giọng không được hỗ trợ: %q", ext)
	}
	if fileHeader.Size <= 0 || fileHeader.Size > 25<<20 {
		return model.VoiceOption{}, fmt.Errorf("mẫu giọng phải có dung lượng từ 1 byte đến 25 MB")
	}

	file, err := fileHeader.Open()
	if err != nil {
		return model.VoiceOption{}, fmt.Errorf("không thể mở mẫu giọng: %w", err)
	}
	defer file.Close()

	if err := os.MkdirAll(s.CustomVoicesDir, 0755); err != nil {
		return model.VoiceOption{}, fmt.Errorf("không thể tạo thư mục lưu giọng tùy chỉnh: %w", err)
	}
	id := "custom-" + generateID()
	if displayName == "" {
		displayName = defaultCustomVoiceName(id)
	}
	inputPath := filepath.Join(s.CustomVoicesDir, id+"_source"+ext)
	savedPath := filepath.Join(s.CustomVoicesDir, id+".wav")
	out, err := os.Create(inputPath)
	if err != nil {
		return model.VoiceOption{}, fmt.Errorf("không thể tạo tệp mẫu giọng: %w", err)
	}
	size, copyErr := io.Copy(out, file)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(inputPath)
		return model.VoiceOption{}, fmt.Errorf("không thể lưu mẫu giọng: %w", copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(inputPath)
		return model.VoiceOption{}, fmt.Errorf("không thể hoàn tất mẫu giọng: %w", closeErr)
	}
	if size <= 0 || size > 25<<20 {
		_ = os.Remove(inputPath)
		return model.VoiceOption{}, fmt.Errorf("mẫu giọng phải có dung lượng từ 1 byte đến 25 MB")
	}

	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		_ = os.Remove(inputPath)
		return model.VoiceOption{}, fmt.Errorf("ffmpeg chưa được cài để chuẩn hóa mẫu giọng")
	}
	convert := exec.Command(ffmpeg,
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", inputPath, "-map", "0:a:0", "-vn",
		"-ac", "1", "-ar", "24000", "-c:a", "pcm_s16le",
		savedPath,
	)
	if output, err := convert.CombinedOutput(); err != nil {
		_ = os.Remove(inputPath)
		_ = os.Remove(savedPath)
		return model.VoiceOption{}, fmt.Errorf("không thể chuyển mẫu giọng thành WAV: %w: %s", err, strings.TrimSpace(string(output)))
	}
	_ = os.Remove(inputPath)

	duration, err := probeDuration(savedPath)
	if err != nil {
		_ = os.Remove(savedPath)
		return model.VoiceOption{}, fmt.Errorf("không đọc được tệp mẫu giọng sau khi chuẩn hóa: %w", err)
	}
	if duration < minCustomVoiceDuration || duration > maxCustomVoiceDuration {
		_ = os.Remove(savedPath)
		return model.VoiceOption{}, fmt.Errorf("mẫu giọng tải lên cần dài từ %.0f đến %.0f giây (hiện tại %.1f giây)", minCustomVoiceDuration, maxCustomVoiceDuration, duration)
	}
	metadata, err := json.Marshal(customVoiceMetadata{Name: displayName})
	if err != nil {
		_ = os.Remove(savedPath)
		return model.VoiceOption{}, fmt.Errorf("không thể mã hóa tên giọng tùy chỉnh: %w", err)
	}
	if err := os.WriteFile(customVoiceMetadataPath(savedPath), metadata, 0600); err != nil {
		_ = os.Remove(savedPath)
		return model.VoiceOption{}, fmt.Errorf("không thể lưu tên giọng tùy chỉnh: %w", err)
	}

	s.customVoiceMu.Lock()
	s.customVoices[id] = savedPath
	s.customVoiceMu.Unlock()
	return customVoiceOption(id, displayName), nil
}

func (s *TTSService) DeleteCustomVoice(id string) error {
	s.customVoiceMu.Lock()
	path, exists := s.customVoices[id]
	if !exists {
		s.customVoiceMu.Unlock()
		return os.ErrNotExist
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		s.customVoiceMu.Unlock()
		return fmt.Errorf("không thể xóa mẫu giọng: %w", err)
	}
	delete(s.customVoices, id)
	s.customVoiceMu.Unlock()
	if err := os.Remove(customVoiceMetadataPath(path)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("không thể xóa tên mẫu giọng: %w", err)
	}
	return nil
}

func (s *TTSService) customVoicePath(id string) (string, bool) {
	s.customVoiceMu.RLock()
	defer s.customVoiceMu.RUnlock()
	path, exists := s.customVoices[id]
	return path, exists
}

func (s *TTSService) GetCustomVoiceSamplePath(id string) (string, error) {
	if !strings.HasPrefix(id, "custom-") {
		return "", os.ErrNotExist
	}
	path, exists := s.customVoicePath(id)
	if !exists {
		return "", os.ErrNotExist
	}
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("không thể đọc mẫu giọng: %w", err)
	}
	return path, nil
}

func (s *TTSService) resolveVoice(voiceID string) (string, *int, error) {
	modelsDir := filepath.Dir(findBundledVoiceModel())
	switch {
	case voiceID == "" || voiceID == freeVietnameseVoiceID:
		modelPath := s.VoiceModelPath
		if modelPath == "" {
			modelPath = findBundledVoiceModel()
		}
		return modelPath, nil, nil
	case voiceID == "vi-vn-25hours-single":
		return filepath.Join(modelsDir, vietnamese25HoursModel), nil, nil
	case strings.HasPrefix(voiceID, "vi-vn-csa-"):
		speakerID, err := strconv.Atoi(strings.TrimPrefix(voiceID, "vi-vn-csa-"))
		if err != nil || speakerID < 0 || speakerID >= len(vietnameseCSASpeakers) {
			return "", nil, fmt.Errorf("mã giọng Piper v3 không hợp lệ: %q", voiceID)
		}
		return filepath.Join(modelsDir, vietnameseCSAModel), &speakerID, nil
	default:
		if strings.HasPrefix(voiceID, "custom-") {
			return "", nil, fmt.Errorf("không tìm thấy giọng tùy chỉnh %q; hãy tải lại mẫu giọng", voiceID)
		}
		return "", nil, fmt.Errorf("giọng đọc %q không được hỗ trợ; hãy chọn một giọng Piper tiếng Việt", voiceID)
	}
}

// GeneratePreview creates a local Vietnamese speech preview.
func (s *TTSService) GeneratePreview(req model.TTSPreviewRequest) (*model.TTSPreviewResponse, error) {
	if req.Voice == "" {
		req.Voice = freeVietnameseVoiceID
	}
	if req.Rate <= 0 {
		req.Rate = 1
	}
	audioPath, err := s.GenerateSpeechForDuration(voicePreviewText, req.Voice, req.Rate, 0)
	if err != nil {
		return nil, err
	}
	audioDuration, err := probeDuration(audioPath)
	if err != nil {
		return nil, fmt.Errorf("không thể xác định thời lượng audio preview: %w", err)
	}
	return &model.TTSPreviewResponse{
		AudioURL: "/storage/tts/" + filepath.Base(audioPath),
		Text:     voicePreviewText,
		Voice:    req.Voice,
		Duration: audioDuration,
	}, nil
}

func (s *TTSService) GenerateSpeech(text, voice string, rate float64) (string, error) {
	return s.GenerateSpeechForDuration(text, voice, rate, 0)
}

func (s *TTSService) GenerateSpeechForDuration(text, voice string, rate, targetDuration float64) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", fmt.Errorf("speech text is empty")
	}
	if rate <= 0 {
		rate = 1
	}
	if rate < 0.7 {
		rate = 0.7
	} else if rate > 1.3 {
		rate = 1.3
	}
	if err := os.MkdirAll(s.AudioDir, 0755); err != nil {
		return "", fmt.Errorf("không thể tạo thư mục lưu giọng đọc: %w", err)
	}
	if referencePath, isCustomVoice := s.customVoicePath(voice); isCustomVoice {
		return s.generateClonedSpeechForDuration(text, voice, referencePath, rate, targetDuration)
	}
	modelPath, speakerID, err := s.resolveVoice(voice)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(modelPath); err != nil {
		return "", fmt.Errorf("không tìm thấy model giọng đọc tiếng Việt cục bộ %q: %w", modelPath, err)
	}

	hash := md5.Sum([]byte(fmt.Sprintf("%s_%s_%v_%.2f_%.3f", text, modelPath, speakerID, rate, targetDuration)))
	audioPath := filepath.Join(s.AudioDir, fmt.Sprintf("speech_%s.wav", hex.EncodeToString(hash[:8])))
	rawAudioPath := filepath.Join(s.AudioDir, fmt.Sprintf("speech_%s_raw.wav", hex.EncodeToString(hash[:8])))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.PiperPython,
		"-m", "piper",
		"-m", modelPath,
		"-f", rawAudioPath,
	)
	if speakerID != nil {
		cmd.Args = append(cmd.Args, "--speaker", strconv.Itoa(*speakerID))
	}
	cmd.Args = append(cmd.Args, "--", text)
	output, err := cmd.CombinedOutput()
	if err != nil {
		_ = os.Remove(rawAudioPath)
		if ctx.Err() != nil {
			return "", fmt.Errorf("Piper TTS chạy quá thời gian cho phép: %w", ctx.Err())
		}
		return "", fmt.Errorf("không thể chạy Piper TTS cục bộ (hãy cài piper-tts vào Python backend): %w: %s", err, strings.TrimSpace(string(output)))
	}
	return s.finalizeGeneratedSpeech(ctx, rawAudioPath, audioPath, rate, targetDuration, "Piper")
}

func (s *TTSService) generateClonedSpeechForDuration(text, voice, referencePath string, rate, targetDuration float64) (string, error) {
	hash := md5.Sum([]byte(fmt.Sprintf("%s_%s_%.2f_%.3f", text, voice, rate, targetDuration)))
	audioPath := filepath.Join(s.AudioDir, fmt.Sprintf("speech_%s.wav", hex.EncodeToString(hash[:8])))
	rawAudioPath := filepath.Join(s.AudioDir, fmt.Sprintf("speech_%s_raw.wav", hex.EncodeToString(hash[:8])))

	s.customSpeechMu.Lock()
	defer s.customSpeechMu.Unlock()
	if isValidCachedSpeech(audioPath, targetDuration) {
		return audioPath, nil
	}

	helperPath, ok := resolvePackagedAsset("scripts", "generate_vieneu_speech.py")
	if !ok {
		return "", fmt.Errorf("không tìm thấy script chạy VieNeu TTS cục bộ")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.PiperPython, helperPath, referencePath, rawAudioPath)
	cmd.Stdin = strings.NewReader(text)
	output, err := cmd.CombinedOutput()
	if err != nil {
		_ = os.Remove(rawAudioPath)
		if ctx.Err() != nil {
			return "", fmt.Errorf("VieNeu TTS chạy quá thời gian cho phép: %w", ctx.Err())
		}
		return "", fmt.Errorf("không thể clone giọng đọc cục bộ bằng VieNeu (hãy cài vieneu vào Python backend): %w: %s", err, strings.TrimSpace(string(output)))
	}
	return s.finalizeGeneratedSpeech(ctx, rawAudioPath, audioPath, rate, targetDuration, "VieNeu")
}

func isValidCachedSpeech(audioPath string, targetDuration float64) bool {
	info, err := os.Stat(audioPath)
	if err != nil || info.Size() <= 44 {
		return false
	}
	duration, err := probeDuration(audioPath)
	if err != nil {
		return false
	}
	return targetDuration <= 0 || math.Abs(duration-targetDuration) <= 0.1
}

func (s *TTSService) finalizeGeneratedSpeech(ctx context.Context, rawAudioPath, audioPath string, rate, targetDuration float64, engine string) (string, error) {
	info, err := os.Stat(rawAudioPath)
	if err != nil {
		return "", fmt.Errorf("%s không tạo được tệp giọng đọc: %w", engine, err)
	}
	if info.Size() <= 44 {
		_ = os.Remove(rawAudioPath)
		return "", fmt.Errorf("%s tạo ra tệp giọng đọc rỗng hoặc không hợp lệ", engine)
	}
	rawDuration, err := probeDuration(rawAudioPath)
	if err != nil {
		_ = os.Remove(rawAudioPath)
		return "", fmt.Errorf("không thể đo thời lượng giọng đọc %s: %w", engine, err)
	}
	tempo := rate
	if targetDuration > 0 {
		tempo = fitTempoFactor(rawDuration, targetDuration, rate)
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		_ = os.Remove(rawAudioPath)
		return "", fmt.Errorf("cần cài FFmpeg để hoàn tất giọng đọc đúng thời lượng: %w", err)
	}
	audioFilters := []string{buildAudioTempoFilter(tempo)}
	if targetDuration > 0 {
		audioFilters = append(audioFilters,
			fmt.Sprintf("apad=whole_dur=%.6f", targetDuration),
			fmt.Sprintf("atrim=duration=%.6f", targetDuration),
		)
	}
	cmd := exec.CommandContext(ctx, ffmpeg,
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", rawAudioPath,
		"-filter:a", strings.Join(audioFilters, ","),
		"-c:a", "pcm_s16le", audioPath,
	)
	output, err := cmd.CombinedOutput()
	_ = os.Remove(rawAudioPath)
	if err != nil {
		_ = os.Remove(audioPath)
		return "", fmt.Errorf("không thể căn thời lượng giọng đọc bằng FFmpeg: %w: %s", err, strings.TrimSpace(string(output)))
	}
	info, err = os.Stat(audioPath)
	if err != nil {
		return "", fmt.Errorf("không tìm thấy tệp giọng đọc sau khi tạo: %w", err)
	}
	if info.Size() <= 44 {
		return "", fmt.Errorf("tệp giọng đọc sau khi tạo rỗng hoặc không hợp lệ")
	}
	return audioPath, nil
}

func fitTempoFactor(sourceDuration, targetDuration, requestedRate float64) float64 {
	if sourceDuration <= 0 {
		if requestedRate > 0 {
			return requestedRate
		}
		return 1
	}
	if targetDuration <= 0 {
		if requestedRate > 0 {
			return requestedRate
		}
		return 1
	}
	return sourceDuration / targetDuration * 1.005
}

func buildAudioTempoFilter(tempo float64) string {
	if tempo <= 0 {
		tempo = 1
	}
	var filters []string
	for tempo > 2 {
		filters = append(filters, "atempo=2.000")
		tempo /= 2
	}
	for tempo < 0.5 {
		filters = append(filters, "atempo=0.500")
		tempo /= 0.5
	}
	filters = append(filters, fmt.Sprintf("atempo=%.6f", tempo))
	return strings.Join(filters, ",")
}

// GenerateScript uses Groq to write a short Vietnamese advertisement script.
func (s *TTSService) GenerateScript(productDescription, style string, duration float64, speechRate float64) (string, error) {
	return s.generateScript(productDescription, style, duration, speechRate, "", 0)
}

func (s *TTSService) GenerateDistinctScript(productDescription, style string, duration float64, speechRate float64, voice string, variant int, previousScripts []string) (string, error) {
	approaches := []string{
		"Mở đầu bằng một tình huống đời thường của khách hàng, rồi dẫn tự nhiên tới sản phẩm.",
		"Mở đầu bằng cách gọi tên nhu cầu hoặc vấn đề của khách hàng, sau đó giới thiệu sản phẩm.",
		"Mở đầu bằng một câu gợi tò mò về trải nghiệm mua sắm, rồi tập trung vào điểm đã nêu trong mô tả.",
		"Mở đầu bằng lời trò chuyện trực tiếp với người xem, kết thúc bằng lời mời tìm hiểu sản phẩm.",
		"Mở đầu bằng một nhận xét ngắn gọn về lựa chọn mua sắm, rồi giới thiệu sản phẩm theo cách mới.",
	}
	if variant < 1 {
		return "", fmt.Errorf("số thứ tự video phải lớn hơn 0")
	}
	syllablesPerSecond, err := s.estimateSyllablesPerSecond(voice)
	if err != nil {
		return "", fmt.Errorf("không thể hiệu chuẩn tốc độ tự nhiên của giọng đọc: %w", err)
	}
	targetWords := scriptTargetWords(duration, speechRate, syllablesPerSecond)
	approach := approaches[(variant-1)%len(approaches)]
	previous := append([]string(nil), previousScripts...)
	for attempt := 1; attempt <= 3; attempt++ {
		variation := fmt.Sprintf(
			"Đây là video số %d trong một bộ nhiều video. Hướng triển khai riêng: %s\n"+
				"Viết mới hoàn toàn, không lặp lại câu mở đầu, cách triển khai hay câu kết của các kịch bản trước. "+
				"Không được sao chép nguyên câu hoặc diễn đạt lại sát nghĩa các kịch bản sau:\n%s",
			variant, approach, strings.Join(previous, "\n---\n"),
		)
		if attempt > 1 {
			variation += fmt.Sprintf("\nLần viết lại %d: hãy đổi cách diễn đạt rõ rệt và bảo đảm kịch bản khác tất cả nội dung liệt kê.", attempt)
		}
		script, err := s.generateScript(productDescription, style, duration, speechRate, variation, targetWords)
		if err != nil {
			return "", err
		}
		if !isDuplicateScript(script, previous) {
			return script, nil
		}
		previous = append(previous, script)
	}
	return "", fmt.Errorf("Groq trả về kịch bản trùng sau 3 lần thử; chưa thể bảo đảm lời thoại riêng cho video %d", variant)
}

func (s *TTSService) estimateSyllablesPerSecond(voice string) (float64, error) {
	if strings.HasPrefix(voice, "custom-") {
		if _, exists := s.customVoicePath(voice); !exists {
			return 0, fmt.Errorf("không tìm thấy giọng tùy chỉnh %q", voice)
		}
		return 4, nil
	}
	modelPath, speakerID, err := s.resolveVoice(voice)
	if err != nil {
		return 0, err
	}
	cacheKey := fmt.Sprintf("%s:%v", modelPath, speakerID)

	s.calibrationMu.Lock()
	defer s.calibrationMu.Unlock()
	if rate, ok := s.syllablesPerSecond[cacheKey]; ok {
		return rate, nil
	}

	audioPath, err := s.GenerateSpeechForDuration(voiceCalibrationText, voice, 1, 0)
	if err != nil {
		return 0, err
	}
	defer os.Remove(audioPath)
	duration, err := probeDuration(audioPath)
	if err != nil {
		return 0, fmt.Errorf("không thể đo audio hiệu chuẩn: %w", err)
	}
	if duration <= 0 {
		return 0, fmt.Errorf("audio hiệu chuẩn có thời lượng không hợp lệ")
	}
	measuredRate := float64(len(strings.Fields(voiceCalibrationText))) / duration
	if measuredRate <= 0 || math.IsNaN(measuredRate) || math.IsInf(measuredRate, 0) {
		return 0, fmt.Errorf("tốc độ tiếng/giây đo được không hợp lệ")
	}
	if s.syllablesPerSecond == nil {
		s.syllablesPerSecond = make(map[string]float64)
	}
	s.syllablesPerSecond[cacheKey] = measuredRate
	return measuredRate, nil
}

func scriptTargetWords(duration, speechRate, syllablesPerSecond float64) int {
	if duration <= 0 {
		duration = 30
	}
	if speechRate < 0.7 || speechRate > 1.3 || math.IsNaN(speechRate) {
		speechRate = 1
	}
	if syllablesPerSecond <= 0 || math.IsNaN(syllablesPerSecond) || math.IsInf(syllablesPerSecond, 0) {
		syllablesPerSecond = 2.4
	}
	targetWords := int(math.Round(duration * speechRate * syllablesPerSecond))
	return min(500, max(15, targetWords))
}

func (s *TTSService) generateScript(productDescription, style string, duration float64, speechRate float64, variation string, requestedTargetWords int) (string, error) {
	if strings.TrimSpace(s.GroqAPIKey) == "" {
		return "", fmt.Errorf("chưa cấu hình GROQ_API_KEY trong backend/.env")
	}
	if duration <= 0 {
		duration = 30
	}
	if speechRate < 0.7 || speechRate > 1.3 {
		speechRate = 1
	}
	targetWords := requestedTargetWords
	if targetWords <= 0 {
		targetWords = scriptTargetWords(duration, speechRate, 2.4)
	}
	styleDescription := scriptStyleDescription(style)
	if strings.TrimSpace(productDescription) == "" {
		productDescription = "một sản phẩm chất lượng dành cho khách hàng"
	}

	messages := []map[string]string{
		{
			"role":    "system",
			"content": "Bạn là copywriter quảng cáo tiếng Việt. Viết lời thoại tự nhiên phù hợp chính xác với thời lượng và mục tiêu số tiếng trong yêu cầu. Đếm mỗi cụm phân tách bằng dấu cách là một tiếng; giữ độ dài trong khoảng 90%-110% mục tiêu. Chỉ nêu dữ kiện được ghi rõ trong mô tả sản phẩm. Không suy diễn công dụng, chất liệu, chất lượng, kết quả, giá, khuyến mãi, chứng nhận, bảo hành hoặc cam kết. Nếu thiếu thông tin, giới thiệu trung tính. Không dùng Markdown, tiêu đề hay giải thích; chỉ trả về lời thoại.",
		},
		{
			"role":    "user",
			"content": fmt.Sprintf("%s\nPhong cách: %s\nThời lượng video: %.1f giây\nTốc độ đọc: %.1fx\nĐộ dài mục tiêu: khoảng %d tiếng tiếng Việt được phân tách bằng dấu cách.\nMô tả sản phẩm: %s", variation, styleDescription, duration, speechRate, targetWords, strings.TrimSpace(productDescription)),
		},
	}
	requestBody := map[string]any{"model": s.GroqModel, "messages": messages}
	maxTokens := min(2500, max(500, targetWords*8+300))
	if strings.HasPrefix(strings.ToLower(s.GroqModel), "openai/gpt-oss-") {
		requestBody["reasoning_effort"] = "low"
	} else {
		requestBody["temperature"] = 0.3
	}

	var result struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	client := &http.Client{Timeout: 45 * time.Second}
	for attempt := 0; attempt < 2; attempt++ {
		if strings.HasPrefix(strings.ToLower(s.GroqModel), "openai/gpt-oss-") {
			requestBody["max_completion_tokens"] = maxTokens
		} else {
			requestBody["max_tokens"] = maxTokens
		}
		payload, err := json.Marshal(requestBody)
		if err != nil {
			return "", fmt.Errorf("không thể tạo yêu cầu Groq: %w", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.groq.com/openai/v1/chat/completions", bytes.NewReader(payload))
		if err != nil {
			cancel()
			return "", fmt.Errorf("không thể tạo yêu cầu Groq: %w", err)
		}
		request.Header.Set("Authorization", "Bearer "+s.GroqAPIKey)
		request.Header.Set("Content-Type", "application/json")
		response, err := client.Do(request)
		if err != nil {
			cancel()
			return "", fmt.Errorf("không kết nối được Groq: %w", err)
		}
		responseBody, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		response.Body.Close()
		cancel()
		if readErr != nil {
			return "", fmt.Errorf("không đọc được phản hồi Groq: %w", readErr)
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return "", fmt.Errorf("Groq trả HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))
		}
		if err := json.Unmarshal(responseBody, &result); err != nil {
			return "", fmt.Errorf("phản hồi Groq không hợp lệ: %w", err)
		}
		if len(result.Choices) == 0 {
			return "", fmt.Errorf("Groq không trả về choice nào")
		}

		choice := result.Choices[0]
		script := strings.TrimSpace(choice.Message.Content)
		if script == "" {
			return "", fmt.Errorf("Groq không trả về kịch bản (finish_reason=%s)", choice.FinishReason)
		}
		if choice.FinishReason != "length" && hasCompleteSentenceEnding(script) {
			return script, nil
		}
		if attempt == 1 {
			return "", fmt.Errorf("Groq vẫn trả kịch bản chưa trọn câu sau lần thử lại (finish_reason=%s)", choice.FinishReason)
		}

		messages = append(messages,
			map[string]string{"role": "assistant", "content": script},
			map[string]string{"role": "user", "content": fmt.Sprintf("Hãy viết lại toàn bộ kịch bản thành lời thoại hoàn chỉnh trong khoảng %d tiếng. Kết thúc bằng dấu chấm, chấm hỏi hoặc chấm than. Không dừng giữa câu; chỉ trả về bản hoàn chỉnh.", targetWords)},
		)
		requestBody["messages"] = messages
		maxTokens = min(4000, maxTokens*2)
	}
	return "", fmt.Errorf("không thể tạo kịch bản hoàn chỉnh")
}

func scriptStyleDescription(style string) string {
	description := map[string]string{
		"professional": "chuyên nghiệp, rõ ràng và đáng tin cậy",
		"friendly":     "thân thiện, gần gũi như đang trò chuyện",
		"energetic":    "năng lượng, nhịp nhanh và hào hứng",
		"storytelling": "kể chuyện tự nhiên, giàu cảm xúc nhưng ngắn gọn",
		"adam_drama":   "hài hước, có tình huống drama đời thường và đối thoại duyên dáng; người kể xưng anh hoặc chồng khi phù hợp, không lạm dụng và không biến thành cãi vã",
		"adam_viral":   "phong cách quảng cáo viral vui nhộn, nhịp nhanh, câu ngắn, có cảm thán mạnh và bất ngờ; chỉ dùng cảm thán tự nhiên như 'Trời má', 'Đậu xanh' khi phù hợp, tránh lặp hoặc phản cảm",
		"dan_da":       "giọng miền quê chân chất, mộc mạc, từ ngữ bình dị và gần gũi; không giả giọng quá đà, không tự ý thêm thông tin địa phương hay công dụng sản phẩm",
	}[style]
	if description == "" {
		return "chuyên nghiệp, rõ ràng và đáng tin cậy"
	}
	return description
}

func hasCompleteSentenceEnding(script string) bool {
	trimmed := strings.TrimRight(strings.TrimSpace(script), "\"'”’»)]}")
	if trimmed == "" {
		return false
	}
	last := []rune(trimmed)[len([]rune(trimmed))-1]
	return strings.ContainsRune(".!?…。！？", last)
}
