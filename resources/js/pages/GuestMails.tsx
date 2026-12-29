import { router, usePage } from '@inertiajs/react';
import { Button, IconCheck, Notice, t } from '../../../web/ui-kit';
import { CheckingLink, EntryLayout, useLinkToken } from '../layouts/EntryLayout';
import type { GuestProps } from '../layouts/GuestLayout';
import { MailChoices, type MailChoice } from '../portal/notices';
import { MUTED } from '../records/look';

const PATH = '/g/mails';

interface GuestMailsProps {
  /** The e-mail of the contact with most of it hidden. */
  hint: string;
  /** Missing without a link that works. */
  mails: MailChoice[] | null;
}

/** What the link at the end of an e-mail opens. It asks for no password, and only opening it changes nothing. */
export default function GuestMails({ hint, mails }: GuestMailsProps) {
  const opening = useLinkToken(PATH);
  const { status } = usePage<GuestProps>().props;

  if (opening) {
    return (
      <EntryLayout title={t('core.heard.which')}>
        <CheckingLink />
      </EntryLayout>
    );
  }
  if (!mails) {
    return (
      <EntryLayout title={t('core.heard.dead_title')}>
        <p className="text-sm">{t('core.heard.dead_help')}</p>
      </EntryLayout>
    );
  }

  return (
    <EntryLayout title={t('core.heard.which')}>
      {status && mails.some(({ state }) => state === 'on') && <Notice tone="positive">{status}</Notice>}
      <p className={`text-sm break-words ${MUTED}`}>{t('core.heard.which_help', { email: hint })}</p>
      <MailChoices choices={mails} path={PATH} />
      <div className="border-t border-[var(--border-subtle)] pt-4">
        {mails.some(({ state }) => state === 'on') ? (
          <Button
            className="min-h-11"
            onClick={() => router.put(PATH, { kind: '', on: false }, { preserveScroll: true, preserveState: true })}
          >
            {t('core.heard.stop_all')}
          </Button>
        ) : (
          <p className="flex items-center gap-2 text-sm">
            <IconCheck className="size-4 shrink-0" />
            {t('core.heard.stopped')}
          </p>
        )}
      </div>
    </EntryLayout>
  );
}
