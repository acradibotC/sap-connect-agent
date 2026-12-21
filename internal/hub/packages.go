package hub

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// Package is one development package found on a system.
type Package struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// maxPackages bounds one lookup; a narrower pattern finds the rest.
const maxPackages = 200

// SearchPackages lists the packages of a system whose names match pattern
// (SAP wildcards, e.g. Z*). It logs on like any other call and reads only
// repository names.
func (p *Pool) SearchPackages(ctx context.Context, s System, pattern string) (pkgs []Package, truncated bool, err error) {
	pattern = strings.ToUpper(strings.TrimSpace(pattern))
	if pattern == "" {
		pattern = "Z*"
	}
	if strings.ContainsAny(pattern, " \t\r\n") {
		return nil, false, errors.New("one pattern, without spaces")
	}
	res, err := p.Call(ctx, s, map[string]any{"action": "search", "target": pattern, "params": map[string]any{"type": "DEVC", "max": maxPackages}})
	if err != nil {
		return nil, false, err
	}
	text := resultText(res)
	if res.IsError {
		return nil, false, errors.New(text)
	}
	return parsePackages(text)
}

// parsePackages reads a search answer: a bare list, or a list wrapped with a
// truncation note.
func parsePackages(text string) (pkgs []Package, truncated bool, err error) {
	type hit struct {
		Type        string `json:"Type"`
		Name        string `json:"Name"`
		Description string `json:"Description"`
	}
	var hits []hit
	if t := strings.TrimSpace(text); t != "null" && json.Unmarshal([]byte(t), &hits) != nil {
		var wrapped struct {
			Results   []hit  `json:"results"`
			Truncated string `json:"truncated"`
		}
		if err := json.Unmarshal([]byte(t), &wrapped); err != nil {
			return nil, false, errors.New("the system's answer could not be read")
		}
		hits, truncated = wrapped.Results, wrapped.Truncated != ""
	}
	for _, h := range hits {
		if strings.HasPrefix(h.Type, "DEVC") && h.Name != "" {
			pkgs = append(pkgs, Package{Name: h.Name, Description: h.Description})
		}
	}
	return pkgs, truncated, nil
}
