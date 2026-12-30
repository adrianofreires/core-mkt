import '../../../../web/ui-kit/paper.css';
import { useMemo, type ReactNode } from 'react';
import { usePage } from '@inertiajs/react';
import {
  AgencyMark,
  isEmptyField,
  moduleText,
  numberBlocks,
  paperFieldName,
  parsePaper,
  t,
  type PaperField,
} from '../../../../web/ui-kit';
import type { SharedProps } from '../../layouts/AgencyLayout';
import type { Letter } from './paper';

const LINE = 'border border-[var(--border-subtle)] px-2.5 py-1.5 align-top';

interface SheetsProps {
  letter: Letter;
  code?: string;
  /** The key of what the record is now. */
  state?: string;
}

/**
 * How a text looks with its values. It is white in the dark theme too, because it is paper. Only the PDF knows where each
 * page ends, so a sheet here goes on until a break that somebody asked for.
 */
export function Sheets({ letter, code, state }: SheetsProps) {
  const { agency } = usePage<SharedProps>().props;
  const { look } = letter;
  const sheets = useMemo(() => draw(letter), [letter]);
  const foot = [code, state && moduleText(state), look.footer].filter(Boolean).join(' · ');

  return (
    <div className="flex flex-col items-center gap-5 rounded-lg bg-[var(--surface-subtle)] p-2 text-start sm:p-5">
      {sheets.map((blocks, at) => (
        <section
          key={at}
          data-theme="light"
          lang={letter.locale}
          aria-label={t('core.paper.sheet', { number: at + 1 })}
          className="paper-sheet flex flex-col rounded-sm bg-[var(--surface-base)] text-[var(--text-primary)] shadow-[var(--shadow-lg)]"
        >
          {look.place !== 'none' && (at === 0 || look.everyPage) && (
            <header
              className={`mb-6 flex items-center gap-2.5 border-b border-[var(--border-subtle)] pb-4 font-semibold ${look.place === 'center' ? 'justify-center' : ''}`}
            >
              {look.logo ? (
                <img src={look.logo} alt={letter.agency} className="max-h-[68px] max-w-[227px] object-contain" />
              ) : (
                <>
                  <AgencyMark name={letter.agency} image={agency.logo} />
                  <bdi>{letter.agency}</bdi>
                </>
              )}
            </header>
          )}
          <div dir="auto" className={`paper-text flex-1 ${look.justified ? 'paper-justified' : ''}`}>
            {blocks}
          </div>
          {foot && <footer className="mt-8 text-[11px] text-[var(--text-secondary)]">{foot}</footer>}
        </section>
      ))}
    </div>
  );
}

function draw({ body, fields, look, clause }: Letter): ReactNode[][] {
  const blocks = [...parsePaper(body).children] as HTMLElement[];
  const starts = numberBlocks(
    blocks.map(({ dataset }) => dataset.clause ?? ''),
    look.numbers,
    clause,
  );
  const sheets: ReactNode[][] = [[]];
  blocks.forEach((block, at) => {
    if (block.tagName === 'HR') sheets.push([]);
    else sheets.at(-1)!.push(show(block, String(at), fields, starts[at]));
  });

  return sheets;
}

/** Turns a node into an element of the page, and knows no other than those of sdk.PaperText. */
function show(node: Node, key: string, fields: PaperField[], start?: string): ReactNode {
  if (node instanceof Text) return node.data;
  if (!(node instanceof HTMLElement)) return null;
  const name = node.dataset.field;
  if (name) return <Value key={key} name={name} field={fields.find((one) => one.name === name)} />;
  const inside = [...node.childNodes].map((child, at) => show(child, String(at), fields));
  switch (node.tagName) {
    case 'BR':
      return <br key={key} />;
    case 'H2':
      return <h2 key={key}>{inside}</h2>;
    case 'UL':
      return <ul key={key}>{inside}</ul>;
    case 'OL':
      return <ol key={key}>{inside}</ol>;
    case 'LI':
      return <li key={key}>{inside}</li>;
    case 'STRONG':
      return <strong key={key}>{inside}</strong>;
    case 'EM':
      return <em key={key}>{inside}</em>;
    case 'U':
      return <u key={key}>{inside}</u>;
    default:
      return (
        <p key={key} data-clause={node.dataset.clause} data-number={start || undefined}>
          {inside.length > 0 ? inside : <br />}
        </p>
      );
  }
}

function Value({ name, field }: { name: string; field?: PaperField }) {
  if (!field || isEmptyField(field)) {
    return (
      <mark
        className="rounded bg-[var(--status-warning-soft)] px-1 text-[var(--status-warning)]"
        title={field ? undefined : name}
      >
        [{field ? paperFieldName(field) : t('core.paper.field_gone')}]
      </mark>
    );
  }
  if (field.table) {
    const { head, rows, foot = [], amounts } = field.table;
    const end = (at: number) => (amounts && at > 0 ? 'text-end tabular-nums' : 'text-start');

    return (
      <div className="overflow-x-auto" role="region" aria-label={paperFieldName(field)} tabIndex={0}>
        <table className="w-full border-collapse text-[13px] leading-normal">
          <thead>
            <tr>
              {head.map((text, at) => (
                <th key={at} scope="col" className={`${LINE} font-semibold break-normal ${end(at)}`}>
                  {text}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {[...rows, ...foot].map((row, line) => (
              <tr key={line} className={line < rows.length ? '' : 'font-semibold'}>
                {row.map((text, at) => (
                  <td key={at} className={`${LINE} break-normal whitespace-pre-line ${end(at)}`}>
                    {text}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    );
  }
  if (field.signs?.length) {
    return (
      <div className="grid gap-x-9 gap-y-11 pt-11 text-xs sm:grid-cols-2">
        {field.signs.map((sign, at) => (
          <div key={at} className="border-t border-[var(--text-primary)] pt-1.5">
            <strong className="block font-semibold">{sign.name}</strong>
            {sign.about.map((line, other) => (
              <span key={other} className="block">
                {line}
              </span>
            ))}
          </div>
        ))}
      </div>
    );
  }

  return <span className="whitespace-pre-line">{field.value}</span>;
}
