import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const html = readFileSync(new URL('../static/index.html', import.meta.url), 'utf8');
const css = readFileSync(new URL('../static/style.css', import.meta.url), 'utf8');

// --bg from style.css: first match is light, the one inside the dark media query is dark.
function cssBg() {
  const [light, dark] = [...css.matchAll(/--bg:\s*(#[0-9a-f]{6})/gi)].map(m => m[1].toLowerCase());
  return { light, dark };
}

test('declares light and dark color-scheme', () => {
  assert.match(html, /<meta name="color-scheme" content="light dark">/);
});

test('inline background comes before any stylesheet', () => {
  const style = html.indexOf('<style>');
  const link = html.indexOf('<link rel="stylesheet"');
  assert.ok(style > 0 && style < link, 'inline <style> must precede stylesheet links');
});

test('inline background matches style.css --bg in both themes', () => {
  const { light, dark } = cssBg();
  const inline = html.slice(html.indexOf('<style>'), html.indexOf('</style>')).toLowerCase();
  const [inLight, inDark] = [...inline.matchAll(/background:(#[0-9a-f]{6})/g)].map(m => m[1]);
  assert.equal(inLight, light);
  assert.equal(inDark, dark);
});
