package resume

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"backend/config"
	"backend/httputil"
	"backend/llm"
)

const workflowResume = `\documentclass{article}
\begin{document}
\section{Experience}
Maintained a Go service.
\section{Education}
Example University, B.S. in Computer Science
\section{Technical Skills}
Python, Go
\end{document}`

const workflowJob = "Company: Example Observatory\nRequired: Go service development."
const workflowSummary = "- Updated Technical Skills."

func TestOptimizeAndExportResumeWithDeepSeek(t *testing.T) {
	requireTeXCompiler(t)
	handler, outputRoot := newInferenceWorkflow(t)
	optimized := tailoredWorkflowResume()

	t.Run("optimize", func(t *testing.T) {
		stubWorkflowModel(t, modelReply{4096, http.StatusOK, optimized + "\n---CHANGES---\n- Projects untouched per constraints."})
		var result httputil.OptimizeResponse
		postWorkflow(t, "/api/optimize", handler.OptimizeResume, &result)
		assertOptimizedResume(t, handler, result.OptimizedLatex, result.ChangesSummary)
	})

	t.Run("export uses the company fallback", func(t *testing.T) {
		requireTeXCompiler(t)
		stubWorkflowModel(t, modelReply{120, http.StatusServiceUnavailable, ""})

		var result httputil.PDFResponse
		postWorkflow(t, "/api/generate-pdf", handler.GeneratePDF, &result)
		if result.CompanyName != "Example Observatory" {
			t.Errorf("export company = %q, want the job description's company", result.CompanyName)
		}
		if len(result.PDFWarnings) != 0 || !result.TexFilesDeleted {
			t.Errorf("export warnings = %v, TeX files deleted = %v", result.PDFWarnings, result.TexFilesDeleted)
		}

		savedPDF := readWorkflowPDF(t, outputRoot, "Example Observatory", result.ResumePDFPath)
		download, err := base64.StdEncoding.DecodeString(result.PDFBase64)
		if err != nil {
			t.Fatalf("decode PDF download: %v", err)
		}
		if !bytes.Equal(download, savedPDF) || result.Filename != filepath.Base(result.ResumePDFPath) {
			t.Error("PDF download does not match the saved export")
		}
	})
}

func TestGenerateApplicationPackageWithDeepSeek(t *testing.T) {
	requireTeXCompiler(t)
	handler, outputRoot := newInferenceWorkflow(t)
	stubWorkflowModel(t,
		modelReply{4096, http.StatusOK, tailoredWorkflowResume() + "\n---CHANGES---\n- Projects untouched per constraints."},
		modelReply{120, http.StatusOK, `{"company_name":"Example Observatory Labs"}`},
	)

	var result httputil.ApplicationPackageResponse
	postWorkflow(t, "/api/generate-application-package", handler.GenerateApplicationPackage, &result)
	assertOptimizedResume(t, handler, result.OptimizedLatex, result.ChangesSummary)

	if result.CompanyName != "Example Observatory Labs" {
		t.Errorf("package company = %q, want the company returned by the model", result.CompanyName)
	}
	if len(result.PDFWarnings) != 0 || !result.TexFilesDeleted {
		t.Errorf("package warnings = %v, TeX files deleted = %v", result.PDFWarnings, result.TexFilesDeleted)
	}
	readWorkflowPDF(t, outputRoot, "Example Observatory Labs", result.ResumePDFPath)
}

func newInferenceWorkflow(t *testing.T) (*Handler, string) {
	t.Helper()
	outputRoot := t.TempDir()
	t.Setenv("APPLICATIONS_ROOT_PATH", outputRoot)
	t.Setenv("DEEPSEEK_API_KEY", "workflow-test-key")
	t.Setenv("DEEPSEEK_MODEL", "")

	// Preload the state so the handlers take the existing cache path.
	state := NewState()
	state.SetBaseResume(config.AnonymousUserID, workflowResume)
	state.SetJobDescription(config.AnonymousUserID, workflowJob)
	return NewHandler(state, NewStorage(nil)), outputRoot
}

func tailoredWorkflowResume() string {
	return strings.Replace(workflowResume, "Python, Go", "Go, Python", 1)
}

func postWorkflow(t *testing.T, path string, handler http.HandlerFunc, result any) {
	t.Helper()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, path, nil))
	if response.Code != http.StatusOK {
		t.Fatalf("POST %s returned HTTP %d: %s", path, response.Code, response.Body)
	}
	if err := json.Unmarshal(response.Body.Bytes(), result); err != nil {
		t.Fatalf("decode %s response: %v", path, err)
	}
}

func assertOptimizedResume(t *testing.T, handler *Handler, document, summary string) {
	t.Helper()
	if document != tailoredWorkflowResume() || summary != workflowSummary {
		t.Errorf("unexpected optimized output: LaTeX = %q, summary = %q", document, summary)
	}
	if active, ok := handler.state.GetActiveResume(config.AnonymousUserID); !ok || active != document {
		t.Error("optimized LaTeX was not stored as the active resume")
	}
}

func requireTeXCompiler(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("pdfinfo"); err != nil {
		t.Skip("PDF workflow requires Poppler pdfinfo")
	}
	for _, name := range []string{"latexmk", "tectonic", "xelatex", "pdflatex"} {
		if _, err := exec.LookPath(name); err == nil {
			return
		}
	}
	t.Skip("PDF workflow requires a supported LaTeX compiler")
}

func readWorkflowPDF(t *testing.T, outputRoot, company, path string) []byte {
	t.Helper()
	fileStem := filepath.Join(outputRoot, UserStorageDirName(config.AnonymousUserID), company, llm.BuildResumeBaseFilename(company))
	if path != fileStem+".pdf" {
		t.Fatalf("saved PDF path = %q, want %q", path, fileStem+".pdf")
	}
	pdf, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read saved PDF: %v", err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatal("saved file is missing the PDF signature")
	}
	if _, err := os.Stat(fileStem + ".tex"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected the intermediate TeX file to be removed, stat returned %v", err)
	}
	return pdf
}

type modelReply struct {
	maxTokens int
	status    int
	content   string
}

type workflowModelTransport struct {
	t        *testing.T
	replies  []modelReply
	requests []llm.ChatRequest
}

func (transport *workflowModelTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	transport.t.Helper()
	defer req.Body.Close()
	if len(transport.requests) >= len(transport.replies) {
		transport.t.Fatal("unexpected model request")
	}
	reply := transport.replies[len(transport.requests)]

	var chat llm.ChatRequest
	if err := json.NewDecoder(req.Body).Decode(&chat); err != nil {
		transport.t.Fatalf("decode model request: %v", err)
	}
	transport.requests = append(transport.requests, chat)
	if chat.MaxTokens != reply.maxTokens {
		transport.t.Errorf("model call %d max_tokens = %d, want %d", len(transport.requests), chat.MaxTokens, reply.maxTokens)
	}
	chunk, err := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"message": llm.ChatMessage{Role: "assistant", Content: reply.content}}},
	})
	if err != nil {
		transport.t.Fatalf("encode model reply: %v", err)
	}
	return &http.Response{StatusCode: reply.status, Body: io.NopCloser(bytes.NewReader(chunk))}, nil
}

func stubWorkflowModel(t *testing.T, replies ...modelReply) *workflowModelTransport {
	t.Helper()
	// Keep the workflow tests sequential while replacing the shared client's transport.
	transport := &workflowModelTransport{t: t, replies: replies}
	original := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: transport}
	t.Cleanup(func() {
		http.DefaultClient = original
		if len(transport.requests) != len(replies) {
			t.Errorf("model calls = %d, want %d", len(transport.requests), len(replies))
		}
	})
	return transport
}

func TestOptimizeReportsVerifiedSwap(t *testing.T) {
	requireTeXCompiler(t)
	handler, _ := newInferenceWorkflow(t)
	const original = `\documentclass{article}
\newcommand{\resumeSubHeadingListStart}{}
\newcommand{\resumeSubHeadingListEnd}{}
\newcommand{\resumeItemListStart}{}
\newcommand{\resumeItemListEnd}{}
\newcommand{\resumeProjectHeading}[2]{\par #1}
\newcommand{\resumeItem}[1]{\par #1}
\begin{document}
\section{Projects \& Open Source}
\resumeSubHeadingListStart
\resumeProjectHeading{\textbf{Studio} $|$ \emph{Swift}}{}
\resumeItemListStart
\resumeItem{Rendered audio.}
\resumeItemListEnd
\resumeSubHeadingListEnd
\end{document}`
	handler.state.SetBaseResume(config.AnonymousUserID, original)
	handler.state.SetAdditionalProjects(config.AnonymousUserID, `[{"name":"Cache","tech_stack":"Go","bullets":["Stored keys."]}]`)
	stubWorkflowModel(t, modelReply{4096, http.StatusOK, original + "\n---CHANGES---\n- Left Projects untouched per constraints."})
	var result httputil.OptimizeResponse
	postWorkflow(t, "/api/optimize", handler.OptimizeResume, &result)
	if !strings.Contains(result.OptimizedLatex, "Stored keys.") || strings.Contains(result.OptimizedLatex, "Rendered audio.") {
		t.Fatal(result.OptimizedLatex)
	}
	if !strings.Contains(result.ChangesSummary, "Added Cache for Go.") || !strings.Contains(result.ChangesSummary, "Studio") || strings.Contains(result.ChangesSummary, "untouched") {
		t.Fatal(result.ChangesSummary)
	}
}
