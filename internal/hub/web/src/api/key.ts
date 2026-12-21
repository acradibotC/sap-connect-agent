// Reads the access key from location.hash (#k=<key>) once, matching ui5.html.
// The key is never logged, persisted, or sent anywhere except the X-Hub-Key header.
let cachedKey: string | null = null;

export function readHubKeyFromHash(hash: string): string {
  const raw = hash.startsWith('#') ? hash.slice(1) : hash;
  return new URLSearchParams(raw).get('k') || '';
}

export function getHubKey(): string {
  if (cachedKey === null) {
    const hash = typeof window !== 'undefined' ? window.location.hash : '';
    const parsed = readHubKeyFromHash(hash);
    if (parsed) {
      cachedKey = parsed;
    } else if (import.meta.env.DEV) {
      // Dev-only convenience when running `npm run dev` against local mocks.
      cachedKey = 'dev-mock-key';
    } else {
      cachedKey = '';
    }
  }
  return cachedKey;
}
