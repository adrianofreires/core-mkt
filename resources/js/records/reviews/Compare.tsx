import { useState } from 'react';
import { Button, t } from '../../../../web/ui-kit';
import { CARD, H2, MUTED } from '../look';
import { useAddress } from './Picture';
import { nameOf, words, type Item, type Version } from './review';
import { Stage } from './Stage';
import { Strip } from './Strip';

/** Two versions, one over the other. */
export function Compare({ before, after, onClose }: { before: Version; after: Version; onClose: () => void }) {
  const [at, setAt] = useState(0);
  const now = after.items.at(at);
  const old = before.items.at(at);
  const same = !!now && old?.id === now.id;
  const less = before.items.length - after.items.length;
  const both = now?.kind === 'image' && now.state === 'ready' && old?.kind === 'image' && old.state === 'ready';

  return (
    <section aria-label={t('core.reviews.compare')} className={`${CARD} space-y-4 p-4`}>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className={H2}>{t('core.reviews.comparing', { before: before.number, after: after.number })}</h2>
        <Button onClick={onClose}>{t('core.reviews.compare_close')}</Button>
      </div>
      {now && (
        <>
          {both && !same ? (
            <Slider key={`${old.id}-${now.id}`} old={old} now={now} before={before.number} after={after.number} />
          ) : (
            <Stage
              item={now}
              at={at}
              comments={[]}
              onPlace={() => undefined}
              active=""
              onPick={() => undefined}
              can={false}
            />
          )}
          {!(both && !same) && (
            <p className={`text-center text-sm ${MUTED}`}>
              {same
                ? t('core.reviews.same_file')
                : old
                  ? t('core.reviews.other_file', { version: before.number, name: nameOf(old) })
                  : t('core.reviews.new_file', { version: after.number })}
            </p>
          )}
          <Strip
            items={after.items}
            at={at}
            onPick={setAt}
            changed={(item) => !before.items.some(({ id }) => id === item.id)}
          />
        </>
      )}
      {less > 0 && <p className="text-sm">{t('core.reviews.fewer', { version: after.number, count: less })}</p>}
      <div className="border-t border-[var(--border-subtle)] pt-4 text-sm">
        <h3 className="mb-1.5 font-medium">{t('core.reviews.caption')}</h3>
        {before.caption === after.caption ? (
          <p className={MUTED}>{t('core.reviews.same_caption')}</p>
        ) : (
          <p dir="auto" className="max-w-prose break-words whitespace-pre-line">
            {words(before.caption, after.caption).map(({ text, is }, index) =>
              is === 'same' ? (
                text
              ) : is === 'out' ? (
                <del key={index} className="bg-[var(--status-danger-soft)]">
                  {text}
                </del>
              ) : (
                <ins key={index} className="bg-[var(--status-positive-soft)] font-medium no-underline">
                  {text}
                </ins>
              ),
            )}
          </p>
        )}
      </div>
    </section>
  );
}

const BADGE = 'absolute top-2 rounded bg-[var(--qr-dark)] px-1.5 py-0.5 text-xs text-[var(--qr-light)]';

function Slider({ old, now, before, after }: { old: Item; now: Item; before: number; after: number }) {
  const address = useAddress();
  const [cut, setCut] = useState(50);
  const [ratio, setRatio] = useState(1);

  return (
    <div className="space-y-2">
      <div
        dir="ltr"
        className="rtl-physical-surface relative mx-auto overflow-hidden rounded-md"
        style={{ aspectRatio: ratio, width: `min(100%, calc(54vh * ${ratio}))` }}
      >
        <img
          src={address(now.id)}
          alt={nameOf(now)}
          onLoad={({ currentTarget: { naturalWidth, naturalHeight } }) => setRatio(naturalWidth / naturalHeight || 1)}
          className="absolute inset-0 size-full object-contain"
        />
        <span className="absolute inset-0 bg-[var(--surface-base)]" style={{ clipPath: `inset(0 ${100 - cut}% 0 0)` }}>
          <img src={address(old.id)} alt={nameOf(old)} className="size-full object-contain" />
        </span>
        <span
          className="absolute inset-y-0 w-0.5 bg-[var(--qr-light)] shadow-[0_0_0_1px_var(--qr-dark)]"
          style={{ left: `${cut}%` }}
        />
        <span className={`${BADGE} left-2`}>{t('core.reviews.version', { version: before })}</span>
        <span className={`${BADGE} right-2`}>{t('core.reviews.version', { version: after })}</span>
      </div>
      <label className="mx-auto block max-w-sm text-center text-xs">
        <span className={MUTED}>{t('core.reviews.drag')}</span>
        <input
          type="range"
          dir="ltr"
          value={cut}
          onChange={(event) => setCut(Number(event.target.value))}
          className="mt-1 block w-full accent-[var(--accent-solid)]"
        />
      </label>
    </div>
  );
}
