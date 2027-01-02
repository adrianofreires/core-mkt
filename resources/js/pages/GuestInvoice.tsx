import { useEffect, type ReactNode } from 'react';
import { usePage } from '@inertiajs/react';
import {
  GuestViewShell,
  IconCheck,
  IconDownload,
  IconEye,
  formatDate,
  formatMoney,
  t,
  type MessageKey,
} from '../../../web/ui-kit';
import { CheckingLink, EntryLayout, useLinkToken } from '../layouts/EntryLayout';
import type { GuestProps } from '../layouts/GuestLayout';
import { CARD, H2, MUTED } from '../records/look';
import { AutomaticPart } from '../records/paying/AutomaticPart';
import type { Offer, PayPage, PayState } from '../records/paying/pay';
import { Ways } from '../records/paying/Ways';

const PATH = '/g/invoice';
const FOCUS = 'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]';

/** What an invoice says once there is nothing to pay. */
const ENDS: Partial<Record<PayState, [title: MessageKey, help: MessageKey]>> = {
  paid: ['core.pay.paid_title', 'core.pay.paid_help'],
  returned: ['core.pay.returned_title', 'core.pay.returned_help'],
  returned_partly: ['core.pay.returned_title', 'core.pay.returned_partly_help'],
  void: ['core.pay.void_title', 'core.pay.void_help'],
  coming: ['core.pay.coming_title', 'core.pay.coming'],
  disputed: ['core.pay.disputed_title', 'core.pay.disputed_help'],
};

interface GuestInvoiceProps {
  step: '' | 'again' | 'dead';
  page?: PayPage;
  offer?: Offer;
  /** The language of the client, for who came by a link. */
  locale?: string;
  /** The invoice, for who is of the team and looks at the page as the client. */
  back?: string;
}

/** The page where a client reads an invoice and how to pay it, by a link and without an account (EM-148). */
export default function GuestInvoice({ step, page, offer, locale, back }: GuestInvoiceProps) {
  const opening = useLinkToken(PATH);
  // The texts come with the whole page, so one in another language than the first loads again.
  const other = !opening && !!locale && locale !== document.documentElement.lang;
  const visits = !!page && !back && !opening && !other;

  useEffect(() => {
    if (other) window.location.reload();
  }, [other]);

  useEffect(() => {
    // The browser says that the page is on a screen, so a program that only follows links does not count.
    if (visits) void fetch(`${PATH}/visits`, { method: 'POST' }).catch(() => undefined);
  }, [visits]);

  if (opening || other) {
    return (
      <EntryLayout title={t('core.pay.page')}>
        <CheckingLink />
      </EntryLayout>
    );
  }
  if (!page || step) {
    return (
      <EntryLayout title={t(step === 'again' ? 'core.guest.again_title' : 'core.guest.dead_title')}>
        <p className="text-sm">{t(step === 'again' ? 'core.pay.again_help' : 'core.pay.dead_help')}</p>
      </EntryLayout>
    );
  }

  return (
    <>
      {back && (
        <div
          role="status"
          className="sticky top-0 z-30 flex min-h-9 flex-wrap items-center gap-x-3 bg-[var(--status-portal)] px-4 text-[13px] text-[var(--status-portal-on-solid)]"
        >
          <IconEye className="size-4 shrink-0" />
          <p className="min-w-0 flex-1 text-start">{t('core.pay.seeing')}</p>
          {/* The whole page loads again, because this one may be in the language of the client. */}
          <a
            href={back}
            className="inline-flex min-h-9 items-center px-2 font-medium underline underline-offset-4 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-current max-md:min-h-11"
          >
            {t('core.pay.back')}
          </a>
        </div>
      )}
      <Invoice
        page={page}
        offer={offer}
        pays={back ? undefined : `${PATH}/pay`}
        file={back ? `${back}/for-client` : `${PATH}/file`}
      />
    </>
  );
}

interface InvoiceProps {
  page: PayPage;
  offer?: Offer;
  /** Where the client chooses a way to pay. The team only looks. */
  pays?: string;
  file: string;
}

function Invoice({ page, offer, pays, file }: InvoiceProps) {
  const { agency } = usePage<GuestProps>().props;
  const end = ENDS[page.state];
  const money = (amount: number) => formatMoney(amount, page.currency);
  const late = page.state === 'late';

  return (
    <GuestViewShell
      agencyName={agency.name}
      agencyLogo={agency.logo}
      scopeLabel={page.to}
      expiresLabel=""
      pageTitle={page.number}
      pageSubtitle={page.title}
    >
      <section className={`${CARD} space-y-1 p-5 sm:p-6`}>
        {end ? (
          <>
            <h2 className="flex items-center gap-2 text-lg font-semibold">
              {(page.state === 'paid' || page.state === 'coming') && (
                <IconCheck className="size-5 shrink-0 text-[var(--status-positive)]" />
              )}
              {t(end[0])}
            </h2>
            <p className={`text-sm ${MUTED}`}>{t(end[1])}</p>
          </>
        ) : (
          <>
            <h2 className={`text-sm ${MUTED}`}>{t('core.pay.amount')}</h2>
            <p className="text-3xl font-semibold tracking-tight break-words tabular-nums">{money(page.pay)}</p>
            <p className={`text-sm ${late ? 'font-medium text-[var(--status-danger)]' : MUTED}`}>
              {t(late ? 'core.pay.due_late' : 'core.pay.due_open', { date: formatDate(page.due) })}
            </p>
          </>
        )}
      </section>

      {offer?.automatic && page.state !== 'void' && (
        <AutomaticPart
          of={offer.automatic}
          due={page.due}
          scheduled={offer.scheduled}
          stop={pays && `${PATH}/automatic/stop`}
        />
      )}

      {!end && !offer?.scheduled && (
        <Part title={t('core.pay.how')}>
          {offer?.coming ? (
            <p>{t('core.pay.coming')}</p>
          ) : offer && offer.ways.length > 0 ? (
            <>
              {offer.test && <p className="font-medium">{t('core.pay.test')}</p>}
              <Ways
                key={page.pay}
                offer={offer}
                amount={page.pay}
                currency={page.currency}
                path={pays}
                how={page.how}
                agency={agency.name}
              />
            </>
          ) : (
            <p className="break-words whitespace-pre-line">{page.how || t('core.pay.how_ask')}</p>
          )}
          {page.from && (
            <p className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 break-words">
              {page.document
                ? t('core.pay.who_document', { name: page.from, document: page.document })
                : t('core.pay.who', { name: page.from })}
            </p>
          )}
          {!offer?.coming && !offer?.ways.length && <p className={`text-xs ${MUTED}`}>{t('core.pay.how_after')}</p>}
        </Part>
      )}

      {page.lines.length > 0 && (
        <Part title={t('core.pay.charged')}>
          <dl className="space-y-2">
            {page.lines.map((line, at) => (
              <div
                key={at}
                className={`flex flex-wrap items-baseline justify-between gap-x-6 gap-y-0.5 ${line.strong ? 'border-t border-[var(--border-subtle)] pt-2 font-semibold' : ''}`}
              >
                <dt className="min-w-0 break-words">{line.name}</dt>
                <dd className="ms-auto tabular-nums">{money(line.amount)}</dd>
              </div>
            ))}
          </dl>
        </Part>
      )}

      {page.receipts.length > 0 && (
        <Part title={t('core.pay.receipts')}>
          <ul className="space-y-2">
            {page.receipts.map((one, at) => (
              <li key={at} className="flex flex-wrap justify-between gap-x-6">
                <span>{formatDate(one.day)}</span>
                <span className="ms-auto tabular-nums">{money(one.amount)}</span>
              </li>
            ))}
          </ul>
        </Part>
      )}

      {page.state !== 'void' && (
        <a
          href={file}
          className={`inline-flex min-h-11 items-center gap-2 text-sm underline underline-offset-4 ${FOCUS}`}
        >
          <IconDownload className="size-4" />
          {t('core.pay.file')}
        </a>
      )}
    </GuestViewShell>
  );
}

function Part({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className={`${CARD} space-y-3 p-5 text-sm sm:p-6`}>
      <h2 className={H2}>{title}</h2>
      {children}
    </section>
  );
}
