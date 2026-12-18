package llm

import (
	"net/http"
	"strings"
	"testing"
)

const projectResume = `\documentclass{article}
\begin{document}
\section{Education}
Original school
\section{Projects \& Open Source}
\resumeSubHeadingListStart
\resumeProjectHeading
{\textbf{Original} $|$ \emph{Python}}{}
\resumeItemListStart
\resumeItem{Classified email.}
\resumeItemListEnd
\resumeProjectHeading
{\href{https://example.org/server}{\textbf{\underline{Server}}} $|$ \emph{Go}}{}
\resumeItemListStart
\resumeItem{Served HTTP requests.}
\resumeItemListEnd
\resumeSubHeadingListEnd
\section{Publications}
\href{https://example.org/paper}{Verified paper}
\end{document}`

func TestRankProjects(t *testing.T) {
	pool := []ExtraProject{
		{Name: "Published", Link: "https://example.org/paper/", TechStack: "Go Redis Swift SwiftUI", Bullets: []string{"Duplicate."}},
		{Name: "Server mirror", Link: "https://example.org/server/", TechStack: "Swift, Go", Bullets: []string{"Duplicate."}},
		{Name: "Original", TechStack: "Swift", Bullets: []string{"Duplicate."}},
		{Name: "iOS App", TechStack: "Swift, SwiftUI", Bullets: []string{"Built a mobile client."}},
		{Name: "Queue", TechStack: "Go, Redis", Bullets: []string{"Processed asynchronous jobs."}},
		{Name: "Missing evidence", TechStack: "Go, Redis, Swift, SwiftUI"},
	}
	for _, tc := range []struct{ job, first, second string }{
		{"Required Go Redis", "Queue", "Server"},
		{"Required Swift SwiftUI\nPreferred Python", "iOS App", "Original"},
		{"Required Python\nPreferred Go Redis", "Original", "Queue"},
		{"Django", "Original", "Server"},
	} {
		t.Run(tc.job, func(t *testing.T) {
			result := selectProjects(projectResume, tc.job, pool)
			s, ok := parseProjects(result)
			if !ok || len(s.entries) != 2 || s.entries[0].name != tc.first || s.entries[1].name != tc.second {
				t.Fatalf("unexpected selection: %s", result)
			}
		})
	}
	if selectProjects(projectResume, "Go", nil) != projectResume {
		t.Error("skip changed projects")
	}
	if selectProjects("custom", "Go", pool) != "custom" {
		t.Error("modified unknown template")
	}
}

func TestVerifiedProjectsSurviveModelChanges(t *testing.T) {
	base := strings.Replace(projectResume, `Projects \& Open Source`, "Projects", 1)
	stubModelResponse(t, http.StatusOK, strings.ReplaceAll(base, "Original", "Fabricated")+"\n---CHANGES---\n- No skill changes.")
	got, err := OptimizeResume(base, "Required Go, Redis", []ExtraProject{{Name: "Cache & API", TechStack: "Redis", Link: "javascript:bad", Bullets: []string{`Reduced cost 15% for tenant_a. \input{bad}`}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Original school", "Verified paper", `Cache \& API`, `15\% for tenant\_a`, `\textbackslash{}input\{bad\}`} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "Fabricated") || strings.Contains(got, "javascript:") || strings.Contains(got, "Classified email") {
		t.Fatal(got)
	}
}

func TestRoleBulletPreservesClaims(t *testing.T) {
	p := ExtraProject{Name: "Board", Bullets: []string{"Created a report for staff.", `Built React dashboards for R&D at 25% load. \input{bad}`}}
	block, ok := renderForRole(p, jobTerms("React"))
	if !ok || !strings.Contains(block.source, `Built \textbf{React} dashboards for R\&D at 25\% load. \textbackslash{}input\{bad\}`) || strings.Index(block.source, "Built") > strings.Index(block.source, "Created") || p.Bullets[0] != "Created a report for staff." {
		t.Fatal(block.source)
	}
}
