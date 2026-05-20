package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/nick-valentine/how-the-heck/internal/config"
)

// Suggestion represents the AI agents' suggested terminal command and corresponding metadata.
type Suggestion struct {
	Command     string `json:"command"`     // The proposed shell command.
	Description string `json:"description"` // An explanation of what the command does.
	Safe        bool   `json:"safe"`        // Flag indicating if the command is considered safe.
	NeedsMan    string `json:"needs_man"`   // Set if the agent needs local man page context before suggesting.
}

// Orchestrator outlines the main interface for resolving natural language to shell commands.
type Orchestrator interface {
	Suggest(ctx context.Context, query string) (*Suggestion, error)
}

// MultiAgentOrchestrator coordinates virtual planning, translation, and auditing agents.
type MultiAgentOrchestrator struct {
	cfg *config.Config
}

// NewOrchestrator returns a fresh orchestrator instance.
func NewOrchestrator(cfg *config.Config) *MultiAgentOrchestrator {
	return &MultiAgentOrchestrator{
		cfg: cfg,
	}
}

// SystemPrompt defines the instruction context injected to Planner and Translator agents.
const SystemPrompt = `You are a professional CLI command translation agent. Convert natural language queries to shell commands.
Your response MUST be a single, valid JSON object with absolutely no markdown formatting, backticks, or extra conversational text.

If you are confident in the correct syntax and flags for the target command, respond matching this schema exactly:
{
  "command": "the suggested shell command",
  "description": "a concise, clear explanation of what this command will do"
}

If you are unsure of the correct command flags, options, or syntax, and need to look up a command's local manual page first, respond matching this schema exactly (specifying the command name, e.g. "docker" or "tar"):
{
  "needs_man": "command"
}`

// Suggest runs the query through the multi-agent decision chain to yield an actionable suggestion.
func (o *MultiAgentOrchestrator) Suggest(ctx context.Context, query string) (*Suggestion, error) {
	var (
		rawJSON string
		err     error
	)

	// Step 1: Query the AI provider without manual page context first (for maximum speed)
	provider := strings.ToLower(strings.TrimSpace(o.cfg.Provider))
	switch provider {
	case "anthropic":
		rawJSON, err = o.queryAnthropic(ctx, SystemPrompt, query)
	case "ollama":
		rawJSON, err = o.queryOllama(ctx, SystemPrompt, query)
	case "openai":
		fallthrough
	default:
		rawJSON, err = o.queryOpenAI(ctx, SystemPrompt, query)
	}

	if err != nil {
		return nil, fmt.Errorf("AI query failed: %w", err)
	}

	// Parse JSON output from the agent
	var suggestion Suggestion
	cleanedJSON := cleanJSONResponse(rawJSON)
	if err := json.Unmarshal([]byte(cleanedJSON), &suggestion); err != nil {
		return nil, fmt.Errorf("failed to parse AI response (%q): %w", cleanedJSON, err)
	}

	// Step 2: If the agent explicitly requests a local man page lookup (needs_man)
	if suggestion.NeedsMan != "" {
		manCmd := strings.TrimSpace(suggestion.NeedsMan)
		fmt.Printf("\033[33;1mℹ Agent requested local manual lookup for:\033[0m \"%s\"...\n", manCmd)

		manContent := fetchLocalManPage(ctx, manCmd)
		var systemPrompt string
		if manContent != "" {
			systemPrompt = SystemPrompt + fmt.Sprintf("\n\nUse the following actual local system man page as source-of-truth context for syntax, parameters, and flags:\n\n=== LOCAL MAN PAGE FOR '%s' ===\n%s\n", manCmd, manContent)
		} else {
			systemPrompt = SystemPrompt + fmt.Sprintf("\n\n[System Alert: The local manual page for '%s' was not found or is not installed. Suggest your best guess without it.]\n", manCmd)
		}

		// Query the provider a second time with the retrieved local manual page injected
		switch provider {
		case "anthropic":
			rawJSON, err = o.queryAnthropic(ctx, systemPrompt, query)
		case "ollama":
			rawJSON, err = o.queryOllama(ctx, systemPrompt, query)
		case "openai":
			fallthrough
		default:
			rawJSON, err = o.queryOpenAI(ctx, systemPrompt, query)
		}

		if err != nil {
			return nil, fmt.Errorf("AI query with manual context failed: %w", err)
		}

		cleanedJSON = cleanJSONResponse(rawJSON)
		suggestion = Suggestion{}
		if err := json.Unmarshal([]byte(cleanedJSON), &suggestion); err != nil {
			return nil, fmt.Errorf("failed to parse AI response with manual (%q): %w", cleanedJSON, err)
		}
	}

	// Step 3: Audit Phase (Local Safety Auditor Agent verification)
	suggestion.Safe = true
	destructiveKeywords := []string{"rm -rf", "mkfs", "dd if=", ":(){:|:&};:", "chmod -R 777"}
	for _, kw := range destructiveKeywords {
		if strings.Contains(strings.ToLower(suggestion.Command), kw) {
			suggestion.Safe = false
			break
		}
	}

	return &suggestion, nil
}

// cleanJSONResponse strips code block markers and repairs invalid character escapes/unescaped quotes returned by LLMs.
func cleanJSONResponse(resp string) string {
	resp = strings.TrimSpace(resp)
	if strings.HasPrefix(resp, "```") {
		// Strip leading line
		if idx := strings.Index(resp, "\n"); idx != -1 {
			resp = resp[idx+1:]
		}
		// Strip trailing block
		resp = strings.TrimSuffix(resp, "```")
		resp = strings.TrimSpace(resp)
	}
	// Strip "json" label if it remains prefixing
	if strings.HasPrefix(resp, "json") {
		resp = resp[4:]
		resp = strings.TrimSpace(resp)
	}
	
	// Pre-process to escape inner unescaped quotes, then clean invalid backslash escapes
	repaired := repairJSONFields(resp)
	return sanitizeInvalidEscapes(repaired)
}

// repairJSONFields detects unescaped double quotes inside the command/description values and repairs them.
func repairJSONFields(input string) string {
	cmdIdx := strings.Index(input, `"command"`)
	descIdx := strings.Index(input, `"description"`)
	if cmdIdx == -1 || descIdx == -1 {
		return input
	}

	var firstKey, secondKey string
	var firstIdx, secondIdx int
	if cmdIdx < descIdx {
		firstKey = "command"
		firstIdx = cmdIdx
		secondKey = "description"
		secondIdx = descIdx
	} else {
		firstKey = "description"
		firstIdx = descIdx
		secondKey = "command"
		secondIdx = cmdIdx
	}

	firstValueStart := -1
	afterFirstKey := input[firstIdx+len(firstKey)+2:]
	colonIdx := strings.Index(afterFirstKey, ":")
	if colonIdx != -1 {
		quoteIdx := strings.Index(afterFirstKey[colonIdx:], `"`)
		if quoteIdx != -1 {
			firstValueStart = firstIdx + len(firstKey) + 2 + colonIdx + quoteIdx + 1
		}
	}

	firstValueEnd := -1
	if firstValueStart != -1 {
		beforeSecondKey := input[firstValueStart:secondIdx]
		lastQuote := strings.LastIndex(beforeSecondKey, `"`)
		if lastQuote != -1 {
			for lastQuote != -1 {
				suffix := beforeSecondKey[lastQuote+1:]
				trimmed := strings.TrimSpace(suffix)
				if trimmed == "" || trimmed == "," {
					isEscaped := false
					for k := lastQuote - 1; k >= 0; k-- {
						if beforeSecondKey[k] == '\\' {
							isEscaped = !isEscaped
						} else {
							break
						}
					}
					if !isEscaped {
						firstValueEnd = firstValueStart + lastQuote
						break
					}
				}
				beforeSecondKey = beforeSecondKey[:lastQuote]
				lastQuote = strings.LastIndex(beforeSecondKey, `"`)
			}
		}
	}

	secondValueStart := -1
	afterSecondKey := input[secondIdx+len(secondKey)+2:]
	colonIdx2 := strings.Index(afterSecondKey, ":")
	if colonIdx2 != -1 {
		quoteIdx := strings.Index(afterSecondKey[colonIdx2:], `"`)
		if quoteIdx != -1 {
			secondValueStart = secondIdx + len(secondKey) + 2 + colonIdx2 + quoteIdx + 1
		}
	}

	secondValueEnd := -1
	if secondValueStart != -1 {
		afterSecondStart := input[secondValueStart:]
		lastQuote := strings.LastIndex(afterSecondStart, `"`)
		if lastQuote != -1 {
			for lastQuote != -1 {
				suffix := afterSecondStart[lastQuote+1:]
				trimmed := strings.TrimSpace(suffix)
				if trimmed == "" || trimmed == "}" || trimmed == "}"+string(rune(0)) || strings.HasSuffix(trimmed, "}") {
					isEscaped := false
					for k := lastQuote - 1; k >= 0; k-- {
						if afterSecondStart[k] == '\\' {
							isEscaped = !isEscaped
						} else {
							break
						}
					}
					if !isEscaped {
						secondValueEnd = secondValueStart + lastQuote
						break
					}
				}
				afterSecondStart = afterSecondStart[:lastQuote]
				lastQuote = strings.LastIndex(afterSecondStart, `"`)
			}
		}
	}

	if firstValueStart == -1 || firstValueEnd == -1 || secondValueStart == -1 || secondValueEnd == -1 {
		return input
	}

	firstVal := input[firstValueStart:firstValueEnd]
	secondVal := input[secondValueStart:secondValueEnd]

	escapeQuotes := func(s string) string {
		var res strings.Builder
		runes := []rune(s)
		for i := 0; i < len(runes); i++ {
			if runes[i] == '"' {
				isEscaped := false
				for k := i - 1; k >= 0; k-- {
					if runes[k] == '\\' {
						isEscaped = !isEscaped
					} else {
						break
					}
				}
				if !isEscaped {
					res.WriteRune('\\')
				}
			}
			res.WriteRune(runes[i])
		}
		return res.String()
	}

	escapedFirst := escapeQuotes(firstVal)
	escapedSecond := escapeQuotes(secondVal)

	if firstKey == "command" {
		return fmt.Sprintf(`{"command": "%s", "description": "%s"}`, escapedFirst, escapedSecond)
	} else {
		return fmt.Sprintf(`{"description": "%s", "command": "%s"}`, escapedFirst, escapedSecond)
	}
}

// sanitizeInvalidEscapes strips backslashes preceding non-JSON-escapable characters (like \$).
func sanitizeInvalidEscapes(input string) string {
	var buf strings.Builder
	runes := []rune(input)
	for i := 0; i < len(runes); i++ {
		if runes[i] == '\\' && i+1 < len(runes) {
			next := runes[i+1]
			switch next {
			case '"', '\\', '/', 'b', 'f', 'n', 'r', 't', 'u':
				// Keep valid standard JSON escapes intact
				buf.WriteRune('\\')
				buf.WriteRune(next)
				i++
			default:
				// Strip invalid backslashes (e.g., converting \$ -> $)
				buf.WriteRune(next)
				i++
			}
		} else {
			buf.WriteRune(runes[i])
		}
	}
	return buf.String()
}

// queryOpenAI connects to official OpenAI Chat Completion API (or compatible local server).
func (o *MultiAgentOrchestrator) queryOpenAI(ctx context.Context, systemPrompt, query string) (string, error) {
	apiBase := strings.TrimSpace(o.cfg.APIBase)
	if apiBase == "" {
		apiBase = "https://api.openai.com/v1"
	}
	apiBase = strings.TrimSuffix(apiBase, "/")

	apiKey := o.cfg.APIKey
	if apiKey == "" {
		// Custom/local endpoints typically don't require an active OpenAI key.
		if apiBase == "https://api.openai.com/v1" {
			return "", fmt.Errorf("OpenAI API key (OPENAI_API_KEY) is not configured")
		}
		apiKey = "local-dummy-key"
	}

	model := o.cfg.Model
	if model == "" {
		model = "gpt-4o"
	}

	payload := map[string]interface{}{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": query},
		},
		"temperature": 0.1,
	}

	// Only request json_object formatting if querying the official OpenAI service.
	// Local servers often reject this property with a 400 Bad Request error.
	if apiBase == "https://api.openai.com/v1" {
		payload["response_format"] = map[string]string{"type": "json_object"}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	endpoint := apiBase + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewBuffer(body))
	if err != nil {
		return "", err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errData map[string]interface{}
		_ = json.NewDecoder(resp.Body).Decode(&errData)
		return "", fmt.Errorf("API error (status %d): %v", resp.StatusCode, errData)
	}

	var data struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return "", err
	}

	if len(data.Choices) == 0 {
		return "", fmt.Errorf("empty response choices from OpenAI")
	}

	return data.Choices[0].Message.Content, nil
}

// queryAnthropic connects to Anthropic Messages API.
func (o *MultiAgentOrchestrator) queryAnthropic(ctx context.Context, systemPrompt, query string) (string, error) {
	apiKey := o.cfg.APIKey
	if apiKey == "" {
		return "", fmt.Errorf("Anthropic API key is not configured")
	}

	model := o.cfg.Model
	if model == "" {
		model = "claude-3-5-sonnet-20241022"
	}

	payload := map[string]interface{}{
		"model":      model,
		"max_tokens": 1024,
		"system":     systemPrompt,
		"messages": []map[string]string{
			{"role": "user", "content": query},
		},
		"temperature": 0.1,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.anthropic.com/v1/messages", bytes.NewBuffer(body))
	if err != nil {
		return "", err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errData map[string]interface{}
		_ = json.NewDecoder(resp.Body).Decode(&errData)
		return "", fmt.Errorf("API error (status %d): %v", resp.StatusCode, errData)
	}

	var data struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return "", err
	}

	if len(data.Content) == 0 {
		return "", fmt.Errorf("empty content in response from Anthropic")
	}

	return data.Content[0].Text, nil
}

// queryOllama connects to local Ollama instance running at localhost.
func (o *MultiAgentOrchestrator) queryOllama(ctx context.Context, systemPrompt, query string) (string, error) {
	model := o.cfg.Model
	if model == "" {
		model = "llama3"
	}

	payload := map[string]interface{}{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": query},
		},
		"format": "json",
		"stream": false,
		"options": map[string]interface{}{
			"temperature": 0.1,
		},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	endpoint := "http://localhost:11434/api/chat"
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewBuffer(body))
	if err != nil {
		return "", err
	}

	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 45 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to reach local Ollama daemon (is Ollama running?): %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errData map[string]interface{}
		_ = json.NewDecoder(resp.Body).Decode(&errData)
		return "", fmt.Errorf("Ollama API error (status %d): %v", resp.StatusCode, errData)
	}

	var data struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return "", err
	}

	return data.Message.Content, nil
}

// extractCommandKeywords parses the natural language query and extracts potential utility names.
func extractCommandKeywords(query string) []string {
	words := strings.Fields(strings.ToLower(query))
	var candidates []string
	seen := make(map[string]bool)

	// List of common non-command words to avoid searching man pages unnecessarily
	stopWords := map[string]bool{
		"get": true, "set": true, "run": true, "show": true, "list": true, "find": true,
		"the": true, "and": true, "for": true, "with": true, "from": true, "into": true,
		"how": true, "can": true, "you": true, "make": true, "file": true, "dir": true,
		"path": true, "size": true, "name": true, "time": true, "date": true, "user": true,
		"free": true, "disk": true, "space": true, "port": true, "kill": true, "stop": true,
		"top": true, "using": true, "but": true, "pretty": true, "format": true, "my": true,
		"in": true, "without": true, "of": true, "to": true, "a": true, "an": true, "is": true,
		"are": true, "or": true, "be": true, "as": true, "at": true, "by": true, "on": true,
		"it": true, "its": true, "this": true, "that": true, "these": true, "those": true,
	}

	for _, w := range words {
		cleaned := ""
		for _, r := range w {
			if (r >= 'a' && r <= 'z') || r == '-' || r == '_' {
				cleaned += string(r)
			}
		}
		if len(cleaned) >= 2 && len(cleaned) <= 15 && !stopWords[cleaned] && !seen[cleaned] {
			seen[cleaned] = true
			candidates = append(candidates, cleaned)
		}
	}
	return candidates
}

// fetchLocalManPage runs `man` on the host, strips backspaces, and returns the first 120 lines.
func fetchLocalManPage(ctx context.Context, command string) string {
	// Restrict command parameter strictly to alphanumeric characters and dashes to prevent injection
	cleanedCmd := ""
	for _, r := range command {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			cleanedCmd += string(r)
		}
	}
	if cleanedCmd == "" {
		return ""
	}

	ctxTimeout, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()

	cmd := exec.CommandContext(ctxTimeout, "man", cleanedCmd)
	cmd.Env = append(os.Environ(), "PAGER=cat", "MANPAGER=cat")

	var buf bytes.Buffer
	cmd.Stdout = &buf
	if err := cmd.Run(); err != nil {
		return ""
	}

	rawText := buf.String()
	cleanedText := stripManFormatting(rawText)

	lines := strings.Split(cleanedText, "\n")
	if len(lines) > 120 {
		lines = lines[:120]
	}
	return strings.Join(lines, "\n")
}

// stripManFormatting removes bolding/underlining backspaces (e.g. c\bchar and _\bchar).
func stripManFormatting(raw string) string {
	runes := []rune(raw)
	n := len(runes)
	var out []rune
	for i := 0; i < n; i++ {
		if runes[i] == '\b' {
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
		} else {
			out = append(out, runes[i])
		}
	}
	return string(out)
}
