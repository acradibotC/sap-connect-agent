package adt

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// RemoveTemporaryProgram deletes a ZTEMP_EXEC_ program that ExecuteABAP left
// in $TMP, when its own cleanup could not run: the program was still running
// (stopped in the debugger, say) when the run's request ended. A program that
// is already gone is no warning; any other name is refused, so this can never
// delete something the user made.
//
// Returns what went wrong; none means the program is not there any more.
func (c *Client) RemoveTemporaryProgram(ctx context.Context, programName string) []string {
	name := strings.ToUpper(strings.TrimSpace(programName))
	if !strings.HasPrefix(name, "ZTEMP_EXEC_") && !strings.HasPrefix(name, smartFormProgramPrefix) {
		return []string{fmt.Sprintf("%s is not a temporary program of vsp; left as it is", programName)}
	}
	objectURL := "/sap/bc/adt/programs/programs/" + url.PathEscape(name)
	if _, err := c.transport.Request(ctx, objectURL, &RequestOptions{Method: http.MethodGet}); err != nil {
		if strings.Contains(err.Error(), "404") {
			return nil // already gone
		}
		return []string{fmt.Sprintf("could not check %s: %v", name, err)}
	}
	ctx = withMutationPackageChecked(ctx, objectURL)
	return c.deleteTemporaryProgram(ctx, objectURL, name)
}
