import { useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { IconEye, Notice, formatList, t } from '../../../../web/ui-kit';
import type { SharedProps } from '../../layouts/AgencyLayout';
import { Comments } from '../comments/Comments';
import type { Talk } from '../comments/talk';
import { CARD, H2, MUTED } from '../look';
import { Messages, Write } from './Messages';
import type { ClientTalk, Desk } from './types';

const PATH = '/app/messages';
const ONLY = ['portal', 'status', 'offer', 'errors'];
const KEEP = { only: ONLY, preserveScroll: true, preserveState: true };
const FOCUS = 'focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[var(--accent-solid)]';

interface ConversationsProps {
  talk: Talk;
  desk?: Desk | null;
  titled?: boolean;
  partsAt?: string;
}

/** The conversation of the team, and beside it that with the client, once the record has one. They never mix. */
export function Conversations({ talk, desk, titled, partsAt }: ConversationsProps) {
  const { url } = usePage();
  const [circle, setCircle] = useState<'team' | 'client'>(() =>
    new URLSearchParams(url.split('?')[1]).get('circle') === 'client' ? 'client' : 'team',
  );
  const client = desk?.talk;
  if (!client) return <Comments talk={talk} titled={titled} partsAt={partsAt} />;

  const now = circle;
  const tab = (id: typeof circle, name: string, count: number) => (
    <button
      type="button"
      role="tab"
      id={`circle-${id}`}
      aria-selected={now === id}
      aria-controls={now === id && id === 'client' ? 'circle' : undefined}
      onClick={() => setCircle(id)}
      className={`inline-flex min-h-11 items-center gap-2 border-b-2 px-3 text-sm ${FOCUS} ${
        now !== id
          ? `border-transparent ${MUTED}`
          : id === 'client'
            ? 'border-[var(--status-portal)] font-medium text-[var(--status-portal)]'
            : 'border-[var(--accent-solid)] font-medium'
      }`}
    >
      {id === 'client' && <IconEye className="size-4" />}
      {name}
      {count > 0 && <span className="text-xs tabular-nums">{count}</span>}
    </button>
  );
  const head = (
    <>
      <h2 className={`px-5 pt-5 ${H2}`}>{t('core.showing.talks')}</h2>
      <div
        role="tablist"
        aria-label={t('core.showing.with_whom')}
        className="flex overflow-x-auto border-b border-[var(--border-subtle)] px-2"
      >
        {tab('team', t('core.showing.only_team'), talk.count)}
        {tab('client', t('core.showing.with_client'), client.earlier ? 0 : client.messages.length)}
      </div>
    </>
  );

  return now === 'team' ? (
    <Comments talk={talk} head={head} partsAt={partsAt} />
  ) : (
    <section className={CARD}>
      {head}
      <WithClient record={talk} desk={desk} talk={client} />
    </section>
  );
}

function WithClient({ record, desk, talk }: { record: Talk; desk: Desk; talk: ClientTalk }) {
  const { user, agency } = usePage<SharedProps>().props;
  const { readers, rules, shown, reveals } = desk;
  const signed = rules.names ? 'name' : 'team';

  return (
    <div id="circle" role="tabpanel" aria-labelledby="circle-client" className="space-y-4 p-5">
      <Messages
        talk={talk}
        agency={agency}
        timeZone={user.timeZone}
        empty={t('core.showing.nothing')}
        names
        onEarlier={() => router.reload({ only: ONLY, data: { messages: talk.messages.length + 100 } })}
        onErase={(id) => router.delete(`${PATH}/${id}`, KEEP)}
      />
      {!shown && <p className={`text-sm ${MUTED}`}>{t('core.showing.hidden_talk')}</p>}
      {shown && !reveals && <p className={`text-sm ${MUTED}`}>{t('core.showing.only_reads')}</p>}
      {shown && reveals && !rules.replies && <Notice tone="warning">{t('core.showing.no_replies')}</Notice>}
      {talk.writes && (
        <div className="rounded-md border-s-4 border-[var(--status-portal)] ps-4">
          <Write
            label={t('core.showing.message')}
            hint={
              readers?.length
                ? t('core.showing.message_hint', {
                    count: readers.length,
                    names: formatList(readers.map(({ name }) => name)),
                    signed,
                    agency: agency.name,
                  })
                : t('core.showing.message_nobody', { signed, agency: agency.name })
            }
            send={t('core.showing.send')}
            max={talk.max}
            onSend={(text, { sent, wrong, end }) =>
              router.post(
                PATH,
                { key: record.key, id: record.id, text },
                {
                  ...KEEP,
                  onSuccess: sent,
                  onError: (errors) => wrong(errors.message ?? Object.values(errors)[0]),
                  onFinish: end,
                },
              )
            }
          />
        </div>
      )}
    </div>
  );
}
