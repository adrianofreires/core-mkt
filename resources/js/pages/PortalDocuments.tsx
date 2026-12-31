import { usePage } from '@inertiajs/react';
import { moduleText } from '../../../web/ui-kit';
import { PortalLayout, type PortalProps } from '../layouts/PortalLayout';
import { DocumentLines, Waiting, type DocumentItem } from '../portal/documents';
import { PORTAL_H1 } from '../portal/look';
import { None, type Works } from '../portal/works';
import { useFresh } from '../records/fresh';
import { H2, MUTED } from '../records/look';

/** The documents that the agency showed to a client, such as contracts, with what waits for signatures first. */
export default function PortalDocuments({ kind, items }: { kind: Works; items: DocumentItem[] }) {
  const { agency, portal } = usePage<PortalProps>().props;
  const text = (name: string) => moduleText(`${kind.texts}${name}`, { agency: agency.name, client: portal.client });
  const waiting = items.flatMap(({ id, awaits }) =>
    awaits.map((one) => ({ ...one, path: `${kind.path}/${id}`, texts: kind.texts })),
  );
  // One that is signed outside of the system has no link, and still waits.
  const others = items.filter(({ state, awaits }) => state === 'waiting' && awaits.length === 0);
  const groups = [
    { name: 'portal_group_running', list: items.filter(({ state }) => state === 'running' || state === 'done') },
    { name: 'portal_group_ended', list: items.filter(({ state }) => state === 'ended') },
  ];
  useFresh(['items']);

  return (
    <PortalLayout>
      <div className="space-y-6">
        <div>
          <h1 className={PORTAL_H1}>{text('portal_title')}</h1>
          <p className={`mt-2 text-sm break-words ${MUTED}`}>{text('portal_about')}</p>
        </div>
        {(waiting.length > 0 || others.length > 0) && (
          <section className="space-y-3">
            <h2 className={H2}>{text('portal_group_waiting')}</h2>
            {waiting.length > 0 && <Waiting list={waiting} looking={portal.preview} />}
            {others.length > 0 && <DocumentLines path={kind.path} items={others} />}
          </section>
        )}
        {groups
          .filter(({ list }) => list.length > 0)
          .map(({ name, list }) => (
            <section key={name} className="space-y-3">
              <h2 className={H2}>{text(name)}</h2>
              <DocumentLines path={kind.path} items={list} />
            </section>
          ))}
        {items.length === 0 && <None text={text('portal_none')} />}
      </div>
    </PortalLayout>
  );
}
