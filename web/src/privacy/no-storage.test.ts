// @vitest-environment node
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';

function collectSourceFiles(dir: string): string[] {
  const out: string[] = [];
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry);
    const st = statSync(full);
    if (st.isDirectory()) {
      out.push(...collectSourceFiles(full));
    } else if (/\.(ts|tsx)$/.test(entry) && !/\.test\.(ts|tsx)$/.test(entry)) {
      out.push(full);
    }
  }
  return out;
}

describe('Zero client-side persistent storage audit', () => {
  it('contains zero calls to localStorage, sessionStorage, indexedDB, or document.cookie', () => {
    const srcRoot = fileURLToPath(new URL('..', import.meta.url));
    const files = collectSourceFiles(srcRoot);
    expect(files.length).toBeGreaterThan(5);

    const forbidden = [
      /\blocalStorage\b/,
      /\bsessionStorage\b/,
      /\bindexedDB\b/,
      /\bdocument\.cookie\b/,
    ];

    for (const file of files) {
      const text = readFileSync(file, 'utf8');
      for (const pattern of forbidden) {
        expect(text, `Forbidden storage API ${pattern} found in ${file}`).not.toMatch(pattern);
      }
    }
  });
});
