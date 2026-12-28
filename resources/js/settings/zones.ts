import { currentLocale } from '../../../web/ui-kit';
import cities from './cities.json';

// The IDs of the time zones have no accents.
const CITIES: Record<string, string> = cities;

export interface Zone {
  id: string;
  /** The part of the world, as in its ID. */
  area: string;
  city: string;
}

export const zoneOf = (id: string): Zone => {
  const [area, ...places] = id.split('/');

  return {
    id,
    area,
    city:
      places
        .reverse()
        .map((place) => CITIES[place] ?? place.replaceAll('_', ' '))
        .join(', ') || id,
  };
};

/** The time zones that the browser knows, with the one in use, by city. */
export function zonesWith(current: string): Zone[] {
  return [...new Set([...Intl.supportedValuesOf('timeZone'), 'UTC', current])]
    .filter(Boolean)
    .map(zoneOf)
    .toSorted((a, b) => a.city.localeCompare(b.city, currentLocale()));
}

/** The time in a place now, such as 14:05. */
export function timeIn(zone: string): string {
  return new Intl.DateTimeFormat(currentLocale(), { timeZone: zone, hour: '2-digit', minute: '2-digit' }).format(
    new Date(),
  );
}

/** The day of the week and the time in a place now. */
export function clockIn(zone: string): string {
  return new Intl.DateTimeFormat(currentLocale(), {
    timeZone: zone,
    weekday: 'long',
    hour: '2-digit',
    minute: '2-digit',
  }).format(new Date());
}
