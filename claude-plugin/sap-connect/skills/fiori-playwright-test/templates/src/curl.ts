import { spawn } from 'child_process';
import * as fs from 'fs';
import { MUTATION_ALLOWED, NETRC_FILE, T } from './env';

/**
 * Call another HTTP API with curl and a netrc file.
 * - Never reads or prints the netrc file (only checks it exists); never uses -v.
 * - The body goes on stdin (--data-binary @-), never into a temp file.
 * - Refuses objects that do not carry the test prefix.
 */
export async function curlJson(method: 'GET' | 'POST', url: string, objectKey: string, body?: unknown) {
  if (method !== 'GET' && !MUTATION_ALLOWED.test(objectKey)) {
    throw new Error(`Refused: "${objectKey}" does not carry the test-data prefix.`);
  }
  if (!fs.existsSync(NETRC_FILE)) {
    throw new Error(`No netrc file at ${NETRC_FILE}. The user creates it (machine <host> login <user> password <...>); the script never reads it.`);
  }
  const marker = '__HTTP_STATUS__:';
  const args = ['--silent', '--show-error', '--netrc-file', NETRC_FILE, '--max-time', String(Math.round(T.api / 1000)),
    '-X', method, '-H', 'Accept: application/json', '-w', `\n${marker}%{http_code}`];
  if (body !== undefined) args.push('-H', 'Content-Type: application/json', '--data-binary', '@-');
  args.push(url);

  const { stdout, stderr, code } = await new Promise<{ stdout: string; stderr: string; code: number | null }>((resolve, reject) => {
    const p = spawn(process.platform === 'win32' ? 'curl.exe' : 'curl', args, { windowsHide: true });
    let out = '';
    let err = '';
    p.stdout.setEncoding('utf8');
    p.stderr.setEncoding('utf8');
    p.stdout.on('data', (d) => (out += d));
    p.stderr.on('data', (d) => (err += d));
    p.on('error', reject);
    p.on('close', (c) => resolve({ stdout: out, stderr: err, code: c }));
    p.stdin.end(body === undefined ? '' : JSON.stringify(body), 'utf8');
  });
  const i = stdout.lastIndexOf(marker);
  const status = i >= 0 ? Number(stdout.slice(i + marker.length).trim()) : 0;
  const raw = (i >= 0 ? stdout.slice(0, i) : stdout).trim();
  if (code !== 0 && status === 0) throw new Error(`curl failed (exit ${code}): ${stderr.trim().slice(0, 300)}`);
  if (status === 401 || status === 403) throw new Error(`HTTP ${status}: check the user in the netrc file or the API's CSRF handling. Do not retry.`);
  let json: any = null;
  try { json = raw ? JSON.parse(raw) : null; } catch { json = null; }
  return { status, json, raw: raw.slice(0, 4000) };
}
