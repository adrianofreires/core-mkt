import { useEffect, useState, type ReactNode } from 'react';
import { router, usePage } from '@inertiajs/react';
import {
  Button,
  IconCopy,
  IconDownload,
  IconImage,
  IconLink,
  IconMore,
  IconPencil,
  IconTrash,
  IconUpload,
  Menu,
  Tag,
  formatDateTime,
  formatList,
  formatSize,
  t,
} from '../../../web/ui-kit';
import { WHY, type Stored } from '../files/files';
import { Viewer } from '../files/Viewer';
import type { SharedProps } from '../layouts/AgencyLayout';
import { CARD, FLOATING, H2, LINK, MUTED } from '../records/look';
import { RecordCell } from '../records/RecordCell';
import {
  CHANGED,
  ROLES,
  channelsOf,
  filesOf,
  fontsPath,
  formatOf,
  hasRules,
  hasStyle,
  hasVoice,
  isEmpty,
  keptLogos,
  pictureOf,
  readsOn,
  saveOf,
  variablesOf,
  type Brand,
  type Color,
  type Font,
  type Logo,
  type Section as Part,
  type Sections,
} from './brand';
import { ColorDrawer, LogoDrawer, MoreDrawer, RulesDrawer, StyleDrawer, VoiceDrawer } from './BrandDrawers';
import { FOCUS, FontSample, LogoFrame } from './BrandParts';
import { FontDrawer } from './FontDrawer';

type Editing =
  | { what: 'logo'; item?: Logo }
  | { what: 'color'; item?: Color }
  | { what: 'font'; item?: Font }
  | { what: 'rules' | 'style' | 'voice' | 'more' };

interface BrandProps {
  brand: Brand;
}

/** How a client looks and speaks: on its page, or over a task of it, only to read. */
export function BrandView({ brand }: BrandProps) {
  const { user, errors } = usePage<SharedProps & { errors: { form?: string } }>().props;
  const [editing, setEditing] = useState<Editing>();
  const [viewing, setViewing] = useState<string>();
  const [said, setSaid] = useState('');
  useEffect(() => {
    if (!said) return;
    const wait = setTimeout(() => setSaid(''), 4000);

    return () => clearTimeout(wait);
  }, [said]);

  const { sections, files: folder, edits } = brand;
  const { logos, rules, colors, fonts, style, voice, more } = sections;
  const files = folder.files;
  const off = !folder.stored;
  const close = () => setEditing(undefined);
  const copy = async (text: string, done: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setSaid(done);
    } catch {
      setSaid(t('core.client_brand.not_copied'));
    }
  };
  const put = <Name extends Part>(section: Name, content: Sections[Name]) =>
    router.put(
      `${brand.path}/${section}`,
      { content: content as never, revision: brand.revisions[section] },
      { preserveScroll: true, preserveState: true },
    );
  const actions = (name: string, edit: Editing, remove: () => void) =>
    edits && (
      <Menu
        label={t('core.client_brand.actions', { name })}
        icon={<IconMore />}
        choices={[
          { id: 'edit', label: t('core.records.edit'), icon: <IconPencil />, onSelect: () => setEditing(edit) },
          { id: 'delete', label: t('core.records.delete'), icon: <IconTrash />, onSelect: remove },
        ]}
      />
    );
  const open = (label: string, to: Editing) =>
    edits && (
      <Button variant="ghost" onClick={() => setEditing(to)}>
        {label}
      </Button>
    );
  const write = (some: boolean) => t(some ? 'core.records.edit' : 'core.client_brand.write');

  const sorted = [...colors].sort((a, b) => ROLES.indexOf(a.role) - ROLES.indexOf(b.role));
  const refs = filesOf(style.refs, files);
  const guide = filesOf(more.guide ? [more.guide] : [], files)[0];
  const seen = viewing ? files.find(({ id }) => id === viewing) : undefined;

  const drawer = editing && (
    <>
      {editing.what === 'logo' && <LogoDrawer brand={brand} item={editing.item} onClose={close} />}
      {editing.what === 'color' && <ColorDrawer brand={brand} item={editing.item} onClose={close} />}
      {editing.what === 'font' && <FontDrawer brand={brand} item={editing.item} onClose={close} />}
      {editing.what === 'rules' && <RulesDrawer brand={brand} onClose={close} />}
      {editing.what === 'style' && <StyleDrawer brand={brand} onClose={close} />}
      {editing.what === 'voice' && <VoiceDrawer brand={brand} onClose={close} />}
      {editing.what === 'more' && <MoreDrawer brand={brand} onClose={close} />}
    </>
  );

  const empty = (
    <section className={`${CARD} px-5 py-10`}>
      <div className="text-center">
        <h2 className="text-sm font-medium">{t('core.client_brand.empty')}</h2>
        <p className={`mx-auto mt-2 max-w-[48ch] text-sm ${MUTED}`}>
          {t(edits ? 'core.client_brand.empty_help' : 'core.client_brand.empty_reader')}
        </p>
        {edits && (
          <div className="mt-5 flex flex-wrap justify-center gap-2">
            {!off && (
              <Button variant="primary" onClick={() => setEditing({ what: 'logo' })}>
                <IconUpload />
                {t('core.client_brand.logo_add')}
              </Button>
            )}
            <Button variant={off ? 'primary' : 'secondary'} onClick={() => setEditing({ what: 'color' })}>
              {t('core.client_brand.colors_add')}
            </Button>
            <Button variant="ghost" onClick={() => setEditing({ what: 'voice' })}>
              {t('core.client_brand.voice_write')}
            </Button>
            <Button variant="ghost" onClick={() => setEditing({ what: 'more' })}>
              {t('core.client_brand.more')}
            </Button>
          </div>
        )}
        {edits && off && <p className={`mt-4 text-xs ${MUTED}`}>{t('core.client_brand.empty_off')}</p>}
      </div>
    </section>
  );

  const full = () => (
    <>
      {(logos.length > 0 || hasRules(rules) || edits) && (
        <Section
          title={t('core.client_brand.logos')}
          action={!off && open(t('core.client_brand.add'), { what: 'logo' })}
        >
          {off ? (
            <None>{t('core.client_brand.off')}</None>
          ) : logos.length === 0 ? (
            <None>{t('core.client_brand.logos_none')}</None>
          ) : (
            <ul className="grid gap-4 sm:grid-cols-2">
              {logos.map((logo) => {
                const name = t(`core.client_brand.version_${logo.version}`);

                return (
                  <LogoCard key={logo.id} logo={logo} files={files} path={brand.path}>
                    {actions(t('core.client_brand.logo_named', { name }), { what: 'logo', item: logo }, () =>
                      put(
                        'logos',
                        keptLogos(logos, files).filter(({ id }) => id !== logo.id),
                      ),
                    )}
                  </LogoCard>
                );
              })}
            </ul>
          )}
          {hasRules(rules) ? (
            <div className="mt-5 space-y-3 border-t border-[var(--border-subtle)] pt-4 text-sm">
              <div className="-me-3 flex items-center justify-between">
                <h3 className="font-medium">{t('core.client_brand.rules')}</h3>
                {open(t('core.records.edit'), { what: 'rules' })}
              </div>
              <Lines
                rows={[
                  [t('core.client_brand.room'), rules.room],
                  [t('core.client_brand.min'), rules.min],
                  [t('core.client_brand.never'), rules.never.join(' · ')],
                ]}
              />
            </div>
          ) : (
            logos.length > 0 && (
              <div className="-ms-3 mt-3">{open(t('core.client_brand.rules_write'), { what: 'rules' })}</div>
            )
          )}
        </Section>
      )}

      {(colors.length > 0 || edits) && (
        <Section
          title={t('core.client_brand.colors')}
          action={
            <div className="flex gap-1">
              {colors.length > 1 && (
                <Menu
                  label={t('core.client_brand.copy_all')}
                  icon={<IconCopy />}
                  choices={[
                    {
                      id: 'hex',
                      label: t('core.client_brand.copy_hex'),
                      onSelect: () =>
                        void copy(sorted.map(({ hex }) => hex).join(', '), t('core.client_brand.copied_hex')),
                    },
                    {
                      id: 'css',
                      label: t('core.client_brand.copy_css'),
                      onSelect: () => void copy(variablesOf(sorted), t('core.client_brand.copied_css')),
                    },
                  ]}
                />
              )}
              {open(t('core.client_brand.add'), { what: 'color' })}
            </div>
          }
        >
          {colors.length === 0 ? (
            <None>{t('core.client_brand.colors_none')}</None>
          ) : (
            <ul className="grid gap-4 sm:grid-cols-2">
              {sorted.map((color) => (
                <ColorCard key={color.id} color={color} copy={copy}>
                  {actions(color.name, { what: 'color', item: color }, () =>
                    put(
                      'colors',
                      colors.filter(({ id }) => id !== color.id),
                    ),
                  )}
                </ColorCard>
              ))}
            </ul>
          )}
        </Section>
      )}

      {(fonts.length > 0 || edits) && (
        <Section title={t('core.client_brand.fonts')} action={open(t('core.client_brand.add'), { what: 'font' })}>
          {fonts.length === 0 ? (
            <None>{t('core.client_brand.fonts_none')}</None>
          ) : (
            <ul className="-my-4 divide-y divide-[var(--border-subtle)]">
              {fonts.map((font) => (
                <FontRow key={font.id} font={font} files={files} path={brand.path}>
                  {actions(font.name, { what: 'font', item: font }, () =>
                    put(
                      'fonts',
                      fonts.filter(({ id }) => id !== font.id),
                    ),
                  )}
                </FontRow>
              ))}
            </ul>
          )}
        </Section>
      )}

      {(hasStyle(style) || edits) && (
        <Section title={t('core.client_brand.style')} action={open(write(hasStyle(style)), { what: 'style' })}>
          {!hasStyle(style) ? (
            <None>{t('core.client_brand.nothing')}</None>
          ) : (
            <div className="space-y-4 text-sm">
              {refs.length > 0 && !off && (
                <ul className="grid grid-cols-3 gap-2">
                  {refs.map((file) => (
                    <li key={file.id}>
                      <button
                        type="button"
                        aria-label={t('core.client_brand.open', { name: file.name })}
                        disabled={file.state !== 'ready'}
                        onClick={() => setViewing(file.id)}
                        className={`block w-full overflow-hidden rounded-md bg-[var(--surface-subtle)] ${FOCUS}`}
                      >
                        <RefPicture picture={file.thumbnail} />
                      </button>
                    </li>
                  ))}
                </ul>
              )}
              <Text title={t('core.client_brand.style_how')} text={style.how} />
              <Text title={t('core.client_brand.style_avoid')} text={style.avoid} />
              {style.links.length > 0 && (
                <div className="flex flex-wrap gap-2">
                  {style.links.map(({ name, url }) => (
                    <Out key={url + name} url={url}>
                      {name}
                    </Out>
                  ))}
                </div>
              )}
            </div>
          )}
        </Section>
      )}

      {(hasVoice(voice) || edits) && (
        <Section title={t('core.client_brand.voice')} action={open(write(hasVoice(voice)), { what: 'voice' })}>
          {!hasVoice(voice) ? (
            <None>{t('core.client_brand.nothing')}</None>
          ) : (
            <div className="space-y-4 text-sm">
              <Text title={t('core.client_brand.people')} text={voice.people} />
              {voice.traits.length > 0 && (
                <p className="flex flex-wrap items-center gap-1.5">
                  <span className={`me-1 ${MUTED}`}>{t('core.client_brand.traits')}</span>
                  {voice.traits.map((one) => (
                    <Tag key={one} name={one} />
                  ))}
                </p>
              )}
              <Text title={t('core.client_brand.voice_how')} text={voice.how} />
              {(voice.say.length > 0 || voice.avoid.length > 0) && (
                <div className="grid gap-4 sm:grid-cols-2">
                  <Words title={t('core.client_brand.say')} list={voice.say} />
                  <Words title={t('core.client_brand.avoid')} list={voice.avoid} />
                </div>
              )}
              {voice.never.length > 0 && (
                <div>
                  <H3>{t('core.client_brand.no_promise')}</H3>
                  <ul className="mt-1.5 list-disc space-y-1 ps-5">
                    {voice.never.map((one) => (
                      <li key={one}>{one}</li>
                    ))}
                  </ul>
                </div>
              )}
              {voice.good.length > 0 && (
                <div>
                  <H3>{t('core.client_brand.good')}</H3>
                  <ul className="mt-1.5 space-y-2">
                    {voice.good.map((one) => (
                      <li
                        key={one}
                        className="max-w-[65ch] rounded-md bg-[var(--surface-subtle)] px-3 py-2 leading-[1.6] break-words whitespace-pre-line"
                      >
                        {one}
                      </li>
                    ))}
                  </ul>
                </div>
              )}
            </div>
          )}
        </Section>
      )}

      {(guide || brand.custom.length > 0 || edits) && (
        <Section title={t('core.client_brand.more')} action={open(t('core.records.edit'), { what: 'more' })}>
          {!guide && brand.custom.length === 0 ? (
            <None>{t('core.client_brand.more_none')}</None>
          ) : (
            <Lines
              rows={[
                [
                  t('core.client_brand.guide'),
                  guide && !off && (
                    <>
                      {guide.state === 'ready' ? (
                        <button
                          type="button"
                          onClick={() => setViewing(guide.id)}
                          className={`max-w-full rounded text-start break-all underline underline-offset-4 ${FOCUS}`}
                        >
                          {guide.name}
                        </button>
                      ) : (
                        guide.name
                      )}
                      <span className={`ms-2 text-xs ${MUTED}`}>
                        {guide.state === 'ready' ? formatSize(guide.size) : t('core.files.checking')}
                      </span>
                    </>
                  ),
                ],
                ...brand.custom.map(
                  ({ name, cell }) =>
                    [name, <RecordCell key={name} cell={cell} statuses={[]} />] as [string, ReactNode],
                ),
              ]}
            />
          )}
        </Section>
      )}
      {brand.last && (
        <p className={`px-1 text-start text-xs tabular-nums ${MUTED}`}>
          {t(CHANGED[brand.last.section], {
            name: brand.last.by || t('core.notices.someone'),
            when: formatDateTime(brand.last.at, user.timeZone),
          })}
        </p>
      )}
    </>
  );

  return (
    <div className="space-y-4">
      {errors.form && !editing && edits && (
        <p role="alert" className="text-sm text-[var(--status-danger)]">
          {errors.form}
        </p>
      )}
      {isEmpty(brand) ? empty : full()}
      {drawer}
      {seen && (
        <Viewer
          files={refs.some(({ id }) => id === seen.id) ? refs.filter(({ state }) => state === 'ready') : [seen]}
          id={seen.id}
          at={`${brand.path}/files`}
          onOpen={setViewing}
          onClose={() => setViewing(undefined)}
        />
      )}
      <div role="status" className={said ? `px-4 text-sm ${FLOATING}` : 'sr-only'}>
        {said}
      </div>
    </div>
  );
}

function Section({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section aria-label={title} className={CARD}>
      <div className="flex min-h-14 flex-wrap items-center justify-between gap-2 border-b border-[var(--border-subtle)] py-2 ps-5 pe-3">
        <h2 className={H2}>{title}</h2>
        {action}
      </div>
      <div className="p-5">{children}</div>
    </section>
  );
}

const None = ({ children }: { children: ReactNode }) => <p className={`text-sm ${MUTED}`}>{children}</p>;
const H3 = ({ children }: { children: ReactNode }) => <h3 className={`text-xs font-medium ${MUTED}`}>{children}</h3>;

function Text({ title, text }: { title: string; text: string }) {
  if (!text) return null;

  return (
    <div>
      <H3>{title}</H3>
      <p className="mt-1 max-w-[65ch] leading-[1.6] break-words whitespace-pre-line">{text}</p>
    </div>
  );
}

function Words({ title, list }: { title: string; list: string[] }) {
  if (list.length === 0) return null;

  return (
    <div>
      <H3>{title}</H3>
      <ul className="mt-1.5 space-y-1">
        {list.map((one) => (
          <li key={one} className="break-words">
            {t('core.client_brand.quoted', { text: one })}
          </li>
        ))}
      </ul>
    </div>
  );
}

function Lines({ rows }: { rows: [name: string, value: ReactNode][] }) {
  return (
    <dl className="space-y-3 text-sm">
      {rows.map(
        ([name, value]) =>
          value && (
            <div key={name} className="flex flex-wrap items-baseline gap-x-4">
              <dt className={`w-full break-words sm:w-44 ${MUTED}`}>{name}</dt>
              <dd className="min-w-0 flex-1 basis-40 break-words">{value}</dd>
            </div>
          ),
      )}
    </dl>
  );
}

function Out({ url, children }: { url: string; children: ReactNode }) {
  return (
    <a
      href={url}
      target="_blank"
      rel="noopener noreferrer"
      className={`inline-flex min-h-9 max-w-full items-center gap-2 ${LINK}`}
    >
      <IconLink className="size-4 shrink-0" />
      <span className="truncate">{children}</span>
    </a>
  );
}

/** A photo of reference, once the server has made a small one. */
function RefPicture({ picture }: { picture?: string }) {
  if (picture) return <img src={picture} alt="" className="aspect-[4/3] w-full object-cover" />;

  return (
    <span className={`flex aspect-[4/3] w-full items-center justify-center ${MUTED}`}>
      <IconImage className="size-6" />
    </span>
  );
}

function LogoCard({
  logo,
  files: all,
  path,
  children,
}: {
  logo: Logo;
  files: Stored[];
  path: string;
  children: ReactNode;
}) {
  const files = filesOf(logo.files, all);
  const refused = logo.files.map((id) => all.find((file) => file.id === id)).find((file) => file?.state === 'refused');
  const name = t(`core.client_brand.version_${logo.version}`);
  const waits = files.some(({ state }) => state !== 'ready');

  return (
    <li className="min-w-0 rounded-lg border border-[var(--border-subtle)]">
      <div className="rounded-t-[inherit] border-b border-[var(--border-subtle)]">
        <LogoFrame on={logo.on} name={t('core.client_brand.logo_named', { name })} picture={pictureOf(files, path)}>
          {/* The frame does not follow the theme, so this has a surface of its own. */}
          <span className="rounded-md bg-[var(--surface-base)] px-2 py-1 text-xs">
            {files.length > 0 ? files.map((file) => formatOf(file.name).toUpperCase()).join(', ') : '–'}
          </span>
        </LogoFrame>
      </div>
      <div className="py-2 ps-3 pe-1">
        <div className="flex items-start gap-1">
          <div className="min-w-0 flex-1 pt-1">
            <p className="truncate text-sm font-medium">{name}</p>
            <p className={`truncate text-xs ${MUTED}`} title={logo.note || undefined}>
              {logo.note || t(`core.client_brand.on_${logo.on}`)}
            </p>
          </div>
          {children}
        </div>
        <div className="mt-2 flex flex-wrap gap-1.5 pe-2 pb-1">
          {files
            .filter(({ state }) => state === 'ready')
            .map((file) => {
              const format = formatOf(file.name).toUpperCase();

              return (
                <a
                  key={file.id}
                  href={saveOf(file.id, path)}
                  aria-label={t('core.client_brand.download_logo', { name, format, size: formatSize(file.size) })}
                  title={formatSize(file.size)}
                  className={`inline-flex min-h-8 items-center gap-1.5 rounded-md border border-[var(--border-strong)] px-2 text-xs hover:bg-[var(--surface-subtle)] max-md:min-h-11 max-md:px-3 ${FOCUS}`}
                >
                  <IconDownload className="size-3.5" />
                  {format}
                </a>
              );
            })}
        </div>
        {waits && <p className={`pe-2 pb-1 text-xs ${MUTED}`}>{t('core.files.checking')}</p>}
        {refused?.why && <p className="pe-2 pb-1 text-xs text-[var(--status-danger)]">{t(WHY[refused.why])}</p>}
      </div>
    </li>
  );
}

function ColorCard({
  color,
  copy,
  children,
}: {
  color: Color;
  copy: (text: string, done: string) => Promise<void>;
  children: ReactNode;
}) {
  const codes: [string, string][] = [
    ['HEX', color.hex],
    ['RGB', channelsOf(color.hex).join(', ')],
    ['CMYK', color.cmyk],
    [t('core.client_brand.pantone_code'), color.pantone],
  ];

  return (
    <li className="min-w-0 rounded-lg border border-[var(--border-subtle)]">
      <div
        className="h-16 rounded-t-[inherit] border-b border-[var(--border-subtle)]"
        style={{ backgroundColor: color.hex }}
      />
      <div className="px-3 py-2">
        <div className="flex items-start">
          <div className="min-w-0 flex-1 py-1">
            <p className="truncate text-sm font-medium">{color.name}</p>
            <p className={`text-xs ${MUTED}`}>
              {t(`core.client_brand.role_${color.role}`)} · {t(`core.client_brand.reads_${readsOn(color.hex)}`)}
            </p>
          </div>
          <span className="-me-2">{children}</span>
        </div>
        {codes.map(
          ([code, value]) =>
            value && (
              <button
                key={code}
                type="button"
                aria-label={t('core.client_brand.copy_code', { code, value })}
                onClick={() => void copy(value, t('core.client_brand.copied_code', { code, value }))}
                className={`group/code -mx-1.5 flex min-h-7 w-[calc(100%+0.75rem)] items-center gap-2 rounded px-1.5 text-start text-xs hover:bg-[var(--surface-subtle)] max-md:min-h-11 ${FOCUS}`}
              >
                <span className={`w-14 shrink-0 ${MUTED}`}>{code}</span>
                <bdi dir="ltr" className="min-w-0 flex-1 truncate font-mono tabular-nums">
                  {value}
                </bdi>
                <IconCopy
                  className={`size-3.5 shrink-0 opacity-0 group-hover/code:opacity-100 group-focus-visible/code:opacity-100 max-md:opacity-100 ${MUTED}`}
                />
              </button>
            ),
        )}
      </div>
    </li>
  );
}

function FontRow({ font, files, path, children }: { font: Font; files: Stored[]; path: string; children: ReactNode }) {
  const google = font.from === 'google';
  const file = font.file ? filesOf([font.file], files)[0] : undefined;
  const weights = google ? formatList(font.weights.map(String)) : font.styles;
  const address = google
    ? `${fontsPath()}/${encodeURIComponent(font.name)}/download${font.weights.length ? `?weights=${font.weights.join(',')}` : ''}`
    : file?.state === 'ready' && saveOf(file.id, path);

  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-2 py-4">
      <div className="min-w-0 flex-1 basis-60">
        <FontSample font={font} />
        <p className={`mt-1 text-xs ${MUTED}`}>
          {[
            t(`core.client_brand.use_${font.use}`),
            font.sample && font.name,
            weights && t('core.client_brand.weights_of', { weights }),
            font.instead && t('core.client_brand.instead_of', { name: font.instead }),
          ]
            .filter(Boolean)
            .join(' · ')}
        </p>
        <p className={`text-xs ${MUTED}`}>
          {t(
            google
              ? 'core.client_brand.licence_google'
              : font.file
                ? 'core.client_brand.licence_file'
                : 'core.client_brand.licence_check',
          )}
        </p>
      </div>
      <div className="flex items-center gap-1">
        {address && (
          <a href={address} className={`inline-flex min-h-9 items-center gap-2 ${LINK}`}>
            <IconDownload />
            {t('core.files.download')}
          </a>
        )}
        {font.url && <Out url={font.url}>{t('core.client_brand.get_it')}</Out>}
        {children}
      </div>
    </li>
  );
}
