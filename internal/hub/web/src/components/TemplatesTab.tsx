import { useEffect, useRef, useState } from 'react';
import {
  BusyIndicator,
  Button,
  Label,
  List,
  ListItemStandard,
  MessageStrip,
  Option,
  Select,
  Text,
  TextArea,
  Title,
} from '@ui5/webcomponents-react';
import { apiClient } from '../api/client';
import { useI18n } from '../i18n';
import { kb, usd } from '../lib/format';
import type { ProjectView, SheetUse, TemplateDetail, TemplateKind } from '../types/api';
import type { ConfirmDialogState } from './ConfirmDialog';

interface TemplatesTabProps {
  project: ProjectView;
  onReload: () => Promise<unknown>;
  onToast: (message: string) => void;
  onError: (message: string) => void;
  onConfirm: (confirm: ConfirmDialogState) => void;
}

const message = (err: unknown) => (err instanceof Error ? err.message : String(err));

// TemplatesTab keeps the sample documents of the project, and for each sheet
// of an Excel sample when a new document needs it. Claude reads both.
export function TemplatesTab({ project, onReload, onToast, onError, onConfirm }: TemplatesTabProps) {
  const { L, locale } = useI18n();
  const [open, setOpen] = useState<TemplateDetail | null>(null);
  const [dirty, setDirty] = useState(false);
  const [busy, setBusy] = useState<'' | 'load' | 'save' | 'suggest'>('');
  const fileRef = useRef<HTMLInputElement | null>(null);
  const abortRef = useRef<AbortController | null>(null);

  useEffect(() => {
    setOpen(null);
    setDirty(false);
    return () => abortRef.current?.abort();
  }, [project.dir]);

  const uses: ReadonlyArray<readonly [SheetUse, string]> = [
    ['', L('(chưa chọn)')],
    ['always', L('Luôn có')],
    ['each', L('Mỗi đối tượng một sheet')],
    ['ask', L('Khi chức năng cần')],
    ['never', L('Không dùng')],
  ];

  const load = async (name: string) => {
    setBusy('load');
    try {
      setOpen(await apiClient.getTemplate(project.dir, name));
      setDirty(false);
    } catch (err) {
      onError(message(err));
    } finally {
      setBusy('');
    }
  };

  // leave asks before unsaved notes are lost.
  const leave = (go: () => void) => {
    if (!dirty) return go();
    onConfirm({
      title: L('Bỏ thay đổi chưa lưu?'),
      message: L('Ghi chú vừa sửa của ') + (open?.name ?? '') + L(' chưa được lưu.'),
      confirmLabel: L('Bỏ thay đổi'),
      confirmDesign: 'Negative',
      onConfirm: async () => go(),
    });
  };

  const upload = async (file: File) => {
    try {
      await apiClient.uploadTemplate(project.dir, file);
      onToast(L('Đã lưu ') + file.name);
      await onReload();
      if (/\.xls[xm]$/i.test(file.name)) await load(file.name);
    } catch (err) {
      onError(file.name + ': ' + message(err));
    }
  };

  const pick = (file: File | undefined) => {
    if (!file) return;
    const save = () => void upload(file);
    leave(() => {
      if (!project.templates.some((t) => t.name === file.name)) return save();
      onConfirm({
        title: L('Thay template?'),
        message: file.name + ' — ' + L('Bản đang có được chuyển vào .sap\\templates\\.old. Ghi chú sheet được giữ theo tên sheet.'),
        confirmLabel: L('Thay'),
        onConfirm: async () => save(),
      });
    });
  };

  const save = async () => {
    if (!open) return;
    setBusy('save');
    try {
      await apiClient.saveTemplateNotes(project.dir, open);
      setDirty(false);
      onToast(L('Đã lưu ghi chú của ') + open.name);
      await onReload();
    } catch (err) {
      onError(message(err));
    } finally {
      setBusy('');
    }
  };

  const suggest = async () => {
    if (!open) return;
    const ctl = new AbortController();
    abortRef.current = ctl;
    setBusy('suggest');
    try {
      const d = await apiClient.suggestTemplateNotes(project.dir, open.name, 'sonnet', locale.slice(0, 2), ctl.signal);
      setOpen(d);
      setDirty(true);
      onToast(L('Claude đã soạn ghi chú. Xem lại rồi bấm Lưu.') + (d.cost ? ' ' + usd(d.cost, locale) : ''));
    } catch (err) {
      if (!ctl.signal.aborted) onError(message(err));
    } finally {
      abortRef.current = null;
      setBusy('');
    }
  };

  const retire = (name: string) =>
    onConfirm({
      title: L('Bỏ template'),
      message: name + ' — ' + L('File và ghi chú được chuyển vào .sap\\templates\\.old, không bị xóa hẳn.'),
      confirmLabel: L('Bỏ'),
      confirmDesign: 'Negative',
      onConfirm: async () => {
        try {
          await apiClient.retireTemplate(project.dir, name);
          setOpen(null);
          setDirty(false);
          await onReload();
        } catch (err) {
          onError(message(err));
        }
      },
    });

  const change = (d: Partial<TemplateDetail>) => {
    if (!open) return;
    setOpen({ ...open, ...d });
    setDirty(true);
  };
  const changeSheet = (index: number, d: { use?: SheetUse; note?: string }) =>
    change({ sheets: open?.sheets.map((s) => (s.index === index ? { ...s, ...d } : s)) });

  const input = (
    <input
      ref={fileRef}
      type="file"
      style={{ display: 'none' }}
      onChange={(e) => {
        pick(e.target.files?.[0]);
        e.target.value = '';
      }}
    />
  );

  if (open) {
    return (
      <div className="hubTabPad hubColGap">
        <div className="hubRowBetween hubTplBar">
          <div className="hubRowGap">
            <Button icon="nav-back" design="Transparent" tooltip={L('Quay lại danh sách')} onClick={() => leave(() => { setOpen(null); setDirty(false); })} />
            <Title level="H5">{open.name}</Title>
          </div>
          <div className="hubRowGap hubWrap">
            {open.sheets.length > 0 &&
              (busy === 'suggest' ? (
                <Button icon="stop" design="Negative" onClick={() => abortRef.current?.abort()}>
                  {L('Dừng')}
                </Button>
              ) : (
                <Button
                  icon="ai"
                  disabled={!!busy}
                  tooltip={L('Claude đọc lướt các sheet rồi soạn ghi chú để bạn sửa. Có tốn token.')}
                  onClick={() => void suggest()}
                >
                  {L('Claude soạn ghi chú')}
                </Button>
              ))}
            <Button icon="delete" design="Transparent" disabled={!!busy} tooltip={L('Bỏ template')} onClick={() => retire(open.name)} />
            <Button icon="save" design="Emphasized" disabled={!dirty || !!busy} onClick={() => void save()}>
              {L('Lưu')}
            </Button>
          </div>
        </div>
        {!!open.gone?.length && (
          <MessageStrip design="Critical" hideCloseButton>
            {L('Ghi chú của các sheet không còn trong file sẽ mất khi lưu: ') + open.gone.join(', ')}
          </MessageStrip>
        )}
        <div className="hubTplHead">
          <Label>{L('Loại tài liệu')}</Label>
          <Select value={open.kind} disabled={!!busy} onChange={(e) => change({ kind: (e.detail.selectedOption.value ?? '') as TemplateKind })}>
            <Option value="">{L('(chưa chọn)')}</Option>
            <Option value="BD">{L('BD (thiết kế cơ bản)')}</Option>
            <Option value="DD">{L('DD (thiết kế chi tiết)')}</Option>
            <Option value="other">{L('Khác')}</Option>
          </Select>
          <Label>{L('Ghi chú chung')}</Label>
          <TextArea
            rows={1}
            growing
            growingMaxRows={5}
            value={open.note}
            disabled={!!busy}
            placeholder={L('Ví dụ: chữ tiếng Nhật, thuật ngữ theo sheet 用語集')}
            onInput={(e) => change({ note: e.target.value })}
          />
        </div>
        {busy === 'suggest' && <Text>{L('Claude đang đọc các sheet, thường mất khoảng một phút…')}</Text>}
        <BusyIndicator active={busy === 'suggest'} style={{ display: 'block' }}>
          <div className="hubTplSheets" role="table" aria-label={L('Các sheet của mẫu')}>
            {open.sheets.map((s) => (
              <div key={s.index} className="hubTplRow" role="row">
                <span className="hubTplName" role="cell" title={s.sheet}>
                  {s.index}. {s.sheet}
                  {s.hidden ? ' (' + L('Sheet ẩn') + ')' : ''}
                </span>
                <Select
                  value={s.use}
                  disabled={!!busy}
                  accessibleName={L('Khi nào dùng sheet ') + s.sheet}
                  onChange={(e) => changeSheet(s.index, { use: (e.detail.selectedOption.value ?? '') as SheetUse })}
                >
                  {uses.map(([k, t]) => (
                    <Option key={k} value={k}>
                      {t}
                    </Option>
                  ))}
                </Select>
                <TextArea
                  rows={1}
                  growing
                  growingMaxRows={5}
                  value={s.note}
                  disabled={!!busy}
                  accessibleName={L('Ghi chú cho sheet ') + s.sheet}
                  placeholder={L('Sheet này chứa gì, khi nào cần')}
                  onInput={(e) => changeSheet(s.index, { note: e.target.value })}
                />
              </div>
            ))}
          </div>
        </BusyIndicator>
      </div>
    );
  }

  return (
    <div className="hubTabPad hubColGap">
      <div className="hubRowBetween hubTplBar">
        <Text>
          {L(
            'File mẫu của dự án: BD, DD… Claude dựa vào mẫu và ghi chú từng sheet để viết tài liệu mới. Bấm vào một file Excel để ghi chú.',
          )}
        </Text>
        <Button icon="upload" design="Emphasized" onClick={() => fileRef.current?.click()}>
          {L('Tải mẫu lên')}
        </Button>
        {input}
      </div>
      <BusyIndicator active={busy === 'load'} style={{ display: 'block' }}>
        <List
          noDataText={L('Dự án chưa có template.')}
          onItemClick={(e) => {
            const name = e.detail.item.getAttribute('data-name');
            if (name) void load(name);
          }}
        >
          {project.templates.map((t) => (
            <ListItemStandard
              key={t.name}
              data-name={t.name}
              icon={t.excel ? 'excel-attachment' : 'document'}
              additionalText={t.kind === 'other' ? '' : t.kind}
              description={
                kb(t.size) +
                L(' · cập nhật ') +
                t.modified +
                (t.excel ? ' · ' + (t.noted ? t.noted + L(' sheet có ghi chú') : L('chưa có ghi chú sheet')) : '') +
                (t.old ? ' · ' + t.old + L(' bản trước trong .old') : '')
              }
            >
              {t.name}
            </ListItemStandard>
          ))}
        </List>
      </BusyIndicator>
    </div>
  );
}
