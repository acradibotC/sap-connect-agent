import { useEffect, useState } from 'react';
import {
  Bar,
  Button,
  CheckBox,
  Dialog,
  Input,
  Label,
  MessageStrip,
  Option,
  Select,
  Text,
  TextArea,
  Title,
} from '@ui5/webcomponents-react';
import { apiClient } from '../api/client';
import { useI18n } from '../i18n';
import { getAuthLabels, getKinds } from '../lib/format';
import type { HubState, System } from '../types/api';
import { PackagePickerDialog } from './PackagePickerDialog';

interface SystemFormDialogProps {
  open: boolean;
  system: System | null;
  hubState: HubState;
  onSaved: (toastMessage: string) => Promise<void> | void;
  onWinCredError: (title: string, message: string) => Promise<void> | void;
  onClose: () => void;
}

interface FormFields {
  id: string;
  name: string;
  kind: string;
  client: string;
  url: string;
  auth: string;
  user: string;
  language: string;
  cookieFile: string;
  keepassxcUrl: string;
  credentialCacheHours: string;
  insecure: boolean;
  readOnly: boolean;
  blockFreeSQL: boolean;
  enableTransports: boolean;
  allowTransportableEdits: boolean;
  allowedPackages: string;
  guiLogonEntry: string;
  notes: string;
  disabled: boolean;
  projects: string;
}

function initialFields(s: System | null, wincredSupported: boolean): FormFields {
  const v: Partial<System> = s || {
    kind: 's4-public',
    auth: wincredSupported ? 'wincred' : 'keepassxc',
    blockFreeSQL: true,
  };
  return {
    id: v.id || '',
    name: v.name || '',
    kind: v.kind || 's4-public',
    client: v.client || '',
    url: v.url || '',
    auth: v.auth || 'keepassxc',
    user: v.user || '',
    language: v.language || '',
    cookieFile: v.cookieFile || '',
    keepassxcUrl: v.keepassxcUrl || '',
    credentialCacheHours: v.credentialCacheHours ? String(v.credentialCacheHours) : '',
    insecure: !!v.insecure,
    readOnly: !!v.readOnly,
    blockFreeSQL: !!v.blockFreeSQL,
    enableTransports: !!v.enableTransports,
    allowTransportableEdits: !!v.allowTransportableEdits,
    allowedPackages: (v.allowedPackages || []).join(', '),
    guiLogonEntry: v.guiLogonEntry || '',
    notes: v.notes || '',
    disabled: !!v.disabled,
    projects: (v.projects || []).join('\n'),
  };
}

export function SystemFormDialog({
  open,
  system,
  hubState,
  onSaved,
  onWinCredError,
  onClose,
}: SystemFormDialogProps) {
  const { L } = useI18n();
  const [f, setF] = useState<FormFields>(() =>
    initialFields(system, hubState.wincredSupported),
  );
  // Password lives strictly in dialog-local state: never part of System, never persisted,
  // never logged, and cleared immediately after sending or closing.
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const [pickerOpen, setPickerOpen] = useState(false);

  const pwSaved = !!(system && hubState.wincred?.[system.id]);

  useEffect(() => {
    if (open) {
      setF(initialFields(system, hubState.wincredSupported));
      setPassword('');
      setError('');
      setPickerOpen(false);
    } else {
      setPassword('');
    }
  }, [open, system, hubState.wincredSupported]);

  useEffect(() => {
    return () => {
      setPassword('');
    };
  }, []);

  if (!open) return null;

  const kinds = getKinds(L);
  const auths = getAuthLabels(L);

  const handleClose = () => {
    setPassword('');
    onClose();
  };

  const handleSave = async () => {
    setError('');
    const out: System = {
      id: f.id.trim(),
      name: f.name.trim(),
      kind: f.kind,
      client: f.client.trim(),
      url: f.url.trim(),
      auth: f.auth,
      user: f.user.trim(),
      language: f.language.trim(),
      cookieFile: f.cookieFile.trim(),
      keepassxcUrl: f.keepassxcUrl.trim(),
      credentialCacheHours: Number(String(f.credentialCacheHours).replace(',', '.')) || 0,
      insecure: f.insecure,
      readOnly: f.readOnly,
      blockFreeSQL: f.blockFreeSQL,
      enableTransports: f.enableTransports,
      allowTransportableEdits: f.allowTransportableEdits,
      allowedPackages: f.allowedPackages
        .split(',')
        .map((x) => x.trim())
        .filter(Boolean),
      guiLogonEntry: f.guiLogonEntry.trim(),
      notes: f.notes.trim(),
      disabled: f.disabled,
      projects: f.projects
        .split('\n')
        .map((x) => x.trim())
        .filter(Boolean),
    };

    const secret = password;
    const sameWinCredIdentity =
      !!system &&
      system.id === out.id &&
      pwSaved &&
      (system.url || '') === (out.url || '') &&
      (system.client || '') === (out.client || '') &&
      (system.user || '').toUpperCase() === (out.user || '').toUpperCase();

    if (out.auth === 'wincred' && out.url && !secret && !sameWinCredIdentity) {
      setError(L('Hệ thống dùng Windows Credential Manager cần nhập mật khẩu một lần.'));
      return;
    }

    setSaving(true);
    try {
      await apiClient.saveSystem(out, system?.id);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setSaving(false);
      return;
    }

    // Clear password field immediately after system save, before any further step.
    setPassword('');

    if (out.auth === 'wincred' && out.url && secret) {
      try {
        await apiClient.setWinCred(out.id, secret);
        setSaving(false);
        await onSaved(L('Đã lưu mật khẩu của ') + out.id);
        return;
      } catch (err) {
        setSaving(false);
        await onWinCredError(
          L('Đã lưu hệ thống nhưng chưa lưu được mật khẩu: ') + out.id,
          err instanceof Error ? err.message : String(err),
        );
        return;
      }
    }

    setSaving(false);
    await onSaved(L('Đã lưu ') + out.id);
  };

  return (
    <>
      <Dialog
        open
        headerText={system ? L('Sửa ') + system.id : L('Thêm hệ thống')}
        resizable
        draggable
        onClose={handleClose}
        style={{ width: '56rem', maxWidth: '96vw' }}
        footer={
          <Bar
            design="Footer"
            endContent={
              <div className="hubRowGap">
                <Button design="Emphasized" disabled={saving} onClick={() => void handleSave()}>
                  {L('Lưu')}
                </Button>
                <Button design="Transparent" disabled={saving} onClick={handleClose}>
                  {L('Hủy')}
                </Button>
              </div>
            }
          />
        }
      >
        <div className="hubColGap">
          {error && (
            <MessageStrip design="Negative" hideCloseButton>
              {error}
            </MessageStrip>
          )}

          <Title level="H5">{L('Hệ thống')}</Title>
          <div className="hubFormGrid">
            <Label required showColon>
              {L('Mã (dùng trong Claude)')}
            </Label>
            <Input
              value={f.id}
              placeholder="vd: devsys, prodsys-a"
              style={{ width: '100%' }}
              onInput={(e) => setF((p) => ({ ...p, id: e.target.value }))}
            />

            <Label showColon>{L('Tên hiển thị')}</Label>
            <Input
              value={f.name}
              style={{ width: '100%' }}
              onInput={(e) => setF((p) => ({ ...p, name: e.target.value }))}
            />

            <Label showColon>{L('Loại hệ thống')}</Label>
            <Select
              style={{ width: '100%' }}
              onChange={(e) => {
                const key = e.detail.selectedOption?.dataset.key;
                if (key) setF((p) => ({ ...p, kind: key }));
              }}
            >
              {Object.entries(kinds).map(([k, meta]) => (
                <Option key={k} data-key={k} selected={f.kind === k}>
                  {meta.label}
                </Option>
              ))}
            </Select>

            <Label showColon>{L('Client')}</Label>
            <Input
              value={f.client}
              maxlength={3}
              placeholder="100"
              style={{ width: '100%' }}
              onInput={(e) => setF((p) => ({ ...p, client: e.target.value }))}
            />

            <Label showColon>{L('URL ADT')}</Label>
            <Input
              value={f.url}
              placeholder={L('https://… (để trống nếu chỉ dùng SAP GUI)')}
              style={{ width: '100%' }}
              onInput={(e) => setF((p) => ({ ...p, url: e.target.value }))}
            />
          </div>

          <Title level="H5" className="hubSectionHeading">
            {L('Đăng nhập')}
          </Title>
          <div className="hubFormGrid">
            <Label showColon>{L('Cách đăng nhập')}</Label>
            <Select
              style={{ width: '100%' }}
              onChange={(e) => {
                const key = e.detail.selectedOption?.dataset.key;
                if (key) setF((p) => ({ ...p, auth: key }));
              }}
            >
              {Object.entries(auths).map(([k, label]) => (
                <Option key={k} data-key={k} selected={f.auth === k}>
                  {label}
                </Option>
              ))}
            </Select>

            <Label showColon>{L('User SAP / email')}</Label>
            <Input
              value={f.user}
              placeholder={L('để trống nếu KeePassXC chỉ có một mục')}
              style={{ width: '100%' }}
              onInput={(e) => setF((p) => ({ ...p, user: e.target.value }))}
            />

            <Label showColon>{L('Mật khẩu (Windows)')}</Label>
            <div className="hubColGapTight">
              <Input
                type="Password"
                value={password}
                disabled={f.auth !== 'wincred'}
                placeholder={
                  pwSaved ? L('đã lưu, để trống để giữ nguyên') : L('chưa lưu mật khẩu')
                }
                style={{ width: '100%' }}
                onInput={(e) => setPassword(e.target.value)}
              />
              <Text className="hubHint">
                {L(
                  'Lưu vào Windows Credential Manager, mã hóa theo tài khoản Windows của bạn. Không ghi vào danh sách, Claude không thấy. Để trống để giữ mật khẩu đã lưu.',
                )}
              </Text>
            </div>

            <Label showColon>{L('Ngôn ngữ')}</Label>
            <Input
              value={f.language}
              maxlength={2}
              placeholder="EN"
              style={{ width: '100%' }}
              onInput={(e) => setF((p) => ({ ...p, language: e.target.value }))}
            />

            <Label showColon>{L('File cookie')}</Label>
            <Input
              value={f.cookieFile}
              disabled={f.auth !== 'cookie'}
              style={{ width: '100%' }}
              onInput={(e) => setF((p) => ({ ...p, cookieFile: e.target.value }))}
            />

            <Label showColon>{L('URL mục KeePassXC')}</Label>
            <Input
              value={f.keepassxcUrl}
              disabled={f.auth !== 'keepassxc'}
              style={{ width: '100%' }}
              onInput={(e) => setF((p) => ({ ...p, keepassxcUrl: e.target.value }))}
            />

            <Label showColon>{L('Nhớ đăng nhập (giờ)')}</Label>
            <div className="hubColGapTight">
              <Input
                type="Number"
                value={f.credentialCacheHours}
                disabled={f.auth !== 'keepassxc' || hubState.credcacheSupported === false}
                placeholder={L('0 = không nhớ; ví dụ 8 (tối đa 24)')}
                style={{ width: '100%' }}
                onInput={(e) => setF((p) => ({ ...p, credentialCacheHours: e.target.value }))}
              />
              <Text className="hubHint">
                {L(
                  'Mật khẩu mã hóa bằng Windows (DPAPI), chỉ tài khoản Windows của bạn đọc được. Trong thời gian này không cần mở khóa KeePassXC; SAP từ chối thì xóa ngay.',
                )}
              </Text>
            </div>

            <span />
            <CheckBox
              text={L('Bỏ qua kiểm tra chứng chỉ TLS')}
              checked={f.insecure}
              onChange={(e) => setF((p) => ({ ...p, insecure: e.target.checked }))}
            />
          </div>

          <Title level="H5" className="hubSectionHeading">
            {L('Quyền của Claude')}
          </Title>
          <div className="hubFormGrid">
            <span />
            <div className="hubColGapTight">
              <CheckBox
                text={L('Chỉ đọc')}
                checked={f.readOnly}
                onChange={(e) => setF((p) => ({ ...p, readOnly: e.target.checked }))}
              />
              <CheckBox
                text={L('Chặn câu SQL tự do')}
                checked={f.blockFreeSQL}
                onChange={(e) => setF((p) => ({ ...p, blockFreeSQL: e.target.checked }))}
              />
              <CheckBox
                text={L('Cho dùng transport')}
                checked={f.enableTransports}
                onChange={(e) => setF((p) => ({ ...p, enableTransports: e.target.checked }))}
              />
              <CheckBox
                text={L('Cho sửa object có transport')}
                checked={f.allowTransportableEdits}
                onChange={(e) =>
                  setF((p) => ({ ...p, allowTransportableEdits: e.target.checked }))
                }
              />
            </div>

            <Label showColon>{L('Package được ghi')}</Label>
            <div className="hubRowGap">
              <Input
                value={f.allowedPackages}
                placeholder={L('ZDEMO*, $TMP (để trống là mọi package)')}
                style={{ flex: 1 }}
                onInput={(e) => setF((p) => ({ ...p, allowedPackages: e.target.value }))}
              />
              <Button
                icon="value-help"
                disabled={!system}
                onClick={() => setPickerOpen(true)}
              >
                {L('Chọn từ hệ thống…')}
              </Button>
            </div>
          </div>

          <Title level="H5" className="hubSectionHeading">
            {L('Khác')}
          </Title>
          <div className="hubFormGrid">
            <Label showColon>{L('Mục SAP Logon')}</Label>
            <Input
              value={f.guiLogonEntry}
              placeholder={L('tên mục trong SAP Logon')}
              style={{ width: '100%' }}
              onInput={(e) => setF((p) => ({ ...p, guiLogonEntry: e.target.value }))}
            />

            <Label showColon>{L('Ghi chú')}</Label>
            <Input
              value={f.notes}
              style={{ width: '100%' }}
              onInput={(e) => setF((p) => ({ ...p, notes: e.target.value }))}
            />

            <span />
            <CheckBox
              text={L('Tạm tắt hệ thống này')}
              checked={f.disabled}
              onChange={(e) => setF((p) => ({ ...p, disabled: e.target.checked }))}
            />

            <Label showColon>{L('Chỉ dùng cho dự án')}</Label>
            <TextArea
              value={f.projects}
              rows={3}
              placeholder={L('Mỗi dòng một thư mục dự án; để trống là mọi dự án')}
              style={{ width: '100%' }}
              onInput={(e) => setF((p) => ({ ...p, projects: e.target.value }))}
            />
          </div>
        </div>
      </Dialog>

      {system && (
        <PackagePickerDialog
          open={pickerOpen}
          systemId={system.id}
          currentValue={f.allowedPackages}
          onApply={(next) => setF((p) => ({ ...p, allowedPackages: next }))}
          onClose={() => setPickerOpen(false)}
        />
      )}
    </>
  );
}
