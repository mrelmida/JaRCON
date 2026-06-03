package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestQueryOpenAiWithTools_Loop(t *testing.T) {
	callCount := 0
	
	// Create mock server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		w.Header().Set("Content-Type", "application/json")
		
		var req OpenAiRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("failed to decode request: %v", err)
			return
		}

		if callCount == 1 {
			// First response asks to call run_rcon_command
			resp := OpenAiResponse{}
			resp.Choices = []struct {
				Message      OpenAiResponseMessage `json:"message"`
				FinishReason string                `json:"finish_reason"`
			}{
				{
					FinishReason: "tool_calls",
					Message: OpenAiResponseMessage{
						Role:    "assistant",
						Content: "",
						ToolCalls: []ToolCall{
							{
								ID:   "call_123",
								Type: "function",
								Function: ToolCallFunction{
									Name:      "run_rcon_command",
									Arguments: `{"command": "gamemode survival Steve"}`,
								},
							},
						},
					},
				},
			}
			json.NewEncoder(w).Encode(resp)
		} else {
			// Second response returns final chat response
			// Verify that the tool response message was sent back
			if len(req.Messages) < 3 {
				t.Errorf("expected at least 3 messages (system, user, assistant, tool), got %d", len(req.Messages))
			}
			toolMsg := req.Messages[len(req.Messages)-1]
			if toolMsg.Role != "tool" {
				t.Errorf("expected last message to have role 'tool', got '%s'", toolMsg.Role)
			}
			if toolMsg.ToolCallID != "call_123" {
				t.Errorf("expected tool_call_id 'call_123', got '%s'", toolMsg.ToolCallID)
			}

			resp := OpenAiResponse{}
			resp.Choices = []struct {
				Message      OpenAiResponseMessage `json:"message"`
				FinishReason string                `json:"finish_reason"`
			}{
				{
					FinishReason: "stop",
					Message: OpenAiResponseMessage{
						Role:    "assistant",
						Content: "Steve is now in survival mode.",
					},
				},
			}
			json.NewEncoder(w).Encode(resp)
		}
	}))
	defer server.Close()

	// Since we are not connected to a server in the test, RconClient is nil or disconnected, 
	// which will result in the tool call returning a "not connected" output.
	res, err := QueryOpenAiWithTools("make Steve survival", "minecraft", []string{"Steve"}, "", server.URL, "test-model", nil, nil)
	if err != nil {
		t.Fatalf("QueryOpenAiWithTools failed: %v", err)
	}

	// Verify the final chat response includes the execution logs and final chat explanation
	if !strings.Contains(res.Chat, "AI executes RCON: gamemode survival Steve") {
		t.Errorf("expected output to contain execution logs, got: %s", res.Chat)
	}
	if !strings.Contains(res.Chat, "Steve is now in survival mode.") {
		t.Errorf("expected output to contain final chat response, got: %s", res.Chat)
	}

	if callCount != 2 {
		t.Errorf("expected 2 calls to server, got %d", callCount)
	}
}

func TestKeyringResolve_NoPanic(t *testing.T) {
	pw := ResolvePassword("test-id", "keyring:test-id")
	t.Logf("Resolved password safely: %q", pw)
}

func TestSaveConfig_NoPanic(t *testing.T) {
	pw := SecurePassword("test-save-id", "test-password")
	t.Logf("Secured password: %q", pw)
}

func TestQuerySubprocessLlm_NotFound(t *testing.T) {
	_, err := QuerySubprocessLlm("non_existent_binary_abc_123", "prompt", "minecraft", []string{"Steve"}, nil, nil, nil)
	if err == nil {
		t.Error("expected error for non existent binary, got nil")
	}
	if !strings.Contains(err.Error(), "not found in PATH") {
		t.Errorf("expected error to mention 'not found in PATH', got: %v", err)
	}
}

