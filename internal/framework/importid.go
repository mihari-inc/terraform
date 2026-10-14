package framework

import (
	"fmt"
	"strings"
)

// SplitImportID splits a composite import ID ("<page_id>/<component_id>")
// into exactly n non-empty parts. format documents the expected shape in the
// error, e.g. "<status_page_id>/<component_id>".
func SplitImportID(id string, n int, format string) ([]string, error) {
	parts := strings.Split(strings.TrimSpace(id), "/")
	if len(parts) != n {
		return nil, fmt.Errorf("expected an import ID of the form %s, got %q", format, id)
	}
	for _, p := range parts {
		if strings.TrimSpace(p) == "" {
			return nil, fmt.Errorf("expected an import ID of the form %s, got %q", format, id)
		}
	}
	return parts, nil
}
