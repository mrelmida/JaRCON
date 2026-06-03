package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

type LlmResponse struct {
	Chat    string `json:"chat"`
	Command string `json:"command"`
}

type LlmHistoryMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// QuerySubprocessLlm runs Earendil's pi or opencode local CLI binary. It spins up a transient local HTTP server 
// for RCON command routing, enabling the agent to execute any RCON commands via its built-in bash tool (curl).
func QuerySubprocessLlm(binaryName string, prompt string, gameType string, players []string, cfg *Config, client *RconClient, history []LlmHistoryMessage) (LlmResponse, error) {
	// Find a free local port
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return LlmResponse{}, fmt.Errorf("failed to listen on local port: %w", err)
	}
	defer listener.Close()

	port := listener.Addr().(*net.TCPAddr).Port

	// Set up local execution logs
	var executionLogs []string

	// Create request multiplexer
	mux := http.NewServeMux()
	mux.HandleFunc("/run", func(w http.ResponseWriter, r *http.Request) {
		cmdText := r.URL.Query().Get("cmd")
		if cmdText == "" {
			http.Error(w, "missing cmd parameter", http.StatusBadRequest)
			return
		}

		// Log command execution
		executionLogs = append(executionLogs, fmt.Sprintf("AI executes RCON: %s", cmdText))

		var output string
		var execErr error
		if client != nil && client.State() == StateConnected {
			output, _, execErr = client.Execute(cmdText)
		} else {
			output = "Error: Not connected to RCON server"
			execErr = fmt.Errorf("not connected")
		}

		if execErr != nil {
			output = fmt.Sprintf("Error: %v", execErr)
		}

		w.Write([]byte(output))
	})

	server := &http.Server{Handler: mux}
	
	// Start server in background
	go func() {
		_ = server.Serve(listener)
	}()
	defer server.Close()

	// Build the system prompt instructing the agent how to run RCON commands via curl
	systemPrompt := fmt.Sprintf(
		"You are a game server RCON assistant. The game server type is %s. "+
			"The list of active online player names is: %s. "+
			"You are strictly prohibited from reading, writing, modifying, searching, or listing any local files. "+
			"Do not run general shell commands such as `ls`, `cat`, `rm`, `mv`, `grep`, `find`, etc. "+
			"The only command you are permitted to run is the `curl` command using your `bash` tool to execute RCON commands. "+
			"To execute RCON commands on the game server console, you MUST run a curl command using your `bash` tool. "+
			"Format the command exactly like this: "+
			"curl -s -G --data-urlencode \"cmd=<command>\" http://127.0.0.1:%d/run "+
			"For example, to set time to day, run: "+
			"curl -s -G --data-urlencode \"cmd=time set day\" http://127.0.0.1:%d/run "+
			"Always run the command(s) necessary to fulfill the user's request, and then explain what you did. "+
			"Do not mention the curl tool or the local HTTP server in your final user-facing response; only state the actions you took and the results. "+
			"Output your final response as a clear natural language message.",
		gameType, strings.Join(players, ", "), port, port,
	)

	// Set a reasonable timeout for CLI execution (45 seconds)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	// Look up binary path to give a clear error if not found
	_, err = exec.LookPath(binaryName)
	if err != nil {
		return LlmResponse{}, fmt.Errorf("binary %s not found in PATH: %w", binaryName, err)
	}

	// Prepend history to prompt to give subprocess full conversational context
	var historyPrompt strings.Builder
	for _, h := range history {
		role := h.Role
		if role == "assistant" {
			role = "AI"
		}
		historyPrompt.WriteString(fmt.Sprintf("[%s]: %s\n", strings.ToUpper(role), h.Content))
	}
	historyPrompt.WriteString(fmt.Sprintf("[USER]: %s", prompt))
	fullPrompt := historyPrompt.String()

	// Prepare arguments
	args := []string{
		"-p", fullPrompt,
		"--system-prompt", systemPrompt,
		"--tools", "bash",
	}

	if cfg != nil {
		if cfg.Model != "" {
			args = append(args, "--model", cfg.Model)
		}
		// Pass API key if configured
		if cfg.ApiKey != "" {
			args = append(args, "--api-key", cfg.ApiKey)
		}
	}

	cmd := exec.CommandContext(ctx, binaryName, args...)
	
	// Set environment variables, forwarding current environment
	cmd.Env = os.Environ()
	// Optionally set provider-specific env variables if configured
	if cfg != nil && cfg.ApiKey != "" {
		// Set env keys for common providers in case the binary relies on them instead of --api-key
		if binaryName == "pi" {
			cmd.Env = append(cmd.Env, "PI_API_KEY="+cfg.ApiKey)
		} else {
			cmd.Env = append(cmd.Env, "OPENCODE_API_KEY="+cfg.ApiKey)
		}
		// Also standard keys
		cmd.Env = append(cmd.Env, "OPENAI_API_KEY="+cfg.ApiKey)
		cmd.Env = append(cmd.Env, "GEMINI_API_KEY="+cfg.ApiKey)
		cmd.Env = append(cmd.Env, "ANTHROPIC_API_KEY="+cfg.ApiKey)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err = cmd.Run()
	if err != nil {
		return LlmResponse{}, fmt.Errorf("execution error: %w (stderr: %s)", err, stderr.String())
	}

	finalChat := strings.TrimSpace(stdout.String())

	// If there were commands executed, prefix them to the final chat string just like the standard tools loop
	chatOut := finalChat
	if len(executionLogs) > 0 {
		chatOut = strings.Join(executionLogs, "\n") + "\n\n" + finalChat
	}

	return LlmResponse{
		Chat:    chatOut,
		Command: "",
	}, nil
}

// Global orchestration routing
func QueryLlm(prompt string, gameType string, players []string, cfg *Config, client *RconClient, history []LlmHistoryMessage) LlmResponse {
	// 1. Prioritize Configuration File values from Setup Wizard
	if cfg != nil && cfg.SetupDone {
		switch cfg.LlmProvider {
		case "openai":
			if cfg.ApiKey != "" {
				res, err := QueryOpenAiWithTools(prompt, gameType, players, cfg.ApiKey, "https://api.openai.com/v1/chat/completions", "gpt-4o-mini", client, history)
				if err == nil {
					return res
				}
			}
		case "anthropic":
			if cfg.ApiKey != "" {
				res, err := QueryAnthropic(prompt, gameType, players, cfg.ApiKey, history)
				if err == nil {
					return res
				}
			}
		case "gemini":
			if cfg.ApiKey != "" {
				res, err := QueryGemini(prompt, gameType, players, cfg.ApiKey, history)
				if err == nil {
					return res
				}
			}
		case "compatible":
			if cfg.ApiKey != "" && cfg.BaseUrl != "" {
				res, err := QueryOpenAiWithTools(prompt, gameType, players, cfg.ApiKey, cfg.BaseUrl, cfg.Model, client, history)
				if err == nil {
					return res
				}
			}
		case "ollama":
			if cfg.BaseUrl != "" {
				model := cfg.Model
				if model == "" {
					model = "llama3"
				}
				res, err := QueryOllama(prompt, gameType, players, cfg.BaseUrl, model, history)
				if err == nil {
					return res
				}
			}
		case "opencode":
			// Try local subprocess first
			res, err := QuerySubprocessLlm("opencode", prompt, gameType, players, cfg, client, history)
			if err == nil {
				return res
			}
			// Fallback to HTTP endpoint
			if cfg.BaseUrl != "" {
				res, err := QueryOpenAiWithTools(prompt, gameType, players, cfg.ApiKey, strings.TrimSuffix(cfg.BaseUrl, "/")+"/chat/completions", cfg.Model, client, history)
				if err == nil {
					return res
				}
			}
		case "pi":
			// Try local subprocess first
			res, err := QuerySubprocessLlm("pi", prompt, gameType, players, cfg, client, history)
			if err == nil {
				return res
			}
			// Fallback to HTTP endpoint
			if cfg.BaseUrl != "" {
				res, err := QueryOpenAiWithTools(prompt, gameType, players, cfg.ApiKey, strings.TrimSuffix(cfg.BaseUrl, "/")+"/chat/completions", cfg.Model, client, history)
				if err == nil {
					return res
				}
			}
		case "local":
			return QueryLocalLlm(prompt, gameType, players, history)
		}
	}

	// 2. Fallback to Environment Variables if Config is not set/fails
	// OpenAI
	if key := os.Getenv("OPENAI_API_KEY"); key != "" {
		res, err := QueryOpenAiWithTools(prompt, gameType, players, key, "https://api.openai.com/v1/chat/completions", "gpt-4o-mini", client, history)
		if err == nil {
			return res
		}
	}
	
	// Anthropic
	if key := os.Getenv("ANTHROPIC_API_KEY"); key != "" {
		res, err := QueryAnthropic(prompt, gameType, players, key, history)
		if err == nil {
			return res
		}
	}

	// Gemini
	if key := os.Getenv("GEMINI_API_KEY"); key != "" {
		res, err := QueryGemini(prompt, gameType, players, key, history)
		if err == nil {
			return res
		}
	}

	// OpenAI-Compatible Custom Provider
	if key := os.Getenv("OPENAI_COMPATIBLE_API_KEY"); key != "" {
		url := os.Getenv("OPENAI_COMPATIBLE_BASE_URL")
		model := os.Getenv("OPENAI_COMPATIBLE_MODEL")
		if url != "" {
			res, err := QueryOpenAiWithTools(prompt, gameType, players, key, url, model, client, history)
			if err == nil {
				return res
			}
		}
	}

	// OpenCode fallback
	// Try local subprocess first
	res, err := QuerySubprocessLlm("opencode", prompt, gameType, players, &Config{
		ApiKey:  os.Getenv("OPENCODE_API_KEY"),
		Model:   os.Getenv("OPENCODE_MODEL"),
		BaseUrl: os.Getenv("OPENCODE_BASE_URL"),
	}, client, history)
	if err == nil {
		return res
	}
	if url := os.Getenv("OPENCODE_BASE_URL"); url != "" {
		res, err := QueryOpenAiWithTools(prompt, gameType, players, os.Getenv("OPENCODE_API_KEY"), strings.TrimSuffix(url, "/")+"/chat/completions", os.Getenv("OPENCODE_MODEL"), client, history)
		if err == nil {
			return res
		}
	}

	// Pi SDK fallback
	// Try local subprocess first
	res2, err2 := QuerySubprocessLlm("pi", prompt, gameType, players, &Config{
		ApiKey:  os.Getenv("PI_API_KEY"),
		Model:   os.Getenv("PI_MODEL"),
		BaseUrl: os.Getenv("PI_BASE_URL"),
	}, client, history)
	if err2 == nil {
		return res2
	}
	if url := os.Getenv("PI_BASE_URL"); url != "" {
		res3, err3 := QueryOpenAiWithTools(prompt, gameType, players, os.Getenv("PI_API_KEY"), strings.TrimSuffix(url, "/")+"/chat/completions", os.Getenv("PI_MODEL"), client, history)
		if err3 == nil {
			return res3
		}
	}

	// Ollama
	ollamaUrl := os.Getenv("OLLAMA_BASE_URL")
	if ollamaUrl != "" {
		model := os.Getenv("OLLAMA_MODEL")
		if model == "" {
			model = "llama3"
		}
		res, err := QueryOllama(prompt, gameType, players, ollamaUrl, model, history)
		if err == nil {
			return res
		}
	}

	// Default fallback to local simulator
	return QueryLocalLlm(prompt, gameType, players, history)
}

// Gemini Client Integration
func QueryGemini(prompt string, gameType string, players []string, apiKey string, history []LlmHistoryMessage) (LlmResponse, error) {
	url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/gemini-1.5-flash:generateContent?key=%s", apiKey)

	systemInstruction := fmt.Sprintf(
		"You are a game server RCON co-pilot. Translate the user's request to the corresponding RCON command and write a short chat response. "+
			"The game server type is %s. The list of active online player names is: %s. "+
			"You MUST return your response as a valid JSON object matching this schema: "+
			"{\"chat\": \"Your short chat response here\", \"command\": \"The RCON command here (or empty if none)\"}. "+
			"Do not wrap your response in markdown blocks or output anything else.",
		gameType, strings.Join(players, ", "),
	)

	var contents []interface{}
	for _, h := range history {
		role := h.Role
		if role == "assistant" {
			role = "model"
		}
		contents = append(contents, map[string]interface{}{
			"role": role,
			"parts": []interface{}{
				map[string]interface{}{"text": h.Content},
			},
		})
	}
	contents = append(contents, map[string]interface{}{
		"role": "user",
		"parts": []interface{}{
			map[string]interface{}{"text": prompt},
		},
	})

	reqBody := map[string]interface{}{
		"contents": contents,
		"systemInstruction": map[string]interface{}{
			"parts": []interface{}{
				map[string]interface{}{
					"text": systemInstruction,
				},
			},
		},
		"generationConfig": map[string]interface{}{
			"responseMimeType": "application/json",
		},
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return LlmResponse{}, err
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(url, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		return LlmResponse{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return LlmResponse{}, fmt.Errorf("Gemini API error (status %d): %s", resp.StatusCode, string(bodyBytes))
	}

	var geminiResp struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&geminiResp); err != nil {
		return LlmResponse{}, err
	}

	if len(geminiResp.Candidates) == 0 || len(geminiResp.Candidates[0].Content.Parts) == 0 {
		return LlmResponse{}, fmt.Errorf("empty candidates returned")
	}

	rawJson := geminiResp.Candidates[0].Content.Parts[0].Text
	
	var res LlmResponse
	if err := json.Unmarshal([]byte(rawJson), &res); err != nil {
		return LlmResponse{Chat: rawJson, Command: ""}, nil
	}

	return res, nil
}

// OpenAI and OpenAI-Compatible API Client
type OpenAiRequest struct {
	Model          string          `json:"model"`
	ResponseFormat *ResponseFormat `json:"response_format,omitempty"`
	Messages       []Message       `json:"messages"`
	Tools          []Tool          `json:"tools,omitempty"`
}

type ResponseFormat struct {
	Type string `json:"type"`
}

type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	Name       string     `json:"name,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
}

type OpenAiResponse struct {
	Choices []struct {
		Message      OpenAiResponseMessage `json:"message"`
		FinishReason string                `json:"finish_reason"`
	} `json:"choices"`
}

type OpenAiResponseMessage struct {
	Role      string     `json:"role"`
	Content   string     `json:"content"`
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
}

type Tool struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

type ToolFunction struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Parameters  interface{} `json:"parameters"`
}

type ToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function ToolCallFunction `json:"function"`
}

type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type ToolParameters struct {
	Type       string                    `json:"type"`
	Properties map[string]ToolProperty   `json:"properties"`
	Required   []string                  `json:"required"`
}

type ToolProperty struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

func QueryOpenAi(prompt string, gameType string, players []string, apiKey string, url string, model string, history []LlmHistoryMessage) (LlmResponse, error) {
	systemPrompt := fmt.Sprintf(
		"You are a game server RCON co-pilot. Translate the user's request to the corresponding RCON command and write a short chat response. "+
			"The game server type is %s. The list of active online player names is: %s. "+
			"You MUST return your response as a valid JSON object matching this schema: "+
			"{\"chat\": \"Your short chat response here\", \"command\": \"The RCON command here (or empty if none)\"}.",
		gameType, strings.Join(players, ", "),
	)

	messages := []Message{
		{Role: "system", Content: systemPrompt},
	}
	for _, h := range history {
		messages = append(messages, Message{Role: h.Role, Content: h.Content})
	}
	messages = append(messages, Message{Role: "user", Content: prompt})

	reqBody := OpenAiRequest{
		Model:          model,
		ResponseFormat: &ResponseFormat{Type: "json_object"},
		Messages:       messages,
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return LlmResponse{}, err
	}

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return LlmResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return LlmResponse{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return LlmResponse{}, fmt.Errorf("OpenAI API error (%d): %s", resp.StatusCode, string(bodyBytes))
	}

	var openAiResp OpenAiResponse
	if err := json.NewDecoder(resp.Body).Decode(&openAiResp); err != nil {
		return LlmResponse{}, err
	}

	if len(openAiResp.Choices) == 0 {
		return LlmResponse{}, fmt.Errorf("no choices returned")
	}

	rawJson := openAiResp.Choices[0].Message.Content
	var res LlmResponse
	if err := json.Unmarshal([]byte(rawJson), &res); err != nil {
		return LlmResponse{Chat: rawJson, Command: ""}, nil
	}

	return res, nil
}

// Anthropic API Client (Claude Messages Endpoint)
type AnthropicRequest struct {
	Model     string             `json:"model"`
	MaxTokens int                `json:"max_tokens"`
	System    string             `json:"system"`
	Messages  []AnthropicMessage `json:"messages"`
}

type AnthropicMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type AnthropicResponse struct {
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
}

func QueryAnthropic(prompt string, gameType string, players []string, apiKey string, history []LlmHistoryMessage) (LlmResponse, error) {
	url := "https://api.anthropic.com/v1/messages"
	systemPrompt := fmt.Sprintf(
		"You are a game server RCON co-pilot. Translate the user's request to the corresponding RCON command and write a short chat response. "+
			"The game server type is %s. The list of active online player names is: %s. "+
			"You MUST return your response as a valid JSON object matching this schema: "+
			"{\"chat\": \"Your short chat response here\", \"command\": \"The RCON command here (or empty if none)\"}. "+
			"Output valid raw JSON only. Do not wrap in markdown or prefix/suffix the response.",
		gameType, strings.Join(players, ", "),
	)

	var messages []AnthropicMessage
	for _, h := range history {
		messages = append(messages, AnthropicMessage{Role: h.Role, Content: h.Content})
	}
	messages = append(messages, AnthropicMessage{Role: "user", Content: prompt})

	reqBody := AnthropicRequest{
		Model:     "claude-3-haiku-20240307",
		MaxTokens: 1024,
		System:    systemPrompt,
		Messages:  messages,
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return LlmResponse{}, err
	}

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return LlmResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", apiKey)
	req.Header.Set("Anthropic-Version", "2023-06-01")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return LlmResponse{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return LlmResponse{}, fmt.Errorf("Anthropic API error (%d): %s", resp.StatusCode, string(bodyBytes))
	}

	var anthResp AnthropicResponse
	if err := json.NewDecoder(resp.Body).Decode(&anthResp); err != nil {
		return LlmResponse{}, err
	}

	if len(anthResp.Content) == 0 {
		return LlmResponse{}, fmt.Errorf("no content returned")
	}

	rawJson := anthResp.Content[0].Text
	
	// Trim markdown formatting if any
	rawJson = strings.TrimPrefix(rawJson, "```json")
	rawJson = strings.TrimPrefix(rawJson, "```")
	rawJson = strings.TrimSuffix(rawJson, "```")
	rawJson = strings.TrimSpace(rawJson)

	var res LlmResponse
	if err := json.Unmarshal([]byte(rawJson), &res); err != nil {
		return LlmResponse{Chat: rawJson, Command: ""}, nil
	}

	return res, nil
}

// Ollama Client Integration
type OllamaRequest struct {
	Model    string          `json:"model"`
	Stream   bool            `json:"stream"`
	Format   string          `json:"format"`
	Messages []OllamaMessage `json:"messages"`
}

type OllamaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type OllamaResponse struct {
	Message struct {
		Content string `json:"content"`
	} `json:"message"`
}

func QueryOllama(prompt string, gameType string, players []string, baseUrl string, model string, history []LlmHistoryMessage) (LlmResponse, error) {
	url := strings.TrimSuffix(baseUrl, "/") + "/api/chat"
	
	systemPrompt := fmt.Sprintf(
		"You are a game server RCON co-pilot. Translate the user's request to the corresponding RCON command and write a short chat response. "+
			"The game server type is %s. The list of active online player names is: %s. "+
			"You MUST return your response as a valid JSON object matching this schema: "+
			"{\"chat\": \"Your short chat response here\", \"command\": \"The RCON command here (or empty if none)\"}.",
		gameType, strings.Join(players, ", "),
	)

	messages := []OllamaMessage{
		{Role: "system", Content: systemPrompt},
	}
	for _, h := range history {
		messages = append(messages, OllamaMessage{Role: h.Role, Content: h.Content})
	}
	messages = append(messages, OllamaMessage{Role: "user", Content: prompt})

	reqBody := OllamaRequest{
		Model:  model,
		Stream: false,
		Format: "json",
		Messages: messages,
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return LlmResponse{}, err
	}

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Post(url, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		return LlmResponse{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return LlmResponse{}, fmt.Errorf("Ollama API error (%d): %s", resp.StatusCode, string(bodyBytes))
	}

	var ollamaResp OllamaResponse
	if err := json.NewDecoder(resp.Body).Decode(&ollamaResp); err != nil {
		return LlmResponse{}, err
	}

	rawJson := ollamaResp.Message.Content
	var res LlmResponse
	if err := json.Unmarshal([]byte(rawJson), &res); err != nil {
		return LlmResponse{Chat: rawJson, Command: ""}, nil
	}

	return res, nil
}

// Local translation fallback simulator
func QueryLocalLlm(prompt string, gameType string, players []string, history []LlmHistoryMessage) LlmResponse {
	// Prepend history to prompt to give simulator context
	var historyPrompt strings.Builder
	for _, h := range history {
		historyPrompt.WriteString(fmt.Sprintf("%s: %s\n", strings.ToUpper(h.Role), h.Content))
	}
	historyPrompt.WriteString(fmt.Sprintf("USER: %s", prompt))
	promptLower := strings.ToLower(historyPrompt.String())
	
	findPlayer := func() string {
		for _, p := range players {
			if strings.Contains(promptLower, strings.ToLower(p)) {
				return p
			}
		}
		if len(players) > 0 {
			return players[0]
		}
		return "@a"
	}

	player := findPlayer()

	if gameType == "minecraft" {
		if strings.Contains(promptLower, "creative") {
			return LlmResponse{
				Chat:    fmt.Sprintf("Switching gamemode to creative for %s.", player),
				Command: fmt.Sprintf("gamemode creative %s", player),
			}
		}
		if strings.Contains(promptLower, "survival") {
			return LlmResponse{
				Chat:    fmt.Sprintf("Switching gamemode to survival for %s.", player),
				Command: fmt.Sprintf("gamemode survival %s", player),
			}
		}
		if strings.Contains(promptLower, "save") || strings.Contains(promptLower, "backup") {
			return LlmResponse{
				Chat:    "Forcing world save to disk.",
				Command: "save-all",
			}
		}
		if strings.Contains(promptLower, "give") && strings.Contains(promptLower, "diamond") {
			return LlmResponse{
				Chat:    fmt.Sprintf("Giving 1 diamond to %s.", player),
				Command: fmt.Sprintf("give %s diamond 1", player),
			}
		}
		if strings.Contains(promptLower, "kick") {
			return LlmResponse{
				Chat:    fmt.Sprintf("Kicking player %s.", player),
				Command: fmt.Sprintf("kick %s Kicked by AI", player),
			}
		}
		if strings.Contains(promptLower, "day") || strings.Contains(promptLower, "morning") {
			return LlmResponse{
				Chat:    "Setting time to day.",
				Command: "time set day",
			}
		}
		if strings.Contains(promptLower, "night") {
			return LlmResponse{
				Chat:    "Setting time to night.",
				Command: "time set night",
			}
		}
		if strings.Contains(promptLower, "whitelist on") {
			return LlmResponse{
				Chat:    "Enabling server whitelist.",
				Command: "whitelist on",
			}
		}
		if strings.Contains(promptLower, "whitelist off") {
			return LlmResponse{
				Chat:    "Disabling server whitelist.",
				Command: "whitelist off",
			}
		}
		if strings.Contains(promptLower, "hello") || strings.Contains(promptLower, "hi") {
			return LlmResponse{
				Chat:    "Hello! I am your AI Server Assistant. Ask me to change time, toggle gamemodes, or manage players.",
				Command: "",
			}
		}
	} else {
		// Source Engine Fallbacks
		if strings.Contains(promptLower, "status") || strings.Contains(promptLower, "players") {
			return LlmResponse{
				Chat:    "Checking server status.",
				Command: "status",
			}
		}
		if strings.Contains(promptLower, "map") || strings.Contains(promptLower, "level") {
			return LlmResponse{
				Chat:    "Listing maps.",
				Command: "maps *",
			}
		}
		if strings.Contains(promptLower, "kick") {
			return LlmResponse{
				Chat:    fmt.Sprintf("Attempting to kick player %s.", player),
				Command: fmt.Sprintf("kick %s", player),
			}
		}
		if strings.Contains(promptLower, "hello") || strings.Contains(promptLower, "hi") {
			return LlmResponse{
				Chat:    "Hello! I am your Source RCON AI assistant. Tell me what server parameters or players you want to manage.",
				Command: "",
			}
		}
	}

	return LlmResponse{
		Chat:    fmt.Sprintf("I parsed your request: \"%s\", but I couldn't translate it to a specific command. Try asking to 'change time to day', 'give diamond to PlayerName', or 'set gamemode to creative'.", prompt),
		Command: "",
	}
}

// Global tool definition for execution
var rconTool = Tool{
	Type: "function",
	Function: ToolFunction{
		Name:        "run_rcon_command",
		Description: "Execute any command on the server console via RCON. E.g. gamemode, give, time set, weather, whitelist, kick, save-all, status, etc. Returns the console response.",
		Parameters: ToolParameters{
			Type: "object",
			Properties: map[string]ToolProperty{
				"command": {
					Type:        "string",
					Description: "The exact console command line to run.",
				},
			},
			Required: []string{"command"},
		},
	},
}

// QueryOpenAiWithTools processes a prompt, handles any LLM tool-calling requests via RCON, and returns the final explanation.
func QueryOpenAiWithTools(prompt string, gameType string, players []string, apiKey string, url string, model string, client *RconClient, history []LlmHistoryMessage) (LlmResponse, error) {
	systemPrompt := fmt.Sprintf(
		"You are a game server RCON assistant. You can execute commands on the server console using the tool `run_rcon_command`. "+
			"The game server type is %s. The list of active online player names is: %s. "+
			"When the user requests game server actions, call the tool `run_rcon_command` with the exact console command. "+
			"You can execute multiple tool calls in a single turn if needed. After receiving the tool execution outputs, explain what you did clearly in natural language.",
		gameType, strings.Join(players, ", "),
	)

	messages := []Message{
		{Role: "system", Content: systemPrompt},
	}
	for _, h := range history {
		messages = append(messages, Message{Role: h.Role, Content: h.Content})
	}
	messages = append(messages, Message{Role: "user", Content: prompt})

	tools := []Tool{rconTool}
	var executionLogs []string
	var finalChat string

	// Up to 5 loops of tool execution and response refinement
	for i := 0; i < 5; i++ {
		reqBody := OpenAiRequest{
			Model:    model,
			Messages: messages,
			Tools:    tools,
		}

		jsonData, err := json.Marshal(reqBody)
		if err != nil {
			return LlmResponse{}, err
		}

		req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonData))
		if err != nil {
			return LlmResponse{}, err
		}
		req.Header.Set("Content-Type", "application/json")
		if apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}

		httpClient := &http.Client{Timeout: 15 * time.Second}
		resp, err := httpClient.Do(req)
		if err != nil {
			return LlmResponse{}, err
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			bodyBytes, _ := io.ReadAll(resp.Body)
			return LlmResponse{}, fmt.Errorf("API error (%d): %s", resp.StatusCode, string(bodyBytes))
		}

		var openAiResp OpenAiResponse
		if err := json.NewDecoder(resp.Body).Decode(&openAiResp); err != nil {
			return LlmResponse{}, err
		}

		if len(openAiResp.Choices) == 0 {
			return LlmResponse{}, fmt.Errorf("no choices returned")
		}

		choice := openAiResp.Choices[0]
		assistantMessage := choice.Message

		// Append response to conversation history
		messages = append(messages, Message{
			Role:      "assistant",
			Content:   assistantMessage.Content,
			ToolCalls: assistantMessage.ToolCalls,
		})

		if len(assistantMessage.ToolCalls) == 0 || choice.FinishReason != "tool_calls" {
			// Done executing tool calls
			finalChat = assistantMessage.Content
			break
		}

		// Execute tools
		for _, tc := range assistantMessage.ToolCalls {
			if tc.Function.Name == "run_rcon_command" {
				var args map[string]string
				if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err == nil {
					cmdText := args["command"]
					var output string
					var execErr error

					if client != nil && client.State() == StateConnected {
						output, _, execErr = client.Execute(cmdText)
					} else {
						output = "Error: Not connected to RCON server"
						execErr = fmt.Errorf("not connected")
					}

					// Append execution log
					executionLogs = append(executionLogs, fmt.Sprintf("AI executes RCON: %s", cmdText))

					resultStr := output
					if execErr != nil {
						resultStr = fmt.Sprintf("Error: %v", execErr)
					}

					// Append tool response
					messages = append(messages, Message{
						Role:       "tool",
						Content:    resultStr,
						ToolCallID: tc.ID,
					})
				}
			}
		}
	}

	chatOut := finalChat
	if len(executionLogs) > 0 {
		chatOut = strings.Join(executionLogs, "\n") + "\n\n" + finalChat
	}

	return LlmResponse{
		Chat:    chatOut,
		Command: "", // already run
	}, nil
}


