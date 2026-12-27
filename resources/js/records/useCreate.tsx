import { useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, moduleText } from '../../../web/ui-kit';
import { CreateDrawer } from './FormDrawer';
import type { Field, Listing } from './types';

/**
 * Opens the drawer that creates a record. Its fields come only then, with "new" in the address of the
 * request, in the page itself or in its prop "children". They stay here, because the next answer of the
 * server, such as one with errors, has no fields.
 */
export function useCreate(kind: Listing | null | undefined, within?: 'children') {
  const [fields, setFields] = useState(kind?.form);
  const start = () => {
    const url = new URL(window.location.href);
    url.searchParams.set('new', '1');
    router.visit(url, {
      only: [within ?? 'form'],
      preserveState: true,
      preserveScroll: true,
      preserveUrl: true,
      onSuccess: ({ props }) => {
        const { form } = (within ? props[within] : props) as { form?: Field[] };
        setFields(form);
      },
    });
  };

  return {
    start,
    button: kind && (
      <Button variant="primary" onClick={start}>
        {moduleText(`${kind.texts}create`)}
      </Button>
    ),
    drawer: kind && fields && (
      <CreateDrawer kind={kind} fields={fields} within={within} onClose={() => setFields(undefined)} />
    ),
  };
}
