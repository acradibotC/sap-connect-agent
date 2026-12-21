import { describe, expect, it } from 'vitest';
import { translate } from '../i18n';
import { resolveErrorAdvice } from '../lib/advice';
import { allowsAnyPackageWrite, kb, modelName, tok, usd } from '../lib/format';

describe('resolveErrorAdvice', () => {
  const L = (k: string) => translate('en', k);

  it('explains missing Windows Credential Manager password', () => {
    const r = resolveErrorAdvice(
      'no password is saved for this system in the Windows Credential Manager',
      L,
    );
    expect(r.body).toContain('No password is saved for this system.');
    expect(r.details).toContain('Windows Credential Manager');
  });

  it('explains TLS certificate errors', () => {
    const r = resolveErrorAdvice('x509: certificate signed by unknown authority', L);
    expect(r.body).toContain("The SAP server's TLS certificate was refused.");
    expect(r.details).toContain('x509');
  });

  it('explains KeePassXC locked errors', () => {
    const r = resolveErrorAdvice('KeePassXC is locked right now', L);
    expect(r.body).toContain('KeePassXC is locked.');
  });

  it('falls back to the raw first line for unrecognized errors', () => {
    const r = resolveErrorAdvice('something unexpected happened\nstack trace', L);
    expect(r.body).toBe('something unexpected happened');
    expect(r.details).toBeUndefined();
  });
});

describe('format helpers', () => {
  const L = (k: string) => translate('en', k);

  it('formats token counts, USD, bytes, and model names', () => {
    expect(tok(2500, 'en-US', L)).toBe('2,500');
    expect(tok(1_500_000, 'en-US', L)).toBe('1.5 M');
    expect(usd(0.0123, 'en-US')).toBe('~$0.0123');
    expect(usd(12.345, 'en-US')).toBe('~$12.35');
    expect(kb(500)).toBe('500 B');
    expect(kb(2048)).toBe('2 KB');
    expect(modelName('claude-sonnet-4-6-20260101')).toBe('Sonnet 4.6');
  });

  it('detects wildcard or unrestricted package writes', () => {
    expect(
      allowsAnyPackageWrite({
        id: 'a',
        name: 'a',
        kind: 'btp',
        url: 'https://a.example',
        client: '100',
        auth: 'keepassxc',
        readOnly: false,
        allowedPackages: ['*'],
      }),
    ).toBe(true);
    expect(
      allowsAnyPackageWrite({
        id: 'b',
        name: 'b',
        kind: 'btp',
        url: 'https://b.example',
        client: '100',
        auth: 'keepassxc',
        readOnly: false,
        allowedPackages: ['ZDEMO*'],
      }),
    ).toBe(false);
    expect(
      allowsAnyPackageWrite({
        id: 'c',
        name: 'c',
        kind: 'btp',
        url: 'https://c.example',
        client: '100',
        auth: 'keepassxc',
        readOnly: true,
        allowedPackages: ['*'],
      }),
    ).toBe(false);
  });
});
