package llm

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"backend/latex"
)

func TestProjectCuts(t *testing.T) {
	enriched := strings.ReplaceAll(projectResume, `\resumeItemListEnd`, `\resumeItem{More \textbf{detail}.}
\resumeItemListEnd`)
	section, ok := parseProjects(enriched)
	if !ok {
		t.Fatal("expected two entries")
	}
	for cuts, want := range []struct{ headings, bullets int }{{2, 4}, {2, 3}, {2, 2}, {1, 1}} {
		got := section.reduceProjects(cuts)
		if strings.Count(got, `\resumeProjectHeading`) != want.headings || len(bulletStart.FindAllStringIndex(got, -1)) != want.bullets || !strings.Contains(got, "Classified email") || !strings.Contains(got, "Verified paper") {
			t.Fatalf("unexpected result after %d cuts: %s", cuts, got)
		}
	}
}

func TestFitProjectsPhysicalPages(t *testing.T) {
	for _, tool := range []string{"pdflatex", "pdfinfo"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("requires %s", tool)
		}
	}
	// Reset the displayed page number to prove the physical count wins.
	overflow := `\documentclass{article}
\begin{document}
First page\newpage\setcounter{page}{1}Second page
\end{document}`
	if _, pdf, err := FitProjects(overflow, true); !errors.Is(err, latex.ErrTooManyPages) || pdf != nil {
		t.Fatalf("expected overflow without a PDF, got %v", err)
	}
	const preamble = `\newcommand{\resumeSubHeadingListStart}{}
\newcommand{\resumeSubHeadingListEnd}{}
\newcommand{\resumeItemListStart}{}
\newcommand{\resumeItemListEnd}{}
\newcommand{\resumeProjectHeading}[2]{\par #1}
\newcommand{\resumeItem}[1]{\par #1}
\usepackage{hyperref}
\begin{document}`
	doc := strings.Replace(projectResume, `\begin{document}`, preamble, 1)
	section, _ := parseProjects(doc)
	section.entries = append(section.entries, section.entries[0], section.entries[1], section.entries[0])
	spaced, _, spacingErr := FitProjects(section.render(), true)
	if spacingErr != nil || strings.Count(spaced, `\vspace{4pt}`) != 4 {
		t.Fatalf("unexpected project spacing: %v %s", spacingErr, spaced)
	}
	again, _, repeatErr := FitProjects(spaced, true)
	if repeatErr != nil || again != spaced {
		t.Fatalf("spacing accumulated: %v", repeatErr)
	}
	doc = strings.Replace(doc, "Served HTTP requests.", strings.Repeat("Long evidence. ", 720), 1)
	if _, _, err := FitProjects(doc, false); !errors.Is(err, latex.ErrTooManyPages) {
		t.Fatalf("skip changed projects: %v", err)
	}
	fitted, pdf, err := FitProjects(doc, true)
	if err != nil || len(pdf) == 0 || strings.Contains(fitted, "Long evidence") || !strings.Contains(fitted, "Classified email") || !strings.Contains(fitted, "Verified paper") {
		t.Fatalf("unexpected fit: %v %s", err, fitted)
	}
	if _, err := latex.CompileOnePage(fitted); err != nil {
		t.Fatal(err)
	}
}
