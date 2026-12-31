#!/usr/bin/env node
// Documentation index and link check.
//
// Two things had drifted and nobody noticed: two relative links in a dated
// audit note pointed one directory too high, and README.md's table covered 19
// of the 80 top-level documents in docs/ while calling itself the index. Both
// are invisible in review and cost a reader's time. This checks them.
//
// Usage:
//   node script/docs-index.mjs          check, exit 1 on a problem
//   node script/docs-index.mjs --write  regenerate the list, then check
//
// README_zh-cn.md is the same page in Chinese. It once fell 129 lines behind, so it
// carries the same generated block, and its sections, tables and links are compared
// with README.md. What the sentences say still needs a reader.
//
// The generated block lists the documents a README does not link anywhere
// else, labelled with each document's own first heading, so nothing here
// invents a description. Dated records under docs/audits/ are checked for dead
// links but are not listed: they are snapshots, not a map. That directory once held
// three scripts that change production machines, so what may stay there is checked
// too, against the rules and the lists in docs/audits/README.md.

import { execFileSync } from "node:child_process";
import { existsSync, readFileSync, readdirSync, renameSync, writeFileSync } from "node:fs";
import { dirname, join, relative, resolve } from "node:path";

const root = resolve(import.meta.dirname, "..");
const READMES = ["README.md", "README_zh-cn.md"];
const START = "<!-- docs-index:start -->";
const END = "<!-- docs-index:end -->";

const problems = [];
const linkedPaths = new Set();

// Tracked markdown only: build output and node_modules are not documentation,
// and `git ls-files` is what reviewers and CI both see.
function trackedMarkdown() {
  const out = execFileSync("git", ["ls-files", "-z", "*.md"], { cwd: root, encoding: "utf8" });
  return out.split("\0").filter(Boolean).map((path) => join(root, path));
}

// Text that looks like a link but is not one: fenced blocks, HTML comments and
// inline code. Removing it keeps examples and notes from failing the check.
function stripNonProse(text) {
  return text
    .replace(/^ {0,3}(```|~~~)[^\n]*\n[\s\S]*?^ {0,3}\1[^\n]*$/gm, "")
    .replace(/<!--[\s\S]*?-->/g, "")
    .replace(/`[^`\n]*`/g, "");
}

const INLINE_LINK = /\[[^\]]*\]\(\s*(<[^>\n]*>|[^)\s]+)(?:\s+("[^"]*"|'[^']*'|\([^)]*\)))?\s*\)/g;
const REFERENCE_DEFINITION = /^ {0,3}\[[^\]]+\]:\s*(<[^>\n]*>|\S+)/gm;

function targetsIn(text) {
  const prose = stripNonProse(text);
  const targets = [];
  for (const match of prose.matchAll(INLINE_LINK)) targets.push(match[1]);
  for (const match of prose.matchAll(REFERENCE_DEFINITION)) targets.push(match[1]);
  return targets
    .map((target) => target.replace(/^<|>$/g, "").split("#")[0])
    .filter((target) => target && !/^(?:[a-z][a-z0-9+.-]*:|\/\/|\/)/i.test(target));
}

function checkFile(path, text, extraSet, report = true) {
  for (const target of targetsIn(text)) {
    let decoded = target;
    try {
      decoded = decodeURIComponent(target);
    } catch {
      if (report) problems.push(`${relative(root, path)} has a malformed link target: ${target}`);
      continue;
    }
    const resolved = resolve(dirname(path), decoded);
    if (!existsSync(resolved)) {
      if (report) problems.push(`${relative(root, path)} links to ${target}, which does not exist`);
    } else {
      linkedPaths.add(resolved);
      if (extraSet) extraSet.add(resolved);
    }
  }
}

function splitBlock(text) {
  const start = text.indexOf(START);
  const end = text.indexOf(END);
  if (start === -1 || end === -1 || end < start) return null;
  if (text.indexOf(START, start + START.length) !== -1) return null;
  if (text.indexOf(END, end + END.length) !== -1) return null;
  return { before: text.slice(0, start + START.length), block: text.slice(start + START.length, end), after: text.slice(end) };
}

function heading(path) {
  const text = stripNonProse(readFileSync(path, "utf8").replace(/^---\n[\s\S]*?\n---\n/, ""));
  const line = text.split("\n").find((candidate) => candidate.startsWith("# "));
  return (line ? line.replace(/^#\s+/, "") : relative(root, path)).trim();
}

const docs = readdirSync(join(root, "docs"))
  .filter((name) => name.endsWith(".md"))
  .sort()
  .map((name) => ({ name, path: join(root, "docs", name) }));

for (const path of trackedMarkdown()) checkFile(path, readFileSync(path, "utf8"));

const render = (list) => list.map((doc) => `- [${heading(doc.path)}](./docs/${doc.name})`).join("\n");

function loadReadme(name) {
  const path = join(root, name);
  const text = readFileSync(path, "utf8");
  const parts = splitBlock(text);
  // The generated block's own entries must not count as coverage, or every
  // document it lists would look linked and the list could never be rebuilt.
  const linked = new Set();
  const ownText = parts ? parts.before + parts.after : text;
  checkFile(path, ownText, linked, false);
  return { name, path, ownText, parts, unlinked: docs.filter((doc) => !linked.has(doc.path)) };
}

// The outline of a page in document order: headings, tables with their number of
// rows, and code blocks. The words differ between languages, this does not.
function outline(text) {
  const items = [];
  let fence = false;
  let rows = 0;
  for (const line of text.replace(/<!--[\s\S]*?-->/g, "").split("\n")) {
    const isRow = !fence && line.startsWith("|");
    if (isRow) rows += 1;
    else if (rows) {
      items.push(`a table of ${rows} lines`);
      rows = 0;
    }
    if (line.startsWith("```")) {
      fence = !fence;
      if (fence) items.push("a code block");
    } else if (!fence && /^#{1,6} /.test(line)) items.push(`the heading "${line}"`);
  }
  if (rows) items.push(`a table of ${rows} lines`);
  return items;
}

function compareReadmes(first, second) {
  const [a, b] = [outline(first.ownText), outline(second.ownText)];
  const kind = (item) => item?.replace(/"(#+) .*"/, "$1");
  const at = a.findIndex((item, index) => kind(item) !== kind(b[index]));
  if (at !== -1 || a.length !== b.length) {
    const index = at === -1 ? a.length : at;
    problems.push(`${second.name} has ${b[index] ?? "nothing more"} where ${first.name} has ${a[index] ?? "nothing more"}`);
  }
  // The generated blocks are left out: their own check covers them.
  const links = (readme) => new Set([...stripNonProse(readme.ownText).matchAll(INLINE_LINK)].map((match) => match[1]).filter((target) => !target.startsWith("#")));
  const [x, y] = [links(first), links(second)];
  for (const target of x) if (!y.has(target)) problems.push(`${second.name} does not link to ${target}, but ${first.name} does`);
  for (const target of y) if (!x.has(target)) problems.push(`${first.name} does not link to ${target}, but ${second.name} does`);
}

// Only the index tells a mode and a blob the same way on every system: a checkout on
// Windows has neither the executable bit nor, always, the same line endings.
function checkAudits() {
  const directory = "docs/audits/";
  const policy = `${directory}README.md`;
  const rows = readFileSync(join(root, policy), "utf8").split("\n").filter((line) => line.startsWith("|"));
  const inTable = (...parts) => rows.some((row) => parts.every((part) => row.includes(part)));
  const audits = new Set();
  const index = execFileSync("git", ["ls-files", "-s", "-z", directory], { cwd: root, encoding: "utf8" });
  for (const entry of index.split("\0").filter(Boolean)) {
    const [, mode, blob, path] = entry.match(/^(\d+) ([0-9a-f]+) \d\t(.+)$/s);
    const name = path.slice(directory.length);
    if (name.includes("/")) audits.add(name.split("/")[0]);
    const text = execFileSync("git", ["cat-file", "blob", blob], { cwd: root, encoding: "latin1" });
    if (mode !== "100644" || text.startsWith("#!") || /\.(?:sh|bash|zsh|ps1|psm1|bat|cmd)$/i.test(name)) {
      problems.push(`${path} can be run as it is; ${policy} says what to do with it`);
    } else if (!/\.(?:md|txt)$/.test(name) && !inTable(`](./${name})`, `\`${blob.slice(0, 12)}\``)) {
      problems.push(`${policy} does not list ${path} with the blob ${blob.slice(0, 12)}`);
    }
  }
  for (const audit of audits) {
    if (!inTable(`| [\`${audit}\`](./${audit}/`)) problems.push(`${policy} has no line for the audit ${audit}`);
  }
}

let readmes = READMES.map(loadReadme);
const unreachable = docs.filter((doc) => !linkedPaths.has(doc.path));

if (process.argv.includes("--write")) {
  // Never rewrite a file that already has dead links: the writer would look as
  // if it had fixed something.
  if (problems.length) {
    console.error(`refusing to write: ${problems.length} link problem(s) first`);
    for (const problem of problems) console.error(`  - ${problem}`);
    process.exit(1);
  }
  for (const { name, parts } of readmes) {
    if (parts) continue;
    console.error(`${name} is missing ${START} / ${END}, or has them out of order.`);
    process.exit(1);
  }
  for (const { name, path, parts, unlinked } of readmes) {
    const temp = `${path}.tmp`;
    writeFileSync(temp, `${parts.before}\n${render(unlinked)}\n${parts.after}`);
    renameSync(temp, path);
    console.log(`wrote ${unlinked.length} entries into ${name}`);
  }
  readmes = READMES.map(loadReadme);
}

for (const doc of unreachable) {
  problems.push(`docs/${doc.name} is not linked from README.md (run: node script/docs-index.mjs --write)`);
}
for (const { name, parts, unlinked } of readmes) {
  if (!parts) {
    problems.push(`${name} is missing ${START} / ${END}, or has them out of order`);
  } else if (parts.block.trim() !== render(unlinked).trim()) {
    problems.push(`the generated list in ${name} is stale (run: node script/docs-index.mjs --write)`);
  }
}
compareReadmes(...readmes);
checkAudits();

if (problems.length) {
  console.error(`documentation check failed (${problems.length}):`);
  for (const problem of problems) console.error(`  - ${problem}`);
  process.exit(1);
}
console.log(`documentation check passed: ${trackedMarkdown().length} markdown files, ${docs.length} documents in docs/`);
