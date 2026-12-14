package superagent

import (
	"github.com/Icatme/pi-go/agent"
	"github.com/Icatme/pi-go/internal/jsontext"
)

// ValidToolArguments checks a bounded JSON object before schema normalization
// or replay. Keys must be unique at every level, strings must be valid Unicode,
// and containers may nest at most 32 levels including the root. The caller
// still validates the tool's schema and any cross-field constraints.
func ValidToolArguments(raw []byte, maxBytes int) bool {
	return len(raw) <= maxBytes && jsontext.ValidateObject(raw, 32) == nil
}

// IsToolArgumentRejection reports whether the runtime rejected the arguments
// before either local execution or remote dispatch. It does not classify
// errors returned by an executor, even if they use the same failure code.
func IsToolArgumentRejection(result *agent.ToolResultPayload) bool {
	if result == nil || !result.IsError || result.Failure == nil || result.Execution == nil ||
		result.Execution.Local != agent.ToolLocalNotStarted || result.Execution.Remote != agent.ToolRemoteNotDispatched {
		return false
	}
	return result.Failure.Code == agent.ToolFailureArgumentInvalid ||
		result.Failure.Code == agent.ToolFailureResource && result.Failure.Reason == "argument_bytes"
}
