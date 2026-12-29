import { useState } from 'react';
import { Button, IconButton, IconX, Notice, SelectField, TextAreaField, TextField, t } from '../../../web/ui-kit';
import { FieldsLink } from '../records/CustomInputs';
import { FormFields } from '../records/FieldInput';
import { valuesOf } from '../records/fields';
import { linesOf, newId } from '../records/checklists';
import { FormDrawer } from '../records/FormDrawer';
import { MUTED, WEB } from '../records/look';
import {
  LOGO_FILES,
  ROLES,
  VERSIONS,
  colorsIn,
  dataOf,
  filesOf,
  formatOf,
  hexOf,
  hexes,
  keptLogos,
  pictureOf,
  type Brand,
  type Color,
  type Ground,
  type Logo,
} from './brand';
import { FOCUS, LINES, LogoFrame, PieceLines, Pick, Wrong } from './BrandParts';
import { useChange, usePieces } from './useBrand';

interface DrawerProps<Item = never> {
  brand: Brand;
  /** What changes. Without it, this adds one. */
  item?: Item;
  onClose: () => void;
}

/** What the server says about the whole form. */
export const Refused = ({ text }: { text?: string }) => (text ? <Notice tone="danger">{text}</Notice> : null);

const same = (one: unknown, other: unknown) => JSON.stringify(one) === JSON.stringify(other);
const DRAWN = ['svg', 'png', 'jpg', 'webp'];

export function LogoDrawer({ brand, item, onClose }: DrawerProps<Logo>) {
  const { seen, save, processing, errors } = useChange(brand, 'logos', () => {
    keep();
    onClose();
  });
  const [first] = useState<Logo>(item ?? { id: newId(), version: 'main', on: 'light', note: '', files: [], found: [] });
  const [now, setNow] = useState(first);
  const mine = filesOf(first.files, seen.files.files);
  const { pieces, add, remove, error, setError, busy, ids, keep } = usePieces(
    seen.files,
    mine,
    LOGO_FILES,
    t('core.client_brand.logo_kinds'),
  );
  const sent = pieces.filter(({ key, picture }) => picture && key.startsWith('new-')).at(-1);
  const kept = pictureOf(
    mine.filter(({ id }) => ids.includes(id)),
    seen.path,
  );

  return (
    <FormDrawer
      title={t(item ? 'core.client_brand.logo_edit' : 'core.client_brand.logo_add')}
      submitLabel={t('core.records.save')}
      processing={processing || busy}
      dirty={!same(now, first) || !same(ids, first.files)}
      onClose={onClose}
      onSubmit={() => {
        if (ids.length === 0) return setError(t('core.client_brand.logo_empty'));
        const logo = { ...now, files: ids };
        const others = keptLogos(seen.sections.logos, seen.files.files);
        save(item ? others.map((one) => (one.id === item.id ? logo : one)) : [...others, logo]);
      }}
    >
      <Refused text={errors.form} />
      <div className="grid gap-4 sm:grid-cols-2">
        <SelectField
          label={t('core.client_brand.version')}
          value={now.version}
          onChange={(event) => setNow({ ...now, version: event.target.value as Logo['version'] })}
        >
          {VERSIONS.map((one) => (
            <option key={one} value={one}>
              {t(`core.client_brand.version_${one}`)}
            </option>
          ))}
        </SelectField>
        <SelectField
          label={t('core.client_brand.made_for')}
          value={now.on}
          onChange={(event) => setNow({ ...now, on: event.target.value as Ground })}
        >
          <option value="light">{t('core.client_brand.light')}</option>
          <option value="dark">{t('core.client_brand.dark')}</option>
        </SelectField>
      </div>
      <div className="space-y-2">
        <p className="text-sm font-medium">{t('core.client_brand.logo_files')}</p>
        {(sent || kept) && (
          <div className="rounded-lg border border-[var(--border-subtle)]">
            <LogoFrame on={now.on} picture={sent?.picture ?? kept} name={t('core.client_brand.preview')} />
          </div>
        )}
        <PieceLines pieces={pieces} onRemove={remove} />
        <Pick
          label={t('core.client_brand.logo_files')}
          text={t('core.client_brand.send_files')}
          accept={[...LOGO_FILES, 'jpeg']}
          multiple
          onPick={(files) => {
            const taken = add(files, (old, file) => formatOf(old.name) === formatOf(file.name));
            const drawn = taken.findLast((file) => DRAWN.includes(formatOf(file.name)));
            if (drawn)
              void dataOf(drawn)
                .then(colorsIn)
                .then(
                  (found) => found.length > 0 && setNow((before) => ({ ...before, found })),
                  () => undefined,
                );
          }}
        />
        {error ? (
          <Wrong>{error}</Wrong>
        ) : (
          <p className={`text-xs ${MUTED}`}>
            {t('core.client_brand.logo_files_help', { kinds: t('core.client_brand.logo_kinds') })}
          </p>
        )}
      </div>
      <TextField
        label={t('core.client_brand.where')}
        placeholder={t('core.client_brand.where_example')}
        maxLength={160}
        value={now.note}
        onChange={(event) => setNow({ ...now, note: event.target.value })}
      />
    </FormDrawer>
  );
}

const GRAY = hexOf([128, 128, 128]);

export function ColorDrawer({ brand, item, onClose }: DrawerProps<Color>) {
  const { seen, save, processing, errors } = useChange(brand, 'colors', onClose);
  const [first] = useState<Color>(
    item ?? {
      id: newId(),
      name: '',
      hex: '',
      role: seen.sections.colors.some(({ role }) => role === 'main') ? 'support' : 'main',
      cmyk: '',
      pantone: '',
    },
  );
  const [text, setText] = useState(first.hex);
  const [now, setNow] = useState(first);
  const [tried, setTried] = useState(false);
  const list = hexes(text);
  const many = !item && list.length > 1;
  const { colors, logos } = seen.sections;
  const found = [...new Set(logos.flatMap((logo) => logo.found))]
    .filter((hex) => !colors.some((color) => color.hex === hex))
    .slice(0, 6);

  return (
    <FormDrawer
      title={t(item ? 'core.client_brand.color_edit' : 'core.client_brand.color_add')}
      submitLabel={t('core.records.save')}
      processing={processing}
      dirty={!same(now, first) || text !== first.hex}
      onClose={onClose}
      onSubmit={() => {
        setTried(true);
        if (list.length === 0) return;
        const next = many
          ? list.map((hex, at): Color => ({
              ...first,
              id: newId(),
              hex,
              name: hex,
              role:
                at === 0 && first.role === 'main' ? 'main' : at === 1 && first.role === 'main' ? 'second' : 'support',
            }))
          : [{ ...now, hex: list[0], name: now.name.trim() || list[0] }];
        save(item ? colors.map((one) => (one.id === item.id ? next[0] : one)) : [...colors, ...next]);
      }}
    >
      <Refused text={errors.form} />
      {!item && found.length > 0 && (
        <div className="space-y-2">
          <p className="text-sm font-medium">{t('core.client_brand.found')}</p>
          <div className="flex flex-wrap gap-2">
            {found.map((hex) => {
              const on = list.includes(hex);

              return (
                <button
                  key={hex}
                  type="button"
                  aria-pressed={on}
                  onClick={() => setText((on ? list.filter((one) => one !== hex) : [...list, hex]).join(', '))}
                  className={`inline-flex min-h-9 items-center gap-2 rounded-md border px-2.5 font-mono text-xs max-md:min-h-11 ${on ? 'border-[var(--accent-solid)] bg-[var(--accent-soft)]' : 'border-[var(--border-strong)]'} ${FOCUS}`}
                >
                  <span
                    className="size-4 rounded border border-[var(--border-strong)]"
                    style={{ backgroundColor: hex }}
                  />
                  {hex}
                </button>
              );
            })}
          </div>
        </div>
      )}
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <TextField
            label={t('core.client_brand.hex')}
            hint={item ? undefined : t('core.client_brand.hex_paste')}
            dir="ltr"
            autoComplete="off"
            spellCheck={false}
            className="font-mono"
            placeholder={t('core.client_brand.hex_example')}
            value={text}
            onChange={(event) => setText(event.target.value)}
            error={tried && list.length === 0 ? t('core.client_brand.hex_wrong') : errors.hex}
          />
        </div>
        <input
          type="color"
          aria-label={t('core.client_brand.pick_color')}
          value={list[0] ?? GRAY}
          onChange={(event) => setText(event.target.value.toUpperCase())}
          className={`mt-[26px] h-[38px] w-12 shrink-0 cursor-pointer rounded-md border border-[var(--border-strong)] p-1 ${FOCUS}`}
        />
      </div>
      {many ? (
        <div className="space-y-2 text-sm">
          <p>{t('core.client_brand.many_colors', { count: list.length })}</p>
          <div className="flex h-10 overflow-hidden rounded-md border border-[var(--border-subtle)]">
            {list.map((hex) => (
              <span key={hex} className="flex-1" style={{ backgroundColor: hex }} />
            ))}
          </div>
        </div>
      ) : (
        <>
          <div className="grid gap-4 sm:grid-cols-2">
            <TextField
              label={t('core.client_brand.color_name')}
              placeholder={t('core.client_brand.color_example')}
              autoComplete="off"
              maxLength={160}
              value={now.name}
              onChange={(event) => setNow({ ...now, name: event.target.value })}
            />
            <SelectField
              label={t('core.client_brand.role')}
              value={now.role}
              onChange={(event) => setNow({ ...now, role: event.target.value as Color['role'] })}
            >
              {ROLES.map((one) => (
                <option key={one} value={one}>
                  {t(`core.client_brand.role_${one}`)}
                </option>
              ))}
            </SelectField>
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <TextField
              label={t('core.client_brand.cmyk')}
              dir="ltr"
              autoComplete="off"
              placeholder="45, 74, 85, 63"
              maxLength={40}
              value={now.cmyk}
              onChange={(event) => setNow({ ...now, cmyk: event.target.value })}
            />
            <TextField
              label={t('core.client_brand.pantone')}
              dir="ltr"
              autoComplete="off"
              placeholder={t('core.client_brand.pantone_example')}
              maxLength={40}
              value={now.pantone}
              onChange={(event) => setNow({ ...now, pantone: event.target.value })}
            />
          </div>
          <p className={`text-xs ${MUTED}`}>{t('core.client_brand.print_help')}</p>
        </>
      )}
    </FormDrawer>
  );
}

export function RulesDrawer({ brand, onClose }: DrawerProps) {
  const { seen, save, processing, errors } = useChange(brand, 'rules', onClose);
  const { rules } = seen.sections;
  const first = { room: rules.room, min: rules.min, never: rules.never.join('\n') };
  const [now, setNow] = useState(first);

  return (
    <FormDrawer
      title={t('core.client_brand.rules_title')}
      submitLabel={t('core.records.save')}
      processing={processing}
      dirty={!same(now, first)}
      onClose={onClose}
      onSubmit={() => save({ ...now, never: linesOf(now.never) })}
    >
      <Refused text={errors.form} />
      <TextField
        label={t('core.client_brand.room_label')}
        placeholder={t('core.client_brand.room_example')}
        maxLength={160}
        value={now.room}
        onChange={(event) => setNow({ ...now, room: event.target.value })}
      />
      <TextField
        label={t('core.client_brand.min')}
        placeholder={t('core.client_brand.min_example')}
        maxLength={160}
        value={now.min}
        onChange={(event) => setNow({ ...now, min: event.target.value })}
      />
      <TextAreaField
        label={t('core.client_brand.never')}
        hint={t('core.client_brand.rule_per_line')}
        placeholder={t('core.client_brand.never_example')}
        rows={5}
        value={now.never}
        onChange={(event) => setNow({ ...now, never: event.target.value })}
      />
    </FormDrawer>
  );
}

const PHOTOS = ['png', 'jpg', 'webp', 'gif'];

export function StyleDrawer({ brand, onClose }: DrawerProps) {
  const { seen, save, processing, errors } = useChange(brand, 'style', () => {
    keep();
    onClose();
  });
  const first = seen.sections.style;
  const [now, setNow] = useState(first);
  const [link, setLink] = useState({ name: '', url: '' });
  const [wrong, setWrong] = useState('');
  const { pieces, add, remove, error, busy, ids, keep } = usePieces(
    seen.files,
    filesOf(first.refs, seen.files.files),
    PHOTOS,
    t('core.client_brand.photo_kinds'),
  );
  /** What is written, with the link that the person did not add yet. */
  const whole = () => {
    const url = link.url.trim();
    if (!url) return now;
    if (!/^https:\/\/[^\s/.]+\.\S+$/i.test(url)) {
      setWrong(t('core.files.link_wrong'));

      return;
    }

    return { ...now, links: [...now.links, { name: link.name.trim() || new URL(url).hostname, url }] };
  };

  return (
    <FormDrawer
      title={t('core.client_brand.style')}
      submitLabel={t('core.records.save')}
      processing={processing || busy}
      dirty={!same(now, first) || !same(ids, first.refs) || !!link.url}
      onClose={onClose}
      onSubmit={() => {
        const next = whole();
        if (next) save({ ...next, refs: ids });
      }}
    >
      <Refused text={errors.form} />
      <TextAreaField
        label={t('core.client_brand.style_how')}
        placeholder={t('core.client_brand.style_how_example')}
        rows={4}
        value={now.how}
        onChange={(event) => setNow({ ...now, how: event.target.value })}
      />
      <TextAreaField
        label={t('core.client_brand.style_avoid')}
        placeholder={t('core.client_brand.style_avoid_example')}
        rows={3}
        value={now.avoid}
        onChange={(event) => setNow({ ...now, avoid: event.target.value })}
      />
      {seen.files.stored && (
        <div className="space-y-2">
          <p className="text-sm font-medium">{t('core.client_brand.refs')}</p>
          {pieces.some(({ picture }) => picture) && (
            <ul className="grid grid-cols-3 gap-2">
              {pieces
                .filter(({ picture }) => picture)
                .map(({ key, id, name, picture }) => (
                  <li key={key} className="relative overflow-hidden rounded-md">
                    <img
                      src={picture}
                      alt={name}
                      className={`aspect-[4/3] w-full object-cover ${id ? '' : 'opacity-50'}`}
                    />
                    <span className="absolute end-1 top-1 rounded-md bg-[var(--surface-base)]">
                      <IconButton label={t('core.client_brand.remove', { name })} onClick={() => remove(key)}>
                        <IconX />
                      </IconButton>
                    </span>
                  </li>
                ))}
            </ul>
          )}
          <PieceLines pieces={pieces.filter(({ picture }) => !picture)} onRemove={remove} />
          <Pick
            label={t('core.client_brand.refs')}
            text={t('core.client_brand.send_images')}
            accept={[...PHOTOS, 'jpeg']}
            multiple
            onPick={add}
          />
          <Wrong>{error}</Wrong>
        </div>
      )}
      <div className="space-y-3 border-t border-[var(--border-subtle)] pt-5">
        <div>
          <p className="text-sm font-medium">{t('core.client_brand.links')}</p>
          <p className={`text-xs ${MUTED}`}>{t('core.client_brand.links_help')}</p>
        </div>
        {now.links.length > 0 && (
          <ul className={LINES}>
            {now.links.map((one, at) => (
              <li key={`${one.url}-${at}`} className="flex items-center gap-2 py-1 ps-3 pe-1 text-sm">
                <span className="min-w-0 flex-1 truncate">
                  {one.name}
                  <bdi dir="ltr" className={`ms-2 text-xs ${MUTED}`}>
                    {new URL(one.url).hostname}
                  </bdi>
                </span>
                <IconButton
                  label={t('core.client_brand.remove', { name: one.name })}
                  onClick={() => setNow({ ...now, links: now.links.filter((other) => other !== one) })}
                >
                  <IconX />
                </IconButton>
              </li>
            ))}
          </ul>
        )}
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField
            label={t('core.client_brand.link_name')}
            placeholder={t('core.client_brand.link_example')}
            maxLength={160}
            value={link.name}
            onChange={(event) => setLink({ ...link, name: event.target.value })}
          />
          <TextField
            label={t('core.client_brand.link_url')}
            type="url"
            dir="ltr"
            placeholder={WEB}
            value={link.url}
            error={wrong || errors.url}
            onChange={(event) => {
              setWrong('');
              setLink({ ...link, url: event.target.value });
            }}
          />
        </div>
        <Button
          onClick={() => {
            const next = whole();
            if (!next || !link.url.trim()) return;
            setNow(next);
            setLink({ name: '', url: '' });
          }}
        >
          {t('core.client_brand.link_add')}
        </Button>
      </div>
    </FormDrawer>
  );
}

export function VoiceDrawer({ brand, onClose }: DrawerProps) {
  const { seen, save, processing, errors } = useChange(brand, 'voice', onClose);
  const { voice } = seen.sections;
  const first = {
    people: voice.people,
    traits: voice.traits.join(', '),
    how: voice.how,
    say: voice.say.join('\n'),
    avoid: voice.avoid.join('\n'),
    never: voice.never.join('\n'),
    good: voice.good.length > 0 ? voice.good : [''],
  };
  const [now, setNow] = useState(first);
  const area = (name: 'how' | 'say' | 'avoid' | 'never') => ({
    value: now[name],
    onChange: (event: { target: { value: string } }) => setNow({ ...now, [name]: event.target.value }),
  });

  return (
    <FormDrawer
      title={t('core.client_brand.voice')}
      submitLabel={t('core.records.save')}
      processing={processing}
      dirty={!same(now, first)}
      onClose={onClose}
      onSubmit={() =>
        save({
          people: now.people,
          traits: linesOf(now.traits.replace(/[,;]/g, '\n')),
          how: now.how,
          say: linesOf(now.say),
          avoid: linesOf(now.avoid),
          never: linesOf(now.never),
          good: now.good.map((one) => one.trim()).filter(Boolean),
        })
      }
    >
      <Refused text={errors.form} />
      <TextField
        label={t('core.client_brand.people_label')}
        placeholder={t('core.client_brand.people_example')}
        maxLength={500}
        value={now.people}
        onChange={(event) => setNow({ ...now, people: event.target.value })}
      />
      <TextField
        label={t('core.client_brand.traits')}
        placeholder={t('core.client_brand.traits_example')}
        hint={t('core.client_brand.traits_help')}
        value={now.traits}
        onChange={(event) => setNow({ ...now, traits: event.target.value })}
      />
      <TextAreaField
        label={t('core.client_brand.voice_how')}
        placeholder={t('core.client_brand.voice_how_example')}
        hint={t('core.client_brand.voice_how_help')}
        rows={6}
        {...area('how')}
      />
      <div className="grid gap-4 sm:grid-cols-2">
        <TextAreaField
          label={t('core.client_brand.say')}
          hint={t('core.client_brand.word_per_line')}
          rows={5}
          {...area('say')}
        />
        <TextAreaField
          label={t('core.client_brand.avoid')}
          hint={t('core.client_brand.word_per_line')}
          rows={5}
          {...area('avoid')}
        />
      </div>
      <TextAreaField
        label={t('core.client_brand.no_promise')}
        placeholder={t('core.client_brand.no_promise_example')}
        hint={t('core.client_brand.no_promise_help')}
        rows={4}
        {...area('never')}
      />
      <fieldset className="space-y-3 border-t border-[var(--border-subtle)] pt-5">
        <legend className="float-start text-sm font-medium">{t('core.client_brand.good')}</legend>
        <p className={`clear-both text-xs ${MUTED}`}>{t('core.client_brand.good_help')}</p>
        {now.good.map((one, at) => (
          <TextAreaField
            key={at}
            label={t('core.client_brand.good_text', { at: at + 1 })}
            rows={4}
            value={one}
            onChange={(event) =>
              setNow({ ...now, good: now.good.map((other, i) => (i === at ? event.target.value : other)) })
            }
          />
        ))}
        {now.good.length < 40 && (
          <Button onClick={() => setNow({ ...now, good: [...now.good, ''] })}>{t('core.client_brand.good_add')}</Button>
        )}
      </fieldset>
    </FormDrawer>
  );
}

export function MoreDrawer({ brand, onClose }: DrawerProps) {
  const { seen, save, processing, errors } = useChange(brand, 'more', () => {
    keep();
    onClose();
  });
  const fields = seen.fields ?? [];
  const [first] = useState(() => valuesOf(fields));
  const [custom, setCustom] = useState(first);
  const { guide } = seen.sections.more;
  const { pieces, add, remove, error, busy, ids, keep } = usePieces(
    seen.files,
    filesOf(guide ? [guide] : [], seen.files.files),
    ['pdf'],
    'PDF',
  );

  return (
    <FormDrawer
      title={t('core.client_brand.more')}
      submitLabel={t('core.records.save')}
      processing={processing || busy}
      dirty={!same(custom, first) || (ids[0] ?? '') !== guide}
      onClose={onClose}
      onSubmit={() => save({ guide: ids[0] ?? '' }, custom)}
    >
      <Refused text={errors.form} />
      {seen.files.stored && (
        <div className="space-y-2">
          <p className="text-sm font-medium">{t('core.client_brand.guide')}</p>
          <PieceLines pieces={pieces} onRemove={remove} />
          <Pick
            label={t('core.client_brand.guide')}
            text={t(pieces.length > 0 ? 'core.client_brand.swap' : 'core.client_brand.send_pdf')}
            accept={['pdf']}
            onPick={(files) => add(files, () => true)}
          />
          <Wrong>{error}</Wrong>
        </div>
      )}
      {fields.length > 0 && (
        <div className="grid gap-5 sm:grid-cols-2">
          <FormFields
            form={fields}
            fields={fields}
            values={custom}
            errors={errors}
            onChange={(name, value) => setCustom((now) => ({ ...now, [name]: value }))}
          />
        </div>
      )}
      <FieldsLink kind="core.brand" fields={fields} />
    </FormDrawer>
  );
}
