import { Link, router, usePage } from '@inertiajs/react';
import { RichText, formatDate, moduleText, t } from '../../../web/ui-kit';
import { PortalLayout, type PortalProps } from '../layouts/PortalLayout';
import { PORTAL_H1 } from '../portal/look';
import { PortalFiles, type PortalFolder } from '../portal/PortalFiles';
import { BACK, Lines, None, Progress, State, type Work, type WorkList, type Works } from '../portal/works';
import { useFresh } from '../records/fresh';
import { CARD, H2, MUTED } from '../records/look';
import { RecordCell } from '../records/RecordCell';
import { Messages, Write } from '../records/showing/Messages';
import type { ClientTalk } from '../records/showing/types';
import type { CustomValue } from '../records/types';

interface PortalWorkProps {
  kind: Works;
  item: Work;
  custom: CustomValue[];
  /** The records inside it. */
  inside: (Works & WorkList) | null;
  /** The kind of record that it is inside of. */
  holder: Works | null;
  talk: ClientTalk | null;
  files: PortalFolder | null;
}

const ONLY = ['talk', 'status', 'errors'];

/** One record that the agency showed, as its client sees it. */
export default function PortalWork({ kind, item, custom, inside, holder, talk, files }: PortalWorkProps) {
  const { user, agency, portal } = usePage<PortalProps>().props;
  const narrow = custom.filter(({ wide }) => !wide);
  const wide = custom.filter((one) => one.wide);
  const back =
    item.within && holder
      ? { href: `${holder.path}/${item.within.id}`, label: t('core.records.back_to', { name: item.within.title }) }
      : { href: kind.path, label: moduleText(`${kind.texts}portal_back`) };
  const ended = item.state === 'done' || item.state === 'ended';
  useFresh(['item', 'custom', 'inside', 'talk', 'files']);

  return (
    <PortalLayout>
      <div className="space-y-6">
        <div>
          <Link href={back.href} className={BACK}>
            {back.label}
          </Link>
          <h1 className={PORTAL_H1}>
            <bdi>{item.title}</bdi>
          </h1>
        </div>
        <div className="grid items-start gap-6 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
          <div className="min-w-0 space-y-6">
            {item.text && (
              <div className="max-w-[65ch] text-sm leading-6">
                <RichText html={item.text} />
              </div>
            )}
            {wide.map(({ name, cell }) => (
              <section key={name} className="max-w-[65ch] text-sm break-words">
                <h2 className={H2}>{name}</h2>
                <div className="mt-2">
                  <RecordCell cell={cell} statuses={[]} />
                </div>
              </section>
            ))}
            {inside && (
              <section className="space-y-3">
                <h2 className={H2}>{moduleText(`${inside.texts}portal_title`)}</h2>
                {inside.items.length > 0 ? (
                  <Lines kind={inside} items={inside.items} />
                ) : (
                  <None text={moduleText(`${kind.texts}portal_empty`)} />
                )}
                {inside.more && (
                  <Link href={inside.path} className={BACK}>
                    {t('core.portal.see_all')}
                  </Link>
                )}
              </section>
            )}
            {files && <PortalFiles folder={files} />}
            {talk && (
              <section className={`${CARD} space-y-5 p-5`}>
                <h2 className={H2}>{t('core.portal.talk_here')}</h2>
                <Messages
                  talk={talk}
                  agency={agency}
                  timeZone={user.timeZone}
                  empty={t(talk.writes ? 'core.portal.talk_empty' : 'core.portal.talk_quiet')}
                  onEarlier={() => router.reload({ only: ONLY, data: { messages: talk.messages.length + 100 } })}
                />
                {talk.writes && (
                  <Write
                    label={t('core.portal.your_message')}
                    hint={
                      portal.preview
                        ? t('core.portal.only_client', {
                            name: user.name.split(' ')[0] || t('core.portal.preview_someone'),
                          })
                        : undefined
                    }
                    send={t('core.portal.send')}
                    max={talk.max}
                    disabled={portal.preview}
                    onSend={(text, { sent, wrong, end }) =>
                      router.post(
                        '/portal/messages',
                        { kind: kind.path.split('/').at(-1)!, id: item.id, text },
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
              </section>
            )}
          </div>
          {(!kind.holds || item.due || ended || item.total > 0 || narrow.length > 0) && (
            <section aria-label={t('core.portal.about')} className={`${CARD} space-y-4 p-5`}>
              <dl className="space-y-3 text-sm">
                {(!kind.holds || ended) && (
                  <div>
                    <dt className={`text-xs ${MUTED}`}>{t('core.portal.state')}</dt>
                    <dd className="mt-0.5">
                      <State state={item.state} texts={kind.texts} />
                    </dd>
                  </div>
                )}
                {item.due && (
                  <div>
                    <dt className={`text-xs ${MUTED}`}>{t('core.portal.due')}</dt>
                    <dd>{formatDate(item.due)}</dd>
                  </div>
                )}
                {narrow.map(({ name, cell }) => (
                  <div key={name}>
                    <dt className={`text-xs break-words ${MUTED}`}>{name}</dt>
                    <dd className="break-words">
                      <RecordCell cell={cell} statuses={[]} />
                    </dd>
                  </div>
                ))}
              </dl>
              {kind.holds && item.total > 0 && <Progress item={item} texts={kind.texts} />}
            </section>
          )}
        </div>
      </div>
    </PortalLayout>
  );
}
