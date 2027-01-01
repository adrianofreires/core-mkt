import { useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { Button, IconCheck, Notice, formatDateTime, formatList, t } from '../../../web/ui-kit';
import { PortalLayout, type PortalProps } from '../layouts/PortalLayout';
import { Channels, type Published } from '../portal/Channels';
import { CorrectionDrawer } from '../portal/CorrectionDrawer';
import { labelOf, labelsOf, type Company } from '../portal/company';
import { PORTAL_COMPANY, PORTAL_H1 } from '../portal/look';
import { useFresh } from '../records/fresh';
import { CARD, MUTED } from '../records/look';
import { RecordCell } from '../records/RecordCell';

/** What the agency has of the company. The client confirms it, or asks for a correction that the team checks. */
export default function PortalCompany({ company, channels }: { company: Company; channels: Published | null }) {
  const { user, portal, errors } = usePage<PortalProps & { errors: Record<string, string> }>().props;
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  useFresh(['company', 'channels']);
  const { fields, asked, answer, checked, seen } = company;
  const at = (when: string) => formatDateTime(when, user.timeZone);
  const options = {
    preserveScroll: true,
    preserveState: true,
    onStart: () => setBusy(true),
    onFinish: () => setBusy(false),
  };
  const kept =
    answer?.kept.flatMap((one) => labelsOf([one.name], fields).map((name) => ({ name, why: one.why }))) ?? [];
  const took = labelsOf(answer?.took ?? [], fields);

  return (
    <PortalLayout>
      <div className="mx-auto max-w-3xl space-y-6 text-start">
        <div>
          <h1 className={PORTAL_H1}>{t('core.company.title')}</h1>
          <p className={`mt-2 max-w-[60ch] text-sm ${MUTED}`}>{t('core.company.help')}</p>
        </div>
        {!asking && errors.form && <Notice tone="danger">{errors.form}</Notice>}
        {asked && (
          <section className={`${CARD} flex flex-wrap items-center gap-4 p-5 text-sm`}>
            <div className="min-w-0 flex-1 basis-64 space-y-1">
              <h2 className="font-medium">
                {asked.yours
                  ? t('core.company.you_asked', { count: asked.count })
                  : t('core.company.they_asked', { count: asked.count, name: asked.by || t('core.notices.someone') })}
              </h2>
              <p className={MUTED}>{t('core.company.waits', { when: at(asked.at) })}</p>
              {asked.note && <p className="break-words whitespace-pre-line">{asked.note}</p>}
            </div>
            <Button
              className="max-md:min-h-11"
              disabled={busy || portal.preview}
              onClick={() => router.delete(`${PORTAL_COMPANY}/corrections/${asked.id}`, options)}
            >
              {t('core.company.cancel')}
            </Button>
          </section>
        )}
        {answer && (
          <section className={`${CARD} space-y-2 p-5 text-sm`}>
            <h2 className="font-medium">{t('core.company.answer', { when: at(answer.at) })}</h2>
            {took.length > 0 && <p>{t('core.company.took', { fields: formatList(took) })}</p>}
            {kept.map(({ name, why }) => (
              <p key={name} className="break-words whitespace-pre-line">
                {why ? t('core.company.kept_why', { field: name, why }) : t('core.company.kept', { field: name })}
              </p>
            ))}
            {took.length + kept.length === 0 && <p>{t('core.company.read')}</p>}
          </section>
        )}
        <section className={CARD}>
          <dl className="divide-y divide-[var(--border-subtle)] text-sm">
            {fields.map((field) => (
              <div key={field.name} className="gap-6 px-5 py-3.5 sm:flex">
                <dt className={`break-words sm:w-52 sm:shrink-0 ${MUTED}`}>{labelOf(field)}</dt>
                <dd className="min-w-0 flex-1 break-words">
                  <RecordCell cell={field.cell} statuses={[]} />
                  {field.wanted && (
                    <div className="mt-1.5 rounded-md bg-[var(--surface-subtle)] px-3 py-2">
                      <p className={`text-xs ${MUTED}`}>{t('core.company.wanted')}</p>
                      <RecordCell cell={field.wanted} statuses={[]} />
                    </div>
                  )}
                </dd>
              </div>
            ))}
          </dl>
          {!asked && (
            <div className="flex flex-wrap items-center gap-3 border-t border-[var(--border-subtle)] px-5 py-4">
              <Button className="max-md:min-h-11" disabled={portal.preview} onClick={() => setAsking(true)}>
                {t('core.company.ask')}
              </Button>
              {checked ? (
                <p className="flex items-center gap-1.5 text-[13px]">
                  <IconCheck className="size-4 shrink-0" />
                  {t('core.company.checked', { name: checked.by || t('core.notices.someone'), when: at(checked.at) })}
                </p>
              ) : (
                <Button
                  variant="ghost"
                  className="max-md:min-h-11"
                  disabled={busy || portal.preview}
                  onClick={() => router.post(`${PORTAL_COMPANY}/confirm`, { seen }, options)}
                >
                  <IconCheck />
                  {t('core.company.confirm')}
                </Button>
              )}
            </div>
          )}
        </section>
        {channels && <Channels published={channels} preview={portal.preview} />}
        {portal.preview && <p className={`text-sm ${MUTED}`}>{t('core.company.preview')}</p>}
      </div>
      {asking && <CorrectionDrawer company={company} onClose={() => setAsking(false)} />}
    </PortalLayout>
  );
}
