package mcp

import (
	"fmt"
	"strconv"
	"strings"
)

// lineRange is the part of a source a read asks for: 1-based, inclusive.
// end 0 means "to the last line".
type lineRange struct {
	start, end int
}

// parseLineRange reads start_line/end_line, or offset/limit, from a read's
// arguments. It returns nil when none is given. start_line wins over offset,
// end_line over limit; offset is the 1-based first line and limit a count.
func parseLineRange(args map[string]any) (*lineRange, error) {
	start, hasStart, err := lineParam(args, "start_line")
	if err != nil {
		return nil, err
	}
	end, hasEnd, err := lineParam(args, "end_line")
	if err != nil {
		return nil, err
	}
	offset, hasOffset, err := lineParam(args, "offset")
	if err != nil {
		return nil, err
	}
	limit, hasLimit, err := lineParam(args, "limit")
	if err != nil {
		return nil, err
	}
	if !hasStart && !hasEnd && !hasOffset && !hasLimit {
		return nil, nil
	}
	if !hasStart {
		start = 1
		if hasOffset {
			start = offset
		}
	}
	if start < 1 {
		return nil, fmt.Errorf("start_line must be 1 or more (lines are numbered from 1), got %d", start)
	}
	if !hasEnd && hasLimit {
		if limit < 1 {
			return nil, fmt.Errorf("limit must be 1 or more, got %d", limit)
		}
		end = start + limit - 1
		hasEnd = true
	}
	if hasEnd && end < start {
		return nil, fmt.Errorf("end_line %d is before start_line %d", end, start)
	}
	return &lineRange{start: start, end: end}, nil
}

// lineParam takes a line number given as a JSON number or as a string.
func lineParam(args map[string]any, key string) (int, bool, error) {
	v, ok := args[key]
	if !ok || v == nil {
		return 0, false, nil
	}
	switch n := v.(type) {
	case float64:
		if n != float64(int(n)) {
			return 0, false, fmt.Errorf("%s must be a whole number, got %v", key, n)
		}
		return int(n), true, nil
	case int:
		return n, true, nil
	case int64:
		return int(n), true, nil
	case string:
		s := strings.TrimSpace(n)
		if s == "" {
			return 0, false, nil
		}
		i, err := strconv.Atoi(s)
		if err != nil {
			return 0, false, fmt.Errorf("%s must be a number, got %q", key, n)
		}
		return i, true, nil
	default:
		return 0, false, fmt.Errorf("%s must be a number, got %v", key, v)
	}
}

// sourceLines splits a source into lines without the CR of a CRLF and
// without the empty "line" after a final newline.
func sourceLines(src string) []string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.TrimSuffix(src, "\n")
	if src == "" {
		return nil
	}
	return strings.Split(src, "\n")
}

// render returns the range's lines, each prefixed by its line number, under a
// header "* lines 900–1035 of 1215". An end past the last line is clamped.
func (r *lineRange) render(src string) string {
	lines := sourceLines(src)
	total := len(lines)
	if r.start > total {
		return fmt.Sprintf("* start_line %d is past the end: the source has %d lines", r.start, total)
	}
	end := r.end
	if end == 0 || end > total {
		end = total
	}
	width := len(strconv.Itoa(end))
	var b strings.Builder
	fmt.Fprintf(&b, "* lines %d–%d of %d\n", r.start, end, total)
	for i := r.start; i <= end; i++ {
		fmt.Fprintf(&b, "%*d  %s\n", width, i, lines[i-1])
	}
	return b.String()
}
