package adt

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// RunProgram runs a report as ADT's "Run as ABAP Application (Console)"
// does: SUBMIT … AND RETURN in an ADT session (CL_SEDI_ADT_PROGRAMRUN), its
// list output answered as text. Nothing is created on the system to do it.
//
// The report does whatever it is written to do, so this is gated like
// ExecuteABAP: a workflow operation, refused under --read-only before anything
// is sent. A report that draws screens (an ALV, a dynpro) has no SAP GUI here
// and fails where it would draw one.
//
// The request lasts as long as the report runs, a stop in the debugger
// included: give ctx the deadline it may take (WithCallDeadline).
func (c *Client) RunProgram(ctx context.Context, name string) (string, error) {
	if err := c.checkSafety(OpWorkflow, "RunProgram"); err != nil {
		return "", err
	}
	name = strings.ToLower(strings.TrimSpace(name))
	resp, err := c.transport.Request(ctx, "/sap/bc/adt/programs/programrun/"+url.PathEscape(name), &RequestOptions{
		Method: http.MethodPost,
		Accept: "text/plain",
	})
	if err != nil {
		return "", err
	}
	return string(resp.Body), nil
}
