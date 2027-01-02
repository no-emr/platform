package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// Transcriber turns audio into text over the OpenAI-compatible
// /audio/transcriptions API, which OpenAI, Groq, Azure OpenAI and local
// Whisper servers (faster-whisper-server, whisper.cpp, LocalAI, vLLM) offer.
// It sends the audio and keeps nothing: the transcript is returned to the
// caller only.
type Transcriber struct {
	http    *http.Client
	baseURL string
	apiKey  string
	model   string
	prompt  string
	timeout time.Duration
}

// TranscriberConfig configures a Transcriber
type TranscriberConfig struct {
	// BaseURL is the API root, ending before /audio/transcriptions
	BaseURL string
	APIKey  string
	// Model is the speech model (default whisper-1)
	Model string
	// Prompt is optional vocabulary for the speech model (drug names, terms)
	Prompt  string
	Timeout time.Duration
}

// MaxAudioBytes is the largest voice note sent for transcription (the OpenAI limit)
const MaxAudioBytes = 25 << 20

// NewTranscriber creates a Transcriber. BaseURL is required: speech is
// sent nowhere unless the host names a server.
func NewTranscriber(cfg TranscriberConfig) (*Transcriber, error) {
	if cfg.BaseURL == "" {
		return nil, fmt.Errorf("transcription server is required (TRANSCRIBE_BASE_URL)")
	}
	if cfg.Model == "" {
		cfg.Model = "whisper-1"
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 120 * time.Second
	}
	return &Transcriber{http: &http.Client{}, baseURL: strings.TrimRight(cfg.BaseURL, "/"), apiKey: cfg.APIKey,
		model: cfg.Model, prompt: cfg.Prompt, timeout: cfg.Timeout}, nil
}

// Model names the speech model
func (t *Transcriber) Model() string { return t.model }

// audioExtensions name the upload, which some servers use to pick a decoder
var audioExtensions = map[string]string{
	"audio/mpeg": "mp3", "audio/mp3": "mp3", "audio/mp4": "m4a", "audio/m4a": "m4a", "audio/x-m4a": "m4a",
	"audio/aac": "aac", "audio/wav": "wav", "audio/x-wav": "wav", "audio/wave": "wav", "audio/webm": "webm",
	"audio/ogg": "ogg", "audio/opus": "ogg", "audio/flac": "flac", "audio/amr": "amr", "audio/3gpp": "3gp",
}

// Transcribe returns the text spoken in audio. Errors carry the server's
// status, never the audio or any transcript.
func (t *Transcriber) Transcribe(ctx context.Context, tenantID string, audio []byte, mimeType string) (string, error) {
	if len(audio) == 0 {
		return "", fmt.Errorf("transcribe: no audio")
	}
	if len(audio) > MaxAudioBytes {
		return "", fmt.Errorf("transcribe: audio is %d bytes; at most %d are sent", len(audio), MaxAudioBytes)
	}
	mt, _, _ := mime.ParseMediaType(mimeType)
	ext := audioExtensions[strings.ToLower(mt)]
	if ext == "" {
		ext = "bin"
	}

	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("model", t.model)
	_ = w.WriteField("response_format", "json")
	if t.prompt != "" {
		_ = w.WriteField("prompt", t.prompt)
	}
	part, err := w.CreatePart(map[string][]string{
		"Content-Disposition": {`form-data; name="file"; filename="voice-note.` + ext + `"`},
		"Content-Type":        {mimeType},
	})
	if err != nil {
		return "", fmt.Errorf("transcribe: %w", err)
	}
	if _, err := part.Write(audio); err != nil {
		return "", fmt.Errorf("transcribe: %w", err)
	}
	if err := w.Close(); err != nil {
		return "", fmt.Errorf("transcribe: %w", err)
	}
	defer clear(body.Bytes())

	ctx, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.baseURL+"/audio/transcriptions", &body)
	if err != nil {
		return "", fmt.Errorf("transcribe: %w", err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	if t.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+t.apiKey)
	}
	resp, err := t.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("transcribe: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", fmt.Errorf("transcribe: read answer: %w", err)
	}
	defer clear(data)
	if resp.StatusCode != http.StatusOK {
		// The body may echo the request; only the status is reported
		return "", fmt.Errorf("transcribe: server answered %d", resp.StatusCode)
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", fmt.Errorf("transcribe: answer is not JSON with text")
	}
	return strings.TrimSpace(out.Text), nil
}
