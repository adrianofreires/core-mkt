import { usePage } from '@inertiajs/react';
import { formatMoney, formatNumber, t } from '../../../web/ui-kit';
import { ANCHOR, Facts, Mail, Phone } from '../clients/parts';
import type { SharedProps } from '../layouts/AgencyLayout';
import { CustomCard } from '../records/CustomCard';
import { CARD, H2, MUTED } from '../records/look';
import type { CustomValue } from '../records/types';
import type { Member, Terms } from './types';

interface MemberProfileProps {
  member: Member;
  terms: Terms;
  custom: CustomValue[];
}

/** The first tab: who the person is. */
export function MemberProfile({ member, terms, custom }: MemberProfileProps) {
  const { agency } = usePage<SharedProps>().props;

  return (
    <>
      <section className={`${CARD} space-y-4 p-5`}>
        <h2 className={H2}>{t('core.member.contact')}</h2>
        <Facts
          rows={[
            [t('core.clients.email'), <Mail key="mail" to={member.email} />],
            [t('core.clients.phone'), member.phone && <Phone number={member.phone} />],
            [t('core.member.job_title'), member.jobTitle && <bdi>{member.jobTitle}</bdi>],
            [
              t('core.member.links'),
              member.links.length > 0 && (
                <ul>
                  {member.links.map((link) => (
                    <li key={link}>
                      <a href={link} target="_blank" rel="noreferrer" className={`${ANCHOR} break-all`}>
                        <bdi>{link.replace(/^https?:\/\//, '').replace(/\/$/, '')}</bdi>
                      </a>
                    </li>
                  ))}
                </ul>
              ),
            ],
          ]}
        />
      </section>
      <section className={`${CARD} space-y-4 p-5`}>
        <h2 className={H2}>{t('core.member.terms')}</h2>
        <Facts
          rows={[
            [t('core.team.week'), t('core.hours.per_week', { hours: formatNumber(terms.week / 60) })],
            ...(terms.rate === undefined
              ? []
              : ([[t('core.hours.rate'), terms.rate > 0 && formatMoney(terms.rate, agency.currency)]] as [
                  string,
                  string | false,
                ][])),
          ]}
        />
      </section>
      {custom.length > 0 && (
        <div className="space-y-1.5">
          <CustomCard values={custom} />
          <p className={`px-5 text-xs ${MUTED}`}>{t('core.member.fields_seen_by')}</p>
        </div>
      )}
      <section className={`${CARD} space-y-2 p-5`}>
        <h2 className={H2}>{t('core.member.signature')}</h2>
        {member.signature ? (
          <p className="text-sm break-words whitespace-pre-line">
            <bdi>{member.signature}</bdi>
          </p>
        ) : (
          <p className={`text-sm ${MUTED}`}>{t('core.member.no_signature')}</p>
        )}
      </section>
    </>
  );
}
