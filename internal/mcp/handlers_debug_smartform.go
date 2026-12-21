package mcp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/acradibotC/sap-connect-agent/pkg/adt"
)

// smartFormPoolPrefix starts the name of every function pool SAP generates
// for a Smart Form; the form's number follows.
const smartFormPoolPrefix = "/1BCDWB/SAPLSF"

// debugSmartForm is one RUN with smartform: what to run, and where the PDF of
// that same run goes.
type debugSmartForm struct {
	opts    adt.SmartFormOptions
	pdfFile string
	note    string
}

// prepareSmartFormDebug reads the sample data and, when no line is named,
// picks the place to stop: the end of the form's initialization, where every
// computed value is there and nothing is printed yet. It writes the
// breakpoint into args, where RUN takes it from.
func (s *Server) prepareSmartFormDebug(ctx context.Context, form string, args map[string]any) (*debugSmartForm, error) {
	if err := s.adtClient.CheckSmartForm(false, ""); err != nil {
		return nil, err
	}
	run := &debugSmartForm{
		opts:    adt.SmartFormOptions{Form: form, Dest: getStringParam(args, "dest"), WantPDF: true},
		pdfFile: getStringParam(args, "pdf_file"),
	}
	if dataFile := getStringParam(args, "data_file"); dataFile != "" {
		data, err := os.ReadFile(dataFile)
		if err != nil {
			return nil, fmt.Errorf("reading data_file: %w", err)
		}
		run.opts.Data = data
	}
	if run.pdfFile == "" {
		name := strings.ToLower(strings.ReplaceAll(form, "/", "_"))
		run.pdfFile = filepath.ToSlash(filepath.Join(os.TempDir(), fmt.Sprintf("%s-debug-%s.pdf", name, time.Now().Format("20060102-150405"))))
	}
	if getStringParam(args, "program") != "" {
		return run, nil
	}

	number, err := s.adtClient.SmartFormNumber(ctx, form)
	if err != nil {
		return nil, fmt.Errorf("%w; name the place to stop yourself with program and line", err)
	}
	include, pool := "/1BCDWB/LSF"+number+"F01", smartFormPoolPrefix+number
	args["program"], args["main_program"] = include, pool
	if _, ok := args["line"].(float64); ok {
		return run, nil
	}
	source, err := s.adtClient.GetInclude(ctx, include)
	if err != nil {
		return nil, fmt.Errorf("reading %s, the generated code of %s: %w", include, form, err)
	}
	line := smartFormInitEnd(source)
	if line == 0 {
		return nil, fmt.Errorf("%s has no initialization to stop in: give line, a line of %s", form, include)
	}
	args["line"] = float64(line)
	run.note = "Stops at the end of the form's initialization, before anything is printed.\n"
	return run, nil
}

// smartFormInitEnd is the line of the ENDFORM that closes the generated
// routine %GLOBAL_INIT; 0 when the form has none.
func smartFormInitEnd(source string) int {
	in := false
	for i, l := range strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n") {
		words := strings.Fields(strings.ToUpper(strings.TrimSpace(l)))
		switch {
		case len(words) >= 2 && words[0] == "FORM":
			in = strings.TrimSuffix(words[1], ".") == "%GLOBAL_INIT"
		case in && len(words) > 0 && strings.TrimSuffix(words[0], ".") == "ENDFORM":
			return i + 1
		}
	}
	return 0
}

// runSmartFormDebug runs the form and writes its PDF once it ends. The last
// line reads as the smartform command's does, so what watches for one sees
// the other.
func (s *Server) runSmartFormDebug(ctx context.Context, run *debugSmartForm) debugRunOutcome {
	res, err := s.adtClient.DeploySmartForm(ctx, run.opts)
	var lines []string
	if res != nil {
		// Its own cleanup may meet the program still held by the debugger.
		if len(res.Warnings) > 0 && res.Program != "" {
			time.Sleep(debugRunCleanupDelay)
			cctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			res.Warnings = s.adtClient.RemoveTemporaryProgram(cctx, res.Program)
			cancel()
		}
		for _, e := range res.Errors {
			lines = append(lines, "Error: "+e)
		}
		if len(res.Warnings) > 0 {
			lines = append(lines, "Cleanup: "+strings.Join(res.Warnings, "; "))
		}
		if len(res.PDF) > 0 {
			lines = append(lines, "Smart Form "+run.opts.Form+" ran under the debugger.")
			if werr := os.WriteFile(run.pdfFile, res.PDF, 0o644); werr != nil {
				lines = append(lines, fmt.Sprintf("The PDF (%d bytes) could not be written to %s: %v", len(res.PDF), run.pdfFile, werr))
			} else {
				lines = append(lines, fmt.Sprintf("Ran: %d page(s), PDF %d bytes written to %s.", res.Pages, len(res.PDF), run.pdfFile))
			}
		}
	}
	return debugRunOutcome{output: strings.Join(lines, "\n"), err: err}
}
