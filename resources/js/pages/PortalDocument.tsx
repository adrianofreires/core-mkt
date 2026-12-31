import { useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import { Button, Drawer, IconDownload, formatList, moduleText, t } from '../../../web/ui-kit';
import { PortalLayout, type PortalProps } from '../layouts/PortalLayout';
import { Says, Waiting, type DocumentItem } from '../portal/documents';
import { PORTAL_H1 } from '../portal/look';
import { Paper } from '../portal/Reading';
import { BACK, type Works } from '../portal/works';
import { useFresh } from '../records/fresh';
import { CARD, H2, LINK, MUTED } from '../records/look';
import { RecordCell } from '../records/RecordCell';
import { Messages, Write } from '../records/showing/Messages';
import type { ClientTalk } from '../records/showing/types';
import { TablePanel } from '../records/TablePanel';
import type { CustomValue } from '../records/types';

interface PortalDocumentProps {
  kind: Works;
  item: DocumentItem;
  custom: CustomValue[];
  talk: ClientTalk | null;
}

const ONLY = ['talk', 'status', 'errors'];

/** One document that the agency showed: what it says today, how it changed, and what both sides agreed on. */
export default function PortalDocument({ kind, item, custom, talk }: PortalDocumentProps) {
  const { portal } = usePage<PortalProps>().props;
  const [talking, setTalking] = useState(false);
  const address = `${kind.path}/${item.id}`;
  const text = (name: string) => moduleText(`${kind.texts}${name}`);
  const { paper, table, facts = [], past = [] } = item;
  const read = item.awaits.find((one) => one.paper);
  useFresh(['item', 'custom', 'talk']);

  return (
    <PortalLayout>
      <div className="space-y-6">
        <div>
          <Link href={kind.path} className={BACK}>
            {text('portal_back')}
          </Link>
          <div className="flex flex-wrap items-start justify-between gap-4">
            <div className="min-w-0">
              <h1 className={PORTAL_H1}>
                <bdi>{item.title}</bdi>
              </h1>
              <p className={`mt-1 flex flex-wrap gap-x-3 text-sm tabular-nums ${MUTED}`}>
                <bdi dir="ltr">{item.code}</bdi>
                <Says item={item} />
              </p>
            </div>
            {paper?.ready && <Signed address={address} paper={paper} />}
          </div>
        </div>
        {item.awaits.length > 0 && (
          <Waiting
            list={item.awaits.filter((one) => one.sign).map((one) => ({ ...one, path: address, texts: kind.texts }))}
            looking={portal.preview}
          />
        )}
        <div className="grid items-start gap-6 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
          <div className="min-w-0 space-y-6">
            {table && <TablePanel panel={table} start={() => undefined} />}
            {past.length > 1 && (
              <section className={CARD}>
                <h2 className={`px-5 pt-5 pb-3 ${H2}`}>{text('portal_past')}</h2>
                <ul className="divide-y divide-[var(--border-subtle)] border-t border-[var(--border-subtle)]">
                  {past.map((one, at) => (
                    <li key={at} className="flex flex-wrap items-center gap-x-6 gap-y-2 px-5 py-4 text-sm">
                      <div className="min-w-0 flex-1 basis-56">
                        <p className="font-medium break-words">
                          <RecordCell cell={one.title} statuses={[]} />
                        </p>
                        {one.lines.map((line, index) => (
                          <p key={index} className={`mt-0.5 break-words tabular-nums ${MUTED}`}>
                            <RecordCell cell={line} statuses={[]} />
                          </p>
                        ))}
                      </div>
                      {one.paper?.ready && <Signed address={address} paper={one.paper} />}
                    </li>
                  ))}
                </ul>
              </section>
            )}
          </div>
          <div className="min-w-0 space-y-6">
            <section className={`${CARD} space-y-3 p-5`}>
              <h2 className={H2}>{text('portal_agreed')}</h2>
              <dl className="space-y-3 text-sm">
                {facts.map(({ label, cell }) => (
                  <div key={label}>
                    <dt className={`text-xs ${MUTED}`}>{moduleText(label)}</dt>
                    <dd className="break-words tabular-nums">
                      <RecordCell cell={cell} statuses={[]} />
                    </dd>
                  </div>
                ))}
                {custom.map(({ name, cell }) => (
                  <div key={name}>
                    <dt className={`text-xs break-words ${MUTED}`}>{name}</dt>
                    <dd className="break-words">
                      <RecordCell cell={cell} statuses={[]} />
                    </dd>
                  </div>
                ))}
              </dl>
            </section>
            {talk && !portal.preview && (
              <section className={`${CARD} space-y-3 p-5 text-sm`}>
                <p>{text('portal_questions')}</p>
                <Button onClick={() => setTalking(true)}>{t('core.sign.talk')}</Button>
              </section>
            )}
          </div>
        </div>
        {read?.paper && (
          <section className="space-y-3">
            <p className={`text-sm ${MUTED}`}>
              {read.names.length > 0
                ? t('core.sign.only_other', { names: formatList(read.names) })
                : t('core.sign.side_signed')}
            </p>
            <Paper paper={read.paper} />
          </section>
        )}
      </div>
      {talking && talk && <TalkDrawer kind={kind} id={item.id} talk={talk} onClose={() => setTalking(false)} />}
    </PortalLayout>
  );
}

const Signed = ({ address, paper }: { address: string; paper: NonNullable<DocumentItem['paper']> }) => (
  <a
    href={`/portal/signed${address.slice('/portal'.length)}/${paper.id}`}
    className={`${LINK} inline-flex min-h-10 items-center gap-2`}
  >
    <IconDownload className="size-4" />
    {moduleText(paper.label ?? '')}
  </a>
);

interface TalkDrawerProps {
  kind: Works;
  id: string;
  talk: ClientTalk;
  onClose: () => void;
}

function TalkDrawer({ kind, id, talk, onClose }: TalkDrawerProps) {
  const { user, agency } = usePage<PortalProps>().props;

  return (
    <Drawer title={t('core.sign.talk')} onClose={onClose}>
      <div className="space-y-5">
        <Messages
          talk={talk}
          agency={agency}
          timeZone={user.timeZone}
          empty={t('core.sign.talk_none')}
          onEarlier={() => router.reload({ only: ONLY, data: { messages: talk.messages.length + 100 } })}
        />
        {talk.writes && (
          <Write
            label={t('core.portal.your_message')}
            hint={t('core.portal.talk_kept')}
            send={t('core.portal.send')}
            max={talk.max}
            onSend={(text, { sent, wrong, end }) =>
              router.post(
                '/portal/messages',
                { kind: kind.path.split('/').at(-1)!, id, text },
                {
                  only: ONLY,
                  preserveScroll: true,
                  preserveState: true,
                  onSuccess: sent,
                  onError: (errors) => wrong(errors.message ?? Object.values(errors)[0]),
                  onFinish: end,
                },
              )
            }
          />
        )}
      </div>
    </Drawer>
  );
}
