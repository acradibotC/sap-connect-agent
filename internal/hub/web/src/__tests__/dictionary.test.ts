import { existsSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import { translate } from '../i18n';
import { I18N } from '../i18n/dictionary';

// Keys where Japanese intentionally omits a leading prefix because the subject comes first
// (e.g. L('Lần thử ') + s.id + L(' bị lỗi') -> "<id> の接続テストに失敗").
const ALLOW_EMPTY_JA = new Set(['Lần thử ']);

function extractUi5Keys(): string[] {
  const ui5Path = resolve(__dirname, '../../../ui5.html');
  if (!existsSync(ui5Path)) return [];
  const src = readFileSync(ui5Path, 'utf8');
  const match = src.match(/const I18N = \{([\s\S]*?)\r?\n\};/);
  if (!match) return [];
  const keys: string[] = [];
  const re = /^\s*'((?:\\.|[^'])*)':/gm;
  let m: RegExpExecArray | null;
  while ((m = re.exec(match[1])) !== null) {
    // Decode JS single-quoted string escapes used in ui5.html
    const decoded = m[1]
      .replace(/\\n/g, '\n')
      .replace(/\\'/g, "'")
      .replace(/\\\\/g, '\\');
    keys.push(decoded);
  }
  return keys;
}

describe('I18N dictionary', () => {
  const entries = Object.entries(I18N);

  it('contains every key from internal/hub/ui5.html', () => {
    const ui5Keys = extractUi5Keys();
    expect(ui5Keys.length).toBeGreaterThan(290);
    const missing = ui5Keys.filter((k) => !(k in I18N));
    expect(missing).toEqual([]);
  });

  it('provides Vietnamese, English, and Japanese for every key', () => {
    for (const [vi, pair] of entries) {
      expect(typeof vi, 'Vietnamese key must be a string').toBe('string');
      expect(vi.length, 'Vietnamese key must not be empty').toBeGreaterThan(0);
      expect(Array.isArray(pair), `Value for "${vi}" must be a [en, ja] tuple`).toBe(true);
      expect(pair.length, `Tuple for "${vi}" must have 2 elements`).toBe(2);

      const [en, ja] = pair;
      expect(typeof en, `English for "${vi}" must be a string`).toBe('string');
      expect(en.length, `English for "${vi}" must not be empty`).toBeGreaterThan(0);

      expect(typeof ja, `Japanese for "${vi}" must be a string`).toBe('string');
      if (!ALLOW_EMPTY_JA.has(vi)) {
        expect(ja.length, `Japanese for "${vi}" must not be empty`).toBeGreaterThan(0);
      }
    }
  });

  it('resolves translations accurately for vi, en, and ja', () => {
    expect(translate('vi', 'Quản lý SAP')).toBe('Quản lý SAP');
    expect(translate('en', 'Quản lý SAP')).toBe('SAP Manager');
    expect(translate('ja', 'Quản lý SAP')).toBe('SAP 管理');
    expect(translate('ja', 'Lần thử ')).toBe('');
  });
});
