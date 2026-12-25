import { useEffect, useRef, useState } from 'react';
import { moduleText, t } from '../../../../web/ui-kit';
import type { Entry } from '../types';

const LASTS = 12_000;

/** Says what someone else has just changed on the open page, and goes away on its own. */
export function JustNow({ entries }: { entries?: Entry[] }) {
  const last = entries?.[0];
  const known = useRef(last?.id);
  const [shown, setShown] = useState<Entry>();

  useEffect(() => {
    if (!last || last.id === known.current) return;
    known.current = last.id;
    setShown(last.mine || !last.person ? undefined : last);
  }, [last?.id]);
  useEffect(() => {
    if (!shown) return;
    const timer = setTimeout(() => setShown(undefined), LASTS);

    return () => clearTimeout(timer);
  }, [shown]);

  return (
    <div role="status" className={shown ? '' : 'mb-0'}>
      {shown && (
        <p className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-start text-xs">
          {t('core.notices.just_now', {
            name: shown.person ?? '',
            what: moduleText(shown.label ?? '', shown.values),
          })}
        </p>
      )}
    </div>
  );
}
