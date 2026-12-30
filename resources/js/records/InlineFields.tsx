import { useEffect, useRef, useState, type ReactNode } from 'react';
import { router } from '@inertiajs/react';
import {
  Button,
  Dialog,
  RichField,
  RichText,
  TextField,
  formatNumber,
  moduleText,
  t,
  type MessageValues,
} from '../../../web/ui-kit';
import { FieldInput } from './FieldInput';
import { settle, shown, valuesOf, type Values } from './fields';
import { CARD, H2, MUTED } from './look';
import { inTurn } from './queue';
import { RecordCell, TONES } from './RecordCell';
import { nameOf, type Field } from './types';

// Those that wait until the person leaves them. The others save at each choice.
const WRITTEN: Field['kind'][] = [
  'text',
  'textarea',
  'date',
  'moment',
  'time',
  'hours',
  'people',
  'email',
  'phone',
  'link',
  'decimal',
  'money',
  'period',
  'color',
  'format',
];

interface Saving {
  /** The person knows of the change of someone else, and wants this one. */
  insist?: boolean;
  onSuccess?: () => void;
}

export interface Inline {
  fields: Field[];
  /** What the person sees now: what the server has, and what they are changing. */
  values: Values;
  errors: Partial<Record<string, string>>;
  change: (name: string, value: string[]) => void;
  /** Saves a field, with the value that change gave to it, or with another one. */
  save: (name: string, value?: string[], saving?: Saving) => void;
  /** Runs an action of the record. */
  run: (action: string, values?: Record<string, string[]>) => void;
  /** Someone else changed this field while the person did. */
  conflict?: { name: string; text: string };
  /** Remembers what the field has now, for a change that starts outside of change. */
  begin: (name: string) => void;
  /** Goes back to what the server has. */
  forget: (name: string) => void;
}

/** The fields of a record that its page changes one at a time. */
export function useInline(address: string, fields: Field[]): Inline {
  const [drafts, setDrafts] = useState<Values>({});
  const [errors, setErrors] = useState<Inline['errors']>({});
  const [conflict, setConflict] = useState<Inline['conflict']>();
  const latest = useRef(drafts);
  latest.current = drafts;
  // What the person saw when they started to change each field. The page may get newer values meanwhile.
  const seen = useRef<Values>({});
  const saved = valuesOf(fields);
  const values = settle(fields, { ...saved, ...drafts });
  const begin = (name: string) => {
    seen.current[name] ??= saved[name];
  };
  const forget = (name: string) => {
    delete seen.current[name];
    setConflict((now) => (now?.name === name ? undefined : now));
    setDrafts(({ [name]: _, ...rest }) => rest);
    setErrors(({ [name]: _, ...rest }) => rest);
  };
  const change = (name: string, value: string[]) => {
    begin(name);
    setDrafts((all) => ({ ...all, [name]: value }));
  };

  return {
    fields,
    values,
    errors,
    conflict,
    begin,
    forget,
    change,
    run: (action, sent = {}) =>
      inTurn((done) =>
        router.post(
          `${address}/actions/${action}`,
          { values: sent },
          {
            preserveScroll: true,
            preserveState: true,
            onError: (wrong) => setErrors((all) => ({ ...all, ...wrong })),
            onFinish: done,
          },
        ),
      ),
    save: (name, value = values[name], { insist = false, onSuccess } = {}) => {
      if (same(value, saved[name]) || (!insist && same(value, seen.current[name] ?? saved[name]))) {
        forget(name);
        return onSuccess?.();
      }
      change(name, value);
      inTurn((done) =>
        router.patch(
          address,
          { values: { [name]: value }, ...(!insist && { seen: { [name]: seen.current[name] ?? [] } }) },
          {
            preserveScroll: true,
            preserveState: true,
            onSuccess: ({ props }) => {
              if (same(latest.current[name], value)) {
                forget(name);
              } else {
                // The person went on changing it, from what they have just saved.
                const now = (props.fields as Field[] | undefined)?.find((field) => field.name === name);
                seen.current[name] = now?.value ?? [];
                setConflict(undefined);
              }
              onSuccess?.();
            },
            onError: ({ conflict: text, ...wrong }) => {
              if (text) setConflict({ name, text });
              setErrors((all) => ({ ...all, ...wrong }));
            },
            onFinish: done,
          },
        ),
      );
    },
  };
}

const same = (a: string[] = [], b: string[] = []) => {
  const [left, right] = [a.filter(Boolean), b.filter(Boolean)];

  return left.length === right.length && left.every((value, at) => value === right[at]);
};

/** A catalog writes the number of a text as it comes. */
const asText = (values: MessageValues = {}): MessageValues =>
  Object.fromEntries(
    Object.entries(values).map(([name, value]) => [name, typeof value === 'number' ? formatNumber(value) : value]),
  );

/** Fields that save as soon as the person finishes with each one. */
export function InlineFields({ inline, fields }: { inline: Inline; fields: Field[] }) {
  const isShort = (field?: Field) => !!field?.half && field.kind !== 'people';
  const exist = shown(inline.fields, inline.values);
  fields = fields.filter((field) => exist.includes(field));
  let pairs = false; // The field before this one is waiting for a neighbor.

  return (
    <div className="grid grid-cols-2 gap-4">
      {fields.map((field, at) => {
        const written = WRITTEN.includes(field.kind);
        const short = isShort(field) && (pairs || isShort(fields[at + 1]));
        pairs = short && !pairs;

        return (
          <div key={field.name} className={`min-w-0 ${short ? '' : 'col-span-2'}`}>
            {field.kind === 'shown' ? (
              <ShownField field={field} />
            ) : (
              <FieldInput
                form={inline.fields}
                field={field}
                values={inline.values}
                error={inline.errors[field.name]}
                onDone={() => inline.save(field.name)}
                onChange={(value) => {
                  // Whoever picks a date on the calendar does not leave the field. A year that someone is
                  // still typing starts with zeros.
                  const picked = field.kind === 'date' && Number(value[0]?.slice(0, 4)) >= 1900;
                  // The number of an option waits until the person leaves it. Another option does not.
                  const counting =
                    field.kind === 'amounts' && value.length === (inline.values[field.name] ?? []).length;
                  if ((written && !picked) || counting) inline.change(field.name, value);
                  else inline.save(field.name, value);
                }}
              />
            )}
            {field.below && (
              <p className={`mt-1.5 text-start text-xs ${TONES[field.tone ?? '']}`}>
                {moduleText(field.below.key, asText(field.below.values))}{' '}
                {field.button && (
                  <button
                    type="button"
                    className="min-h-6 rounded underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-10"
                    onClick={() => inline.run(field.button!.action)}
                  >
                    {moduleText(field.button.label)}
                  </button>
                )}
              </p>
            )}
          </div>
        );
      })}
    </div>
  );
}

/** A value that nobody changes here. */
const ShownField = ({ field }: { field: Field }) => (
  <div className="space-y-1.5 text-start text-sm">
    <p className="font-medium">{nameOf(field)}</p>
    {field.shown && <RecordCell cell={field.shown} statuses={[]} />}
  </div>
);

/** A rich text to read, which opens the editor only when someone asks. */
export function InlineText({ inline, field }: { inline: Inline; field: Field }) {
  const [draft, setDraft] = useState<string>();
  const value = inline.values[field.name]?.[0] ?? '';
  const conflict = inline.conflict?.name === field.name ? inline.conflict : undefined;
  const now = field.value?.[0] ?? '';
  const start = () => {
    inline.begin(field.name);
    setDraft(value);
  };
  const stop = () => {
    inline.forget(field.name);
    setDraft(undefined);
  };
  const save = (insist: boolean) =>
    inline.save(field.name, draft ? [draft] : [], { insist, onSuccess: () => setDraft(undefined) });

  return (
    <section className={`${CARD} space-y-3 p-5`}>
      <div className="flex min-h-9 items-center justify-between gap-3">
        <h2 className={H2}>{nameOf(field)}</h2>
        {draft === undefined && value && (
          <Button variant="ghost" onClick={start}>
            {t('core.records.edit')}
          </Button>
        )}
      </div>
      {draft !== undefined ? (
        <>
          <RichField
            label={nameOf(field)}
            labelHidden
            autoFocus
            value={value}
            error={inline.errors[field.name]}
            onChange={setDraft}
          />
          {conflict && (
            <div role="alert" className="space-y-2 rounded-md border border-[var(--border-strong)] p-3 text-sm">
              <p>
                {conflict.text} {t('core.board.not_done')}
              </p>
              <p className={`text-xs ${MUTED}`}>{t('core.records.as_now')}</p>
              {now ? <RichText html={now} /> : <p className={MUTED}>{t('core.records.empty_text')}</p>}
            </div>
          )}
          <div className="flex flex-wrap gap-2">
            <Button onClick={() => save(!!conflict)}>
              {conflict ? t('core.board.insist') : t('core.records.save')}
            </Button>
            <Button variant="ghost" onClick={stop}>
              {conflict ? t('core.records.drop_mine') : t('core.form.cancel')}
            </Button>
          </div>
        </>
      ) : value ? (
        <RichText html={value} />
      ) : (
        <button
          type="button"
          onClick={start}
          className={`min-h-9 rounded text-sm underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] ${MUTED}`}
        >
          {field.text ? t('core.fields.fill') : t('core.records.write')}
        </button>
      )}
    </section>
  );
}

/** Changes the name of a record. */
export function RenameDialog({ inline, field, onClose }: { inline: Inline; field: Field; onClose: () => void }) {
  const [text, setText] = useState(inline.values[field.name]?.[0] ?? '');
  const conflict = inline.conflict?.name === field.name ? inline.conflict : undefined;
  const { begin } = inline;
  // eslint-disable-next-line react-hooks/exhaustive-deps -- only what the person saw when it opened
  useEffect(() => begin(field.name), []);
  const close = () => {
    inline.forget(field.name);
    onClose();
  };

  return (
    <Dialog title={t('core.records.rename')} onClose={close}>
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          inline.save(field.name, [text.trim()], { insist: !!conflict, onSuccess: onClose });
        }}
      >
        <TextField
          label={nameOf(field)}
          autoFocus
          autoComplete="off"
          maxLength={field.max || undefined}
          value={text}
          error={conflict ? `${conflict.text} ${t('core.board.not_done')}` : inline.errors[field.name]}
          onChange={(event) => setText(event.target.value)}
        />
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={close}>
            {conflict ? t('core.records.drop_mine') : t('core.form.cancel')}
          </Button>
          <Button type="submit" variant="primary" disabled={!text.trim()}>
            {conflict ? t('core.board.insist') : t('core.records.save')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

export const Fact = ({ name, children }: { name: string; children: ReactNode }) => (
  <div className="space-y-1">
    <dt className={`text-xs ${MUTED}`}>{name}</dt>
    <dd>{children}</dd>
  </div>
);
