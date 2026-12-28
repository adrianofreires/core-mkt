import { useState } from 'react';
import { usePage } from '@inertiajs/react';
import { Notice, Switch, t } from '../../../web/ui-kit';
import { useIdentityCheck } from '../components/IdentityCheck';
import { RecordListing } from '../records/RecordListing';
import type { List, Listing, Row } from '../records/types';
import { Turn } from './Turn';

/** The people of the agency. The switch of each one says whether they may sign in. */
export function Members(props: Listing & { list: List }) {
  const { errors } = usePage<{ errors: { form?: string } }>().props;
  const { attempt, dialog } = useIdentityCheck();
  const [turning, setTurning] = useState<Row>();

  return (
    <>
      {dialog}
      {errors.form && <Notice tone="danger">{errors.form}</Notice>}
      <RecordListing
        {...props}
        exportsAll
        drawLast={(row) => (
          <Switch
            on={row.state === 'active'}
            label={t('core.member.may_enter', { name: row.title })}
            disabled={!row.own}
            onChange={() => setTurning(row)}
          />
        )}
      />
      {turning && (
        <Turn
          id={turning.id}
          name={turning.title}
          suspended={turning.state !== 'active'}
          attempt={attempt}
          onClose={() => setTurning(undefined)}
        />
      )}
    </>
  );
}
