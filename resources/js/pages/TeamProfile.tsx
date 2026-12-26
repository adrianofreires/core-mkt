import { useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import { Avatar, TextField, t } from '../../../web/ui-kit';
import { clock, currencyWords, readMoney, writeMoney } from '../hours/time';
import { MAX_RATE, PastQuestion } from '../hours/ValueDialog';
import type { SharedProps } from '../layouts/AgencyLayout';
import { LINK, MUTED } from '../records/look';
import { Row, Rows, SaveBar } from '../settings/parts';
import { SettingsLayout, useDraft } from '../settings/SectionLayout';
import type { Member } from './Team';

const MAX_WEEK = 80;

interface TeamProfileProps {
  member: Member;
  profile: {
    /** In minutes. */
    week: number;
    /** Absent for whoever does not see values. */
    rate?: number;
    /** The billable time that follows the value of the person, and how much of it has none yet. */
    logged: number;
    blank: number;
  };
}

/** Someone of the team: their access, their week, and what the agency charges for their hour. */
export default function TeamProfile({ member, profile }: TeamProfileProps) {
  const { agency, errors } = usePage<SharedProps & { errors: Record<string, string> }>().props;
  const { rate, logged } = profile;
  const rich = rate !== undefined;
  const draft = useDraft({ week: String(profile.week / 60), rate: writeMoney(rate ?? 0, agency.currency) });
  // Time that never had a value takes the first one. After that, the past stays as it is.
  const [chosen, setChosen] = useState<boolean>();
  const past = chosen ?? !rate;
  const [busy, setBusy] = useState(false);

  const { value } = draft;
  const week = Number(value.week.replace(',', '.'));
  const weekFits = value.week.trim() !== '' && week >= 0 && week <= MAX_WEEK;
  const typed = readMoney(value.rate, agency.currency);
  const rateFits = typed !== undefined && typed <= MAX_RATE;
  const asks = rich && rateFits && typed !== rate && logged > 0;

  const save = () => {
    setBusy(true);
    router.put(
      `/app/team/${member.id}/hours`,
      { week: Math.round(week * 60), ...(rich && { rate: typed ?? 0 }), past: asks && past },
      { preserveScroll: true, onSuccess: () => setChosen(undefined), onFinish: () => setBusy(false) },
    );
  };

  return (
    <SettingsLayout title={member.name}>
      <Link href="/app/team" className={`block text-start text-sm underline underline-offset-4 ${MUTED}`}>
        {t('core.team.back')}
      </Link>
      <Rows>
        <Row title={t('core.team.access_short')} about={t('core.team.access_help')}>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex min-w-0 items-center gap-3">
              <Avatar name={member.name} />
              <div className="min-w-0 text-sm">
                <bdi className="block break-all">{member.email}</bdi>
                <p className={`text-xs ${MUTED}`}>
                  <bdi>{member.role}</bdi>
                  {' · '}
                  {t(`core.data_scope.${member.dataScope}`)}
                </p>
                {member.suspended && (
                  <p className="text-xs font-medium text-[var(--status-warning)]">{t('core.team.suspended')}</p>
                )}
              </div>
            </div>
            {member.manageable && (
              <Link
                href={`/app/team/${member.id}/access`}
                aria-label={t('core.team.change_named', { name: member.name })}
                className={LINK}
              >
                {t('core.team.change')}
              </Link>
            )}
          </div>
        </Row>
        <Row title={t('core.team.week')} about={t('core.team.week_help')}>
          <TextField
            label={t('core.team.week_hours')}
            inputMode="decimal"
            autoComplete="off"
            className="max-w-32"
            value={value.week}
            error={weekFits ? errors.week : t('core.hours.week_invalid', { max: MAX_WEEK })}
            onChange={(event) => draft.set({ week: event.target.value })}
          />
        </Row>
        {rich && (
          <Row title={t('core.hours.rate')} about={t('core.team.rate_help')}>
            <TextField
              label={t('core.hours.rate_in', { currency: currencyWords(agency.currency) })}
              inputMode="decimal"
              dir="ltr"
              autoComplete="off"
              className="max-w-40"
              value={value.rate}
              error={rateFits ? errors.rate : t('core.hours.rate_invalid')}
              hint={t('core.team.rate_hint')}
              onChange={(event) => draft.set({ rate: event.target.value })}
            />
            {asks && (
              <PastQuestion
                time={clock(logged)}
                person={member.name}
                value={past}
                onChange={setChosen}
                change={rate ? t('core.hours.past_change') : t('core.hours.past_first')}
              />
            )}
          </Row>
        )}
      </Rows>
      <SaveBar
        dirty={draft.dirty}
        ready={weekFits && rateFits}
        busy={busy}
        onSave={save}
        onCancel={() => {
          draft.reset();
          setChosen(undefined);
        }}
      />
    </SettingsLayout>
  );
}
