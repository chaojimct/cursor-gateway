package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/chaojimct/cli-agent-gateway/internal/cursor"
	"github.com/chaojimct/cli-agent-gateway/internal/session"
	"github.com/chaojimct/cli-agent-gateway/internal/translator"
)

// ConversationResolve holds the resolved conversation key and how it was chosen.
type ConversationResolve struct {
	ID     string
	Source string // explicit | auto | inferred
}

func resolveConversationID(r *http.Request, req *translator.OpenAIChatRequest, model string) ConversationResolve {
	if req != nil && req.Metadata != nil {
		if id, ok := req.Metadata["conversation_id"].(string); ok && id != "" {
			return ConversationResolve{ID: id, Source: "explicit"}
		}
	}
	if r != nil {
		if id := strings.TrimSpace(r.Header.Get("X-Conversation-Id")); id != "" {
			return ConversationResolve{ID: id, Source: "explicit"}
		}
	}
	if req != nil {
		return ensureConversationID(ConversationResolve{}, req.Messages, model)
	}
	return ConversationResolve{}
}

func resolveConversationIDAnthropic(r *http.Request, system json.RawMessage, messages []translator.AnthropicMessage, metadata map[string]interface{}, model string) ConversationResolve {
	if metadata != nil {
		if id, ok := metadata["conversation_id"].(string); ok && id != "" {
			return ConversationResolve{ID: id, Source: "explicit"}
		}
		if id, ok := metadata["user_id"].(string); ok && id != "" {
			return ConversationResolve{ID: id, Source: "explicit"}
		}
	}
	if r != nil {
		if id := strings.TrimSpace(r.Header.Get("X-Conversation-Id")); id != "" {
			return ConversationResolve{ID: id, Source: "explicit"}
		}
	}
	openAI := anthropicToOpenAIChat(system, messages)
	return ensureConversationID(ConversationResolve{}, openAI, model)
}

// ensureConversationID infers a stable thread key when the client sends no conversation id.
func ensureConversationID(conv ConversationResolve, messages []translator.OpenAIChatMessage, model string) ConversationResolve {
	if conv.ID != "" {
		return conv
	}
	if id := deriveConversationID(messages, model); id != "" {
		return ConversationResolve{ID: id, Source: "auto"}
	}
	return conv
}

func anthropicSystemText(system json.RawMessage) string {
	if len(system) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(system, &s); err == nil {
		return s
	}
	return string(system)
}

func anthropicToOpenAIChat(system json.RawMessage, messages []translator.AnthropicMessage) []translator.OpenAIChatMessage {
	var out []translator.OpenAIChatMessage
	if sys := anthropicSystemText(system); sys != "" {
		out = append(out, translator.OpenAIChatMessage{Role: "system", Content: sys})
	}
	for _, m := range messages {
		out = append(out, translator.OpenAIChatMessage{Role: m.Role, Content: m.Content})
	}
	return out
}

func firstUserContent(messages []translator.AnthropicMessage) string {
	for _, m := range messages {
		if m.Role == "user" && m.Content != "" {
			return m.Content
		}
	}
	return ""
}

func deriveConversationID(messages []translator.OpenAIChatMessage, model string) string {
	var system, firstUser string
	for _, m := range messages {
		switch m.Role {
		case "system", "developer":
			if system == "" {
				system = m.Content
			}
		case "user":
			if firstUser == "" {
				firstUser = m.Content
			}
		}
		if firstUser != "" {
			break
		}
	}
	return deriveConversationKey(model, system, firstUser)
}

func deriveConversationKey(model, system, firstUser string) string {
	if firstUser == "" {
		return ""
	}
	h := sha256.Sum256([]byte(model + "\n" + system + "\n" + firstUser))
	return "auto:" + hex.EncodeToString(h[:16])
}

// enrichFollowUpMessages prepends the last assistant reply when the client sends only a
// new user tail so ACP session/prompt carries enough conversational context.
func enrichFollowUpMessages(e *session.Entry, messages []translator.OpenAIChatMessage) []translator.OpenAIChatMessage {
	if e == nil || e.LastAssistantText == "" || len(messages) == 0 {
		return messages
	}
	if len(messages) == 1 && messages[0].Role == "user" {
		return []translator.OpenAIChatMessage{
			{Role: "assistant", Content: e.LastAssistantText},
			messages[0],
		}
	}
	if messages[0].Role == "user" {
		return append([]translator.OpenAIChatMessage{
			{Role: "assistant", Content: e.LastAssistantText},
		}, messages...)
	}
	return messages
}

// BuildTurnPrompt returns full and incremental prompts. Gateway dedups via message fingerprints.
func BuildTurnPrompt(runner *cursor.Runner, conversationID, agentID string, messages []translator.OpenAIChatMessage, tools []translator.OpenAITool) (full, incremental string, msgCount int) {
	full = translator.BuildPromptWithTools(messages, tools)
	msgCount = len(messages)
	if conversationID == "" || runner == nil {
		return full, "", msgCount
	}
	e, ok := runner.SessionEntry(conversationID, agentID)
	if !ok {
		return full, "", msgCount
	}

	// Bound ACP session: stitch context and always send a full turn prompt (no incremental).
	if e.SessionID != "" && e.MessageCount > 0 {
		stitched := stitchSessionMessages(e, messages)
		full = translator.BuildPromptWithTools(stitched, tools)
		return full, "", msgCount
	}

	synced := 0
	if len(e.Fingerprints) > 0 {
		synced = syncedMessageIndex(e.Fingerprints, messages)
	} else if e.MessageCount > 0 {
		synced = e.MessageCount
	}
	if synced == 0 && e.MessageCount > 0 && len(messages) <= e.MessageCount {
		msgs := enrichFollowUpMessages(e, messages)
		full = translator.BuildPromptWithTools(msgs, tools)
		incremental = translator.BuildPromptIncremental(msgs, tools)
		return full, incremental, msgCount
	}
	if synced <= 0 {
		return full, "", msgCount
	}
	if synced < len(messages) {
		msgs := enrichFollowUpMessages(e, messages[synced:])
		full = translator.BuildPromptWithTools(append(messages[:synced], msgs...), tools)
		incremental = translator.BuildPromptIncremental(msgs, tools)
		return full, incremental, msgCount
	}
	incremental = translator.BuildPromptIncremental(messages, tools)
	return full, incremental, msgCount
}

func stitchSessionMessages(e *session.Entry, messages []translator.OpenAIChatMessage) []translator.OpenAIChatMessage {
	if e == nil || len(messages) == 0 {
		return messages
	}
	synced := 0
	if len(e.Fingerprints) > 0 {
		synced = syncedMessageIndex(e.Fingerprints, messages)
	} else if e.MessageCount > 0 {
		synced = e.MessageCount
	}
	if synced > 0 && synced < len(messages) {
		suffix := enrichFollowUpMessages(e, messages[synced:])
		out := make([]translator.OpenAIChatMessage, 0, synced+len(suffix))
		out = append(out, messages[:synced]...)
		return append(out, suffix...)
	}
	return enrichFollowUpMessages(e, messages)
}

func (h *HandlerEnv) commitConversation(conv ConversationResolve, agentID string, messages []translator.OpenAIChatMessage, sessionID, assistantText string) {
	if conv.ID == "" || h.Runner == nil || sessionID == "" {
		return
	}
	roles, hashes := messageFingerprints(messages)
	fps := session.BuildTurnFingerprints(roles, hashes, assistantText)
	h.Runner.CommitFingerprints(conv.ID, agentID, assistantText, fps)
}
