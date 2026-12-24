import { useRef, useState, type ReactNode } from 'react';
import { router } from '@inertiajs/react';
import { Button, Dialog, RichField, RichText, TextField, moduleText, t } from '../../../web/ui-kit';
import { FieldInput } from './FieldInput';
import { settle, valuesOf, type Values } from './fields';
import { CARD, H2, MUTED } from './look';
import { inTurn } from './queue';
import type { Field } from './types';

export interface Inline {
  fields: Field[];
  /** What the person sees now: what the server has, and what they are changing. */
  values: Values;
  errors: Partial<Record<string, string>>;
  change: (name: string, value: string[]) => void;
  /** Saves a field, with the value that change gave to it, or with another one. */
  save: (name: string, value?: string[], onSuccess?: () => void) => void;
}

/** The fields of a record that its page changes one at a time. */
export function useInline(address: string, fields: Field[]): Inline {
  const [drafts, setDrafts] = useState<Values>({});
  const [errors, setErrors] = useState<Inline['errors']>({});
  const latest = useRef(drafts);
  latest.current = drafts;
  const saved = valuesOf(fields);
  const values = settle(fields, { ...saved, ...drafts });
  const forget = (name: string) => {
    setDrafts(({ [name]: _, ...rest }) => rest);
    setErrors(({ [name]: _, ...rest }) => rest);
  };
  const change = (name: string, value: string[]) => setDrafts((all) => ({ ...all, [name]: value }));

  return {
    fields,
    values,
    errors,
    change,
    save: (name, value = values[name], onSuccess) => {
      if (same(value, saved[name])) {
        forget(name);
        return onSuccess?.();
      }
      change(name, value);
      inTurn((done) =>
        router.patch(
          address,
          { values: { [name]: value } },
          {
            preserveScroll: true,
            preserveState: true,
            onSuccess: () => {
              // Unless the person went on changing it.
              if (same(latest.current[name], value)) forget(name);
              onSuccess?.();
            },
            onError: (wrong) => setErrors((all) => ({ ...all, ...wrong })),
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

/** Fields that save as soon as the person finishes with each one. */
export function InlineFields({ inline, fields }: { inline: Inline; fields: Field[] }) {
  const isShort = (field?: Field) => !!field?.half && field.kind !== 'people';
  let pairs = false; // The field before this one is waiting for a neighbor.

  return (
    <div className="grid grid-cols-2 gap-4">
      {fields.map((field, at) => {
        const written = ['text', 'textarea', 'date', 'hours', 'people'].includes(field.kind);
        const short = isShort(field) && (pairs || isShort(fields[at + 1]));
        pairs = short && !pairs;

        return (
          <div key={field.name} className={`min-w-0 ${short ? '' : 'col-span-2'}`}>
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
                if (written && !picked) inline.change(field.name, value);
                else inline.save(field.name, value);
              }}
            />
          </div>
        );
      })}
    </div>
  );
}

/** A rich text to read, which opens the editor only when someone asks. */
export function InlineText({ inline, field }: { inline: Inline; field: Field }) {
  const [draft, setDraft] = useState<string>();
  const value = inline.values[field.name]?.[0] ?? '';

  return (
    <section className={`${CARD} space-y-3 p-5`}>
      <div className="flex min-h-9 items-center justify-between gap-3">
        <h2 className={H2}>{moduleText(field.label)}</h2>
        {draft === undefined && value && (
          <Button variant="ghost" onClick={() => setDraft(value)}>
            {t('core.records.edit')}
          </Button>
        )}
      </div>
      {draft !== undefined ? (
        <>
          <RichField
            label={moduleText(field.label)}
            labelHidden
            autoFocus
            value={value}
            error={inline.errors[field.name]}
            onChange={setDraft}
          />
          <div className="flex gap-2">
            <Button onClick={() => inline.save(field.name, draft ? [draft] : [], () => setDraft(undefined))}>
              {t('core.records.save')}
            </Button>
            <Button variant="ghost" onClick={() => setDraft(undefined)}>
              {t('core.form.cancel')}
            </Button>
          </div>
        </>
      ) : value ? (
        <RichText html={value} />
      ) : (
        <button
          type="button"
          onClick={() => setDraft('')}
          className={`min-h-9 rounded text-sm underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] ${MUTED}`}
        >
          {t('core.records.write')}
        </button>
      )}
    </section>
  );
}

/** Changes the name of a record. */
export function RenameDialog({ inline, field, onClose }: { inline: Inline; field: Field; onClose: () => void }) {
  const [text, setText] = useState(inline.values[field.name]?.[0] ?? '');

  return (
    <Dialog title={t('core.records.rename')} onClose={onClose}>
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          inline.save(field.name, [text.trim()], onClose);
        }}
      >
        <TextField
          label={moduleText(field.label)}
          autoFocus
          autoComplete="off"
          maxLength={field.max || undefined}
          value={text}
          error={inline.errors[field.name]}
          onChange={(event) => setText(event.target.value)}
        />
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          <Button type="submit" variant="primary" disabled={!text.trim()}>
            {t('core.records.save')}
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
