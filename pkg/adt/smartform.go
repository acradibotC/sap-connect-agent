package adt

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// SmartFormOptions says what DeploySmartForm does with one Smart Form.
type SmartFormOptions struct {
	// Form is the Smart Form's name (STXFADM-FORMNAME), up to 30 characters.
	Form string
	// XML is the form as SAP's Smart Form XML (what the Form Builder's
	// download writes). Empty runs the form as it is, without uploading.
	XML []byte
	// Data holds sample values for the run, one "PARAM=value" line each; a
	// table parameter repeats its name, one line per row; '#' starts a
	// comment. Empty with WantPDF runs the form with no values, which works
	// only when it has no mandatory parameters.
	Data []byte
	// Package is where a new form goes, and where an existing one must
	// already be. Only local packages ($TMP, $Z…) are accepted: a
	// transportable one would need a transport request and a dialog.
	Package string
	// Dest is the output device the form is formatted for (default LOPL, a
	// PDF device). A Unicode device keeps non-Latin text.
	Dest string
	// WantPDF runs the form after the upload and hands back its PDF.
	WantPDF bool
	// Delete removes the form (and its generated function module). It must
	// be in Package, a local package; nothing else may be asked with it.
	Delete bool
	// Export hands back the form as SAP's Smart Form XML (what the Form
	// Builder's download writes), in any package; nothing else may be asked
	// with it.
	Export bool
}

// SmartFormResult is what the run reported.
type SmartFormResult struct {
	Program        string   // the temporary report that did the work
	Stored         bool     // the XML was stored and activated
	Deleted        bool     // the form was deleted
	FunctionModule string   // the generated /1BCDWB/SF… function module
	Pages          int      // pages of the formatted document
	PDF            []byte   // the PDF, when WantPDF
	XML            []byte   // the form's XML, when Export
	Log            []string // what the report said, in order
	Errors         []string // why it stopped, when it did
	Warnings       []string // cleanup problems: the temporary report may be left
	Raw            string   // the list output, kept when the report did not finish
}

// OK says whether everything asked for was done.
func (r *SmartFormResult) OK() bool { return r != nil && len(r.Errors) == 0 }

const (
	smartFormProgramPrefix = "ZTEMP_SF_"
	smartFormMarker        = "VSPSF:"
	smartFormChunk         = 200 // characters per literal and per list line
)

// DeploySmartForm uploads a Smart Form from its XML, activates and generates
// it, and, with WantPDF, runs it with sample data and returns the PDF.
//
// ADT has no Smart Form editor, so the work is done by a report that SAP's
// own classes drive (CL_SSF_FB_SMART_FORM, FB_GENERATE_FORM, CONVERT_OTF),
// as the SAP GUI route does from SE38. The report is generated here with the
// XML and the data inside it, created in $TMP, run through ADT's program run
// (a SUBMIT, not a unit test), and deleted again. Its list output carries the
// result back, the PDF base64-encoded.
//
// The gates come before anything is sent: read-only and the operation filter
// refuse it, the package must be local and allowed, and the report refuses to
// touch a form that already lives in another package.
func (c *Client) DeploySmartForm(ctx context.Context, opts SmartFormOptions) (*SmartFormResult, error) {
	form := strings.ToUpper(strings.TrimSpace(opts.Form))
	if err := validSmartFormName(form); err != nil {
		return nil, err
	}
	pkg := strings.ToUpper(strings.TrimSpace(opts.Package))
	if pkg == "" {
		pkg = "$TMP"
	}
	dest := strings.ToUpper(strings.TrimSpace(opts.Dest))
	if dest == "" {
		dest = "LOPL"
	}
	importXML := len(bytes.TrimSpace(opts.XML)) > 0
	if opts.Delete && (importXML || opts.WantPDF) {
		return nil, fmt.Errorf("delete is asked alone, without XML or a PDF")
	}
	if opts.Export && (importXML || opts.WantPDF || opts.Delete) {
		return nil, fmt.Errorf("export is asked alone, without XML, a PDF or delete")
	}
	if !importXML && !opts.WantPDF && !opts.Delete && !opts.Export {
		return nil, fmt.Errorf("nothing to do: give the form's XML, ask for its PDF, or both")
	}
	if err := c.CheckSmartForm(importXML || opts.Delete, pkg); err != nil {
		return nil, err
	}
	if opts.Delete {
		if err := c.checkSafety(OpDelete, "DeploySmartForm"); err != nil {
			return nil, err
		}
	}
	if !validSAPWord(dest) {
		return nil, fmt.Errorf("output device %q has characters a name cannot have", dest)
	}

	program, err := temporaryProgramName(smartFormProgramPrefix)
	if err != nil {
		return nil, err
	}
	source := smartFormReportSource(program, form, pkg, dest, importXML, opts.WantPDF,
		stripBOM(opts.XML), stripBOM(opts.Data))
	source = strings.Replace(source, "{{DELETE}}", abapFlag(opts.Delete), 1)
	source = strings.Replace(source, "{{EXPORT}}", abapFlag(opts.Export), 1)

	result := &SmartFormResult{Program: program}
	out, warnings, err := c.runTemporaryReport(ctx, program, "vsp Smart Form upload", source)
	result.Warnings = warnings
	if err != nil {
		return result, err
	}
	parseSmartFormOutput(out, result)
	return result, nil
}

// SmartFormNumber is the eight-digit number SAP gave the function module it
// generated for a form: /1BCDWB/SF<number>, in the pool /1BCDWB/SAPLSF<number>.
func (c *Client) SmartFormNumber(ctx context.Context, form string) (string, error) {
	form = strings.ToUpper(strings.TrimSpace(form))
	if err := validSmartFormName(form); err != nil {
		return "", err
	}
	res, err := c.RunQuery(ctx, "SELECT fmnumb FROM stxfadmi WHERE formname = '"+form+"'", 1)
	if err != nil {
		return "", fmt.Errorf("looking up the function module of Smart Form %s: %w", form, err)
	}
	if len(res.Rows) > 0 {
		if number := strings.TrimSpace(fmt.Sprint(res.Rows[0]["FMNUMB"])); strings.Trim(number, "0") != "" {
			return number, nil
		}
	}
	return "", fmt.Errorf("Smart Form %s does not exist or is not generated", form)
}

// CheckSmartForm is DeploySmartForm's gate, for a caller that wants the
// refusal before it reads any file: read-only and the operation filter, and
// for an upload a local package the whitelist allows. It sends nothing.
func (c *Client) CheckSmartForm(upload bool, pkg string) error {
	pkg = strings.ToUpper(strings.TrimSpace(pkg))
	if pkg == "" {
		pkg = "$TMP"
	}
	if upload {
		if err := c.checkSafety(OpCreate, "DeploySmartForm"); err != nil {
			return err
		}
		if err := c.checkSafety(OpUpdate, "DeploySmartForm"); err != nil {
			return err
		}
		if !validSAPWord(pkg) {
			return fmt.Errorf("package %q has characters a name cannot have", pkg)
		}
		if !strings.HasPrefix(pkg, "$") {
			return fmt.Errorf("package %s is transportable; a Smart Form is uploaded only into a local package ($TMP or $Z…), where no transport request is needed", pkg)
		}
		if err := c.checkPackageSafety(pkg); err != nil {
			return err
		}
	}
	return c.checkSafety(OpWorkflow, "DeploySmartForm")
}

// runTemporaryReport creates program in $TMP with source, activates it, runs
// it through ADT's program run and deletes it again. It answers the list
// output; warnings say what cleanup could not do. A program that does not
// compile is an error naming SAP's first message.
func (c *Client) runTemporaryReport(ctx context.Context, program, description, source string) (string, []string, error) {
	objectURL := "/sap/bc/adt/programs/programs/" + url.PathEscape(program)
	if err := c.CreateObject(ctx, CreateObjectOptions{
		ObjectType:         ObjectTypeProgram,
		Name:               program,
		Description:        description,
		PackageName:        "$TMP",
		leavePartialObject: true,
	}); err != nil {
		return "", nil, fmt.Errorf("creating the temporary report %s: %w", program, err)
	}
	// $TMP passed the package gate in CreateObject; the writes below and the
	// delete in the cleanup must not resolve it again while a lock is held.
	ctx = withMutationPackageChecked(ctx, objectURL)

	var warnings []string
	defer func() {
		cleanupCtx, cancel := failureCleanupContext(ctx)
		defer cancel()
		warnings = append(warnings, c.deleteTemporaryProgram(cleanupCtx, objectURL, program)...)
	}()

	lock, err := c.LockObject(ctx, objectURL, "MODIFY")
	if err != nil {
		return "", warnings, fmt.Errorf("locking %s: %w", program, err)
	}
	if err := c.UpdateSource(ctx, objectURL+"/source/main", source, lock.LockHandle, ""); err != nil {
		if unlockErr := c.releaseLockAfterFailure(ctx, objectURL, lock.LockHandle); unlockErr != nil {
			warnings = append(warnings, strandedLockAdvice(objectURL, unlockErr))
		}
		return "", warnings, fmt.Errorf("writing %s: %w", program, err)
	}
	if err := c.UnlockObject(ctx, objectURL, lock.LockHandle); err != nil {
		if unlockErr := c.releaseLockAfterFailure(ctx, objectURL, lock.LockHandle); unlockErr != nil {
			warnings = append(warnings, strandedLockAdvice(objectURL, unlockErr))
		}
		return "", warnings, fmt.Errorf("unlocking %s: %w", program, err)
	}
	activation, err := c.Activate(ctx, objectURL, program)
	if err != nil {
		return "", warnings, fmt.Errorf("activating %s: %w", program, err)
	}
	if failure := compileFailure(activation, program, 0); failure != nil {
		return "", warnings, fmt.Errorf("the generated report %s did not compile: %s", program, failure.Title)
	}
	out, err := c.RunProgram(ctx, program)
	if err != nil {
		return "", warnings, fmt.Errorf("running %s: %w", program, err)
	}
	return out, warnings, nil
}

// parseSmartFormOutput reads the report's protocol lines into result. A run
// without the closing END line did not finish; the list is kept for the
// reason.
func parseSmartFormOutput(out string, result *SmartFormResult) {
	var pdf, xml strings.Builder
	ended := false
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		i := strings.Index(line, smartFormMarker)
		if i < 0 {
			continue
		}
		kind, text, _ := strings.Cut(line[i+len(smartFormMarker):], ":")
		text = strings.TrimRight(text, " ")
		switch kind {
		case "LOG":
			result.Log = append(result.Log, text)
		case "ERR":
			result.Errors = append(result.Errors, text)
		case "STORED":
			result.Stored = true
		case "DELETED":
			result.Deleted = true
		case "FM":
			result.FunctionModule = strings.TrimSpace(text)
		case "PAGES":
			result.Pages, _ = strconv.Atoi(strings.TrimSpace(text))
		case "PDF":
			pdf.WriteString(strings.TrimSpace(text))
		case "XML":
			xml.WriteString(strings.TrimSpace(text))
		case "END":
			ended = true
		}
	}
	if pdf.Len() > 0 {
		data, err := base64.StdEncoding.DecodeString(pdf.String())
		if err != nil {
			result.Errors = append(result.Errors, "the PDF came back damaged: "+err.Error())
		} else {
			result.PDF = data
		}
	}
	if xml.Len() > 0 {
		data, err := base64.StdEncoding.DecodeString(xml.String())
		if err != nil {
			result.Errors = append(result.Errors, "the XML came back damaged: "+err.Error())
		} else {
			result.XML = data
		}
	}
	if !ended && len(result.Errors) == 0 {
		result.Errors = append(result.Errors, "the report stopped before it finished (a dump or a timeout: ST22 has a dump)")
		result.Raw = out
	}
}

func validSmartFormName(name string) error {
	if name == "" {
		return fmt.Errorf("the form name is missing")
	}
	if len(name) > 30 || !validSAPWord(name) {
		return fmt.Errorf("%q is not a Smart Form name (letters, digits, _ and /, up to 30)", name)
	}
	return nil
}

// validSAPWord allows what goes inside a quoted ABAP literal without escaping.
func validSAPWord(s string) bool {
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '/', r == '$':
		default:
			return false
		}
	}
	return s != ""
}

func stripBOM(b []byte) []byte { return bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF")) }

// abapBase64Lines writes data as APPEND lines of base64 literals to table.
func abapBase64Lines(table string, data []byte) string {
	enc := base64.StdEncoding.EncodeToString(data)
	var sb strings.Builder
	for len(enc) > 0 {
		n := min(smartFormChunk, len(enc))
		fmt.Fprintf(&sb, "  APPEND `%s` TO %s.\n", enc[:n], table)
		enc = enc[n:]
	}
	return sb.String()
}

func abapFlag(b bool) string {
	if b {
		return "X"
	}
	return " "
}

// smartFormReportSource is the report DeploySmartForm runs. It follows the
// steps of the SAP GUI helper (ZSF_DEVTOOL, mode R) without its file dialogs:
// the XML and the data are in the source, the PDF goes to the list.
func smartFormReportSource(program, form, pkg, dest string, importXML, wantPDF bool, xml, data []byte) string {
	r := strings.NewReplacer(
		"{{PROGRAM}}", program,
		"{{FORM}}", form,
		"{{PACKAGE}}", pkg,
		"{{DEST}}", dest,
		"{{IMPORT}}", abapFlag(importXML),
		"{{RUN}}", abapFlag(wantPDF),
		"{{CHUNK}}", strconv.Itoa(smartFormChunk),
		"{{XML_LINES}}", abapBase64Lines("gt_xml", xml),
		"{{DATA_LINES}}", abapBase64Lines("gt_dat", data),
	)
	return r.Replace(smartFormReportTemplate)
}

const smartFormReportTemplate = `REPORT {{PROGRAM}} LINE-SIZE 1023 NO STANDARD PAGE HEADING.
*& Generated by vsp: uploads, generates and runs one Smart Form, then is
*& deleted. Each result is a list line "VSPSF:<kind>:<text>".

CONSTANTS: gc_form   TYPE tdsfname  VALUE '{{FORM}}',
           gc_pack   TYPE devclass  VALUE '{{PACKAGE}}',
           gc_dest   TYPE rspopname VALUE '{{DEST}}',
           gc_import TYPE abap_bool VALUE '{{IMPORT}}',
           gc_run    TYPE abap_bool VALUE '{{RUN}}',
           gc_delete TYPE abap_bool VALUE '{{DELETE}}',
           gc_export TYPE abap_bool VALUE '{{EXPORT}}'.

DATA: gt_xml TYPE string_table,
      gt_dat TYPE string_table.

CLASS lcl_sf DEFINITION.
  PUBLIC SECTION.
    CLASS-METHODS out IMPORTING iv_kind TYPE string iv_text TYPE string.
    CLASS-METHODS decode IMPORTING it_b64 TYPE string_table RETURNING VALUE(rv_text) TYPE string.
    CLASS-METHODS main.
    CLASS-METHODS import IMPORTING iv_exists TYPE abap_bool RETURNING VALUE(rv_ok) TYPE abap_bool.
    CLASS-METHODS run.
    CLASS-METHODS export.
ENDCLASS.

START-OF-SELECTION.
{{XML_LINES}}{{DATA_LINES}}  lcl_sf=>main( ).
  lcl_sf=>out( iv_kind = ` + "`END`" + ` iv_text = ` + "``" + ` ).

CLASS lcl_sf IMPLEMENTATION.
  METHOD out.
  DATA lv_off TYPE i.
  DATA(lv_len) = strlen( iv_text ).
  IF lv_len = 0.
    WRITE: / |VSPSF:{ iv_kind }:|.
    RETURN.
  ENDIF.
  WHILE lv_off < lv_len.
    DATA(lv_n) = nmin( val1 = {{CHUNK}} val2 = lv_len - lv_off ).
    WRITE: / |VSPSF:{ iv_kind }:{ substring( val = iv_text off = lv_off len = lv_n ) }|.
    lv_off = lv_off + lv_n.
  ENDWHILE.
  ENDMETHOD.

  METHOD decode.
  DATA lv_b64 TYPE string.
  CONCATENATE LINES OF it_b64 INTO lv_b64.
  CHECK lv_b64 IS NOT INITIAL.
  rv_text = cl_abap_codepage=>convert_from( source = cl_http_utility=>decode_x_base64( lv_b64 ) codepage = ` + "`UTF-8`" + ` ).
  ENDMETHOD.

  METHOD main.
  DATA lv_ok TYPE abap_bool.
  SELECT SINGLE devclass FROM tadir
    WHERE pgmid = 'R3TR' AND object = 'SSFO' AND obj_name = @gc_form
    INTO @DATA(lv_devclass).
  DATA(lv_exists) = xsdbool( sy-subrc = 0 ).
  IF gc_export = abap_true.
    IF lv_exists = abap_false.
      lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |Form { gc_form } does not exist.| ).
    ELSE.
      export( ).
    ENDIF.
    RETURN.
  ENDIF.
  IF gc_delete = abap_true.
    IF lv_exists = abap_false.
      lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |Form { gc_form } does not exist.| ).
    ELSEIF lv_devclass <> gc_pack.
      lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |Form { gc_form } is in package { lv_devclass }, not { gc_pack }: not deleted.| ).
    ELSE.
      CALL FUNCTION 'FB_DELETE_FORM'
        EXPORTING
          i_formname            = gc_form
          i_with_dialog         = ' '
          i_with_confirm_dialog = ' '
        EXCEPTIONS
          OTHERS                = 1.
      IF sy-subrc = 0.
        COMMIT WORK AND WAIT.
        lcl_sf=>out( iv_kind = ` + "`DELETED`" + ` iv_text = ` + "``" + ` ).
        lcl_sf=>out( iv_kind = ` + "`LOG`" + ` iv_text = |Deleted { gc_form } from { gc_pack }.| ).
      ELSE.
        DATA lv_dmsg TYPE string.
        MESSAGE ID sy-msgid TYPE 'S' NUMBER sy-msgno WITH sy-msgv1 sy-msgv2 sy-msgv3 sy-msgv4 INTO lv_dmsg.
        lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |Delete of { gc_form } failed: { lv_dmsg }| ).
      ENDIF.
    ENDIF.
    RETURN.
  ENDIF.
  IF gc_import = abap_true.
    IF lv_exists = abap_true AND lv_devclass <> gc_pack.
      lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |Form { gc_form } is in package { lv_devclass }, not { gc_pack }: left unchanged.| ).
      RETURN.
    ENDIF.
    lv_ok = import( lv_exists ).
    CHECK lv_ok = abap_true.
  ELSEIF lv_exists = abap_false.
    lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |Form { gc_form } does not exist.| ).
    RETURN.
  ENDIF.
  IF gc_run = abap_true.
    run( ).
  ENDIF.
  ENDMETHOD.

  METHOD import.
  DATA lv_xml TYPE string.
  DATA lv_msg TYPE string.
  DATA lv_fm TYPE rs38l_fnam.
  lv_xml = decode( gt_xml ).
  DATA(lo_ixml) = cl_ixml=>create( ).
  DATA(lo_doc) = lo_ixml->create_document( ).
  DATA(lo_sf) = lo_ixml->create_stream_factory( ).
  DATA(lo_parser) = lo_ixml->create_parser( stream_factory = lo_sf
                                            istream        = lo_sf->create_istream_string( lv_xml )
                                            document       = lo_doc ).
  IF lo_parser->parse( ) <> 0.
    DO lo_parser->num_errors( ) TIMES.
      DATA(lo_err) = lo_parser->get_error( index = sy-index - 1 ).
      lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |XML line { lo_err->get_line( ) } column { lo_err->get_column( ) }: { lo_err->get_reason( ) }| ).
    ENDDO.
    RETURN.
  ENDIF.

  " A new form gets its directory entry first, in the local package, so that
  " storing it asks nothing (the Form Builder would show a dialog here).
  IF iv_exists = abap_false.
    DATA lv_objname TYPE sobj_name.
    lv_objname = gc_form.
    CALL FUNCTION 'TR_TADIR_INTERFACE'
      EXPORTING
        wi_tadir_pgmid      = 'R3TR'
        wi_tadir_object     = 'SSFO'
        wi_tadir_obj_name   = lv_objname
        wi_tadir_devclass   = gc_pack
        wi_tadir_masterlang = sy-langu
        wi_test_modus       = ' '
      EXCEPTIONS
        OTHERS              = 1.
    IF sy-subrc <> 0.
      MESSAGE ID sy-msgid TYPE 'S' NUMBER sy-msgno WITH sy-msgv1 sy-msgv2 sy-msgv3 sy-msgv4 INTO lv_msg.
      lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |Directory entry for { gc_form } in { gc_pack } not created: { lv_msg }| ).
      RETURN.
    ENDIF.
  ENDIF.

  DATA(lv_mode) = COND string( WHEN iv_exists = abap_true THEN ` + "`MODIFY`" + ` ELSE ` + "`INSERT`" + ` ).
  DATA(lo_form) = NEW cl_ssf_fb_smart_form( ).
  TRY.
      lo_form->enqueue( suppress_corr_check = 'X'
                        language_upd_exit   = ' '
                        master_language     = sy-langu
                        mode                = lv_mode
                        formname            = gc_form ).
    CATCH cx_ssf_fb INTO DATA(lx_enq).
      lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |Lock on { gc_form } refused: { lx_enq->get_text( ) }| ).
      RETURN.
  ENDTRY.
  DATA(lo_up) = NEW cl_ssf_fb_smart_form( ).
  lo_up->xml_upload( EXPORTING dom = lo_doc->get_root_element( ) formname = gc_form language = sy-langu
                     CHANGING  sform = lo_form ).
  lo_up->header-devclass   = gc_pack.
  lo_up->header-masterlang = sy-langu.
  lo_up->header-lastuser   = sy-uname.
  lo_up->header-lastdate   = sy-datum.
  lo_up->header-lasttime   = sy-uzeit.
  TRY.
      lo_up->store( im_formname = gc_form im_language = sy-langu im_active = 'X' ).
    CATCH cx_ssf_fb INTO DATA(lx_store).
      lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |Store of { gc_form } failed: { lx_store->get_text( ) }| ).
      lo_form->dequeue( formname = gc_form ).
      ROLLBACK WORK.
      RETURN.
  ENDTRY.
  lo_form->dequeue( formname = gc_form ).
  COMMIT WORK AND WAIT.
  lcl_sf=>out( iv_kind = ` + "`STORED`" + ` iv_text = ` + "``" + ` ).
  lcl_sf=>out( iv_kind = ` + "`LOG`" + ` iv_text = |Stored { gc_form } ({ to_lower( lv_mode ) }) in { gc_pack }, active.| ).

  CALL FUNCTION 'FB_GENERATE_FORM'
    EXPORTING
      i_formname       = gc_form
    EXCEPTIONS
      no_name          = 1
      no_form          = 2
      no_active_source = 3
      generation_error = 4
      illegal_formtype = 5
      OTHERS           = 6.
  IF sy-subrc <> 0.
    MESSAGE ID sy-msgid TYPE 'S' NUMBER sy-msgno WITH sy-msgv1 sy-msgv2 sy-msgv3 sy-msgv4 INTO lv_msg.
    lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |Generation failed (rc { sy-subrc }): { lv_msg } SMARTFORMS, Check, lists every error.| ).
    RETURN.
  ENDIF.
  COMMIT WORK AND WAIT.
  CALL FUNCTION 'SSF_FUNCTION_MODULE_NAME'
    EXPORTING
      formname = gc_form
    IMPORTING
      fm_name  = lv_fm
    EXCEPTIONS
      OTHERS   = 1.
  lcl_sf=>out( iv_kind = ` + "`FM`" + ` iv_text = |{ lv_fm }| ).
  rv_ok = abap_true.
  ENDMETHOD.

  METHOD run.
  TYPES: BEGIN OF ty_par,
           parameter TYPE fupararef-parameter,
           structure TYPE fupararef-structure,
           optional  TYPE fupararef-optional,
         END OF ty_par.
  DATA: lv_fm   TYPE rs38l_fnam,
        lt_par  TYPE STANDARD TABLE OF ty_par WITH DEFAULT KEY,
        lt_ptab TYPE abap_func_parmbind_tab,
        lt_etab TYPE abap_func_excpbind_tab,
        ls_ctrl TYPE ssfctrlop,
        ls_opt  TYPE ssfcompop,
        ls_job  TYPE ssfcrescl,
        lv_user TYPE tdbool,
        lv_ok   TYPE abap_bool VALUE abap_true,
        lv_txt  TYPE string,
        lv_msg  TYPE string.
  FIELD-SYMBOLS: <lt_tab> TYPE STANDARD TABLE,
                 <lv_val> TYPE any.

  CALL FUNCTION 'SSF_FUNCTION_MODULE_NAME'
    EXPORTING
      formname = gc_form
    IMPORTING
      fm_name  = lv_fm
    EXCEPTIONS
      OTHERS   = 1.
  IF sy-subrc <> 0.
    lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |Form { gc_form } is not generated.| ).
    RETURN.
  ENDIF.
  lcl_sf=>out( iv_kind = ` + "`FM`" + ` iv_text = |{ lv_fm }| ).
  SELECT parameter, structure, optional FROM fupararef
    WHERE funcname = @lv_fm AND r3state = 'A' AND paramtype = 'I'
    INTO CORRESPONDING FIELDS OF TABLE @lt_par.

  lv_txt = decode( gt_dat ).
  REPLACE ALL OCCURRENCES OF cl_abap_char_utilities=>cr_lf IN lv_txt WITH cl_abap_char_utilities=>newline.
  SPLIT lv_txt AT cl_abap_char_utilities=>newline INTO TABLE DATA(lt_lines).
  LOOP AT lt_lines INTO DATA(lv_line).
    IF lv_line IS INITIAL OR lv_line(1) = '#'.
      CONTINUE.
    ENDIF.
    FIND FIRST OCCURRENCE OF '=' IN lv_line MATCH OFFSET DATA(lv_off).
    IF sy-subrc <> 0.
      lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |Data line without "=": { lv_line }| ).
      lv_ok = abap_false.
      CONTINUE.
    ENDIF.
    DATA(lv_name) = to_upper( condense( substring( val = lv_line len = lv_off ) ) ).
    DATA(lv_value) = substring( val = lv_line off = lv_off + 1 ).
    READ TABLE lt_par INTO DATA(ls_par) WITH KEY parameter = lv_name.
    IF sy-subrc <> 0.
      lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |Not an import parameter of the form: { lv_name }| ).
      lv_ok = abap_false.
      CONTINUE.
    ENDIF.
    READ TABLE lt_ptab ASSIGNING FIELD-SYMBOL(<ls_bind>) WITH TABLE KEY kind = abap_func_exporting name = lv_name.
    IF sy-subrc <> 0.
      INSERT VALUE #( name = lv_name kind = abap_func_exporting ) INTO TABLE lt_ptab ASSIGNING <ls_bind>.
      CREATE DATA <ls_bind>-value TYPE (ls_par-structure).
    ENDIF.
    ASSIGN <ls_bind>-value->* TO <lv_val>.
    TRY.
        CASE cl_abap_typedescr=>describe_by_data( <lv_val> )->kind.
          WHEN cl_abap_typedescr=>kind_table.
            ASSIGN <lv_val> TO <lt_tab>.
            APPEND INITIAL LINE TO <lt_tab> ASSIGNING FIELD-SYMBOL(<ls_row>).
            <ls_row> = lv_value.
          WHEN cl_abap_typedescr=>kind_elem.
            <lv_val> = lv_value.
          WHEN OTHERS.
            lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |{ lv_name }: only elementary and flat-line table parameters are supported| ).
            lv_ok = abap_false.
        ENDCASE.
      CATCH cx_sy_conversion_error INTO DATA(lx_conv).
        lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |{ lv_name }: cannot convert "{ lv_value }": { lx_conv->get_text( ) }| ).
        lv_ok = abap_false.
    ENDTRY.
  ENDLOOP.
  LOOP AT lt_par INTO ls_par WHERE optional IS INITIAL.
    IF NOT line_exists( lt_ptab[ name = ls_par-parameter ] ).
      lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |Missing value for mandatory parameter { ls_par-parameter }| ).
      lv_ok = abap_false.
    ENDIF.
  ENDLOOP.
  IF lv_ok = abap_false.
    RETURN.
  ENDIF.

  DELETE lt_ptab WHERE name = 'CONTROL_PARAMETERS' OR name = 'OUTPUT_OPTIONS' OR name = 'USER_SETTINGS'.
  INSERT VALUE #( name = 'CONTROL_PARAMETERS' kind = abap_func_exporting value = REF #( ls_ctrl ) ) INTO TABLE lt_ptab.
  INSERT VALUE #( name = 'OUTPUT_OPTIONS' kind = abap_func_exporting value = REF #( ls_opt ) ) INTO TABLE lt_ptab.
  INSERT VALUE #( name = 'USER_SETTINGS' kind = abap_func_exporting value = REF #( lv_user ) ) INTO TABLE lt_ptab.
  INSERT VALUE #( name = 'JOB_OUTPUT_INFO' kind = abap_func_importing value = REF #( ls_job ) ) INTO TABLE lt_ptab.
  lt_etab = VALUE #( ( name = 'OTHERS' value = 99 ) ).
  ls_opt-tddest     = gc_dest.
  ls_opt-tdnoprint  = abap_true.
  ls_ctrl-no_dialog = abap_true.
  ls_ctrl-getotf    = abap_true.
  CALL FUNCTION lv_fm PARAMETER-TABLE lt_ptab EXCEPTION-TABLE lt_etab.
  IF sy-subrc <> 0.
    MESSAGE ID sy-msgid TYPE 'S' NUMBER sy-msgno WITH sy-msgv1 sy-msgv2 sy-msgv3 sy-msgv4 INTO lv_msg.
    lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |Form call failed (rc { sy-subrc }): { lv_msg }| ).
    RETURN.
  ENDIF.
  DATA(lv_pages) = REDUCE i( INIT n = 0 FOR o IN ls_job-otfdata WHERE ( tdprintcom = 'EP' ) NEXT n = n + 1 ).
  DATA: lv_pdf  TYPE xstring,
        lv_size TYPE i,
        lt_tl   TYPE STANDARD TABLE OF tline WITH DEFAULT KEY.
  CALL FUNCTION 'CONVERT_OTF'
    EXPORTING
      format       = 'PDF'
    IMPORTING
      bin_filesize = lv_size
      bin_file     = lv_pdf
    TABLES
      otf          = ls_job-otfdata
      lines        = lt_tl
    EXCEPTIONS
      OTHERS       = 1.
  IF sy-subrc <> 0.
    lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = ` + "`CONVERT_OTF failed: no PDF.`" + ` ).
    RETURN.
  ENDIF.
  lcl_sf=>out( iv_kind = ` + "`PAGES`" + ` iv_text = |{ lv_pages }| ).
  lcl_sf=>out( iv_kind = ` + "`LOG`" + ` iv_text = |Ran on device { gc_dest }: { lv_pages } page(s), PDF { lv_size } bytes.| ).
  lcl_sf=>out( iv_kind = ` + "`PDF`" + ` iv_text = cl_http_utility=>encode_x_base64( lv_pdf ) ).
  ENDMETHOD.

  METHOD export.
  DATA lv_xml TYPE string.
  DATA(lo_ixml) = cl_ixml=>create( ).
  DATA(lo_doc) = lo_ixml->create_document( ).
  DATA(lo_form) = NEW cl_ssf_fb_smart_form( ).
  TRY.
      lo_form->load( im_formname = gc_form im_language = sy-langu ).
    CATCH cx_ssf_fb INTO DATA(lx_load).
      lcl_sf=>out( iv_kind = ` + "`ERR`" + ` iv_text = |Load of { gc_form } failed: { lx_load->get_text( ) }| ).
      RETURN.
  ENDTRY.
  lo_form->xml_init( ).
  lo_form->xml_download( EXPORTING parent = lo_doc CHANGING document = lo_doc ).
  DATA(lo_root) = lo_doc->get_root_element( ).
  lo_root->set_attribute( name = ` + "`sf`" + ` namespace = ` + "`xmlns`" + ` value = cl_ssf_fb_sf_basis=>xml_ns_uri_sf ).
  lo_root->set_attribute( name = ` + "`xmlns`" + ` value = cl_ssf_fb_sf_basis=>xml_ns_uri_ifr ).
  lo_root->set_attribute( name = ` + "`language`" + ` namespace = ` + "`sf`" + ` value = ` + "`EN`" + ` ).
  DATA(lo_os) = lo_ixml->create_stream_factory( )->create_ostream_cstring( string = lv_xml ).
  lo_doc->render( ostream = lo_os ).
  DATA(lv_bin) = cl_abap_codepage=>convert_to( source = lv_xml codepage = ` + "`UTF-8`" + ` ).
  lcl_sf=>out( iv_kind = ` + "`LOG`" + ` iv_text = |Exported { gc_form }: { xstrlen( lv_bin ) } bytes.| ).
  lcl_sf=>out( iv_kind = ` + "`XML`" + ` iv_text = cl_http_utility=>encode_x_base64( lv_bin ) ).
  ENDMETHOD.
ENDCLASS.
`
