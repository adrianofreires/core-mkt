import { useState } from 'react';
import { Link, router } from '@inertiajs/react';
import { moduleText, t } from '../../../web/ui-kit';
import { FormFields } from '../records/FieldInput';
import { split, valuesOf } from '../records/fields';
import { MUTED } from '../records/look';
import type { Field, Kind } from '../records/types';
import { SettingsLayout } from '../settings/SectionLayout';
import { Row, Rows, SaveBar } from '../settings/parts';

interface TemplateProps extends Kind {
  shelf: string;
  /** Empty for a new one. */
  id: string;
  name: string;
  fields: Field[];
  address: string;
}

/** One template: the module chooses its fields. It starts again after each save, which changes its version. */
export default function TemplatePage(props: TemplateProps) {
  return <Editor key={JSON.stringify([props.id, props.fields.map(({ value }) => value)])} {...props} />;
}

function Editor({ texts, shelf, id, name, fields, address }: TemplateProps) {
  const first = valuesOf(fields);
  const [round, setRound] = useState(0);
  const [values, setValues] = useState(first);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const list = `${address}?shelf=${shelf}`;
  const parts = split(
    fields.filter(({ kind }) => kind !== 'hidden'),
    'section',
  );
  const inputs = (some: Field[]) => (
    <FormFields
      form={fields}
      fields={some}
      values={values}
      errors={errors}
      onChange={(field, value) => {
        setValues((now) => ({ ...now, [field]: value }));
        setErrors(({ [field]: _, ...rest }) => rest);
      }}
    />
  );
  const save = () => {
    setBusy(true);
    const options = {
      preserveScroll: true,
      preserveState: 'errors' as const,
      onError: setErrors,
      onFinish: () => setBusy(false),
    };
    if (id) router.put(`${address}/${shelf}/${id}`, { values }, options);
    else router.post(`${address}/${shelf}`, { values }, options);
  };

  return (
    <SettingsLayout title={name || moduleText(`${texts}shelf_${shelf}_new`)}>
      <p className="-mt-3 text-sm">
        <Link href={list} className={`underline underline-offset-4 ${MUTED}`}>
          {t('core.templates.back')}
        </Link>
      </p>
      <div key={round} className="space-y-5">
        <Rows>
          {parts
            .filter((part) => part.fields.every(({ kind }) => kind !== 'plan'))
            .map((part) => (
              <Row key={part.name} title={moduleText(part.name)}>
                <div className="grid gap-4 sm:grid-cols-2">{inputs(part.fields)}</div>
              </Row>
            ))}
        </Rows>
        {parts
          .filter((part) => part.fields.some(({ kind }) => kind === 'plan'))
          .map((part) => (
            <div key={part.name}>{inputs(part.fields)}</div>
          ))}
      </div>
      <SaveBar
        dirty={JSON.stringify(values) !== JSON.stringify(first)}
        ready={!!values.name?.[0]?.trim()}
        busy={busy}
        onSave={save}
        onCancel={() => {
          if (!id) return router.visit(list);
          setValues(first);
          setErrors({});
          setRound(round + 1);
        }}
      />
    </SettingsLayout>
  );
}
