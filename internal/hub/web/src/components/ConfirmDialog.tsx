import { Bar, Button, Dialog, Text } from '@ui5/webcomponents-react';
import { useI18n } from '../i18n';

export interface ConfirmDialogState {
  title?: string;
  message: string;
  confirmLabel?: string;
  confirmDesign?: 'Emphasized' | 'Negative' | 'Positive' | 'Default';
  onConfirm: () => void | Promise<void>;
}

interface ConfirmDialogProps {
  confirm: ConfirmDialogState | null;
  onClose: () => void;
}

export function ConfirmDialog({ confirm, onClose }: ConfirmDialogProps) {
  const { L } = useI18n();

  if (!confirm) return null;

  const handleConfirm = () => {
    const fn = confirm.onConfirm;
    onClose();
    void fn();
  };

  return (
    <Dialog
      open
      headerText={confirm.title || L('Xác nhận')}
      state="Critical"
      onClose={onClose}
      style={{ width: '30rem', maxWidth: '92vw' }}
      footer={
        <Bar
          design="Footer"
          endContent={
            <div className="hubRowGap">
              <Button design={confirm.confirmDesign || 'Negative'} onClick={handleConfirm}>
                {confirm.confirmLabel || L('Xác nhận')}
              </Button>
              <Button design="Transparent" onClick={onClose}>
                {L('Hủy')}
              </Button>
            </div>
          }
        />
      }
    >
      <Text style={{ whiteSpace: 'pre-wrap' }}>{confirm.message}</Text>
    </Dialog>
  );
}
