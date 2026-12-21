import { useState } from 'react';
import { Bar, Button, Dialog, Panel, Text } from '@ui5/webcomponents-react';
import { useI18n } from '../i18n';
import { resolveErrorAdvice } from '../lib/advice';

export interface ErrorDialogState {
  title?: string;
  message: string;
  onRetry?: () => void;
}

interface ErrorDialogProps {
  error: ErrorDialogState | null;
  onClose: () => void;
}

export function ErrorDialog({ error, onClose }: ErrorDialogProps) {
  const { L } = useI18n();
  const [detailsOpen, setDetailsOpen] = useState(false);

  if (!error) return null;

  const { body, details } = resolveErrorAdvice(error.message, L);

  const handleClose = () => {
    setDetailsOpen(false);
    onClose();
  };

  const handleRetry = () => {
    const retry = error.onRetry;
    handleClose();
    if (retry) retry();
  };

  return (
    <Dialog
      open
      headerText={error.title || L('Có lỗi')}
      state="Negative"
      onClose={handleClose}
      style={{ width: '34rem', maxWidth: '94vw' }}
      footer={
        <Bar
          design="Footer"
          endContent={
            <div className="hubRowGap">
              {error.onRetry && (
                <Button design="Emphasized" onClick={handleRetry}>
                  {L('Thử lại')}
                </Button>
              )}
              <Button design={error.onRetry ? 'Transparent' : 'Emphasized'} onClick={handleClose}>
                {L('Đóng')}
              </Button>
            </div>
          }
        />
      }
    >
      <div className="hubColGap">
        <Text style={{ whiteSpace: 'pre-wrap' }}>{body}</Text>
        {details && (
          <Panel
            headerText={L('Chi tiết')}
            collapsed={!detailsOpen}
            onToggle={() => setDetailsOpen((v) => !v)}
          >
            <pre className="hubPre">{details}</pre>
          </Panel>
        )}
      </div>
    </Dialog>
  );
}
