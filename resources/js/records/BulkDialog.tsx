import { useEffect, useRef, useState, type FormEvent } from 'react';
import { Button, CheckboxField, Dialog, SelectField, TextField, moduleText, t } from '../../../web/ui-kit';
import { FormFields } from './FieldInput';
import { shown, valuesOf, type Values } from './fields';
import { GROUP, MUTED } from './look';
import type { Outlook } from './asks/asks';
import { searchIndices } from './asks/IndexField';
import { OutlookView } from './asks/OutlookView';
import type { Bulk, Field } from './types';

/** The records that stay out for the same reason. Only the first ones have names here. */
export interface Left {
  why: string;
  count: number;
  names: string[];
  ids: string[];
}

export interface BulkAnswer {
  fields: Field[] | null;
  count: number;
  left: Left[];
  notice?: string;
  /** What would change. */
  seen?: Outlook | null;
  errors: Record<string, string>;
}

interface Question {
  action: string;
  ids: string[];
  check?: boolean;
  /** Null while only the fields are known. */
  values?: Values | null;
  confirm?: number;
}

const EXPORT = 'export';

async function ask(path: string, question: Question): Promise<BulkAnswer> {
  const response = await fetch(`${path}/bulk`, {
    method: 'POST',
    headers: { 'content-type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify(question),
  });
  if (!response.ok) throw new Error(`The change answered ${response.status}`);

  return (await response.json()) as BulkAnswer;
}

const answered = (field: Field, values: Values) => !field.required || !!values[field.name]?.some((value) => value);

interface BulkDialogProps {
  path: string;
  /** The start of the keys of the texts of the records. */
  texts: string;
  action: Bulk;
  ids: string[];
  /** The records have custom fields that the person sees. */
  customs?: boolean;
  onClose: () => void;
  onDone: (answer: BulkAnswer) => void;
}

/**
 * Asks what a change to many records needs, and shows which ones stay out and why, before it happens. The
 * server decides: it does the change and takes it back.
 */
export function BulkDialog({ path, texts, action, ids, customs, onClose, onDone }: BulkDialogProps) {
  const [fields, setFields] = useState<Field[]>();
  const [values, setValues] = useState<Values>({});
  const [checked, setChecked] = useState<BulkAnswer>();
  const [typed, setTyped] = useState('');
  const [format, setFormat] = useState('csv');
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const turn = useRef(0);

  const visible = shown(fields ?? [], values);
  const ready = !!fields && visible.every((field) => answered(field, values));

  const check = (now: Values | null) => {
    const mine = ++turn.current;
    setFailed(false);
    ask(path, { action: action.name, ids, check: true, values: now })
      .then((answer) => {
        if (mine !== turn.current) return;
        if (now === null && answer.fields?.length) {
          setFields(answer.fields);
          setValues(valuesOf(answer.fields));
        } else {
          setFields(answer.fields ?? []);
          setChecked(answer);
        }
      })
      .catch(() => mine === turn.current && setFailed(true));
  };
  // The same dialog never changes its action or its records.
  useEffect(() => check(null), []);

  const asks = !!fields?.length;
  const answers = JSON.stringify(values);
  useEffect(() => {
    if (!asks) return;
    turn.current++; // An answer about the values before says nothing now.
    setChecked(undefined);
    if (!ready) return;
    const timer = setTimeout(() => check(values), 250);

    return () => clearTimeout(timer);
  }, [asks, ready, answers]);

  const count = checked?.count ?? 0;
  const confirms = !!action.danger && count > 1;
  const blocked = !ready || !checked || count === 0 || busy || (confirms && typed.trim() !== String(count));

  const submit = (event: FormEvent) => {
    if (action.name === EXPORT && !blocked) {
      // The browser itself sends this form, because the answer is a file.
      setTimeout(onClose);

      return;
    }
    event.preventDefault();
    if (blocked) return;
    setBusy(true);
    setFailed(false);
    ask(path, { action: action.name, ids, values, confirm: count })
      .then((answer) => {
        if (Object.keys(answer.errors).length === 0) onDone(answer);
        else {
          setChecked(answer.errors.confirm ? answer : { ...answer, count });
          setTyped('');
        }
      })
      .catch(() => setFailed(true))
      .finally(() => setBusy(false));
  };

  return (
    <Dialog title={moduleText(action.title)} onClose={onClose}>
      <form
        noValidate
        method="post"
        action={action.name === EXPORT ? `${path}/bulk-export` : undefined}
        className="space-y-4"
        onSubmit={submit}
      >
        {action.name === EXPORT && (
          <>
            <input type="hidden" name="ids" value={ids.join(',')} />
            <SelectField
              label={t('core.records.export_format')}
              name="format"
              value={format}
              onChange={(event) => setFormat(event.target.value)}
            >
              <option value="csv">{t('core.records.export_csv')}</option>
              <option value="json">{t('core.records.export_json')}</option>
              <option value="pdf">{t('core.records.export_pdf')}</option>
            </SelectField>
            {customs && (
              <CheckboxField
                name="custom"
                value="1"
                defaultChecked
                label={t('core.fields.export')}
                hint={t('core.fields.export_help')}
              />
            )}
          </>
        )}
        {visible.length > 0 && (
          <div className="grid gap-4 sm:grid-cols-2">
            <FormFields
              form={fields ?? []}
              fields={visible}
              values={values}
              errors={checked?.errors ?? {}}
              onChange={(name, value) => setValues((now) => ({ ...now, [name]: value }))}
              search={() => searchIndices(`${path}/bulk/find`, { action: action.name, ids })}
            />
          </div>
        )}
        {!!checked?.seen && (
          <section className="space-y-2 border-t border-[var(--border-subtle)] pt-4">
            <h3 className={GROUP}>{t('core.asks.changes')}</h3>
            <div className="max-h-64 overflow-y-auto">
              <OutlookView seen={checked.seen} />
            </div>
          </section>
        )}
        {checked?.notice && <p className="text-sm">{checked.notice}</p>}
        {action.help && <p className={`text-sm ${MUTED}`}>{moduleText(action.help)}</p>}
        {!!checked?.left.length && <LeftOut left={checked.left} open={count === 0} />}
        {confirms && (
          <TextField
            label={t('core.bulk.type_count', { count })}
            inputMode="numeric"
            autoComplete="off"
            value={typed}
            error={checked?.errors.confirm}
            onChange={(event) => setTyped(event.target.value)}
          />
        )}
        {failed && (
          <p role="alert" className="text-sm text-[var(--status-danger)]">
            {t('core.bulk.failed')}
          </p>
        )}
        <div className="flex flex-wrap gap-2">
          <Button type="submit" variant={action.danger ? 'danger' : 'primary'} disabled={blocked}>
            {moduleText(action.button, {
              records: moduleText(`${texts}count`, { count: checked ? count : ids.length }),
            })}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

interface LeftOutProps {
  left: Left[];
  open?: boolean;
  /** The change already happened. */
  past?: boolean;
  /** Says how many there are, in place of the usual text. */
  title?: string;
}

/** The records that stay as they are, by reason. */
export function LeftOut({ left, open, past = false, title }: LeftOutProps) {
  const count = left.reduce((sum, reason) => sum + reason.count, 0);

  return (
    <details open={open} className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-sm">
      <summary className="cursor-pointer font-medium">
        {title ?? (past ? t('core.bulk.left_past', { count }) : t('core.bulk.left', { count }))}
      </summary>
      <div className="mt-2 max-h-48 space-y-3 overflow-y-auto">
        {left.map((reason) => (
          <div key={reason.why}>
            <p>{reason.why}</p>
            <ul className={`mt-1 list-disc ps-4 text-xs ${MUTED}`}>
              {reason.names.map((name, index) => (
                <li key={index} className="break-words">
                  <bdi>{name}</bdi>
                </li>
              ))}
              {reason.count > reason.names.length && (
                <li>{t('core.bulk.and_more', { count: reason.count - reason.names.length })}</li>
              )}
            </ul>
          </div>
        ))}
      </div>
    </details>
  );
}
