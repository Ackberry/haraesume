package llm

import (
	"slices"
	"testing"
)

// Synthetic fixture modeled on the Terafab module infrastructure posting.
// The surrounding page deliberately shares vocabulary with unrelated projects.
const moduleRole = `What You’ll Do
Ship full-stack web applications for factory operations.
Develop backend APIs with Go and Python.
Build frontend features with React and TypeScript.
Bring LLM integrations and intelligent automation into production.
What You’ll Bring
Programming skills in Go, Python, Java, C++ or TypeScript.
Experience with APIs and databases.`

const modulePage = `Home
Go to search
Internship, Module Infrastructure
What to Expect
Plan for a minimum of twelve weeks before and after enrollment, 40 hours per week.
` + moduleRole + `
Compensation and Benefits
Flexible spending accounts. Connect with a planner before enrollment.
Accessibility
Request help with a screen reader.
Privacy
Protecting accounts is our top priority.`

var modulePool = []ExtraProject{
	{Name: "Playback", TechStack: "Python", Bullets: []string{"Connect accounts before and after each screen request."}},
	{Name: "Planner", TechStack: "TypeScript", Bullets: []string{"Search accounts per request before enrollment."}},
	{Name: "Workflow", TechStack: "Go, LangGraph, PostgreSQL", Bullets: []string{"Deployed a multi-tenant service for 30 users."}},
	{Name: "Console", TechStack: "React, TypeScript, Express", Bullets: []string{"Built an operations dashboard for dispatchers."}},
	{Name: "Recorder", TechStack: "Python", Bullets: []string{"Recorded sound on a microphone."}},
}

func evaluateModuleRole(t *testing.T, job string) []string {
	t.Helper()
	selected, ok := parseProjects(selectProjects(projectResume, job, modulePool))
	if !ok || len(selected.entries) != 2 {
		t.Fatal("expected two project slots")
	}
	var names []string
	for _, p := range selected.entries {
		p.rank(jobTerms(job))
		t.Logf("%s scored %d on %v", p.name, p.score, p.matches)
		names = append(names, p.name)
	}
	return names
}

func TestTeslaModuleInfrastructure(t *testing.T) {
	full := evaluateModuleRole(t, modulePage)
	core := evaluateModuleRole(t, moduleRole)
	t.Logf("full posting %v, responsibilities and qualifications %v", full, core)
	if !slices.Equal(full, core) || full[0] == full[1] {
		t.Fatal("navigation, scheduling and benefits must not change selection")
	}
}

func TestComplementaryEvidence(t *testing.T) {
	names := evaluateModuleRole(t, modulePage)
	if !slices.Contains(names, "Workflow") || !slices.Contains(names, "Console") {
		t.Fatal(names)
	}
	pool := []ExtraProject{
		{Name: "Cache", TechStack: "Go, Redis", Bullets: []string{"Cached values."}},
		{Name: "Replica", TechStack: "Go, Redis", Bullets: []string{"Copied values."}},
		{Name: "UI", TechStack: "React", Bullets: []string{"Displayed a chart."}},
	}
	got, _ := parseProjects(selectProjects(projectResume, "Go Redis React", pool))
	if got.entries[0].name != "Cache" || got.entries[1].name != "UI" {
		t.Fatal(got)
	}
}

func TestLongProjectListKeepsNewCoverage(t *testing.T) {
	var pool []projectBlock
	for _, key := range []string{"a", "b", "c", "d", "e", "f", "g", "a"} {
		pool = append(pool, projectBlock{score: 1, evidence: map[string]int{key: 1}})
	}
	if got := len(complementary(pool, 8)); got != 7 {
		t.Fatalf("got %d entries", got)
	}
}
