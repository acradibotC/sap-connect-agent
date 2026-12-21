import { useCallback, useEffect, useState } from 'react';
import { Icon } from '@ui5/webcomponents-react';
import { apiClient } from '../api/client';
import { useI18n } from '../i18n';
import type { FileEntry } from '../types/api';

interface ProjectFileTreeProps {
  projectDir: string;
  selectedPath: string;
  onOpen: (path: string) => void;
  onHide: () => void;
  // onDelete asks for and deletes an attached file; true when it was deleted.
  onDelete?: (path: string) => Promise<boolean>;
  // refresh changes when files were added or deleted elsewhere: the open
  // folders are read again.
  refresh?: number;
}

// The project's folders as a tree. A folder's entries are fetched the first
// time it is opened; Reload drops what was fetched.
// Files attached in the chat live directly in .sap/inbox; only they can be deleted here.
const isAttachment = (path: string) => /^\.sap\/inbox\/[^/]+$/.test(path);

export function ProjectFileTree({ projectDir, selectedPath, onOpen, onHide, onDelete, refresh }: ProjectFileTreeProps) {
  const { L } = useI18n();
  const [children, setChildren] = useState<Record<string, FileEntry[]>>({});
  const [cut, setCut] = useState<Record<string, boolean>>({});
  const [open, setOpen] = useState<Record<string, boolean>>({ '': true });
  const [loading, setLoading] = useState<Record<string, boolean>>({});
  const [error, setError] = useState('');

  const load = useCallback(
    async (path: string) => {
      setLoading((m) => ({ ...m, [path]: true }));
      try {
        const res = await apiClient.listFiles(projectDir, path);
        setChildren((m) => ({ ...m, [path]: res.entries }));
        setCut((m) => ({ ...m, [path]: !!res.cut }));
        setError('');
      } catch (err) {
        setError(err instanceof Error ? err.message : String(err));
      } finally {
        setLoading((m) => ({ ...m, [path]: false }));
      }
    },
    [projectDir],
  );

  useEffect(() => {
    setChildren({});
    setCut({});
    setOpen({ '': true });
    void load('');
  }, [projectDir, load]);

  const toggle = (path: string) => {
    const next = !open[path];
    setOpen((m) => ({ ...m, [path]: next }));
    if (next && !children[path]) void load(path);
  };

  const reload = () => {
    setChildren({});
    setCut({});
    const opened = Object.keys(open).filter((p) => open[p]);
    for (const p of opened) void load(p);
  };

  useEffect(() => {
    if (refresh) reload();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [refresh]);

  const renderFolder = (path: string, depth: number) => {
    const items = children[path];
    if (!items) {
      return loading[path] ? (
        <div className="hubTreeNote" style={{ paddingLeft: `${depth * 0.9 + 1.6}rem` }}>
          {L('Đang tải…')}
        </div>
      ) : null;
    }
    return (
      <>
        {items.length === 0 && (
          <div className="hubTreeNote" style={{ paddingLeft: `${depth * 0.9 + 1.6}rem` }}>
            {L('(trống)')}
          </div>
        )}
        {items.map((e) => (
          <div key={e.path} className="hubTreeItem">
            <button
              type="button"
              className={`hubTreeRow${!e.dir && e.path === selectedPath ? ' selected' : ''}`}
              style={{ paddingLeft: `${depth * 0.9 + 0.3}rem` }}
              title={e.path}
              onClick={() => (e.dir ? toggle(e.path) : onOpen(e.path))}
            >
              <span className={`hubTreeArrow${e.dir ? '' : ' none'}${open[e.path] ? ' open' : ''}`}>
                {e.dir && <Icon name="slim-arrow-right" />}
              </span>
              <Icon
                className="hubTreeIcon"
                name={e.dir ? (open[e.path] ? 'open-folder' : 'folder') : /\.md$/i.test(e.name) ? 'text' : 'document'}
              />
              <span className="hubTreeName">{e.name}</span>
            </button>
            {!e.dir && onDelete && isAttachment(e.path) && (
              <button
                type="button"
                className="hubTreeDelete"
                title={L('Xóa file đính kèm')}
                aria-label={L('Xóa file đính kèm') + ' ' + e.name}
                onClick={() => void onDelete(e.path)}
              >
                <Icon name="delete" />
              </button>
            )}
            {e.dir && open[e.path] && renderFolder(e.path, depth + 1)}
          </div>
        ))}
        {cut[path] && (
          <div className="hubTreeNote" style={{ paddingLeft: `${depth * 0.9 + 1.6}rem` }}>
            {L('… còn nữa, chưa hiện hết')}
          </div>
        )}
      </>
    );
  };

  return (
    <div className="hubTree">
      <div className="hubTreeHead">
        <span>{L('Thư mục dự án')}</span>
        <span className="hubRowGap">
          <button type="button" className="hubTreeReload" title={L('Tải lại')} onClick={reload}>
            <Icon name="refresh" />
          </button>
          <button type="button" className="hubTreeReload" title={L('Ẩn cây thư mục')} onClick={onHide}>
            <Icon name="navigation-left-arrow" />
          </button>
        </span>
      </div>
      <div className="hubTreeBody">
        {error && <div className="hubTreeNote bad">{error}</div>}
        {renderFolder('', 0)}
      </div>
    </div>
  );
}
