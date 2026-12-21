import { describe, expect, it } from 'vitest';
import { abapFile, abapOutline, cdsOutline, tokenize } from '../lib/abap';

const kinds = (line: ReturnType<typeof tokenize>[number]) => line.map((t) => `${t.kind}:${t.text}`);

describe('tokenize ABAP', () => {
  it('colours keywords, literals, comments and pragmas', () => {
    const [l1, l2, l3] = tokenize(
      `* header\n  DATA lv_x TYPE i VALUE 10. " note\n  lv_s = 'it''s' && \`b\` ##NO_TEXT.`,
      'abap',
    );
    expect(kinds(l1)).toEqual(['comment:* header']);
    expect(kinds(l2)).toEqual([
      'text:  ',
      'kw:DATA',
      'text: lv_x ',
      'kw:TYPE',
      'text: i ',
      'kw:VALUE',
      'text: ',
      'number:10',
      'text:. ',
      'comment:" note',
    ]);
    expect(kinds(l3)).toContain("string:'it''s'");
    expect(kinds(l3)).toContain('string:`b`');
    expect(kinds(l3)).toContain('pragma:##NO_TEXT');
  });

  it('keeps components and selectors out of the keywords', () => {
    const [l] = tokenize('ls_data-type = lo_obj->data( ) + zcl_x=>value + sy-tabix.', 'abap');
    expect(l.filter((t) => t.kind === 'kw')).toEqual([]);
  });

  it('shows embedded expressions of a template as code, across lines', () => {
    const [l1, l2] = tokenize('out = |Total { lv_sum } of|\n  && |a\n', 'abap');
    expect(kinds(l1)).toEqual(['text:out = ', 'string:|Total ', 'text:{ lv_sum }', 'string: of|']);
    expect(kinds(l2)[1]).toBe('string:|a');
  });

  it('colours CDS annotations, comments and keywords', () => {
    const [l1, l2, l3] = tokenize(
      "@AbapCatalog.viewEnhancementCategory: [#NONE]\ndefine view entity ZI_X as select from ztab /* a\n b */ { key id } // c",
      'cds',
    );
    expect(kinds(l1)[0]).toBe('anno:@AbapCatalog.viewEnhancementCategory');
    expect(l2.filter((t) => t.kind === 'kw').map((t) => t.text)).toEqual(['define', 'view', 'entity', 'as', 'select', 'from']);
    expect(kinds(l2).at(-1)).toBe('comment:/* a');
    expect(kinds(l3)[0]).toBe('comment: b */');
    expect(kinds(l3).at(-1)).toBe('comment:// c');
  });
});

describe('outline', () => {
  it('lists a class with its sections, methods, attributes and implementations', () => {
    const src = [
      'CLASS zcl_demo DEFINITION PUBLIC FINAL CREATE PUBLIC.', //1
      '  PUBLIC SECTION.', //2
      '    METHODS: run IMPORTING iv_x TYPE i,', //3
      '      stop.', //4
      '    CLASS-METHODS create RETURNING VALUE(ro) TYPE REF TO zcl_demo.', //5
      '    TYPES: BEGIN OF ty_row, a TYPE i, b TYPE i, END OF ty_row.', //6
      '  PRIVATE SECTION.', //7
      "    DATA mv_text TYPE string VALUE 'METHODS x.'.", //8
      '    CONSTANTS c_max TYPE i VALUE 3.', //9
      'ENDCLASS.', //10
      'CLASS zcl_demo IMPLEMENTATION.', //11
      '  METHOD run.', //12
      '  ENDMETHOD.', //13
      '  METHOD stop. ENDMETHOD.', //14
      'ENDCLASS.', //15
    ].join('\n');
    const o = abapOutline(src);
    expect(o.map((n) => `${n.kind} ${n.name} ${n.line}`)).toEqual(['class ZCL_DEMO 1', 'classImpl ZCL_DEMO 11']);
    expect(o[0].children.map((n) => `${n.kind} ${n.name} ${n.line} ${n.visibility}${n.isStatic ? ' static' : ''}`)).toEqual([
      'method run 3 public',
      'method stop 4 public',
      'method create 5 public static',
      'type ty_row 6 public',
      'attribute mv_text 8 private',
      'attribute c_max 9 private static',
    ]);
    expect(o[1].children.map((n) => `${n.name} ${n.line}`)).toEqual(['run 12', 'stop 14']);
  });

  it('lists a report, its events, forms and modules', () => {
    const src = 'REPORT zdemo.\nSTART-OF-SELECTION.\n  PERFORM main.\nAT SELECTION-SCREEN OUTPUT.\nFORM main.\nENDFORM.\nMODULE status_0100 OUTPUT.\nENDMODULE.\nCLASS lcl DEFINITION DEFERRED.';
    expect(abapOutline(src).map((n) => `${n.kind} ${n.name} ${n.line}`)).toEqual([
      'program ZDEMO 1',
      'block START-OF-SELECTION 2',
      'block AT SELECTION-SCREEN OUTPUT 4',
      'form MAIN 5',
      'module STATUS_0100 OUTPUT 7',
    ]);
  });

  it('lists a CDS entity with its associations, and a behaviour definition', () => {
    const cds = cdsOutline(
      'define root view entity ZI_Travel\n  as select from ztravel\n  composition [0..*] of ZI_Booking as _Booking\n  association [1] to I_Currency as _Cur on 1 = 1\n{ key id }',
    );
    expect(cds[0]).toMatchObject({ kind: 'entity', name: 'ZI_Travel', line: 1 });
    expect(cds[0].children.map((n) => n.name)).toEqual(['_Booking → ZI_Booking', '_Cur → I_Currency']);
    const bdef = cdsOutline(
      'managed implementation in class zbp_i_travel unique;\ndefine behavior for ZI_Travel alias Travel\n{\n  action acceptTravel result [1] $self;\n  validation validateDates on save { field BeginDate; }\n}',
    );
    expect(bdef.map((n) => n.name)).toEqual(['zbp_i_travel', 'ZI_Travel (Travel)']);
    expect(bdef[1].children.map((n) => n.name)).toEqual(['acceptTravel (action)', 'validateDates (validation)']);
  });
});

describe('abapFile', () => {
  it('reads abapGit file names', () => {
    expect(abapFile('src/zcl_demo.clas.abap')).toMatchObject({ object: 'ZCL_DEMO', type: 'CLAS', partLabel: 'Global Class', lang: 'abap' });
    expect(abapFile('zcl_demo.clas.testclasses.abap')).toMatchObject({ part: 'testclasses', partLabel: 'Test Classes' });
    expect(abapFile('#dmo#cl_x.clas.abap')?.object).toBe('/DMO/CL_X');
    expect(abapFile('zi_travel.ddls.asddls')).toMatchObject({ object: 'ZI_TRAVEL', type: 'DDLS', lang: 'cds' });
    expect(abapFile('zfg.fugr.lzfgtop.abap')).toMatchObject({ type: 'FUGR', partLabel: 'LZFGTOP' });
    expect(abapFile('notes.md')).toBeNull();
  });
});
