package resume

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"backend/analysis"
	"backend/auth"
	"backend/config"
	"backend/httputil"
	"backend/latex"
	"backend/llm"
)

type Handler struct {
	state   *State
	storage *Storage
}

func NewHandler(state *State, storage *Storage) *Handler {
	return &Handler{state: state, storage: storage}
}

func (h *Handler) HealthCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httputil.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, httputil.HealthResponse{
		Status:  "healthy",
		Version: config.AppVersion,
	})
}

func (h *Handler) ResumeStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httputil.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID := auth.RequestUserID(r)
	if !h.ensureBaseResumeLoaded(w, r, userID) {
		return
	}

	resume, ok := h.state.GetBaseResume(userID)
	if !ok {
		httputil.WriteJSON(w, http.StatusOK, httputil.ResumeStatusResponse{
			HasResume: false,
			Length:    0,
		})
		return
	}

	httputil.WriteJSON(w, http.StatusOK, httputil.ResumeStatusResponse{
		HasResume: true,
		Length:    len(resume),
	})
}

func (h *Handler) UploadResume(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httputil.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	if err := r.ParseMultipartForm(config.MaxMultipartMemory); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, fmt.Sprintf("Failed to read multipart: %v", err))
		return
	}

	file, fileHeader, err := r.FormFile("resume")
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "No resume file found in request")
		return
	}
	defer file.Close()

	if !strings.EqualFold(filepath.Ext(fileHeader.Filename), ".tex") {
		httputil.WriteError(w, http.StatusBadRequest, "Only .tex resume files are supported for upload")
		return
	}

	data, err := io.ReadAll(file)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, fmt.Sprintf("Failed to read file: %v", err))
		return
	}

	if !utf8.Valid(data) {
		httputil.WriteError(w, http.StatusBadRequest, "File must be valid UTF-8 (LaTeX)")
		return
	}

	if err := llm.ValidateInputLength(string(data), llm.MaxResumeBytes, "Resume"); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	content := llm.SanitizeUserInput(string(data))
	userID := auth.RequestUserID(r)
	h.state.SetBaseResume(userID, content)
	if err := h.storage.PersistBaseResume(r.Context(), userID, content); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to persist resume: %v", err))
		return
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": "Resume uploaded and saved successfully",
		"length":  len(content),
	})
}

func (h *Handler) AdditionalProjects(w http.ResponseWriter, r *http.Request) {
	h.projectsForUser(w, r, auth.RequestUserID(r))
}

func (h *Handler) projectsForUser(w http.ResponseWriter, r *http.Request, userID string) {
	persistent := userID != config.AnonymousUserID
	if r.Method == http.MethodGet {
		library := projectLibrary{Projects: []llm.ExtraProject{}}
		if persistent {
			var err error
			library, err = h.storage.loadLibrary(r.Context(), userID)
			if err != nil {
				httputil.WriteError(w, http.StatusInternalServerError, "Could not load saved projects")
				return
			}
		} else {
			projects, err := h.loadExtraProjects(r.Context(), userID)
			if err != nil {
				httputil.WriteError(w, http.StatusInternalServerError, "Could not load active projects")
				return
			}
			library.Projects = projects
		}
		w.Header().Set("Cache-Control", "no-store")
		httputil.WriteJSON(w, http.StatusOK, library)
		return
	}
	if r.Method != http.MethodPost {
		httputil.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var payload struct {
		projectLibrary
		Clear bool `json:"clear"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, fmt.Sprintf("Invalid JSON: %v", err))
		return
	}

	if payload.Projects == nil || (payload.Clear && len(payload.Projects) > 0) {
		httputil.WriteError(w, http.StatusBadRequest, "Invalid project list")
		return
	}
	for i := range payload.Projects {
		payload.Projects[i].Name = llm.SanitizeUserInput(payload.Projects[i].Name)
		payload.Projects[i].TechStack = llm.SanitizeUserInput(payload.Projects[i].TechStack)
		payload.Projects[i].Link = llm.SanitizeUserInput(payload.Projects[i].Link)
		for j, b := range payload.Projects[i].Bullets {
			payload.Projects[i].Bullets[j] = llm.SanitizeUserInput(b)
		}
	}

	data, err := json.Marshal(payload.Projects)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "Failed to process projects")
		return
	}

	// Older clients submit [] for Skip. Only an explicit clear may erase the library.
	if persistent && (len(payload.Projects) > 0 || payload.Clear) {
		if err := h.storage.saveLibrary(r.Context(), userID, payload.projectLibrary); err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "Could not save projects")
			return
		}
	}
	h.state.SetAdditionalProjects(userID, string(data))
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"count":   len(payload.Projects),
	})
}

// An explicit empty selection means Skip. Only a missing selection falls back to Firestore.
func (h *Handler) loadExtraProjects(ctx context.Context, userID string) ([]llm.ExtraProject, error) {
	if raw, selected := h.state.GetAdditionalProjects(userID); selected {
		var projects []llm.ExtraProject
		if err := json.Unmarshal([]byte(raw), &projects); err != nil || projects == nil {
			return nil, errors.New("invalid active project selection")
		}
		return projects, nil
	}
	if userID == config.AnonymousUserID {
		return []llm.ExtraProject{}, nil
	}
	library, err := h.storage.loadLibrary(ctx, userID)
	if err != nil {
		return nil, errors.New("could not load saved projects")
	}
	return library.Projects, nil
}

func (h *Handler) SetJobDescription(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httputil.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var payload httputil.JobDescriptionRequest
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, fmt.Sprintf("Invalid JSON: %v", err))
		return
	}

	if err := llm.ValidateInputLength(payload.JobDescription, llm.MaxJobDescriptionBytes, "Job description"); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	sanitizedJD := llm.SanitizeUserInput(payload.JobDescription)
	userID := auth.RequestUserID(r)
	h.state.SetJobDescription(userID, sanitizedJD)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": "Job description saved",
	})
}

func (h *Handler) ensureBaseResumeLoaded(w http.ResponseWriter, r *http.Request, userID string) bool {
	if err := h.storage.EnsureBaseResumeLoaded(r.Context(), h.state, userID); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to load persisted resume: %v", err))
		return false
	}
	return true
}

func (h *Handler) loadTailoringInputs(w http.ResponseWriter, r *http.Request, userID string) (resume, jobDescription string, ok bool) {
	if !h.ensureBaseResumeLoaded(w, r, userID) {
		return "", "", false
	}

	resume, ok = h.state.GetBaseResume(userID)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "No base resume found. Please upload a resume first.")
		return "", "", false
	}

	jobDescription, ok = h.state.GetJobDescription(userID)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "No job description provided. Please set a job description first.")
		return "", "", false
	}
	return resume, jobDescription, true
}

func (h *Handler) optimizeAndStore(ctx context.Context, userID, resume, jobDescription string) (optimizedLatex, changesSummary string, pdf []byte, err error) {
	projects, err := h.loadExtraProjects(ctx, userID)
	if err != nil {
		return "", "", nil, err
	}
	selected, err := llm.OptimizeResume(resume, jobDescription, projects)
	if err != nil {
		return "", "", nil, err
	}
	optimizedLatex, pdf, err = llm.FitProjects(selected, len(projects) > 0)
	if err == nil {
		changesSummary = llm.SummarizeChanges(resume, selected, optimizedLatex, jobDescription)
		h.state.SetOptimizedResume(userID, optimizedLatex)
	}
	return optimizedLatex, changesSummary, pdf, err
}

func (h *Handler) OptimizeResume(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httputil.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID := auth.RequestUserID(r)
	resume, jobDescription, ok := h.loadTailoringInputs(w, r, userID)
	if !ok {
		return
	}

	optimizedLatex, changesSummary, _, err := h.optimizeAndStore(r.Context(), userID, resume, jobDescription)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("Resume optimization failed: %v", err))
		return
	}

	httputil.WriteJSON(w, http.StatusOK, httputil.OptimizeResponse{
		OptimizedLatex: optimizedLatex,
		ChangesSummary: changesSummary,
	})
}

func (h *Handler) AnalyzeFit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httputil.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID := auth.RequestUserID(r)
	resume, jobDescription, ok := h.loadTailoringInputs(w, r, userID)
	if !ok {
		return
	}

	report := analysis.AnalyzeResumeFit(resume, jobDescription)
	httputil.WriteJSON(w, http.StatusOK, report)
}

func (h *Handler) GenerateApplicationPackage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httputil.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID := auth.RequestUserID(r)
	resume, jobDescription, ok := h.loadTailoringInputs(w, r, userID)
	if !ok {
		return
	}

	optimizedLatex, changesSummary, resumePDF, err := h.optimizeAndStore(r.Context(), userID, resume, jobDescription)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("Resume generation failed: %v", err))
		return
	}

	companyName, outputDir, err := prepareCompanyOutputDir(jobDescription, userID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to prepare output folder: %v", err))
		return
	}
	resumeBaseFilename := llm.BuildResumeBaseFilename(companyName)

	resumeTexPath := filepath.Join(outputDir, resumeBaseFilename+".tex")
	cleanupRan := false
	cleanupTexFiles := func() bool {
		return removeIfExists(resumeTexPath)
	}
	defer func() {
		if !cleanupRan {
			_ = cleanupTexFiles()
		}
	}()

	if err := os.WriteFile(resumeTexPath, []byte(optimizedLatex), 0o600); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to save resume file: %v", err))
		return
	}

	response := httputil.ApplicationPackageResponse{
		CompanyName:    companyName,
		FolderPath:     safeAbsPath(outputDir),
		OptimizedLatex: optimizedLatex,
		ChangesSummary: changesSummary,
	}

	var pdfWarnings []string
	resumePDFPath := filepath.Join(outputDir, resumeBaseFilename+".pdf")
	if err := os.WriteFile(resumePDFPath, resumePDF, 0o600); err != nil {
		pdfWarnings = append(pdfWarnings, "Resume PDF save failed: "+err.Error())
	} else {
		response.ResumePDFPath = safeAbsPath(resumePDFPath)
	}

	if len(pdfWarnings) > 0 {
		response.PDFWarnings = pdfWarnings
	}
	response.TexFilesDeleted = cleanupTexFiles()
	cleanupRan = true

	httputil.WriteJSON(w, http.StatusOK, response)
}

func (h *Handler) GeneratePDF(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httputil.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID := auth.RequestUserID(r)
	if !h.ensureBaseResumeLoaded(w, r, userID) {
		return
	}

	resume, ok := h.state.GetActiveResume(userID)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "No resume to convert")
		return
	}

	pdfBytes, err := latex.CompileToSinglePagePDF(resume)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("PDF generation failed: %v", err))
		return
	}

	jobDescription, _ := h.state.GetJobDescription(userID)
	companyName, outputDir, err := prepareCompanyOutputDir(jobDescription, userID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to prepare output folder: %v", err))
		return
	}
	resumeBaseFilename := llm.BuildResumeBaseFilename(companyName)

	resumeTexPath := filepath.Join(outputDir, resumeBaseFilename+".tex")
	cleanupRan := false
	cleanupTexFile := func() bool {
		return removeIfExists(resumeTexPath)
	}
	defer func() {
		if !cleanupRan {
			_ = cleanupTexFile()
		}
	}()

	if err := os.WriteFile(resumeTexPath, []byte(resume), 0o600); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to save resume file: %v", err))
		return
	}

	response := httputil.PDFResponse{
		PDFBase64:   base64.StdEncoding.EncodeToString(pdfBytes),
		Filename:    resumeBaseFilename + ".pdf",
		CompanyName: companyName,
		FolderPath:  safeAbsPath(outputDir),
	}

	resumePDFPath := filepath.Join(outputDir, resumeBaseFilename+".pdf")
	if err := os.WriteFile(resumePDFPath, pdfBytes, 0o600); err != nil {
		response.PDFWarnings = append(response.PDFWarnings, "Resume PDF save failed: "+err.Error())
	} else {
		response.ResumePDFPath = safeAbsPath(resumePDFPath)
	}

	response.TexFilesDeleted = cleanupTexFile()
	cleanupRan = true

	httputil.WriteJSON(w, http.StatusOK, response)
}

func prepareCompanyOutputDir(jobDescription, userID string) (companyName string, outputDir string, err error) {
	companyName = llm.ResolveCompanyName(jobDescription)
	companyDirName := llm.SanitizeFolderName(companyName)
	userDirName := UserStorageDirName(userID)

	applicationsRootDir, err := config.ResolveApplicationsRootDir()
	if err != nil {
		return "", "", err
	}

	outputDir = filepath.Join(applicationsRootDir, userDirName, companyDirName)
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return "", "", err
	}
	return companyName, outputDir, nil
}

func safeAbsPath(path string) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return absolute
}

func removeIfExists(path string) bool {
	err := os.Remove(path)
	if err == nil {
		return true
	}
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	log.Printf("failed to remove file %s: %v", path, err)
	return false
}
