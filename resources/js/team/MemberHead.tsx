import { usePage } from '@inertiajs/react';
import { formatDate, t } from '../../../web/ui-kit';
import { Face, Reach } from '../clients/parts';
import { moment } from '../components/ClientHistory';
import type { SharedProps } from '../layouts/AgencyLayout';
import { CARD, MUTED } from '../records/look';
import type { Member } from './types';

/** Who the person is, above every tab. */
export function MemberHead({ member }: { member: Member }) {
  const { timeZone } = usePage<SharedProps>().props.user;
  const since = new Intl.DateTimeFormat('en-CA', { timeZone }).format(new Date(member.joinedAt));
  const facts = [
    [t('core.invitations.role'), member.role],
    [t('core.member.seen'), member.seenAt ? moment(member.seenAt, timeZone) : t('core.member.never')],
    [t('core.member.since'), formatDate(since)],
  ];

  return (
    <section
      aria-label={t('core.member.summary')}
      className={`${CARD} flex flex-wrap items-center gap-x-8 gap-y-3 px-5 py-4`}
    >
      <div className="flex min-w-0 items-center gap-4">
        <Face name={member.name} image={member.photo} big />
        <div className="min-w-0 text-[13px]">
          <p className="flex flex-wrap items-center gap-2 text-sm">
            <bdi className="font-medium break-words">{member.jobTitle || member.role}</bdi>
            {member.suspended && (
              <span className="rounded border border-[var(--border-strong)] px-1.5 py-0.5 text-xs">
                {t('core.member.is_inactive')}
              </span>
            )}
          </p>
          <Reach email={member.email} phone={member.phone} />
        </div>
      </div>
      <dl className="flex flex-wrap gap-x-8 gap-y-2 text-[13px] md:ms-auto">
        {facts.map(([name, value]) => (
          <div key={name}>
            <dt className={`text-xs ${MUTED}`}>{name}</dt>
            <dd className="tabular-nums">
              <bdi>{value}</bdi>
            </dd>
          </div>
        ))}
      </dl>
    </section>
  );
}
