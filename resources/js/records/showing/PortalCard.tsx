import { useState } from 'react';
import { Link, router } from '@inertiajs/react';
import { Button, Dialog, formatList, moduleText, t } from '../../../../web/ui-kit';
import { preview } from '../../clients/PortalAccess';
import { useHold } from '../fresh';
import { CARD, H2, MUTED } from '../look';
import { Seen } from './Seen';
import { itemsOf, type Desk } from './types';

const LINKED =
  'underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]';

interface PortalCardProps {
  desk: Desk;
  texts: string;
  /** The page of the record. */
  address: string;
  /** Across the page, and not beside it. */
  wide?: boolean;
}

/** What the client of a record sees of it, and the button that shows it. */
export function PortalCard({ desk, texts, address, wide }: PortalCardProps) {
  const [asking, setAsking] = useState(false);
  const { shown, marked, inside, reveals, readers, state, parts = 0, seen = 0, client } = desk;
  const text = (name: string, values?: Record<string, string | number>) => moduleText(`${texts}${name}`, values);
  const turn = (show: boolean) =>
    router.post(
      `${address}/actions/${show ? 'portal_show' : 'portal_hide'}`,
      { values: {} },
      { preserveScroll: true, preserveState: true },
    );
  const reader = readers?.[0];
  const holds = parts > 0 || !desk.files;

  let about;
  if (shown) {
    about = (
      <>
        <p className="flex flex-wrap items-center gap-2 text-sm">
          <Seen />
          {holds && (
            <span className={MUTED}>
              {seen > 0 ? text('portal_count', { seen, all: parts }) : text('portal_count_none')}
            </span>
          )}
        </p>
        {!wide && (
          <dl className="space-y-2 text-sm">
            {readers && (
              <div>
                <dt className={`text-xs ${MUTED}`}>{t('core.showing.readers')}</dt>
                <dd className="break-words">
                  {readers.length > 0 ? formatList(readers.map(({ name }) => name)) : t('core.showing.nobody')}
                </dd>
              </div>
            )}
            {state && (
              <div>
                <dt className={`text-xs ${MUTED}`}>{t('core.showing.reads_state')}</dt>
                <dd>{text(`portal_state_${state}`)}</dd>
              </div>
            )}
          </dl>
        )}
        {wide && readers?.length === 0 && <p className={`text-sm ${MUTED}`}>{t('core.showing.nobody')}</p>}
      </>
    );
  } else if (inside) {
    about = (
      <p className={`text-sm break-words ${MUTED}`}>
        {t('core.showing.inside', { name: inside.title })}{' '}
        {desk.insidePath && (
          <Link href={desk.insidePath} className={LINKED}>
            {t('core.showing.open_inside')}
          </Link>
        )}
      </p>
    );
  } else {
    about = <p className={`text-sm ${MUTED}`}>{text('portal_only')}</p>;
  }

  return (
    <section
      aria-labelledby="in-portal"
      className={`${CARD} p-5 ${wide ? 'flex flex-wrap items-center gap-x-4 gap-y-3' : 'space-y-3'}`}
    >
      <div className={wide ? 'min-w-0 flex-1 basis-64 space-y-1' : 'space-y-3'}>
        <h2 id="in-portal" className={H2}>
          {t('core.showing.title')}
        </h2>
        {about}
      </div>
      <div className="flex flex-wrap gap-2 empty:hidden">
        {desk.previews && client && reader && (
          <Button onClick={() => preview(client, reader.contact, `/portal/${desk.path}`)}>
            {t('core.portal_access.see_as', { name: reader.name.split(' ')[0] })}
          </Button>
        )}
        {reveals && marked && (
          <Button variant="ghost" onClick={() => turn(false)}>
            {text('portal_hide')}
          </Button>
        )}
        {reveals && !marked && !inside && <Button onClick={() => setAsking(true)}>{t('core.showing.show')}</Button>}
      </div>
      {asking && (
        <Reveal
          desk={desk}
          text={text}
          onClose={() => setAsking(false)}
          onSure={() => {
            setAsking(false);
            turn(true);
          }}
        />
      )}
    </section>
  );
}

interface RevealProps {
  desk: Desk;
  text: (name: string) => string;
  onClose: () => void;
  onSure: () => void;
}

/** Says what crosses to the client before it does. */
function Reveal({ desk: { readers, fields }, text, onClose, onSure }: RevealProps) {
  useHold(true);
  const list = (title: string, items: string[]) => (
    <div>
      <h3 className="text-sm font-medium">{title}</h3>
      <ul className={`mt-1.5 list-disc space-y-1 ps-5 text-sm ${MUTED}`}>
        {items.map((item) => (
          <li key={item} className="break-words">
            {item}
          </li>
        ))}
      </ul>
    </div>
  );
  const sees = itemsOf(text('portal_sees'));
  if (fields.length > 0) sees.push(t('core.showing.sees_fields', { count: fields.length, fields: formatList(fields) }));

  return (
    <Dialog title={text('portal_ask')} onClose={onClose}>
      <p className="text-sm">
        {!readers
          ? t('core.showing.will_see')
          : readers.length > 0
            ? t('core.showing.will_read', {
                count: readers.length,
                names: formatList(readers.map(({ name }) => name)),
              })
            : t('core.showing.nobody_yet')}
      </p>
      <div className="grid gap-4 sm:grid-cols-2">
        {list(t('core.showing.sees'), sees)}
        {list(t('core.showing.keeps'), itemsOf(text('portal_keeps')))}
      </div>
      <div className="flex flex-wrap justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          {t('core.form.cancel')}
        </Button>
        <Button variant="primary" onClick={onSure}>
          {t('core.showing.show')}
        </Button>
      </div>
    </Dialog>
  );
}
