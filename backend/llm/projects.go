package llm

import (
	"net/url"
	"regexp"
	"sort"
	"strings"

	"backend/analysis"
	"backend/latex"
)

type projectBlock struct {
	name, link, source string
	score              int
	matches            []string
	evidence           map[string]int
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

func renderForRole(p ExtraProject, weights map[string]int) (projectBlock, bool) {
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
	scores := map[string]int{}
	for _, bullet := range p.Bullets {
		if text := clean(bullet); text != "" {
			formatted, score := projectBullet(text, weights)
			scores[formatted] = score
			bullets = append(bullets, formatted)
		}
	}
	if len(bullets) == 0 {
		return entry, false
	}
	sort.SliceStable(bullets, func(i, j int) bool { return scores[bullets[i]] > scores[bullets[j]] })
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

// Directional evidence: PostgreSQL supports a database requirement, but
// generic database experience cannot establish experience with PostgreSQL.
var capability = map[string]string{
	"postgresql": "databases", "mysql": "databases", "sqlite": "databases", "redis": "databases", "mongodb": "databases", "firestore": "databases", "sql": "databases", "pgvector": "databases",
	"rest": "apis", "restful": "apis", "graphql": "apis", "grpc": "apis", "endpoints": "apis",
	"langchain": "llm", "langgraph": "llm", "rag": "llm", "gemini": "llm", "openai": "llm",
	"react": "frontend", "next.js": "frontend", "vue": "frontend", "angular": "frontend",
	"service": "backend", "services": "backend", "fastapi": "backend", "flask": "backend", "django": "backend", "express.js": "backend", "node.js": "backend",
	"deployed": "production", "multi-tenant": "production", "launched": "production",
	"automated": "automation", "automate": "automation", "playwright": "automation",
	"e2e": "testing", "tests": "testing", "tested": "testing", "pytest": "testing",
	"operational": "operations",
}
var aliases = map[string]string{
	"api": "apis", "database": "databases", "llms": "llm", "golang": "go", "react.js": "react", "reactjs": "react", "nextjs": "next.js", "express": "express.js", "postgres": "postgresql", "queue": "queues", "k8s": "kubernetes", "test": "testing", "front-end": "frontend", "back-end": "backend",
}

func canonical(term string) string {
	word := strings.ToLower(term)
	if alias := aliases[word]; alias != "" {
		return alias
	}
	return word
}

var technicalTerms = func() map[string]bool {
	m := map[string]bool{}
	for name, group := range capability {
		m[name] = true
		m[group] = true
	}
	for _, word := range strings.Fields("go python java javascript typescript c++ c# swift swiftui rust kotlin scala bash linux http queues kubernetes docker aws gcp azure kafka terraform concurrency storage embeddings ai ml mcp debugging documentation") {
		m[word] = true
	}
	return m
}()

func tokens(text string) []string {
	return termRE.FindAllString(strings.ReplaceAll(text, "/", " "), -1)
}

func jobTerms(job string) map[string]int {
	weights := map[string]int{}
	for _, r := range analysis.Requirements(job) {
		for _, term := range tokens(r.Text) {
			word := canonical(term)
			weights[word] = max(weights[word], r.Weight, 1)
		}
	}
	return weights
}

func (p *projectBlock) rank(weights map[string]int) {
	p.score, p.matches, p.evidence = 0, nil, map[string]int{}
	heading, body, _ := strings.Cut(p.source, `\resumeItemListStart`)
	_, stack, _ := strings.Cut(heading, "$|$")
	// Accept new technology names from structured stacks. Limit free prose
	// to technical signals so shared filler words cannot displace evidence.
	for i, part := range []string{stack, body} {
		text := latex.ToPlainText(strings.ReplaceAll(linkRE.ReplaceAllString(part, ""), `\%`, " percent "))
		for _, term := range tokens(text) {
			word := canonical(term)
			if !technicalTerms[word] && (i == 1 || strings.Contains(" web and for with the open source cloud tools language development applications ", " "+word+" ")) {
				continue
			}
			matched := false
			for _, key := range []string{word, capability[word]} {
				if w := weights[key]; w > 0 && p.evidence[key] == 0 {
					p.evidence[key] = w
					p.score += w
					matched = true
				}
			}
			if matched {
				p.matches = append(p.matches, term)
			}
		}
	}
}

// Reward new coverage while retaining the value of repeated core skills.
// Scan in source order so original projects win ties.
func complementary(pool []projectBlock, limit int) []projectBlock {
	var result []projectBlock
	covered := map[string]bool{}
	for len(pool) > 0 && len(result) < limit {
		best, high := 0, -1
		for i, p := range pool {
			score := p.score
			for key, w := range p.evidence {
				if !covered[key] {
					score += 2 * w
				}
			}
			if score > high {
				best, high = i, score
			}
		}
		// Beyond six entries, spend more space only on new role coverage.
		if len(result) >= 6 && len(covered) > 0 && high == pool[best].score {
			break
		}
		result = append(result, pool[best])
		for key := range pool[best].evidence {
			covered[key] = true
		}
		pool = append(pool[:best], pool[best+1:]...)
	}
	return result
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
		if entry, valid := renderForRole(p, weights); valid {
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
	s.entries = complementary(ranked, limit)
	return s.render()
}

// Preserve complete claims and escape every fragment, including emphasized text.
// Prefer role evidence, falling back to the object of a common action verb.
var actionObject = regexp.MustCompile(`(?i)^(?:built|created|developed|implemented|added|integrated|automated|deployed|fixed) (?:an? |the )?(.+?) (?:that|with|to|for|by|on|from|and|in) `)

func projectBullet(text string, weights map[string]int) (string, int) {
	best, start, end, score := 0, 0, 0, 0
	seen := map[string]bool{}
	for _, span := range termRE.FindAllStringIndex(text, -1) {
		word := canonical(text[span[0]:span[1]])
		if !technicalTerms[word] || seen[word] {
			continue
		}
		seen[word] = true
		relevance := weights[word] + weights[capability[word]]
		score += relevance
		if relevance > best {
			best, start, end = relevance, span[0], span[1]
		}
	}
	if len(weights) > 0 && (best == 0 || start == 0 || canonical(text[start:end]) == "tests") {
		if m := actionObject.FindStringSubmatchIndex(text); m != nil && m[3]-m[2] <= 45 {
			start, end = m[2], m[3]
		}
	}
	rendered := latex.EscapeLatex(text)
	if end > start {
		rendered = latex.EscapeLatex(text[:start]) + `\textbf{` + latex.EscapeLatex(text[start:end]) + `}` + latex.EscapeLatex(text[end:])
	}
	return `            \resumeItem{` + rendered + `}`, score
}
