package ai

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTranscriber(t *testing.T) {
	audio := []byte("RIFF....WAVEfmt fake audio")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" || r.Header.Get("Authorization") != "Bearer k" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("multipart: %v", err)
		}
		if r.FormValue("model") != "whisper-large-v3" || r.FormValue("prompt") != "metformin" {
			t.Errorf("model %q prompt %q", r.FormValue("model"), r.FormValue("prompt"))
		}
		f, fh, err := r.FormFile("file")
		if err != nil {
			t.Fatalf("file: %v", err)
		}
		got, _ := io.ReadAll(f)
		if string(got) != string(audio) || !strings.HasSuffix(fh.Filename, ".wav") {
			t.Errorf("file %q %q", fh.Filename, got)
		}
		_, _ = w.Write([]byte(`{"text":"  Started metformin 500 twice a day. "}`))
	}))
	defer srv.Close()

	tr, err := NewTranscriber(TranscriberConfig{BaseURL: srv.URL + "/v1/", APIKey: "k", Model: "whisper-large-v3", Prompt: "metformin"})
	if err != nil {
		t.Fatal(err)
	}
	text, err := tr.Transcribe(context.Background(), "t", audio, "audio/wav")
	if err != nil || text != "Started metformin 500 twice a day." {
		t.Fatalf("Transcribe = %q, %v", text, err)
	}
	if tr.Model() != "whisper-large-v3" {
		t.Errorf("Model = %q", tr.Model())
	}
}

func TestTranscriberErrorsCarryNoContent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"could not decode: Started metformin"}`, http.StatusUnprocessableEntity)
	}))
	defer srv.Close()
	tr, _ := NewTranscriber(TranscriberConfig{BaseURL: srv.URL})
	_, err := tr.Transcribe(context.Background(), "t", []byte("x"), "audio/ogg")
	if err == nil || strings.Contains(err.Error(), "metformin") || !strings.Contains(err.Error(), "422") {
		t.Fatalf("error = %v", err)
	}
	if _, err := tr.Transcribe(context.Background(), "t", make([]byte, MaxAudioBytes+1), "audio/ogg"); err == nil {
		t.Error("oversized audio was sent")
	}
	if _, err := NewTranscriber(TranscriberConfig{}); err == nil {
		t.Error("a transcriber without a server was created")
	}
}
