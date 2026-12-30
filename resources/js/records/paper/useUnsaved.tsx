import { useEffect, useRef, useState } from 'react';
import { router } from '@inertiajs/react';
import { t } from '../../../../web/ui-kit';
import { ConfirmDialog } from '../../components/ConfirmDialog';

const leaving = (event: BeforeUnloadEvent) => event.preventDefault();

/** Asks before the person leaves a page with something that they wrote and did not save. */
export function useUnsaved(dirty: boolean) {
  const [to, setTo] = useState<string>();
  const sure = useRef(false);
  useEffect(() => {
    if (!dirty) return;
    window.addEventListener('beforeunload', leaving);
    const stop = router.on('before', ({ detail: { visit } }) => {
      // What the page itself asks, and what it saves, goes on.
      if (sure.current || visit.async || visit.prefetch || visit.method !== 'get') return;
      setTo(visit.url.href);

      return false;
    });

    return () => {
      window.removeEventListener('beforeunload', leaving);
      stop();
    };
  }, [dirty]);

  return (
    to && (
      <ConfirmDialog
        title={t('core.paper.leave_question')}
        confirmLabel={t('core.paper.leave_action')}
        onConfirm={() => {
          sure.current = true;
          router.visit(to);
        }}
        onClose={() => setTo(undefined)}
      >
        <p className="text-sm">{t('core.paper.leave_help')}</p>
      </ConfirmDialog>
    )
  );
}
