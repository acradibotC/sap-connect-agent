---
name: sap-unit-test
description: ABAP Unit through the SAP tool - derive unit test cases from a detail design (DD) or from existing code, write the local test class, run it, fix until green, and report the results (also as an Excel list in the project's format). Use it when the user asks for unit tests, test cases, a test class, test data for a unit test, to run ABAP Unit, or for a unit test report, on classic ABAP or ABAP Cloud (BTP, S/4HANA Public Cloud).
---

# ABAP Unit with the SAP tool

Working on SAP is in the skill `sap-connect`; reading a DD and writing Excel in `excel-spec-reader`, `excel-spec-writer` and `sap-design-docs`. This one says how a unit test gets from a design to a green run.

## 1. Before writing a test

1. Read the class under test (`SAP(action="read", target="CLAS <name>")`) and its test include if it has one (`params={"include": "testclasses"}`). Extend what is there; do not replace tests you did not write without asking.
2. Know the kind of system (`sap_systems`): on ABAP Cloud only released APIs compile. When unsure about an object, ask the tool: `SAP(action="analyze", params={"type": "released_api", "names": [...]})`.
3. Where the cases come from: the DD's test points, rules, error cases and state tables when there is a DD; the code's branches when there is none. Say which.

## 2. The list of test cases comes first

Show it and wait for the user's yes before writing code.

| No. | Method under test | Case | Given | Expected | From |
|---|---|---|---|---|---|

- One case, one reason to fail. Normal case, each rule, each error case, the borders of each range (0, 1, max, empty, initial).
- "From" is the place in the DD (sheet and row) or the line of code. A rule of the DD with no case, and a case with no rule, are both named.
- Once the user agrees, write the list to `.sap/unit-tests/<CLASS>.json` in the project, and keep it current: add `test` to a case when its test method exists.

  ```json
  {"class": "ZCL_X", "source": "DD_003.xlsx", "cases": [
    {"no": "1", "method": "rate", "case": "empty cart gives 0", "given": "no items", "expected": "0", "from": "sheet Class, row 12", "test": "LTCL_CALC=>RATE_IS_ZERO_FOR_EMPTY_CART"}
  ]}
  ```

  The panel of the plugin `sap-unit-test-panel` shows this list beside each run: which case has a test, which passed, which failed. A case without `test` shows as not yet tested, so do not invent one.
- What cannot be tested as a unit (needs a real document, another system, a user's authorization) is listed apart, with the reason. Do not fake it.

## 3. Writing the test class

Local test classes go in the class's test include:

```
SAP(action="edit", target="CLAS ZCL_X", params={"include": "testclasses", "source": "..."})
```

```abap
CLASS ltcl_calc DEFINITION FINAL FOR TESTING DURATION SHORT RISK LEVEL HARMLESS.
  PRIVATE SECTION.
    DATA cut TYPE REF TO zcl_x.            " class under test
    METHODS setup.
    METHODS rate_is_zero_for_empty_cart FOR TESTING.
ENDCLASS.

CLASS ltcl_calc IMPLEMENTATION.
  METHOD setup.
    cut = NEW #( ).
  ENDMETHOD.
  METHOD rate_is_zero_for_empty_cart.
    cl_abap_unit_assert=>assert_equals( exp = 0 act = cut->rate( VALUE #( ) ) ).
  ENDMETHOD.
ENDCLASS.
```

- After every write, read the answer: `success` and `activation`. A test include with an error is saved inactive, and ABAP Unit then reports no test class at all. `SAP(action="edit", target="ACTIVATE", params={"object_url": "/sap/bc/adt/oo/classes/zcl_x", "object_name": "ZCL_X"})` shows the error with its line.
- A small correction goes in with `EDITSOURCE` on `/sap/bc/adt/oo/classes/zcl_x/includes/testclasses` (old_string, new_string); do not send the whole include again.
- Method names say the case, in 30 characters. Given, when, then; one `assert` group per method.
- `RISK LEVEL HARMLESS` and `DURATION SHORT` unless the test really changes data. A test that writes to the database is `DANGEROUS`, is not run by default, and is refused on a read-only system: prefer a test double.
- An expected exception: `TRY. ... cl_abap_unit_assert=>fail( ). CATCH zcx_x INTO DATA(lx). ENDTRY.` and assert on what it carries.
- Private methods: test through the public ones. Only when that is not possible, `CLASS zcl_x DEFINITION LOCAL FRIENDS ltcl_calc.` in the test include.
- No test depends on another, on the order, on the date, on the user, or on rows that happen to be in the system.

### What the code under test depends on

| It reads or calls | Replace it with |
|---|---|
| A database table or CDS view, by SQL | `cl_osql_test_environment=>create( i_dependency_list = VALUE #( ( 'ZTABLE' ) ) )`, then `insert_test_data`; `clear_doubles` in `setup`, `destroy` in `class_teardown` |
| A CDS view's own logic | `cl_cds_test_environment=>create( i_for_entity = 'ZI_X' )` |
| Another class | Its interface, with a local double class or `cl_abap_testdouble` |
| A RAP business object through EML | `cl_botd_txbufdbl_bo_test_env` or `cl_botd_mockemlapi_bo_test_env` |
| The date, the user, a number range | A parameter or an interface of the class under test |

On ABAP Cloud the code under test reads released CDS views, not tables (`I_CountryText`, not `T005T`), and the double is made for that view: `i_dependency_list = VALUE #( ( 'I_COUNTRYTEXT' ) )`, the rows typed `STANDARD TABLE OF I_CountryText`. This runs on S/4HANA Public Cloud as it does on-premise.

A dependency created inside a method (`NEW zcl_dep( )`, a direct call of a function module) cannot be replaced: say so and propose the smallest change that makes it replaceable (constructor parameter, interface). Change the class under test only with the user's yes. `TEST-SEAM` is not for new code.

### Test data

- Rows for a double are written in the test: `VALUE #( ( key = '1' ... ) )`. Only the fields the case needs, with values that show why (`'OVERDUE'`, not `'X1'`).
- Real configuration values (plants, order types, tolerance keys) come from the system the user names: read them (`SAP(action="query", ...)`), note where they came from, and never copy them from one customer's system into another project.
- No customer data in a test: no real names, partner numbers or documents.

## 4. Run, read, fix

```
SAP(action="test", target="CLAS ZCL_X", params={"object_url": "/sap/bc/adt/oo/classes/zcl_x"})
```

- The answer is JSON: `ok`, `counts` (classes, methods, passed, failed, notRun), and per method its alerts.
- The first run of a class, and the run a report is made from, are in full, so every test has its own result. In between, while fixing, `"only_failures": true` keeps the answer short.
- A failed assertion may say only "Different values": give each `assert` a `msg` that names the case, and read the line in `at`.
- Titles and details come in the logon language of the system; go by `kind`, the method name and `at`, not by the wording.
- `ok` is false when no test method ran or a class was not run (risk level, duration): read `note`; that is not a pass.
- A failed test: decide first whether the test or the code is wrong, against the DD. Fix the test when it is wrong. When the code is wrong, show it and ask; do not bend the test to make it green.
- Never raise a risk level, delete an assertion or skip a case to get past a failure or a system limit.

## 5. Reporting

Tell the user, from the last run: cases planned, written, passed, failed, not run, and what could not be tested as a unit. A result is what the tool answered, not what the code should do.

Excel files, when asked for, are made from the project's templates (`.sap/templates`, skill `excel-spec-writer`), and from `.sap/unit-tests/<CLASS>.json` and the last full run:

- **Test cases:** one row per case: number, method under test, case, given, expected, where it comes from.
- **Test data:** one row per case and input: the values the test uses, and for a double the rows put into it. Values taken from a system say which system.
- **Report:** one row per case with the test method, the result, the date of the run and the message of a failure; a case without a test says so.

No template for one of them: ask for it, or give the table as Markdown. Never fill a result in that no run gave.

Throwaway objects made for a trial go in `$TMP` and are deleted afterwards; say what was created and what was removed. A system without `$TMP` (ABAP Cloud): only in a package the user names. Ask the system first whether a write there is recorded in a transport (`SAP(action="system", params={"type": "get_transport_info", "object_url": ..., "dev_class": ...})`); when it is, the user names the request, never pick one from the list.
