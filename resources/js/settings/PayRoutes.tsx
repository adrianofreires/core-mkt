import { useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, SelectField, currencyName, formatList, t } from '../../../web/ui-kit';
import { useIdentityCheck } from '../components/IdentityCheck';
import { FormDrawer } from '../records/FormDrawer';
import { CARD, H2, MUTED } from '../records/look';
import type { PayWay } from '../records/paying/pay';

/** Who receives one way to pay in some currencies: gateways.Route. */
export interface Route {
  company: string;
  companyName: string;
  way: PayWay;
  currencies: string[];
  /** The connections that may receive it. */
  options: string[];
  /** One of them, or an empty text for nobody. */
  gateway: string;
}

interface PayRoutesProps {
  path: string;
  routes: Route[];
  /** The name of the service of a connection. */
  nameOf: (connection: string) => string;
  /** What a way costs there. */
  costOf: (connection: string, way: PayWay) => string;
}

const keyOf = ({ way, currencies }: Route) => `${way}_${currencies[0]}`;

/** The name of a way, with the currencies only when the same way has more than one answer. */
function labelOf(route: Route, all: Route[]) {
  const way = t(`core.pay.way_${route.way}`);
  if (all.filter((one) => one.way === route.way).length === 1) return way;

  return t('core.gateways.route_in', {
    way,
    currencies: formatList(route.currencies.map((code) => currencyName(code))),
  });
}

/** Who receives each way to pay, for each company of the agency (EM-157). */
export function PayRoutes({ path, routes, nameOf, costOf }: PayRoutesProps) {
  const [changing, setChanging] = useState<Route[]>();
  const companies = [...new Set(routes.map(({ company }) => company))].map((id) =>
    routes.filter(({ company }) => company === id),
  );
  if (companies.length === 0) return null;

  return (
    <section className={`${CARD} space-y-4 p-5 text-sm`}>
      <div className="space-y-1">
        <h3 className={H2}>{t('core.gateways.routes')}</h3>
        <p className={MUTED}>{t('core.gateways.routes_about')}</p>
      </div>
      {companies.map((mine) => (
        <div key={mine[0].company} className="space-y-4 border-t border-[var(--border-subtle)] pt-4">
          {companies.length > 1 && <h4 className="font-medium">{mine[0].companyName}</h4>}
          <dl className="grid gap-x-6 gap-y-2 sm:grid-cols-[12rem_minmax(0,1fr)]">
            {mine.map((route) => (
              <div key={keyOf(route)} className="contents">
                <dt className={MUTED}>{labelOf(route, mine)}</dt>
                <dd className="mb-2 min-w-0 break-words sm:mb-0">
                  {route.gateway ? nameOf(route.gateway) : t('core.gateways.route_nobody')}
                </dd>
              </div>
            ))}
          </dl>
          <Button onClick={() => setChanging(mine)}>
            {t('core.gateways.routes_change')}
            {companies.length > 1 && <span className="sr-only">: {mine[0].companyName}</span>}
          </Button>
        </div>
      ))}
      {changing && (
        <RoutesDrawer
          path={path}
          routes={changing}
          nameOf={nameOf}
          costOf={costOf}
          onClose={() => setChanging(undefined)}
        />
      )}
    </section>
  );
}

function RoutesDrawer({ path, routes, nameOf, costOf, onClose }: PayRoutesProps & { onClose: () => void }) {
  const [chosen, setChosen] = useState(() => Object.fromEntries(routes.map((one) => [keyOf(one), one.gateway])));
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const { attempt, dialog } = useIdentityCheck();
  const send = () =>
    attempt((onError) =>
      router.put(
        path,
        {
          company: routes[0].company,
          routes: routes.map((one) => ({
            way: one.way,
            currencies: one.currencies,
            gateway: chosen[keyOf(one)],
          })),
        },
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
    );

  return (
    <>
      <FormDrawer
        title={t('core.gateways.routes')}
        submitLabel={t('core.records.save')}
        processing={busy}
        dirty={routes.some((one) => chosen[keyOf(one)] !== one.gateway)}
        onSubmit={send}
        onClose={onClose}
      >
        {errors.routes && (
          <p role="alert" className="text-sm text-[var(--status-danger)]">
            {errors.routes}
          </p>
        )}
        {routes.map((route) => {
          const key = keyOf(route);
          const now = chosen[key];

          return (
            <SelectField
              key={key}
              label={labelOf(route, routes)}
              hint={now ? costOf(now, route.way) : t('core.gateways.route_nobody_help')}
              value={now}
              error={errors[key]}
              onChange={(event) => setChosen({ ...chosen, [key]: event.target.value })}
            >
              {route.options.map((id) => (
                <option key={id} value={id}>
                  {nameOf(id)}
                </option>
              ))}
              <option value="">{t('core.gateways.route_nobody')}</option>
            </SelectField>
          );
        })}
        <p className={`text-xs ${MUTED}`}>{t('core.gateways.routes_automatic')}</p>
      </FormDrawer>
      {dialog}
    </>
  );
}
