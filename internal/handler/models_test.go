package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/chaojimct/cli-agent-gateway/internal/cursor"
)

func TestModelsHandlerNilRunner(t *testing.T) {
	// When runner is nil, handler should return 200 with static model list.
	h := NewModelsHandler(nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status=%d want 200", w.Code)
	}

	var resp struct {
		Object string        `json:"object"`
		Data   []modelEntry  `json:"data"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Object != "list" {
		t.Fatalf("object=%q want list", resp.Object)
	}
	static := cursor.AvailableModels()
	if len(resp.Data) != len(static) {
		t.Fatalf("got %d models, want %d (static fallback)", len(resp.Data), len(static))
	}
}

func TestModelsHandlerResponseShape(t *testing.T) {
	// Verify response structure matches OpenAI /v1/models format.
	h := NewModelsHandler(nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status=%d want 200", w.Code)
	}

	ct := w.Header().Get("Content-Type")
	if ct != "application/json" {
		t.Fatalf("Content-Type=%q want application/json", ct)
	}

	var raw map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&raw); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if raw["object"] != "list" {
		t.Fatalf(`object=%v want "list"`, raw["object"])
	}
	data, ok := raw["data"].([]interface{})
	if !ok {
		t.Fatal("data is not an array")
	}
	if len(data) == 0 {
		t.Fatal("data is empty")
	}
	for _, item := range data {
		entry, ok := item.(map[string]interface{})
		if !ok {
			t.Fatal("data entry is not an object")
		}
		if _, ok := entry["id"]; !ok {
			t.Fatal("data entry missing id")
		}
		if entry["object"] != "model" {
			t.Fatalf("entry object=%v want model", entry["object"])
		}
	}
}
