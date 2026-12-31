import type { ComponentType, SVGProps } from 'react';
import { CHANNEL_ICONS } from './channel-icons';

type IconProps = SVGProps<SVGSVGElement>;

function BaseIcon({ children, className = 'h-4 w-4 shrink-0', ...props }: IconProps) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.5}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
      {...props}
    >
      {children}
    </svg>
  );
}

export function IconDashboard(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <rect width="7" height="9" x="3" y="3" rx="1" />
      <rect width="7" height="5" x="14" y="3" rx="1" />
      <rect width="7" height="9" x="14" y="12" rx="1" />
      <rect width="7" height="5" x="3" y="16" rx="1" />
    </BaseIcon>
  );
}

export function IconChevronDown(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <path d="m6 9 6 6 6-6" />
    </BaseIcon>
  );
}

export function IconUsers(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
      <circle cx="9" cy="7" r="4" />
      <path d="M22 21v-2a4 4 0 0 0-3-3.87" />
      <path d="M16 3.13a4 4 0 0 1 0 7.75" />
    </BaseIcon>
  );
}

export function IconFolder(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z" />
    </BaseIcon>
  );
}

export function IconShield(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z" />
      <path d="m9 12 2 2 4-4" />
    </BaseIcon>
  );
}

export function IconEye(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <path d="M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0" />
      <circle cx="12" cy="12" r="3" />
    </BaseIcon>
  );
}

export function IconSearch(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <circle cx="11" cy="11" r="8" />
      <path d="m21 21-4.3-4.3" />
    </BaseIcon>
  );
}

export function IconLock(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <rect width="18" height="11" x="3" y="11" rx="2" ry="2" />
      <path d="M7 11V7a5 5 0 0 1 10 0v4" />
    </BaseIcon>
  );
}

export function IconCheck(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <circle cx="12" cy="12" r="10" />
      <path d="m9 12 2 2 4-4" />
    </BaseIcon>
  );
}

export function IconBuilding(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <rect width="16" height="20" x="4" y="2" rx="2" ry="2" />
      <path d="M9 22v-4h6v4" />
      <path d="M8 6h.01" />
      <path d="M16 6h.01" />
      <path d="M12 6h.01" />
      <path d="M12 10h.01" />
      <path d="M12 14h.01" />
      <path d="M16 10h.01" />
      <path d="M16 14h.01" />
      <path d="M8 10h.01" />
      <path d="M8 14h.01" />
    </BaseIcon>
  );
}

export function IconLogOut(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
      <polyline points="16 17 21 12 16 7" />
      <line x1="21" x2="9" y1="12" y2="12" />
    </BaseIcon>
  );
}

export function IconMail(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <path d="m22 7-8.991 5.727a2 2 0 0 1-2.009 0L2 7" />
      <rect x="2" y="4" width="20" height="16" rx="2" />
    </BaseIcon>
  );
}

export function IconKey(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <path d="m15.5 7.5 2.3 2.3a1 1 0 0 0 1.4 0l2.1-2.1a1 1 0 0 0 0-1.4L19 4" />
      <path d="m21 2-9.6 9.6" />
      <circle cx="7.5" cy="15.5" r="5.5" />
    </BaseIcon>
  );
}

export function IconBlocks(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <rect width="7" height="7" x="14" y="3" rx="1" />
      <path d="M10 21V8a1 1 0 0 0-1-1H4a1 1 0 0 0-1 1v12a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-5a1 1 0 0 0-1-1H3" />
    </BaseIcon>
  );
}

export function IconCircle(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <circle cx="12" cy="12" r="10" />
    </BaseIcon>
  );
}

export function IconCircleDashed(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <path d="M10.1 2.182a10 10 0 0 1 3.8 0" />
      <path d="M13.9 21.818a10 10 0 0 1-3.8 0" />
      <path d="M17.609 3.721a10 10 0 0 1 2.69 2.7" />
      <path d="M2.182 13.9a10 10 0 0 1 0-3.8" />
      <path d="M20.279 17.609a10 10 0 0 1-2.7 2.69" />
      <path d="M21.818 10.1a10 10 0 0 1 0 3.8" />
      <path d="M3.721 6.391a10 10 0 0 1 2.7-2.69" />
      <path d="M6.391 20.279a10 10 0 0 1-2.69-2.7" />
    </BaseIcon>
  );
}

export function IconCirclePlay(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <circle cx="12" cy="12" r="10" />
      <polygon points="10 8 16 12 10 16 10 8" />
    </BaseIcon>
  );
}

export function IconCirclePause(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <circle cx="12" cy="12" r="10" />
      <path d="M10 15V9" />
      <path d="M14 15V9" />
    </BaseIcon>
  );
}

export function IconCircleX(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <circle cx="12" cy="12" r="10" />
      <path d="m15 9-6 6" />
      <path d="m9 9 6 6" />
    </BaseIcon>
  );
}

export function IconCopy(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <rect width="14" height="14" x="8" y="8" rx="2" ry="2" />
      <path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2" />
    </BaseIcon>
  );
}

export function IconUpload(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <path d="M12 3v12" />
      <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
      <path d="m17 8-5-5-5 5" />
    </BaseIcon>
  );
}

export function IconDownload(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <path d="M12 15V3" />
      <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
      <path d="m7 10 5 5 5-5" />
    </BaseIcon>
  );
}

export function IconMore(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <circle cx="12" cy="12" r="1" />
      <circle cx="19" cy="12" r="1" />
      <circle cx="5" cy="12" r="1" />
    </BaseIcon>
  );
}

export function IconX(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <path d="M18 6 6 18" />
      <path d="m6 6 12 12" />
    </BaseIcon>
  );
}

// The rest are declared by their paths alone.
function lucide(...paths: string[]) {
  return function Icon(props: IconProps) {
    return (
      <BaseIcon {...props}>
        {paths.map((d) => (
          <path key={d} d={d} />
        ))}
      </BaseIcon>
    );
  };
}
const CIRCLE = 'M2 12a10 10 0 1 0 20 0a10 10 0 1 0-20 0';

export const IconListChecks = lucide('m3 17 2 2 4-4', 'm3 7 2 2 4-4', 'M13 6h8', 'M13 12h8', 'M13 18h8');
export const IconCircleDot = lucide(CIRCLE, 'M11 12a1 1 0 1 0 2 0a1 1 0 1 0-2 0');
export const IconClock = lucide(CIRCLE, 'M12 6v6l4 2');
/** A stopwatch. */
export const IconTimer = lucide('M10 2h4', 'M12 14l3-3', 'M4 14a8 8 0 1 0 16 0 8 8 0 1 0-16 0z');
export const IconAlert = lucide(
  'm21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3',
  'M12 9v4',
  'M12 17h.01',
);
export const IconChevronUp = lucide('m18 15-6-6-6 6');
export const IconChevronsUp = lucide('m17 11-5-5-5 5', 'm17 18-5-5-5 5');
export const IconSquareCheck = lucide(
  'M5 3h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z',
  'm9 12 2 2 4-4',
);
export const IconLink = lucide(
  'M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71',
  'M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71',
);
export const IconTrash = lucide(
  'M3 6h18',
  'M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6',
  'M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2',
);
export const IconPencil = lucide(
  'M21.17 6.81a1 1 0 0 0-3.98-3.98L3.84 16.17a2 2 0 0 0-.5.83l-1.32 4.35a.5.5 0 0 0 .62.62l4.35-1.32a2 2 0 0 0 .83-.5z',
  'm15 5 4 4',
);
export const IconGrip = lucide('M9 5h.01', 'M9 12h.01', 'M9 19h.01', 'M15 5h.01', 'M15 12h.01', 'M15 19h.01');
export const IconMessage = lucide('M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z');
export const IconAt = lucide('M8 12a4 4 0 1 0 8 0a4 4 0 1 0-8 0', 'M16 8v5a3 3 0 0 0 6 0v-1a10 10 0 1 0-4 8');
export const IconEyeOff = lucide(
  'M10.733 5.076a10.744 10.744 0 0 1 11.205 6.575 1 1 0 0 1 0 .696 10.747 10.747 0 0 1-1.444 2.49',
  'M14.084 14.158a3 3 0 0 1-4.242-4.242',
  'M17.479 17.499a10.75 10.75 0 0 1-15.417-5.151 1 1 0 0 1 0-.696 10.75 10.75 0 0 1 4.446-5.143',
  'm2 2 20 20',
);
export const IconArrow = lucide('M5 12h14', 'm12 5 7 7-7 7');
export const IconText = lucide('M15 12H3', 'M17 18H3', 'M21 6H3');
export const IconUser = lucide('M19 21v-2a4 4 0 0 0-4-4H9a4 4 0 0 0-4 4v2', 'M16 7a4 4 0 1 1-8 0 4 4 0 0 1 8 0Z');
export const IconCalendar = lucide(
  'M8 2v4',
  'M16 2v4',
  'M5 4h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2Z',
  'M3 10h18',
);
export const IconTag = lucide(
  'M12.59 2.59A2 2 0 0 0 11.17 2H4a2 2 0 0 0-2 2v7.17a2 2 0 0 0 .59 1.42l8.7 8.7a2.43 2.43 0 0 0 3.42 0l6.58-6.58a2.43 2.43 0 0 0 0-3.42z',
  'M7.5 7.5h.01',
);
export const IconArchive = lucide(
  'M3 3h18a1 1 0 0 1 1 1v3a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1Z',
  'M4 8v11a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8',
  'M10 12h4',
);
export const IconChevronsUpDown = lucide('m7 15 5 5 5-5', 'm7 9 5-5 5 5');
export const IconMenu = lucide('M4 6h16', 'M4 12h16', 'M4 18h16');
export const IconPanel = lucide('M5 3h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2', 'M9 3v18');
export const IconChevronRight = lucide('m9 18 6-6-6-6');
export const IconChevronLeft = lucide('m15 18-6-6 6-6');
export const IconKanban = lucide('M5 3v14', 'M12 3v8', 'M19 3v18');
export const IconGantt = lucide('M6 5h9', 'M10 12h10', 'M4 19h8');
export const IconSettings = lucide(
  'M20 7h-9',
  'M14 17H5',
  'M14 17a3 3 0 1 0 6 0a3 3 0 1 0-6 0',
  'M4 7a3 3 0 1 0 6 0a3 3 0 1 0-6 0',
);
export const IconPalette = lucide(
  'M12 22a1 1 0 0 1 0-20 10 9 0 0 1 10 9 5 5 0 0 1-5 5h-2.25a1.75 1.75 0 0 0-1.4 2.8l.3.4a1.75 1.75 0 0 1-1.4 2.8z',
  'M13.5 6.5h.01',
  'M17.5 10.5h.01',
  'M6.5 12.5h.01',
  'M8.5 7.5h.01',
);
export const IconMegaphone = lucide('m3 11 18-5v12L3 14v-3z', 'M11.6 16.8a3 3 0 1 1-5.8-1.6');
export const IconBriefcase = lucide(
  'M16 20V4a2 2 0 0 0-2-2h-4a2 2 0 0 0-2 2v16',
  'M4 6h16a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2z',
);
export const IconMinus = lucide('M5 12h14');
export const IconStar = lucide(
  'M11.53 2.3a.53.53 0 0 1 .95 0l2.31 4.68a2.12 2.12 0 0 0 1.6 1.16l5.16.76a.53.53 0 0 1 .3.9l-3.74 3.64a2.12 2.12 0 0 0-.61 1.88l.88 5.14a.53.53 0 0 1-.77.56l-4.62-2.43a2.12 2.12 0 0 0-1.97 0L6.4 21.01a.53.53 0 0 1-.77-.56l.88-5.13a2.12 2.12 0 0 0-.61-1.88L2.16 9.8a.53.53 0 0 1 .3-.9l5.16-.76a2.12 2.12 0 0 0 1.6-1.16z',
);
export const IconHome = lucide(
  'M15 21v-8a1 1 0 0 0-1-1h-4a1 1 0 0 0-1 1v8',
  'M3 10a2 2 0 0 1 .71-1.53l7-6a2 2 0 0 1 2.58 0l7 6A2 2 0 0 1 21 10v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z',
);
export const IconFilter = lucide('M3 6h18', 'M7 12h10', 'M10 18h4');
export const IconBold = lucide('M6 12h9a4 4 0 0 1 0 8H7a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1h7a4 4 0 0 1 0 8');
export const IconItalic = lucide('M19 4h-9', 'M14 20H5', 'M15 4 9 20');
export const IconUnderline = lucide('M6 4v6a6 6 0 0 0 12 0V4', 'M4 20h16');
export const IconStrike = lucide('M16 4H9a3 3 0 0 0-2.83 4', 'M14 12a4 4 0 0 1 0 8H6', 'M4 12h16');
export const IconGrid = lucide('M3 3h7v7H3z', 'M14 3h7v7h-7z', 'M14 14h7v7h-7z', 'M3 14h7v7H3z');
const PAGE = ['M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z', 'M14 2v4a2 2 0 0 0 2 2h4'];
export const IconPageBreak = lucide(
  'M4 9V4a2 2 0 0 1 2-2h8l6 6v1',
  'M14 2v6h6',
  'M20 16v4a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2v-4',
  'M2 12.5h3',
  'M8.5 12.5h7',
  'M19 12.5h3',
);
export const IconFileText = lucide(...PAGE, 'M16 13H8', 'M16 17H8', 'M10 9H8');
export const IconFileArchive = lucide(...PAGE, 'M10 7v1', 'M10 12v1', 'M10 17v1');
export const IconImage = lucide(
  'M5 3h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2Z',
  'M11 9a2 2 0 1 1-4 0 2 2 0 0 1 4 0Z',
  'm21 15-3.09-3.09a2 2 0 0 0-2.82 0L6 21',
);
export const IconVideo = lucide(
  'm16 13 5.22 3.48a.5.5 0 0 0 .78-.41V7.87a.5.5 0 0 0-.75-.43L16 10.5',
  'M4 6h10a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2Z',
);
export const IconMusic = lucide(
  'M9 18V5l12-2v13',
  'M9 18a3 3 0 1 1-6 0 3 3 0 0 1 6 0Z',
  'M21 16a3 3 0 1 1-6 0 3 3 0 0 1 6 0Z',
);
export const IconList = lucide('M3 5h.01', 'M3 12h.01', 'M3 19h.01', 'M8 5h13', 'M8 12h13', 'M8 19h13');
export const IconListOrdered = lucide(
  'M11 5h10',
  'M11 12h10',
  'M11 19h10',
  'M4 4h1v5',
  'M4 9h2',
  'M6.5 20H3.4c0-1 2.6-1.925 2.6-3.5a1.5 1.5 0 0 0-2.6-1.02',
);
export const IconQuote = lucide('M17 5H3', 'M21 12H8', 'M21 19H8', 'M3 12v7');
export const IconClearFormat = lucide('M4 7V4h16v3', 'M5 20h6', 'M13 4 8 20', 'm15 15 5 5', 'm20 15-5 5');
export const IconUndo = lucide('M9 14 4 9l5-5', 'M4 9h10.5a5.5 5.5 0 0 1 0 11H11');
export const IconRedo = lucide('m15 14 5-5-5-5', 'M20 9H9.5a5.5 5.5 0 0 0 0 11H13');
export const IconListTree = lucide(
  'M21 12h-8',
  'M21 6H8',
  'M21 18h-8',
  'M3 6v4c0 1.1.9 2 2 2h3',
  'M3 10v6c0 1.1.9 2 2 2h3',
);
export const IconOut = lucide('M15 3h6v6', 'M10 14 21 3', 'M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6');
export const IconLetter = lucide('m6 16 6-12 6 12', 'M8 12h8');

export const IconRepeat = lucide(
  'm17 2 4 4-4 4',
  'M3 11v-1a4 4 0 0 1 4-4h14',
  'm7 22-4-4 4-4',
  'M21 13v1a4 4 0 0 1-4 4H3',
);
export const IconBell = lucide(
  'M10.268 21a2 2 0 0 0 3.464 0',
  'M3.262 15.326A1 1 0 0 0 4 17h16a1 1 0 0 0 .74-1.673C19.41 13.956 18 12.499 18 8A6 6 0 0 0 6 8c0 4.499-1.411 5.956-2.738 7.326',
);
export const IconBellOff = lucide(
  'M10.268 21a2 2 0 0 0 3.464 0',
  'M17 17H4a1 1 0 0 1-.74-1.673C4.59 13.956 6 12.499 6 8a6 6 0 0 1 .258-1.742',
  'm2 2 20 20',
  'M8.668 3.01A6 6 0 0 1 18 8c0 2.687.77 4.653 1.707 6.05',
);
export const IconAlarm = lucide(
  'M12 5a8 8 0 1 0 0 16 8 8 0 1 0 0-16',
  'M12 9v4l2 2',
  'M5 3 2 6',
  'm22 6-3-3',
  'M6.38 18.7 4 21',
  'M17.64 18.67 20 21',
);
export const IconBanknote = lucide(
  'M4 6h16a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2',
  'M12 10a2 2 0 1 0 0 4 2 2 0 1 0 0-4',
  'M6 12h.01M18 12h.01',
);
export const IconShare = lucide(
  'M18 2a3 3 0 1 0 0 6 3 3 0 1 0 0-6',
  'M6 9a3 3 0 1 0 0 6 3 3 0 1 0 0-6',
  'M18 16a3 3 0 1 0 0 6 3 3 0 1 0 0-6',
  'm8.59 13.51 6.83 3.98',
  'm15.41 6.51-6.82 3.98',
);
export const IconTemplate = lucide(
  'M4 3h16a1 1 0 0 1 1 1v5a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1',
  'M4 14h7a1 1 0 0 1 1 1v5a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1v-5a1 1 0 0 1 1-1',
  'M17 14h3a1 1 0 0 1 1 1v5a1 1 0 0 1-1 1h-3a1 1 0 0 1-1-1v-5a1 1 0 0 1 1-1',
);
export const IconWorkflow = lucide(
  'M5 3h4a2 2 0 0 1 2 2v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2',
  'M7 11v4a2 2 0 0 0 2 2h4',
  'M15 13h4a2 2 0 0 1 2 2v4a2 2 0 0 1-2 2h-4a2 2 0 0 1-2-2v-4a2 2 0 0 1 2-2',
);
export const IconForm = lucide(
  'M4 6h16a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2',
  'M7 12h.01',
  'M12 12h.01',
  'M17 12h.01',
);
export const IconPlus = lucide('M5 12h14', 'M12 5v14');
export const IconPlay = lucide('M5 5a2 2 0 0 1 3.008-1.728l11.997 6.998a2 2 0 0 1 .003 3.458l-12 7A2 2 0 0 1 5 19z');
export const IconStop = lucide('M5 3h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2');

export const IconNewspaper = lucide(
  'M15 18h-5',
  'M18 14h-8',
  'M4 22h16a2 2 0 0 0 2-2V4a2 2 0 0 0-2-2H8a2 2 0 0 0-2 2v16a2 2 0 0 1-4 0v-9a2 2 0 0 1 2-2h2',
  'M11 6h6a1 1 0 0 1 1 1v2a1 1 0 0 1-1 1h-6a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1',
);
export const IconPrinter = lucide(
  'M6 18H4a2 2 0 0 1-2-2v-5a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2v5a2 2 0 0 1-2 2h-2',
  'M6 9V3a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v6',
  'M7 14h10a1 1 0 0 1 1 1v6a1 1 0 0 1-1 1H7a1 1 0 0 1-1-1v-6a1 1 0 0 1 1-1',
);

/** The icons that a module may choose, by their names in the SDK (sdk.Icons). */
export const MODULE_ICONS = {
  folder: IconFolder,
  share: IconShare,
  template: IconTemplate,
  workflow: IconWorkflow,
  'circle-dashed': IconCircleDashed,
  'circle-play': IconCirclePlay,
  'circle-pause': IconCirclePause,
  'circle-check': IconCheck,
  'circle-x': IconCircleX,
  'list-checks': IconListChecks,
  circle: IconCircle,
  'circle-dot': IconCircleDot,
  clock: IconClock,
  'chevron-up': IconChevronUp,
  'chevrons-up': IconChevronsUp,
  'square-check': IconSquareCheck,
  link: IconLink,
  users: IconUsers,
  user: IconUser,
  calendar: IconCalendar,
  tag: IconTag,
  trash: IconTrash,
  archive: IconArchive,
  undo: IconUndo,
  'chevron-down': IconChevronDown,
  minus: IconMinus,
  download: IconDownload,
  'list-tree': IconListTree,
  repeat: IconRepeat,
  banknote: IconBanknote,
  image: IconImage,
  eye: IconEye,
  'eye-off': IconEyeOff,
  contract: IconFileText,
  instagram: CHANNEL_ICONS.instagram,
  facebook: CHANNEL_ICONS.facebook,
  tiktok: CHANNEL_ICONS.tiktok,
  youtube: CHANNEL_ICONS.youtube,
  linkedin: CHANNEL_ICONS.linkedin,
  whatsapp: CHANNEL_ICONS.whatsapp,
  pinterest: CHANNEL_ICONS.pinterest,
  threads: CHANNEL_ICONS.threads,
  telegram: CHANNEL_ICONS.telegram,
  spotify: CHANNEL_ICONS.spotify,
  x: CHANNEL_ICONS.x,
  'google-ads': CHANNEL_ICONS['google-ads'],
  google: CHANNEL_ICONS.google,
  meta: CHANNEL_ICONS.meta,
  newspaper: IconNewspaper,
  globe: IconGlobe,
  mail: IconMail,
  printer: IconPrinter,
} satisfies Record<string, ComponentType<IconProps>>;

export type ModuleIconName = keyof typeof MODULE_ICONS;

export function ModuleIcon({ name, ...props }: IconProps & { name: ModuleIconName }) {
  const Icon = MODULE_ICONS[name] ?? IconCircle;

  return <Icon {...props} />;
}

export function IconGlobe(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <circle cx="12" cy="12" r="10" />
      <path d="M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20" />
      <path d="M2 12h20" />
    </BaseIcon>
  );
}

export function IconZap(props: IconProps) {
  return (
    <BaseIcon {...props}>
      <path d="M4 14a1 1 0 0 1-.78-1.63l9.9-10.2a.5.5 0 0 1 .86.46l-1.92 6.02A1 1 0 0 0 13 10h7a1 1 0 0 1 .78 1.63l-9.9 10.2a.5.5 0 0 1-.86-.46l1.92-6.02A1 1 0 0 0 11 14z" />
    </BaseIcon>
  );
}
