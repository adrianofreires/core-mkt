import { expect, test } from 'vite-plus/test';
import { findFixedTexts } from './check-i18n.mjs';

const texts = (code) => findFixedTexts('screen.tsx', code).map(({ text }) => text);

test.each([
  ['<p>save</p>', 'save'],
  ['<p>{"save"}</p>', 'save'],
  ['<p>{done ? "ready" : null}</p>', 'ready'],
  ['<p>{done && "ready"}</p>', 'ready'],
  ['<p>{name || "nobody"}</p>', 'nobody'],
  ['<p>{`by ${name}`}</p>', 'by'],
  ['<p>{"by " + name}</p>', 'by'],
  ['<input placeholder="search" />', 'search'],
  ['<nav aria-label={"main menu"} />', 'main menu'],
  ['<Shell pageTitle="tasks" />', 'tasks'],
  ['const item = { label: "tasks" }', 'tasks'],
  ['document.title = "tasks"', 'tasks'],
  ['const action = "Save changes"', 'Save changes'],
  ['toast("Saved")', 'Saved'],
  ['<p>Olá</p>', 'Olá'],
])('finds the fixed text in %s', (code, want) => {
  expect(texts(code)).toEqual([want]);
});

test.each([
  '<p className="text-sm font-medium" role="status">{t("core.start.now")}</p>',
  '<a href="/">{agency.name} · 100%</a>',
  'if (event.key === "Escape") close()',
  'throw new Error("Not for people")',
  'console.error("Not for people")',
  'import { x } from "Module"',
  '<h1>Core MKT</h1>',
  '<kbd>Ctrl K</kbd>',
])('accepts %s', (code) => {
  expect(texts(code)).toEqual([]);
});
