package handler

import (
	"github.com/chaojimct/cli-agent-gateway/internal/session"
	"github.com/chaojimct/cli-agent-gateway/internal/translator"
)

func messageFingerprints(messages []translator.OpenAIChatMessage) (roles []string, hashes []string) {
	roles = make([]string, len(messages))
	hashes = make([]string, len(messages))
	for i, m := range messages {
		roles[i] = m.Role
		var tc []byte
		if len(m.ToolCalls) > 0 {
			tc = session.HashToolCalls(m.ToolCalls)
		}
		hashes[i] = session.HashOpenAIMessage(m.Role, m.Content, m.ToolCallID, m.Name, tc)
	}
	return roles, hashes
}

func syncedMessageIndex(fps []session.MessageFP, messages []translator.OpenAIChatMessage) int {
	roles, hashes := messageFingerprints(messages)
	return session.MatchSyncedPrefix(fps, roles, hashes)
}
