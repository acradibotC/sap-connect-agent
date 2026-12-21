import { useEffect, useState } from 'react';
import {
  Bar,
  Button,
  Dialog,
  Input,
  Label,
  MessageStrip,
  Text,
} from '@ui5/webcomponents-react';
import { apiClient } from '../api/client';
import { useI18n } from '../i18n';

interface AddProjectDialogProps {
  open: boolean;
  onAdded: (dir: string) => Promise<void> | void;
  onToast: (message: string) => void;
  onClose: () => void;
}

export function AddProjectDialog({
  open,
  onAdded,
  onToast,
  onClose,
}: AddProjectDialogProps) {
  const { L } = useI18n();
  const [dir, setDir] = useState('');
  const [error, setError] = useState('');
  const [picking, setPicking] = useState(false);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (open) {
      setDir('');
      setError('');
      setPicking(false);
      setSaving(false);
    }
  }, [open]);

  if (!open) return null;

  const handleBrowse = async () => {
    setPicking(true);
    setError('');
    onToast(L('Hộp thoại chọn thư mục đang mở trên Windows (có thể nằm sau cửa sổ này).'));
    try {
      const r = await apiClient.pickFolder(dir, L('Chọn thư mục dự án'));
      if (r.dir) setDir(r.dir);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setPicking(false);
    }
  };

  const handleAdd = async () => {
    setSaving(true);
    setError('');
    try {
      const r = await apiClient.addProject(dir);
      await onAdded(r.dir);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog
      open
      headerText={L('Thêm dự án')}
      onClose={onClose}
      style={{ width: '38rem', maxWidth: '94vw' }}
      footer={
        <Bar
          design="Footer"
          endContent={
            <div className="hubRowGap">
              <Button design="Emphasized" disabled={saving} onClick={() => void handleAdd()}>
                {L('Thêm')}
              </Button>
              <Button design="Transparent" disabled={saving} onClick={onClose}>
                {L('Hủy')}
              </Button>
            </div>
          }
        />
      }
    >
      <div className="hubColGap">
        <Label required>{L('Đường dẫn đầy đủ của thư mục dự án')}</Label>
        <div className="hubRowGap">
          <Input
            value={dir}
            placeholder="D:\du-an"
            style={{ flex: 1 }}
            onInput={(e) => setDir(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault();
                void handleAdd();
              }
            }}
          />
          <Button
            icon="open-folder"
            disabled={picking}
            onClick={() => void handleBrowse()}
          >
            {L('Chọn thư mục…')}
          </Button>
        </div>
        <Text className="hubHint">
          {L(
            'Quy tắc nằm trong thư mục con .sap của dự án. Thêm vào đây không tạo hay sửa file nào.',
          )}
        </Text>
        {error && (
          <MessageStrip design="Negative" hideCloseButton>
            {error}
          </MessageStrip>
        )}
      </div>
    </Dialog>
  );
}
