package toolloop

import "github.com/chaojimct/cli-agent-gateway/internal/acp"

// Profile determines permission and streaming behavior.
type Profile string

const (
	ProfileClientTools Profile = "client-tools"
	ProfileAsk         Profile = "ask"
)

// PermissionDecision for session/request_permission.
type PermissionDecision struct {
	Response     acp.PermissionResponse
	EmitToClient bool // translate to OpenAI tool_calls for client-tools
}

// DecidePermission maps gateway profile to ACP permission outcome.
// Gateway never allows native agent tool execution on the gateway host.
func DecidePermission(profile Profile) PermissionDecision {
	switch profile {
	case ProfileClientTools:
		return PermissionDecision{
			Response: acp.PermissionResponse{
				Outcome: acp.PermissionOutcome{Outcome: "selected", OptionID: "reject-once"},
			},
			EmitToClient: true,
		}
	default:
		return PermissionDecision{
			Response: acp.PermissionResponse{
				Outcome: acp.PermissionOutcome{Outcome: "selected", OptionID: "reject-once"},
			},
		}
	}
}

// ProfileFromConfig derives permission profile from the request shape.
func ProfileFromConfig(clientTools bool) Profile {
	if clientTools {
		return ProfileClientTools
	}
	return ProfileAsk
}
