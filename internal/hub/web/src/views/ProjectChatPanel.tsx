import { useCallback, useEffect, useRef, useState } from 'react';
import {
  Button,
  Icon,
  MessageStrip,
  Option,
  Select,
  Text,
  TextArea,
  Title,
} from '@ui5/webcomponents-react';
import { apiClient } from '../api/client';
import { ProposalCard } from '../components/ProposalCard';
import { useI18n } from '../i18n';
import { allTok, modelName, plain, tok, usd } from '../lib/format';
import type { ChatModel, ProjectView, ProposalView, TokenSum } from '../types/api';

interface AttachedFile {
  name: string;
  path: string;
  text?: string;
  check?: string[];
}

type NewLogEntry =
  | { kind: 'me' | 'ai' | 'step' | 'step-bad'; text: string }
  | { kind: 'proposal'; proposalId: string; title: string };

type LogEntry = NewLogEntry & { id: string };

interface CumulativeUsage extends TokenSum {
  session: string;
  n: number;
}

interface ProjectChatPanelProps {
  project: ProjectView;
  decidedMap: Record<string, string>;
  onBusyChange: (busy: boolean) => void;
  onReloadProject: () => Promise<ProjectView | null>;
  onDecideProposal: (proposal: ProposalView, accept: boolean) => Promise<void>;
  // onDeleteAttachment asks, then deletes an attached file from .sap/inbox.
  onDeleteAttachment: (path: string) => Promise<boolean>;
  // onFilesChanged says a file was saved into the project.
  onFilesChanged: () => void;
}

let entryCounter = 0;
function nextId(): string {
  entryCounter += 1;
  return `chat-${entryCounter}`;
}

export function ProjectChatPanel({
  project,
  decidedMap,
  onBusyChange,
  onReloadProject,
  onDecideProposal,
  onDeleteAttachment,
  onFilesChanged,
}: ProjectChatPanelProps) {
  const { L, locale } = useI18n();
  const [model, setModel] = useState<ChatModel>('sonnet');
  const [input, setInput] = useState('');
  const [busy, setBusy] = useState(false);
  const [files, setFiles] = useState<AttachedFile[]>([]);
  const [entries, setEntries] = useState<LogEntry[]>([]);
  const [usageText, setUsageText] = useState('');

  const sessionRef = useRef('');
  const totalRef = useRef<CumulativeUsage | null>(null);
  const abortRef = useRef<AbortController | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const logRef = useRef<HTMLDivElement | null>(null);
  const dirRef = useRef(project.dir);

  const scrollToBottom = useCallback(() => {
    setTimeout(() => {
      if (logRef.current) {
        logRef.current.scrollTop = logRef.current.scrollHeight;
      }
    }, 0);
  }, []);

  const resetChat = useCallback(() => {
    if (abortRef.current) {
      abortRef.current.abort();
      abortRef.current = null;
    }
    sessionRef.current = '';
    totalRef.current = null;
    setBusy(false);
    onBusyChange(false);
    setFiles([]);
    setUsageText('');
    setEntries([
      {
        id: nextId(),
        kind: 'ai',
        text: L(
          'Chào bạn. Mình giúp thêm hoặc sửa quy tắc, lưu ý, skill và template của dự án này. Mỗi thay đổi mình soạn thành đề xuất để bạn duyệt.',
        ),
      },
    ]);
  }, [L, onBusyChange]);

  useEffect(() => {
    dirRef.current = project.dir;
    resetChat();
  }, [project.dir, resetChat]);

  useEffect(() => {
    scrollToBottom();
  }, [entries, scrollToBottom]);

  useEffect(() => {
    return () => {
      abortRef.current?.abort();
    };
  }, []);

  const appendEntry = (entry: NewLogEntry) => {
    const id = nextId();
    setEntries((prev) => [...prev, { ...entry, id }]);
    return id;
  };

  const [dragOver, setDragOver] = useState(false);
  const dragDepth = useRef(0);
  const hasFiles = (e: React.DragEvent) => Array.from(e.dataTransfer.types).includes('Files');

  const handleUploadFiles = async (fileList: FileList | null) => {
    if (!fileList || fileList.length === 0) return;
    for (const file of Array.from(fileList)) {
      const waitId = appendEntry({ kind: 'step', text: L('Đang tải ') + file.name + '…' });
      try {
        const res = await apiClient.uploadFile(project.dir, file);
        setFiles((prev) => [...prev.filter((f) => f.path !== res.path), { name: file.name, path: res.path, text: res.text, check: res.check }]);
        onFilesChanged();
        const doneText =
          L('✓ Đã lưu ') +
          res.path +
          (res.text ? L(' (kèm bản chữ cho Claude đọc)') : '') +
          (res.check?.length ? L(' · nên đối chiếu ảnh: ') + res.check.join(', ') : '') +
          (res.warning ? ' · ' + res.warning : '');
        setEntries((prev) =>
          prev.map((item) => (item.id === waitId ? { ...item, text: doneText } : item)),
        );
      } catch (err) {
        const errText = '✗ ' + file.name + ': ' + (err instanceof Error ? err.message : String(err));
        setEntries((prev) =>
          prev.map((item) =>
            item.id === waitId ? { id: waitId, kind: 'step-bad', text: errText } : item,
          ),
        );
      }
    }
    if (fileInputRef.current) fileInputRef.current.value = '';
  };

  const checkSheets = async (file: AttachedFile) => {
    if (busy) return;
    const ctl = new AbortController();
    abortRef.current = ctl;
    setBusy(true);
    onBusyChange(true);
    try {
      await apiClient.checkSheets(
        project.dir,
        file.path,
        model,
        locale.slice(0, 2),
        (e) => {
          if (e.t === 'step') {
            appendEntry({
              kind: 'step',
              text:
                e.name === 'print'
                  ? L('· Excel đang chụp ảnh các sheet cần xem: ') + (e.text || '')
                  : L('· Claude đang so ảnh với bản chữ, số sheet: ') + (e.text || ''),
            });
          } else if (e.t === 'sheet') {
            const bad = (e.text || '').startsWith('✗');
            appendEntry({
              kind: bad ? 'step-bad' : 'step',
              text: bad
                ? '✗ ' + (e.name || '') + ': ' + (e.text || '').slice(1).trim()
                : '✓ ' + (e.name || '') + L(' · điểm lệch: ') + (e.text || '0') + ' · ' + (e.files || []).join(', '),
            });
          } else if (e.t === 'error') {
            appendEntry({
              kind: 'step-bad',
              text: '✗ ' + (e.text === 'stopped' ? L('Đã dừng.') : e.text || L('Lỗi không rõ')),
            });
          } else if (e.t === 'done') {
            appendEntry({
              kind: 'step',
              text:
                L('✓ Đối chiếu xong. Kết quả ghi ở cuối file của từng sheet; bản chữ không bị sửa.') +
                (e.cost ? ' · ' + usd(e.cost, locale) + L(' (ước tính theo giá API)') : ''),
            });
          }
        },
        ctl.signal,
      );
    } catch (err) {
      const stopped = err instanceof Error && err.name === 'AbortError';
      appendEntry({
        kind: 'step-bad',
        text: stopped ? L('✗ Đã dừng.') : '✗ ' + (err instanceof Error ? err.message : String(err)),
      });
    } finally {
      abortRef.current = null;
      setBusy(false);
      onBusyChange(false);
      onFilesChanged();
    }
  };

  const sendChat = async (rawText: string) => {
    const text = rawText.trim();
    if (!text || busy) return;

    const currentFiles = files;
    const fileLines = currentFiles.map((f) =>
      f.text ? f.path + L(' (đọc bản chữ ') + f.text + ')' : f.path,
    );
    const message =
      fileLines.length > 0
        ? text + L('\n\nFile đính kèm:\n') + fileLines.map((x) => '- ' + x).join('\n')
        : text;

    appendEntry({
      kind: 'me',
      text:
        text +
        (currentFiles.length > 0
          ? '\n📎 ' + currentFiles.map((f) => f.name).join(', ')
          : ''),
    });
    setInput('');
    setFiles([]);

    const beforeIds = new Set(project.proposals.map((p) => p.id));
    const startedDir = project.dir;
    const ctl = new AbortController();
    abortRef.current = ctl;
    setBusy(true);
    onBusyChange(true);

    let waitId: string | null = appendEntry({ kind: 'step', text: L('Claude đang làm…') });
    const removeWait = () => {
      if (waitId) {
        const idToRemove = waitId;
        waitId = null;
        setEntries((prev) => prev.filter((item) => item.id !== idToRemove));
      }
    };

    const toolWords: Record<string, string> = {
      Read: L('Đọc'),
      Glob: L('Tìm file'),
      Grep: L('Tìm trong file'),
      Write: L('Ghi'),
    };

    try {
      await apiClient.streamChat(
        startedDir,
        { message, session: sessionRef.current, model },
        (e) => {
          if (e.t === 'session') {
            sessionRef.current = e.text || '';
            return;
          }
          removeWait();
          if (e.t === 'text') {
            appendEntry({ kind: 'ai', text: plain(e.text) });
          } else if (e.t === 'tool') {
            appendEntry({
              kind: 'step',
              text: '· ' + (toolWords[e.name || ''] || e.name || '') + ' ' + (e.text || ''),
            });
          } else if (e.t === 'denied') {
            appendEntry({
              kind: 'step-bad',
              text:
                e.text === 'denied'
                  ? L('✗ Không được phép: ') + (e.name || '')
                  : '✗ ' + (e.name || '') + ': ' + (e.text || L('lỗi')),
            });
          } else if (e.t === 'guard') {
            appendEntry({
              kind: 'step-bad',
              text:
                L('✗ Claude đã đổi file ngoài đề xuất; trang đã trả lại như cũ: ') +
                (e.files || []).join(', '),
            });
          } else if (e.t === 'error') {
            appendEntry({
              kind: 'step-bad',
              text: '✗ ' + (e.text === 'stopped' ? L('Đã dừng.') : e.text || L('Lỗi không rõ')),
            });
          } else if (e.t === 'done' && e.usage) {
            const keys = ['in', 'out', 'cacheRead', 'cacheWrite', 'cost'] as const;
            const cum = e.usage;
            const prev = totalRef.current;
            const same =
              !!prev &&
              prev.session === sessionRef.current &&
              keys.every((k) => (cum[k] || 0) >= prev[k]);
            const turn: TokenSum = { in: 0, out: 0, cacheRead: 0, cacheWrite: 0, cost: 0 };
            for (const k of keys) {
              turn[k] = (cum[k] || 0) - (same && prev ? prev[k] : 0);
            }
            const modelsStr = (e.model || '')
              .split(', ')
              .filter(Boolean)
              .map(modelName)
              .join(', ');
            appendEntry({
              kind: 'step',
              text:
                '✓ ' +
                modelsStr +
                L(' · vào ') +
                tok(turn.in, locale, L) +
                L(' · ra ') +
                tok(turn.out, locale, L) +
                L(' · cache đọc ') +
                tok(turn.cacheRead, locale, L) +
                L(' · cache ghi ') +
                tok(turn.cacheWrite, locale, L) +
                ' · ' +
                usd(turn.cost, locale),
            });
            const nextTotal: CumulativeUsage = {
              session: sessionRef.current,
              n: (prev ? prev.n : 0) + 1,
              in: (cum.in || 0) + (same || !prev ? 0 : prev.in),
              out: (cum.out || 0) + (same || !prev ? 0 : prev.out),
              cacheRead: (cum.cacheRead || 0) + (same || !prev ? 0 : prev.cacheRead),
              cacheWrite: (cum.cacheWrite || 0) + (same || !prev ? 0 : prev.cacheWrite),
              cost: (cum.cost || 0) + (same || !prev ? 0 : prev.cost),
            };
            totalRef.current = nextTotal;
            setUsageText(
              L('Cuộc này: ') +
                nextTotal.n +
                L(' lượt · ') +
                tok(allTok(nextTotal), locale, L) +
                L(' token · ') +
                usd(nextTotal.cost, locale) +
                L(' (ước tính theo giá API)'),
            );
          }
        },
        ctl.signal,
      );
    } catch (err) {
      removeWait();
      const isAbort = err instanceof Error && err.name === 'AbortError';
      appendEntry({
        kind: 'step-bad',
        text: isAbort
          ? L('✗ Đã dừng.')
          : '✗ ' + (err instanceof Error ? err.message : String(err)),
      });
    } finally {
      removeWait();
      abortRef.current = null;
      setBusy(false);
      onBusyChange(false);
      if (dirRef.current === startedDir) {
        const updated = await onReloadProject();
        if (updated) {
          const addedProps = updated.proposals.filter((p) => !beforeIds.has(p.id));
          for (const p of addedProps) {
            appendEntry({
              kind: 'proposal',
              proposalId: p.id,
              title: p.title || p.id,
            });
          }
        }
      }
    }
  };

  const quickPrompts: ReadonlyArray<readonly [string, string]> = [
    [
      L('Lấy quy tắc từ file đính kèm'),
      L(
        'Đọc file đính kèm và so với bộ quy tắc hiện có. Đề xuất các quy tắc còn thiếu hoặc khác, mỗi quy tắc một đề xuất.',
      ),
    ],
    [
      L('Soạn skill viết BD/DD'),
      L(
        'Soạn một skill cho việc viết BD/DD của dự án này, dựa trên docs.md và các file BD/DD đang có.',
      ),
    ],
    [
      L('Bộ quy tắc đang có những gì?'),
      L('Tóm tắt ngắn bộ quy tắc, skill và template hiện có của dự án.'),
    ],
  ];

  return (
    <div
      className={`hubChatPanel${dragOver ? ' dropping' : ''}`}
      onDragEnter={(e) => {
        if (!hasFiles(e)) return;
        e.preventDefault();
        dragDepth.current += 1;
        setDragOver(true);
      }}
      onDragOver={(e) => {
        if (!hasFiles(e)) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = busy ? 'none' : 'copy';
      }}
      onDragLeave={() => {
        dragDepth.current = Math.max(0, dragDepth.current - 1);
        if (dragDepth.current === 0) setDragOver(false);
      }}
      onDrop={(e) => {
        if (!hasFiles(e)) return;
        e.preventDefault();
        dragDepth.current = 0;
        setDragOver(false);
        if (!busy) void handleUploadFiles(e.dataTransfer.files);
      }}
    >
      {dragOver && (
        <div className="hubChatDrop">
          {busy ? L('Claude đang trả lời: chờ xong rồi thả file.') : L('Thả file vào đây để đính kèm')}
        </div>
      )}
      <div className="hubChatHead">
        <Title level="H5" className="hubChatTitle">
          {'Claude · ' + project.name}
        </Title>
        <div className="hubRowGap">
          <Select
            disabled={busy}
            style={{ width: '7.5rem' }}
            onChange={(e) => {
              const k = e.detail.selectedOption?.dataset.key as ChatModel | undefined;
              if (k) setModel(k);
            }}
          >
            <Option data-key="sonnet" selected={model === 'sonnet'}>
              Sonnet
            </Option>
            <Option data-key="opus" selected={model === 'opus'}>
              Opus
            </Option>
            <Option data-key="haiku" selected={model === 'haiku'}>
              Haiku
            </Option>
          </Select>
          <Button design="Transparent" disabled={busy} onClick={resetChat}>
            {L('Cuộc mới')}
          </Button>
        </div>
      </div>

      <div className="hubChatBody">
        <MessageStrip design="Information" hideCloseButton>
          {L(
            'Claude chạy trên máy bạn, bằng tài khoản Claude của bạn. Claude chỉ đọc thư mục dự án và soạn đề xuất: không sửa quy tắc, không gọi SAP, không chạy lệnh. Mọi thay đổi chờ bạn duyệt.',
          )}
        </MessageStrip>

        {usageText && <Text className="hubHint">{usageText}</Text>}

        <div ref={logRef} className="hubChatLog">
          {entries.map((entry) => {
            if (entry.kind === 'proposal') {
              const liveProp = project.proposals.find((p) => p.id === entry.proposalId);
              if (liveProp) {
                return (
                  <div key={entry.id} style={{ alignSelf: 'stretch' }}>
                    <ProposalCard
                      proposal={liveProp}
                      scopes={project.scopes}
                      onDecide={onDecideProposal}
                    />
                  </div>
                );
              }
              return (
                <div key={entry.id} className="hubStep">
                  {'✓ ' + (decidedMap[entry.proposalId] || L('Đã xử lý')) + ': ' + entry.title}
                </div>
              );
            }
            if (entry.kind === 'me') {
              return (
                <div key={entry.id} className="hubMsg me">
                  {entry.text}
                </div>
              );
            }
            if (entry.kind === 'ai') {
              return (
                <div key={entry.id} className="hubMsg ai">
                  {entry.text}
                </div>
              );
            }
            return (
              <div
                key={entry.id}
                className={`hubStep ${entry.kind === 'step-bad' ? 'bad' : ''}`}
              >
                {entry.text}
              </div>
            );
          })}
        </div>

        <div className="hubRowGap hubWrap">
          {quickPrompts.map(([label, prompt]) => (
            <Button
              key={label}
              design="Transparent"
              disabled={busy}
              onClick={() => void sendChat(prompt)}
            >
              {label}
            </Button>
          ))}
        </div>

        {files.length > 0 && (
          <div className="hubRowGap hubWrap">
            {files.map((f) => (
              <span key={f.path} className="hubAttachChip" title={f.path}>
                <Icon name="attachment" className="hubAttachIcon" />
                <span className="hubAttachName">{f.name}</span>
                {!!f.check?.length && (
                  <Button
                    design="Transparent"
                    icon="compare"
                    disabled={busy}
                    tooltip={
                      L('Excel trên máy này chụp ảnh các sheet dưới đây rồi Claude so với bản chữ. Có tốn token. ') +
                      f.check.join(', ')
                    }
                    onClick={() => void checkSheets(f)}
                  >
                    {L('Đối chiếu ảnh') + ' (' + f.check.length + ')'}
                  </Button>
                )}
                <Button
                  design="Transparent"
                  icon="decline"
                  tooltip={L('Bỏ khỏi tin nhắn (file vẫn giữ trong .sap/inbox)')}
                  onClick={() => setFiles((prev) => prev.filter((x) => x.path !== f.path))}
                />
                <Button
                  design="Transparent"
                  icon="delete"
                  className="hubAttachDelete"
                  tooltip={L('Xóa file đính kèm')}
                  onClick={async () => {
                    if (await onDeleteAttachment(f.path)) setFiles((prev) => prev.filter((x) => x.path !== f.path));
                  }}
                />
              </span>
            ))}
          </div>
        )}

        <TextArea
          rows={3}
          value={input}
          placeholder={L('Ví dụ: Value help mới phải kết thúc bằng _VH') + L(' · Enter để gửi, Shift+Enter xuống dòng, kéo file vào để đính kèm')}
          style={{ width: '100%' }}
          onInput={(e) => setInput(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              if (!busy) void sendChat(input);
            }
          }}
        />

        <div className="hubRowBetween">
          <input
            ref={fileInputRef}
            type="file"
            multiple
            style={{ display: 'none' }}
            onChange={(e) => void handleUploadFiles(e.target.files)}
          />
          <Button
            icon="attachment"
            disabled={busy}
            onClick={() => fileInputRef.current?.click()}
          >
            {L('Đính kèm file')}
          </Button>
          <Button
            design={busy ? 'Negative' : 'Emphasized'}
            icon={busy ? 'stop' : 'paper-plane'}
            onClick={() => {
              if (busy) abortRef.current?.abort();
              else void sendChat(input);
            }}
          >
            {busy ? L('Dừng') : L('Gửi')}
          </Button>
        </div>
      </div>
    </div>
  );
}
