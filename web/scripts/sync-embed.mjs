import { cpSync, mkdirSync, readdirSync, rmSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = dirname(fileURLToPath(import.meta.url));
const srcDist = resolve(__dirname, '../dist');
const targetDist = resolve(__dirname, '../../internal/webembed/dist');

mkdirSync(targetDist, { recursive: true });
for (const entry of readdirSync(targetDist)) {
  if (entry === '.gitkeep') continue;
  rmSync(resolve(targetDist, entry), { recursive: true, force: true });
}
cpSync(srcDist, targetDist, { recursive: true });
console.log(`Synced frontend build from ${srcDist} -> ${targetDist}`);
