import { useRef, useState, type SyntheticEvent } from 'react';
import { flushSync } from 'react-dom';
import { Link, router, usePage } from '@inertiajs/react';
import {
  Button,
  Dialog,
  IconChevronLeft,
  Switch,
  TextAreaField,
  TextField,
  currentLocale,
  moduleText,
  t,
} from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { MUTED } from '../records/look';
import { MessagePreview } from '../settings/MessagePreview';
import { SettingsLayout, useDraft } from '../settings/SectionLayout';
import {
  MESSAGES,
  nameOf,
  refusalOf,
  type MessageTemplate,
  type MessageText,
  type MessageVersion,
} from '../settings/messages';
import { SaveBar } from '../settings/parts';

interface SettingsMessageProps {
  template: MessageTemplate & { versions: MessageVersion[] };
  /** The address that e-mails come from. */
  sender: string;
  maxSubject: number;
  maxBody: number;
  /** Whether this installation sends e-mails. */
  available: boolean;
}

const START = { part: 'body' as keyof MessageText, at: -1 };

/** The page of an e-mail: its subject and its text in each language, and how it looks. */
export default function SettingsMessage({ template, sender, maxSubject, maxBody, available }: SettingsMessageProps) {
  const { agency, user, errors } = usePage<SharedProps & { errors: Record<string, string> }>().props;
  const { fixed, on } = template;
  // The language of the person comes first.
  const mine = currentLocale();
  const versions = template.versions.toSorted((a, b) => Number(b.locale === mine) - Number(a.locale === mine));
  const path = `${MESSAGES}/${template.id}`;
  const name = moduleText(`core.messages.${template.id}`);
  const locales = versions.map((one) => one.locale);
  const saved = Object.fromEntries(versions.map((one) => [one.locale, one.own ?? one.original]));
  const draft = useDraft<Record<string, MessageText>>(saved);
  const [locale, setLocale] = useState(versions[0].locale);
  const [busy, setBusy] = useState(false);
  const [asking, setAsking] = useState(false);
  const form = useRef<HTMLDivElement>(null);
  const spot = useRef(START);

  const version = versions.find((one) => one.locale === locale) ?? versions[0];
  const text = draft.value[locale];
  const refusal = (one: MessageVersion, part: keyof MessageText) =>
    refusalOf(
      draft.value[one.locale][part],
      one.fields.map(({ word }) => word),
      part === 'subject' ? maxSubject : maxBody,
    );
  const errorOf = (part: keyof MessageText) => {
    const found = refusal(version, part);

    return found ? t(found.key, found.values) : errors[`${part}.${locale}`];
  };
  const wrong = (one: MessageVersion) => !!refusal(one, 'subject') || !!refusal(one, 'body');
  const isDirty = ({ locale: one }: MessageVersion) => JSON.stringify(draft.value[one]) !== JSON.stringify(saved[one]);
  const wait = {
    preserveScroll: true,
    preserveState: true,
    onStart: () => setBusy(true),
    onFinish: () => setBusy(false),
  };

  const put = (part: keyof MessageText, value: string) => draft.set({ [locale]: { ...text, [part]: value } });
  const watch = (part: keyof MessageText) => (event: SyntheticEvent<HTMLInputElement | HTMLTextAreaElement>) => {
    spot.current = { part, at: event.currentTarget.selectionStart ?? -1 };
  };
  /** Puts a field where the cursor was, and the cursor after it. */
  const insert = (word: string) => {
    const { part, at } = spot.current;
    const place = at < 0 ? text[part].length : Math.min(at, text[part].length);
    const after = place + word.length + 2;
    // At once, because the browser moves the cursor when the text changes.
    flushSync(() => put(part, `${text[part].slice(0, place)}{${word}}${text[part].slice(place)}`));
    spot.current = { part, at: after };
    const input = form.current?.querySelector<HTMLInputElement | HTMLTextAreaElement>(`[name=${part}]`);
    input?.focus();
    input?.setSelectionRange(after, after);
  };
  const save = () =>
    router.put(
      path,
      { texts: versions.filter(isDirty).map((one) => ({ locale: one.locale, ...draft.value[one.locale] })) },
      wait,
    );

  return (
    <SettingsLayout
      wide
      title={name}
      help={`${moduleText(`core.messages.${template.id}_about`)}${fixed && template.group !== 'paying' ? ` ${t('core.messages.fixed')}` : ''}`}
      action={
        !fixed && (
          <span className="flex shrink-0 items-center text-sm">
            <span aria-hidden="true">{t(on ? 'core.messages.on' : 'core.messages.off')}</span>
            <Switch
              on={on}
              label={name}
              disabled={busy}
              onChange={(next) => router.put(`${path}/enabled`, { on: next, list: false }, wait)}
            />
          </span>
        )
      }
    >
      <Link
        href={MESSAGES}
        className={`-ms-1 inline-flex min-h-9 items-center gap-1 rounded text-sm hover:text-[var(--text-primary)] max-md:min-h-11 ${MUTED}`}
      >
        <IconChevronLeft className="size-4 rtl:-scale-x-100" />
        {t('core.messages.all')}
      </Link>
      <div className="grid items-start gap-6 xl:grid-cols-2">
        <div ref={form} className="min-w-0 space-y-4 text-start">
          <div
            role="group"
            aria-label={t('core.messages.language')}
            className="inline-flex flex-wrap rounded-md bg-[var(--surface-subtle)] p-0.5 text-sm"
          >
            {versions.map(({ locale: one }) => (
              <button
                key={one}
                type="button"
                aria-pressed={one === locale}
                onClick={() => {
                  setLocale(one);
                  spot.current = START;
                }}
                className={`min-h-8 rounded px-3 first-letter:uppercase focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-10 ${
                  one === locale ? 'bg-[var(--surface-base)] font-medium shadow-[var(--shadow-sm)]' : MUTED
                }`}
              >
                {nameOf(one, locales, one)}
              </button>
            ))}
          </div>
          <p className={`text-xs ${MUTED}`}>
            {t('core.messages.language_help')}
            {!version.own && versions.some((one) => one.own) && ` ${t('core.messages.language_original')}`}
          </p>
          <TextField
            name="subject"
            label={t('core.messages.subject')}
            lang={locale}
            value={text.subject}
            error={errorOf('subject')}
            onSelect={watch('subject')}
            onChange={(event) => {
              watch('subject')(event);
              put('subject', event.target.value);
            }}
          />
          <TextAreaField
            name="body"
            label={t('core.messages.body')}
            lang={locale}
            value={text.body}
            error={errorOf('body')}
            onSelect={watch('body')}
            onChange={(event) => {
              watch('body')(event);
              put('body', event.target.value);
            }}
          />
          <div className="space-y-2">
            <h3 className="text-sm font-medium">{t('core.messages.fields')}</h3>
            <p className={`text-xs ${MUTED}`}>{t('core.messages.fields_help')}</p>
            <ul className="space-y-1">
              {version.fields.map(({ name: field, word }) => (
                <li key={field} className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs">
                  <button
                    type="button"
                    onClick={() => insert(word)}
                    className="min-h-7 rounded border border-[var(--border-strong)] bg-[var(--surface-base)] px-2 font-mono hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-11"
                  >
                    {`{${word}}`}
                  </button>
                  <span className={MUTED}>
                    {moduleText(
                      field === 'summary'
                        ? `core.messages.${template.id}_summary`
                        : `core.messages.field_${field}_about`,
                    )}
                  </span>
                </li>
              ))}
            </ul>
          </div>
          <p className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-xs">
            {t(
              version.code
                ? 'core.messages.always_goes_code'
                : version.items.length > 0
                  ? 'core.messages.always_goes_list'
                  : 'core.messages.always_goes',
            )}
          </p>
        </div>
        <section aria-label={t('core.messages.preview')} className="min-w-0 space-y-2 text-start xl:sticky xl:top-20">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h3 className="text-sm font-medium">{t('core.messages.preview')}</h3>
              <p className={`text-xs ${MUTED}`}>{t('core.messages.preview_help')}</p>
            </div>
            {available && (
              <Button
                disabled={busy || wrong(version)}
                onClick={() => router.post(`${path}/test`, { locale, ...text }, wait)}
              >
                {t('core.messages.try')}
              </Button>
            )}
          </div>
          <MessagePreview version={version} text={text} agency={agency.name} sender={sender} />
          <p className={`text-xs ${MUTED}`}>
            {available ? t('core.notices.mails_to', { email: user.email }) : t('core.auth.mail_unavailable')}
          </p>
        </section>
      </div>
      <SaveBar
        dirty={draft.dirty}
        ready={!versions.some((one) => isDirty(one) && wrong(one))}
        busy={busy}
        onSave={save}
        onCancel={draft.reset}
      />
      {!draft.dirty && version.own && (
        <Button variant="ghost" onClick={() => setAsking(true)}>
          {t('core.messages.original')}
        </Button>
      )}
      {asking && (
        <Dialog title={t('core.messages.original_ask')} onClose={() => setAsking(false)}>
          <p className="text-sm">{t('core.messages.original_help', { language: nameOf(locale, locales) })}</p>
          <div lang={locale} className="rounded-md bg-[var(--surface-subtle)] p-3 text-sm break-words">
            <p className="font-medium">{version.original.subject}</p>
            <p className="mt-1 whitespace-pre-line">{version.original.body}</p>
          </div>
          <div className="flex flex-wrap justify-end gap-2">
            <Button variant="ghost" onClick={() => setAsking(false)}>
              {t('core.form.cancel')}
            </Button>
            <Button
              variant="primary"
              disabled={busy}
              onClick={() => router.delete(`${path}/${locale}`, { ...wait, onSuccess: () => setAsking(false) })}
            >
              {t('core.messages.original_do')}
            </Button>
          </div>
        </Dialog>
      )}
    </SettingsLayout>
  );
}
