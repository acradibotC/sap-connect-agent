package mcp

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/acradibotC/sap-connect-agent/pkg/adt"
)

// handleSmartForm uploads a Smart Form from a local XML file, generates it
// and, with pdf_file, runs it with sample data and writes the PDF: the SAP
// GUI steps of the Smart Form builder in one call over ADT. The files are
// read and written here, so their content never passes through the model.
func (s *Server) handleSmartForm(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return s.longCall(ctx, request, "smartform", s.smartForm)
}

func (s *Server) smartForm(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := request.GetArguments()
	form := getStringParam(args, "form")
	xmlFile := getStringParam(args, "xml_file")
	dataFile := getStringParam(args, "data_file")
	pdfFile := getStringParam(args, "pdf_file")
	if form == "" {
		return newToolResultError(`form is required: SAP(action="system", params={"type": "smartform", "form": "ZSF_X", "xml_file": "...", "pdf_file": "..."})`), nil
	}
	if exportFile := getStringParam(args, "export_file"); exportFile != "" {
		if del, _ := args["delete"].(bool); del || xmlFile != "" || pdfFile != "" || dataFile != "" {
			return newToolResultError("export_file is asked alone, without xml_file, data_file, pdf_file or delete"), nil
		}
		return s.exportSmartForm(ctx, form, exportFile)
	}
	if del, _ := args["delete"].(bool); del {
		if xmlFile != "" || pdfFile != "" || dataFile != "" {
			return newToolResultError("delete is asked alone, without xml_file, data_file or pdf_file"), nil
		}
		res, err := s.adtClient.DeploySmartForm(ctx, adt.SmartFormOptions{Form: form, Package: getStringParam(args, "package"), Delete: true})
		if err != nil {
			return newToolResultError(err.Error()), nil
		}
		if !res.Deleted || !res.OK() {
			return newToolResultError(strings.Join(append(res.Errors, res.Warnings...), "\n")), nil
		}
		return mcp.NewToolResultText("Smart Form " + strings.ToUpper(form) + " deleted, with its generated function module."), nil
	}
	if xmlFile == "" && pdfFile == "" {
		return newToolResultError("give xml_file (upload and generate), pdf_file (run and write the PDF), or both"), nil
	}
	if dataFile != "" && pdfFile == "" {
		return newToolResultError("data_file is used only for a run: give pdf_file too"), nil
	}
	opts := adt.SmartFormOptions{
		Form:    form,
		Package: getStringParam(args, "package"),
		Dest:    getStringParam(args, "dest"),
		WantPDF: pdfFile != "",
	}
	// Refused before a file is read.
	if err := s.adtClient.CheckSmartForm(xmlFile != "", opts.Package); err != nil {
		return newToolResultError(err.Error()), nil
	}
	var err error
	if xmlFile != "" {
		if opts.XML, err = os.ReadFile(xmlFile); err != nil {
			return newToolResultError("reading xml_file: " + err.Error()), nil
		}
	}
	if dataFile != "" {
		if opts.Data, err = os.ReadFile(dataFile); err != nil {
			return newToolResultError("reading data_file: " + err.Error()), nil
		}
	}

	res, err := s.adtClient.DeploySmartForm(ctx, opts)
	if err != nil {
		text := err.Error()
		if res != nil && len(res.Warnings) > 0 {
			text += "\nCleanup: " + strings.Join(res.Warnings, "; ")
		}
		return newToolResultError(text), nil
	}

	var sb strings.Builder
	name := strings.ToUpper(strings.TrimSpace(form))
	if xmlFile != "" && res.Stored {
		if res.FunctionModule != "" {
			fmt.Fprintf(&sb, "Smart Form %s stored and generated: %s.\n", name, res.FunctionModule)
		} else {
			fmt.Fprintf(&sb, "Smart Form %s stored, not generated.\n", name)
		}
	}
	if pdfFile != "" && len(res.PDF) > 0 {
		if werr := os.WriteFile(pdfFile, res.PDF, 0o644); werr != nil {
			fmt.Fprintf(&sb, "The PDF (%d bytes) could not be written to %s: %v\n", len(res.PDF), pdfFile, werr)
		} else {
			fmt.Fprintf(&sb, "Ran: %d page(s), PDF %d bytes written to %s.\n", res.Pages, len(res.PDF), pdfFile)
		}
	}
	for _, e := range res.Errors {
		fmt.Fprintf(&sb, "Error: %s\n", e)
	}
	if res.Raw != "" {
		fmt.Fprintf(&sb, "List output:\n%s\n", lastLines(res.Raw, 15))
	}
	if len(res.Warnings) > 0 {
		fmt.Fprintf(&sb, "Cleanup: %s\n", strings.Join(res.Warnings, "; "))
	}
	text := strings.TrimRight(sb.String(), "\n")
	if !res.OK() {
		return newToolResultError(text), nil
	}
	return mcp.NewToolResultText(text), nil
}

// exportSmartForm writes the form's XML (what the Form Builder's download
// writes) to path on this machine; the XML never passes through the model.
func (s *Server) exportSmartForm(ctx context.Context, form, path string) (*mcp.CallToolResult, error) {
	if err := s.adtClient.CheckSmartForm(false, ""); err != nil {
		return newToolResultError(err.Error()), nil
	}
	res, err := s.adtClient.DeploySmartForm(ctx, adt.SmartFormOptions{Form: form, Export: true})
	if err != nil {
		text := err.Error()
		if res != nil && len(res.Warnings) > 0 {
			text += "\nCleanup: " + strings.Join(res.Warnings, "; ")
		}
		return newToolResultError(text), nil
	}
	if !res.OK() || len(res.XML) == 0 {
		return newToolResultError(strings.Join(append(append([]string{}, res.Errors...), res.Warnings...), "\n")), nil
	}
	if werr := os.WriteFile(path, res.XML, 0o644); werr != nil {
		return newToolResultError(fmt.Sprintf("the XML (%d bytes) could not be written to %s: %v", len(res.XML), path, werr)), nil
	}
	text := fmt.Sprintf("Smart Form %s exported: %d bytes written to %s.", strings.ToUpper(strings.TrimSpace(form)), len(res.XML), path)
	if len(res.Warnings) > 0 {
		text += "\nCleanup: " + strings.Join(res.Warnings, "; ")
	}
	return mcp.NewToolResultText(text), nil
}

// lastLines keeps the last n non-empty lines of s.
func lastLines(s string, n int) string {
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, strings.TrimRight(l, " "))
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
