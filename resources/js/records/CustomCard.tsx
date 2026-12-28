import { Notice, formatList, t } from '../../../web/ui-kit';
import { CARD, H2, MUTED } from './look';
import { RecordCell } from './RecordCell';
import type { CustomValue } from './types';

/** The custom fields of a record, to read. */
export function CustomCard({ values }: { values: CustomValue[] }) {
  if (values.length === 0) return null;

  return (
    <section aria-labelledby="custom-fields" className={`${CARD} space-y-4 p-5`}>
      <h2 id="custom-fields" className={H2}>
        {t('core.fields.title')}
      </h2>
      <dl className="space-y-2 text-sm">
        {values.map(({ name, cell, wide }) => (
          <div key={name} className={wide ? 'space-y-1' : 'flex flex-wrap gap-x-4'}>
            <dt className={`${wide ? '' : 'w-full sm:w-48'} break-words ${MUTED}`}>{name}</dt>
            <dd className="min-w-0 flex-1 break-words">
              <RecordCell cell={cell} statuses={[]} />
            </dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

/** The required fields that a record lacks. Nothing stops because of it. */
export function Incomplete({ missing = [] }: { missing?: string[] }) {
  if (missing.length === 0) return null;

  return <Notice tone="warning">{t('core.fields.lacks', { fields: formatList(missing) })}</Notice>;
}
