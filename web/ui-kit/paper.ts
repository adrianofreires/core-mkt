import { moduleText } from './i18n';

// The text of a document, as sdk.Paper describes it, for the editor and for the preview.

/** Something that a text takes from the record: sdk.PaperField. */
export interface PaperField {
  name: string;
  label?: string;
  text?: string;
  group: string;
  /** The key of what goes in {name} of the label. */
  of?: string;
  value?: string;
  /** It stands on its own line: a table, or the places to sign. */
  block?: boolean;
  table?: { head: string[]; rows: string[][]; foot?: string[][]; amounts?: boolean };
  signs?: { name: string; about: string[] }[];
  /** The key of why the record has no such thing. */
  unused?: string;
  where?: 'record' | 'client' | 'signers' | 'company';
}

/** How the documents of an agency look: papers.Look. */
export interface PaperLook {
  /** The address of the logo, or empty for the symbol and the name of the agency. */
  logo: string;
  place: 'start' | 'center' | 'none';
  everyPage: boolean;
  numbers: 'words' | 'plain' | 'none';
  justified: boolean;
  footer: string;
  /** For how many years after the end the agency keeps what people signed, or zero for always. */
  keep?: number;
}

export const paperFieldName = (field: PaperField) =>
  field.text ?? moduleText(field.label ?? '', { name: field.of ? moduleText(field.of) : '' });

/** Whether the paper has nothing to write in the place of the field. */
export const isEmptyField = (field?: PaperField) => !field?.value && !field?.table && !field?.signs?.length;

/**
 * How each block of a text starts. Clauses has "1" for the heading of a clause, "2" for an item of it, and nothing for the
 * others. The server does the same for the PDF, in internal/core/paper, and both follow testdata/paper.json.
 */
export function numberBlocks(clauses: string[], numbers: PaperLook['numbers'], clause: string): string[] {
  let heading = 0;
  let item = 0;

  return clauses.map((level) => {
    if (numbers === 'none' || (level !== '1' && level !== '2')) return '';
    if (level === '1') {
      heading++;
      item = 0;

      return `${numbers === 'words' ? clause.replaceAll('{number}', String(heading)) : heading}.`;
    }
    item++;

    return heading > 0 ? `${heading}.${item}` : String(item);
  });
}

/** Reads the HTML of a text. Nothing in it runs or loads. */
export const parsePaper = (html: string) => new DOMParser().parseFromString(html, 'text/html').body;

/** The fields that a text uses, each one once. */
export const paperFields = (html: string) => [
  ...new Set(
    [...parsePaper(html).querySelectorAll<HTMLElement>('[data-field]')].map(({ dataset }) => dataset.field ?? ''),
  ),
];

const BRACES = /\{+\s*[\p{L}\d_][\p{L}\d_. -]{0,59}\}+/gu;

/** The names between braces that somebody wrote or brought from another system, each one once. */
export const leftBraces = (html: string) => [
  ...new Set([...parsePaper(html).children].flatMap((block) => block.textContent?.match(BRACES) ?? [])),
];
