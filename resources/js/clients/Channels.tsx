import { useState } from 'react';
import { Link, router } from '@inertiajs/react';
import { IconMore, Menu, Switch, t } from '../../../web/ui-kit';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { CARD, H2, LINK, MUTED, PRIMARY_LINK } from '../records/look';
import { Seen } from '../records/showing/Seen';
import { ChannelDrawer } from './ChannelDrawer';
import { ChannelRow } from './ChannelRow';
import type { Channel, ChannelsOut, EditingChannel } from './channels';
import { ANCHOR } from './parts';
import { preview } from './PortalAccess';

interface ChannelsProps {
  channels: Channel[];
  /** Missing while the server keeps the portal closed. */
  out?: ChannelsOut;
  /** The form that is open, by its own address. */
  editing?: EditingChannel;
  /** The ID of the client. */
  client: string;
  path: string;
  canEdit: boolean;
}

/** Where a client publishes, such as its Instagram. */
export function Channels({ channels, out, editing, client, path, canEdit }: ChannelsProps) {
  const here = `${path}/channels`;
  const [leaving, setLeaving] = useState<Channel>();
  const [busy, setBusy] = useState(false);
  const stay = { preserveScroll: true, preserveState: true };
  const go = (address: string) => router.visit(address, stay);
  const create = (look: string) => (
    <Link href={`${here}/new`} preserveState preserveScroll className={look}>
      {t('core.channel.create')}
    </Link>
  );

  return (
    <>
      <section aria-labelledby="channels" className={CARD}>
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--border-subtle)] py-3 ps-5 pe-3 text-start">
          <div className="min-w-0">
            <h2 id="channels" className={H2}>
              {t('core.channel.tab')}
            </h2>
            <p className={`text-[13px] ${MUTED}`}>{t('core.channel.help')}</p>
          </div>
          {canEdit && channels.length > 0 && create(LINK)}
        </div>
        {channels.length === 0 ? (
          <div className="space-y-4 px-5 py-10 text-center">
            <p className="text-sm font-medium">{t('core.channel.none')}</p>
            {canEdit && (
              <>
                <p className={`mx-auto max-w-[48ch] text-sm ${MUTED}`}>{t('core.channel.none_help')}</p>
                <p>{create(PRIMARY_LINK)}</p>
              </>
            )}
          </div>
        ) : (
          <ul className="divide-y divide-[var(--border-subtle)]">
            {channels.map((channel) => (
              <ChannelRow
                key={channel.id}
                channel={channel}
                mark={out && channel.inPortal && <Seen />}
                menu={
                  canEdit && (
                    <Menu
                      label={t('core.channel.options', { name: channel.name })}
                      icon={<IconMore />}
                      choices={[
                        {
                          id: 'edit',
                          label: t('core.clients.edit_action'),
                          onSelect: () => go(`${here}/${channel.id}`),
                        },
                        ...(out
                          ? [
                              {
                                id: 'portal',
                                label: t(channel.inPortal ? 'core.access.hide_portal' : 'core.access.show'),
                                onSelect: () =>
                                  router.put(`${here}/${channel.id}/portal`, { on: !channel.inPortal }, stay),
                              },
                            ]
                          : []),
                        { id: 'delete', label: t('core.channel.delete'), onSelect: () => setLeaving(channel) },
                      ]}
                    />
                  )
                }
              />
            ))}
          </ul>
        )}
      </section>
      {out && canEdit && (
        <section aria-labelledby="channels-portal" className={`${CARD} px-5 py-4 text-start`}>
          <h2 id="channels-portal" className={H2}>
            {t('core.showing.title')}
          </h2>
          <div className="mt-2 flex items-center justify-between gap-4">
            <div className="min-w-0">
              <p className="text-sm">{t('core.channel.filling')}</p>
              <p className={`text-[13px] ${MUTED}`}>{t('core.channel.filling_help')}</p>
            </div>
            <Switch
              on={out.fills}
              label={t('core.channel.filling')}
              disabled={busy}
              onChange={(on) =>
                router.put(
                  `${path}/channel-filling`,
                  { on },
                  { ...stay, onStart: () => setBusy(true), onFinish: () => setBusy(false) },
                )
              }
            />
          </div>
          {!out.open && (
            <p className={`mt-3 border-t border-[var(--border-subtle)] pt-3 text-[13px] ${MUTED}`}>
              {t('core.channel.area_off')}{' '}
              {out.settings && (
                <Link href="/app/settings/portal" className={ANCHOR}>
                  {t('core.channel.area_open')}
                </Link>
              )}
            </p>
          )}
        </section>
      )}
      {out?.previews && (
        <p className="text-start text-sm">
          <button type="button" className={ANCHOR} onClick={() => preview(client, '', '/portal/company')}>
            {t('core.portal.preview')}
          </button>
        </p>
      )}
      {editing && canEdit && (
        <ChannelDrawer
          key={editing.channel?.id ?? 'new'}
          editing={editing}
          path={here}
          team={{ shows: !!out }}
          onClose={() => go(here)}
        />
      )}
      {leaving && (
        <ConfirmDialog
          title={t('core.channel.delete_question', { name: leaving.name })}
          confirmLabel={t('core.channel.delete')}
          onConfirm={() => router.delete(`${here}/${leaving.id}`, { preserveScroll: true })}
          onClose={() => setLeaving(undefined)}
        >
          <p className="text-sm">{t('core.channel.delete_help')}</p>
        </ConfirmDialog>
      )}
    </>
  );
}
