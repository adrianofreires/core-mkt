import { useState } from 'react';
import { Link, router } from '@inertiajs/react';
import { moduleText, t } from '../../../web/ui-kit';
import { FormFields } from '../records/FieldInput';
import { FlowSteps } from '../records/flow/FlowField';
import { shown, split, valuesOf } from '../records/fields';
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
  const change = (field: string, value: string[]) => {
    setValues((now) => ({ ...now, [field]: value }));
    setErrors(({ [field]: _, ...rest }) => rest);
  };
  const inputs = (some: Field[]) => (
    <FormFields form={fields} fields={some} values={values} errors={errors} onChange={change} />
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
    <SettingsLayout
      wide={fields.some(({ kind }) => kind === 'paper')}
      title={name || moduleText(`${texts}shelf_${shelf}_new`)}
    >
      <p className="-mt-3 text-sm">
        <Link href={list} className={`underline underline-offset-4 ${MUTED}`}>
          {t('core.templates.back')}
        </Link>
      </p>
      <div key={round} className="space-y-5">
        <Rows>
          {parts
            .filter(
              (part) =>
                part.fields.every(({ kind }) => kind !== 'plan' && kind !== 'paper') &&
                shown(fields, values).some((one) => part.fields.includes(one)),
            )
            .map((part) => (
              <Row key={part.name} title={moduleText(part.name)}>
                <div className="grid gap-4 sm:grid-cols-2">{inputs(part.fields)}</div>
              </Row>
            ))}
        </Rows>
        {parts
          .filter((part) => part.fields.some(({ kind }) => kind === 'plan' || kind === 'paper'))
          .map((part) => (
            <div key={part.name}>{inputs(part.fields)}</div>
          ))}
        {fields
          .filter(({ kind }) => kind === 'flow')
          .map((field) => (
            <FlowSteps
              key={field.name}
              field={field}
              value={values[field.name]?.[0]}
              error={field.flows ? undefined : errors[field.name]}
              onChange={(value) => change(field.name, [value])}
            />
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
