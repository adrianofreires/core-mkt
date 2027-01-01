import { useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, IconMore, Menu, t } from '../../../web/ui-kit';
import { ChannelDrawer } from '../clients/ChannelDrawer';
import { ChannelRow } from '../clients/ChannelRow';
import type { Channel, Network } from '../clients/channels';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { CARD, H2, MUTED } from '../records/look';
import type { Field } from '../records/types';
import { PORTAL_COMPANY } from './look';

/** What a contact sees and writes: channels.Page. */
export interface Published {
  channels: Channel[];
  /** The contact may write them, and then the rest is there. */
  fills: boolean;
  networks: Network[];
  /** The fields of each channel by its ID, and those of a new one without any. */
  custom: Record<string, Field[]>;
}

const PATH = `${PORTAL_COMPANY}/channels`;

/** Where the company publishes. What a contact writes is there at once, and the team hears of it. */
export function Channels({ published, preview }: { published: Published; preview: boolean }) {
  const { channels, fills, networks, custom } = published;
  const [editing, setEditing] = useState<{ channel: Channel | null }>();
  const [leaving, setLeaving] = useState<Channel>();

  return (
    <section aria-labelledby="channels" className={CARD}>
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--border-subtle)] px-5 py-4">
        <div className="min-w-0">
          <h2 id="channels" className={H2}>
            {t('core.channel.tab')}
          </h2>
          <p className={`text-[13px] ${MUTED}`}>{t(fills ? 'core.channel.portal_fill' : 'core.channel.portal_help')}</p>
        </div>
        {fills && (
          <Button className="max-md:min-h-11" disabled={preview} onClick={() => setEditing({ channel: null })}>
            {t('core.channel.create')}
          </Button>
        )}
      </div>
      {channels.length === 0 ? (
        <p className={`px-5 py-6 text-sm ${MUTED}`}>{t('core.channel.none')}</p>
      ) : (
        <ul className="divide-y divide-[var(--border-subtle)]">
          {channels.map((channel) => (
            <ChannelRow
              key={channel.id}
              channel={channel}
              menu={
                fills &&
                !preview && (
                  <Menu
                    label={t('core.channel.options', { name: channel.name })}
                    icon={<IconMore />}
                    choices={[
                      { id: 'edit', label: t('core.clients.edit_action'), onSelect: () => setEditing({ channel }) },
                      ...(channel.fromClient
                        ? [{ id: 'delete', label: t('core.channel.delete'), onSelect: () => setLeaving(channel) }]
                        : []),
                    ]}
                  />
                )
              }
            />
          ))}
        </ul>
      )}
      {editing && (
        <ChannelDrawer
          key={editing.channel?.id ?? 'new'}
          editing={{ ...editing, networks, custom: custom[editing.channel?.id ?? ''] ?? [] }}
          path={PATH}
          onSaved={() => setEditing(undefined)}
          onClose={() => setEditing(undefined)}
        />
      )}
      {leaving && (
        <ConfirmDialog
          title={t('core.channel.delete_question', { name: leaving.name })}
          confirmLabel={t('core.channel.delete')}
          onConfirm={() => router.delete(`${PATH}/${leaving.id}`, { preserveScroll: true, preserveState: true })}
          onClose={() => setLeaving(undefined)}
        >
          <p className="text-sm">{t('core.channel.delete_portal')}</p>
        </ConfirmDialog>
      )}
    </section>
  );
}
