import { useEffect, useMemo, useState } from 'react';
import {
  Button,
  CheckboxField,
  IconCheck,
  IconSearch,
  SelectField,
  TextField,
  t,
  type MessageKey,
} from '../../../web/ui-kit';
import { newId } from '../records/checklists';
import { FormDrawer } from '../records/FormDrawer';
import { MUTED, WEB } from '../records/look';
import { USES, drawSample, filesOf, fontsPath, installed, sampleWeight, type Brand, type Font } from './brand';
import { Refused } from './BrandDrawers';
import { CHIP, DrawnSample, FOCUS, GoogleText, LINES, PieceLines, Pick, Wrong } from './BrandParts';
import { useChange, usePieces } from './useBrand';

interface Family {
  name: string;
  kind: 'sans-serif' | 'serif' | 'display' | 'handwriting' | 'monospace';
  weights: number[];
}

const KINDS: Record<Family['kind'], MessageKey> = {
  'sans-serif': 'core.client_brand.kind_sans',
  serif: 'core.client_brand.kind_serif',
  display: 'core.client_brand.kind_display',
  handwriting: 'core.client_brand.kind_handwriting',
  monospace: 'core.client_brand.kind_monospace',
};
const FILES = ['ttf', 'otf', 'woff', 'woff2'];

/** The families of Google with a text in their name. Nothing until the first answer, and false without one. */
function useFamilies(query: string): Family[] | false | undefined {
  const [found, setFound] = useState<Family[] | false>();
  useEffect(() => {
    const stop = new AbortController();
    const wait = setTimeout(
      () => {
        fetch(`${fontsPath()}?q=${encodeURIComponent(query)}`, {
          headers: { Accept: 'application/json' },
          signal: stop.signal,
        })
          .then(async (answer) => {
            if (!answer.ok) throw new Error(`The fonts answered ${answer.status}`);
            setFound(((await answer.json()) as { fonts: Family[] }).fonts);
          })
          .catch(() => stop.signal.aborted || setFound(false));
      },
      query ? 200 : 0,
    );

    return () => {
      clearTimeout(wait);
      stop.abort();
    };
  }, [query]);

  return found;
}

export function FontDrawer({ brand, item, onClose }: { brand: Brand; item?: Font; onClose: () => void }) {
  const { seen, save, processing, errors } = useChange(brand, 'fonts', () => {
    keep();
    onClose();
  });
  const [first] = useState<Font>(
    item ?? {
      id: newId(),
      name: '',
      use: 'titles',
      from: 'google',
      weights: [],
      styles: '',
      url: '',
      file: '',
      sample: '',
      instead: '',
    },
  );
  const [now, setNow] = useState(first);
  const [query, setQuery] = useState('');
  const [tried, setTried] = useState(false);
  const [allowed, setAllowed] = useState(!!first.file);
  const [notFont, setNotFont] = useState('');
  const { pieces, add, remove, error, busy, ids, keep } = usePieces(
    seen.files,
    filesOf(first.file ? [first.file] : [], seen.files.files),
    FILES,
    t('core.client_brand.font_kinds'),
  );
  const google = now.from === 'google';
  const name = now.name.trim();
  const text = t('core.client_brand.sample_text');

  const here = useMemo(() => !google && installed(name), [google, name]);
  const sample = useMemo(() => (here ? drawSample(name, text) : ''), [here, name, text]);
  // The picture that the brand has is of whoever had the font, and stays while the name does.
  const drawn = now.sample || sample || (name === first.name ? first.sample : '');

  const turn = (from: Font['from']) => {
    if (from === now.from) return;
    setNow({ ...first, use: now.use, instead: now.instead, from, name: from === 'other' ? query.trim() : '' });
    setTried(false);
  };
  const take = async (files: File[]) => {
    const [file] = add(files.slice(0, 1), () => true);
    setNotFont('');
    if (!file) return;
    // The page shows the font from the file that is already here.
    const family = `Sample ${newId()}`;
    try {
      document.fonts.add(await new FontFace(family, await file.arrayBuffer()).load());
      setNow((before) => ({ ...before, sample: drawSample(family, text) }));
    } catch {
      setNotFont(t('core.client_brand.not_font'));
    }
  };

  return (
    <FormDrawer
      title={t(item ? 'core.client_brand.font_edit' : 'core.client_brand.font_add')}
      submitLabel={t('core.records.save')}
      processing={processing || busy}
      dirty={!same(now, first) || (ids[0] ?? '') !== first.file}
      onClose={onClose}
      onSubmit={() => {
        setTried(true);
        if (!name) return;
        const font: Font = google
          ? { ...now, name }
          : { ...now, name, sample: drawn, file: allowed ? (ids[0] ?? '') : '' };
        const { fonts } = seen.sections;
        save(item ? fonts.map((one) => (one.id === item.id ? font : one)) : [...fonts, font]);
      }}
    >
      <Refused text={errors.form} />
      <div
        role="group"
        aria-label={t('core.client_brand.font_from')}
        className="flex gap-1 rounded-lg bg-[var(--surface-subtle)] p-1"
      >
        {(['google', 'other'] as const).map((from) => (
          <button
            key={from}
            type="button"
            aria-pressed={now.from === from}
            onClick={() => turn(from)}
            className={`min-h-9 flex-1 rounded-md px-3 text-sm max-md:min-h-11 ${FOCUS} ${now.from === from ? 'bg-[var(--surface-base)] font-medium shadow-[var(--shadow-sm)]' : MUTED}`}
          >
            {t(`core.client_brand.from_${from}`)}
          </button>
        ))}
      </div>
      {google && !now.name && (
        <Search
          query={query}
          onQuery={setQuery}
          onPick={(family) => setNow({ ...now, name: family.name, weights: [] })}
          onOther={() => turn('other')}
          wrong={tried ? t('core.client_brand.font_choose') : errors.name}
        />
      )}
      {google && now.name && (
        <Chosen
          font={now}
          onChange={setNow}
          onSwap={item ? undefined : () => setNow({ ...now, name: '', weights: [] })}
        />
      )}
      {!google && (
        <>
          <TextField
            label={t('core.client_brand.font_label')}
            placeholder={t('core.client_brand.font_example')}
            autoComplete="off"
            maxLength={160}
            value={now.name}
            error={tried && !name ? t('core.client_brand.font_name') : errors.name}
            onChange={(event) => setNow({ ...now, name: event.target.value })}
          />
          {name && (
            <div aria-live="polite" className="space-y-2 rounded-lg border border-[var(--border-subtle)] px-4 py-3">
              {drawn && <DrawnSample name={name} sample={drawn} />}
              <p className={`text-xs ${MUTED}`}>
                {t(
                  !drawn
                    ? 'core.client_brand.sample_absent'
                    : now.sample || !here
                      ? 'core.client_brand.sample_kept'
                      : 'core.client_brand.sample_made',
                )}
              </p>
            </div>
          )}
          <TextField
            label={t('core.client_brand.font_url')}
            hint={t('core.client_brand.font_url_help')}
            type="url"
            dir="ltr"
            placeholder={WEB}
            value={now.url}
            error={errors.url}
            onChange={(event) => setNow({ ...now, url: event.target.value })}
          />
          <TextField
            label={t('core.client_brand.font_styles')}
            placeholder={t('core.client_brand.font_styles_example')}
            maxLength={160}
            value={now.styles}
            onChange={(event) => setNow({ ...now, styles: event.target.value })}
          />
          {seen.files.stored && (
            <div className="space-y-3 border-t border-[var(--border-subtle)] pt-5">
              <CheckboxField
                label={t('core.client_brand.licence_allows')}
                hint={t('core.client_brand.licence_allows_help')}
                checked={allowed}
                onChange={(event) => setAllowed(event.target.checked)}
              />
              {allowed && (
                <div className="space-y-2">
                  <PieceLines pieces={pieces} onRemove={remove} />
                  <Pick
                    label={t('core.client_brand.font_file')}
                    text={t(pieces.length > 0 ? 'core.client_brand.swap' : 'core.client_brand.send_file')}
                    accept={FILES}
                    onPick={(files) => void take(files)}
                  />
                  <Wrong>{error || notFont}</Wrong>
                </div>
              )}
            </div>
          )}
        </>
      )}
      {(!google || now.name) && (
        <div className="grid gap-4 sm:grid-cols-2">
          <SelectField
            label={t('core.client_brand.used_in')}
            value={now.use}
            onChange={(event) => setNow({ ...now, use: event.target.value as Font['use'] })}
          >
            {USES.map((one) => (
              <option key={one} value={one}>
                {t(`core.client_brand.use_${one}`)}
              </option>
            ))}
          </SelectField>
          <TextField
            label={t('core.client_brand.instead')}
            hint={t('core.client_brand.instead_help')}
            placeholder={t('core.client_brand.instead_example')}
            autoComplete="off"
            maxLength={160}
            value={now.instead}
            onChange={(event) => setNow({ ...now, instead: event.target.value })}
          />
        </div>
      )}
    </FormDrawer>
  );
}

const same = (one: Font, other: Font) => JSON.stringify(one) === JSON.stringify(other);

interface SearchProps {
  query: string;
  onQuery: (query: string) => void;
  onPick: (family: Family) => void;
  onOther: () => void;
  wrong?: string;
}

function Search({ query, onQuery, onPick, onOther, wrong }: SearchProps) {
  const found = useFamilies(query.trim());

  return (
    <div className="space-y-2">
      <div className="relative">
        <TextField
          label={t('core.client_brand.font_search')}
          type="search"
          autoComplete="off"
          placeholder={t('core.client_brand.font_search_example')}
          className="ps-9"
          value={query}
          onChange={(event) => onQuery(event.target.value)}
          onKeyDown={(event) => {
            if (event.key !== 'Enter') return;
            event.preventDefault();
            if (found && found[0] && query.trim()) onPick(found[0]);
          }}
        />
        <IconSearch className={`pointer-events-none absolute start-3 top-[37px] size-4 ${MUTED}`} />
      </div>
      {found === false && <Wrong>{t('core.client_brand.fonts_failed')}</Wrong>}
      {found && found.length > 0 && (
        <ul
          aria-label={t(query.trim() ? 'core.client_brand.fonts_found' : 'core.client_brand.fonts_usual')}
          className={LINES}
        >
          {found.map((family) => (
            <li key={family.name}>
              <button
                type="button"
                onClick={() => onPick(family)}
                className={`flex min-h-12 w-full items-center gap-3 px-3 py-2 text-start hover:bg-[var(--surface-subtle)] ${FOCUS}`}
              >
                <GoogleText name={family.name} weight={400} className="min-w-0 flex-1 truncate text-lg">
                  {family.name}
                </GoogleText>
                <span className={`shrink-0 text-xs ${MUTED}`}>
                  {t('core.client_brand.font_about', { kind: t(KINDS[family.kind]), count: family.weights.length })}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
      {found && found.length === 0 && (
        <p className="text-sm">
          {t('core.client_brand.fonts_absent')}{' '}
          <button type="button" onClick={onOther} className={`rounded underline underline-offset-4 ${FOCUS}`}>
            {t('core.client_brand.register_other')}
          </button>
        </p>
      )}
      <Wrong>{wrong}</Wrong>
    </div>
  );
}

const WEIGHTS = [100, 200, 300, 400, 500, 600, 700, 800, 900] as const;
type Weight = (typeof WEIGHTS)[number];

interface ChosenProps {
  font: Font;
  onChange: (font: Font) => void;
  onSwap?: () => void;
}

/** A family of Google, with the weights that the brand uses. */
function Chosen({ font, onChange, onSwap }: ChosenProps) {
  const family = useFamilies(font.name);
  const exact = family ? family.find(({ name }) => name === font.name) : undefined;

  return (
    <div className="space-y-4">
      <div className="rounded-lg border border-[var(--border-subtle)] px-4 py-3">
        <div className="flex items-start gap-2">
          <div className="min-w-0 flex-1">
            <p className="text-sm font-medium">{font.name}</p>
            <p className={`text-xs ${MUTED}`}>{t('core.client_brand.font_free')}</p>
          </div>
          {onSwap && (
            <Button variant="ghost" onClick={onSwap}>
              {t('core.client_brand.swap')}
            </Button>
          )}
        </div>
        <GoogleText
          name={font.name}
          weight={sampleWeight(font)}
          className="mt-2 block text-2xl leading-snug break-words"
        >
          {t('core.client_brand.sample_text')}
        </GoogleText>
      </div>
      {exact && (
        <fieldset>
          <legend className="text-sm font-medium">{t('core.client_brand.weights')}</legend>
          <div className="mt-2 flex flex-wrap gap-1.5">
            {exact.weights.map((weight) => {
              const on = font.weights.includes(weight);
              const weights = on ? font.weights.filter((one) => one !== weight) : [...font.weights, weight];

              return (
                <button
                  key={weight}
                  type="button"
                  aria-pressed={on}
                  onClick={() => onChange({ ...font, weights: weights.sort((a, b) => a - b) })}
                  className={`${CHIP} ${on ? 'border-[var(--accent-solid)] bg-[var(--accent-soft)] font-medium' : 'border-[var(--border-strong)]'}`}
                >
                  {on && <IconCheck className="size-3.5" />}
                  {WEIGHTS.includes(weight as Weight) && t(`core.client_brand.weight_${weight as Weight}`)} {weight}
                </button>
              );
            })}
          </div>
        </fieldset>
      )}
    </div>
  );
}
