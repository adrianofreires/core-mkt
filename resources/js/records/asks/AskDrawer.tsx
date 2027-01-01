import { useEffect, useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, CheckboxField, Dialog, Notice, moduleText, t } from '../../../../web/ui-kit';
import { FormFields } from '../FieldInput';
import { FormDrawer } from '../FormDrawer';
import { settle, shown, valuesOf, type Values } from '../fields';
import { GROUP } from '../look';
import { outOfSight, useLook, type AskForm } from './asks';
import { searchIndices } from './IndexField';
import { OutlookView } from './OutlookView';

/** What the server says of a question of a kind of record: sdk.Ask. */
export interface AskOf {
  name: string;
  danger?: boolean;
  looks?: boolean;
}

export interface AskDrawerProps {
  /** Of the record. */
  address: string;
  /** The start of the keys of the texts of the records. */
  texts: string;
  ask: AskOf;
  /** Answers that the person does not see. */
  given?: Record<string, string>;
  onClose: () => void;
}

/** Asks what a change to a record needs, and shows what it would do before it happens. */
export function AskDrawer({ address, texts, ask, given, onClose }: AskDrawerProps) {
  const home = `${address}/asks/${ask.name}`;
  const title = moduleText(`${texts}ask_${ask.name}`);
  const [form, setForm] = useState<AskForm>();
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    let gone = false;
    fetch(home, { headers: { Accept: 'application/json' } })
      .then((answer) => {
        if (!answer.ok) throw new Error(`The question answered ${answer.status}`);

        return answer.json() as Promise<AskForm>;
      })
      .then((now) => !gone && setForm(now))
      .catch(() => !gone && setFailed(true));

    return () => {
      gone = true;
    };
  }, [home]);

  if (failed) {
    return (
      <Dialog title={title} onClose={onClose}>
        <p role="alert" className="text-sm">
          {t('core.asks.gone')}
        </p>
        <div className="flex justify-end">
          <Button onClick={onClose}>{t('core.records.close')}</Button>
        </div>
      </Dialog>
    );
  }

  return form ? <Questions {...{ home, texts, ask, given, title, form, onClose }} /> : null;
}

interface QuestionsProps extends Omit<AskDrawerProps, 'address'> {
  home: string;
  title: string;
  form: AskForm;
}

function Questions({ home, texts, ask, given, title, form, onClose }: QuestionsProps) {
  const fields = form.fields ?? [];
  const [first] = useState(() => ({
    ...valuesOf(fields),
    ...Object.fromEntries(Object.entries(given ?? {}).map(([name, value]) => [name, [value]])),
  }));
  const [written, setWritten] = useState<Values>(first);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [agreed, setAgreed] = useState(false);
  const [busy, setBusy] = useState(false);
  const values = settle(fields, written);
  // Once the person answers, there is nothing left to look at, and the question may be gone.
  const { seen, failed } = useLook(ask.looks && !busy ? `${home}/look` : undefined, values);
  const asks = shown(fields, values).some((field) => field.kind !== 'hidden');
  const run = moduleText(`${texts}ask_${ask.name}_run`);
  const blocked = !!ask.looks && (!!seen?.blocked || (!!seen?.confirm && !agreed));

  const send = () => {
    setBusy(true);
    router.post(
      home,
      { values: { ...values, ...(seen?.confirm && agreed && { confirmed: ['1'] }) } },
      {
        preserveScroll: true,
        preserveState: 'errors',
        onSuccess: onClose,
        onError: setErrors,
        onFinish: () => setBusy(false),
      },
    );
  };

  const about = form.about?.map((line, place) => (
    <p key={place} className="text-sm">
      {moduleText(line.key, line.values)}
    </p>
  ));
  const hidden = outOfSight(fields, values, errors).map((text) => (
    <Notice key={text} tone="danger">
      {text}
    </Notice>
  ));

  if (!asks) {
    return (
      <Dialog title={title} onClose={onClose}>
        {hidden}
        {about}
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          <Button variant={ask.danger ? 'danger' : 'primary'} disabled={busy} onClick={send}>
            {run}
          </Button>
        </div>
      </Dialog>
    );
  }

  return (
    <FormDrawer
      title={title}
      submitLabel={run}
      processing={busy}
      blocked={blocked}
      danger={ask.danger}
      dirty={JSON.stringify(written) !== JSON.stringify(first)}
      onSubmit={() => !blocked && send()}
      onClose={onClose}
    >
      {hidden}
      {about}
      <div className="grid gap-5 sm:grid-cols-2">
        <FormFields
          form={fields}
          fields={fields}
          values={values}
          errors={errors}
          onChange={(name, value) => setWritten((now) => ({ ...now, [name]: value }))}
          search={() => searchIndices(`${home}/find`)}
        />
      </div>
      {ask.looks && (
        <section className="space-y-3 border-t border-[var(--border-subtle)] pt-5">
          <h3 className={GROUP}>{t('core.asks.changes')}</h3>
          <OutlookView seen={seen} failed={failed} />
          {seen?.confirm && (
            <CheckboxField
              label={moduleText(seen.confirm)}
              checked={agreed}
              onChange={(event) => setAgreed(event.target.checked)}
            />
          )}
        </section>
      )}
    </FormDrawer>
  );
}
