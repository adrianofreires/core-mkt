import { useState, type ReactNode } from 'react';
import { Link, router, useForm, usePage } from '@inertiajs/react';
import {
  Button,
  CheckboxField,
  Dialog,
  Drawer,
  Notice,
  Switch,
  TextAreaField,
  TextField,
  formatList,
  t,
  type MenuChoice,
} from '../../../web/ui-kit';
import type { useIdentityCheck } from '../components/IdentityCheck';
import { FormDrawer } from '../records/FormDrawer';
import { CARD, H2, MUTED } from '../records/look';
import { inTurn } from '../records/queue';
import type { ClientPortal, PortalAccess, Receives } from './portal';
import type { Contact } from './types';

type Attempt = ReturnType<typeof useIdentityCheck>['attempt'];
type Doing = { what: 'invite' | 'areas' | 'mails' | 'suspend' | 'factor'; contact: Contact };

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
    const choice = (id: string, label: string, onSelect: () => void) => ({ id, label, onSelect });
    // Also for who has no account and only approves by a link.
    const mails =
      portal?.invites && portal.receiving[contact.id]?.choices.length
        ? [choice('mails', t('core.portal_access.mails_choose'), () => setDoing({ what: 'mails', contact }))]
        : [];
    if (!portal || !own || own.status === 'none') return mails;
    const path = at(contact);
    const open = own.status === 'invited' || own.status === 'expired';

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
            ...mails,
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

  const receives = doing && portal?.receiving[doing.contact.id];
  const dialog: ReactNode = doing && portal && (
    <>
      {doing.what === 'mails' && receives && (
        <MailsDrawer
          name={doing.contact.name}
          receives={receives}
          path={`/app/clients/${client}/contacts/${doing.contact.id}/mails`}
          onClose={close}
        />
      )}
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

interface AnsweringProps {
  client: string;
  portal: ClientPortal;
  contacts: Contact[];
}

/** Who answers for the client about what the agency sends to approve, and whether that works by a link (EM-91). */
export function Answering({ client, portal, contacts }: AnsweringProps) {
  const { answering, invites, managesPortal } = portal;
  const [busy, setBusy] = useState(false);
  const put = (path: string, on: boolean) =>
    router.put(
      `/app/clients/${client}/${path}`,
      { on },
      { ...KEEP, onStart: () => setBusy(true), onFinish: () => setBusy(false) },
    );
  const settings = managesPortal && (
    <>
      {' '}
      <Link href="/app/settings/portal" className="underline underline-offset-4">
        {t('core.portal_access.open_settings')}
      </Link>
    </>
  );

  return (
    <>
      <section aria-labelledby="approvers" className={CARD}>
        <div className="space-y-1 px-5 py-4">
          <h2 id="approvers" className={H2}>
            {t('core.portal_access.approvers')}
          </h2>
          {!portal.open.includes('approvals') && (
            <p className={`text-sm ${MUTED}`}>
              {t('core.portal_access.approvers_closed')}
              {settings}
            </p>
          )}
        </div>
        <ul>
          {contacts.map(({ id, name, jobTitle }) => (
            <li key={id} className="flex items-center gap-x-4 border-t border-[var(--border-subtle)] px-5 py-3 text-sm">
              <div className="min-w-0 flex-1">
                <bdi className="font-medium break-words">{name}</bdi>
                <p className={`text-xs break-words ${MUTED}`}>
                  {[
                    jobTitle,
                    t(
                      portal.accesses[id]?.status === 'active'
                        ? 'core.portal_access.has_account'
                        : 'core.portal_access.no_account',
                    ),
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </p>
              </div>
              <Switch
                label={t('core.portal_access.approver_switch', { name })}
                on={answering.contacts.includes(id)}
                disabled={busy || !invites}
                onChange={(on) => put(`contacts/${id}/approver`, on)}
              />
            </li>
          ))}
        </ul>
      </section>
      <section className={`${CARD} flex items-start gap-4 p-5`}>
        <div className="min-w-0 flex-1 space-y-1">
          <h2 className={H2}>{t('core.portal_access.links')}</h2>
          <p className={`text-sm ${MUTED}`}>
            {t(answering.allowed ? 'core.portal_access.links_help' : 'core.portal_access.links_off')}
            {!answering.allowed && settings}
          </p>
        </div>
        <Switch
          label={t('core.portal_access.links')}
          on={answering.allowed && answering.links}
          disabled={busy || !invites || !answering.allowed}
          onChange={(on) => put('approval-links', on)}
        />
      </section>
    </>
  );
}

interface MailsDrawerProps {
  name: string;
  receives: Receives;
  path: string;
  onClose: () => void;
}

/** What a contact receives by e-mail. The agency chooses, except about what the person refused themselves (EM-92). */
function MailsDrawer({ name, receives, path, onClose }: MailsDrawerProps) {
  const { errors } = usePage<{ errors: { form?: string } }>().props;
  const { email, account, choices } = receives;

  return (
    <Drawer title={t('core.portal_access.mails_of', { name })} onClose={onClose}>
      <div className="space-y-5">
        {errors.form && <Notice tone="danger">{errors.form}</Notice>}
        <p className="text-sm break-words">
          {email ? t('core.portal_access.mails_to', { email }) : t('core.portal_access.email_missing')}{' '}
          {t(account ? 'core.portal_access.mails_bell' : 'core.portal_access.mails_link')}
        </p>
        <div className="space-y-4">
          {choices.map(({ kind, state, off }) => (
            <CheckboxField
              key={kind}
              label={t(`core.heard.kind_${kind}`)}
              hint={t(
                off
                  ? 'core.portal_access.mails_off'
                  : state === 'refused'
                    ? 'core.portal_access.mail_refused'
                    : `core.heard.kind_${kind}_about`,
              )}
              disabled={off || state === 'refused'}
              checked={!off && state === 'on'}
              onChange={(event) => {
                const on = event.target.checked;
                inTurn((done) => router.put(path, { kind, on }, { ...KEEP, onFinish: () => done() }));
              }}
            />
          ))}
        </div>
        <p className={`text-xs ${MUTED}`}>{t('core.portal_access.mails_theirs')}</p>
      </div>
    </Drawer>
  );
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
    areas: access?.areas ?? portal.open.filter((area) => area !== 'contracts'),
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
        {portal.open.includes('contracts') && (
          <p className={`mt-3 text-xs ${MUTED}`}>{t('core.portal_access.contracts_apart')}</p>
        )}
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
