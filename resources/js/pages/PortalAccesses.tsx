import { useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { Button, IconLock, IconMore, Menu, Notice, t } from '../../../web/ui-kit';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { useIdentityCheck } from '../components/IdentityCheck';
import { PortalLayout, type PortalProps } from '../layouts/PortalLayout';
import {
  Asks,
  ChangeDrawer,
  Protect,
  SendDrawer,
  Which,
  sentBy,
  type OutAccess,
  type OutForm,
} from '../portal/accesses';
import { PORTAL_ACCESSES, PORTAL_H1 } from '../portal/look';
import { useFresh } from '../records/fresh';
import { CARD, H2, MUTED } from '../records/look';
import { RecordCell } from '../records/RecordCell';

type Doing = { what: 'protect' | 'new' } | { what: 'send' | 'change' | 'erase' | 'uninvite'; access: OutAccess };

/** The accounts that the agency enters. The client writes passwords here, and nobody reads one back. */
export default function PortalAccesses({ accesses, form }: { accesses: OutAccess[]; form: OutForm }) {
  const { props, url } = usePage<PortalProps & { errors: Record<string, string> }>();
  const { user, portal, errors } = props;
  const [doing, setDoing] = useState<Doing | undefined>(() => {
    // The first page and the notices lead straight to the form.
    const access = accesses.find(({ id }) => id === new URLSearchParams(url.split('?')[1]).get('open'));
    if (!access?.ask || portal.preview) return undefined;

    return user.hasSecondFactor ? { what: access.ask.what, access } : { what: 'protect' };
  });
  const { attempt, dialog } = useIdentityCheck();
  useFresh(['accesses', 'form']);
  const close = () => setDoing(undefined);
  const start = (next: Doing) => setDoing(user.hasSecondFactor ? next : { what: 'protect' });
  const asked = accesses.filter(({ ask }) => ask);
  const kept = accesses.filter((access) => access.kept);
  const remove = (access: OutAccess, what: string) =>
    attempt((onError) =>
      router.delete(`${PORTAL_ACCESSES}/${access.id}/${what}`, { preserveScroll: true, preserveState: true, onError }),
    );

  return (
    <PortalLayout>
      <div className="space-y-8 text-start">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div>
            <h1 className={PORTAL_H1}>{t('core.portal_accesses.title')}</h1>
            <p className={`mt-2 max-w-[66ch] text-sm ${MUTED}`}>{t('core.portal_accesses.help')}</p>
          </div>
          <Button
            variant="primary"
            className="max-md:min-h-11"
            disabled={portal.preview}
            onClick={() => start({ what: 'new' })}
          >
            {t('core.portal_accesses.send')}
          </Button>
        </div>
        {!doing && (errors.form || errors.second_factor) && (
          <Notice tone="danger">{errors.form ?? errors.second_factor}</Notice>
        )}
        {portal.preview && <p className={`text-sm ${MUTED}`}>{t('core.portal_accesses.preview')}</p>}
        {asked.length > 0 && (
          <section className="space-y-3">
            <h2 className={H2}>{t('core.portal_accesses.asked')}</h2>
            <Asks
              list={asked}
              action={(access, label) => (
                <Button
                  className="max-md:min-h-11 max-sm:w-full"
                  disabled={portal.preview}
                  onClick={() => start({ what: access.ask!.what, access })}
                >
                  {label}
                </Button>
              )}
            />
          </section>
        )}
        <section className="space-y-3">
          <h2 className={H2}>{t('core.portal_accesses.has')}</h2>
          {kept.length > 0 ? (
            <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
              {kept.map((access) => (
                <li key={access.id} className="flex items-start gap-3 py-4 ps-5 pe-3">
                  <div className="min-w-0 flex-1 text-sm">
                    <h3 className="font-medium break-words">
                      <bdi>{access.name}</bdi>
                    </h3>
                    <Which access={access} />
                    <p className="mt-1.5 text-[13px] tabular-nums">{sentBy(access, user.timeZone)}</p>
                    {access.custom.length > 0 && (
                      <dl className="mt-1.5 space-y-1 text-[13px]">
                        {access.custom.map(({ name, cell }) => (
                          <div key={name} className="flex flex-wrap gap-x-2">
                            <dt className={MUTED}>{name}</dt>
                            <dd className="min-w-0 break-words">
                              <RecordCell cell={cell} statuses={[]} />
                            </dd>
                          </div>
                        ))}
                      </dl>
                    )}
                  </div>
                  {!portal.preview && (
                    <Menu
                      label={t('core.access.options', { name: access.name })}
                      icon={<IconMore />}
                      choices={
                        access.way === 'password'
                          ? [
                              {
                                id: 'change',
                                label: t('core.portal_accesses.change'),
                                onSelect: () => start({ what: 'change', access }),
                              },
                              {
                                id: 'erase',
                                label: t('core.portal_accesses.erase'),
                                onSelect: () => start({ what: 'erase', access }),
                              },
                            ]
                          : [
                              {
                                id: 'uninvite',
                                label: t('core.portal_accesses.uninvite'),
                                onSelect: () => start({ what: 'uninvite', access }),
                              },
                            ]
                      }
                    />
                  )}
                </li>
              ))}
            </ul>
          ) : (
            <p className={`${CARD} p-5 text-sm ${MUTED}`}>{t('core.portal_accesses.none')}</p>
          )}
        </section>
        <section className={`${CARD} flex gap-3 p-5 text-sm`}>
          <IconLock className="mt-0.5 size-4 shrink-0" />
          <div className="space-y-1.5">
            <h2 className="font-medium">{t('core.portal_accesses.who')}</h2>
            <p>{t('core.portal_accesses.who_team')}</p>
            <p>{t('core.portal_accesses.who_portal')}</p>
          </div>
        </section>
      </div>
      {doing?.what === 'protect' && <Protect attempt={attempt} onClose={close} />}
      {doing?.what === 'new' && <SendDrawer form={form} attempt={attempt} onClose={close} />}
      {doing?.what === 'send' && (
        <SendDrawer key={doing.access.id} access={doing.access} form={form} attempt={attempt} onClose={close} />
      )}
      {doing?.what === 'change' && <ChangeDrawer access={doing.access} attempt={attempt} onClose={close} />}
      {doing?.what === 'erase' && (
        <ConfirmDialog
          title={t('core.portal_accesses.erase_question', { name: doing.access.name })}
          confirmLabel={t('core.portal_accesses.erase_action')}
          onConfirm={() => remove(doing.access, 'password')}
          onClose={close}
        >
          <p className="text-start text-sm">{t('core.portal_accesses.erase_help')}</p>
          <p className="text-start text-sm">{t('core.portal_accesses.erase_there')}</p>
        </ConfirmDialog>
      )}
      {doing?.what === 'uninvite' && (
        <ConfirmDialog
          title={t('core.portal_accesses.uninvite_question', { name: doing.access.name })}
          confirmLabel={t('core.portal_accesses.uninvite')}
          onConfirm={() => remove(doing.access, 'invitation')}
          onClose={close}
        >
          <p className="text-start text-sm">{t('core.portal_accesses.uninvite_help')}</p>
        </ConfirmDialog>
      )}
      {dialog}
    </PortalLayout>
  );
}
