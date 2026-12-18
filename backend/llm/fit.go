package llm

import (
	"errors"
	"regexp"
	"strings"

	"backend/latex"
)

var bulletStart = regexp.MustCompile(`(?m)^[ \t]*\\resumeItem\{`)

// reduceProjects discards trailing bullets from the lowest ranked projects first.
// Keep one bullet per entry before removing entire projects from the bottom.
func (s projectSection) reduceProjects(cuts int) string {
	entries := append([]projectBlock(nil), s.entries...)
	for i := len(entries) - 1; i >= 0 && cuts > 0; i-- {
		source := entries[i].source
		bullets := bulletStart.FindAllStringIndex(source, -1)
		end := strings.LastIndex(source, `\resumeItemListEnd`)
		if len(bullets) < 2 || end < bullets[len(bullets)-1][1] {
			continue
		}
		n := min(cuts, len(bullets)-1)
		entries[i].source = source[:bullets[len(bullets)-n][0]] + source[end:]
		cuts -= n
	}
	s.entries = entries[:max(1, len(entries)-cuts)]
	return s.render()
}

// FitProjects searches for the fewest cuts that yield a verified single page.
// Only shorten a ranked list. Skip and unrecognized templates retain their content.
func FitProjects(doc string, ranked bool) (string, []byte, error) {
	fitted, pdf, err := latex.FitSinglePage(doc)
	if !ranked || !errors.Is(err, latex.ErrTooManyPages) {
		return fitted, pdf, err
	}
	section, ok := parseProjects(doc)
	if !ok {
		return "", nil, err
	}
	high := len(section.entries) - 1
	for _, entry := range section.entries {
		high += max(0, len(bulletStart.FindAllStringIndex(entry.source, -1))-1)
	}
	low := 1
	for low <= high {
		mid := low + (high-low)/2
		candidate, result, compileErr := latex.FitSinglePage(section.reduceProjects(mid))
		if errors.Is(compileErr, latex.ErrTooManyPages) {
			low = mid + 1
		} else if compileErr != nil {
			return "", nil, compileErr
		} else {
			fitted, pdf = candidate, result
			high = mid - 1
		}
	}
	if pdf == nil {
		return "", nil, latex.ErrTooManyPages
	}
	return fitted, pdf, nil
}
