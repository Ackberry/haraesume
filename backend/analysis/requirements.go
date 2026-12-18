package analysis

import (
	"regexp"
	"strings"
)

// Requirement carries priority across a heading and its following bullets.
type Requirement struct {
	Text   string
	Weight int
}

var (
	eligibility  = regexp.MustCompile(`(?i)\b(hours (a |per )?week|hours/week|weeks? (full.time|on.site)|work authori[sz]ation|visa sponsorship|compensation and benefits|equal opportunity|reasonable accommodation|privacy notice|e-verify|before (submitting|applying))\b`)
	headingSpace = strings.NewReplacer("’", "'", "‘", "'", "&", "and")
)

func headingWeight(text string) int {
	switch strings.Trim(headingSpace.Replace(strings.ToLower(text)), "# :\t") {
	case "what you'll do", "what you will do", "responsibilities", "key responsibilities", "your responsibilities", "the role", "what you'll work on":
		return 3
	case "required", "what you'll bring", "what you bring", "what we're looking for", "qualifications", "requirements", "required skills", "minimum qualifications", "required qualifications", "basic qualifications", "must have", "must-have":
		return 3
	case "preferred", "preferred qualifications", "nice to have", "preferred skills", "bonus points":
		return 1
	case "benefits", "compensation", "compensation and benefits", "what we offer", "perks", "privacy", "privacy and legal", "accessibility", "how to apply", "equal opportunity", "about us", "internship program":
		return -1
	}
	return 0
}

// Requirements keeps short free-form job descriptions usable. For full pages,
// explicit responsibility and qualification sections take priority over navigation.
func Requirements(job string) []Requirement {
	var sections, fallback []Requirement
	weight := 0
	primary := false
	for _, raw := range strings.Split(job, "\n") {
		line := strings.Join(strings.Fields(raw), " ")
		if line == "" {
			continue
		}
		if heading := headingWeight(line); heading != 0 {
			weight = heading
			primary = primary || heading == 3
			continue
		}
		lower := strings.ToLower(line)
		if eligibility.MatchString(line) || lower == "go to search" || lower == "skip to main content" {
			continue
		}
		priority := weight
		switch {
		case strings.HasPrefix(lower, "preferred "), strings.HasPrefix(lower, "preferred:"), strings.HasPrefix(lower, "nice to have:"):
			priority = 1
		case strings.HasPrefix(lower, "required "), strings.HasPrefix(lower, "required:"), strings.Contains(lower, "must have"), strings.Contains(lower, "must be proficient"):
			priority = 3
		}
		if priority < 0 {
			continue
		}
		requirement := Requirement{line, priority}
		if weight > 0 {
			sections = append(sections, requirement)
		}
		fallback = append(fallback, requirement)
	}
	if primary && len(sections) > 0 {
		return sections
	}
	return fallback
}

func RoleText(job string) string {
	var lines []string
	for _, r := range Requirements(job) {
		prefix := ""
		if r.Weight == 3 {
			prefix = "Required: "
		} else if r.Weight == 1 {
			prefix = "Preferred: "
		}
		if strings.HasPrefix(strings.ToLower(r.Text), strings.ToLower(prefix)) {
			prefix = ""
		}
		lines = append(lines, prefix+r.Text)
	}
	return strings.Join(lines, "\n")
}
