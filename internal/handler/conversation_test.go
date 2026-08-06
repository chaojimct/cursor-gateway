package handler

import (
	"strings"
	"testing"

	"github.com/chaojimct/cli-agent-gateway/internal/config"
	"github.com/chaojimct/cli-agent-gateway/internal/cursor"
	"github.com/chaojimct/cli-agent-gateway/internal/session"
	"github.com/chaojimct/cli-agent-gateway/internal/translator"
)

func TestDeriveConversationIDStable(t *testing.T) {
	msgs := []translator.OpenAIChatMessage{
		{Role: "system", Content: "You are opencode"},
		{Role: "user", Content: "现在几点"},
	}
	a := deriveConversationID(msgs, "cursor/auto")
	b := deriveConversationID(append(msgs,
		translator.OpenAIChatMessage{Role: "assistant", Content: "4"},
		translator.OpenAIChatMessage{Role: "user", Content: "谢谢"},
	), "cursor/auto")
	if a == "" {
		t.Fatal("expected non-empty id")
	}
	if a != b {
		t.Fatalf("thread key should be stable: %q vs %q", a, b)
	}
	if len(a) < 10 || a[:5] != "auto:" {
		t.Fatalf("unexpected format: %q", a)
	}
}

func TestDeriveConversationIDDifferentThreads(t *testing.T) {
	a := deriveConversationID([]translator.OpenAIChatMessage{
		{Role: "system", Content: "You are opencode"},
		{Role: "user", Content: "查时间"},
	}, "m1")
	b := deriveConversationID([]translator.OpenAIChatMessage{
		{Role: "system", Content: "You are a title generator"},
		{Role: "user", Content: "查时间"},
	}, "m1")
	if a == b {
		t.Fatal("different system prompts should not share thread key")
	}
}

func TestResolveConversationIDExplicitWins(t *testing.T) {
	req := &translator.OpenAIChatRequest{
		Messages: []translator.OpenAIChatMessage{{Role: "user", Content: "hi"}},
		Metadata: map[string]interface{}{"conversation_id": "thread-1"},
	}
	got := resolveConversationID(nil, req, "cursor/auto")
	if got.ID != "thread-1" || got.Source != "explicit" {
		t.Fatalf("got %+v", got)
	}
}

func TestResolveConversationIDAuto(t *testing.T) {
	req := &translator.OpenAIChatRequest{
		Messages: []translator.OpenAIChatMessage{
			{Role: "system", Content: "sys"},
			{Role: "user", Content: "hi"},
		},
	}
	got := resolveConversationID(nil, req, "cursor/auto")
	if got.ID == "" || got.Source != "auto" {
		t.Fatalf("got %+v", got)
	}
}

func TestBuildTurnPromptNoConversationID(t *testing.T) {
	msgs := []translator.OpenAIChatMessage{{Role: "user", Content: "hi"}}
	_, inc, _ := BuildTurnPrompt(nil, "", "cursor", msgs, nil)
	if inc != "" {
		t.Fatalf("expected no incremental without conversation_id, got %q", inc)
	}
}

func TestBuildTurnPromptIncrementalAfterSynced(t *testing.T) {
	cfg := config.Default()
	runner := cursor.NewRunner(cfg, 0, nil)
	msgs1 := []translator.OpenAIChatMessage{
		{Role: "user", Content: "hello"},
	}
	roles, hashes := messageFingerprints(msgs1)
	fps := session.BuildTurnFingerprints(roles, hashes, "hi")
	runner.CommitFingerprints("hermes-1", "cursor", "hi", fps)

	msgs2 := []translator.OpenAIChatMessage{
		{Role: "user", Content: "hello"},
		{Role: "assistant", Content: "hi"},
		{Role: "user", Content: "again"},
	}
	_, inc, _ := BuildTurnPrompt(runner, "hermes-1", "cursor", msgs2, nil)
	if !strings.Contains(inc, "again") {
		t.Fatalf("expected incremental with only new user turn, got %q", inc)
	}
	if strings.Contains(inc, "hello") {
		t.Fatalf("incremental should not repeat synced user message, got %q", inc)
	}
}

func TestBuildTurnPromptClientTailOnly(t *testing.T) {
	cfg := config.Default()
	runner := cursor.NewRunner(cfg, 0, nil)
	msgs1 := []translator.OpenAIChatMessage{{Role: "user", Content: "hello"}}
	roles, hashes := messageFingerprints(msgs1)
	fps := session.BuildTurnFingerprints(roles, hashes, "hi")
	runner.CommitFingerprints("hermes-1", "cursor", "hi", fps)

	msgs := []translator.OpenAIChatMessage{{Role: "user", Content: "again"}}
	_, inc, _ := BuildTurnPrompt(runner, "hermes-1", "cursor", msgs, nil)
	if !strings.Contains(inc, "again") {
		t.Fatalf("expected tail-only incremental, got %q", inc)
	}
	if !strings.Contains(inc, "hi") {
		t.Fatalf("expected prior assistant stitched into tail incremental, got %q", inc)
	}
}

func TestBuildTurnPromptTailEnrichesAssistant(t *testing.T) {
	cfg := config.Default()
	runner := cursor.NewRunner(cfg, 0, nil)
	msgs1 := []translator.OpenAIChatMessage{{Role: "user", Content: "remember TIGER"}}
	roles, hashes := messageFingerprints(msgs1)
	fps := session.BuildTurnFingerprints(roles, hashes, "TIGER noted")
	runner.CommitFingerprints("hermes-tail", "cursor", "TIGER noted", fps)

	msgs := []translator.OpenAIChatMessage{{Role: "user", Content: "what word?"}}
	_, inc, _ := BuildTurnPrompt(runner, "hermes-tail", "cursor", msgs, nil)
	if !strings.Contains(inc, "TIGER noted") {
		t.Fatalf("expected stitched assistant in incremental, got %q", inc)
	}
	if !strings.Contains(inc, "what word?") {
		t.Fatalf("expected user tail in incremental, got %q", inc)
	}
}

func TestBuildTurnPromptResyncFullHistoryOnBoundSession(t *testing.T) {
	cfg := config.Default()
	runner := cursor.NewRunner(cfg, 0, nil)
	runner.SeedConversation("hermes-2", "cursor", "sess-1", 2)
	msgs1 := []translator.OpenAIChatMessage{{Role: "user", Content: "hello"}}
	roles, hashes := messageFingerprints(msgs1)
	fps := session.BuildTurnFingerprints(roles, hashes, "hi there")
	runner.CommitFingerprints("hermes-2", "cursor", "hi there", fps)

	msgs := []translator.OpenAIChatMessage{
		{Role: "user", Content: "hello"},
		{Role: "assistant", Content: "wrong assistant text"},
		{Role: "user", Content: "follow up"},
	}
	full, inc, _ := BuildTurnPrompt(runner, "hermes-2", "cursor", msgs, nil)
	if inc != "" {
		t.Fatalf("expected full prompt only on bound session, got incremental %q", inc)
	}
	if !strings.Contains(full, "follow up") {
		t.Fatalf("expected follow-up in full prompt, got %q", full)
	}
}
