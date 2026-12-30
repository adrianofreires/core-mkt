import { numberBlocks, parsePaper, type PaperField } from '../../../../web/ui-kit';

// Turns a contract that somebody already has, from Word, Google Docs, or another system, into a text of ours.

const BLOCKS =
  'address,article,aside,blockquote,div,dl,dt,dd,footer,form,h1,h2,h3,h4,h5,h6,header,hr,li,main,ol,p,pre,section,table,ul';
const DROPPED =
  'script,style,head,title,meta,link,img,svg,object,iframe,template,noscript,button,input,select,textarea';

const escape = (text: string) =>
  text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

/** Reads lines of plain text as paragraphs. */
export const fromText = (text: string) =>
  clauses(
    text
      .split(/\r?\n/)
      .map((line) => line.trim())
      .filter(Boolean)
      .map((line) => `<p>${escape(line)}</p>`)
      .join(''),
  );

/** Keeps the paragraphs, the titles, the lists, bold, italic, and underline of what somebody copied from elsewhere. */
export function fromHTML(html: string) {
  const body = parsePaper(html);
  body.querySelectorAll(DROPPED).forEach((one) => one.remove());
  body.querySelectorAll<HTMLElement>('span').forEach((mark) => {
    // Word writes the mark of a list as text. A number may be of a clause, so it stays.
    if (/mso-list:\s*ignore/i.test(mark.getAttribute('style') ?? '') && !/[\p{L}\d]/u.test(mark.textContent ?? '')) {
      mark.closest('p')?.setAttribute('data-bullet', '');
      mark.remove();
    }
  });
  const out: string[] = [];
  blocks(body, out);

  return clauses(out.join('').replaceAll('</ul><ul data-word>', '').replaceAll(' data-word', ''));
}

function blocks(parent: Element, out: string[]) {
  let line = '';
  const flush = () => {
    const text = line.replace(/^(?:\s|<br>)+|(?:\s|<br>)+$/g, '');
    if (parsePaper(text).textContent?.trim()) out.push(`<p>${text}</p>`);
    line = '';
  };
  for (const node of parent.childNodes) {
    if (!(node instanceof HTMLElement) || !(node.matches(BLOCKS) || node.querySelector(BLOCKS))) {
      line += inline(node);
      continue;
    }
    flush();
    const name = node.tagName;
    if (name === 'UL' || name === 'OL') {
      const items = [...node.children].map((item) => {
        const inside: string[] = [];
        blocks(item, inside);

        return inside.length > 0 ? `<li>${inside.join('')}</li>` : '';
      });
      const tag = name.toLowerCase();
      if (items.some(Boolean)) out.push(`<${tag}>${items.join('')}</${tag}>`);
    } else if (name === 'H1' || name === 'H2') {
      const text = inline(node).trim();
      if (node.textContent?.trim()) out.push(`<h2>${text.replace(/<\/?strong>/g, '')}</h2>`);
    } else if (name === 'TR') {
      const cells = [...node.children].map((cell) => (cell.textContent ?? '').replace(/\s+/g, ' ').trim());
      if (cells.some(Boolean)) out.push(`<p>${escape(cells.filter(Boolean).join(' | '))}</p>`);
    } else if (node.matches('p,h3,h4,h5,h6') && !node.querySelector(BLOCKS)) {
      line = inline(node);
      if (node.hasAttribute('data-bullet')) {
        const inside = line.trim();
        line = '';
        if (parsePaper(inside).textContent?.trim()) out.push(`<ul data-word><li><p>${inside}</p></li></ul>`);
      } else flush();
    } else blocks(node, out);
  }
  flush();
}

function inline(node: Node): string {
  if (node instanceof Text) return escape(node.data.replace(/[\s\u00a0]+/g, ' '));
  if (!(node instanceof HTMLElement)) return '';
  if (node.tagName === 'BR') return '<br>';
  let text = [...node.childNodes].map(inline).join('');
  if (!text.trim()) return text;
  const { fontWeight, fontStyle, textDecoration } = node.style;
  // Google Docs puts everything inside a <b> that is not bold.
  const bold = fontWeight ? fontWeight === 'bold' || Number(fontWeight) >= 600 : node.matches('b,strong');
  if (bold) text = `<strong>${text}</strong>`;
  if (fontStyle ? fontStyle === 'italic' : node.matches('i,em')) text = `<em>${text}</em>`;
  if (textDecoration ? textDecoration.includes('underline') && !node.matches('a') : node.matches('u'))
    text = `<u>${text}</u>`;

  return text;
}

const HEADING = /^(?:cl[áa]usula|clause)\s+(?:[^\s–—:-]+\s+){0,2}?[^\s–—:-]+?\s*[.:–—-]+\s*(.+)$/iu;
const ITEM = /^(\d+\.\d+)\.?\s+/;

/**
 * Finds the headings of clauses, such as "Clause 1 - Services", so that they number themselves. A long paragraph that only
 * starts with a number stays as it is, and an item loses its number only when ours would be the same, because other parts
 * of the text may mention it.
 */
function clauses(html: string) {
  const body = parsePaper(html);
  const all = [...body.children] as HTMLElement[];
  for (const one of all) {
    if (!one.matches('p,h2')) continue;
    const text = (one.textContent ?? '').replace(/\s+/g, ' ').trim();
    const name = text.length <= 120 && HEADING.exec(text)?.[1];
    if (!name) continue;
    const heading = document.createElement('p');
    heading.dataset.clause = '1';
    heading.textContent = name;
    one.replaceWith(heading);
  }
  if (!body.querySelector('[data-clause]')) return html;
  const now = [...body.children] as HTMLElement[];
  const typed = now.map((one) => (one.matches('p') && ITEM.exec(one.textContent ?? '')?.[1]) || '');
  const ours = numberBlocks(
    now.map((one, at) => one.dataset.clause ?? (typed[at] ? '2' : '')),
    'plain',
    '',
  );
  if (typed.every((number, at) => !number || number === ours[at])) {
    now.forEach((one, at) => {
      if (!typed[at]) return;
      one.dataset.clause = '2';
      cut(one, ITEM.exec(one.textContent ?? '')![0].length);
    });
  }

  return body.innerHTML;
}

/** Takes the first letters of a paragraph away, whatever they are inside of. */
function cut(one: Node, count: number): number {
  for (const child of Array.from(one.childNodes)) {
    if (count === 0) return 0;
    if (child instanceof Text) {
      const part = Math.min(count, child.data.length);
      child.data = child.data.slice(part);
      count -= part;
    } else {
      count = cut(child, count);
      if (!child.textContent && !(child instanceof HTMLBRElement)) child.remove();
    }
  }

  return count;
}

const NAME = /\{+\s*(contact_firstname\s*\}+\s*\{+\s*contact_lastname|[\p{L}\d_][\p{L}\d_. -]{0,59}?)\s*\}+/gu;
const keyOf = (name: string) => name.replace(/[\s{}]+/g, ' ').trim();

/** The names between braces of a text, each one once, and in how many places. */
export function namesIn(html: string) {
  const found = new Map<string, number>();
  for (const block of parsePaper(html).children) {
    for (const [, name] of (block.textContent ?? '').matchAll(NAME)) {
      found.set(keyOf(name), (found.get(keyOf(name)) ?? 0) + 1);
    }
  }

  return [...found].map(([name, count]) => ({ name, count }));
}

// The names of Perfex CRM. The person confirms each one.
const GUESSES = new Map([
  ['client_company', 'client.name'],
  ['client_vat_number', 'client.document'],
  ['client_address', 'client.address'],
  ['client_phonenumber', 'client.phone'],
  ['contact_email', 'client.email'],
  ['contact_phonenumber', 'client.phone'],
  ['contact_firstname contact_lastname', 'client.signer'],
  ['contact_firstname', 'client.signer'],
  ['contact_title', 'client.signer_position'],
  ['contract_id', 'contract.code'],
  ['contract_subject', 'contract.title'],
  ['contract_datestart', 'contract.start'],
  ['contract_dateend', 'contract.end'],
  ['contract_contract_value', 'values.total'],
]);

/** What each name of another system probably is here. */
export function guess(name: string, fields: PaperField[]) {
  const field = GUESSES.get(name);

  return field && fields.some((one) => one.name === field) ? field : '';
}

/** Puts fields in the place of the names that the person matched, by name. */
export function replaceNames(html: string, matched: Record<string, string>, fields: PaperField[]) {
  const body = parsePaper(html);
  for (const block of Array.from(body.children)) {
    const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT);
    const texts: Text[] = [];
    while (walker.nextNode()) texts.push(walker.currentNode as Text);
    // A name with a part in bold is still one name.
    const whole = texts.map(({ data }) => data).join('');
    for (const match of [...whole.matchAll(NAME)].reverse()) {
      const field = fields.find((one) => one.name === matched[keyOf(match[1])]);
      if (!field) continue;
      let from = match.index;
      let left = match[0].length;
      const mark = document.createElement(field.block ? 'div' : 'span');
      mark.dataset.field = field.name;
      for (const text of texts) {
        const size = text.data.length;
        if (left > 0 && from < size) {
          const part = Math.min(left, size - from);
          if (!mark.parentNode && !field.block) {
            const rest = text.splitText(from);
            rest.data = rest.data.slice(part);
            text.after(mark);
          } else text.data = text.data.slice(0, from) + text.data.slice(from + part);
          left -= part;
          from = 0;
        } else from -= size;
        if (left === 0) break;
      }
      if (field.block) block.after(mark);
    }
    if (!block.textContent?.trim() && !block.querySelector('[data-field]') && !block.matches('hr,[data-field]')) {
      block.remove();
    }
  }

  return body.innerHTML;
}
