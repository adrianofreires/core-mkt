import { useEffect, useState } from 'react';
import {
  Button,
  Drawer,
  Notice,
  SelectField,
  TextField,
  formatDate,
  formatMoney,
  moduleText,
  t,
} from '../../../../web/ui-kit';
import { plain } from '../filters';
import { MUTED } from '../look';
import { Options } from '../Options';
import { optionText } from '../types';
import { findPool, type Part, type Pool, type Sent } from './server';
import { about, missing, readSeveral, reasons, severalAnswer, type Several } from './several';

interface SeveralDrawerProps {
  path: string;
  texts: string;
  sent: Sent;
  at: number;
  currency: string;
  /** The answer that the line has now, when it is many records. */
  value: string;
  /** Whether a part may still be the answer of this line. */
  isFree: (value: string) => boolean;
  onClose: () => void;
  onUse: (answer: string, parts: Part[], why: string) => void;
}

/** With more than this, a person looks for a part by its name. */
const MANY_PARTS = 8;

/** One movement of the bank that is many records. What they are worth together has to explain all of it. */
export function SeveralDrawer(props: SeveralDrawerProps) {
  const { path, texts, sent, at, currency, value, isFree, onClose, onUse } = props;
  const line = sent.lines[at];
  const [pool, setPool] = useState<Pool>();
  const [failed, setFailed] = useState(false);
  const [chosen, setChosen] = useState<Several>(value ? readSeveral(value) : { parts: [] });
  const [whose, setWhose] = useState('');
  const [words, setWords] = useState('');

  useEffect(() => {
    let open = true;
    findPool(path, { ...sent, lines: [sent.lines[at]] })
      .then((answer) => open && (answer.pool ? setPool(answer.pool) : setFailed(true)))
      .catch(() => open && setFailed(true));

    return () => {
      open = false;
    };
  }, [path, sent, at]);

  const money = (amount: number) => formatMoney(amount, currency);
  const all = (pool?.parts ?? []).filter((one) => isFree(one.value));
  const taken = (pool?.parts.length ?? 0) - all.length;
  const parts = all.filter((one) => chosen.parts.includes(one.value));
  const groups = [...new Set(all.flatMap((one) => one.group ?? []))].sort((a, b) => a.localeCompare(b));
  const wanted = plain(words);
  const shown = all.filter(
    (one) =>
      chosen.parts.includes(one.value) ||
      ((!whose || one.group === whose) && plain(`${one.text} ${one.group ?? ''}`).includes(wanted)),
  );

  const apart = missing(parts, line.amount);
  const gaps = pool && parts.length > 0 && apart > 0 ? reasons(pool, parts, apart) : [];
  const gap = gaps.find((one) => one.value === chosen.less);
  const choices = gap?.which ? about(gap, parts, apart) : [];
  const which = choices.length === 1 ? choices[0] : choices.find((one) => one.value === chosen.which);
  const more = apart < 0 ? pool?.more.find((one) => one.value === chosen.more) : undefined;
  const ready = parts.length > 0 && (apart === 0 || (apart < 0 ? !!more : !!gap && (!gap.which || !!which)));

  const toggle = (part: string) =>
    setChosen({
      ...chosen,
      parts: chosen.parts.includes(part) ? chosen.parts.filter((one) => one !== part) : [...chosen.parts, part],
    });
  const use = () => {
    const why = more
      ? `${optionText(more)}: ${money(-apart)}`
      : gap
        ? `${moduleText(gap.label)}${which ? ` (${which.text})` : ''}: ${money(apart)}`
        : '';
    const values = parts.map((one) => one.value);
    onUse(severalAnswer({ parts: values, less: gap?.value, which: which?.value, more: more?.value }), parts, why);
  };

  return (
    <Drawer
      title={moduleText(`${texts}statement_which_${line.amount > 0 ? 'in' : 'out'}`)}
      onClose={onClose}
      footer={
        <>
          <Button variant="primary" disabled={!ready} onClick={use}>
            {t('core.statement.many_use')}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
        </>
      }
    >
      <div className="space-y-4 text-sm">
        <p className={MUTED}>
          {formatDate(line.day)} · <bdi className="break-words">{line.text || t('core.statement.no_text')}</bdi> ·{' '}
          <span className="tabular-nums">{money(line.amount)}</span>
        </p>
        {failed && <Notice tone="danger">{t('core.statement.many_failed')}</Notice>}
        {pool && pool.parts.length === 0 && <p>{t('core.statement.many_none')}</p>}
        {all.length > 0 && (
          <>
            {(groups.length > 1 || all.length > MANY_PARTS) && (
              <div className="grid gap-3 sm:grid-cols-2">
                {groups.length > 1 && (
                  <SelectField
                    label={t('core.statement.many_whose')}
                    value={whose}
                    onChange={(event) => setWhose(event.target.value)}
                  >
                    <option value="">{t('core.statement.many_all')}</option>
                    {groups.map((one) => (
                      <option key={one}>{one}</option>
                    ))}
                  </SelectField>
                )}
                {all.length > MANY_PARTS && (
                  <TextField
                    type="search"
                    label={t('core.statement.many_search')}
                    value={words}
                    onChange={(event) => setWords(event.target.value)}
                  />
                )}
              </div>
            )}
            <ul className="divide-y divide-[var(--border-subtle)] border-y border-[var(--border-subtle)]">
              {shown.map((one) => (
                <li key={one.value}>
                  <label className="flex min-h-11 cursor-pointer items-start gap-3 py-2">
                    <input
                      type="checkbox"
                      className="mt-0.5 size-4 shrink-0 accent-[var(--accent-solid)]"
                      checked={chosen.parts.includes(one.value)}
                      onChange={() => toggle(one.value)}
                    />
                    <span className="min-w-0 flex-1">
                      <bdi className="block break-words">{one.text}</bdi>
                      <span className={`text-xs ${MUTED}`}>
                        {one.group && !one.text.includes(one.group) && `${one.group}, `}
                        {one.detail}
                      </span>
                    </span>
                    <span className="whitespace-nowrap tabular-nums">{money(one.amount)}</span>
                  </label>
                </li>
              ))}
            </ul>
            {shown.length === 0 && <p className={MUTED}>{t('core.statement.many_nothing')}</p>}
          </>
        )}
        {taken > 0 && <p className={MUTED}>{t('core.statement.many_taken', { count: taken })}</p>}
        {parts.length > 0 && (
          <div className="space-y-3" aria-live="polite">
            <p>
              {t('core.statement.many_sum', {
                sum: money(apart + Math.abs(line.amount)),
                bank: money(Math.abs(line.amount)),
              })}{' '}
              {apart === 0 && t('core.statement.many_same')}
            </p>
            {apart < 0 && (
              <SelectField
                label={t('core.statement.many_more', { amount: money(-apart) })}
                value={more?.value ?? ''}
                onChange={(event) => setChosen({ ...chosen, more: event.target.value })}
              >
                <option value="">{t('core.statement.choose')}</option>
                <Options options={pool?.more ?? []} />
              </SelectField>
            )}
            {apart > 0 && gaps.length === 0 && <p>{t('core.statement.many_no_gap')}</p>}
            {gaps.length > 0 && (
              <fieldset className="space-y-1">
                <legend className="font-medium">{t('core.statement.many_less', { amount: money(apart) })}</legend>
                {gaps.map((one) => (
                  <label key={one.value} className="flex min-h-10 cursor-pointer items-center gap-2.5 max-md:min-h-11">
                    <input
                      type="radio"
                      name="gap"
                      className="size-4 shrink-0 accent-[var(--accent-solid)]"
                      checked={gap?.value === one.value}
                      onChange={() => setChosen({ ...chosen, less: one.value })}
                    />
                    <span>
                      <span className="block">{moduleText(one.label)}</span>
                      <span className={`block text-xs ${MUTED}`}>{moduleText(one.hint)}</span>
                    </span>
                  </label>
                ))}
              </fieldset>
            )}
            {choices.length > 1 && (
              <SelectField
                label={t('core.statement.many_which')}
                value={which?.value ?? ''}
                onChange={(event) => setChosen({ ...chosen, which: event.target.value })}
              >
                <option value="">{t('core.statement.choose')}</option>
                {choices.map((one) => (
                  <option key={one.value} value={one.value}>
                    {one.text}
                  </option>
                ))}
              </SelectField>
            )}
          </div>
        )}
      </div>
    </Drawer>
  );
}
