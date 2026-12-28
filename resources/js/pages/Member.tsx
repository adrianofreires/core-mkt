import { Link, usePage } from '@inertiajs/react';
import { Notice, moduleText, t } from '../../../web/ui-kit';
import { ClientTabs } from '../clients/ClientTabs';
import { ANCHOR } from '../clients/parts';
import type { DataScope } from '../components/DataScopeField';
import { useIdentityCheck } from '../components/IdentityCheck';
import { PrivateNotes, type Note } from '../components/PrivateNotes';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';
import { useFresh } from '../records/fresh';
import { H2, LINK, MUTED } from '../records/look';
import { RecordListing } from '../records/RecordListing';
import type { CustomValue, List, Listing } from '../records/types';
import { Access } from '../team/Access';
import { MemberHead } from '../team/MemberHead';
import { MemberProfile } from '../team/MemberProfile';
import { Month, type MonthOf } from '../team/Month';
import type { Allowed, Choice, Member, MemberTab, Terms } from '../team/types';

interface MemberProps {
  member: Member;
  tabs: MemberTab[];
  tab: string;

  /** Passwords of clients that the person knows and may no longer see. Without a path, whoever looks may not change them. */
  exposed?: { count: number; path?: string };

  // Each tab brings only what it shows.
  profile?: Terms;
  custom?: CustomValue[];
  roles?: Choice[];
  dataScopes?: DataScope[];
  allows?: Record<string, Allowed[]>;
  canDuplicate?: boolean;
  month?: MonthOf;
  /** The records of a module. */
  children?: Listing & { list: List };
  notes?: Note[];
}

/** Someone of the team. Above, who they are. Below, one tab at a time, each with an address. */
export default function MemberPage(props: MemberProps) {
  const { member, tabs, tab, children } = props;
  const { errors, status } = usePage<SharedProps & { errors: { form?: string } }>().props;
  const { attempt, dialog } = useIdentityCheck();
  useFresh(['member', 'tabs', 'exposed', 'children', 'month'], children?.module ?? 'core');
  const path = `/app/team/${member.id}`;

  return (
    <AgencyLayout
      title={member.name}
      actions={
        (member.self || member.manageable) && (
          <Link href={`${path}/edit`} className={LINK}>
            {t('core.clients.edit_action')}
          </Link>
        )
      }
    >
      <div className="space-y-5">
        <Link href="/app/team" className={`block w-fit text-sm underline ${MUTED}`}>
          {t('core.team.back')}
        </Link>
        {dialog}
        {errors.form && <Notice tone="danger">{errors.form}</Notice>}
        {status && !errors.form && <Notice tone="positive">{status}</Notice>}
        {props.exposed && (
          <Notice tone="warning">
            {t('core.member.exposed', { name: member.name, count: props.exposed.count })}{' '}
            {props.exposed.path && (
              <Link href={props.exposed.path} className={ANCHOR}>
                {t('core.member.see_exposed')}
              </Link>
            )}
          </Notice>
        )}
        <MemberHead member={member} />
        <div className="grid gap-5 lg:grid-cols-[12.5rem_minmax(0,1fr)] lg:gap-8">
          <ClientTabs tabs={tabs} current={tab} path={path} label={t('core.member.parts')} />
          <div className={`min-w-0 space-y-5 ${children ? '' : 'max-w-4xl'}`}>
            {props.profile && <MemberProfile member={member} terms={props.profile} custom={props.custom ?? []} />}
            {props.roles && (
              <Access
                member={member}
                roles={props.roles}
                dataScopes={props.dataScopes ?? []}
                allows={props.allows ?? {}}
                canDuplicate={!!props.canDuplicate}
                attempt={attempt}
              />
            )}
            {children && (
              <>
                <h2 className={`text-start ${H2}`}>{moduleText(`${children.texts}title`)}</h2>
                <RecordListing key={`${tab}/${children.list.tab}`} {...children} />
                <p className={`text-start text-xs ${MUTED}`}>{t('core.member.only_what_you_see')}</p>
              </>
            )}
            {props.month && <Month month={props.month} member={member.id} path={path} />}
            {props.notes && (
              <PrivateNotes
                notes={props.notes}
                path={path}
                help={member.self ? t('core.client.my_notes_help') : t('core.member.notes_help', { name: member.name })}
              />
            )}
          </div>
        </div>
      </div>
    </AgencyLayout>
  );
}
