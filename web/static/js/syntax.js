// Syntax coloring for the text preview and the editor. A small regex tokenizer per language family, picked by file
// suffix: it colors comments, strings, numbers, keywords and keys, nothing more. Text reaches the page only through esc().
import {esc} from './core.js';

export const MAX = 128 << 10; // shortcut: longer text stays plain, as the editor repaints on every key (~50 ms at 200k chars in Brave); raise it if big files feel fine

const words = s => `\\b(?:${s.trim().split(/\s+/).join('|')})\\b`;
const STR = `"(?:\\\\.|[^"\\\\\\n])*"|'(?:\\\\.|[^'\\\\\\n])*'`;
const NUM = `\\b(?:0[xX][\\da-fA-F_]+|\\d[\\d_]*(?:\\.\\d+)?(?:[eE][+-]?\\d+)?)\\b`;
const EOT = '(?![\\s\\S])'; // end of text: an unclosed string or comment runs to the end, as in editors; a failed scan per opener would be quadratic
const HASH = `(?:^|(?<=\\s))#.*`; // a # starts a comment only at a line start or after a space: not in ${#x}, $# or URLs
// shortcut: one keyword list per family, so a word that is a keyword only in another language of the family is colored too
const C_KW = words(`break case catch class const continue default defer delete do else enum export extends false final finally for
  fn func function go goto if impl import in instanceof interface let match mod mut namespace new nil null package private protected
  public return self static struct super switch this throw throws true try type typeof undefined use var void while yield async await
  int char float double long short unsigned bool string auto sizeof typedef include define pub crate trait where map chan range select`);
const SH_KW = words(`if then else elif fi for while until do done case esac in function return exit local export def class import from as
  pass with lambda yield try except finally raise not and or is None True False del global nonlocal assert break continue elif end
  begin unless module require true false null`);

// Each family: ordered [class, regex] pairs; the leftmost match wins, and on a tie the earlier pair wins.
const C = [['c', '//.*|/\\*[\\s\\S]*?(?:\\*/|' + EOT + ')'], ['s', STR + '|`(?:\\\\.|[^`\\\\])*`?'], ['n', NUM], ['k', C_KW]];
const FAMILY = {
  c: C,
  css: [['c', '/\\*[\\s\\S]*?(?:\\*/|' + EOT + ')'], ['s', STR], ['n', '#[\\da-fA-F]{3,8}\\b|-?\\b\\d+(?:\\.\\d+)?(?:px|em|rem|%|vh|vw|s|ms|deg|fr)?\\b'], ['k', '@[\\w-]+|!important'], ['p', '[\\w-]+(?=\\s*:[^:{;]*[;}])']],
  json: [['p', '"(?:\\\\.|[^"\\\\\\n])*"(?=\\s*:)'], ['s', STR], ['n', '-?' + NUM], ['k', words('true false null')]],
  hash: [['s', '"""[\\s\\S]*?(?:"""|' + EOT + ')|\'\'\'[\\s\\S]*?(?:\'\'\'|' + EOT + ')'], ['c', HASH], ['s', STR], ['n', NUM], ['k', SH_KW]],
  yaml: [['c', HASH], ['p', '^[ \\t-]*[\\w.-]+(?=\\s*[:=])|^\\[.*\\]$'], ['s', STR], ['n', NUM], ['k', words('true false null yes no on off')]],
  html: [['c', '<!--[\\s\\S]*?(?:-->|' + EOT + ')'], ['k', '</?[\\w:-]+|/?>|<!DOCTYPE[^>]*>'], ['p', '[\\w:-]+(?==)'], ['s', STR], ['n', '&#?\\w+;']],
  md: [['k', '^#{1,6} .*'], ['s', '^```[\\s\\S]*?(?:^```|' + EOT + ')|`[^`\\n]+`'], ['p', '^\\s*(?:[-*+]|\\d+\\.) '], ['c', '^>.*']],
  sql: [['c', '--.*|/\\*[\\s\\S]*?(?:\\*/|' + EOT + ')'], ['s', "'(?:''|[^'])*'?"], ['n', NUM], ['k', words(`select from where and or not insert into values update set delete create
    table drop alter add index primary key foreign references join left right inner outer on as group by order having limit offset union
    distinct null is in like between case when then else end exists default unique view begin commit rollback`)]],
};
const EXT = {c: 'js mjs cjs ts tsx jsx go c h cpp cc hpp java rs cs kt swift php scala dart svelte', css: 'css scss',
  json: 'json', hash: 'py sh bash zsh rb pl r mk service desktop', yaml: 'yaml yml toml conf ini cfg env', html: 'html htm xml svg',
  md: 'md', sql: 'sql'};
const BY_EXT = {};
for (const [f, v] of Object.entries(EXT)) for (const x of v.split(' ')) BY_EXT[x] = f;
const BY_NAME = {'.env': 'yaml', makefile: 'hash', dockerfile: 'hash', '.bashrc': 'hash', '.zshrc': 'hash', '.profile': 'hash', '.bash_profile': 'hash'};
const RE = {};

// lang names the family for a file name, or '' for plain text.
export const lang = name => {
  const n = name.toLowerCase(), i = n.lastIndexOf('.');
  return BY_NAME[n] || (i > 0 && BY_EXT[n.slice(i + 1)]) || '';
};

// tokens returns sorted, non-overlapping [start, end, class] ranges, or null for plain text or text longer than MAX.
export function tokens(v, family) {
  const rules = FAMILY[family];
  if (!rules || v.length > MAX) return null;
  const re = RE[family] ||= new RegExp(rules.map(([, r]) => `(${r})`).join('|'), family === 'sql' ? 'gmi' : 'gm');
  const out = [];
  for (const m of v.matchAll(re)) {
    if (!m[0]) continue;
    const k = m.findIndex((g, j) => j > 0 && g !== undefined);
    out.push([m.index, m.index + m[0].length, rules[k - 1][0]]);
  }
  return out;
}

// html renders v with token spans and find marks ([start, end, extra class]); both lists are sorted and non-overlapping.
// A token crossing a mark edge is split, so marks always sit outside spans and their text keeps the token color.
export function html(v, toks, marks = []) {
  if (!toks?.length && !marks.length) return esc(v);
  const cuts = [0, v.length];
  for (const r of toks || []) cuts.push(r[0], r[1]);
  for (const r of marks) cuts.push(r[0], r[1]);
  cuts.sort((a, b) => a - b);
  let out = '', t = 0, m = 0;
  for (let i = 0; i < cuts.length - 1; i++) {
    const a = cuts[i], b = cuts[i + 1];
    if (a === b) continue;
    while (toks && t < toks.length && toks[t][1] <= a) t++;
    while (m < marks.length && marks[m][1] <= a) m++;
    let s = esc(v.slice(a, b));
    if (toks && t < toks.length && toks[t][0] <= a) s = `<span class="tk-${toks[t][2]}">${s}</span>`;
    if (m < marks.length && marks[m][0] <= a) s = `<mark${marks[m][2] ? ` class="${marks[m][2]}"` : ''}>${s}</mark>`;
    out += s;
  }
  return out;
}
