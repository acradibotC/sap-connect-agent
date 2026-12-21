import { useEffect, useMemo, useState } from 'react';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { Button, MessageStrip, Text } from '@ui5/webcomponents-react';
import { apiClient } from '../api/client';
import { useI18n } from '../i18n';
import { abapFile, CLASS_PARTS } from '../lib/abap';
import { kb } from '../lib/format';
import type { FilePreview } from '../types/api';
import { CodeView } from './CodeView';
import { SheetView } from './SheetView';

interface FilePreviewPaneProps {
  projectDir: string;
  path: string;
  onClose: () => void;
}

const CODE_EXT =
  /\.(abap|asddls|asdcls|asbdef|asddlxs|srvdsrv|ddls|cds|xml|json|js|jsx|ts|tsx|go|py|java|sql|yaml|yml|toml|ini|cfg|sh|ps1|bat|cmd|css|scss|html|htm|txt|log|properties)$/i;

function MarkdownBlock({ text }: { text: string }) {
  return (
    <div className="hubMarkdown">
      <Markdown
        remarkPlugins={[remarkGfm]}
        components={{
          a: ({ href, children }) => (
            <a href={href} target="_blank" rel="noreferrer noopener">
              {children}
            </a>
          ),
        }}
      >
        {text}
      </Markdown>
    </div>
  );
}

// dataUrlToBlobUrl turns a base64 data URL into a blob URL: the page's policy
// frames a PDF only from a blob URL.
function dataUrlToBlobUrl(dataUrl: string): string {
  const comma = dataUrl.indexOf(',');
  const mime = /^data:([^;,]+)/.exec(dataUrl)?.[1] ?? 'application/octet-stream';
  const bin = atob(dataUrl.slice(comma + 1));
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  return URL.createObjectURL(new Blob([bytes], { type: mime }));
}

function PdfView({ dataUrl, title }: { dataUrl: string; title: string }) {
  const url = useMemo(() => dataUrlToBlobUrl(dataUrl), [dataUrl]);
  useEffect(() => () => URL.revokeObjectURL(url), [url]);
  return <iframe className="hubPdf" src={url} title={title} />;
}

function ImageView({ dataUrl, title }: { dataUrl: string; title: string }) {
  const { L } = useI18n();
  const [actual, setActual] = useState(false);
  const [dims, setDims] = useState('');
  return (
    <div className="hubImage">
      <div className="hubRowGap">
        <Button design="Transparent" onClick={() => setActual((v) => !v)}>
          {actual ? L('Vừa khung') : L('Kích thước thật')}
        </Button>
        {dims && <Text>{dims}</Text>}
      </div>
      <div className={'hubImageStage' + (actual ? ' actual' : '')}>
        <img
          src={dataUrl}
          alt={title}
          onLoad={(e) => setDims(`${e.currentTarget.naturalWidth} × ${e.currentTarget.naturalHeight} px`)}
          onClick={() => setActual((v) => !v)}
        />
      </div>
    </div>
  );
}

// A project file shown read-only, in the form that suits it: Markdown
// rendered (raw HTML in it is not run), ABAP and CDS as the ABAP editor shows
// them, other code with line numbers, images and PDFs as they are, workbooks
// and CSV files as a grid, Word and PowerPoint files as their text.
export function FilePreviewPane({ projectDir, path, onClose }: FilePreviewPaneProps) {
  const { L } = useI18n();
  const [current, setCurrent] = useState(path);
  const [file, setFile] = useState<FilePreview | null>(null);
  const [error, setError] = useState('');
  const [raw, setRaw] = useState(false);
  const [parts, setParts] = useState<{ path: string; label: string }[]>([]);

  useEffect(() => setCurrent(path), [path]);

  useEffect(() => {
    let live = true;
    setFile(null);
    setError('');
    setRaw(false);
    apiClient
      .readFile(projectDir, current)
      .then((f) => live && setFile(f))
      .catch((err) => live && setError(err instanceof Error ? err.message : String(err)));
    return () => {
      live = false;
    };
  }, [projectDir, current]);

  const abap = abapFile(current);
  const isClass = abap?.type === 'CLAS';

  // A class is several files in abapGit: show them as the editor's tabs.
  useEffect(() => {
    let live = true;
    if (!isClass) {
      setParts([]);
      return;
    }
    const slash = current.lastIndexOf('/');
    const folder = slash >= 0 ? current.slice(0, slash) : '';
    const base = current.slice(slash + 1).toLowerCase();
    const prefix = base.slice(0, base.indexOf('.clas.') + 6);
    apiClient
      .listFiles(projectDir, folder)
      .then((l) => {
        if (!live) return;
        const order = (part?: string) => CLASS_PARTS.findIndex(([p]) => p === (part ?? ''));
        const found = l.entries
          .filter((e) => !e.dir && e.name.toLowerCase().startsWith(prefix) && e.name.toLowerCase().endsWith('.abap'))
          .flatMap((e) => {
            const info = abapFile(e.name);
            return info ? [{ path: e.path, label: info.partLabel, order: order(info.part) }] : [];
          })
          .sort((a, b) => a.order - b.order);
        setParts(found.length > 1 ? found : []);
      })
      .catch(() => live && setParts([]));
    return () => {
      live = false;
    };
  }, [projectDir, current, isClass]);

  const isMd = /\.(md|markdown)$/i.test(current);
  const name = current.split('/').pop() ?? current;
  const asCode = file?.kind === 'text' && !isMd && (!!abap || CODE_EXT.test(current));

  const noteText = (f: FilePreview) => {
    switch (f.note) {
      case 'tooLarge':
        return L('File quá lớn để xem trước.');
      case 'oldOffice':
        return L('Định dạng Office cũ (.xls, .doc, .ppt) chưa xem trước được: lưu lại thành .xlsx, .docx hoặc .pptx.');
      case 'unreadable':
        return L('Không đọc được file này: ') + (f.text ?? '');
      default:
        return L('File này không phải văn bản nên không xem trước được.');
    }
  };

  return (
    <div className="hubPreview">
      <div className="hubPreviewHead">
        <div className="hubPreviewTitle">
          {abap && (
            <span className="hubObjBadge" title={abap.typeLabel}>
              {abap.type}
            </span>
          )}
          <Text className="hubMono hubPreviewPath" title={current}>
            {abap ? abap.object : current}
          </Text>
          {abap && <Text className="hubPreviewSub">{[abap.typeLabel, abap.partLabel].filter(Boolean).join(' · ')}</Text>}
          {file && <Text className="hubPreviewSub">{kb(file.size)}</Text>}
        </div>
        <div className="hubRowGap">
          {isMd && file?.text !== undefined && (
            <Button design="Transparent" onClick={() => setRaw((v) => !v)}>
              {raw ? L('Xem dạng trình bày') : L('Xem mã nguồn')}
            </Button>
          )}
          <Button design="Transparent" icon="decline" tooltip={L('Đóng')} onClick={onClose} />
        </div>
      </div>
      {parts.length > 0 && (
        <div className="hubEditorTabs" role="tablist">
          {parts.map((p) => (
            <button
              key={p.path}
              type="button"
              role="tab"
              aria-selected={p.path === current}
              className={'hubEditorTab' + (p.path === current ? ' active' : '')}
              onClick={() => setCurrent(p.path)}
            >
              {p.label}
            </button>
          ))}
        </div>
      )}
      <div className={'hubPreviewBody' + (asCode || (isMd && raw) ? ' code' : '') + (file?.kind === 'pdf' ? ' pdf' : '')}>
        {error && (
          <MessageStrip design="Negative" hideCloseButton>
            {error}
          </MessageStrip>
        )}
        {!file && !error && <Text>{L('Đang tải…')}</Text>}
        {file?.kind === 'binary' && (
          <MessageStrip design="Information" hideCloseButton>
            {noteText(file)}
          </MessageStrip>
        )}
        {file?.cut && file.kind === 'text' && (
          <MessageStrip design="Critical" hideCloseButton>
            {L('File lớn hơn 1 MB: chỉ hiện phần đầu.')}
          </MessageStrip>
        )}
        {file?.kind === 'text' &&
          file.text !== undefined &&
          (isMd && !raw ? (
            <MarkdownBlock text={file.text} />
          ) : asCode || isMd ? (
            <CodeView text={file.text} lang={abap && !isMd ? abap.lang : 'plain'} />
          ) : (
            <pre className="hubPreviewText">{file.text}</pre>
          ))}
        {file?.kind === 'image' && file.dataUrl && <ImageView dataUrl={file.dataUrl} title={name} />}
        {file?.kind === 'pdf' && file.dataUrl && <PdfView dataUrl={file.dataUrl} title={name} />}
        {file?.kind === 'sheet' && file.sheets && <SheetView sheets={file.sheets} />}
        {file?.kind === 'document' && file.text !== undefined && (
          <>
            <MessageStrip design="Information" hideCloseButton>
              {L('Chỉ hiện phần chữ: hình ảnh và định dạng không có ở đây.')}
            </MessageStrip>
            <MarkdownBlock text={file.text} />
          </>
        )}
      </div>
    </div>
  );
}
