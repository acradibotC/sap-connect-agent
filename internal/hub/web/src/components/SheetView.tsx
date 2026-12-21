import { useMemo, useState } from 'react';
import { Button, MessageStrip } from '@ui5/webcomponents-react';
import { useI18n } from '../i18n';
import type { SheetGrid } from '../types/api';

const PAGE_ROWS = 300;

// colName gives the spreadsheet name of a zero-based column: 0 → A, 26 → AA.
export function colName(i: number): string {
  let s = '';
  for (let n = i + 1; n > 0; n = Math.floor((n - 1) / 26)) s = String.fromCharCode(65 + ((n - 1) % 26)) + s;
  return s;
}

// A workbook or CSV file as a grid: one tab per sheet, column letters and row
// numbers as in Excel, merged cells merged. Long sheets show in pages.
export function SheetView({ sheets }: { sheets: SheetGrid[] }) {
  const { L } = useI18n();
  const first = Math.max(0, sheets.findIndex((s) => !s.hidden));
  const [index, setIndex] = useState(first);
  const [limit, setLimit] = useState(PAGE_ROWS);
  const sheet = sheets[Math.min(index, sheets.length - 1)];

  // For each merge: its top-left cell gets the spans, the others are hidden.
  const { spans, covered } = useMemo(() => {
    const spans = new Map<string, { rs: number; cs: number }>();
    const covered = new Set<string>();
    for (const m of sheet?.merges ?? []) {
      spans.set(`${m.r},${m.c}`, { rs: m.rs, cs: m.cs });
      for (let r = m.r; r < m.r + m.rs; r++)
        for (let c = m.c; c < m.c + m.cs; c++) if (r !== m.r || c !== m.c) covered.add(`${r},${c}`);
    }
    return { spans, covered };
  }, [sheet]);

  if (!sheet) return null;
  const cols = sheet.rows.reduce((n, r) => Math.max(n, r.length), 0);
  const rows = sheet.rows.slice(0, limit);

  return (
    <div className="hubSheet">
      {sheets.length > 1 && (
        <div className="hubSheetTabs" role="tablist">
          {sheets.map((s, i) => (
            <button
              key={i}
              type="button"
              role="tab"
              aria-selected={i === index}
              className={'hubSheetTab' + (i === index ? ' active' : '') + (s.hidden ? ' hidden' : '')}
              onClick={() => {
                setIndex(i);
                setLimit(PAGE_ROWS);
              }}
              title={s.hidden ? L('Sheet ẩn') : s.name}
            >
              {s.name}
            </button>
          ))}
        </div>
      )}
      {sheet.cut && (
        <MessageStrip design="Critical" hideCloseButton>
          {L('Sheet quá lớn: chỉ hiện 3.000 dòng và 256 cột đầu.')}
        </MessageStrip>
      )}
      {sheet.rows.length === 0 ? (
        <MessageStrip design="Information" hideCloseButton>
          {L('Sheet này không có ô nào có dữ liệu.')}
        </MessageStrip>
      ) : (
        <div className="hubSheetScroll">
          <table className="hubSheetGrid">
            <thead>
              <tr>
                <th className="corner" />
                {Array.from({ length: cols }, (_, c) => (
                  <th key={c}>{colName(c)}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map((row, r) => (
                <tr key={r}>
                  <th>{r + 1}</th>
                  {Array.from({ length: cols }, (_, c) => {
                    const key = `${r},${c}`;
                    if (covered.has(key)) return null;
                    const span = spans.get(key);
                    const v = row[c] ?? '';
                    return (
                      <td
                        key={c}
                        rowSpan={span ? Math.min(span.rs, rows.length - r) : undefined}
                        colSpan={span?.cs}
                        className={/^-?[\d,.]+%?$/.test(v) ? 'num' : undefined}
                        title={v.length > 40 ? v : undefined}
                      >
                        {v}
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {sheet.rows.length > limit && (
        <div className="hubRowGap">
          <Button onClick={() => setLimit((n) => n + PAGE_ROWS)}>
            {L('Hiện thêm dòng')} ({limit} / {sheet.rows.length})
          </Button>
        </div>
      )}
    </div>
  );
}
