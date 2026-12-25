import {
  cpSync,
  existsSync,
  mkdirSync,
  readFileSync,
  readdirSync,
  rmSync,
  statSync,
  writeFileSync,
} from 'node:fs';
import { dirname, isAbsolute, relative, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';

const scriptDir = dirname(fileURLToPath(import.meta.url));
const siteRoot = resolve(scriptDir, '..');
const repoRoot = resolve(siteRoot, '..');
const docsRoot = resolve(repoRoot, 'docs');
const authoredRoot = resolve(siteRoot, 'content');
const outRoot = resolve(siteRoot, 'src/content/docs');

const githubBase = 'https://github.com/hu-ja-ja/BitCraft_Monitor';
const branch = 'main';
const baseToken = '__BASE__';
const base =
  normalizeBase(process.env.SITE_BASE ?? '/BitCraft_Monitor');
const basePrefix = base + '/';

function normalizeBase(value: string): string {
  const trimmed = value.trim();
  if (!trimmed || trimmed === '/') {
    return '';
  }
  return '/' + trimmed.replace(/^\/+|\/+$/g, '');
}

function toPosix(value: string): string {
  return value.split(sep).join('/');
}

function walk(dir: string): string[] {
  const files: string[] = [];
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = resolve(dir, entry.name);
    if (entry.isDirectory()) {
      files.push(...walk(full));
    } else if (entry.isFile() && entry.name.endsWith('.mdx')) {
      files.push(full);
    }
  }
  return files.sort();
}

function isInside(root: string, file: string): boolean {
  const rel = relative(root, file);
  return rel !== '' && !rel.startsWith('..') && !isAbsolute(rel);
}

function routeForDoc(file: string): string {
  const rel = toPosix(relative(docsRoot, file));
  const ja = rel.endsWith('.ja.mdx');
  const stem = ja ? rel.slice(0, -'.ja.mdx'.length) : rel.slice(0, -'.mdx'.length);
  return (ja ? 'ja/' : '') + stem;
}

function descriptionFromBody(body: string): string {
  const paragraph = body.split(/\n\s*\n/).find((block) => {
    const text = block.trim();
    return text !== '' && !/^(\||[-*+]\s|\d+\.\s|#{1,6}\s|```|<|import\s)/.test(text);
  });
  if (!paragraph) {
    return '';
  }
  const joined = paragraph
    .trim()
    .split('\n')
    .reduce((acc, line) => {
      line = line.trim();
      if (!acc) return line;
      const cjk = /[\u3000-\u30ff\u3400-\u9fff\uff00-\uffef]/;
      const needsSpace = !cjk.test(acc.slice(-1)) && !cjk.test(line[0]);
      return acc + (needsSpace ? ' ' : '') + line;
    }, '');
  return joined
    .replace(/!?\[([^\]]*)\]\([^)]+\)/g, '$1')
    .replace(/`([^`]+)`/g, '$1')
    .replace(/\*\*([^*]+)\*\*/g, '$1')
    .replace(/<[^>]*>/g, '')
    .trim();
}

function encodeRepoPath(rel: string): string {
  return rel
    .split('/')
    .map((part) => encodeURIComponent(part))
    .join('/');
}

function rewriteTarget(target: string, sourceFile: string): string {
  if (
    target.startsWith('http://') ||
    target.startsWith('https://') ||
    target.startsWith('mailto:') ||
    target.startsWith('#')
  ) {
    return target;
  }

  const hashIndex = target.indexOf('#');
  const pathPart = hashIndex >= 0 ? target.slice(0, hashIndex) : target;
  const fragment = hashIndex >= 0 ? target.slice(hashIndex) : '';
  if (!pathPart) {
    return target;
  }

  const resolved = resolve(dirname(sourceFile), pathPart);
  if (!existsSync(resolved)) {
    throw new Error(`${relative(repoRoot, sourceFile)}: missing link target ${target}`);
  }

  if (isInside(docsRoot, resolved) && resolved.endsWith('.mdx')) {
    return `${basePrefix}${routeForDoc(resolved)}/${fragment}`;
  }

  const relRepo = toPosix(relative(repoRoot, resolved));
  if (relRepo.startsWith('..') || isAbsolute(relRepo)) {
    throw new Error(`${relative(repoRoot, sourceFile)}: link escapes repository: ${target}`);
  }
  const kind = statSync(resolved).isDirectory() ? 'tree' : 'blob';
  return `${githubBase}/${kind}/${branch}/${encodeRepoPath(relRepo)}${fragment}`;
}

function transformLinks(body: string, sourceFile: string): string {
  return body.replace(
    /(!?\[[^\]]*\]\()([^)\s]+)(\))/g,
    (full, prefix: string, target: string, suffix: string) => {
      return prefix + rewriteTarget(target, sourceFile) + suffix;
    },
  );
}

function copyAuthoredContent(): void {
  if (!existsSync(authoredRoot)) {
    return;
  }
  cpSync(authoredRoot, outRoot, { recursive: true });
  for (const file of walk(outRoot)) {
    const text = readFileSync(file, 'utf8');
    if (text.includes(baseToken)) {
      writeFileSync(file, text.replaceAll(baseToken, basePrefix), 'utf8');
    }
  }
}

function slugifyHeading(text: string): string {
  return text
    .replace(/`([^`]+)`/g, '$1')
    .replace(/\[([^\]]+)\]\([^)]+\)/g, '$1')
    .replace(/<[^>]*>/g, '')
    .trim()
    .toLowerCase()
    .replace(/[^\p{L}\p{N}\s_-]/gu, '')
    .replace(/\s+/g, '-');
}

function pageAnchors(markdown: string): Set<string> {
  const anchors = new Set<string>();
  for (const match of markdown.matchAll(/\bid="([^"]+)"/g)) {
    anchors.add(match[1]);
  }
  for (const line of markdown.split('\n')) {
    const heading = line.match(/^#{1,6}\s+(.*)$/);
    if (heading) {
      anchors.add(slugifyHeading(heading[1]));
    }
  }
  return anchors;
}

function addAuthoredValidationPages(pages: Map<string, string>, anchors: Map<string, Set<string>>): void {
  for (const file of walk(outRoot)) {
    let slug = toPosix(relative(outRoot, file)).replace(/\.mdx$/, '');
    if (slug === 'index') {
      slug = '';
    } else if (slug.endsWith('/index')) {
      slug = slug.slice(0, -'/index'.length);
    }
    const markdown = readFileSync(file, 'utf8');
    pages.set(slug, markdown);
    anchors.set(slug, pageAnchors(markdown));
  }
}

function validateRelativeLinks(pages: Map<string, string>, anchors: Map<string, Set<string>>): void {
  for (const [slug, markdown] of pages) {
    for (const match of markdown.matchAll(/\]\(([^)\s]+)\)/g)) {
      const target = match[1];
      if (
        target.startsWith('http://') ||
        target.startsWith('https://') ||
        target.startsWith('mailto:')
      ) {
        continue;
      }
      const [pathPart, fragment] = target.split('#', 2);
      if (!pathPart) {
        if (fragment && !anchors.get(slug)?.has(fragment)) {
          throw new Error(`${slug}: anchor not found: ${target}`);
        }
        continue;
      }
      if (!pathPart.startsWith(basePrefix)) {
        throw new Error(`${slug}: link does not start with ${basePrefix}: ${target}`);
      }
      const targetSlug = pathPart.slice(basePrefix.length).replace(/^\/|\/$/g, '');
      if (!anchors.has(targetSlug)) {
        throw new Error(`${slug}: link target page not found: ${target}`);
      }
      if (fragment && !anchors.get(targetSlug)?.has(fragment)) {
        throw new Error(`${slug}: anchor not found: ${target}`);
      }
    }
  }
}

function main(): void {
  rmSync(outRoot, { recursive: true, force: true });
  mkdirSync(outRoot, { recursive: true });
  copyAuthoredContent();

  const pages = new Map<string, string>();
  const anchors = new Map<string, Set<string>>();
  addAuthoredValidationPages(pages, anchors);
  const files = walk(docsRoot);
  for (const file of files) {
    if (!file.endsWith('.mdx')) {
      continue;
    }
    const slug = routeForDoc(file);
    let body = readFileSync(file, 'utf8').replace(/\r\n/g, '\n');
    let sourceFrontmatter = '';
    const frontmatter = body.match(/^---\n([\s\S]*?)\n---\n/);
    if (frontmatter) {
      sourceFrontmatter = frontmatter[1].trimEnd();
      body = body.slice(frontmatter[0].length).replace(/^\n+/, '');
    }
    const heading = body.match(/^# (.+)\n/);
    if (!heading) {
      throw new Error(`${relative(repoRoot, file)}: missing top-level heading`);
    }
    const title = heading[1].trim();
    body = body.slice(heading[0].length).replace(/^\n+/, '');
    const description = descriptionFromBody(body);
    body = transformLinks(body, file);

    const meta = [
      sourceFrontmatter,
      `title: ${JSON.stringify(title)}`,
      description ? `description: ${JSON.stringify(description)}` : '',
    ]
      .filter(Boolean)
      .join('\n');
    const output = `---\n${meta}\n---\n\n${body}`;
    pages.set(slug, output);
    anchors.set(slug, pageAnchors(body));

    const outFile = resolve(outRoot, slug + '.mdx');
    mkdirSync(dirname(outFile), { recursive: true });
    writeFileSync(outFile, output, 'utf8');
  }

  validateRelativeLinks(pages, anchors);
  console.log(`Synced ${pages.size} documentation pages to ${relative(repoRoot, outRoot)}`);
}

try {
  main();
} catch (error) {
  console.error(error instanceof Error ? error.message : String(error));
  process.exitCode = 1;
}
