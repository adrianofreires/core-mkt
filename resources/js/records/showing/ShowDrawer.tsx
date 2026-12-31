import { useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { Button, CheckboxField, Drawer, Notice, moduleText, t } from '../../../../web/ui-kit';
import { MUTED } from '../look';
import { itemsOf, type Desk } from './types';

interface ShowDrawerProps {
  desk: Desk;
  texts: string;
  address: string;
  onClose: () => void;
}

/** Shows a document to its client, or takes it back. It has amounts, so the names of who will read them come first. */
export function ShowDrawer({ desk, texts, address, onClose }: ShowDrawerProps) {
  const { errors } = usePage<{ errors: Record<string, string> }>().props;
  const { marked, readers, clientName } = desk;
  const [mail, setMail] = useState(true);
  const [busy, setBusy] = useState(false);
  const text = (name: string, values?: Record<string, string>) => moduleText(`${texts}${name}`, values);
  const save = () =>
    router.post(
      `${address}/actions/${marked ? 'portal_hide' : 'portal_show'}`,
      { values: { mail: [mail ? '1' : ''] } },
      {
        preserveScroll: true,
        preserveState: true,
        onStart: () => setBusy(true),
        onSuccess: onClose,
        onFinish: () => setBusy(false),
      },
    );
  const wrong = Object.values(errors ?? {})[0];
  const list = (title: string, name: string) => (
    <div>
      <h3 className="font-medium">{title}</h3>
      <ul className={`mt-1.5 list-disc space-y-1 ps-5 ${MUTED}`}>
        {itemsOf(text(name)).map((item) => (
          <li key={item}>{item}</li>
        ))}
      </ul>
    </div>
  );

  return (
    <Drawer
      title={text(marked ? 'portal_hide' : 'portal_ask')}
      onClose={onClose}
      footer={
        <>
          <Button variant="primary" disabled={busy} onClick={save}>
            {marked ? text('portal_hide') : t('core.showing.show')}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
        </>
      }
    >
      <div className="space-y-5 text-sm">
        {wrong && <Notice tone="danger">{wrong}</Notice>}
        {marked ? (
          <p>{text('portal_hide_help')}</p>
        ) : (
          <>
            {readers && readers.length > 0 && (
              <div>
                <p>{text('portal_who', { client: clientName ?? '' })}</p>
                <ul className="mt-2 list-disc space-y-1 ps-5">
                  {readers.map(({ contact, name }) => (
                    <li key={contact} className="break-words">
                      <bdi>{name}</bdi>
                    </li>
                  ))}
                </ul>
              </div>
            )}
            {readers?.length === 0 && <Notice tone="warning">{text('portal_nobody')}</Notice>}
            {!readers && <p>{t('core.showing.will_see')}</p>}
            {list(t('core.showing.sees'), 'portal_sees')}
            {list(t('core.showing.keeps'), 'portal_keeps')}
            <CheckboxField
              label={text('portal_mail')}
              hint={text('portal_mail_help')}
              checked={mail}
              onChange={(event) => setMail(event.target.checked)}
            />
          </>
        )}
      </div>
    </Drawer>
  );
}
