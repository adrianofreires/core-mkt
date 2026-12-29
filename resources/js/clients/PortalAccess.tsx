import { useState, type ReactNode } from 'react';
import { router, useForm } from '@inertiajs/react';
import {
  Button,
  CheckboxField,
  Dialog,
  Notice,
  TextAreaField,
  TextField,
  formatList,
  t,
  type MenuChoice,
} from '../../../web/ui-kit';
import type { useIdentityCheck } from '../components/IdentityCheck';
import { FormDrawer } from '../records/FormDrawer';
import { H2, MUTED } from '../records/look';
import type { ClientPortal, PortalAccess } from './portal';
import type { Contact } from './types';

type Attempt = ReturnType<typeof useIdentityCheck>['attempt'];
type Doing = { what: 'invite' | 'areas' | 'suspend' | 'factor'; contact: Contact };

const KEEP = { preserveScroll: true, preserveState: true };

/** Sees the portal of a client as one of its contacts, or as someone with every area. */
export const preview = (client: string, contact = '', path = '') =>
  router.post(`/app/clients/${client}/preview`, { contact, path }, { preserveScroll: true });

/** What the team does with the access of each contact, and the forms that it opens. */
export function usePortal(client: string, portal: ClientPortal | null | undefined, attempt: Attempt) {
  const [doing, setDoing] = useState<Doing>();
  const at = (contact: Contact) => `/app/clients/${client}/contacts/${contact.id}/portal`;
  const close = () => setDoing(undefined);
  const access = doing && portal?.accesses[doing.contact.id];

  const choices = (contact: Contact): MenuChoice[] => {
    const own = portal?.accesses[contact.id];
    if (!portal || !own || own.status === 'none') return [];
    const path = at(contact);
    const open = own.status === 'invited' || own.status === 'expired';
    const choice = (id: string, label: string, onSelect: () => void) => ({ id, label, onSelect });

    return [
      ...(portal.previews && own.status !== 'suspended' && own.status !== 'expired'
        ? [
            choice('see', t('core.portal_access.see_as', { name: contact.name.split(' ')[0] }), () =>
              preview(client, contact.id),
            ),
          ]
        : []),
      ...(portal.invites
        ? [
            choice('areas', t('core.portal_access.change'), () => setDoing({ what: 'areas', contact })),
            ...(open
              ? [
                  choice('renew', t('core.portal_access.renew'), () =>
                    attempt((onError) => router.post(`${path}/invitation`, {}, { ...KEEP, onError })),
                  ),
                  choice('cancel', t('core.portal_access.cancel'), () => router.delete(`${path}/invitation`, KEEP)),
                ]
              : []),
            ...(own.status === 'active' && own.hasSecondFactor
              ? [choice('factor', t('core.portal_access.reset_factor'), () => setDoing({ what: 'factor', contact }))]
              : []),
            ...(own.status === 'active'
              ? [choice('suspend', t('core.portal_access.suspend'), () => setDoing({ what: 'suspend', contact }))]
              : []),
            ...(own.status === 'suspended'
              ? [
                  choice('restore', t('core.portal_access.restore'), () =>
                    attempt((onError) => router.delete(`${path}/suspension`, { ...KEEP, onError })),
                  ),
                ]
              : []),
          ]
        : []),
    ];
  };

  const dialog: ReactNode = doing && portal && (
    <>
      {(doing.what === 'invite' || doing.what === 'areas') && (
        <AccessDrawer
          contact={doing.contact}
          access={doing.what === 'areas' ? access : undefined}
          portal={portal}
          path={at(doing.contact)}
          attempt={attempt}
          onClose={close}
        />
      )}
      {doing.what === 'suspend' && (
        <Ask
          title={t('core.portal_access.suspend_question', { name: doing.contact.name })}
          action={t('core.portal_access.suspend_action')}
          onClose={close}
          onSure={() => router.post(`${at(doing.contact)}/suspension`, {}, KEEP)}
        >
          {t('core.portal_access.suspend_help')}{' '}
          {access &&
            access.others.length > 0 &&
            t('core.portal_access.suspend_others', { clients: formatList(access.others) })}
        </Ask>
      )}
      {doing.what === 'factor' && (
        <Ask
          title={t('core.portal_access.reset_factor_question', { name: doing.contact.name })}
          action={t('core.portal_access.reset_factor_action')}
          onClose={close}
          onSure={() => attempt((onError) => router.delete(`${at(doing.contact)}/two-factor`, { ...KEEP, onError }))}
        >
          {t('core.portal_access.reset_factor_help')}
        </Ask>
      )}
    </>
  );

  return { choices, dialog, invite: (contact: Contact) => setDoing({ what: 'invite', contact }) };
}

interface AskProps {
  title: string;
  action: string;
  onClose: () => void;
  onSure: () => void;
  children: ReactNode;
}

function Ask({ title, action, onClose, onSure, children }: AskProps) {
  return (
    <Dialog title={title} onClose={onClose}>
      <p className="text-sm">{children}</p>
      <div className="flex justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          {t('core.form.cancel')}
        </Button>
        <Button
          variant="danger"
          onClick={() => {
            onClose();
            onSure();
          }}
        >
          {action}
        </Button>
      </div>
    </Dialog>
  );
}

interface AccessDrawerProps {
  contact: Contact;
  /** Missing while inviting. */
  access?: PortalAccess;
  portal: ClientPortal;
  path: string;
  attempt: Attempt;
  onClose: () => void;
}

/** Invites a contact, or changes what they see. */
function AccessDrawer({ contact, access, portal, path, attempt, onClose }: AccessDrawerProps) {
  const form = useForm<{ email: string; areas: string[]; note: string; form?: string }>({
    email: contact.email,
    areas: access?.areas ?? portal.open,
    note: '',
  });
  const send = () =>
    attempt((onError) => {
      const options = { ...KEEP, onError, onSuccess: onClose };
      if (access) form.put(path, options);
      else form.post(path, options);
    });
  const email = access?.email || contact.email;
  const seen = form.data.areas.filter((area) => portal.open.some((one) => one === area));

  return (
    <FormDrawer
      title={t(access ? 'core.portal_access.of' : 'core.portal_access.invite_named', { name: contact.name })}
      submitLabel={t(access ? 'core.records.save' : 'core.portal_access.send')}
      processing={form.processing}
      dirty={form.isDirty}
      onClose={onClose}
      onSubmit={send}
    >
      {form.errors.form && <Notice tone="danger">{form.errors.form}</Notice>}
      {email ? (
        <div className="text-sm break-words">
          <p>
            {access
              ? t('core.portal_access.enters_with', { email })
              : t('core.portal_access.goes_to', { email, days: portal.days })}
          </p>
          {form.errors.email && (
            <p role="alert" className="mt-1 text-[var(--status-danger)]">
              {form.errors.email}
            </p>
          )}
        </div>
      ) : portal.writesEmail ? (
        <TextField
          label={t('core.clients.email')}
          type="email"
          dir="ltr"
          autoComplete="off"
          required
          maxLength={254}
          hint={t('core.portal_access.email_hint')}
          value={form.data.email}
          error={form.errors.email}
          onChange={(event) => form.setData('email', event.target.value)}
        />
      ) : (
        <Notice tone="warning">{t('core.portal_access.email_ask')}</Notice>
      )}
      <fieldset>
        <legend className={`mb-3 ${H2}`}>{t('core.portal_access.what')}</legend>
        <div className="space-y-3">
          {portal.areas.map((area) => {
            const open = portal.open.includes(area);

            return (
              <CheckboxField
                key={area}
                label={t(`core.portal_settings.area_${area}`)}
                hint={t(open ? `core.portal_settings.area_${area}_about` : 'core.portal_access.area_closed')}
                disabled={!open}
                checked={open && form.data.areas.includes(area)}
                onChange={(event) =>
                  form.setData(
                    'areas',
                    event.target.checked ? [...form.data.areas, area] : form.data.areas.filter((one) => one !== area),
                  )
                }
              />
            );
          })}
        </div>
        {seen.length === 0 && <p className={`mt-3 text-sm ${MUTED}`}>{t('core.portal_access.no_areas')}</p>}
      </fieldset>
      {!access && (
        <TextAreaField
          label={t('core.portal_access.note')}
          hint={t('core.portal_access.note_hint')}
          rows={3}
          maxLength={portal.maxNote}
          value={form.data.note}
          error={form.errors.note}
          onChange={(event) => form.setData('note', event.target.value)}
        />
      )}
    </FormDrawer>
  );
}
