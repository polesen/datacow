package dataset

import (
	"strings"

	"github.com/polesen/datacow/internal/core/config"
)

// effectiveDescription returns the authored description for cd when it is
// non-empty after trimming, and otherwise the description declared in the
// SQL preamble. The catalog comment is the caller's fallback: it applies
// only when this returns empty.
func effectiveDescription(cd config.DatasetConfig) string {
	if desc := strings.TrimSpace(cd.Description); desc != "" {
		return desc
	}
	return preambleDescription(cd.SQL)
}

// preambleDescription extracts a description from the leading comment lines
// of sql. It scans lines until the first non-blank, non-comment line,
// skipping blank lines and comments that are not part of the description.
// A description line is a -- comment whose text, trimmed and matched
// case-insensitively, starts with "description:". The text after the colon
// is one segment; segments join with a single space. Block comments are not
// supported. The SQL text itself is never modified.
func preambleDescription(sql string) string {
	const prefix = "description:"
	var segments []string
	for _, line := range strings.Split(sql, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if !strings.HasPrefix(trimmed, "--") {
			break
		}
		text := strings.TrimSpace(trimmed[len("--"):])
		if len(text) < len(prefix) || !strings.EqualFold(text[:len(prefix)], prefix) {
			continue
		}
		if segment := strings.TrimSpace(text[len(prefix):]); segment != "" {
			segments = append(segments, segment)
		}
	}
	return strings.Join(segments, " ")
}
