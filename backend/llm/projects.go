package llm

import (
	"net/url"
	"regexp"
	"sort"
	"strings"

	"backend/latex"
)

type projectBlock struct {
	name, link, source string
	score              int
	matches            []string
}

type projectSection struct {
	before, after string
	entries       []projectBlock
}

var (
	headingRE = regexp.MustCompile(`(?m)^[ \t]*\\resumeProjectHeading\b`)
	linkRE    = regexp.MustCompile(`\\href\{([^{}]+)\}`)
	termRE    = regexp.MustCompile(`(?i)[a-z0-9]+(?:[./-][a-z0-9]+)*(?:\+\+|#)?`)
)

func projectTitle(title string) bool {
	title = strings.ReplaceAll(latex.NormalizeSectionName(title), `\&`, "&")
	return title == "projects" || title == "projects & open source" || title == "projects and open source"
}

// Only split complete project lists. Preserve unfamiliar templates verbatim.
func parseProjects(doc string) (projectSection, bool) {
	for _, s := range latex.ParseSections(doc) {
		if !projectTitle(s.Title) {
			continue
		}
		starts := headingRE.FindAllStringIndex(s.Content, -1)
		end := strings.LastIndex(s.Content, `\resumeSubHeadingListEnd`)
		if len(starts) == 0 || end < starts[len(starts)-1][1] {
			break
		}
		section := projectSection{before: doc[:s.Start+starts[0][0]], after: doc[s.Start+end:]}
		for i, pos := range starts {
			stop := end
			if i+1 < len(starts) {
				stop = starts[i+1][0]
			}
			raw := s.Content[pos[0]:stop]
			heading, rest, ok := strings.Cut(raw, `\resumeItemListStart`)
			if !ok || !strings.Contains(rest, `\resumeItemListEnd`) {
				return projectSection{}, false
			}
			title, _, _ := strings.Cut(heading, "$|$")
			entry := projectBlock{source: raw}
			if link := linkRE.FindStringSubmatch(title); link != nil {
				entry.link = strings.ReplaceAll(link[1], `\%`, "%")
			}
			titleParts := strings.Split(linkRE.ReplaceAllString(title, ""), `\&`)
			for i, part := range titleParts {
				titleParts[i] = latex.ToPlainText(part)
				if strings.HasPrefix(part, " ") {
					titleParts[i] = " " + titleParts[i]
				}
				if strings.HasSuffix(part, " ") {
					titleParts[i] += " "
				}
			}
			entry.name = strings.Join(strings.Fields(strings.Join(titleParts, "&")), " ")
			entry.name = strings.ReplaceAll(entry.name, " -- ", " – ")
			if entry.name == "" {
				return projectSection{}, false
			}
			section.entries = append(section.entries, entry)
		}
		return section, true
	}
	return projectSection{}, false
}

func (s projectSection) render() string {
	var b strings.Builder
	b.WriteString(s.before)
	for _, p := range s.entries {
		b.WriteString(p.source)
	}
	b.WriteString(s.after)
	return b.String()
}

func renderProject(p ExtraProject) (projectBlock, bool) {
	clean := func(text string) string { return strings.Join(strings.Fields(text), " ") }
	entry := projectBlock{name: clean(p.Name)}
	if entry.name == "" {
		return entry, false
	}
	title := latex.EscapeLatex(entry.name)
	if u, err := url.Parse(strings.TrimSpace(p.Link)); err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") {
		entry.link = u.String()
		title = `\href{` + latex.EscapeLatex(entry.link) + `}{\underline{` + title + `}}`
	}
	heading := `\textbf{` + title + `}`
	if tech := clean(p.TechStack); tech != "" {
		heading += ` $|$ \emph{` + latex.EscapeLatex(tech) + `}`
	}
	var bullets []string
	for _, bullet := range p.Bullets {
		if text := clean(bullet); text != "" {
			bullets = append(bullets, `            \resumeItem{`+latex.EscapeLatex(text)+`}`)
		}
	}
	if len(bullets) == 0 {
		return entry, false
	}
	entry.source = `      \resumeProjectHeading
          {` + heading + `}{}
          \resumeItemListStart
` + strings.Join(bullets, "\n") + "\n" + `          \resumeItemListEnd
` + "\n"
	return entry, true
}

func projectKey(name string) string {
	return strings.Join(termRE.FindAllString(strings.ToLower(name), -1), " ")
}

func jobTerms(job string) map[string]int {
	weights := map[string]int{}
	for _, line := range strings.Split(strings.ToLower(job), "\n") {
		weight := 1
		if latex.ContainsAny(line, []string{"must", "required", "minimum"}) {
			weight = 3
		}
		for _, term := range termRE.FindAllString(line, -1) {
			switch term {
			case "the", "and", "for", "with", "from", "our", "your", "you", "this", "that", "have", "are", "will", "using",
				"experience", "required", "must", "minimum", "skills", "work", "team", "build", "built", "added", "develop",
				"development", "software", "engineer", "engineering", "years", "strong", "tools", "data", "systems",
				"support", "services", "design", "knowledge", "ability", "proficiency", "preferred", "including", "into",
				"across", "through", "their", "new", "use", "based", "such", "can", "other", "all", "one", "more", "than", "well", "also", "who":
				continue
			}
			if len(term) >= 3 || term == "go" || term == "ai" || term == "ml" || term == "ui" {
				weights[term] = max(weights[term], weight)
			}
		}
	}
	return weights
}

func (p *projectBlock) rank(weights map[string]int) {
	text := latex.ToPlainText(linkRE.ReplaceAllString(p.source, ""))
	seen := map[string]bool{}
	for _, term := range termRE.FindAllString(text, -1) {
		word := strings.ToLower(term)
		if weights[word] > 0 && !seen[word] {
			p.score += weights[word]
			p.matches = append(p.matches, term)
			seen[word] = true
		}
	}
}

func selectProjects(doc, job string, library []ExtraProject) string {
	s, ok := parseProjects(doc)
	if !ok || len(library) == 0 {
		return doc
	}
	limit := len(s.entries)
	weights := jobTerms(job)
	candidates := s.entries
	for _, p := range library {
		if entry, valid := renderProject(p); valid {
			candidates = append(candidates, entry)
		}
	}
	names, links, published := map[string]bool{}, map[string]bool{}, map[string]bool{}
	// A publication can also be present in the project library.
	for _, match := range linkRE.FindAllStringSubmatch(latex.GetSectionContent(doc, "publications"), -1) {
		published[strings.TrimSuffix(strings.ToLower(match[1]), "/")] = true
	}
	var ranked []projectBlock
	for i, entry := range candidates {
		name := projectKey(entry.name)
		link := strings.TrimSuffix(strings.ToLower(entry.link), "/")
		if names[name] || (link != "" && (links[link] || (i >= limit && published[link]))) {
			continue
		}
		names[name], links[link] = true, true
		entry.rank(weights)
		ranked = append(ranked, entry)
	}
	// Original entries win ties, so a swap requires stronger evidence.
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].score > ranked[j].score })
	s.entries = ranked[:min(limit, len(ranked))]
	return s.render()
}
