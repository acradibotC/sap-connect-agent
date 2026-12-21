// ABAP and CDS source as the editor shows it: tokens to colour, the outline of
// the object, and what the abapGit file name says about it.

export type TokenKind = 'kw' | 'comment' | 'string' | 'number' | 'pragma' | 'anno' | 'text';
export interface Token {
  kind: TokenKind;
  text: string;
}
export type Lang = 'abap' | 'cds' | 'plain';

const ABAP_KEYWORDS = new Set(
  `ABAP-SOURCE ABBREVIATED ABSTRACT ACCEPTING ACCORDING ACTIVATION ADD ADD-CORRESPONDING ADJACENT AFTER ALIAS ALIASES ALIGN ALL
ALLOCATE ALPHA ANALYZER AND ANY APPEND APPENDAGE APPENDING APPLICATION ARCHIVE AREA ARITHMETIC AS ASCENDING ASSERT ASSIGN
ASSIGNED ASSIGNING ASSOCIATION AT AUTHORITY-CHECK AVG BACK BACKUP BADI BASE BEFORE BEGIN BETWEEN BIG BINARY BINDING BIT
BLANK BLANKS BLOCK BOUND BOXED BREAK-POINT BUFFER BY BYPASSING BYTE BYTE-CA BYTE-CN BYTE-CO BYTE-CS BYTE-NA BYTE-NS CA CALL
CALLING CASE CAST CASTING CATCH CEIL CENTER CENTERED CHAIN CHANGE CHANGING CHAR CHECK CHECKBOX CLASS CLASS-DATA
CLASS-EVENTS CLASS-METHODS CLASS-POOL CLEANUP CLEAR CLIENT CLOSE CN CNT CO  CODEPAGE COLLECT COLOR COLUMN COLUMNS
 COMMENTS COMMIT COMMON COMMUNICATION COMPARING COMPONENT COMPONENTS COMPUTE CONCATENATE CONDENSE CONSTANTS CONTEXT
CONTEXTS CONTINUE CONTROL CONTROLS CONV CONVERSION CONVERT COPY CORRESPONDING COUNT  CP CREATE CS CURRENCY CURSOR
DATA DATABASE  DAYLIGHT DDMM DDMMYY DEALLOCATE DECIMALS DEFAULT DEFERRED DEFINE DEFINING DEFINITION DELETE DELETING
DEMAND  DESCENDING DESCRIBE DESTINATION DETAIL DIALOG DIRECTORY DISCONNECT DISPLAY DISPLAY-MODE DISTINCT DIV
DIVIDE DO DUMMY DUPLICATE DUPLICATES DURATION DYNAMIC DYNPRO EDIT EDITOR-CALL ELSE ELSEIF EMPTY ENABLED ENCODING END
END-ENHANCEMENT-SECTION END-LINES END-OF-DEFINITION END-OF-FILE END-OF-PAGE END-OF-SELECTION END-TEST-INJECTION
END-TEST-SEAM ENDAT ENDCASE ENDCATCH ENDCHAIN ENDCLASS ENDDO ENDENHANCEMENT ENDEXEC ENDFORM ENDFUNCTION ENDIAN ENDIF
ENDING ENDINTERFACE ENDLOOP ENDMETHOD ENDMODULE ENDON ENDPROVIDE ENDSELECT ENDTRY ENDWHILE ENDWITH ENHANCEMENT
ENHANCEMENT-POINT ENHANCEMENT-SECTION ENHANCEMENTS ENTRIES ENTRY ENUM ENVIRONMENT EQ EQUIV ERRORMESSAGE ERRORS EVENT
EVENTS EXACT EXCEPT EXCEPTION EXCEPTION-TABLE EXCEPTIONS EXCLUDING EXEC EXISTS EXIT EXIT-COMMAND EXPORT EXPORTING
EXTENDED EXTENSION EXTRACT FETCH FIELD FIELD-GROUPS FIELD-SYMBOL FIELD-SYMBOLS FIELDS FILE FILTER FINAL FIND FIRST
FIRST-LINE FIXED-POINT FLOOR FOR FORM FORMAT FORWARD FOUND FRAME FREE FRIENDS FROM FUNCTION FUNCTION-POOL FUNCTIONALITY GE
GENERATE GET GIVING GLOBAL GROUP GROUPS GT HANDLE HANDLER HARMLESS HASHED HAVING HEAD-LINES HEADER HEADING HELP-ID
HELP-REQUEST HIDE HIGH HINT HOLD HOTSPOT ICON  IDENTIFICATION IDENTIFIER IF IGNORING IMMEDIATELY IMPLEMENTATION
IMPLEMENTATIONS IMPORT IMPORTING IN INCL INCLUDE INCLUDING INCREMENT INDEX INDEX-LINE INFOTYPES INHERITING INIT INITIAL
INITIALIZATION INNER INOUT INPUT INSERT INSTANCES INTENSIFIED INTERFACE INTERFACE-POOL INTERFACES INTERNAL INTERVALS INTO
INVERSE INVERTED-DATE IS ISO JOB JOIN KEEP KEEPING KERNEL KEY KEYS KEYWORDS  LANGUAGE LAST LATE LAYOUT LE LEADING
LEAVE LEFT LEFT-JUSTIFIED LEFTPLUS LEFTSPACE LEGACY LENGTH LET LEVEL LEVELS LIKE LINE LINE-COUNT LINE-SELECTION
LINE-SIZE LINEFEED LINES LIST LIST-PROCESSING LISTBOX LOAD LOAD-OF-PROGRAM LOB LOCAL LOCALE LOCATOR LOG-POINT LONG LOOP
LOW LOWER LPI LT MAIL MAIN MAJOR-ID MAPPING MARGIN MARK MASK MATCH MATCHCODE MAX MAXIMUM MEDIUM MEMORY MESSAGE MESSAGE-ID
MESSAGES METHOD METHODS MIN MINIMUM MINOR-ID MOD MODE MODIF MODIFIER MODIFY MODULE MOVE MOVE-CORRESPONDING MULTIPLY
MULTIPLY-CORRESPONDING NA  NAMETAB NATIVE NB NE NESTING NEW NEW-LINE NEW-PAGE NEW-SECTION NEXT NO NO-DISPLAY
NO-EXTENSION NO-GAP NO-GAPS NO-GROUPING NO-HEADING NO-SCROLLING NO-SIGN NO-TITLE NO-TOPOFPAGE NO-ZERO NODE NODES
NON-UNICODE NON-UNIQUE NOT NP NS NULL NUMBER  OBJECTS OBLIGATORY OCCURRENCE OCCURRENCES OCCURS OF OFF OFFSET ON
ONLY OPEN OPTION OPTIONAL OPTIONS OR ORDER OTHER OTHERS  OUTER OUTPUT OUTPUT-LENGTH OVERFLOW OVERLAY PACK PACKAGE PAD
PADDING PAGE PAGES PARAMETER PARAMETER-TABLE PARAMETERS PART PARTIALLY PATTERN PERCENTAGE PERFORM PERFORMING  PLACES
PLUS POSITION POSITIVE PRAGMAS PRECOMPILED PREFERRED PRESERVING PRIMARY PRINT PRINT-CONTROL PRIORITY PRIVATE PROCEDURE
PROCESS PROGRAM PROPERTY PROTECTED PROVIDE PUBLIC PUSH PUSHBUTTON PUT QUEUE-ONLY QUICKINFO RADIOBUTTON RAISE RAISING
RANGE RANGES RAW READ READ-ONLY READER RECEIVE RECEIVED RECEIVER RECEIVING REDEFINITION REDUCE REDUCED REF REFERENCE
REFRESH REGEX REJECT REMOTE RENAMING REPLACE REPLACEMENT REPLACING REPORT REQUEST REQUESTED RESERVE RESET RESOLUTION
RESPECTING RESPONSIBLE   RESUMABLE RESUME RETRY RETURN RETURNCODE RETURNING RETURNS RIGHT RIGHT-JUSTIFIED
RIGHTPLUS RIGHTSPACE RISK RMC_COMMUNICATION_FAILURE RMC_INVALID_STATUS RMC_SYSTEM_FAILURE ROLE ROLLBACK ROUND ROWS RUN SAP
SAP-SPOOL SAVING SCALE_PRESERVING SCALE_PRESERVING_SCIENTIFIC SCAN SCIENTIFIC SCIENTIFIC_WITH_LEADING_ZERO SCREEN SCROLL
SCROLL-BOUNDARY SCROLLING SEARCH SECONDARY SECONDS SECTION SELECT SELECT-OPTIONS SELECTION SELECTION-SCREEN
SELECTION-SET SELECTION-SETS SELECTION-TABLE SELECTIONS SEND SEPARATE SEPARATED SET SHARED SHIFT SHORT SHORTDUMP-ID
SIGN_AS_POSTFIX SIMPLE SINGLE SIZE SKIP SKIPPING SMART SOME SORT SORTABLE SORTED  SPACE SPECIFIED SPLIT SPOOL SPOTS
SQL SQLSCRIPT STABLE  STANDARD START-OF-SELECTION STARTING  STATEMENT STATEMENTS STATIC STATICS STATUSINFO
STEP-LOOP STOP STRUCTURE STRUCTURES STYLE SUBKEY SUBMATCHES SUBMIT SUBROUTINE SUBSCREEN SUBSTRING SUBTRACT
SUBTRACT-CORRESPONDING SUFFIX SUM SUMMARY SUMMING SUPPLIED SUPPLY SUPPRESS SWITCH SWITCHSTATES SYMBOL SYNCPOINTS SYNTAX
SYNTAX-CHECK SYNTAX-TRACE SYSTEM-CALL SYSTEM-EXCEPTIONS SYSTEM-EXIT TAB TABBED TABLE TABLES TABLEVIEW TABSTRIP TASK
TEST TEST-INJECTION TEST-SEAM TESTING  TEXTPOOL THEN THROW  TIMES TIMESTAMP TIMEZONE TITLE TITLE-LINES TITLEBAR TO
TOKENIZATION TOKENS TOP-LINES TOP-OF-PAGE TRACE-FILE TRACE-TABLE TRAILING TRANSACTION TRANSFER TRANSFORMATION TRANSLATE
TRANSPORTING TRMAC TRUNCATE TRUNCATION TRY TYPE TYPE-POOL TYPE-POOLS TYPES ULINE UNASSIGN UNDER UNICODE UNION UNIQUE
UNIT UNIX UNPACK UNTIL UNWIND UP UPDATE UPPER  USER-COMMAND USING UTF-8 VALID VALUE VALUE-REQUEST VALUES VARY VARYING
VERIFICATION-MESSAGE VERSION VIA VISIBLE WAIT WARNING WHEN WHENEVER WHERE WHILE WIDTH WINDOW WINDOWS WITH WITH-HEADING
WITH-TITLE WITHOUT  WORK WRITE WRITER XML XOR XSD XSTRCOMP YELLOW  YYMMDD  ZERO ZONE`.split(/\s+/),
);

const CDS_KEYWORDS = new Set(
  `ABSTRACT ACCESSCONTROL ACTION ALIAS ALL AND ANNOTATE ANNOTATION AS ASSOCIATION AUTHORIZATION BETWEEN BEHAVIOR BY CASE
CAST CHILD CLASS COMPOSITION CONTRACT CREATE CROSS CUSTOM DEFINE DELETE DETERMINATION DETERMINE DISTINCT DRAFT ELSE END
ENTITY ETAG EXACT EXCEPT EXPOSE EXTEND EXTENSION FACTORY FALSE FEATURES FIELD FOR FROM FULL FUNCTION GRANT GROUP HAVING
HIERARCHY IMPLEMENTATION IN INNER INSTANCE INTERFACE INTERSECT INTO IS JOIN KEY LATE LEFT LIKE LOCK MANAGED MANDATORY
MANY MAPPING MASTER MODIFY NOT NULL NUMBERING OF ON ONE OR OUTER PARAMETERS PARENT PERSISTENT PROJECTION PROVIDER
READONLY REDIRECTED RIGHT ROLE ROOT SAVE SELECT SERVICE STATIC STRICT TABLE THEN TO TOTAL TRANSACTIONAL_INTERFACE
TRANSACTIONAL_QUERY TRUE TYPE UNION UNIQUE UNMANAGED UPDATE USE VALIDATION VIEW WHEN WHERE WITH`.split(/\s+/),
);

const WORD = /^[A-Za-z_/%$][\w/%$]*(?:-[\w/%$]+)*/;
const NUMBER = /^\d+(?:\.\d+)?/;

// State carried from one line to the next: an open string template (ABAP)
// or block comment (CDS), and the brace depth inside the template.
export interface LexState {
  template: boolean;
  braces: number;
  block: boolean;
}

export function newLexState(): LexState {
  return { template: false, braces: 0, block: false };
}

function push(out: Token[], kind: TokenKind, text: string) {
  if (!text) return;
  const last = out[out.length - 1];
  if (last && last.kind === kind && kind !== 'kw') last.text += text;
  else out.push({ kind, text });
}

// tokenizeLine splits one line into coloured tokens, updating st for the
// next line.
export function tokenizeLine(line: string, lang: Lang, st: LexState): Token[] {
  const out: Token[] = [];
  if (lang === 'plain') return line ? [{ kind: 'text', text: line }] : [];
  if (lang === 'abap' && !st.template && line.startsWith('*')) return [{ kind: 'comment', text: line }];
  const keywords = lang === 'abap' ? ABAP_KEYWORDS : CDS_KEYWORDS;
  let i = 0;
  while (i < line.length) {
    const rest = line.slice(i);
    if (lang === 'cds' && st.block) {
      const end = rest.indexOf('*/');
      if (end < 0) {
        push(out, 'comment', rest);
        return out;
      }
      push(out, 'comment', rest.slice(0, end + 2));
      st.block = false;
      i += end + 2;
      continue;
    }
    if (lang === 'abap' && st.template && st.braces === 0) {
      // Inside |...|: text up to the closing bar or an embedded expression.
      let j = 0;
      while (j < rest.length && rest[j] !== '|' && rest[j] !== '{') j += rest[j] === '\\' ? 2 : 1;
      if (j >= rest.length) {
        push(out, 'string', rest);
        return out;
      }
      if (rest[j] === '|') {
        push(out, 'string', rest.slice(0, j + 1));
        st.template = false;
      } else {
        push(out, 'string', rest.slice(0, j));
        push(out, 'text', '{');
        st.braces = 1;
      }
      i += j + 1;
      continue;
    }
    const c = rest[0];
    if (lang === 'abap' && st.template && c === '}') {
      st.braces--;
      push(out, 'text', '}');
      i++;
      continue;
    }
    if (lang === 'abap' && st.template && c === '{') {
      st.braces++;
      push(out, 'text', '{');
      i++;
      continue;
    }
    if (lang === 'abap' && c === '"') {
      push(out, 'comment', rest);
      return out;
    }
    if (lang === 'cds' && rest.startsWith('//')) {
      push(out, 'comment', rest);
      return out;
    }
    if (lang === 'cds' && rest.startsWith('/*')) {
      st.block = true;
      push(out, 'comment', '/*');
      i += 2;
      continue;
    }
    if (c === "'" || (lang === 'abap' && c === '`')) {
      let j = 1;
      while (j < rest.length) {
        if (rest[j] === c) {
          if (rest[j + 1] === c) {
            j += 2;
            continue;
          }
          j++;
          break;
        }
        j++;
      }
      push(out, 'string', rest.slice(0, j));
      i += j;
      continue;
    }
    if (lang === 'abap' && c === '|') {
      st.template = true;
      st.braces = 0;
      push(out, 'string', '|');
      i++;
      continue;
    }
    if (lang === 'abap' && rest.startsWith('##')) {
      const m = /^##\w+(?:\[[^\]]*\])*/.exec(rest);
      const t = m ? m[0] : '##';
      push(out, 'pragma', t);
      i += t.length;
      continue;
    }
    if (lang === 'cds' && c === '@') {
      const m = /^@<?[\w.]+/.exec(rest);
      const t = m ? m[0] : '@';
      push(out, 'anno', t);
      i += t.length;
      continue;
    }
    const prev = i > 0 ? line[i - 1] : ' ';
    if (/\d/.test(c) && !/[\w-]/.test(prev)) {
      const m = NUMBER.exec(rest);
      if (m && !/[A-Za-z_]/.test(rest[m[0].length] ?? '')) {
        push(out, 'number', m[0]);
        i += m[0].length;
        continue;
      }
    }
    const w = WORD.exec(rest);
    if (w && !/[\w-]/.test(prev)) {
      const word = w[0];
      // A keyword stands alone: not a component (x-y), not after -> => ~.
      const before = line.slice(Math.max(0, i - 2), i);
      const selector = /(->|=>|~)$/.test(before) || (lang === 'cds' && prev === '.');
      const upper = word.toUpperCase();
      push(out, !selector && keywords.has(upper) ? 'kw' : 'text', word);
      i += word.length;
      continue;
    }
    if (w) {
      push(out, 'text', w[0]);
      i += w[0].length;
      continue;
    }
    push(out, 'text', c);
    i++;
  }
  return out;
}

export function tokenize(source: string, lang: Lang): Token[][] {
  const st = newLexState();
  return source.split(/\r?\n/).map((line) => tokenizeLine(line, lang, st));
}

// The outline: what the editor's Outline view lists, each with its line.
export type OutlineKind =
  | 'program'
  | 'class'
  | 'classImpl'
  | 'interface'
  | 'method'
  | 'methodImpl'
  | 'attribute'
  | 'event'
  | 'type'
  | 'form'
  | 'module'
  | 'function'
  | 'macro'
  | 'block'
  | 'entity'
  | 'association'
  | 'behavior';
export type Visibility = 'public' | 'protected' | 'private';
export interface OutlineNode {
  kind: OutlineKind;
  name: string;
  line: number; // 1-based
  visibility?: Visibility;
  isStatic?: boolean;
  children: OutlineNode[];
}

interface Statement {
  text: string; // comments and literals blanked, line breaks kept
  line: number;
}

// statements splits ABAP into statements at periods, with comments and
// literals blanked so a period or a keyword inside them does not count.
function statements(source: string): Statement[] {
  const lines = source.split(/\r?\n/);
  const out: Statement[] = [];
  let cur = '';
  let start = 0;
  const st = newLexState();
  lines.forEach((line, n) => {
    const toks = tokenizeLine(line, 'abap', st);
    let clean = '';
    for (const t of toks) {
      clean += t.kind === 'comment' || t.kind === 'string' || t.kind === 'pragma' ? ' '.repeat(t.text.length) : t.text;
    }
    for (let i = 0; i < clean.length; i++) {
      const ch = clean[i];
      if (!cur.trim() && ch.trim()) start = n + 1;
      if (ch === '.' && !/\w/.test(clean[i + 1] ?? '')) {
        if (cur.trim()) out.push({ text: cur, line: start });
        cur = '';
        continue;
      }
      cur += ch;
    }
    cur += '\n';
  });
  if (cur.trim()) out.push({ text: cur, line: start });
  return out;
}

// chained splits "METHODS: a IMPORTING x, b." into its parts, each with the
// line it starts on.
interface Part {
  name: string;
  line: number;
  text: string;
}

function chained(s: Statement, head: RegExp): Part[] {
  const text = s.text.replace(/^\s+/, '');
  const m = head.exec(text);
  if (!m) return [];
  const body = text.slice(m[0].length);
  let line = s.line + (m[0].match(/\n/g)?.length ?? 0);
  const parts: Part[] = [];
  for (const part of body.split(',')) {
    const lead = /^\s*/.exec(part)![0];
    const name = /^[\w/~]+/.exec(part.slice(lead.length));
    if (name) parts.push({ name: name[0], line: line + (lead.match(/\n/g)?.length ?? 0), text: part.trim() });
    line += part.match(/\n/g)?.length ?? 0;
  }
  return parts;
}

// structured keeps, of the parts of a DATA or TYPES chain, the plain ones and
// each BEGIN OF structure by its name, leaving out the structure's components.
function structured(parts: Part[]): Part[] {
  const out: Part[] = [];
  let depth = 0;
  for (const p of parts) {
    const begin = /^BEGIN\s+OF\s+(?:(?:ENUM|MESH|COMMON\s+PART)\s+)?([\w/]+)/i.exec(p.text);
    if (begin) {
      if (depth === 0) out.push({ ...p, name: begin[1] });
      depth++;
    } else if (/^END\s+OF\b/i.test(p.text)) {
      depth = Math.max(0, depth - 1);
    } else if (depth === 0) {
      out.push(p);
    }
  }
  return out;
}

const EVENT_BLOCKS =
  /^\s*(START-OF-SELECTION|END-OF-SELECTION|INITIALIZATION|LOAD-OF-PROGRAM|TOP-OF-PAGE(?:\s+DURING\s+LINE-SELECTION)?|END-OF-PAGE|AT\s+SELECTION-SCREEN(?:\s+OUTPUT|\s+ON\s+[\w-]+(?:\s+[\w-]+)?)?|AT\s+LINE-SELECTION|AT\s+USER-COMMAND|AT\s+PF\d+)\s*$/i;

export function abapOutline(source: string): OutlineNode[] {
  const roots: OutlineNode[] = [];
  let container: OutlineNode | null = null; // class or interface definition, or class implementation
  let visibility: Visibility | undefined;
  const node = (kind: OutlineKind, name: string, line: number, extra: Partial<OutlineNode> = {}): OutlineNode => ({
    kind,
    name,
    line,
    children: [],
    ...extra,
  });
  for (const s of statements(source)) {
    const t = s.text.trim().replace(/\s+/g, ' ');
    let m: RegExpExecArray | null;
    if ((m = /^(REPORT|PROGRAM|FUNCTION-POOL|CLASS-POOL|INTERFACE-POOL|TYPE-POOL)\s+([\w/]+)/i.exec(t))) {
      roots.push(node('program', m[2].toUpperCase(), s.line));
    } else if ((m = /^CLASS ([\w/]+) DEFINITION\b(.*)/i.exec(t))) {
      if (/\b(DEFERRED|LOAD)\b/i.test(m[2])) continue;
      container = node('class', m[1].toUpperCase(), s.line);
      roots.push(container);
      visibility = undefined;
    } else if ((m = /^CLASS ([\w/]+) IMPLEMENTATION\b/i.exec(t))) {
      container = node('classImpl', m[1].toUpperCase(), s.line);
      roots.push(container);
    } else if ((m = /^INTERFACE ([\w/]+)(.*)/i.exec(t))) {
      if (/\b(DEFERRED|LOAD)\b/i.test(m[2])) continue;
      container = node('interface', m[1].toUpperCase(), s.line);
      roots.push(container);
      visibility = 'public';
    } else if (/^(ENDCLASS|ENDINTERFACE)$/i.test(t)) {
      container = null;
    } else if ((m = /^(PUBLIC|PROTECTED|PRIVATE) SECTION$/i.exec(t))) {
      visibility = m[1].toLowerCase() as Visibility;
    } else if (container && container.kind !== 'classImpl' && /^(CLASS-)?METHODS\b/i.test(t)) {
      const isStatic = /^CLASS-/i.test(t);
      for (const p of chained(s, /^\s*(CLASS-)?METHODS\s*:?/i)) {
        container.children.push(node('method', p.name.toLowerCase(), p.line, { visibility, isStatic }));
      }
    } else if (container && container.kind !== 'classImpl' && /^(CLASS-)?EVENTS\b/i.test(t)) {
      for (const p of chained(s, /^\s*(CLASS-)?EVENTS\s*:?/i)) {
        container.children.push(node('event', p.name.toLowerCase(), p.line, { visibility }));
      }
    } else if (container && container.kind !== 'classImpl' && /^(CLASS-DATA|DATA|CONSTANTS)\b/i.test(t)) {
      const isStatic = !/^DATA\b/i.test(t);
      for (const p of structured(chained(s, /^\s*(CLASS-DATA|DATA|CONSTANTS)\s*:?/i))) {
        container.children.push(node('attribute', p.name.toLowerCase(), p.line, { visibility, isStatic }));
      }
    } else if (container && container.kind !== 'classImpl' && /^TYPES\b/i.test(t)) {
      for (const p of structured(chained(s, /^\s*TYPES\s*:?/i))) {
        container.children.push(node('type', p.name.toLowerCase(), p.line, { visibility }));
      }
    } else if ((m = /^METHOD ([\w/~]+)/i.exec(t))) {
      const n = node('methodImpl', m[1].toLowerCase(), s.line);
      if (container?.kind === 'classImpl') container.children.push(n);
      else roots.push(n);
    } else if ((m = /^FORM ([\w/-]+)/i.exec(t))) {
      roots.push(node('form', m[1].toUpperCase(), s.line));
    } else if ((m = /^MODULE ([\w/-]+)(?: (INPUT|OUTPUT))?/i.exec(t))) {
      roots.push(node('module', m[1].toUpperCase() + (m[2] ? ' ' + m[2].toUpperCase() : ''), s.line));
    } else if ((m = /^FUNCTION ([\w/]+)/i.exec(t))) {
      roots.push(node('function', m[1].toUpperCase(), s.line));
    } else if ((m = /^DEFINE ([\w/-]+)/i.exec(t))) {
      roots.push(node('macro', m[1].toUpperCase(), s.line));
    } else if ((m = EVENT_BLOCKS.exec(t))) {
      roots.push(node('block', m[1].toUpperCase().replace(/\s+/g, ' '), s.line));
    }
  }
  return roots;
}

export function cdsOutline(source: string): OutlineNode[] {
  const roots: OutlineNode[] = [];
  let top: OutlineNode | null = null;
  const lines = source.split(/\r?\n/);
  const st = newLexState();
  lines.forEach((raw, n) => {
    const line = tokenizeLine(raw, 'cds', st)
      .map((t) => (t.kind === 'comment' || t.kind === 'string' ? ' '.repeat(t.text.length) : t.text))
      .join('');
    let m: RegExpExecArray | null;
    if (
      (m =
        /^\s*(?:define\s+(?:root\s+)?(?:view\s+entity|view|table\s+function|abstract\s+entity|custom\s+entity|structure|table|hierarchy|role|service)|extend\s+view(?:\s+entity)?)\s+([\w/]+)/i.exec(
          line,
        ))
    ) {
      top = { kind: 'entity', name: m[1], line: n + 1, children: [] };
      roots.push(top);
    } else if ((m = /^\s*(?:define\s+)?behavior\s+for\s+([\w/]+)(?:\s+alias\s+(\w+))?/i.exec(line))) {
      top = { kind: 'behavior', name: m[2] ? `${m[1]} (${m[2]})` : m[1], line: n + 1, children: [] };
      roots.push(top);
    } else if ((m = /^\s*(managed|unmanaged|projection|abstract|interface)\b.*?implementation\s+in\s+class\s+([\w/]+)/i.exec(line))) {
      roots.push({ kind: 'class', name: m[2], line: n + 1, children: [] });
    } else if (top && (m = /\b(association|composition)\b.*?\b(?:to|of)\s+(?:parent\s+)?([\w/]+)\s+as\s+(\w+)/i.exec(line))) {
      top.children.push({ kind: 'association', name: `${m[3]} → ${m[2]}`, line: n + 1, children: [] });
    } else if (top && (m = /^\s*(?:static\s+|factory\s+|internal\s+)*(action|determination|validation|function)\s+(?:\([^)]*\)\s*)?(\w+)/i.exec(line))) {
      top.children.push({ kind: 'method', name: `${m[2]} (${m[1].toLowerCase()})`, line: n + 1, children: [] });
    } else if (top && (m = /^\s*expose\s+([\w/]+)(?:\s+as\s+(\w+))?/i.exec(line))) {
      top.children.push({ kind: 'entity', name: m[2] ?? m[1], line: n + 1, children: [] });
    }
  });
  return roots;
}

// What an abapGit file name says: the object, its type, and which part of it
// this file is (a class has several).
export interface AbapFile {
  object: string;
  type: string; // CLAS, INTF, PROG, FUGR, DDLS, …
  typeLabel: string;
  part?: string; // locals_def, locals_imp, testclasses, macros, or a function group include
  partLabel: string;
  lang: Lang;
}

const TYPES: Record<string, [string, Lang]> = {
  clas: ['Class', 'abap'],
  intf: ['Interface', 'abap'],
  prog: ['Program', 'abap'],
  fugr: ['Function Group', 'abap'],
  ddls: ['Data Definition', 'cds'],
  dcls: ['Access Control', 'cds'],
  ddlx: ['Metadata Extension', 'cds'],
  bdef: ['Behavior Definition', 'cds'],
  srvd: ['Service Definition', 'cds'],
  drty: ['Type', 'cds'],
  ddla: ['Annotation Definition', 'cds'],
};

export const CLASS_PARTS: ReadonlyArray<readonly [string, string]> = [
  ['', 'Global Class'],
  ['locals_def', 'Class-relevant Local Types'],
  ['locals_imp', 'Local Types'],
  ['testclasses', 'Test Classes'],
  ['macros', 'Macros'],
];

export function abapFile(fileName: string): AbapFile | null {
  const base = fileName.split('/').pop() ?? fileName;
  const lower = base.toLowerCase();
  const m = /^(.+?)\.([a-z]{4})(?:\.([\w$-]+))?\.(abap|as\w+|srvdsrv)$/.exec(lower);
  if (m && TYPES[m[2]]) {
    const [typeLabel, lang] = TYPES[m[2]];
    const object = base.slice(0, m[1].length).replace(/#/g, '/').toUpperCase();
    const part = m[3];
    let partLabel = '';
    if (m[2] === 'clas') partLabel = CLASS_PARTS.find(([p]) => p === (part ?? ''))?.[1] ?? part ?? '';
    else if (part) partLabel = part.replace(/#/g, '/').toUpperCase();
    return { object, type: m[2].toUpperCase(), typeLabel, part, partLabel, lang };
  }
  if (/\.(abap|txt\.abap)$/.test(lower)) {
    return { object: base.replace(/\.abap$/i, '').toUpperCase(), type: 'ABAP', typeLabel: 'ABAP', partLabel: '', lang: 'abap' };
  }
  if (/\.(asddls|ddls|cds|asbdef|asdcls|asddlxs)$/.test(lower)) {
    return { object: base.replace(/\.[^.]+$/, '').toUpperCase(), type: 'CDS', typeLabel: 'CDS', partLabel: '', lang: 'cds' };
  }
  return null;
}
