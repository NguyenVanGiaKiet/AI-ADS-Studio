package service

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"math"
	"mime/multipart"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"net/http/httptest"
)

func TestCustomVoiceProfileLifecycleAndScriptCalibration(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}

	workDir := t.TempDir()
	samplePath := filepath.Join(workDir, "sample.mp3")
	if output, err := exec.Command(ffmpeg, "-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=12", "-c:a", "libmp3lame", samplePath).CombinedOutput(); err != nil {
		t.Fatalf("create voice sample: %v: %s", err, output)
	}
	sample, err := os.ReadFile(samplePath)
	if err != nil {
		t.Fatalf("read voice sample: %v", err)
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "my-voice.mp3")
	if err != nil {
		t.Fatalf("create multipart voice sample: %v", err)
	}
	if _, err := part.Write(sample); err != nil {
		t.Fatalf("write multipart voice sample: %v", err)
	}
	if err := form.Close(); err != nil {
		t.Fatalf("close multipart voice sample: %v", err)
	}
	request := httptest.NewRequest("POST", "/upload", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	if err := request.ParseMultipartForm(1 << 20); err != nil {
		t.Fatalf("parse multipart voice sample: %v", err)
	}
	defer request.MultipartForm.RemoveAll()

	audioDir := filepath.Join(workDir, "audio")
	voiceDir := filepath.Join(workDir, "voices")
	service := NewTTSServiceWithVoiceDir(audioDir, voiceDir)
	voice, err := service.SaveCustomVoice(request.MultipartForm.File["file"][0], "Giọng quảng cáo của tôi")
	if err != nil {
		t.Fatalf("SaveCustomVoice() error = %v", err)
	}
	if voice.Name != "Giọng quảng cáo của tôi" {
		t.Fatalf("saved voice name = %q, want custom display name", voice.Name)
	}
	if !strings.HasPrefix(voice.ID, "custom-") {
		t.Fatalf("custom voice ID = %q, want custom- prefix", voice.ID)
	}
	savedPath, exists := service.customVoicePath(voice.ID)
	if !exists || filepath.Ext(savedPath) != ".wav" {
		t.Fatalf("custom voice path = %q, exists = %t; want normalized WAV", savedPath, exists)
	}
	duration, err := probeDuration(savedPath)
	if err != nil || math.Abs(duration-12) > 0.1 {
		t.Fatalf("normalized MP3 sample duration = %v, %v; want about 12 seconds", duration, err)
	}

	restartedService := NewTTSServiceWithVoiceDir(audioDir, voiceDir)
	voices, err := restartedService.GetCustomVoices()
	if err != nil || len(voices) != 1 || voices[0].ID != voice.ID || voices[0].Name != "Giọng quảng cáo của tôi" {
		t.Fatalf("GetCustomVoices() = %#v, %v; want uploaded custom voice", voices, err)
	}
	if rate, err := restartedService.estimateSyllablesPerSecond(voice.ID); err != nil || rate != 4 {
		t.Fatalf("estimateSyllablesPerSecond(custom) = %v, %v; want local default rate 4", rate, err)
	}
	updatedVoice, err := restartedService.UpdateCustomVoiceName(voice.ID, "Giọng quay video")
	if err != nil || updatedVoice.Name != "Giọng quay video" {
		t.Fatalf("UpdateCustomVoiceName() = %+v, %v; want renamed voice", updatedVoice, err)
	}
	renamedService := NewTTSServiceWithVoiceDir(audioDir, voiceDir)
	renamedVoices, err := renamedService.GetCustomVoices()
	if err != nil || len(renamedVoices) != 1 || renamedVoices[0].Name != "Giọng quay video" {
		t.Fatalf("GetCustomVoices() after rename = %#v, %v; want persisted display name", renamedVoices, err)
	}
	if err := restartedService.DeleteCustomVoice(voice.ID); err != nil {
		t.Fatalf("DeleteCustomVoice() error = %v", err)
	}
	if _, exists := restartedService.customVoicePath(voice.ID); exists {
		t.Fatal("custom voice remained registered after deletion")
	}
}

func TestMigrateCustomVoiceProfilesToModelsDirectory(t *testing.T) {
	workDir := t.TempDir()
	legacyDir := filepath.Join(workDir, "storage", "voice_profiles")
	modelsDir := filepath.Join(workDir, "models")
	if err := os.MkdirAll(legacyDir, 0755); err != nil {
		t.Fatalf("create legacy voice directory: %v", err)
	}
	voiceID := "custom-existing"
	legacySample := filepath.Join(legacyDir, voiceID+".wav")
	if err := os.WriteFile(legacySample, []byte("voice sample"), 0600); err != nil {
		t.Fatalf("create legacy voice sample: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "unrelated.txt"), []byte("keep"), 0600); err != nil {
		t.Fatalf("create unrelated legacy file: %v", err)
	}

	if err := MigrateCustomVoiceProfiles(legacyDir, modelsDir); err != nil {
		t.Fatalf("MigrateCustomVoiceProfiles() error = %v", err)
	}
	if _, err := os.Stat(legacySample); !os.IsNotExist(err) {
		t.Fatalf("legacy voice sample still exists, stat error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(modelsDir, voiceID+".wav")); err != nil {
		t.Fatalf("migrated voice sample not found: %v", err)
	}
	if _, err := os.Stat(filepath.Join(legacyDir, "unrelated.txt")); err != nil {
		t.Fatalf("unrelated legacy file was changed: %v", err)
	}

	svc := NewTTSServiceWithVoiceDir(t.TempDir(), modelsDir)
	voices, err := svc.GetCustomVoices()
	if err != nil || len(voices) != 1 || voices[0].ID != voiceID {
		t.Fatalf("GetCustomVoices() after migration = %#v, %v; want migrated voice", voices, err)
	}
}

func TestCustomVoicePreviewReusesValidGeneratedAudio(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}

	audioDir := t.TempDir()
	voiceID := "custom-cached"
	text := "Đây là bản nghe thử giọng."
	rate := 0.8
	targetDuration := 5.0
	hash := md5.Sum([]byte(fmt.Sprintf("%s_%s_%.2f_%.3f", text, voiceID, rate, targetDuration)))
	cachedPath := filepath.Join(audioDir, fmt.Sprintf("speech_%s.wav", hex.EncodeToString(hash[:8])))
	if output, err := exec.Command(ffmpeg, "-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=5", "-c:a", "pcm_s16le", cachedPath).CombinedOutput(); err != nil {
		t.Fatalf("create cached preview: %v: %s", err, output)
	}

	svc := NewTTSServiceWithVoiceDir(audioDir, t.TempDir())
	svc.PiperPython = filepath.Join(t.TempDir(), "python-must-not-run.exe")
	svc.customVoices[voiceID] = filepath.Join(t.TempDir(), "reference.wav")

	got, err := svc.GenerateSpeechForDuration(text, voiceID, rate, targetDuration)
	if err != nil {
		t.Fatalf("GenerateSpeechForDuration() error = %v; want cached preview", err)
	}
	if got != cachedPath {
		t.Fatalf("GenerateSpeechForDuration() = %q, want cached path %q", got, cachedPath)
	}
}

func TestHasCompleteSentenceEnding(t *testing.T) {
	tests := []struct {
		name   string
		script string
		want   bool
	}{
		{name: "period", script: "Sản phẩm phù hợp với bạn.", want: true},
		{name: "exclamation with quote", script: "Chọn ngay hôm nay!\"", want: true},
		{name: "question", script: "Bạn đã sẵn sàng chưa?", want: true},
		{name: "truncated clause", script: "Sản phẩm phù hợp với", want: false},
		{name: "empty", script: "  ", want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := hasCompleteSentenceEnding(test.script); got != test.want {
				t.Fatalf("hasCompleteSentenceEnding(%q) = %t, want %t", test.script, got, test.want)
			}
		})
	}
}
func TestGetVoicesReturnsBundledVietnameseVoice(t *testing.T) {
	svc := NewTTSService(t.TempDir())
	voices, err := svc.GetVoices()
	if err != nil {
		t.Fatalf("GetVoices() unexpected error: %v", err)
	}
	if len(voices) == 0 {
		t.Fatal("GetVoices() returned no voices")
	}
	if voices[0].ID != freeVietnameseVoiceID {
		t.Fatalf("GetVoices()[0].ID = %q, want %q", voices[0].ID, freeVietnameseVoiceID)
	}
	if strings.Contains(voices[0].Name, "Piper") {
		t.Fatalf("GetVoices()[0].Name = %q, should not expose implementation details", voices[0].Name)
	}
}

func TestGetVoicesHidesConfiguredModelName(t *testing.T) {
	modelPath := filepath.Join(t.TempDir(), "custom-vietnamese.onnx")
	if err := os.WriteFile(modelPath, []byte("model"), 0600); err != nil {
		t.Fatalf("create custom model fixture: %v", err)
	}
	svc := NewTTSService(t.TempDir())
	svc.VoiceModelPath = modelPath

	voices, err := svc.GetVoices()
	if err != nil {
		t.Fatalf("GetVoices() error = %v", err)
	}
	if len(voices) == 0 {
		t.Fatal("GetVoices() returned no configured voice")
	}
	if strings.Contains(voices[0].Name, "custom-vietnamese") {
		t.Fatalf("GetVoices()[0] = %+v, should not expose the configured model filename", voices[0])
	}
}

func TestGetVoicesIncludesBundledPiperModels(t *testing.T) {
	svc := NewTTSService(t.TempDir())
	voices, err := svc.GetVoices()
	if err != nil {
		t.Fatalf("GetVoices() error = %v", err)
	}
	voiceIDs := make(map[string]bool, len(voices))
	for _, voice := range voices {
		voiceIDs[voice.ID] = true
	}
	for _, id := range []string{
		freeVietnameseVoiceID,
		"vi-vn-25hours-single",
		"vi-vn-csa-0",
		"vi-vn-csa-1",
		"vi-vn-csa-2",
		"vi-vn-csa-3",
		"vi-vn-csa-4",
	} {
		if !voiceIDs[id] {
			t.Errorf("GetVoices() did not include bundled voice %q", id)
		}
	}
	if len(voices) != 7 {
		t.Errorf("GetVoices() returned %d voices, want exactly 7 bundled Piper voices", len(voices))
	}
	for id := range voiceIDs {
		if strings.HasPrefix(id, "vi-vn-vivos-") {
			t.Errorf("GetVoices() unexpectedly included removed VIVOS voice %q", id)
		}
	}
}

func TestResolveVoiceUsesSelectedModelAndRejectsVivos(t *testing.T) {
	svc := NewTTSService(t.TempDir())
	svc.VoiceModelPath = filepath.Join("custom", "default-voice.onnx")

	modelPath, speakerID, err := svc.resolveVoice(freeVietnameseVoiceID)
	if err != nil {
		t.Fatalf("resolveVoice(default) error = %v", err)
	}
	if modelPath != svc.VoiceModelPath || speakerID != nil {
		t.Fatalf("resolveVoice(default) = (%q, %v), want custom model and no speaker ID", modelPath, speakerID)
	}

	for _, voiceID := range []string{"vi-vn-vivos-17", "vi-vn-vivos-0", "vi-vn-vivos-64"} {
		if _, _, err := svc.resolveVoice(voiceID); err == nil {
			t.Errorf("resolveVoice(%q) unexpectedly succeeded for removed VIVOS voice", voiceID)
		}
	}
	modelPath, speakerID, err = svc.resolveVoice("vi-vn-csa-3")
	if err != nil {
		t.Fatalf("resolveVoice(Piper v3) error = %v", err)
	}
	if filepath.Base(modelPath) != vietnameseCSAModel || speakerID == nil || *speakerID != 3 {
		t.Fatalf("resolveVoice(Piper v3) = (%q, %v), want Piper v3 model and speaker 3", modelPath, speakerID)
	}
	for _, voiceID := range []string{"vi-vn-csa-5", "vi-vn-csa-invalid"} {
		if _, _, err := svc.resolveVoice(voiceID); err == nil {
			t.Errorf("resolveVoice(%q) unexpectedly succeeded for invalid Piper v3 speaker", voiceID)
		}
	}
}

func TestGenerateScriptRequiresGroqAPIKey(t *testing.T) {
	svc := NewTTSService(t.TempDir())

	script, err := svc.GenerateScript("Áo khoác màu xanh", "friendly", 15, 1)
	if err == nil {
		t.Fatal("GenerateScript() expected an error when the Groq API key is missing")
	}
	if !strings.Contains(err.Error(), "GROQ_API_KEY") {
		t.Fatalf("GenerateScript() error = %q, want GROQ_API_KEY configuration guidance", err)
	}
	if script != "" {
		t.Fatalf("GenerateScript() script = %q, want empty script on error", script)
	}
}

func TestVoicePreviewUsesFixedStudioIntroduction(t *testing.T) {
	const want = "AI ADS Studio là nền tảng AI giúp tự động hóa quy trình tạo video quảng cáo chuyên nghiệp từ hình ảnh và thông tin sản phẩm, nhanh chóng, dễ dàng và tiết kiệm chi phí."
	if voicePreviewText != want {
		t.Fatalf("voicePreviewText = %q, want %q", voicePreviewText, want)
	}
}

func TestScriptStyleDescriptions(t *testing.T) {
	tests := []struct {
		style string
		want  string
	}{
		{style: "professional", want: "chuyên nghiệp"},
		{style: "adam_drama", want: "drama đời thường"},
		{style: "adam_viral", want: "cảm thán mạnh"},
		{style: "dan_da", want: "chân chất, mộc mạc"},
	}
	for _, test := range tests {
		if got := scriptStyleDescription(test.style); !strings.Contains(got, test.want) {
			t.Errorf("scriptStyleDescription(%q) = %q, want it to contain %q", test.style, got, test.want)
		}
	}
	if got := scriptStyleDescription("unknown"); got != scriptStyleDescription("professional") {
		t.Errorf("unknown style description = %q, want professional fallback %q", got, scriptStyleDescription("professional"))
	}
}

func TestGenerateSpeechRejectsUnknownVoice(t *testing.T) {
	svc := NewTTSService(t.TempDir())
	if _, err := svc.GenerateSpeech("Xin chào.", "remote-voice", 1); err == nil {
		t.Fatal("GenerateSpeech() expected an error for a voice that is not bundled")
	}
}

func TestFitTempoFactorMatchesTargetDuration(t *testing.T) {
	sourceDuration := 12.0
	targetDuration := 10.0
	tempo := fitTempoFactor(sourceDuration, targetDuration, 1)
	fittedDuration := sourceDuration / tempo
	if fittedDuration > targetDuration || targetDuration-fittedDuration > 0.1 {
		t.Fatalf("fitted duration = %.3f seconds, want within 0.1 seconds and not longer than target %.3f", fittedDuration, targetDuration)
	}
}

func TestFitTempoFactorFitsSpeechToTargetDuration(t *testing.T) {
	tests := []struct {
		name          string
		source        float64
		target        float64
		requestedRate float64
		want          float64
	}{
		{name: "slow speech to fill target duration", source: 8, target: 10, requestedRate: 1, want: 0.804},
		{name: "target fit takes precedence over requested rate", source: 8, target: 10, requestedRate: 1.3, want: 0.804},
		{name: "speed up speech that exceeds target", source: 12, target: 10, requestedRate: 0.7, want: 1.206},
		{name: "respect selected rate without duration target", source: 0, target: 0, requestedRate: 1.3, want: 1.3},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := fitTempoFactor(test.source, test.target, test.requestedRate); math.Abs(got-test.want) > 0.001 {
				t.Fatalf("fitTempoFactor() = %.3f, want %.3f", got, test.want)
			}
		})
	}
}

func TestScriptTargetWordsUsesCalibratedVoiceRateAndSelectedSpeed(t *testing.T) {
	tests := []struct {
		name      string
		duration  float64
		speed     float64
		voiceRate float64
		want      int
	}{
		{name: "normal voice speed", duration: 30, speed: 1, voiceRate: 4, want: 120},
		{name: "selected slower speech", duration: 30, speed: 0.7, voiceRate: 4, want: 84},
		{name: "selected faster speech", duration: 30, speed: 1.3, voiceRate: 4, want: 156},
		{name: "cap long scripts", duration: 60, speed: 1.3, voiceRate: 8, want: 500},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := scriptTargetWords(test.duration, test.speed, test.voiceRate); got != test.want {
				t.Fatalf("scriptTargetWords() = %d, want %d", got, test.want)
			}
		})
	}
}

func TestBuildAudioTempoFilterSplitsOutOfRangeFactors(t *testing.T) {
	tests := []struct {
		tempo float64
		want  string
	}{
		{tempo: 4, want: "atempo=2.000,atempo=2.000000"},
		{tempo: 0.25, want: "atempo=0.500,atempo=0.500000"},
	}
	for _, test := range tests {
		if got := buildAudioTempoFilter(test.tempo); got != test.want {
			t.Errorf("buildAudioTempoFilter(%v) = %q, want %q", test.tempo, got, test.want)
		}
	}
}

func TestEstimateSyllablesPerSecondUsesSelectedPiperVoice(t *testing.T) {
	modelPath := findBundledVoiceModel()
	if _, err := os.Stat(modelPath); err != nil {
		t.Skip("bundled Vietnamese Piper model is unavailable")
	}
	for _, executable := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(executable); err != nil {
			t.Skipf("%s is unavailable", executable)
		}
	}
	python := os.Getenv("PIPER_PYTHON")
	if python == "" {
		python = "python"
	}
	if err := exec.Command(python, "-m", "piper", "--help").Run(); err != nil {
		t.Skip("Piper runtime is unavailable")
	}

	svc := NewTTSService(t.TempDir())
	svc.PiperPython = python
	svc.VoiceModelPath = modelPath
	rate, err := svc.estimateSyllablesPerSecond(freeVietnameseVoiceID)
	if err != nil {
		t.Fatalf("estimateSyllablesPerSecond() error = %v", err)
	}
	if rate <= 0 {
		t.Fatalf("estimateSyllablesPerSecond() = %f, want positive measured rate", rate)
	}
	if cachedRate, err := svc.estimateSyllablesPerSecond(freeVietnameseVoiceID); err != nil || cachedRate != rate {
		t.Fatalf("cached estimate = %f, %v; want %f, nil", cachedRate, err, rate)
	}
}

func TestGenerateSpeechRateMaximumIsOnePointThree(t *testing.T) {
	svc := NewTTSService(t.TempDir())
	svc.VoiceModelPath = filepath.Join(t.TempDir(), "missing-model.onnx")
	_, err := svc.GenerateSpeechForDuration("Xin chào.", freeVietnameseVoiceID, 1.3, 0)
	if err == nil || !strings.Contains(err.Error(), "missing-model.onnx") {
		t.Fatalf("GenerateSpeechForDuration() error = %v, want model lookup error (rate 1.3 should pass validation)", err)
	}
}

func TestGenerateSpeechForDurationFitsGeneratedAudio(t *testing.T) {
	modelPath := findBundledVoiceModel()
	if _, err := os.Stat(modelPath); err != nil {
		t.Skip("bundled Vietnamese Piper model is unavailable")
	}
	for _, executable := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(executable); err != nil {
			t.Skipf("%s is unavailable", executable)
		}
	}
	python := os.Getenv("PIPER_PYTHON")
	if python == "" {
		python = "python"
	}
	if err := exec.Command(python, "-m", "piper", "--help").Run(); err != nil {
		t.Skip("Piper runtime is unavailable")
	}

	svc := NewTTSService(t.TempDir())
	svc.PiperPython = python
	svc.VoiceModelPath = modelPath
	const targetDuration = 4.0
	for _, voiceID := range []string{
		freeVietnameseVoiceID,
		"vi-vn-25hours-single",
		"vi-vn-csa-0",
		"vi-vn-csa-1",
		"vi-vn-csa-2",
		"vi-vn-csa-3",
		"vi-vn-csa-4",
	} {
		t.Run(voiceID, func(t *testing.T) {
			audioPath, err := svc.GenerateSpeechForDuration("Xin chào, đây là lời giới thiệu sản phẩm.", voiceID, 1, targetDuration)
			if err != nil {
				t.Fatalf("GenerateSpeechForDuration() error = %v", err)
			}
			actualDuration, err := probeDuration(audioPath)
			if err != nil {
				t.Fatalf("probe generated audio duration: %v", err)
			}
			if math.Abs(actualDuration-targetDuration) > 0.05 {
				t.Fatalf("generated audio duration = %.3f, want %.3f ± 0.05 seconds", actualDuration, targetDuration)
			}
		})
	}
}
