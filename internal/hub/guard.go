package hub

import (
	"encoding/json"
	"io"
	"path/filepath"
	"regexp"
	"strings"
)

// GuardDecision checks a PreToolUse hook input and, for a tool call that
// would change the hub's own files, returns the reason to refuse it. It is a
// speed bump against an agent widening its own permissions, not a boundary:
// the agent runs as the user.
func GuardDecision(r io.Reader) (deny bool, reason string) {
	var in struct {
		ToolName  string         `json:"tool_name"`
		ToolInput map[string]any `json:"tool_input"`
	}
	if json.NewDecoder(r).Decode(&in) != nil {
		return false, ""
	}
	const msg = "SAP connections are changed by the user on the management page (sap_manage), not by an agent"
	dir, err := Dir()
	if err != nil {
		return false, ""
	}
	for _, k := range []string{"file_path", "notebook_path", "path"} {
		if p, _ := in.ToolInput[k].(string); p != "" && within(p, dir) && !strings.EqualFold(in.ToolName, "Read") {
			return true, msg
		}
	}
	if cmd, _ := in.ToolInput["command"].(string); cmd != "" && mentionsHubFile(cmd) && writesFiles.MatchString(cmd) {
		return true, msg
	}
	return false, ""
}

// writesFiles matches shell writes, file commands, and the write calls of the
// usual interpreters. Starting node or python is not a write by itself, so a
// read-only one-liner passes.
var writesFiles = regexp.MustCompile(`(?i)(>|\b(set-content|add-content|out-file|new-item|move-item|copy-item|remove-item|rename-item|del|erase|rm|mv|cp|tee|sed\s+-i|copy|move|ren|writefile\w*|appendfile\w*|createwritestream|renamesync|unlinksync|rmsync|copyfile\w*|write_text|write_bytes|shutil|writealltext|writealllines)\b|os\.(remove|rename|replace)|file\.(write|move|copy|delete)|open\([^)]*['"][wax+]+['"])`)

func mentionsHubFile(cmd string) bool {
	c := strings.ToLower(strings.ReplaceAll(cmd, `\`, "/"))
	if strings.Contains(c, RegistryFileName) || strings.Contains(c, "sap-status.json") || strings.Contains(c, "hub-ui.json") {
		return true
	}
	if dir, err := Dir(); err == nil {
		return strings.Contains(c, strings.ToLower(filepath.ToSlash(dir)))
	}
	return false
}
