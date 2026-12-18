package llm

import (
	"strings"
	"testing"
)

func TestSummarizeFinalProjects(t *testing.T) {
	const job = "Required Go, Redis, queues"
	library := []ExtraProject{{Name: "Cache & API", TechStack: "Go, Redis", Bullets: []string{"Served requests.", "Managed queues."}}}
	selected := selectProjects(projectResume, job, library)
	section, ok := parseProjects(selected)
	if !ok {
		t.Fatal("missing projects")
	}
	summary := SummarizeChanges(projectResume, selected, selected, job)
	for _, line := range []string{"Added Cache & API for Go, Redis, queues.", "Removed lower-ranked entries including Original.", "Retained Server."} {
		if !strings.Contains(summary, line) {
			t.Errorf("expected %q in %s", line, summary)
		}
	}
	fitted := section.reduceProjects(2)
	summary = SummarizeChanges(projectResume, selected, fitted, job)
	if !strings.Contains(summary, "Removed Server to fit one page.") ||
		!strings.Contains(summary, "Trimmed secondary bullets from Cache & API to fit one page.") ||
		!strings.Contains(summary, "queues") || strings.Contains(summary, "Retained") {
		t.Fatalf("wrong page-fit summary: %s", summary)
	}
}

func TestSummaryExcludesDroppedCandidate(t *testing.T) {
	library := []ExtraProject{{Name: "Notebook", TechStack: "Swift", Bullets: []string{"Edited notes."}}}
	const job = "Required Go HTTP Swift"
	selected := selectProjects(projectResume, job, library)
	section, ok := parseProjects(selected)
	if !ok || !strings.Contains(selected, "Notebook") {
		t.Fatal("missing candidate")
	}
	summary := SummarizeChanges(projectResume, selected, section.reduceProjects(1), job)
	if strings.Contains(summary, "Added Notebook") || !strings.Contains(summary, "Retained Server.") {
		t.Fatal(summary)
	}
}

func TestSummaryIgnoresWhitespaceAndModelCommentary(t *testing.T) {
	original := `\section{Technical Skills}
Go, Python

\end{document}`
	final := strings.Replace(original, "\n\n", "\n", 1)
	if got := SummarizeChanges(original, final, final, "Go"); got != "- No content changes." {
		t.Fatal(got)
	}
	changed := strings.Replace(final, "Go, Python", "Python, Go", 1)
	if got := SummarizeChanges(original, changed, changed, "Python"); got != "- Updated Technical Skills." {
		t.Fatal(got)
	}
}
