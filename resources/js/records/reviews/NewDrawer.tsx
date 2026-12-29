import { useState } from 'react';
import { useForm } from '@inertiajs/react';
import { Button, moduleText, t } from '../../../../web/ui-kit';
import { FieldsLink } from '../CustomInputs';
import { FormFields } from '../FieldInput';
import { settle, valuesOf } from '../fields';
import { FormDrawer } from '../FormDrawer';
import { useHold } from '../fresh';
import type { Field, Kind } from '../types';
import { ContentsFields } from './ContentsFields';
import type { Tray } from './review';
import { useItems, type Held } from './useItems';

/** A rule for several reviewers says nothing about one: see sdk.Review. */
export const askedOf = (fields: Field[], values: Record<string, string[]>) =>
  fields.filter(({ name }) => name !== 'needs_all' || (values.reviewers ?? []).length > 1);

interface NewDrawerProps {
  kind: Kind;
  fields: Field[];
  tray: Tray;
  /** What it starts with, such as a file of a task. */
  start?: Held[];
  onClose: () => void;
}

/** Creates a record together with its first version. */
export function NewDrawer({ kind, fields, tray, start = [], onClose }: NewDrawerProps) {
  const form = useForm(valuesOf(fields));
  const items = useItems(tray, start);
  const [caption, setCaption] = useState('');
  const [error, setError] = useState<string>();
  useHold(true);
  const errors: Partial<Record<string, string>> = form.errors;
  const values = settle(fields, form.data);
  // Who reviews comes after what they review.
  const cut = fields.findIndex(({ kind }) => kind === 'people');
  const parts = [fields.slice(0, cut), askedOf(fields.slice(cut), values)];
  const draw = (part: Field[]) => (
    <div className="grid gap-5 sm:grid-cols-2">
      <FormFields
        form={fields}
        fields={part}
        values={values}
        errors={errors}
        onChange={(name, value) => form.setData((now) => ({ ...now, [name]: value }))}
      />
    </div>
  );

  const save = (send: boolean) => {
    if (items.busy || items.failed)
      return setError(t(items.busy ? 'core.reviews.still_sending' : 'core.reviews.some_failed'));
    setError(undefined);
    form.transform(() => ({ values, contents: { items: items.sent, caption, send } }) as never);
    form.post(kind.path, { preserveScroll: true, preserveState: 'errors' });
  };

  return (
    <FormDrawer
      title={moduleText(`${kind.texts}create`)}
      submitLabel={t('core.reviews.send_first')}
      processing={form.processing}
      dirty={form.isDirty || items.list !== start || caption !== ''}
      onClose={onClose}
      onSubmit={() => save(true)}
      extra={
        <Button disabled={form.processing} onClick={() => save(false)}>
          {t('core.reviews.keep_draft')}
        </Button>
      }
    >
      {draw(parts[0])}
      <ContentsFields
        tray={tray}
        items={items}
        caption={caption}
        error={error ?? errors.contents}
        onCaption={(text) => {
          setCaption(text);
          setError(undefined);
        }}
      />
      {draw(parts[1])}
      <FieldsLink kind={kind.texts.slice(0, -1)} fields={fields} />
    </FormDrawer>
  );
}
