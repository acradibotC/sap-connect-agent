import { describe, expect, it, vi } from 'vitest';
import { ApiClient } from '../api/client';
import { readHubKeyFromHash } from '../api/key';
import type { ChatEvent } from '../types/api';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

describe('readHubKeyFromHash', () => {
  it('extracts the k parameter from a hash fragment', () => {
    expect(readHubKeyFromHash('#k=secret-abc-123')).toBe('secret-abc-123');
    expect(readHubKeyFromHash('#foo=1&k=token99&bar=2')).toBe('token99');
    expect(readHubKeyFromHash('')).toBe('');
    expect(readHubKeyFromHash('#other=1')).toBe('');
  });
});

describe('ApiClient', () => {
  it('sends X-Hub-Key header on requests and parses JSON responses', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValueOnce(
      jsonResponse({ ok: true, build: '1.2.3' }),
    );
    const client = new ApiClient({ getKey: () => 'my-hub-key', fetchImpl: fetchMock });

    const res = await client.ping();

    expect(res).toEqual({ ok: true, build: '1.2.3' });
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toBe('/api/ping');
    expect(init?.method).toBe('GET');
    expect((init?.headers as Record<string, string>)['X-Hub-Key']).toBe('my-hub-key');
  });

  it('turns {"error": "..."} with non-2xx status into an Error', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValueOnce(
      jsonResponse({ error: 'the client must be three digits' }, 400),
    );
    const client = new ApiClient({ getKey: () => 'my-hub-key', fetchImpl: fetchMock });

    await expect(client.getState()).rejects.toThrow('the client must be three digits');
  });

  it('uses localized missing-key message for 401 responses without JSON error', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValueOnce(
      new Response('unauthorized', { status: 401 }),
    );
    const client = new ApiClient({
      getKey: () => '',
      getLang: () => 'en',
      fetchImpl: fetchMock,
    });

    await expect(client.getState()).rejects.toThrow(
      'Missing access key: open the page again with /sap-connect:sap manage.',
    );
  });

  it('uses localized HTTP status error when non-2xx body is not JSON', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValueOnce(
      new Response('gateway failure', { status: 502 }),
    );
    const client = new ApiClient({
      getKey: () => 'k',
      getLang: () => 'ja',
      fetchImpl: fetchMock,
    });

    await expect(client.getState()).rejects.toThrow('エラー 502');
  });

  it('sends X-Hub-Key header on file upload and converts upload error to Error', async () => {
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(jsonResponse({ path: '.sap/inbox/spec.xlsx', text: '.sap/inbox/spec.xlsx.txt' }))
      .mockResolvedValueOnce(jsonResponse({ error: 'the file is too large' }, 413));
    const client = new ApiClient({ getKey: () => 'upload-key', fetchImpl: fetchMock });
    const file = new File(['hello'], 'spec.xlsx');

    const ok = await client.uploadFile('D:\\proj', file);
    expect(ok.path).toBe('.sap/inbox/spec.xlsx');
    expect((fetchMock.mock.calls[0][1]?.headers as Record<string, string>)['X-Hub-Key']).toBe(
      'upload-key',
    );

    await expect(client.uploadFile('D:\\proj', file)).rejects.toThrow('the file is too large');
  });

  it('streams NDJSON events from /api/project/chat with X-Hub-Key', async () => {
    const encoder = new TextEncoder();
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(encoder.encode('{"t":"session","text":"sess-1"}\n'));
        controller.enqueue(encoder.encode('{"t":"text","text":"Hello"}\n{"t":"done"}\n'));
        controller.close();
      },
    });
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValueOnce(
      new Response(stream, {
        status: 200,
        headers: { 'Content-Type': 'application/x-ndjson' },
      }),
    );
    const client = new ApiClient({ getKey: () => 'chat-key', fetchImpl: fetchMock });
    const events: ChatEvent[] = [];

    await client.streamChat(
      'D:\\proj',
      { message: 'Hi', session: '', model: 'sonnet' },
      (e) => events.push(e),
    );

    expect(events).toEqual([
      { t: 'session', text: 'sess-1' },
      { t: 'text', text: 'Hello' },
      { t: 'done' },
    ]);
    expect((fetchMock.mock.calls[0][1]?.headers as Record<string, string>)['X-Hub-Key']).toBe(
      'chat-key',
    );
  });
});
