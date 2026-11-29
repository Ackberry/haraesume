package llm

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestOptimizeResumePreservesOutputContract(t *testing.T) {
	const baseResume = `\documentclass{article}
\begin{document}
\section{Experience}
Maintained a Go service.
\section{Projects}
Built a monitoring dashboard.
\section{Leadership}
Mentored two interns.
\section{Education}
Example University, B.S. in Computer Science
\end{document}`
	const summary = "- Clarified the education entry."
	modelResume := strings.NewReplacer(
		"Maintained a Go service.", "Replaced experience.",
		"Built a monitoring dashboard.", "Replaced projects.",
		"Mentored two interns.", "Replaced leadership.",
		"Example University, B.S. in Computer Science", "B.S. in Computer Science, Example University",
	).Replace(baseResume)
	stubModelResponse(t, http.StatusOK, modelResume+"\n---CHANGES---\n"+summary)

	gotLaTeX, gotSummary, err := OptimizeResume(baseResume, "Required: Go experience.", nil)
	if err != nil {
		t.Fatalf("OptimizeResume returned an error: %v", err)
	}

	wantLaTeX := strings.Replace(baseResume, "Example University, B.S. in Computer Science", "B.S. in Computer Science, Example University", 1)
	if gotLaTeX != wantLaTeX {
		t.Errorf("OptimizeResume LaTeX = %q, want %q", gotLaTeX, wantLaTeX)
	}
	if gotSummary != summary {
		t.Errorf("OptimizeResume summary = %q, want %q", gotSummary, summary)
	}
}

func TestOptimizeResumeRejectsIncompleteModelDocument(t *testing.T) {
	stubModelResponse(t, http.StatusOK, "\\begin{document}\nIncomplete\n---CHANGES---\n- Edited.")

	baseResume := "\\documentclass{article}\n\\begin{document}\nExample\n\\end{document}"
	gotLaTeX, gotSummary, err := OptimizeResume(baseResume, "Required: Go experience.", nil)
	if err == nil || gotLaTeX != "" || gotSummary != "" {
		t.Fatalf("OptimizeResume = (%q, %q, %v), want empty output and an error", gotLaTeX, gotSummary, err)
	}
	assertContains(t, err.Error(), "complete LaTeX document")
}

func TestResolveCompanyNameUsesModelOrHeuristic(t *testing.T) {
	const jobDescription = "Company: Example Observatory\nRequired: Go experience."
	tests := []struct {
		name    string
		status  int
		content string
		want    string
	}{
		{
			name:    "normalizes the company from model JSON",
			status:  http.StatusOK,
			content: `{"company_name":" Example Observatory Labs | Careers "}`,
			want:    "Example Observatory Labs",
		},
		{
			name:    "uses the job description when the provider fails",
			status:  http.StatusUnauthorized,
			content: `{"error":{"message":"Invalid API key"}}`,
			want:    "Example Observatory",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stubModelResponse(t, tt.status, tt.content)
			if got := ResolveCompanyName(jobDescription); got != tt.want {
				t.Errorf("ResolveCompanyName = %q, want %q", got, tt.want)
			}
		})
	}
}

type modelRoundTripFunc func(*http.Request) (*http.Response, error)

func (fn modelRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func stubModelResponse(t *testing.T, status int, content string) {
	t.Helper()
	t.Setenv("DEEPSEEK_API_KEY", "test-key")

	body := content
	if status == http.StatusOK {
		encoded, err := json.Marshal(content)
		if err != nil {
			t.Fatal(err)
		}
		body = fmt.Sprintf(`{"choices":[{"message":{"content":%s}}]}`, encoded)
	}

	stubModelTransport(t, func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
}

func stubModelTransport(t *testing.T, roundTrip modelRoundTripFunc) {
	t.Helper()
	// The stub replaces the default HTTP client for this test. Keep callers sequential.
	originalClient := http.DefaultClient
	calls := 0
	http.DefaultClient = &http.Client{Transport: modelRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		return roundTrip(req)
	})}
	t.Cleanup(func() {
		http.DefaultClient = originalClient
		if calls != 1 {
			t.Errorf("model calls = %d, want 1", calls)
		}
	})
}
