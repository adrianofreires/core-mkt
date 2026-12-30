import { useEffect, useRef, useState } from 'react';
import {
  Button,
  CheckboxField,
  EVERY,
  MAX_INSTALLMENTS,
  MAX_LINES,
  MAX_PIECES,
  MAX_QUANTITY,
  Notice,
  SelectField,
  TextField,
  divide,
  formatList,
  formatMoney,
  moduleText,
  sumOf,
  t,
  type Bill,
  type Deal,
  type DealLine,
  type Money,
} from '../../../web/ui-kit';
import { currencyWords } from '../hours/time';
import { AmountsField } from '../records/AmountsField';
import { encodeRow, rowOf, type Values } from '../records/fields';
import { GROUP, MUTED } from '../records/look';
import type { Field, Option } from '../records/types';
import { BILLS, counted, lineFrom, newLine, onlyIn, readDeal, reprice, spanOf, usualPrice, type DealForm, type Kept } from './deal';
import { CountInput, MoneyInput, PercentInput, ScopeFields } from './inputs';
import { ServicePicker } from './ServicePicker';

const TAG = 'rounded-full bg-[var(--surface-subtle)] px-2 py-0.5 text-xs font-normal text-[var(--text-secondary)]';

interface DealFieldProps {
  field: Field;
  values: Values;
  error?: string;
  onChange: (value: string[]) => void;
}

/** The services of a deal, what each one costs, and when it is charged: sdk.FieldDeal. */
export function DealField({ field, values, error, onChange }: DealFieldProps) {
  const form = field.deal!;
  const text = values[field.name]?.[0] ?? '';
  const deal = readDeal(text);
  const currency = values[form.currency]?.[0] ?? '';
  const services = form.services ?? [];
  const [picking, setPicking] = useState(false);
  const [open, setOpen] = useState<number[]>([]);
  // The lines have no ID, and what somebody is typing has to stay in its line when another one leaves.
  const last = useRef(deal.lines.length);
  const [keys, setKeys] = useState(() => deal.lines.map((_, at) => at));
  const put = (change: Partial<Deal>) => onChange([JSON.stringify({ ...deal, ...change })]);

  const [kept, setKept] = useState<Kept>({});
  const before = useRef({ currency, text });
  useEffect(() => {
    const was = before.current;
    before.current = { currency, text };
    // When both change, the server filled the services in, as a template does, and they are already in this currency.
    if (was.currency === currency || was.text !== text || !deal.lines.length) return;
    const now = reprice(deal, keys, kept, was.currency, currency, services);
    setKept(now.kept);
    put(now.deal);
  }, [currency, text]);
  /** What a line without an amount had in another currency. */
  const left = (key: number): Money | undefined =>
    Object.entries(kept[key] ?? {}).flatMap(([code, { price }]) =>
      code !== currency && price > 0 ? [{ currency: code, amount: price }] : [],
    )[0];

  const add = (lines: DealLine[], opened: boolean) => {
    const fresh = lines.map(() => last.current++);
    setKeys([...keys, ...fresh]);
    if (opened) setOpen([...open, ...fresh]);
    put({ lines: [...deal.lines, ...lines] });
  };

  return (
    <div className="space-y-6 text-start">
      {form.home && form.foreign && currency !== form.home && (
        <Notice tone="warning">{moduleText(form.foreign)}</Notice>
      )}
      <div className="space-y-3">
        {deal.lines.length === 0 && <p className={`text-sm ${MUTED}`}>{t('core.deal.none')}</p>}
        <ul className="space-y-3">
          {deal.lines.map((line, at) => (
            <li key={keys[at]}>
              <Line
                line={line}
                number={at + 1}
                form={form}
                currency={currency}
                left={left(keys[at])}
                open={open.includes(keys[at])}
                onOpen={(show) => setOpen(show ? [...open, keys[at]] : open.filter((key) => key !== keys[at]))}
                onChange={(change) => put({ lines: deal.lines.with(at, { ...line, ...change }) })}
                onRemove={() => {
                  setKeys(keys.toSpliced(at, 1));
                  put({ lines: deal.lines.toSpliced(at, 1) });
                }}
              />
            </li>
          ))}
        </ul>
        {error && (
          <p role="alert" className="text-sm text-[var(--status-danger)]">
            {error}
          </p>
        )}
        {deal.lines.length < MAX_LINES && (
          <div className="flex flex-wrap gap-2">
            {services.length > 0 && <Button onClick={() => setPicking(true)}>{t('core.deal.pick')}</Button>}
            <Button variant={services.length ? 'ghost' : 'secondary'} onClick={() => add([newLine()], true)}>
              {t('core.deal.write')}
            </Button>
          </div>
        )}
      </div>
      <Repeats deal={deal} start={values[form.start]?.[0] ?? ''} changes={form.changes} onChange={put} />
      <Split deal={deal} start={spanOf(form, values).start} currency={currency} onChange={put} />
      {picking && (
        <ServicePicker
          services={services}
          lines={deal.lines}
          currency={currency}
          room={MAX_LINES - deal.lines.length}
          onPick={(chosen) =>
            add(
              chosen.map((one) => lineFrom(one, currency)),
              false,
            )
          }
          onClose={() => setPicking(false)}
        />
      )}
    </div>
  );
}

interface LineProps {
  line: DealLine;
  number: number;
  form: DealForm;
  currency: string;
  /** What it had before the deal changed to this currency. */
  left?: Money;
  open: boolean;
  onOpen: (open: boolean) => void;
  onChange: (change: Partial<DealLine>) => void;
  onRemove: () => void;
}

function Line({ line, number, form, currency, left, open, onOpen, onChange, onRemove }: LineProps) {
  const name = line.name.trim() || t('core.deal.new_line', { number });
  const usual = usualPrice(line, form.services ?? [], currency);
  const others = line.price === 0 && line.bill !== 'share' ? onlyIn(line, form.services ?? [], currency) : [];

  return (
    <fieldset className="space-y-3 rounded-lg border border-[var(--border-subtle)] p-4">
      <legend className="sr-only">{name}</legend>
      <div className="flex items-start justify-between gap-3">
        <p className="flex min-w-0 flex-wrap items-center gap-2 pt-1.5 text-sm font-semibold">
          <bdi className="min-w-0 break-words">{name}</bdi>
          <span className={TAG}>{t(`core.deal.bill_${line.bill}`)}</span>
          {line.money === 'others' && <span className={TAG}>{t('core.deal.others')}</span>}
        </p>
        <Button variant="ghost" aria-label={t('core.deal.remove', { name })} onClick={onRemove}>
          {t('core.deal.remove_short')}
        </Button>
      </div>
      <div className="grid items-start gap-3 sm:grid-cols-[1fr_1fr_1fr_auto]">
        {line.bill === 'share' ? (
          <>
            <PercentInput
              label={t('core.deal.percent_label')}
              value={line.percent}
              onChange={(percent) => onChange({ percent })}
            />
            <TextField
              label={t('core.deal.base')}
              placeholder={t('core.deal.base_example')}
              autoComplete="off"
              maxLength={160}
              value={line.base}
              onChange={(event) => onChange({ base: event.target.value })}
            />
            <MoneyInput
              label={t('core.deal.least')}
              currency={currency}
              value={line.least}
              onChange={(least) => onChange({ least })}
            />
          </>
        ) : (
          <>
            <CountInput
              label={t('core.deal.quantity')}
              value={line.quantity}
              max={MAX_QUANTITY}
              onChange={(quantity) => onChange({ quantity })}
            />
            <MoneyInput
              label={t('core.deal.price')}
              currency={currency}
              value={line.price}
              onChange={(price) => onChange({ price })}
            />
            <div className="space-y-1.5">
              <p className="text-sm font-medium">{t('core.deal.amount')}</p>
              <p className="py-2 text-sm tabular-nums">
                {formatMoney(Math.max(line.quantity, 0) * Math.max(line.price, 0), currency)}
              </p>
            </div>
          </>
        )}
        <Button
          variant="ghost"
          className="sm:mt-[26px]"
          aria-expanded={open}
          aria-label={t(open ? 'core.deal.close_details' : 'core.deal.open_details', { name })}
          onClick={() => onOpen(!open)}
        >
          {t(open ? 'core.deal.less' : 'core.deal.details')}
        </Button>
      </div>
      {usual !== null && (
        <p className={`text-xs tabular-nums ${MUTED}`}>
          {t('core.deal.usual_price', { amount: formatMoney(usual, currency) })}
        </p>
      )}
      {others.length > 0 ? (
        <p className={`text-xs ${MUTED}`}>
          {t('core.deal.only_in', { currencies: formatList(others.map((one) => currencyWords(one))) })}
        </p>
      ) : (
        line.price === 0 &&
        line.bill !== 'share' &&
        left && (
          <p className={`text-xs tabular-nums ${MUTED}`}>
            {t('core.deal.left', { amount: formatMoney(left.amount, left.currency) })}
          </p>
        )
      )}
      {open && (
        <div className="space-y-4 border-t border-[var(--border-subtle)] pt-4">
          <div className="grid gap-4 sm:grid-cols-2">
            <TextField
              label={t('core.deal.name')}
              required
              autoComplete="off"
              maxLength={160}
              value={line.name}
              onChange={(event) => onChange({ name: event.target.value })}
            />
            <BillField value={line.bill} onChange={(bill) => onChange({ bill })} />
          </div>
          <ScopeFields scope={line} onChange={onChange} />
          {line.money === 'agency' && !!form.channels?.length && (
            <Pieces line={line} channels={form.channels} onChange={(pieces) => onChange({ pieces })} />
          )}
          {line.bill !== 'share' && (
            <OthersField
              value={line.money === 'others'}
              onChange={(on) => onChange({ money: on ? 'others' : 'agency' })}
            />
          )}
        </div>
      )}
      {form.keeps && !line.service && line.name.trim() && (
        <CheckboxField
          label={t('core.deal.keep')}
          checked={!!line.keep}
          onChange={(event) => onChange({ keep: event.target.checked })}
        />
      )}
    </fieldset>
  );
}

interface PiecesProps {
  line: DealLine;
  channels: Option[];
  onChange: (pieces: DealLine['pieces']) => void;
}

/** The keys of the texts of the pieces, which a field shows as those of a form of the server. */
const KEYS = {
  monthly: 'core.deal.pieces',
  once: 'core.deal.pieces_once',
  channel: 'core.deal.pieces_channel',
  choose: 'core.deal.pieces_choose',
  count: 'core.deal.pieces_count',
};

/** How many pieces of the service go to each channel. */
function Pieces({ line, channels, onChange }: PiecesProps) {
  const name = line.bill === 'once' ? KEYS.once : KEYS.monthly;

  return (
    <div className="max-w-md space-y-1.5">
      <AmountsField
        field={{
          name: 'pieces',
          kind: 'amounts',
          label: name,
          value: [],
          options: channels,
          max: MAX_PIECES,
          columns: [
            { name: 'channel', kind: 'text', label: KEYS.channel, hint: KEYS.choose, value: [] },
            { name: 'count', kind: 'text', label: KEYS.count, value: [] },
          ],
        }}
        value={(line.pieces ?? []).map(({ channel, count }) => encodeRow([channel, String(count)]))}
        onChange={(rows) =>
          onChange(
            rows.map(rowOf).map(([channel, count]) => ({
              channel,
              name: channels.find(({ value }) => value === channel)?.text ?? '',
              count: Number(count),
            })),
          )
        }
      />
      <p className={`text-start text-xs ${MUTED}`}>{t('core.deal.pieces_help')}</p>
    </div>
  );
}

export function BillField({ value, onChange }: { value: Bill; onChange: (bill: Bill) => void }) {
  return (
    <SelectField label={t('core.deal.bill')} value={value} onChange={(event) => onChange(event.target.value as Bill)}>
      {BILLS.map((bill) => (
        <option key={bill} value={bill}>
          {t(`core.deal.bill_${bill}`)}
        </option>
      ))}
    </SelectField>
  );
}

export function OthersField({ value, onChange }: { value: boolean; onChange: (on: boolean) => void }) {
  return (
    <CheckboxField
      label={t('core.deal.others_label')}
      hint={t('core.deal.others_help')}
      checked={value}
      onChange={(event) => onChange(event.target.checked)}
    />
  );
}

interface PartProps {
  deal: Deal;
  start: string;
  onChange: (change: Partial<Deal>) => void;
}

/** How often, and when, what repeats is charged. */
function Repeats({ deal, start, changes, onChange }: PartProps & { changes?: boolean }) {
  const repeats = deal.lines.some((line) => line.bill === 'month');
  if (!repeats && !deal.lines.some((line) => line.bill === 'share')) return null;
  const day = Number(start.slice(8));

  return (
    <section className="space-y-4 border-t border-[var(--border-subtle)] pt-5">
      <h3 className={GROUP}>{t('core.deal.repeats')}</h3>
      <div className="grid items-start gap-4 sm:grid-cols-2">
        {repeats && !changes && (
          <SelectField
            label={t('core.deal.every')}
            value={deal.every}
            onChange={(event) => onChange({ every: Number(event.target.value) })}
          >
            {EVERY.map((every) => (
              <option key={every} value={every}>
                {t(`core.deal.every_${every}` as 'core.deal.every_1')}
              </option>
            ))}
          </SelectField>
        )}
        <CountInput
          label={t('core.deal.day')}
          hint={t('core.deal.day_help')}
          value={deal.day}
          max={31}
          onChange={(value) => onChange({ day: value })}
        />
        {!changes && (
          <SelectField
            label={t('core.deal.when')}
            value={deal.when}
            onChange={(event) => onChange({ when: event.target.value as Deal['when'] })}
          >
            <option value="before">{t('core.deal.when_before')}</option>
            <option value="after">{t('core.deal.when_after')}</option>
          </SelectField>
        )}
        {!changes && repeats && deal.every === 1 && day > 1 && (
          <SelectField
            label={t('core.deal.month_part', { day })}
            value={deal.part}
            onChange={(event) => onChange({ part: event.target.value as Deal['part'] })}
          >
            <option value="start">{t('core.deal.part_start', { day })}</option>
            <option value="days">{t('core.deal.part_days')}</option>
            <option value="skip">{t('core.deal.part_skip')}</option>
          </SelectField>
        )}
      </div>
    </section>
  );
}

/** In how many parts what is charged once is, with a date and an amount for each one. */
function Split({ deal, start, currency, onChange }: PartProps & { currency: string }) {
  const sum = sumOf(counted(deal), 'once');
  if (!sum) return null;
  const parts = deal.parts?.length ? deal.parts : divide(sum, deal.split, deal.first || start);
  const left = sum - parts.reduce((all, part) => all + Math.max(part.amount, 0), 0);
  const set = (at: number, change: Partial<(typeof parts)[number]>) =>
    onChange({ parts: parts.with(at, { ...parts[at], ...change }), split: parts.length });

  return (
    <section className="space-y-4 border-t border-[var(--border-subtle)] pt-5">
      <h3 className={GROUP}>{t('core.deal.once')}</h3>
      <div className="grid items-start gap-4 sm:grid-cols-2">
        <CountInput
          label={t('core.deal.split')}
          value={deal.split}
          max={MAX_INSTALLMENTS}
          onChange={(split) => onChange({ split: Math.min(split, MAX_INSTALLMENTS), parts: null })}
        />
        <TextField
          label={t('core.deal.first')}
          type="date"
          value={deal.first || start}
          onChange={(event) => onChange({ first: event.target.value, parts: null })}
        />
      </div>
      {parts.length > 1 && (
        <ol className="space-y-2">
          {parts.map((part, at) => (
            <li key={at} className="grid grid-cols-2 items-start gap-4">
              <TextField
                label={t('core.deal.part_due', { number: at + 1 })}
                type="date"
                value={part.due}
                onChange={(event) => set(at, { due: event.target.value })}
              />
              <MoneyInput
                label={t('core.deal.part_amount', { number: at + 1 })}
                currency={currency}
                value={part.amount}
                onChange={(amount) => set(at, { amount })}
              />
            </li>
          ))}
        </ol>
      )}
      {left !== 0 && (
        <p role="alert" className="text-sm text-[var(--status-danger)] tabular-nums">
          {t(left > 0 ? 'core.deal.missing' : 'core.deal.over', {
            amount: formatMoney(Math.abs(left), currency),
          })}
        </p>
      )}
      {!!deal.parts?.length && (
        <Button variant="ghost" onClick={() => onChange({ parts: null })}>
          {t('core.deal.again')}
        </Button>
      )}
    </section>
  );
}
