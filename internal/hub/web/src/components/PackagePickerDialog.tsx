import { useCallback, useEffect, useState } from 'react';
import {
  Bar,
  BusyIndicator,
  Button,
  Dialog,
  Input,
  List,
  ListItemStandard,
  Text,
} from '@ui5/webcomponents-react';
import { apiClient } from '../api/client';
import { useI18n } from '../i18n';
import type { PackageInfo } from '../types/api';

interface PackagePickerDialogProps {
  open: boolean;
  systemId: string;
  currentValue: string;
  onApply: (nextValue: string) => void;
  onClose: () => void;
}

function parsePackages(value: string): Set<string> {
  return new Set(
    value
      .split(',')
      .map((x) => x.trim().toUpperCase())
      .filter(Boolean),
  );
}

export function PackagePickerDialog({
  open,
  systemId,
  currentValue,
  onApply,
  onClose,
}: PackagePickerDialogProps) {
  const { L } = useI18n();
  const [query, setQuery] = useState('Z*');
  const [busy, setBusy] = useState(false);
  const [packages, setPackages] = useState<PackageInfo[]>([]);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [info, setInfo] = useState('');

  const runSearch = useCallback(
    async (pattern: string) => {
      setBusy(true);
      setPackages([]);
      try {
        const res = await apiClient.searchPackages(systemId, pattern);
        const list = res.packages || [];
        const existing = parsePackages(currentValue);
        const nextSel = new Set<string>();
        for (const p of list) {
          if (existing.has(p.name.toUpperCase())) nextSel.add(p.name);
        }
        setPackages(list);
        setSelected(nextSel);
        setInfo(
          list.length +
            ' package' +
            (res.truncated ? L(' (còn nữa: thu hẹp mẫu tìm)') : '') +
            L('. Chọn để thêm, bỏ chọn để bớt.'),
        );
      } catch (err) {
        setInfo(err instanceof Error ? err.message : String(err));
      } finally {
        setBusy(false);
      }
    },
    [currentValue, L, systemId],
  );

  useEffect(() => {
    if (!open) return;
    setQuery('Z*');
    setInfo(
      L('Tìm package trên ') +
        systemId +
        L('. Lần đầu có thể cần bấm Allow trong KeePassXC.'),
    );
    void runSearch('Z*');
  }, [open, systemId, L, runSearch]);

  if (!open) return null;

  const handleUseSelected = () => {
    const shown = new Set(packages.map((p) => p.name.toUpperCase()));
    const keep = [...parsePackages(currentValue)].filter((x) => !shown.has(x));
    const merged = [...keep, ...Array.from(selected)];
    onApply(merged.join(', '));
    onClose();
  };

  return (
    <Dialog
      open
      headerText={L('Chọn package')}
      onClose={onClose}
      style={{ width: '34rem', maxWidth: '94vw' }}
      footer={
        <Bar
          design="Footer"
          endContent={
            <div className="hubRowGap">
              <Button design="Emphasized" onClick={handleUseSelected}>
                {L('Dùng các package đã chọn')}
              </Button>
              <Button design="Transparent" onClick={onClose}>
                {L('Đóng')}
              </Button>
            </div>
          }
        />
      }
    >
      <div className="hubColGap">
        <div className="hubRowGap">
          <Input
            value={query}
            style={{ flex: 1 }}
            placeholder="Z*"
            onInput={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault();
                void runSearch(query);
              }
            }}
          />
          <Button icon="search" onClick={() => void runSearch(query)} disabled={busy}>
            {L('Tìm để xem package')}
          </Button>
        </div>
        <Text>{info}</Text>
        <BusyIndicator active={busy} style={{ width: '100%' }}>
          <div style={{ maxHeight: '22rem', overflowY: 'auto' }}>
            <List
              selectionMode="Multiple"
              noDataText={L('Tìm để xem package')}
              onSelectionChange={(e) => {
                const next = new Set<string>();
                for (const item of e.detail.selectedItems) {
                  const name = item.dataset.pkg;
                  if (name) next.add(name);
                }
                setSelected(next);
              }}
            >
              {packages.map((p) => (
                <ListItemStandard
                  key={p.name}
                  data-pkg={p.name}
                  selected={selected.has(p.name)}
                  description={p.description}
                >
                  {p.name}
                </ListItemStandard>
              ))}
            </List>
          </div>
        </BusyIndicator>
      </div>
    </Dialog>
  );
}
