package llm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"backend/config"
)

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatRequest struct {
	Model       string        `json:"model"`
	Messages    []ChatMessage `json:"messages"`
	MaxTokens   int           `json:"max_tokens"`
	Temperature *float64      `json:"temperature,omitempty"`
	Thinking    chatThinking  `json:"thinking"`
}

type chatThinking struct {
	Type string `json:"type"`
}

type ChatResponse struct {
	Choices []struct {
		Message struct {
			Content any `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

func RunLLM(systemPrompt, userPrompt string, maxTokens int) (string, error) {
	return RunLLMWithTemperature(systemPrompt, userPrompt, maxTokens, nil)
}

func RunLLMWithTemperature(systemPrompt, userPrompt string, maxTokens int, temperature *float64) (string, error) {
	apiKey := strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY"))
	if apiKey == "" {
		return "", errors.New("missing API key: set DEEPSEEK_API_KEY environment variable")
	}

	model := strings.TrimSpace(os.Getenv("DEEPSEEK_MODEL"))
	if model == "" {
		model = config.DefaultDeepSeekModel
	}

	requestBody := ChatRequest{
		Model: model,
		Messages: []ChatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userPrompt},
		},
		MaxTokens:   maxTokens,
		Temperature: temperature,
		Thinking:    chatThinking{Type: "disabled"},
	}

	bodyBytes, err := json.Marshal(requestBody)
	if err != nil {
		return "", fmt.Errorf("failed to serialize LLM request: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, config.DeepSeekChatURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("failed to create LLM request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("DeepSeek API request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("DeepSeek API returned HTTP %d", resp.StatusCode)
	}

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read LLM response: %w", err)
	}

	var parsed ChatResponse
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", errors.New("invalid DeepSeek API response")
	}

	if len(parsed.Choices) == 0 {
		return "", errors.New("no response from model")
	}

	content, err := parseMessageContent(parsed.Choices[0].Message.Content)
	if err != nil {
		return "", err
	}

	return content, nil
}

func parseMessageContent(content any) (string, error) {
	switch value := content.(type) {
	case string:
		if strings.TrimSpace(value) == "" {
			return "", errors.New("no response from model")
		}
		return value, nil
	case []any:
		var chunks []string
		for _, item := range value {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			text, ok := m["text"].(string)
			if ok && strings.TrimSpace(text) != "" {
				chunks = append(chunks, text)
			}
		}
		joined := strings.TrimSpace(strings.Join(chunks, "\n"))
		if joined == "" {
			return "", errors.New("no response from model")
		}
		return joined, nil
	default:
		return "", errors.New("no response from model")
	}
}
