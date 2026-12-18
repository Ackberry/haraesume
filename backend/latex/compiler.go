package latex

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type compiler struct {
	Command string
	Args    []string
	Runs    int
}

func CompileToPDF(latexSource string) ([]byte, error) {
	tempDir, err := os.MkdirTemp("", "resume_*")
	if err != nil {
		return nil, fmt.Errorf("failed to create temp directory: %w", err)
	}
	defer os.RemoveAll(tempDir)

	latexSource = strings.TrimSpace(strings.TrimPrefix(latexSource, "\ufeff"))
	if normalized := ExtractDocument(latexSource); normalized != "" {
		latexSource = normalized
	}
	if latexSource == "" {
		return nil, errors.New("no LaTeX source to compile")
	}
	if err := ValidateSupportedPackages(latexSource); err != nil {
		return nil, err
	}

	texPath := filepath.Join(tempDir, "resume.tex")
	pdfPath := filepath.Join(tempDir, "resume.pdf")

	if err := os.WriteFile(texPath, []byte(latexSource), 0o600); err != nil {
		return nil, fmt.Errorf("failed to write LaTeX source: %w", err)
	}

	_, err = runCompiler(tempDir, texPath)
	if err != nil {
		return nil, err
	}

	pdfBytes, err := os.ReadFile(pdfPath)
	if err != nil {
		return nil, errors.New("failed to read PDF output")
	}

	return pdfBytes, nil
}

func runCompiler(tempDir, texPath string) (string, error) {
	texFilename := filepath.Base(texPath)
	compilers := []compiler{
		{
			Command: "latexmk",
			Args: []string{
				"-pdf",
				"-interaction=nonstopmode",
				"-halt-on-error",
				"-file-line-error",
				"-output-directory=" + tempDir,
				texFilename,
			},
			Runs: 1,
		},
		{
			Command: "tectonic",
			Args: []string{
				"--keep-logs",
				"--outdir",
				tempDir,
				texPath,
			},
			Runs: 1,
		},
		{
			Command: "xelatex",
			Args: []string{
				"-interaction=nonstopmode",
				"-halt-on-error",
				"-file-line-error",
				"-output-directory",
				tempDir,
				texFilename,
			},
			Runs: 2,
		},
		{
			Command: "pdflatex",
			Args: []string{
				"-interaction=nonstopmode",
				"-halt-on-error",
				"-file-line-error",
				"-output-directory",
				tempDir,
				texFilename,
			},
			Runs: 2,
		},
	}

	attempted := make([]string, 0, len(compilers))
	failures := make([]string, 0, len(compilers))
	for _, c := range compilers {
		if _, err := exec.LookPath(c.Command); err != nil {
			continue
		}

		attempted = append(attempted, c.Command)
		compilerSucceeded := true
		var lastOutput string
		for i := 0; i < c.Runs; i++ {
			cmd := exec.Command(c.Command, c.Args...)
			cmd.Dir = tempDir

			output, err := cmd.CombinedOutput()
			lastOutput = string(output)
			if err != nil {
				var exitErr *exec.ExitError
				if errors.As(err, &exitErr) {
					failures = append(failures, fmt.Sprintf("%s: %s", c.Command, extractErrorMessage(lastOutput)))
					compilerSucceeded = false
					break
				}
				failures = append(failures, fmt.Sprintf("%s: failed to run command (%v)", c.Command, err))
				compilerSucceeded = false
				break
			}
		}

		if compilerSucceeded {
			return lastOutput, nil
		}
	}

	if len(attempted) == 0 {
		return "", errors.New("no LaTeX compiler found. Install TeX Live/MacTeX (pdflatex or xelatex), latexmk, or tectonic")
	}

	if len(failures) == 0 {
		return "", fmt.Errorf("LaTeX compilation failed after trying: %s", strings.Join(attempted, ", "))
	}

	return "", fmt.Errorf("LaTeX compilation failed after trying %s. %s", strings.Join(attempted, ", "), failures[0])
}

var ErrTooManyPages = errors.New("resume exceeds one page; shorten the base resume and try again")

var docclassFontRe = regexp.MustCompile(`(\\documentclass\[[^\]]*)11pt([^\]]*\])`)
var pageCountRe = regexp.MustCompile(`(?m)^Pages:[ \t]+([0-9]+)[ \t]*$`)

// Inspect the actual PDF. TeX page counters may reset or omit a final float page.
func CompileOnePage(source string) ([]byte, error) {
	pdf, err := CompileToPDF(source)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("pdfinfo", "-")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.Stdin = bytes.NewReader(pdf)
	info, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("could not verify page count with pdfinfo: %w", err)
	}
	match := pageCountRe.FindSubmatch(info)
	if len(match) != 2 {
		return nil, errors.New("pdfinfo did not return a page count")
	}
	pages, err := strconv.Atoi(string(match[1]))
	if err != nil || pages < 1 {
		return nil, errors.New("invalid PDF page count")
	}
	if pages > 1 {
		return nil, ErrTooManyPages
	}
	return pdf, nil
}

// FitSinglePage keeps the verified LaTeX and its PDF together.
func FitSinglePage(source string) (string, []byte, error) {
	for level := 0; level <= 2; level++ {
		candidate := source
		if level > 0 {
			candidate = tightenLatexSpacing(source, level)
		}
		pdf, err := CompileOnePage(candidate)
		if err == nil {
			return candidate, pdf, nil
		}
		if !errors.Is(err, ErrTooManyPages) {
			return "", nil, err
		}
	}
	return "", nil, ErrTooManyPages
}

func CompileToSinglePagePDF(source string) ([]byte, error) {
	_, pdf, err := FitSinglePage(source)
	return pdf, err
}

func tightenLatexSpacing(source string, level int) string {
	result := source
	var overrides []string

	switch level {
	case 1:
		overrides = []string{
			`\addtolength{\topmargin}{-0.15in}`,
			`\addtolength{\textheight}{0.3in}`,
		}
	default:
		result = docclassFontRe.ReplaceAllString(result, "${1}10pt${2}")
		overrides = []string{
			`\addtolength{\topmargin}{-0.2in}`,
			`\addtolength{\textheight}{0.4in}`,
			`\addtolength{\oddsidemargin}{-0.05in}`,
			`\addtolength{\evensidemargin}{-0.05in}`,
			`\addtolength{\textwidth}{0.1in}`,
		}
	}

	block := "\n% haraesume: auto-fit single page\n" + strings.Join(overrides, "\n") + "\n"

	idx := strings.Index(result, `\begin{document}`)
	if idx >= 0 {
		result = result[:idx] + block + result[idx:]
	}

	return result
}

func extractErrorMessage(logOutput string) string {
	lines := strings.Split(logOutput, "\n")
	errorsFound := make([]string, 0, 5)
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "!") || strings.Contains(line, "Error:") {
			errorsFound = append(errorsFound, line)
			if len(errorsFound) == 5 {
				break
			}
		}
	}

	if len(errorsFound) == 0 {
		tail := make([]string, 0, 5)
		for i := len(lines) - 1; i >= 0 && len(tail) < 5; i-- {
			line := strings.TrimSpace(lines[i])
			if line != "" {
				tail = append(tail, line)
			}
		}
		if len(tail) == 0 {
			return "LaTeX compilation failed. Check your document syntax."
		}

		for i, j := 0, len(tail)-1; i < j; i, j = i+1, j-1 {
			tail[i], tail[j] = tail[j], tail[i]
		}
		return strings.Join(tail, "\n")
	}

	return strings.Join(errorsFound, "\n")
}
