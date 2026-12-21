import { useEffect, useMemo, useRef, useState } from 'react';
import { Button } from '@ui5/webcomponents-react';
import { useI18n } from '../i18n';
import { abapOutline, cdsOutline, tokenize, type Lang, type OutlineNode } from '../lib/abap';

interface CodeViewProps {
  text: string;
  lang: Lang;
}

const KIND_LETTER: Record<OutlineNode['kind'], string> = {
  program: 'P',
  class: 'C',
  classImpl: 'C',
  interface: 'I',
  method: 'M',
  methodImpl: 'M',
  attribute: 'A',
  event: 'E',
  type: 'T',
  form: 'F',
  module: 'D',
  function: 'F',
  macro: 'M',
  block: 'E',
  entity: 'V',
  association: 'A',
  behavior: 'B',
};

function OutlineItem({ node, onPick, active }: { node: OutlineNode; onPick: (line: number) => void; active: number }) {
  const suffix = node.kind === 'classImpl' ? ' (implementation)' : '';
  return (
    <li>
      <button
        type="button"
        className={'hubOutlineItem' + (active === node.line ? ' active' : '')}
        onClick={() => onPick(node.line)}
        title={`${node.name} · ${node.line}`}
      >
        <span className={`hubOutlineIcon k-${node.kind} v-${node.visibility ?? 'none'}`}>
          {KIND_LETTER[node.kind]}
          {node.isStatic && <sup>s</sup>}
        </span>
        <span className="hubOutlineName">
          {node.name}
          {suffix}
        </span>
      </button>
      {node.children.length > 0 && (
        <ul>
          {node.children.map((c, i) => (
            <OutlineItem key={i} node={c} onPick={onPick} active={active} />
          ))}
        </ul>
      )}
    </li>
  );
}

// Source shown as the ABAP editor shows it: line numbers, colours, and for
// ABAP and CDS the outline beside it. Clicking an outline entry goes to its
// line.
export function CodeView({ text, lang }: CodeViewProps) {
  const { L } = useI18n();
  const lines = useMemo(() => tokenize(text, lang), [text, lang]);
  const outline = useMemo(() => (lang === 'abap' ? abapOutline(text) : lang === 'cds' ? cdsOutline(text) : []), [text, lang]);
  const [active, setActive] = useState(0);
  const [showOutline, setShowOutline] = useState(() => localStorage.getItem('hubOutlineHidden') !== '1');
  const bodyRef = useRef<HTMLDivElement>(null);

  useEffect(() => setActive(0), [text]);

  const goTo = (line: number) => {
    setActive(line);
    const el = bodyRef.current?.querySelector<HTMLElement>(`[data-line="${line}"]`);
    el?.scrollIntoView({ block: 'center', behavior: 'smooth' });
  };

  const toggleOutline = () => {
    setShowOutline((v) => {
      localStorage.setItem('hubOutlineHidden', v ? '1' : '0');
      return !v;
    });
  };

  const width = String(lines.length).length;
  return (
    <div className={'hubCode' + (lang === 'plain' ? ' plain' : '')}>
      <div className="hubCodeMain" ref={bodyRef}>
        <div className="hubCodeLines" style={{ ['--gutter' as string]: `${width + 2}ch` }}>
          {lines.map((toks, i) => (
            <div
              key={i}
              data-line={i + 1}
              className={'hubCodeLine' + (active === i + 1 ? ' active' : '')}
              onClick={() => setActive(i + 1)}
            >
              <span className="hubCodeNo">{i + 1}</span>
              <span className="hubCodeText">
                {toks.length === 0
                  ? ' '
                  : toks.map((t, j) =>
                      t.kind === 'text' ? (
                        t.text
                      ) : (
                        <span key={j} className={'tk-' + t.kind}>
                          {t.text}
                        </span>
                      ),
                    )}
              </span>
            </div>
          ))}
        </div>
      </div>
      {outline.length > 0 &&
        (showOutline ? (
          <aside className="hubOutline">
            <div className="hubOutlineHead">
              <span>{L('Outline')}</span>
              <Button design="Transparent" icon="navigation-right-arrow" tooltip={L('Ẩn outline')} onClick={toggleOutline} />
            </div>
            <ul className="hubOutlineTree">
              {outline.map((n, i) => (
                <OutlineItem key={i} node={n} onPick={goTo} active={active} />
              ))}
            </ul>
          </aside>
        ) : (
          <Button className="hubOutlineShow" design="Transparent" icon="navigation-left-arrow" tooltip={L('Hiện outline')} onClick={toggleOutline} />
        ))}
    </div>
  );
}
