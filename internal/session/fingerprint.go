package session

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

// MessageFP fingerprints one chat message for prefix sync (gateway-side dedup).
type MessageFP struct {
	Role string `json:"role"`
	Hash string `json:"hash"`
}

// MatchSyncedPrefix returns how many leading messages match stored fingerprints.
func MatchSyncedPrefix(fps []MessageFP, roles []string, hashes []string) int {
	if len(fps) == 0 || len(roles) == 0 {
		return 0
	}
	n := 0
	for i := 0; i < len(fps) && i < len(roles); i++ {
		if fps[i].Role != roles[i] || fps[i].Hash != hashes[i] {
			break
		}
		n++
	}
	return n
}

// BuildTurnFingerprints records client messages plus the assistant reply now in ACP session.
func BuildTurnFingerprints(roles, hashes []string, assistantText string) []MessageFP {
	out := make([]MessageFP, 0, len(roles)+1)
	for i := range roles {
		out = append(out, MessageFP{Role: roles[i], Hash: hashes[i]})
	}
	text := strings.TrimSpace(assistantText)
	if text != "" {
		out = append(out, MessageFP{Role: "assistant", Hash: hashText(text)})
	}
	return out
}

func hashText(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:16])
}

// HashOpenAIMessage fingerprints an OpenAI-style message map.
func HashOpenAIMessage(role, content, toolCallID, name string, toolCallsJSON []byte) string {
	h := sha256.New()
	h.Write([]byte(role))
	h.Write([]byte(content))
	if len(toolCallsJSON) > 0 {
		h.Write(toolCallsJSON)
	}
	if toolCallID != "" {
		h.Write([]byte(toolCallID))
	}
	if name != "" {
		h.Write([]byte(name))
	}
	sum := h.Sum(nil)
	return hex.EncodeToString(sum[:16])
}

// HashToolCalls marshals tool calls for fingerprinting.
func HashToolCalls(toolCalls interface{}) []byte {
	if toolCalls == nil {
		return nil
	}
	b, err := json.Marshal(toolCalls)
	if err != nil {
		return nil
	}
	return b
}
