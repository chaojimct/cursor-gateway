package session

import "testing"

func TestMatchSyncedPrefix(t *testing.T) {
	fps := []MessageFP{
		{Role: "user", Hash: hashText("hello")},
		{Role: "assistant", Hash: hashText("hi")},
	}
	roles := []string{"user", "assistant", "user"}
	hashes := []string{hashText("hello"), hashText("hi"), hashText("again")}
	if n := MatchSyncedPrefix(fps, roles, hashes); n != 2 {
		t.Fatalf("synced=%d want 2", n)
	}
}

func TestBuildTurnFingerprintsAppendsAssistant(t *testing.T) {
	fps := BuildTurnFingerprints([]string{"user"}, []string{hashText("x")}, "reply")
	if len(fps) != 2 || fps[1].Role != "assistant" {
		t.Fatalf("got %+v", fps)
	}
}
