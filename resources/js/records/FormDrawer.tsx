import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from 'react';
import { useForm } from '@inertiajs/react';
import { Button, Drawer, moduleText, t } from '../../../web/ui-kit';
import { FieldsLink } from './CustomInputs';
import { FormFields } from './FieldInput';
import { settle, valuesOf } from './fields';
import type { Field, Kind } from './types';
import { useRefill } from './useRefill';

interface FormDrawerProps {
  title: string;
  submitLabel: string;
  processing: boolean;
  /** What is written is not enough yet. */
  blocked?: boolean;
  /** It ends something. */
  danger?: boolean;
  /** Something is written that closing would lose, so it asks first. */
  dirty: boolean;
  onSubmit: () => void;
  onClose: () => void;
  /** Another button of the footer. */
  extra?: ReactNode;
  children: ReactNode;
}

/** A form in a drawer. */
export function FormDrawer(props: FormDrawerProps) {
  const { title, submitLabel, processing, blocked, danger, dirty, onSubmit, onClose, extra, children } = props;
  const [leaving, setLeaving] = useState(false);
  const id = useId();
  // The drawer has opened by now, and gave the focus to its close button.
  useEffect(() => document.getElementById(id)?.querySelector<HTMLElement>('input:not([hidden])')?.focus(), [id]);

  // What the server refused may be out of sight.
  const sent = useRef(false);
  useEffect(() => {
    if (sent.current && !processing) {
      const wrong = document.getElementById(id)?.querySelector<HTMLElement>('[aria-invalid="true"]');
      wrong?.scrollIntoView({ block: 'center' });
      wrong?.focus({ preventScroll: true });
    }
    sent.current = processing;
  }, [id, processing]);

  return (
    <Drawer
      title={title}
      onClose={() => (dirty && !leaving ? setLeaving(true) : onClose())}
      footer={
        leaving ? (
          <>
            <span className="text-sm">{t('core.records.discard_question')}</span>
            <Button variant="danger" onClick={onClose}>
              {t('core.records.discard')}
            </Button>
            <Button variant="ghost" onClick={() => setLeaving(false)}>
              {t('core.records.keep_writing')}
            </Button>
          </>
        ) : (
          <>
            <Button type="submit" form={id} variant={danger ? 'danger' : 'primary'} disabled={processing || blocked}>
              {submitLabel}
            </Button>
            <Button variant="ghost" onClick={() => (dirty ? setLeaving(true) : onClose())}>
              {t('core.form.cancel')}
            </Button>
            {extra}
          </>
        )
      }
    >
      <form
        id={id}
        noValidate
        onSubmit={(event: FormEvent) => {
          event.preventDefault();
          onSubmit();
        }}
        className="space-y-5"
      >
        {children}
      </form>
    </Drawer>
  );
}

interface CreateDrawerProps {
  kind: Kind;
  fields: Field[];
  /** The prop of the page that has the kind, when it is not the page itself. */
  within?: 'children';
  onClose: () => void;
}

/** Creates a record over the page where the person is. */
export function CreateDrawer({ kind, fields: first, within, onClose }: CreateDrawerProps) {
  const form = useForm(valuesOf(first));
  const { fields, change } = useRefill(first, kind.refills, form, within ?? 'form');
  const values = settle(fields, form.data);

  return (
    <FormDrawer
      title={moduleText(`${kind.texts}create`)}
      submitLabel={moduleText(`${kind.texts}create_action`)}
      processing={form.processing}
      dirty={form.isDirty}
      onClose={onClose}
      onSubmit={() => {
        form.transform(() => ({ values }));
        form.post(kind.path, { preserveScroll: true, preserveState: true, onSuccess: onClose });
      }}
    >
      <div className="grid gap-5 sm:grid-cols-2">
        <FormFields form={fields} fields={fields} values={values} errors={form.errors} onChange={change} />
      </div>
      <FieldsLink kind={kind.texts.slice(0, -1)} fields={fields} />
    </FormDrawer>
  );
}
