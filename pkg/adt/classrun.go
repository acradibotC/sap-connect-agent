package adt

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// classNameRe is an ABAP class name: a letter, then letters, digits and
// underscores, 30 characters at most, optionally after a /NAMESPACE/.
var classNameRe = regexp.MustCompile(`^(/[A-Z0-9_]{1,10}/)?[A-Z][A-Z0-9_]{0,29}$`)

// interfaceClassrunRe finds IF_OO_ADT_CLASSRUN named in a class definition.
var interfaceClassrunRe = regexp.MustCompile(`(?i)\bif_oo_adt_classrun\b`)

// inheritingRe finds INHERITING FROM in a class definition.
var inheritingRe = regexp.MustCompile(`(?i)\binheriting\s+from\b`)

// RunClass runs a class as ADT's "Run as ABAP Application (Console)" (F9)
// does: SAP calls IF_OO_ADT_CLASSRUN~MAIN of the class's active version and
// answers what it wrote to the console, as text. Nothing is created on the
// system to do it, so it also works on ABAP Cloud, where reports cannot run.
//
// The class does whatever it is written to do, writes included, so this is
// gated like a write: refused under --read-only and --disallowed-ops before
// anything is sent, and with --allowed-packages the class must be in one of
// them (its package is resolved first; a class that cannot be found is
// refused). Before running, the class's source must name IF_OO_ADT_CLASSRUN or
// inherit from a superclass (which may implement it); otherwise SAP would only
// answer an error.
//
// The request lasts as long as the class runs: give ctx the deadline it may
// take (WithCallDeadline).
func (c *Client) RunClass(ctx context.Context, name string) (string, error) {
	name = strings.ToUpper(strings.TrimSpace(name))
	if !classNameRe.MatchString(name) {
		return "", fmt.Errorf("RunClass: %q is not a class name", name)
	}
	objectURL := "/sap/bc/adt/oo/classes/" + url.PathEscape(strings.ToLower(name))
	if err := c.checkMutation(ctx, MutationContext{Op: OpWorkflow, OpName: "RunClass", ObjectURL: objectURL}); err != nil {
		return "", err
	}
	src, err := c.GetClassSource(ctx, name)
	if err != nil {
		return "", fmt.Errorf("RunClass: reading %s: %w", name, err)
	}
	if !interfaceClassrunRe.MatchString(src) && !inheritingRe.MatchString(src) {
		return "", fmt.Errorf("RunClass: %s does not implement IF_OO_ADT_CLASSRUN, so it cannot run as a console application", name)
	}
	resp, err := c.transport.Request(ctx, "/sap/bc/adt/oo/classrun/"+url.PathEscape(name), &RequestOptions{
		Method: http.MethodPost,
		Accept: "text/plain",
	})
	if err != nil {
		return "", err
	}
	return string(resp.Body), nil
}
