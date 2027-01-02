import type { PayWay } from './pay';

/** A way in which a record may be paid: sdk.PayOffer. The default is the service of the settings, or an empty text for nobody. */
export interface PayOffer {
  way: PayWay;
  name: string;
  default: string;
  options: PayTaker[];
}

/** A service that receives, and the account where it leaves the money: sdk.PayTaker. */
export interface PayTaker {
  id: string;
  name: string;
  place: string;
  placeName: string;
  /** The agency never chose it for this way, so nobody checked whether the account there is ready. */
  new: boolean;
}

/** What is checked: each way, with who receives it. */
export type Chosen = Partial<Record<PayWay, string>>;

/** Reads the text of an sdk.PayWays. A service that is not offered anymore gives its place to that of the settings. */
export function readWays(text: string, offers: PayOffer[]): Chosen {
  const said = new Map(
    text.split(',').map((one): [string, string] => {
      const [way, by = ''] = one.split(':');

      return [way, by];
    }),
  );
  const chosen: Chosen = {};
  for (const { way, default: usual, options } of offers) {
    const own = said.get(way);
    const by = text === '' || (said.has(way) && !options.some(({ id }) => id === own)) ? usual : own;
    if (by) chosen[way] = by;
  }

  return chosen;
}

/** Writes it again. What is the same as the settings is empty, so that it follows them when they change. */
export function writeWays(chosen: Chosen, offers: PayOffer[]): string {
  if (offers.every(({ way, default: usual }) => (chosen[way] ?? '') === usual)) return '';
  const all = offers.flatMap(({ way, default: usual }) => {
    const by = chosen[way];
    if (!by) return [];

    return [by === usual ? way : `${way}:${by}`];
  });

  return all.join(',') || 'none';
}
