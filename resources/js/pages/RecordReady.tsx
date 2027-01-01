import { useState } from 'react';
import { Link, router } from '@inertiajs/react';
import { Button, IconCheck, Notice, SelectField, formatDate, formatMonth, moduleText, t } from '../../../web/ui-kit';
import { AgencyLayout } from '../layouts/AgencyLayout';
import { readMoney } from '../hours/time';
import { FormFields } from '../records/FieldInput';
import { valuesOf, type Values } from '../records/fields';
import { post, type Refused } from '../records/import/server';
import { Section } from '../records/import/parts';
import { CARD, H2, MUTED, PRIMARY_LINK } from '../records/look';
import { RecordCell } from '../records/RecordCell';
import { optionText, type Cell, type Field, type Option, type Said } from '../records/types';

/** A record that does not exist yet: sdk.ReadyItem. */
interface Item {
  id: string;
  seen: string;
  for: string;
  title: string;
  amount: Cell;
  lines: Said[];
  fields: Field[];
  /** The names of the fields whose amounts enter in `amount`. */
  adds?: string[];
  blocked?: Said;
}

/** Whether the system makes some of them on its own: sdk.ReadyAuto. */
interface Auto {
  on: boolean;
  by: string;
  since: string;
}

interface ReadyProps {
  /** The address of the list, and the start of the keys of its texts. */
  path: string;
  texts: string;
  ready: { month: string; months: Option[]; items: Item[]; out: Item[]; auto?: Auto };
}

interface Chosen {
  on: boolean;
  values: Values;
}

type Does = 'make' | 'leave' | 'bring';

const missing = (item: Item, values: Values) =>
  item.fields.some((field) => field.required && !(values[field.name] ?? []).some((value) => value.trim()));

/** The amount with what the person typed so far. */
const totalOf = ({ amount, adds = [] }: Item, values: Values): Cell => ({
  ...amount,
  number: adds.reduce(
    (sum, name) => sum + (readMoney(values[name]?.[0] ?? '', amount.text ?? '') ?? 0),
    amount.number ?? 0,
  ),
});

/** What the system prepared. Nothing exists until the person confirms it. */
export default function RecordReady(props: ReadyProps) {
  // Another month, or another answer of the server, starts again.
  return <Month key={`${props.ready.month} ${props.ready.items.map((one) => one.id + one.seen).join()}`} {...props} />;
}

function Month({ path, texts, ready }: ReadyProps) {
  const { month, months, items, out, auto } = ready;
  const [chosen, setChosen] = useState<Record<string, Chosen>>(() =>
    Object.fromEntries(
      items.map((item) => {
        const values = valuesOf(item.fields);

        return [item.id, { on: !item.blocked && !missing(item, values), values }];
      }),
    ),
  );
  // What is missing shows from the start, and stays open while the person types it.
  const [opened, setOpened] = useState<Record<string, boolean>>(() =>
    Object.fromEntries(items.map((item) => [item.id, missing(item, chosen[item.id].values)])),
  );
  const [refused, setRefused] = useState<Refused & { id: string }>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [made, setMade] = useState(0);
  const on = items.filter((item) => chosen[item.id].on);
  const incomplete = on.filter((item) => missing(item, chosen[item.id].values));

  const change = (id: string, next: Partial<Chosen>) => {
    setRefused(undefined);
    setChosen((all) => ({ ...all, [id]: { ...all[id], ...next } }));
  };

  const send = (some: Item[], does: Does) => {
    setBusy(true);
    setError('');
    setRefused(undefined);
    const answers = some.map(({ id, seen }) => ({
      id,
      seen,
      does,
      values: does === 'make' ? chosen[id].values : {},
    }));
    post<{ made?: number; refused?: Refused }>(`${path}/ready`, {
      month,
      answers: JSON.stringify(answers),
    })
      .then((answer) => {
        if (answer.refused) {
          const { refused: why } = answer;
          const id = some[why.row]?.id;
          if (id && does === 'make') {
            setRefused({ ...why, id });
            setOpened((all) => ({ ...all, [id]: true }));
            document.getElementById(`ready-${id}`)?.focus();
          } else setError(why.message);

          return;
        }
        if (does === 'make') {
          setMade(answer.made ?? 0);
          scrollTo(0, 0);
        } else router.reload({ only: ['ready'] });
      })
      .catch(() => setError(t('core.ready.failed')))
      .finally(() => setBusy(false));
  };

  const turn = (on: boolean) => {
    setBusy(true);
    setError('');
    post(`${path}/ready/auto`, { on })
      .then(() => router.reload({ only: ['ready'] }))
      .catch(() => setError(t('core.ready.failed_turn')))
      .finally(() => setBusy(false));
  };

  const nameOf = (item: Item) => item.for || item.title;

  let content;
  if (made)
    content = (
      <section className={`${CARD} max-w-2xl space-y-4 p-5 text-sm`}>
        <h2 className={`flex items-center gap-2 ${H2}`}>
          <IconCheck className="size-5 text-[var(--status-positive)]" />
          {moduleText(`${texts}ready_done`, { count: made })}
        </h2>
        <div className="flex flex-wrap gap-2">
          <Link href={path} className={PRIMARY_LINK}>
            {t('core.ready.go_list')}
          </Link>
          <Button
            onClick={() => {
              setMade(0);
              router.reload({ only: ['ready'] });
            }}
          >
            {t('core.ready.rest')}
          </Button>
        </div>
      </section>
    );
  else
    content = (
      <div className="max-w-4xl space-y-5">
        <p className={`max-w-[70ch] text-start text-sm ${MUTED}`}>{moduleText(`${texts}ready_about`)}</p>
        <div className="sm:max-w-xs">
          <SelectField
            label={t('core.ready.month')}
            value={month}
            onChange={(event) => router.get(`${path}/ready`, { month: event.target.value }, { preserveScroll: true })}
          >
            {months.map((one) => (
              <option key={one.value} value={one.value}>
                {optionText(one)}
              </option>
            ))}
          </SelectField>
        </div>
        {error && <Notice tone="danger">{error}</Notice>}
        {items.length === 0 ? (
          <p className={`${CARD} p-4 text-sm`}>
            {moduleText(`${texts}ready_none`, {
              month: formatMonth(month.slice(0, 7)),
            })}
          </p>
        ) : (
          <>
            <ul className="space-y-3">
              {items.map((item) => {
                const { on: checked, values } = chosen[item.id];
                const wrong = refused?.id === item.id ? refused : undefined;

                return (
                  <li key={item.id} className={`${CARD} space-y-3 p-4 text-sm`}>
                    <div className="flex flex-wrap items-start gap-x-4 gap-y-2">
                      <label className="flex min-w-0 flex-1 basis-60 items-start gap-3">
                        <input
                          id={`ready-${item.id}`}
                          type="checkbox"
                          className="mt-0.5 size-4 shrink-0 accent-[var(--accent-solid)]"
                          checked={checked}
                          disabled={Boolean(item.blocked)}
                          onChange={(event) => change(item.id, { on: event.target.checked })}
                        />
                        <span className="min-w-0">
                          <bdi className="block font-medium">{nameOf(item)}</bdi>
                          <bdi className={MUTED}>{values.title?.[0] || item.title}</bdi>
                        </span>
                      </label>
                      <span className="font-medium">
                        <RecordCell cell={totalOf(item, values)} statuses={[]} />
                      </span>
                    </div>
                    <ul className={`space-y-1 ps-7 ${MUTED}`}>
                      {item.lines.map((one) => (
                        <li key={one.key}>{moduleText(one.key, one.values)}</li>
                      ))}
                    </ul>
                    {item.blocked && (
                      <div className="ps-7">
                        <Notice tone="warning">{moduleText(item.blocked.key, item.blocked.values)}</Notice>
                      </div>
                    )}
                    {wrong && (
                      <div className="ps-7">
                        <Notice tone="danger">{wrong.message}</Notice>
                      </div>
                    )}
                    <div className="flex flex-wrap items-start justify-between gap-2 ps-7">
                      {item.fields.length > 0 ? (
                        <details
                          open={opened[item.id]}
                          onToggle={({ currentTarget: { open } }) => setOpened((all) => ({ ...all, [item.id]: open }))}
                          className="min-w-0 flex-1 basis-full sm:basis-60"
                        >
                          <summary className="cursor-pointer underline underline-offset-4">
                            {t('core.ready.change')}
                            <span className="sr-only">: {nameOf(item)}</span>
                          </summary>
                          <div className="mt-3 grid items-start gap-5 sm:grid-cols-2">
                            <FormFields
                              form={item.fields}
                              fields={item.fields}
                              values={values}
                              errors={wrong ? { [wrong.field]: wrong.message } : {}}
                              onChange={(name, value) => {
                                const next = { ...values, [name]: value };
                                // The last answer that was missing also includes it.
                                change(item.id, {
                                  values: next,
                                  on: checked || (missing(item, values) && !missing(item, next)),
                                });
                              }}
                            />
                          </div>
                        </details>
                      ) : (
                        <span />
                      )}
                      <Button variant="ghost" disabled={busy} onClick={() => send([item], 'leave')}>
                        {t('core.ready.leave')}
                        <span className="sr-only">: {nameOf(item)}</span>
                      </Button>
                    </div>
                  </li>
                );
              })}
            </ul>
            <div className="flex flex-wrap items-center gap-3">
              <Button
                variant="primary"
                disabled={busy || on.length === 0 || incomplete.length > 0}
                onClick={() => send(on, 'make')}
              >
                {moduleText(`${texts}ready_make`, { count: on.length })}
              </Button>
              {incomplete.length > 0 && (
                <p role="status" className={`text-sm ${MUTED}`}>
                  {t('core.ready.incomplete', { count: incomplete.length })}
                </p>
              )}
            </div>
          </>
        )}
        {out.length > 0 && (
          <Section title={t('core.ready.out')}>
            <ul className="divide-y divide-[var(--border-subtle)]">
              {out.map((item) => (
                <li key={item.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-2.5 text-sm">
                  <span className="min-w-0 flex-1 basis-60">
                    <bdi className="block font-medium">{nameOf(item)}</bdi>
                    <bdi className={MUTED}>{item.title}</bdi>
                  </span>
                  <RecordCell cell={item.amount} statuses={[]} />
                  <Button variant="ghost" disabled={busy} onClick={() => send([item], 'bring')}>
                    {t('core.ready.bring')}
                    <span className="sr-only">: {nameOf(item)}</span>
                  </Button>
                </li>
              ))}
            </ul>
          </Section>
        )}
        {auto && (
          <Section title={moduleText(`${texts}ready_auto`)}>
            <div className="space-y-3 p-4 text-sm">
              <p className={`max-w-[70ch] ${MUTED}`}>{moduleText(`${texts}ready_auto_about`)}</p>
              <div className="flex flex-wrap items-center gap-3">
                <Button disabled={busy} onClick={() => turn(!auto.on)}>
                  {auto.on ? t('core.ready.turn_off') : t('core.ready.turn_on')}
                </Button>
                <p role="status">
                  {auto.on
                    ? t('core.ready.is_on', { name: auto.by, date: formatDate(auto.since) })
                    : t('core.ready.is_off')}
                </p>
              </div>
            </div>
          </Section>
        )}
      </div>
    );

  return (
    <AgencyLayout
      title={moduleText(`${texts}ready`)}
      actions={
        <Link href={path} className={`text-sm underline underline-offset-4 ${MUTED}`}>
          {t('core.import.back')}
        </Link>
      }
    >
      {content}
    </AgencyLayout>
  );
}
