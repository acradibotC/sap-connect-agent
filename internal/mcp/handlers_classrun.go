package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
)

// classrunMaxOutput caps the console text handed back.
const classrunMaxOutput = 200_000

// handleRunClass runs a class's IF_OO_ADT_CLASSRUN~MAIN, as F9 in ADT does,
// and answers its console output.
func (s *Server) handleRunClass(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return s.longCall(ctx, request, "classrun", s.runClass)
}

func (s *Server) runClass(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := request.GetArguments()
	name, _ := args["class"].(string)
	if name == "" {
		name, _ = args["name"].(string)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return newToolResultError(`class is required: SAP(action="analyze", params={"type": "classrun", "class": "ZCL_..."})`), nil
	}
	start := time.Now()
	out, err := s.adtClient.RunClass(ctx, name)
	if err != nil {
		return newToolResultError(fmt.Sprintf("classrun %s failed: %v", strings.ToUpper(name), err)), nil
	}
	took := time.Since(start).Round(time.Millisecond)
	if strings.TrimSpace(out) == "" {
		return mcp.NewToolResultText(fmt.Sprintf("Ran %s in %s; it wrote nothing to the console.", strings.ToUpper(name), took)), nil
	}
	cut := ""
	if len(out) > classrunMaxOutput {
		out, cut = out[:classrunMaxOutput], fmt.Sprintf("\n… cut at %d characters.", classrunMaxOutput)
	}
	return mcp.NewToolResultText(fmt.Sprintf("Ran %s in %s. Console:\n%s%s", strings.ToUpper(name), took, out, cut)), nil
}
