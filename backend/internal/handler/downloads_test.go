package handler

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ai-ads-studio/backend/internal/model"
	"ai-ads-studio/backend/internal/service"
)

func TestUploadCustomVoiceRequiresConsent(t *testing.T) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.Close(); err != nil {
		t.Fatalf("close multipart form: %v", err)
	}

	handler := NewHandler(nil, service.NewTTSServiceWithVoiceDir(t.TempDir(), t.TempDir()))
	request := httptest.NewRequest(http.MethodPost, "/api/tts/voices/custom", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	response := httptest.NewRecorder()

	handler.UploadCustomVoice(response, request)

	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "xác nhận quyền sử dụng") {
		t.Fatalf("UploadCustomVoice() = HTTP %d %q; want consent-required error", response.Code, response.Body.String())
	}
}

func TestCustomVoiceSamplePlaybackIsAvailableUntilDeletion(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	samplePath := filepath.Join(t.TempDir(), "sample.wav")
	if output, err := exec.Command(ffmpeg, "-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=5", samplePath).CombinedOutput(); err != nil {
		t.Fatalf("create voice sample: %v: %s", err, output)
	}
	sample, err := os.ReadFile(samplePath)
	if err != nil {
		t.Fatalf("read voice sample: %v", err)
	}

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "sample.wav")
	if err != nil {
		t.Fatalf("create sample form: %v", err)
	}
	if _, err := part.Write(sample); err != nil {
		t.Fatalf("write sample form: %v", err)
	}
	if err := form.Close(); err != nil {
		t.Fatalf("close sample form: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/tts/voices/custom", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	if err := request.ParseMultipartForm(1 << 20); err != nil {
		t.Fatalf("parse sample form: %v", err)
	}
	defer request.MultipartForm.RemoveAll()

	ttsService := service.NewTTSServiceWithVoiceDir(t.TempDir(), t.TempDir())
	voice, err := ttsService.SaveCustomVoice(request.MultipartForm.File["file"][0], "Giọng kiểm thử")
	if err != nil {
		t.Fatalf("SaveCustomVoice() error = %v", err)
	}
	handler := NewHandler(nil, ttsService)

	sampleRequest := httptest.NewRequest(http.MethodGet, "/api/tts/voices/custom/"+voice.ID+"/sample", nil)
	sampleRequest.SetPathValue("id", voice.ID)
	sampleResponse := httptest.NewRecorder()
	handler.GetCustomVoiceSample(sampleResponse, sampleRequest)
	if sampleResponse.Code != http.StatusOK || sampleResponse.Header().Get("Content-Type") != "audio/wav" {
		t.Fatalf("GetCustomVoiceSample() = HTTP %d, Content-Type %q; want audio/wav", sampleResponse.Code, sampleResponse.Header().Get("Content-Type"))
	}

	renameRequest := httptest.NewRequest(http.MethodPut, "/api/tts/voices/custom/"+voice.ID+"/name", strings.NewReader(`{"name":"Giọng quảng cáo"}`))
	renameRequest.SetPathValue("id", voice.ID)
	renameResponse := httptest.NewRecorder()
	handler.UpdateCustomVoiceName(renameResponse, renameRequest)
	var renameResult struct {
		Data model.VoiceOption `json:"data"`
	}
	if err := json.Unmarshal(renameResponse.Body.Bytes(), &renameResult); err != nil {
		t.Fatalf("decode renamed voice response: %v", err)
	}
	if renameResponse.Code != http.StatusOK || renameResult.Data.Name != "Giọng quảng cáo" {
		t.Fatalf("UpdateCustomVoiceName() = HTTP %d %+v; want named voice", renameResponse.Code, renameResult.Data)
	}

	if err := ttsService.DeleteCustomVoice(voice.ID); err != nil {
		t.Fatalf("DeleteCustomVoice() error = %v", err)
	}
	deletedResponse := httptest.NewRecorder()
	handler.GetCustomVoiceSample(deletedResponse, sampleRequest)
	if deletedResponse.Code != http.StatusNotFound {
		t.Fatalf("GetCustomVoiceSample() after deletion = HTTP %d, want 404", deletedResponse.Code)
	}
}

func TestDownloadAllOutputs(t *testing.T) {
	outputDir := t.TempDir()
	videoName := "remix-output.mp4"
	videoContent := []byte("video data")
	if err := os.WriteFile(filepath.Join(outputDir, videoName), videoContent, 0600); err != nil {
		t.Fatalf("write video fixture: %v", err)
	}
	manifest, err := json.Marshal([]model.OutputVideo{{
		ID:       "video-1",
		Filename: videoName,
	}})
	if err != nil {
		t.Fatalf("marshal video manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outputDir, "videos.json"), manifest, 0600); err != nil {
		t.Fatalf("write video manifest: %v", err)
	}

	remixService := service.NewRemixService(t.TempDir(), outputDir, nil, nil)
	handler := NewHandler(remixService, nil)
	request := httptest.NewRequest(http.MethodGet, "/api/videos/download", nil)
	response := httptest.NewRecorder()

	handler.DownloadAllOutputs(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("DownloadAllOutputs() status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
	if got := response.Header().Get("Content-Type"); got != "application/zip" {
		t.Fatalf("Content-Type = %q, want application/zip", got)
	}
	if got := response.Header().Get("Content-Disposition"); !strings.Contains(got, `filename=all-videos.zip`) {
		t.Fatalf("Content-Disposition = %q, want all-videos.zip attachment", got)
	}

	archive, err := zip.NewReader(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len()))
	if err != nil {
		t.Fatalf("read downloaded ZIP: %v", err)
	}
	if len(archive.File) != 1 || archive.File[0].Name != videoName {
		t.Fatalf("ZIP entries = %#v, want %q", archive.File, videoName)
	}
	entry, err := archive.File[0].Open()
	if err != nil {
		t.Fatalf("open ZIP entry: %v", err)
	}
	defer entry.Close()
	gotContent, err := io.ReadAll(entry)
	if err != nil {
		t.Fatalf("read ZIP entry: %v", err)
	}
	if !bytes.Equal(gotContent, videoContent) {
		t.Fatalf("ZIP content = %q, want %q", gotContent, videoContent)
	}
}

func TestDownloadAllOutputsReturnsNotFoundWhenEmpty(t *testing.T) {
	remixService := service.NewRemixService(t.TempDir(), t.TempDir(), nil, nil)
	handler := NewHandler(remixService, nil)
	request := httptest.NewRequest(http.MethodGet, "/api/videos/download", nil)
	response := httptest.NewRecorder()

	handler.DownloadAllOutputs(response, request)

	if response.Code != http.StatusNotFound {
		t.Fatalf("DownloadAllOutputs() status = %d, want %d", response.Code, http.StatusNotFound)
	}
}

func TestDownloadSelectedOutputsReturnsOnlyRequestedVideo(t *testing.T) {
	outputDir := t.TempDir()
	outputs := []model.OutputVideo{
		{ID: "video-1", Filename: "remix-1.mp4"},
		{ID: "video-2", Filename: "remix-2.mp4"},
	}
	for _, output := range outputs {
		if err := os.WriteFile(filepath.Join(outputDir, output.Filename), []byte(output.ID), 0600); err != nil {
			t.Fatalf("write video fixture %q: %v", output.Filename, err)
		}
	}
	manifest, err := json.Marshal(outputs)
	if err != nil {
		t.Fatalf("marshal video manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outputDir, "videos.json"), manifest, 0600); err != nil {
		t.Fatalf("write video manifest: %v", err)
	}

	remixService := service.NewRemixService(t.TempDir(), outputDir, nil, nil)
	handler := NewHandler(remixService, nil)
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/videos/download",
		strings.NewReader(`{"videoIds":["video-2"]}`),
	)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	handler.DownloadSelectedOutputs(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("DownloadSelectedOutputs() status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
	archive, err := zip.NewReader(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len()))
	if err != nil {
		t.Fatalf("read downloaded ZIP: %v", err)
	}
	if len(archive.File) != 1 || archive.File[0].Name != "remix-2.mp4" {
		t.Fatalf("ZIP entries = %#v, want only remix-2.mp4", archive.File)
	}
}
