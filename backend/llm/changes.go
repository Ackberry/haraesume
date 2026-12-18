package llm

import (
	"strings"

	"backend/latex"
)

// SummarizeChanges compares source documents after fitting. Model commentary
// cannot describe which selected projects survived the page limit.
func SummarizeChanges(original, selected, final, job string) string {
	var lines []string
	before, hadProjects := parseProjects(original)
	ranked, wasRanked := parseProjects(selected)
	after, hasProjects := parseProjects(final)
	if hadProjects && wasRanked && hasProjects {
		lines = projectChanges(before, ranked, after, jobTerms(job))
	}
	skills := func(doc string) string {
		text := latex.ToPlainText(latex.GetSectionContent(doc, "technical skills"))
		return strings.Join(strings.Fields(text), " ")
	}
	if skills(original) != skills(final) {
		lines = append(lines, "Updated Technical Skills.")
	}
	if strings.Contains(final, "% haraesume: auto-fit single page") && !strings.Contains(original, "% haraesume: auto-fit single page") {
		lines = append(lines, "Tightened formatting to fit one page.")
	}
	if len(lines) == 0 {
		return "- No content changes."
	}
	return "- " + strings.Join(lines, "\n- ")
}

func projectChanges(before, ranked, after projectSection, weights map[string]int) []string {
	original := map[string]bool{}
	chosen := map[string]projectBlock{}
	present := map[string]bool{}
	for _, entry := range before.entries {
		original[projectKey(entry.name)] = true
	}
	for _, entry := range ranked.entries {
		chosen[projectKey(entry.name)] = entry
	}
	var lines, kept, removed, trimmed, dropped []string
	for _, entry := range after.entries {
		key := projectKey(entry.name)
		present[key] = true
		if original[key] {
			kept = append(kept, entry.name)
		} else {
			entry.rank(weights)
			line := "Added " + entry.name
			if len(entry.matches) > 0 {
				line += " for " + strings.Join(entry.matches[:min(3, len(entry.matches))], ", ")
			}
			lines = append(lines, line+".")
		}
		if len(bulletStart.FindAllStringIndex(entry.source, -1)) < len(bulletStart.FindAllStringIndex(chosen[key].source, -1)) {
			trimmed = append(trimmed, entry.name)
		}
	}
	for _, entry := range before.entries {
		key := projectKey(entry.name)
		if present[key] {
			continue
		}
		if _, ok := chosen[key]; ok {
			dropped = append(dropped, entry.name)
		} else {
			removed = append(removed, entry.name)
		}
	}
	if len(removed) > 0 {
		lines = append(lines, "Removed lower-ranked entries including "+strings.Join(removed, ", ")+".")
	}
	if len(dropped) > 0 {
		lines = append(lines, "Removed "+strings.Join(dropped, ", ")+" to fit one page.")
	}
	if len(trimmed) > 0 {
		lines = append(lines, "Trimmed secondary bullets from "+strings.Join(trimmed, ", ")+" to fit one page.")
	}
	if len(kept) > 0 {
		lines = append(lines, "Retained "+strings.Join(kept, ", ")+".")
	}
	return lines
}
