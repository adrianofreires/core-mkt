import { paperFieldName, parsePaper, t, type PaperField } from '../../../../web/ui-kit';
import { words, type Word } from '../reviews/review';

/** A block that changed, and the last heading before it. */
export interface Change {
  under: string;
  parts: Word[];
}

/** The words of each block, with the names of the fields. */
function lines(html: string, fields: PaperField[]) {
  const body = parsePaper(html);
  body.querySelectorAll<HTMLElement>('[data-field]').forEach((mark) => {
    const field = fields.find(({ name }) => name === mark.dataset.field);
    mark.textContent = `[${field ? paperFieldName(field) : t('core.paper.field_gone')}]`;
  });

  return [...body.querySelectorAll<HTMLElement>('p,h2,hr,div[data-field]')].map((block) => ({
    heading: block.matches('h2,[data-clause="1"]'),
    text: block.matches('hr') ? t('core.paper.page_break') : (block.textContent ?? '').replace(/\s+/g, ' ').trim(),
  }));
}

/** What changed from a text to the next one, block by block and then word by word. */
export function changesOf(before: string, after: string, fields: PaperField[]): Change[] {
  const [a, b] = [lines(before, fields), lines(after, fields)];
  const longest = Array.from({ length: a.length + 1 }, () => new Uint32Array(b.length + 1));
  for (let i = a.length - 1; i >= 0; i--)
    for (let j = b.length - 1; j >= 0; j--)
      longest[i][j] =
        a[i].text === b[j].text ? longest[i + 1][j + 1] + 1 : Math.max(longest[i + 1][j], longest[i][j + 1]);
  const all: Change[] = [];
  let [i, j, under] = [0, 0, ''];
  while (i < a.length || j < b.length) {
    const [out, into]: [string[], string[]] = [[], []];
    const above: string[] = [];
    while ((i < a.length || j < b.length) && a[i]?.text !== b[j]?.text) {
      if (i < a.length && (j >= b.length || longest[i + 1][j] >= longest[i][j + 1])) out.push(a[i++].text);
      else {
        above.push(b[j].heading ? '' : under);
        if (b[j].heading) under = b[j].text;
        into.push(b[j++].text);
      }
    }
    for (let at = 0; at < Math.max(out.length, into.length); at++) {
      const parts = words(out[at] ?? '', into[at] ?? '').filter(({ text }) => text);
      if (parts.length > 0) all.push({ under: above[at] ?? under, parts });
    }
    if (i < a.length && j < b.length) {
      if (b[j].heading) under = b[j].text;
      i++;
      j++;
    }
  }

  return all;
}
