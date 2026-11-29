package llm

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestRunLLMSendsDeepSeekChatCompletion(t *testing.T) {
	tests := []struct {
		name     string
		modelEnv string
		want     string
	}{
		{name: "default model", want: "deepseek-flash"},
		{name: "configured model", modelEnv: " deepseek-v4-pro ", want: "deepseek-v4-pro"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DEEPSEEK_API_KEY", " deepseek-test-key ")
			t.Setenv("DEEPSEEK_MODEL", tt.modelEnv)
			stubModelTransport(t, func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodPost || req.URL.String() != "https://api.deepseek.com/chat/completions" {
					t.Errorf("request = %s %s, want POST to DeepSeek chat completions", req.Method, req.URL)
				}
				if req.Header.Get("Authorization") != "Bearer deepseek-test-key" {
					t.Error("authorization did not use the configured DeepSeek key")
				}
				if req.Header.Get("Content-Type") != "application/json" {
					t.Error("request content type is not application/json")
				}

				var got any
				if err := json.NewDecoder(req.Body).Decode(&got); err != nil {
					t.Fatalf("failed to decode chat request: %v", err)
				}
				var want any
				wantJSON := fmt.Sprintf(`{
					"model": %q,
					"messages": [
						{"role":"system","content":"system prompt"},
						{"role":"user","content":"user prompt"}
					],
					"max_tokens": 120,
					"thinking": {"type":"disabled"}
				}`, tt.want)
				if err := json.Unmarshal([]byte(wantJSON), &want); err != nil {
					t.Fatalf("invalid expected request JSON: %v", err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("chat request = %v, want %v", got, want)
				}

				body := `{"choices":[{"message":{"content":"model answer"}}]}`
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			})

			got, err := RunLLM("system prompt", "user prompt", 120)
			if err != nil || got != "model answer" {
				t.Fatalf("RunLLM = (%q, %v), want a model answer and no error", got, err)
			}
		})
	}
}

func TestRunLLMRejectsInvalidDeepSeekResponses(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{
			name:   "provider rejection omits response body",
			status: http.StatusUnauthorized,
			body:   `{"error":{"message":"private provider detail"}}`,
			want:   "DeepSeek API returned HTTP 401",
		},
		{
			name:   "malformed response",
			status: http.StatusOK,
			body:   `{"choices":`,
			want:   "invalid DeepSeek API response",
		},
		{
			name:   "missing completion",
			status: http.StatusOK,
			body:   `{"choices":[]}`,
			want:   "no response from model",
		},
		{
			name:   "null answer",
			status: http.StatusOK,
			body:   `{"choices":[{"message":{"content":null}}]}`,
			want:   "no response from model",
		},
		{
			name:   "blank answer",
			status: http.StatusOK,
			body:   `{"choices":[{"message":{"content":" \n "}}]}`,
			want:   "no response from model",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DEEPSEEK_API_KEY", "test-key")
			stubModelTransport(t, func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tt.status, Body: io.NopCloser(strings.NewReader(tt.body))}, nil
			})

			got, err := RunLLM("system prompt", "user prompt", 120)
			if got != "" || err == nil || err.Error() != tt.want {
				t.Fatalf("RunLLM = (%q, %v), want empty output and %q", got, err, tt.want)
			}
		})
	}
}
