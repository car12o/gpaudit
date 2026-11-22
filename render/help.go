package render

import "strings"

// usageHeadings are the section headings of cobra's usage template.
var usageHeadings = []string{
	"Usage:", "Aliases:", "Examples:", "Available Commands:", "Additional Commands:",
	"Global Flags:", "Flags:", "Additional help topics:",
}

// UsageTemplate returns the cobra usage template base with its section
// headings styled. The replacer matches leftmost first, so "Global Flags:"
// is styled whole rather than as "Flags:".
func UsageTemplate(base string) string {
	const pairSize = 2 // strings.NewReplacer takes an old and a new string for each replacement
	pairs := make([]string, 0, pairSize*len(usageHeadings))
	for _, h := range usageHeadings {
		pairs = append(pairs, h, Heading.Render(h))
	}
	return strings.NewReplacer(pairs...).Replace(base)
}
