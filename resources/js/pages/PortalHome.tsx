import { Link, usePage } from '@inertiajs/react';
import { IconArrow, formatList, moduleText, t } from '../../../web/ui-kit';
import { AtHome, type Item } from '../announcements/read';
import { hasStyle, hasVoice, isEmpty, type Brand } from '../clients/brand';
import { PortalLayout, type PortalProps } from '../layouts/PortalLayout';
import { Turns, type Theirs } from '../portal/approvals';
import { Waiting, type Awaited } from '../portal/documents';
import { Asks, type OutAccess } from '../portal/accesses';
import { PORTAL_ACCESSES, PORTAL_ANNOUNCEMENTS, PORTAL_BRAND, PORTAL_FILES, PORTAL_H1 } from '../portal/look';
import { Shelf, type Shelved, type Source } from '../portal/shelf';
import { BACK, Cards, Lines, type WorkList, type Works } from '../portal/works';
import { useFresh } from '../records/fresh';
import { CARD, H2, LINK, MUTED } from '../records/look';

interface PortalHomeProps {
  welcome: { message: string; email: string; phone: string };
  /** The open work of each kind that the person reaches. */
  works: (Works & WorkList)[];
  /** What waits for the answer of the person. Empty for who does not see that area. */
  documents: Awaited[];
  /** Empty for who does not see that area. */
  approvals: { kind: Works; list: Theirs[] }[];
  /** What the agency announces to this client. */
  announcements: Item[];
  /** What the agency waits for, by those who see the accesses. */
  asks: OutAccess[];
  /** The newest files. Empty for who has no page of files. */
  files: { list: Shelved[]; sources: Source[] };
  /** Missing for whoever does not see it. */
  brand: Brand | null;
}

/** The first page of a contact. */
export default function PortalHome({
  welcome,
  works,
  documents,
  approvals,
  announcements,
  asks,
  files,
  brand,
}: PortalHomeProps) {
  const { user, agency, portal } = usePage<PortalProps>().props;
  const some = works.filter(({ items }) => items.length > 0);
  const hasBrand = !!brand && !isEmpty(brand);
  useFresh(['works', 'documents', 'approvals', 'announcements', 'asks', 'files', 'brand']);
  const name = user.name.split(' ')[0] || t('core.portal.preview_someone');

  return (
    <PortalLayout>
      <div className="space-y-6">
        <div>
          <h1 className={PORTAL_H1}>{t('core.portal.hello', { name })}</h1>
          {welcome.message && (
            <p className={`mt-2 max-w-[60ch] text-sm break-words whitespace-pre-line ${MUTED}`}>{welcome.message}</p>
          )}
        </div>
        <div className="grid items-start gap-4 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
          <div className="min-w-0 space-y-6">
            <AtHome
              list={announcements}
              base={PORTAL_ANNOUNCEMENTS}
              timeZone={user.timeZone}
              from={agency.name}
              looking={portal.preview}
            />
            {asks.length > 0 && (
              <section className="space-y-3">
                <h2 className={H2}>{t('core.portal_accesses.needs_you')}</h2>
                <Asks
                  list={asks}
                  action={({ id }, label) => (
                    <Link
                      href={`${PORTAL_ACCESSES}?open=${id}`}
                      className={`${LINK} inline-flex items-center justify-center max-md:min-h-11 max-sm:w-full`}
                    >
                      {label}
                    </Link>
                  )}
                />
              </section>
            )}
            {documents.length > 0 && (
              <section className="space-y-3">
                <h2 className={H2}>{moduleText(`${documents[0].texts}portal_home`)}</h2>
                <Waiting list={documents} looking={portal.preview} />
              </section>
            )}
            {approvals.map(({ kind, list }) => (
              <section key={kind.path} className="space-y-3">
                <h2 className={H2}>{moduleText(`${kind.texts}portal_waiting`)}</h2>
                <Turns kind={kind} list={list} />
              </section>
            ))}
            {some.map((kind) => (
              <section key={kind.path} className="space-y-3">
                <h2 className={H2}>{moduleText(`${kind.texts}portal_home`)}</h2>
                {kind.holds ? (
                  <Cards kind={kind} items={kind.items} />
                ) : (
                  <Lines kind={kind} items={kind.items} within />
                )}
                {kind.more && (
                  <Link href={kind.path} className={BACK}>
                    {t('core.portal.see_all')}
                  </Link>
                )}
              </section>
            ))}
            {files.list.length > 0 && (
              <section className="space-y-3">
                <h2 className={H2}>{t('core.portal_files.last')}</h2>
                <Shelf list={files.list} sources={files.sources} />
                <Link href={PORTAL_FILES} className={BACK}>
                  {t('core.portal.see_all')}
                </Link>
              </section>
            )}
            {hasBrand && <BrandCard brand={brand} client={portal.client} />}
            {!hasBrand &&
              some.length === 0 &&
              documents.length === 0 &&
              approvals.length === 0 &&
              files.list.length === 0 &&
              asks.length === 0 &&
              announcements.length === 0 && (
                <section className={`${CARD} p-6`}>
                  <h2 className={H2}>{t('core.portal.nothing')}</h2>
                  <p className={`mt-1 text-sm ${MUTED}`}>{t('core.portal.nothing_help', { client: portal.client })}</p>
                </section>
              )}
          </div>
          {(welcome.email || welcome.phone) && (
            <section className={`${CARD} p-5`}>
              <h2 className={H2}>{t('core.portal.talk')}</h2>
              <dl className="mt-3 space-y-2 text-sm">
                {welcome.email && (
                  <div>
                    <dt className={`text-xs ${MUTED}`}>{t('core.clients.email')}</dt>
                    <dd className="break-all">
                      <a href={`mailto:${welcome.email}`} className="underline underline-offset-4">
                        {welcome.email}
                      </a>
                    </dd>
                  </div>
                )}
                {welcome.phone && (
                  <div>
                    <dt className={`text-xs ${MUTED}`}>{t('core.clients.phone')}</dt>
                    <dd className="tabular-nums">
                      <a href={`tel:${welcome.phone.replace(/[^+\d]/g, '')}`} className="underline underline-offset-4">
                        <bdi dir="ltr">{welcome.phone}</bdi>
                      </a>
                    </dd>
                  </div>
                )}
              </dl>
            </section>
          )}
        </div>
      </div>
    </PortalLayout>
  );
}

function BrandCard({ brand, client }: { brand: Brand; client: string }) {
  const { logos, colors, fonts, style, voice, more } = brand.sections;
  const parts = [
    ...(logos.length ? [t('core.portal.logos', { count: logos.length })] : []),
    ...(colors.length ? [t('core.portal.colors', { count: colors.length })] : []),
    ...(fonts.length ? [t('core.portal.fonts', { count: fonts.length })] : []),
    ...(hasStyle(style) ? [t('core.portal.style')] : []),
    ...(hasVoice(voice) ? [t('core.portal.voice')] : []),
    ...(more.guide ? [t('core.portal.guide')] : []),
  ];

  return (
    <Link
      href={PORTAL_BRAND}
      className={`${CARD} block overflow-hidden focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]`}
    >
      {colors.length > 0 && (
        <span className="flex h-28" aria-hidden="true">
          {colors.map((color) => (
            <span key={color.id} className="flex-1" style={{ backgroundColor: color.hex }} />
          ))}
        </span>
      )}
      <span className="flex items-center gap-4 p-5">
        <span className="min-w-0 flex-1">
          <span className={`block break-words ${H2}`}>{t('core.portal.brand_of', { client })}</span>
          {parts.length > 0 && (
            <span className={`mt-1 block text-sm ${MUTED}`}>
              {t('core.portal.brand_has', { parts: formatList(parts) })}
            </span>
          )}
        </span>
        <IconArrow className="size-4 shrink-0 rtl:rotate-180" />
      </span>
    </Link>
  );
}
