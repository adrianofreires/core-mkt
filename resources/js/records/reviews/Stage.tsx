import { useRef, useState, type PointerEvent, type ReactNode } from 'react';
import { IconButton, IconPlay, IconPlus, IconUndo, t, type MessageKey } from '../../../../web/ui-kit';
import type { Comment } from '../comments/talk';
import { MUTED } from '../look';
import { FOCUS, PLAIN_LINK, Small, useAddress } from './Picture';
import { areaOf, drawn, lineOf, nameOf, pathOf, roomIn, type Item, type Mark, type Place, type Tool } from './review';

/** The number of a comment. */
export const Num = ({ number, done, on }: { number?: number; done?: boolean; on?: boolean }) => (
  <span
    className={`inline-flex size-6 shrink-0 items-center justify-center rounded-full border text-xs font-semibold tabular-nums ${on ? 'border-[var(--accent-solid)] bg-[var(--accent-solid)] text-[var(--accent-on-solid)]' : 'border-[var(--border-strong)] bg-[var(--surface-base)] text-[var(--text-primary)]'} ${done ? 'opacity-60' : ''}`}
  >
    {number}
  </span>
);

const Glyph = ({ d }: { d: string[] }) => (
  <svg
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    strokeWidth={1.5}
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden
    className="size-4 shrink-0"
  >
    {d.map((one) => (
      <path key={one} d={one} />
    ))}
  </svg>
);
const TOOLS: { id: Tool; name: MessageKey; how: MessageKey; d: string[] }[] = [
  {
    id: 'point',
    name: 'core.reviews.tool_point',
    how: 'core.reviews.how_point',
    d: ['M12 2v4', 'M12 18v4', 'M2 12h4', 'M18 12h4', 'M12 12h.01'],
  },
  {
    id: 'area',
    name: 'core.reviews.tool_area',
    how: 'core.reviews.how_area',
    d: ['M5 3h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z'],
  },
  { id: 'arrow', name: 'core.reviews.tool_arrow', how: 'core.reviews.how_arrow', d: ['M13 5h6v6', 'M19 5 5 19'] },
  {
    id: 'pen',
    name: 'core.reviews.tool_pen',
    how: 'core.reviews.how_pen',
    d: [
      'M21.174 6.812a1 1 0 0 0-3.986-3.987L3.842 16.174a2 2 0 0 0-.5.83l-1.321 4.352a.5.5 0 0 0 .623.622l4.353-1.32a2 2 0 0 0 .83-.497z',
      'm15 5 4 4',
    ],
  },
];

/** The lines of one comment. Each has a light edge around a dark middle, so that it shows over any image. */
function Marks({ marks, ratio }: { marks: Mark[]; ratio: number }) {
  const d = pathOf(marks, ratio);

  return (
    <svg
      aria-hidden
      viewBox={`0 0 100 ${100 / ratio}`}
      preserveAspectRatio="none"
      className="pointer-events-none absolute inset-0 size-full overflow-visible"
      fill="none"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d={d} className="stroke-[var(--qr-light)]" strokeWidth={7} vectorEffect="non-scaling-stroke" />
      <path d={d} className="stroke-[var(--qr-dark)]" strokeWidth={3} vectorEffect="non-scaling-stroke" />
    </svg>
  );
}

export const isNarrow = () => window.matchMedia('(width < 64rem)').matches;

interface StageProps {
  item: Item;
  /** The position of the item in the version. */
  at: number;
  comments: (Pick<Comment, 'id' | 'number' | 'place'> & { resolved?: unknown })[];
  place?: Place;
  /** Done says that the hand left the image. */
  onPlace: (place: Place | undefined, done: boolean) => void;
  active: string;
  onPick: (id: string) => void;
  /** The person may point at it. */
  can: boolean;
}

/** One file of a version. On an image, somebody points, marks an area, or draws. It never mirrors. */
export function Stage(props: StageProps) {
  const { item } = props;
  if (item.state !== 'ready') {
    return (
      <div className="flex flex-col items-center gap-3 py-12 text-center text-sm">
        <Small src={item.thumbnail} kind={item.kind} className="h-24 w-20" />
        <p role="status" className="max-w-sm">
          {t(
            item.state === 'checking'
              ? 'core.reviews.checking'
              : item.state === 'gone'
                ? 'core.reviews.item_gone'
                : 'core.reviews.item_refused',
            { name: nameOf(item) },
          )}
        </p>
      </div>
    );
  }
  if (item.kind === 'image') return <ImageStage key={item.id} {...props} />;

  return <Other key={item.id} item={item} />;
}

function Other({ item }: { item: Item }) {
  const [plays, setPlays] = useState(false);
  const at = useAddress();
  const address = at(item.id);
  if (item.kind === 'link') {
    return (
      <div className="space-y-3">
        <div
          className={`relative mx-auto overflow-hidden rounded-md bg-[var(--surface-base)] ${item.tall ? 'aspect-[9/16] w-[min(100%,calc(54vh*0.5625))]' : 'aspect-video w-[min(100%,calc(54vh*1.7778))]'}`}
        >
          {plays ? (
            <iframe
              src={item.embed}
              title={nameOf(item)}
              sandbox="allow-scripts allow-same-origin allow-presentation allow-popups"
              allow="fullscreen; encrypted-media; picture-in-picture"
              allowFullScreen
              referrerPolicy="strict-origin-when-cross-origin"
              className="absolute inset-0 size-full border-0"
            />
          ) : (
            <button
              type="button"
              onClick={() => setPlays(true)}
              className={`absolute inset-0 flex flex-col items-center justify-center gap-3 rounded-md border border-[var(--border-strong)] px-4 text-sm ${FOCUS}`}
            >
              <span className="flex size-14 items-center justify-center rounded-full bg-[var(--accent-solid)] text-[var(--accent-on-solid)]">
                <IconPlay className="size-6" />
              </span>
              {t('core.reviews.load_video', { name: nameOf(item) })}
            </button>
          )}
        </div>
        <p className={`text-center text-xs ${MUTED}`}>
          {t('core.reviews.video_outside')}{' '}
          <a href={item.url} target="_blank" rel="noopener noreferrer" className={PLAIN_LINK}>
            {t('core.reviews.video_open')}
          </a>
        </p>
      </div>
    );
  }

  return (
    <div className="flex flex-col items-center gap-3">
      {item.kind === 'video' && (
        <video src={address} controls playsInline preload="metadata" className="max-h-[54vh] max-w-full rounded-md" />
      )}
      {item.kind === 'audio' && <audio src={address} controls className="w-full max-w-lg" />}
      {item.kind === 'pdf' && (
        <iframe
          src={address}
          title={nameOf(item)}
          className="h-[60vh] w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-base)]"
        />
      )}
      {item.kind === 'pdf' ? (
        <a href={address} target="_blank" rel="noopener noreferrer" className={`text-xs ${PLAIN_LINK} ${MUTED}`}>
          {t('core.files.new_tab')}
        </a>
      ) : (
        item.kind === 'file' && (
          <>
            <Small kind="file" className="size-16" />
            <p className="text-sm">{t('core.files.cannot_show')}</p>
            <a href={at(item.id, true)} className={`text-sm ${PLAIN_LINK}`}>
              {t('core.files.download')}
            </a>
          </>
        )
      )}
    </div>
  );
}

type Point = [number, number];

function ImageStage({ item, at, comments, place, onPlace, active, onPick, can }: StageProps) {
  const address = useAddress();
  const box = useRef<HTMLDivElement>(null);
  const bar = useRef<HTMLDivElement>(null);
  const from = useRef<Point>(undefined);
  const live = useRef<Point[]>([]);
  const kept = useRef<Mark[]>([]);
  const latest = useRef<Place>(undefined);
  const [tool, setTool] = useState<Tool>('point');
  // The server does not know the size of an image, so it says it when it arrives.
  const [size, setSize] = useState<{ ratio: number; width: number }>();
  const mine = place?.slide === at ? place : undefined;
  const ratio = size?.ratio ?? 1;
  const moves = (event: PointerEvent) => event.pointerType === 'mouse' || tool !== 'point';

  const pointOf = (event: PointerEvent): Point => {
    const { left, top, width, height } = box.current!.getBoundingClientRect();
    const fit = (n: number) => Math.min(100, Math.max(0, n));

    return [fit(((event.clientX - left) / width) * 100), fit(((event.clientY - top) / height) * 100)];
  };
  const put = (next: Place | undefined, done = false) => {
    latest.current = next;
    onPlace(next, done);
  };
  const follow = (event: PointerEvent) => {
    const to = pointOf(event);
    const start = from.current!;
    if (tool === 'point' || tool === 'area') return put(areaOf(at, start, to));
    live.current = tool === 'arrow' ? [start, to] : [...live.current, to];
    const line = lineOf(live.current, roomIn(kept.current));
    if (line) put(drawn(at, [...kept.current, tool === 'arrow' ? { is: 'arrow', at: [start, to] } : line]));
  };
  const choose = (next: Tool) => {
    setTool(next);
    if (next !== 'point' && isNarrow()) bar.current?.scrollIntoView({ block: 'start' });
  };
  const pin = (key: string, one: Place, badge: ReactNode, on: boolean, name: string, click?: () => void) =>
    one.w ? (
      <span
        key={key}
        className="pointer-events-none absolute"
        style={{ left: `${one.x}%`, top: `${one.y}%`, width: `${one.w}%`, height: `${one.h}%` }}
      >
        <span
          className={`absolute inset-0 rounded border-2 shadow-[0_0_0_1px_var(--qr-dark)] ${on ? 'border-[var(--accent-solid)]' : 'border-[var(--qr-light)]'}`}
        />
        <Pin className="absolute -top-3 -left-3" name={name} click={click}>
          {badge}
        </Pin>
      </span>
    ) : (
      <Pin
        key={key}
        className="absolute -translate-x-1/2 -translate-y-1/2"
        style={{ left: `${one.x}%`, top: `${one.y}%` }}
        name={name}
        click={click}
      >
        {badge}
      </Pin>
    );

  return (
    <div className="space-y-3">
      {can && (
        <div
          ref={bar}
          role="toolbar"
          aria-label={t('core.reviews.tools')}
          className="flex scroll-mt-32 flex-wrap items-center justify-center gap-1"
        >
          {TOOLS.map(({ id, name, d }) => (
            <button
              key={id}
              type="button"
              aria-pressed={tool === id}
              onClick={() => choose(id)}
              className={`inline-flex min-h-9 items-center gap-1.5 rounded-md px-2.5 text-sm max-md:min-h-11 max-sm:px-2 max-sm:[&>svg]:hidden ${FOCUS} ${tool === id ? 'bg-[var(--surface-base)] font-medium shadow-[var(--shadow-sm)]' : `${MUTED} hover:text-[var(--text-primary)]`}`}
            >
              <Glyph d={d} />
              {t(name)}
            </button>
          ))}
          {/* It keeps its room, or the image would move under the hand of whoever draws. */}
          <span className={mine?.marks?.length ? '' : 'invisible'}>
            <IconButton
              label={t('core.reviews.undo_line')}
              onClick={() => {
                const left = mine?.marks?.slice(0, -1) ?? [];
                put(left.length ? drawn(at, left) : undefined, true);
              }}
            >
              <IconUndo />
            </IconButton>
          </span>
        </div>
      )}
      <div
        ref={box}
        dir="ltr"
        className={`rtl-physical-surface relative mx-auto select-none ${tool === 'point' ? 'touch-pan-y' : 'touch-none'} ${can ? 'cursor-crosshair' : ''}`}
        style={{ aspectRatio: ratio, width: `min(100%, calc(54vh * ${ratio}), ${Math.max(size?.width ?? 0, 280)}px)` }}
        onPointerDown={(event) => {
          if (!can || !size || event.button || !event.isPrimary) return;
          from.current = pointOf(event);
          live.current = [from.current];
          kept.current = mine?.marks ?? [];
          if (moves(event)) event.currentTarget.setPointerCapture(event.pointerId);
        }}
        onPointerMove={(event) => {
          if (from.current && event.isPrimary && moves(event)) follow(event);
        }}
        onPointerCancel={() => {
          from.current = undefined;
        }}
        onPointerUp={(event) => {
          if (from.current && event.isPrimary) {
            follow(event);
            if (latest.current) onPlace(latest.current, true);
          }
          from.current = undefined;
        }}
      >
        <img
          src={address(item.id)}
          alt={nameOf(item)}
          draggable={false}
          onLoad={({ currentTarget: { naturalWidth: width, naturalHeight: height } }) =>
            setSize({ ratio: width && height ? width / height : 1, width })
          }
          className={`pointer-events-none block size-full rounded-md object-contain ${size ? '' : 'invisible'}`}
        />
        {size && (
          <>
            {comments
              .filter(({ id, place: one }) => id === active && one?.marks)
              .map(({ id, place: one }) => (
                <Marks key={id} marks={one!.marks!} ratio={ratio} />
              ))}
            {mine?.marks && <Marks marks={mine.marks} ratio={ratio} />}
            {comments
              .filter(({ place: one }) => one?.x !== undefined)
              .map(({ id, number, resolved, place: one }) =>
                pin(
                  id,
                  one!,
                  <Num number={number} done={!!resolved} on={active === id} />,
                  active === id,
                  t('core.reviews.comment_number', { number: number ?? 0 }),
                  () => onPick(id),
                ),
              )}
            {mine?.x !== undefined &&
              pin(
                'new',
                mine,
                <span
                  data-new-place
                  className="inline-flex size-6 items-center justify-center rounded-full bg-[var(--accent-solid)] text-[var(--accent-on-solid)]"
                >
                  <IconPlus className="size-3.5" />
                </span>,
                true,
                t('core.reviews.new_place'),
              )}
          </>
        )}
      </div>
      {can && <p className={`text-center text-xs ${MUTED}`}>{t(TOOLS.find(({ id }) => id === tool)!.how)}</p>}
    </div>
  );
}

interface PinProps {
  className: string;
  style?: { left: string; top: string };
  name: string;
  click?: () => void;
  children: ReactNode;
}

function Pin({ className, style, name, click, children }: PinProps) {
  if (!click)
    return (
      <span aria-label={name} role="img" className={`pointer-events-none rounded-full ${className}`} style={style}>
        {children}
      </span>
    );

  return (
    <button
      type="button"
      aria-label={name}
      onClick={click}
      onPointerDown={(event) => event.stopPropagation()}
      className={`pointer-events-auto rounded-full ${FOCUS} ${className}`}
      style={style}
    >
      {children}
    </button>
  );
}
