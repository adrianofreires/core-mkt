import { useForm, usePage } from '@inertiajs/react';
import {
  Button,
  CheckboxField,
  Dialog,
  IconMore,
  Menu,
  SelectField,
  TextAreaField,
  TextField,
  formatList,
  t,
} from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { Choices } from '../records/Choices';
import { FormDrawer } from '../records/FormDrawer';
import { CARD, H2, MUTED, WEB } from '../records/look';
import { Aside, Problem, Radio, Radios } from './pick';
import { passwordDay, type Access, type AccessKind, type Viewer } from './vault';

// What the team asks of the client in the portal, and what it shows there. The client sends the passwords (EM-94).

/** What the form of an ask needs. Null for whoever may not ask, and while the portal is closed. */
export interface Asking {
  contacts: { id: string; name: string; sees: boolean }[];
  viewers: Viewer[];
  kinds: AccessKind[];
  /** The membership of the person. */
  me: string;
  /** The person may see the portal as the client. */
  previews: boolean;
  /** The server can send e-mail. */
  mails: boolean;
}

/** Who asked, of whom, and when. */
export function askedOf({ ask }: Access, timeZone: string): string {
  if (!ask) return '';
  const date = passwordDay(ask.at, timeZone);
  const by = ask.by || t('core.notices.someone');

  return ask.contacts.length > 0
    ? t('core.access.asked_of', { by, names: formatList(ask.contacts), date })
    : t('core.access.asked_on', { by, date });
}

interface WaitingProps {
  list: Access[];
  /** Missing for who only sees them. */
  onAgain?: (access: Access) => void;
  onCancel?: (access: Access) => void;
}

/** What the client has not sent yet. */
export function Waiting({ list, onAgain, onCancel }: WaitingProps) {
  const { timeZone } = usePage<SharedProps>().props.user;

  return (
    <section aria-labelledby="waiting" className={CARD}>
      <h2 id="waiting" className={`px-5 pt-4 pb-1 text-start ${H2}`}>
        {t('core.access.waiting')}
      </h2>
      <ul className="divide-y divide-[var(--border-subtle)]">
        {list.map((access) => (
          <li key={access.id} className="flex items-start gap-3 py-4 ps-5 pe-3 text-start text-sm">
            <div className="min-w-0 flex-1">
              <h3 className="font-medium break-words">
                <bdi>{access.name}</bdi>
              </h3>
              <p className={`text-[13px] break-words tabular-nums ${MUTED}`}>
                {t(`core.access.kind_${access.kind}`)} · {askedOf(access, timeZone)}
              </p>
              <Unready access={access} />
            </div>
            {onAgain && onCancel && (
              <Menu
                label={t('core.access.options', { name: access.name })}
                icon={<IconMore />}
                choices={[
                  { id: 'again', label: t('core.access.ask_again'), onSelect: () => onAgain(access) },
                  { id: 'cancel', label: t('core.access.ask_cancel'), onSelect: () => onCancel(access) },
                ]}
              />
            )}
          </li>
        ))}
      </ul>
    </section>
  );
}

/** Who still has to protect their account before they can send anything. */
export const Unready = ({ access: { ask } }: { access: Access }) =>
  ask && ask.unready.length > 0 ? (
    <p className="mt-1.5 text-start text-[13px]">
      {t('core.access.unready', { names: formatList(ask.unready), count: ask.unready.length })}
    </p>
  ) : null;

interface AskDrawerProps {
  /** Without one, it asks for an access that the agency does not have. */
  access?: Access;
  asking: Asking;
  path: string;
  onClose: () => void;
}

/** Asks the client for an access, or for another password. */
export function AskDrawer({ access, asking, path, onClose }: AskDrawerProps) {
  const { contacts, viewers, kinds, me, mails } = asking;
  const sees = contacts.filter((contact) => contact.sees);
  const stays = viewers.some(({ id }) => id === me);
  const changes = access?.state === 'kept';
  const form = useForm({
    name: '',
    kind: kinds[0]!,
    url: '',
    onlySome: false,
    people: stays ? [me] : [],
    contacts: sees.slice(0, 1).map(({ id }) => id),
    note: access && access.exposed.length > 0 ? t('core.access.ask_left') : '',
  });
  const { data, errors } = form;

  return (
    <FormDrawer
      title={
        access
          ? t(changes ? 'core.access.ask_change_of' : 'core.access.ask_send_of', { name: access.name })
          : t('core.access.ask_new')
      }
      submitLabel={t('core.access.ask_action')}
      processing={form.processing}
      dirty={form.isDirty}
      onClose={onClose}
      onSubmit={() =>
        form.post(access ? `${path}/${access.id}/ask` : `${path}/asks`, {
          preserveScroll: true,
          preserveState: true,
          onSuccess: onClose,
        })
      }
    >
      {!access && (
        <>
          <div className="grid items-start gap-5 sm:grid-cols-2">
            <TextField
              label={t('core.portal_accesses.which')}
              name="name"
              autoComplete="off"
              placeholder={t('core.portal_accesses.which_example')}
              maxLength={120}
              value={data.name}
              error={errors.name}
              onChange={(event) => form.setData('name', event.target.value)}
            />
            <SelectField
              label={t('core.access.kind')}
              value={data.kind}
              error={errors.kind}
              onChange={(event) => form.setData('kind', event.target.value as AccessKind)}
            >
              {kinds.map((kind) => (
                <option key={kind} value={kind}>
                  {t(`core.access.kind_${kind}`)}
                </option>
              ))}
            </SelectField>
          </div>
          <TextField
            label={t('core.portal_accesses.optional', { label: t('core.access.url') })}
            name="url"
            type="url"
            dir="ltr"
            autoComplete="off"
            placeholder={WEB}
            maxLength={500}
            value={data.url}
            error={errors.url}
            onChange={(event) => form.setData('url', event.target.value)}
          />
        </>
      )}
      <fieldset className="space-y-3 text-start">
        <legend className="mb-1.5 text-sm font-medium">{t('core.access.ask_whom')}</legend>
        {contacts.map(({ id, name, sees: may }) => (
          <CheckboxField
            key={id}
            label={name}
            disabled={!may}
            hint={t(!may ? 'core.access.ask_no_area' : mails ? 'core.access.ask_by_mail' : 'core.access.ask_in_portal')}
            checked={data.contacts.includes(id)}
            onChange={(event) =>
              form.setData(
                'contacts',
                event.target.checked ? [...data.contacts, id] : data.contacts.filter((one) => one !== id),
              )
            }
          />
        ))}
        <Problem>{errors.contacts}</Problem>
      </fieldset>
      <TextAreaField
        label={t('core.portal_accesses.optional', { label: t('core.access.ask_why') })}
        hint={t('core.access.ask_why_help')}
        rows={3}
        maxLength={500}
        value={data.note}
        error={errors.note}
        onChange={(event) => form.setData('note', event.target.value)}
      />
      {access ? (
        <>
          {changes && <Aside>{t('core.access.ask_keeps')}</Aside>}
          {!access.inPortal && <Aside>{t('core.access.ask_shows')}</Aside>}
        </>
      ) : (
        <div className="space-y-2 border-t border-[var(--border-subtle)] pt-5">
          <Radios label={t('core.access.ask_who')}>
            <Radio
              name="who"
              checked={!data.onlySome}
              label={t('core.access.who_all')}
              help={t('core.access.who_all_help')}
              onPick={() => form.setData('onlySome', false)}
            />
            <Radio
              name="who"
              checked={data.onlySome}
              label={t('core.access.who_some')}
              help={t('core.access.who_some_help')}
              onPick={() => form.setData('onlySome', true)}
            />
          </Radios>
          {data.onlySome && (
            <div className="rounded-md border border-[var(--border-strong)] p-1">
              <Choices
                label={t('core.access.ask_who')}
                options={viewers.map(({ id, name }) => ({ value: id, text: name, as: 'person' as const }))}
                value={data.people}
                onChange={(people) => form.setData('people', people)}
              />
            </div>
          )}
          <Problem>{errors.people}</Problem>
        </div>
      )}
    </FormDrawer>
  );
}

/** Says what the client sees of an access before it goes to the portal. */
export function ShowDialog({ access, onShow, onClose }: { access: Access; onShow: () => void; onClose: () => void }) {
  return (
    <Dialog title={t('core.access.show_question', { name: access.name })} onClose={onClose}>
      <div className="space-y-3 text-start text-sm">
        <p>{t(access.way === 'password' ? 'core.access.show_password' : 'core.access.show_invitation')}</p>
        <p>{t('core.access.show_never')}</p>
        <div className="flex flex-wrap justify-end gap-2 pt-2">
          <Button onClick={onClose}>{t('core.form.cancel')}</Button>
          <Button
            variant="primary"
            onClick={() => {
              onClose();
              onShow();
            }}
          >
            {t('core.access.show')}
          </Button>
        </div>
      </div>
    </Dialog>
  );
}
