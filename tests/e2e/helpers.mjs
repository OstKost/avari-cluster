import { spawn } from 'node:child_process';
import { mkdir, writeFile } from 'node:fs/promises';
import { existsSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { chromium } from 'playwright-core';

export const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
export const artifactsDir = path.join(repoRoot, 'tests/e2e/artifacts');

export async function ensureArtifacts() {
  await mkdir(artifactsDir, { recursive: true });
}

export function findChrome() {
  const candidates = [
    process.env.CHROME_PATH,
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    '/usr/bin/google-chrome',
    '/usr/bin/google-chrome-stable',
    '/usr/bin/chromium',
    '/usr/bin/chromium-browser',
  ].filter(Boolean);
  for (const candidate of candidates) {
    if (existsSync(candidate)) return candidate;
  }
  throw new Error('Chrome/Chromium not found. Set CHROME_PATH.');
}

export async function launchBrowser() {
  return chromium.launch({ executablePath: findChrome(), headless: true, args: ['--no-sandbox'] });
}

async function waitForUrl(url, timeoutMs = 30000) {
  const started = Date.now();
  while (Date.now() - started < timeoutMs) {
    try {
      const response = await fetch(url, { redirect: 'manual' });
      if (response.status < 500) return;
    } catch {
      // server still starting
    }
    await new Promise((resolve) => setTimeout(resolve, 200));
  }
  throw new Error(`Timed out waiting for ${url}`);
}

export async function startPreviewServers() {
  const specs = [
    { name: 'admin', workspace: '@avari/web-admin', port: 4173 },
    { name: 'lk', workspace: '@avari/web-lk', port: 4174 },
    { name: 'tma', workspace: '@avari/tma-user', port: 4175 },
  ];
  const children = [];
  const logs = [];
  for (const spec of specs) {
    const child = spawn('npm', ['run', 'preview', '-w', spec.workspace, '--', '--host', '127.0.0.1'], {
      cwd: repoRoot,
      stdio: ['ignore', 'pipe', 'pipe'],
      env: process.env,
    });
    child.stdout.on('data', (chunk) => logs.push(`[${spec.name}] ${chunk.toString()}`));
    child.stderr.on('data', (chunk) => logs.push(`[${spec.name}:err] ${chunk.toString()}`));
    children.push(child);
  }
  await Promise.all(specs.map((spec) => waitForUrl(`http://127.0.0.1:${spec.port}/`)));
  await writeFile(path.join(artifactsDir, 'preview-servers.log'), logs.join(''));
  return {
    admin: 'http://127.0.0.1:4173',
    lk: 'http://127.0.0.1:4174',
    tma: 'http://127.0.0.1:4175',
    stop() {
      for (const child of children) {
        try { child.kill('SIGTERM'); } catch { /* ignore */ }
      }
    },
  };
}

export class TestRunner {
  constructor(name) {
    this.name = name;
    this.results = [];
    this.startedAt = new Date().toISOString();
  }

  async run(id, description, fn, options = {}) {
    const started = Date.now();
    const entry = {
      scenario_id: id,
      poc: options.poc ?? 'POC-010',
      description,
      result: 'fail',
      started_at: new Date().toISOString(),
      duration_ms: 0,
      evidence: [],
      error: null,
    };
    try {
      await fn(entry);
      entry.result = options.blocked ? 'blocked' : 'pass';
    } catch (error) {
      entry.result = options.blocked ? 'blocked' : 'fail';
      entry.error = error instanceof Error ? error.message : String(error);
    }
    entry.duration_ms = Date.now() - started;
    this.results.push(entry);
    const mark = entry.result === 'pass' ? 'PASS' : entry.result === 'blocked' ? 'BLOCK' : 'FAIL';
    console.log(`[${mark}] ${id} — ${description}${entry.error ? `: ${entry.error}` : ''}`);
    return entry;
  }

  async writeReport(extra = {}) {
    const report = {
      suite: this.name,
      started_at: this.startedAt,
      finished_at: new Date().toISOString(),
      results: this.results,
      summary: {
        pass: this.results.filter((item) => item.result === 'pass').length,
        fail: this.results.filter((item) => item.result === 'fail').length,
        blocked: this.results.filter((item) => item.result === 'blocked').length,
      },
      ...extra,
    };
    const file = path.join(artifactsDir, `${this.name}-report.json`);
    await writeFile(file, JSON.stringify(report, null, 2));
    await writeFile(path.join(artifactsDir, `${this.name}-summary.log`), this.results.map((item) => `${item.result.toUpperCase()} ${item.scenario_id} ${item.description}${item.error ? ` :: ${item.error}` : ''}`).join('\n') + '\n');
    return report;
  }
}

export function attachPageDiagnostics(page, entry, label) {
  const errors = [];
  page.on('pageerror', (error) => errors.push(`pageerror: ${error.message}`));
  page.on('console', (message) => {
    if (message.type() === 'error') {
      const text = message.text();
      if (!text.includes('fonts.googleapis.com') && !text.includes('telegram.org') && !text.includes('Failed to load resource')) {
        errors.push(`console.error: ${text}`);
      }
    }
  });
  entry.evidence.push({ label, consoleErrors: errors });
  return errors;
}

export async function screenshot(page, entry, name) {
  const file = path.join(artifactsDir, `${name}.png`);
  await page.screenshot({ path: file, fullPage: true });
  entry.evidence.push({ screenshot: path.relative(repoRoot, file) });
}

export async function auditPage(page, entry, label, options = {}) {
  const issues = await page.evaluate((evalOptions) => {
    const visible = (el) => {
      const style = window.getComputedStyle(el);
      const rect = el.getBoundingClientRect();
      return style.display !== 'none' && style.visibility !== 'hidden' && rect.width > 0 && rect.height > 0;
    };
    const accName = (el) => {
      const aria = el.getAttribute('aria-label');
      if (aria && aria.trim()) return aria.trim();
      const labelledBy = el.getAttribute('aria-labelledby');
      if (labelledBy) {
        const text = labelledBy.split(/\s+/).map((id) => document.getElementById(id)?.textContent ?? '').join(' ').trim();
        if (text) return text;
      }
      const title = el.getAttribute('title');
      if (el.tagName === 'INPUT' || el.tagName === 'SELECT' || el.tagName === 'TEXTAREA') {
        if (el.id) {
          const label = document.querySelector(`label[for="${CSS.escape(el.id)}"]`);
          if (label?.textContent?.trim()) return label.textContent.trim();
        }
        const wrapping = el.closest('label');
        if (wrapping?.textContent?.trim()) return wrapping.textContent.trim();
        if (title) return title;
        return '';
      }
      const text = el.textContent?.replace(/\s+/g, ' ').trim();
      if (text) return text;
      return title ?? '';
    };
    const problems = [];
    const h1s = [...document.querySelectorAll('h1')].filter(visible);
    if (h1s.length !== 1) problems.push(`visible h1 count = ${h1s.length}`);
    for (const el of [...document.querySelectorAll('button, a[href]')].filter(visible)) {
      if (!accName(el)) problems.push(`unnamed control: ${el.outerHTML.slice(0, 120)}`);
    }
    for (const el of [...document.querySelectorAll('input, select, textarea')].filter(visible)) {
      if (el.type === 'hidden') continue;
      if (!accName(el)) problems.push(`unlabeled field: ${el.outerHTML.slice(0, 120)}`);
    }
    const ids = new Map();
    for (const el of document.querySelectorAll('[id]')) ids.set(el.id, (ids.get(el.id) ?? 0) + 1);
    for (const [id, count] of ids) if (count > 1) problems.push(`duplicate id: ${id}`);
    const overflow = document.documentElement.scrollWidth - document.documentElement.clientWidth;
    if (overflow > 1) problems.push(`horizontal overflow: ${overflow}px`);
    // WCAG contrast for direct text nodes over a solid resolved background.
    const parse = (value) => {
      const match = value.match(/rgba?\(([^)]+)\)/);
      if (!match) return null;
      const parts = match[1].split(/[,\s/]+/).filter(Boolean).map(Number);
      if (parts.length < 3) return null;
      return { r: parts[0], g: parts[1], b: parts[2], a: parts.length > 3 ? parts[3] : 1 };
    };
    const bgOf = (el) => {
      let node = el;
      while (node) {
        const style = window.getComputedStyle(node);
        if (style.backgroundImage && style.backgroundImage !== 'none' && !style.backgroundImage.includes('none')) return null;
        const bg = parse(style.backgroundColor);
        if (bg && bg.a > 0.65) return bg;
        node = node.parentElement;
      }
      return parse(window.getComputedStyle(document.body).backgroundColor) ?? { r: 6, g: 20, b: 27, a: 1 };
    };
    const luminance = ({ r, g, b }) => {
      const channel = (v) => {
        const s = v / 255;
        return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
      };
      return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b);
    };
    const contrast = (a, b) => {
      const l1 = luminance(a);
      const l2 = luminance(b);
      return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
    };
    const contrastFailures = [];
    if (!evalOptions?.skipContrast) {
      for (const el of [...document.querySelectorAll('body *')].filter(visible)) {
        const directText = [...el.childNodes].filter((node) => node.nodeType === 3).map((node) => node.textContent?.trim()).filter(Boolean).join(' ');
        if (!directText) continue;
        const style = window.getComputedStyle(el);
        const fg = parse(style.color);
        const bg = bgOf(el);
        if (!fg || !bg) continue;
        const size = parseFloat(style.fontSize);
        const weight = Number(style.fontWeight) || 400;
        const large = size >= 24 || (size >= 18.66 && weight >= 700);
        const ratio = contrast(fg, bg);
        const required = large ? 3 : 4.5;
        if (ratio + 0.05 < required) {
          contrastFailures.push({ text: directText.slice(0, 40), ratio: Number(ratio.toFixed(2)), required });
          if (contrastFailures.length >= 8) break;
        }
      }
    }
    return { problems, contrastFailures, overflow, title: document.title, h1: h1s[0]?.textContent?.trim() ?? '' };
  }, { skipContrast: !!options.skipContrast });
  // keyboard tab order
  await page.keyboard.press('Tab');
  const keyboard = await page.evaluate(() => {
    const active = document.activeElement;
    if (!active || active === document.body) return { focused: false, outline: '' };
    const style = window.getComputedStyle(active);
    return {
      focused: true,
      tag: active.tagName,
      label: active.getAttribute('aria-label') ?? active.textContent?.trim().slice(0, 40) ?? '',
      outline: `${style.outlineStyle} ${style.outlineWidth}`,
    };
  });
  entry.evidence.push({ accessibilityAudit: { label, ...issues, keyboard } });
  if (issues.problems.length > 0) {
    throw new Error(`Accessibility issues on ${label}: ${issues.problems.join('; ')}`);
  }
  if (issues.contrastFailures.length > 0) {
    throw new Error(`Contrast issues on ${label}: ${JSON.stringify(issues.contrastFailures)}`);
  }
  return { issues, keyboard };
}

export async function waitForShell(page, selector, timeout = 15000) {
  await page.waitForSelector(selector, { state: 'visible', timeout });
}
