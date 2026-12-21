import * as fs from 'fs';
import * as path from 'path';
import type { Page, TestInfo } from '@playwright/test';
import { EVIDENCE_DIR } from './env';

/**
 * Evidence của một test: ảnh từng bước chính và JSON (response Decision API, dữ liệu S/4)
 * lưu vào results/evidence/<testId>/ và đính kèm vào báo cáo HTML.
 */
export class Evidence {
  readonly dir: string;
  private n = 0;

  constructor(
    private readonly page: Page,
    private readonly testInfo: TestInfo,
    readonly testId: string,
  ) {
    this.dir = path.join(EVIDENCE_DIR, testId.replace(/[^\w.-]+/g, '_'));
    fs.mkdirSync(this.dir, { recursive: true });
  }

  private next(name: string, ext: string): string {
    this.n += 1;
    const safe = name.replace(/[^\w.\-぀-ヿ一-鿿]+/g, '_');
    return path.join(this.dir, `${String(this.n).padStart(2, '0')}_${safe}.${ext}`);
  }

  async shot(name: string): Promise<string> {
    const file = this.next(name, 'png');
    try {
      await this.page.screenshot({ path: file, fullPage: false });
      await this.testInfo.attach(path.basename(file), { path: file, contentType: 'image/png' });
    } catch (e) {
      // Không để lỗi chụp ảnh làm hỏng test
      console.warn(`Không chụp được ảnh ${file}: ${(e as Error).message}`);
    }
    return file;
  }

  async json(name: string, data: unknown): Promise<string> {
    const file = this.next(name, 'json');
    fs.writeFileSync(file, JSON.stringify(data, null, 2), 'utf8');
    await this.testInfo.attach(path.basename(file), { path: file, contentType: 'application/json' });
    return file;
  }

  /** Ghi chú vào kết quả (annotation) – xuất ra Excel ở cột Lỗi/ghi chú. */
  note(type: string, description: string): void {
    this.testInfo.annotations.push({ type, description });
  }
}
