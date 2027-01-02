import { useState } from 'react';
import { Link, router } from '@inertiajs/react';
import {
  Button,
  CheckboxField,
  Dialog,
  IconAlert,
  Notice,
  SelectField,
  Status,
  Tag,
  TextField,
  formatDate,
  formatList,
  formatMoney,
  moduleText,
  t,
  type StatusTone,
} from '../../../web/ui-kit';
import { useIdentityCheck } from '../components/IdentityCheck';
import { FormDrawer } from '../records/FormDrawer';
import { CARD, H2, MUTED } from '../records/look';
import type { PayWay } from '../records/paying/pay';
import { PayRoutes, type Route } from '../settings/PayRoutes';
import { SettingsLayout } from '../settings/SectionLayout';

const PATH = '/app/settings/payments';

/** A service that the agency may connect, whose texts are of its module. */
interface Gateway {
  id: string;
  module: string;
  name: string;
  ways: PayWay[];
  currencies: string[];
  /** It has a second key, for the browser of the client. */
  public: boolean;
  /** It takes an invoice in another currency than that of the account. */
  exchanges: boolean;
}

interface Connected {
  id: string;
  provider: string;
  test: boolean;
  place: string;
  /** Whose key it is. */
  name: string;
  document: string;
  /** It refuses the key, it does not warn the system, or it has not answered for hours. */
  problem: '' | 'key' | 'silent' | 'quiet';
  /** The service does not let this account charge again what a client allows (EM-155). */
  keepsOff: boolean;
}

interface Check {
  id: string;
  provider: string;
  client: string;
  href: string;
  gross: number;
  currency: string;
  paidOn: string;
  why: string;
}

interface Place {
  id: string;
  name: string;
  company: string;
  currency: string;
}

interface Found {
  name: string;
  document: string;
  test: boolean;
}

interface SettingsPaymentsProps {
  /** The currencies of the agency. */
  currencies: string[];
  gateways: Gateway[];
  desk: { connected: Connected[]; checks: Check[]; places: Place[]; routes: Route[] };
  /** The server has pages for the clients. */
  portal: boolean;
  /** Whose key it is, just after somebody tried it. */
  found: Found | null;
}

type Doing =
  { what: 'connect'; gateway: Gateway } | { what: 'change' | 'renew' | 'stop'; gateway: Gateway; one: Connected };

/** How a connection is, and its color. */
const STATES: Record<Connected['problem'], [tone: StatusTone, text: Parameters<typeof t>[0], ink: string]> = {
  '': ['positive', 'core.gateways.on', ''],
  silent: ['warning', 'core.gateways.on_silent', 'text-[var(--status-warning)]'],
  quiet: ['warning', 'core.gateways.on_quiet', 'text-[var(--status-warning)]'],
  key: ['danger', 'core.gateways.on_key', 'text-[var(--status-danger)]'],
};

const textOf = (gateway: Gateway, name: string) => moduleText(`${gateway.module}.gateway.${gateway.id}_${name}`);

/** The services that receive money on the internet, so that an invoice becomes paid on its own (EM-149). */
export default function SettingsPayments({ currencies, gateways, desk, portal, found }: SettingsPaymentsProps) {
  const [doing, setDoing] = useState<Doing>();
  const close = () => setDoing(undefined);
  const gatewayOf = (connection: string) => {
    const provider = desk.connected.find(({ id }) => id === connection)?.provider;

    return gateways.find(({ id }) => id === provider);
  };
  const nameOf = (id: string) => gateways.find((one) => one.id === id)?.name ?? id;

  return (
    <SettingsLayout help={t('core.gateways.help')}>
      {!portal && <Notice tone="warning">{t('core.gateways.portal_closed')}</Notice>}
      {desk.checks.length > 0 && <Checks checks={desk.checks} nameOf={nameOf} />}
      {desk.connected.length === 0 && (
        <p className="rounded-lg bg-[var(--surface-subtle)] p-5 text-start text-sm">{t('core.gateways.worth')}</p>
      )}
      <PayRoutes
        path={`${PATH}/routes`}
        routes={desk.routes}
        nameOf={(id) => gatewayOf(id)?.name ?? id}
        costOf={(id, way) => textOf(gatewayOf(id)!, `cost_${way}`)}
      />
      {gateways.map((gateway) => {
        const places = desk.places.filter(({ currency }) => gateway.currencies.includes(currency));
        const mine = desk.connected.filter(({ provider }) => provider === gateway.id);
        const left = places.some(
          ({ company }) => !mine.some(({ place }) => places.find(({ id }) => id === place)?.company === company),
        );

        return (
          <section key={gateway.id} className={`${CARD} space-y-4 p-5 text-sm`}>
            <div className="space-y-1">
              <h3 className={H2}>{gateway.name}</h3>
              <p className={MUTED}>{textOf(gateway, 'about')}</p>
            </div>
            {mine.map((one) => (
              <Connection
                key={one.id}
                one={one}
                gateway={gateway}
                place={desk.places.find(({ id }) => id === one.place)}
                ways={gateway.ways.filter((way) => desk.routes.some((to) => to.gateway === one.id && to.way === way))}
                onDo={(what) => setDoing({ what, gateway, one })}
              />
            ))}
            {mine.length === 0 && <Status tone="neutral">{t('core.gateways.on_not')}</Status>}
            {mine.length === 0 && (
              <ul className="list-disc space-y-1 ps-5">
                {gateway.ways.map((way) => (
                  <li key={way}>{textOf(gateway, `cost_${way}`)}</li>
                ))}
              </ul>
            )}
            {places.length === 0 ? (
              <p className={MUTED}>
                {t('core.gateways.needs_place', {
                  currencies: formatList(gateway.currencies.filter((one) => currencies.includes(one))),
                })}
              </p>
            ) : (
              left && (
                <Button
                  variant={mine.length > 0 ? 'secondary' : 'primary'}
                  onClick={() => setDoing({ what: 'connect', gateway })}
                >
                  {t(mine.length > 0 ? 'core.gateways.connect_other' : 'core.gateways.connect', { name: gateway.name })}
                </Button>
              )
            )}
          </section>
        );
      })}
      <section className={`${CARD} space-y-1 p-5 text-sm`}>
        <h3 className={H2}>{t('core.gateways.yours')}</h3>
        <p className={MUTED}>{t('core.gateways.yours_about')}</p>
      </section>
      {doing?.what === 'connect' && (
        <ConnectDrawer
          gateway={doing.gateway}
          places={desk.places}
          found={found}
          takenBy={(place, way) => {
            const company = desk.places.find(({ id }) => id === place)?.company;
            const now = desk.routes.find(
              (to) =>
                to.way === way &&
                to.gateway &&
                to.companyName === company &&
                to.currencies.some((code) => doing.gateway.currencies.includes(code)),
            );

            return now && gatewayOf(now.gateway)?.name;
          }}
          onClose={close}
        />
      )}
      {doing?.what === 'change' && (
        <ChangeDrawer gateway={doing.gateway} one={doing.one} places={desk.places} onClose={close} />
      )}
      {doing?.what === 'renew' && <RenewDrawer gateway={doing.gateway} one={doing.one} onClose={close} />}
      {doing?.what === 'stop' && <StopDialog gateway={doing.gateway} one={doing.one} onClose={close} />}
    </SettingsLayout>
  );
}

interface ConnectionProps {
  one: Connected;
  gateway: Gateway;
  place?: Place;
  /** What it receives now. */
  ways: PayWay[];
  onDo: (what: 'change' | 'renew' | 'stop') => void;
}

function Connection({ one, gateway, place, ways, onDo }: ConnectionProps) {
  const [tone, state, ink] = STATES[one.problem];
  const facts = [
    ...(one.name || one.document
      ? [[t('core.gateways.account'), [one.name, one.document].filter(Boolean).join(', ')]]
      : []),
    [
      t('core.gateways.receives'),
      ways.length > 0 ? formatList(ways.map((way) => t(`core.pay.way_${way}`))) : t('core.gateways.receives_nothing'),
    ],
    [t('core.gateways.place'), place ? placeName(place) : t('core.gateways.place_gone')],
  ];

  return (
    <div className="space-y-4 border-t border-[var(--border-subtle)] pt-4">
      <p className="flex flex-wrap items-center gap-3">
        <Status tone={tone}>{t(state)}</Status>
        {one.test && <Tag name={t('core.gateways.test')} />}
      </p>
      {one.test && <p className={MUTED}>{t('core.gateways.test_help')}</p>}
      {one.problem && (
        <p className="flex items-start gap-2">
          <IconAlert className={`mt-0.5 size-4 shrink-0 ${ink}`} />
          <span>{t(`core.gateways.problem_${one.problem}`, { name: gateway.name })}</span>
        </p>
      )}
      {one.keepsOff && <p className={MUTED}>{textOf(gateway, 'keeps_off')}</p>}
      <dl className="grid gap-x-6 gap-y-2 sm:grid-cols-[12rem_minmax(0,1fr)]">
        {facts.map(([name, value]) => (
          <div key={name} className="contents">
            <dt className={MUTED}>{name}</dt>
            <dd className="mb-2 min-w-0 break-words sm:mb-0">{value}</dd>
          </div>
        ))}
      </dl>
      <div className="flex flex-wrap gap-2">
        <Button onClick={() => onDo('change')}>{t('core.gateways.change')}</Button>
        <Button variant={one.problem === 'key' ? 'primary' : 'ghost'} onClick={() => onDo('renew')}>
          {t('core.gateways.renew')}
        </Button>
        <Button variant="ghost" onClick={() => onDo('stop')}>
          {t('core.gateways.stop')}
        </Button>
      </div>
    </div>
  );
}

const placeName = ({ name, company }: Place) => (company ? `${name} (${company})` : name);

function Checks({ checks, nameOf }: { checks: Check[]; nameOf: (id: string) => string }) {
  const [busy, setBusy] = useState(false);

  return (
    <section className={`${CARD} space-y-3 p-5 text-sm`}>
      <h3 className={H2}>{t('core.gateways.checks', { count: checks.length })}</h3>
      <p className={MUTED}>{t('core.gateways.checks_about')}</p>
      <ul className="divide-y divide-[var(--border-subtle)] border-t border-[var(--border-subtle)]">
        {checks.map((one) => (
          <li key={one.id} className="flex flex-wrap items-center justify-between gap-3 py-3">
            <div className="min-w-0 space-y-1 break-words">
              <p className="font-medium">
                <bdi>{one.client}</bdi>, {formatMoney(one.gross, one.currency)}
              </p>
              <p className={`text-xs ${MUTED}`}>
                {t('core.gateways.check_paid', { date: formatDate(one.paidOn), name: nameOf(one.provider) })}
              </p>
              <p>{moduleText(one.why)}</p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Link href={one.href} className="inline-flex min-h-9 items-center px-2 underline underline-offset-4">
                {t('core.gateways.check_open')}
              </Link>
              <Button
                variant="ghost"
                disabled={busy}
                onClick={() =>
                  router.delete(`${PATH}/checks/${one.id}`, {
                    preserveScroll: true,
                    onStart: () => setBusy(true),
                    onFinish: () => setBusy(false),
                  })
                }
              >
                {t('core.gateways.check_done')}
              </Button>
            </div>
          </li>
        ))}
      </ul>
    </section>
  );
}

/** The account that receives, which both a new connection and its changes ask for. */
function usePlace(gateway: Gateway, places: Place[], one?: Connected) {
  const fits = places.filter(({ currency }) => gateway.currencies.includes(currency));
  // The account of a bank is the usual mistake here, so only one with the name of the service is chosen beforehand.
  const usual = fits.find((fit) =>
    one ? fit.id === one.place : fit.name.toLowerCase().includes(gateway.name.toLowerCase()),
  );
  const [place, setPlace] = useState(usual?.id ?? '');
  const [errors, setErrors] = useState<Record<string, string>>({});
  const field = (
    <>
      <SelectField
        label={t('core.gateways.place')}
        hint={t('core.gateways.place_help', { name: gateway.name })}
        value={place}
        error={errors.place}
        onChange={(event) => setPlace(event.target.value)}
      >
        {!place && <option value="">{t('core.gateways.place_choose')}</option>}
        {fits.map((fit) => (
          <option key={fit.id} value={fit.id}>
            {placeName(fit)}
          </option>
        ))}
      </SelectField>
      {gateway.exchanges && (
        <p className={`text-xs ${MUTED}`}>{t('core.gateways.exchanges', { name: gateway.name })}</p>
      )}
    </>
  );

  return { place, field, errors, setErrors };
}

function KeyField({ value, error, onChange }: { value: string; error?: string; onChange: (key: string) => void }) {
  return (
    <TextField
      label={t('core.gateways.key')}
      hint={t('core.gateways.key_help')}
      dir="ltr"
      type="password"
      autoComplete="off"
      spellCheck={false}
      maxLength={500}
      value={value}
      error={error}
      onChange={(event) => onChange(event.target.value)}
    />
  );
}

interface ConnectDrawerProps {
  gateway: Gateway;
  places: Place[];
  found: Found | null;
  /** The name of the service that receives a way today, in the company of a place. */
  takenBy: (place: string, way: PayWay) => string | undefined;
  onClose: () => void;
}

/** Two steps: the key, which the service checks, and then what to do with it. */
function ConnectDrawer({ gateway, places, found, takenBy, onClose }: ConnectDrawerProps) {
  const [key, setKey] = useState('');
  const [publicKey, setPublicKey] = useState('');
  const [tried, setTried] = useState(false);
  const [busy, setBusy] = useState(false);
  const { place, field, errors, setErrors } = usePlace(gateway, places);
  const [picked, setPicked] = useState<Partial<Record<PayWay, boolean>>>({});
  // A card costs more and the money takes weeks, so nobody starts with it without choosing it, nor takes a way from another service.
  const ways = gateway.ways.filter(
    (way) => picked[way] ?? (gateway.ways.length === 1 || (way !== 'card' && !takenBy(place, way))),
  );
  const { attempt, dialog } = useIdentityCheck();
  const whose = tried ? found : null;
  const send = () =>
    attempt((onError) => {
      const options = {
        preserveScroll: true,
        preserveState: true,
        onStart: () => setBusy(true),
        onFinish: () => setBusy(false),
        onError: (wrong: Record<string, string>) => {
          setErrors(wrong);
          if (wrong.key || wrong.public) setTried(false);
          onError(wrong);
        },
      };
      if (whose)
        router.post(
          `${PATH}/${gateway.id}`,
          { secrets: { key }, public: publicKey, place, ways },
          { ...options, onSuccess: onClose },
        );
      else {
        router.post(
          `${PATH}/${gateway.id}/key`,
          { secrets: { key }, public: publicKey },
          {
            ...options,
            onSuccess: () => {
              setErrors({});
              setTried(true);
            },
          },
        );
      }
    });

  return (
    <>
      <FormDrawer
        title={t('core.gateways.connect', { name: gateway.name })}
        submitLabel={t(whose ? 'core.gateways.connect_run' : 'core.gateways.try')}
        processing={busy}
        blocked={!key.trim() || (gateway.public && !publicKey.trim())}
        dirty={key !== '' || publicKey !== ''}
        onSubmit={send}
        onClose={onClose}
      >
        {whose ? (
          <>
            <div className="space-y-1 rounded-md bg-[var(--surface-subtle)] p-4 text-sm" role="status">
              <p>{t(whose.name || whose.document ? 'core.gateways.works' : 'core.gateways.works_only')}</p>
              {(whose.name || whose.document) && (
                <p className="font-medium break-words">{[whose.name, whose.document].filter(Boolean).join(', ')}</p>
              )}
              {whose.test && <p>{t('core.gateways.test_help')}</p>}
            </div>
            {field}
            <fieldset className="space-y-3">
              <legend className="mb-2 text-sm font-medium">{t('core.gateways.ways')}</legend>
              {gateway.ways.map((way) => {
                const name = takenBy(place, way);

                return (
                  <CheckboxField
                    key={way}
                    label={t(`core.pay.way_${way}`)}
                    hint={[
                      name && t('core.gateways.takes_from', { name, other: gateway.name }),
                      textOf(gateway, `cost_${way}`),
                    ]
                      .filter(Boolean)
                      .join(' ')}
                    checked={ways.includes(way)}
                    onChange={(event) => setPicked({ ...picked, [way]: event.target.checked })}
                  />
                );
              })}
              {errors.ways && (
                <p role="alert" className="text-xs text-[var(--status-danger)]">
                  {errors.ways}
                </p>
              )}
            </fieldset>
            <p className={`text-xs ${MUTED}`}>{t('core.gateways.silence', { name: gateway.name })}</p>
          </>
        ) : (
          <>
            <div className="space-y-2 text-sm">
              <h3 className="font-medium">{t('core.gateways.how')}</h3>
              <ol className="list-decimal space-y-2 ps-5">
                {textOf(gateway, 'how')
                  .split('\n')
                  .map((step) => (
                    <li key={step}>{step}</li>
                  ))}
              </ol>
            </div>
            {gateway.public && (
              <TextField
                label={t('core.gateways.public')}
                hint={t('core.gateways.public_help')}
                dir="ltr"
                autoComplete="off"
                spellCheck={false}
                maxLength={500}
                value={publicKey}
                error={errors.public}
                onChange={(event) => setPublicKey(event.target.value)}
              />
            )}
            <KeyField value={key} error={errors.key} onChange={setKey} />
            <Notice tone="warning">{t('core.gateways.key_power')}</Notice>
          </>
        )}
      </FormDrawer>
      {dialog}
    </>
  );
}

function ChangeDrawer({
  gateway,
  one,
  places,
  onClose,
}: {
  gateway: Gateway;
  one: Connected;
  places: Place[];
  onClose: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const { place, field, setErrors } = usePlace(gateway, places, one);
  const { attempt, dialog } = useIdentityCheck();

  return (
    <>
      <FormDrawer
        title={t('core.gateways.change_title', { name: gateway.name })}
        submitLabel={t('core.records.save')}
        processing={busy}
        dirty={place !== one.place}
        onSubmit={() =>
          attempt((onError) =>
            router.put(
              `${PATH}/${one.id}`,
              { place },
              {
                preserveScroll: true,
                preserveState: true,
                onStart: () => setBusy(true),
                onFinish: () => setBusy(false),
                onSuccess: onClose,
                onError: (wrong) => {
                  setErrors(wrong);
                  onError(wrong);
                },
              },
            ),
          )
        }
        onClose={onClose}
      >
        {field}
      </FormDrawer>
      {dialog}
    </>
  );
}

function RenewDrawer({ gateway, one, onClose }: { gateway: Gateway; one: Connected; onClose: () => void }) {
  const [key, setKey] = useState('');
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const { attempt, dialog } = useIdentityCheck();

  return (
    <>
      <FormDrawer
        title={t('core.gateways.renew')}
        submitLabel={t('core.gateways.renew')}
        processing={busy}
        blocked={!key.trim()}
        dirty={key !== ''}
        onSubmit={() =>
          attempt((onError) =>
            router.put(
              `${PATH}/${one.id}/key`,
              { secrets: { key } },
              {
                preserveScroll: true,
                preserveState: true,
                onStart: () => setBusy(true),
                onFinish: () => setBusy(false),
                onSuccess: onClose,
                onError: (wrong) => {
                  setError(wrong.key);
                  onError(wrong);
                },
              },
            ),
          )
        }
        onClose={onClose}
      >
        <p className="text-sm">{t('core.gateways.renew_help', { name: gateway.name })}</p>
        <KeyField value={key} error={error} onChange={setKey} />
      </FormDrawer>
      {dialog}
    </>
  );
}

function StopDialog({ gateway, one, onClose }: { gateway: Gateway; one: Connected; onClose: () => void }) {
  const [busy, setBusy] = useState(false);
  const { attempt, dialog } = useIdentityCheck();

  return (
    <>
      <Dialog title={t('core.gateways.stop_ask', { name: gateway.name })} onClose={onClose}>
        <p className="text-sm">{t('core.gateways.stop_help')}</p>
        <p className="text-sm">{textOf(gateway, 'stays')}</p>
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          <Button
            variant="danger"
            disabled={busy}
            onClick={() =>
              attempt((onError) =>
                router.delete(`${PATH}/${one.id}`, {
                  preserveScroll: true,
                  preserveState: true,
                  onStart: () => setBusy(true),
                  onFinish: () => setBusy(false),
                  onSuccess: onClose,
                  onError,
                }),
              )
            }
          >
            {t('core.gateways.stop')}
          </Button>
        </div>
      </Dialog>
      {dialog}
    </>
  );
}
