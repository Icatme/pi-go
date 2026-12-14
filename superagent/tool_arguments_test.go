package superagent

import (
	"strings"
	"testing"

	"github.com/Icatme/pi-go/agent"
)

func TestValidToolArguments(t *testing.T) {
	for _, raw := range []string{`{}`, `{"n":9007199254740993,"x":[{"a":1},{"a":2}]}`, `{"ok":"\ud83d\udca1"}`} {
		if !ValidToolArguments([]byte(raw), len(raw)) || ValidToolArguments([]byte(raw), len(raw)-1) {
			t.Fatal("incorrect byte accounting", raw)
		}
	}
	for _, raw := range []string{`[]`, `null`, `{}{}`, `{"x":[{"a":1,"\u0061":2}]}`, `{"s":"\ud800"}`, "{\"s\":\"\xff\"}"} {
		if ValidToolArguments([]byte(raw), 1024) {
			t.Fatal("ambiguous input accepted", raw)
		}
	}
	for n := 31; n <= 32; n++ {
		raw := `{"k":` + strings.Repeat("[", n) + strings.Repeat("]", n) + "}"
		if ValidToolArguments([]byte(raw), 1024) != (n == 31) {
			t.Fatal("invalid depth boundary", n)
		}
	}
}

func TestIsToolArgumentRejection(t *testing.T) {
	v := &agent.ToolResultPayload{IsError: true, Failure: &agent.ToolFailure{Code: agent.ToolFailureArgumentInvalid}}
	if IsToolArgumentRejection(nil) || IsToolArgumentRejection(v) {
		t.Fatal("missing evidence")
	}
	v.Execution = &agent.ToolExecutionInfo{Local: agent.ToolLocalNotStarted, Remote: agent.ToolRemoteNotDispatched}
	if !IsToolArgumentRejection(v) {
		t.Fatal("missed validation error")
	}
	v.Failure = &agent.ToolFailure{Code: agent.ToolFailureResource, Reason: "argument_bytes"}
	if !IsToolArgumentRejection(v) {
		t.Fatal("missed size rejection")
	}
	v.Execution.Remote = agent.ToolRemoteUnknown
	if IsToolArgumentRejection(v) {
		t.Fatal("unknown dispatch is not a rejection")
	}
	v.Execution.Remote, v.Execution.Local = agent.ToolRemoteNotDispatched, agent.ToolLocalReturned
	if IsToolArgumentRejection(v) {
		t.Fatal("already executed")
	}
}
