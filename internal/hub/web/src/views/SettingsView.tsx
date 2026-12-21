import { useEffect, useState } from 'react';
import {
  Button,
  Card,
  CardHeader,
  Icon,
  Label,
  Option,
  Select,
  Text,
  Title,
} from '@ui5/webcomponents-react';
import { LANGS, useI18n } from '../i18n';
import { THEME_OPTIONS } from '../lib/theme';
import type { Lang, PageSettings, ThemeId } from '../types/api';

interface SettingsViewProps {
  settings: PageSettings;
  hubBuild: string;
  onApply: (next: PageSettings) => Promise<void>;
}

export function SettingsView({ settings, hubBuild, onApply }: SettingsViewProps) {
  const { L } = useI18n();
  const [lang, setLang] = useState<Lang>(settings.lang);
  const [theme, setTheme] = useState<ThemeId>(settings.theme);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    setLang(settings.lang);
    setTheme(settings.theme);
  }, [settings]);

  const handleSave = async () => {
    setSaving(true);
    try {
      await onApply({ lang, theme });
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="hubPage hubColGap" style={{ maxWidth: '42rem' }}>
      <Title level="H3">{L('Cài đặt')}</Title>

      <Card
        header={
          <CardHeader
            titleText={L('Cài đặt')}
            avatar={<Icon name="action-settings" />}
          />
        }
      >
        <div className="hubCardBody hubColGap">
          <div className="hubColGapTight">
            <Label showColon>{L('Ngôn ngữ')}</Label>
            <Select
              style={{ width: '100%' }}
              onChange={(e) => {
                const k = e.detail.selectedOption?.dataset.key as Lang | undefined;
                if (k) setLang(k);
              }}
            >
              {LANGS.map(([code, label]) => (
                <Option key={code} data-key={code} selected={lang === code}>
                  {label}
                </Option>
              ))}
            </Select>
          </div>

          <div className="hubColGapTight">
            <Label showColon>{L('Giao diện')}</Label>
            <Select
              style={{ width: '100%' }}
              onChange={(e) => {
                const k = e.detail.selectedOption?.dataset.key as ThemeId | undefined;
                if (k) setTheme(k);
              }}
            >
              {THEME_OPTIONS.map(([id, key]) => (
                <Option key={id} data-key={id} selected={theme === id}>
                  {L(key)}
                </Option>
              ))}
            </Select>
          </div>

          <Text className="hubHint">
            {L('Áp dụng cho mọi phiên mở trang này trên máy.')}
          </Text>

          {hubBuild && (
            <Text className="hubHint">
              {L('Phiên bản hub')}: <span className="hubMono">{hubBuild}</span>
            </Text>
          )}

          <div>
            <Button
              design="Emphasized"
              disabled={saving}
              onClick={() => void handleSave()}
            >
              {L('Áp dụng')}
            </Button>
          </div>
        </div>
      </Card>
    </div>
  );
}
