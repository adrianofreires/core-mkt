import { useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, moduleText, t, type Service } from '../../../web/ui-kit';
import { SERVICES, ServiceDrawer } from '../deal/ServiceDrawer';
import { usual } from '../deal/ServicePicker';
import { ServicesImport } from '../deal/ServicesImport';
import { CARD, MUTED } from '../records/look';
import { SettingsLayout } from '../settings/SectionLayout';

type Item = Service & { removed: boolean };

interface SettingsServicesProps {
  services: Item[];
  /** How many records have each one: modules.ServicesUse. */
  uses: { text: string; counts: Record<string, number> }[];
  max: number;
  templates: { value: string; text?: string }[];
}

/** What the agency sells, to use again in each contract. */
export default function SettingsServices({ services, uses, max, templates }: SettingsServicesProps) {
  const [editing, setEditing] = useState<Item | 'new' | null>(null);
  const [importing, setImporting] = useState(false);
  const here = services.filter((one) => !one.removed);
  const removed = services.filter((one) => one.removed);
  const add = <Button onClick={() => setEditing('new')}>{t('core.services.new')}</Button>;

  return (
    <SettingsLayout
      help={t('core.services.help')}
      action={
        services.length < max && (
          <div className="flex flex-wrap gap-2">
            <Button variant="ghost" onClick={() => setImporting(true)}>
              {t('core.services.import')}
            </Button>
            {add}
          </div>
        )
      }
    >
      {here.length === 0 ? (
        <p className={`text-sm ${MUTED}`}>{t('core.services.none')}</p>
      ) : (
        <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
          {here.map((one) => (
            <li key={one.id}>
              <button
                type="button"
                onClick={() => setEditing(one)}
                className="flex w-full flex-wrap items-start justify-between gap-x-6 gap-y-1 px-5 py-4 text-start text-sm hover:bg-[var(--surface-subtle)]"
              >
                <span className="min-w-0 flex-1 basis-56 space-y-0.5">
                  <bdi className="block font-medium break-words">{one.name}</bdi>
                  {one.includes && <span className={`line-clamp-1 text-xs ${MUTED}`}>{one.includes}</span>}
                  <span className={`block text-xs ${MUTED}`}>
                    {[
                      t(`core.deal.bill_${one.bill}`),
                      one.money === 'others' && t('core.deal.others'),
                      ...uses.map(({ text, counts }) => moduleText(text, { count: counts[one.id] ?? 0 })),
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                  </span>
                </span>
                <span className="shrink-0 tabular-nums">{usual(one).map((text) => (
                    <span key={text} className="block text-end">
                      {text}
                    </span>
                  ))}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
      {removed.length > 0 && (
        <section className="space-y-2 text-start">
          <h3 className="text-sm font-medium">{t('core.services.out')}</h3>
          <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
            {removed.map((one) => (
              <li key={one.id} className="flex min-h-14 items-center gap-3 py-2 ps-5 pe-3 text-sm">
                <bdi className={`min-w-0 flex-1 break-words ${MUTED}`}>{one.name}</bdi>
                <Button
                  variant="ghost"
                  aria-label={t('core.services.restore_named', { name: one.name })}
                  onClick={() => router.post(`${SERVICES}/${one.id}/restore`, {}, { preserveScroll: true })}
                >
                  {t('core.services.restore')}
                </Button>
              </li>
            ))}
          </ul>
        </section>
      )}
      {editing && (
        <ServiceDrawer
          service={editing === 'new' ? undefined : editing}
          templates={templates}
          onClose={() => setEditing(null)}
        />
      )}
      {importing && <ServicesImport max={max} onClose={() => setImporting(false)} />}
    </SettingsLayout>
  );
}
