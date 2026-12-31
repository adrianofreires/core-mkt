import { useEffect, useState, type ReactNode } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import {
  IconBell,
  IconBlocks,
  IconBriefcase,
  IconBuilding,
  IconCalendar,
  IconEye,
  IconChevronLeft,
  IconChevronRight,
  IconFileText,
  IconFolder,
  IconForm,
  IconGlobe,
  IconKey,
  IconLock,
  IconMail,
  IconPalette,
  IconPencil,
  IconShield,
  IconTag,
  IconUser,
  IconUsers,
  IconZap,
  ModuleIcon,
  Notice,
  moduleText,
  t,
  type MessageKey,
  type ModuleIconName,
} from '../../../web/ui-kit';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';
import { GROUP, MUTED } from '../records/look';

/** A page of the settings: page.Section. */
export interface Section {
  path: string;
  label: string;
  about: string;
  icon: string;
  group: string;
}

export const SETTINGS = '/app/settings';
export const ACCOUNT = '/app/account';

const ICONS: Record<string, typeof IconUser> = {
  bell: IconBell,
  blocks: IconBlocks,
  briefcase: IconBriefcase,
  building: IconBuilding,
  calendar: IconCalendar,
  eye: IconEye,
  file: IconFileText,
  folder: IconFolder,
  form: IconForm,
  globe: IconGlobe,
  key: IconKey,
  lock: IconLock,
  mail: IconMail,
  palette: IconPalette,
  pencil: IconPencil,
  shield: IconShield,
  tag: IconTag,
  user: IconUser,
  users: IconUsers,
  zap: IconZap,
};

const own = (path: string, label: MessageKey, about: MessageKey, icon: string): Section => ({
  path,
  label,
  about,
  icon,
  group: '',
});

const ACCOUNT_SECTIONS = [
  own(`${ACCOUNT}/profile`, 'core.account.profile', 'core.account.profile_about', 'user'),
  own(`${ACCOUNT}/appearance`, 'core.account.appearance', 'core.account.appearance_about', 'palette'),
  own('/app/notices/preferences', 'core.account.notices', 'core.account.notices_about', 'bell'),
  own('/app/two-factor', 'core.account.two_factor', 'core.account.two_factor_about', 'lock'),
  own('/app/sessions', 'core.account.sessions', 'core.account.sessions_about', 'shield'),
];

function SectionIcon({ name, className }: { name: string; className: string }) {
  const Icon = ICONS[name];

  return Icon ? <Icon className={className} /> : <ModuleIcon name={name as ModuleIconName} className={className} />;
}

interface SectionLayoutProps {
  /** Under the name of the section. */
  help?: string;
  /** Beside the help: a button that adds something. */
  action?: ReactNode;
  /** The name of the page, when it is not the section itself. */
  title?: string;
  /** For a page with two columns. */
  wide?: boolean;
  children?: ReactNode;
}

/** The pages about the whole agency. Each person sees the sections that they may open. */
export function SettingsLayout(props: SectionLayoutProps) {
  const { sections } = usePage<SharedProps & { sections: Section[] }>().props;

  return <SectionLayout {...props} home={SETTINGS} name={t('core.settings.title')} sections={sections} />;
}

/** The pages about whoever is signed in. */
export function AccountLayout(props: SectionLayoutProps) {
  return <SectionLayout {...props} home={ACCOUNT} name={t('core.account.title')} sections={ACCOUNT_SECTIONS} />;
}

interface FrameProps extends SectionLayoutProps {
  home: string;
  name: string;
  sections: Section[];
}

/** The sections are beside the page, and on a phone they are a page of their own, the home. */
function SectionLayout({ home, name, sections, title, help, action, wide, children }: FrameProps) {
  const { url, props } = usePage<SharedProps & { errors: { form?: string } }>();
  const path = url.split('?')[0];
  const atHome = path === home;
  const open = sections.find((section) => path === section.path || path.startsWith(`${section.path}/`));
  const groups = [...new Set(sections.map((section) => section.group))];
  const [first] = sections;

  // A large screen shows the list and a section at the same time, so it goes to the first one.
  useEffect(() => {
    if (atHome && first && matchMedia('(min-width: 64rem)').matches) router.visit(first.path, { replace: true });
  }, [atHome, first]);

  return (
    <AgencyLayout title={name}>
      <div className="text-start lg:grid lg:grid-cols-[13.5rem_minmax(0,1fr)] lg:gap-10">
        <nav
          aria-label={name}
          className={`space-y-5 lg:space-y-4 lg:sticky lg:top-19 lg:self-start ${atHome ? '' : 'max-lg:hidden'}`}
        >
          {groups.map((group) => (
            <div
              key={group}
              className="lg:border-t lg:border-[var(--border-subtle)] lg:pt-4 lg:first:border-0 lg:first:pt-0"
            >
              {group && <h2 className={`mb-1.5 px-3 ${GROUP}`}>{moduleText(group)}</h2>}
              <ul className="max-lg:divide-y max-lg:divide-[var(--border-subtle)] max-lg:rounded-lg max-lg:border max-lg:border-[var(--border-subtle)] max-lg:bg-[var(--surface-base)] lg:space-y-0.5">
                {sections
                  .filter((section) => section.group === group)
                  .map((section) => (
                    <li key={section.path}>
                      <Link
                        href={section.path}
                        aria-current={section === open ? 'page' : undefined}
                        className={`flex items-center gap-3 px-3 text-sm max-lg:min-h-16 max-lg:py-2 lg:min-h-9 lg:rounded-md ${
                          section === open
                            ? 'font-medium lg:bg-[var(--accent-soft)]'
                            : 'lg:text-[var(--text-secondary)] lg:hover:bg-[var(--surface-subtle)]'
                        }`}
                      >
                        <SectionIcon name={section.icon} className={`size-4 shrink-0 lg:hidden ${MUTED}`} />
                        <span className="min-w-0 flex-1">
                          {moduleText(section.label)}
                          <span className={`block text-xs lg:hidden ${MUTED}`}>{moduleText(section.about)}</span>
                        </span>
                        <IconChevronRight className={`size-4 shrink-0 rtl:-scale-x-100 lg:hidden ${MUTED}`} />
                      </Link>
                    </li>
                  ))}
              </ul>
            </div>
          ))}
        </nav>
        {!atHome && (
          <div className={`min-w-0 space-y-5 ${wide ? 'max-w-5xl' : 'max-w-3xl'}`}>
            <div className="space-y-1">
              <Link href={home} className={`-ms-1 inline-flex min-h-10 items-center gap-1 text-sm lg:hidden ${MUTED}`}>
                <IconChevronLeft className="size-4 rtl:-scale-x-100" />
                {name}
              </Link>
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="min-w-0 space-y-1">
                  <h2 className="text-lg font-semibold break-words">{title ?? (open && moduleText(open.label))}</h2>
                  {help && <p className={`max-w-[65ch] text-sm ${MUTED}`}>{help}</p>}
                </div>
                {action}
              </div>
            </div>
            {props.errors.form && <Notice tone="danger">{props.errors.form}</Notice>}
            {props.status && !props.errors.form && <Notice tone="positive">{props.status}</Notice>}
            {children}
          </div>
        )}
      </div>
    </AgencyLayout>
  );
}

/** What the person changed and has not saved. It starts again from what the server has after each save. */
export function useDraft<T extends object>(saved: T) {
  const key = JSON.stringify(saved);
  const [draft, setDraft] = useState({ key, value: saved });
  if (draft.key !== key) setDraft({ key, value: saved });
  const { value } = draft;

  return {
    value,
    dirty: JSON.stringify(value) !== key,
    set: (part: Partial<T>) => setDraft({ key, value: { ...value, ...part } }),
    reset: () => setDraft({ key: '', value: saved }),
  };
}
