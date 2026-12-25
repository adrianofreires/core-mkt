const EVERY = 30_000;
// Back on the tab, unless the page is that new.
const SOON = 5_000;
// Someone who is typing or moving something is not interrupted.
const STILL = 3_000;
// Nobody is there: asking on would also keep the session of an empty chair alive.
const AWAY = 15 * 60_000;
// Changes that come together are one question.
const TOLD = 1_000;

interface Moment {
  now: number;
  /** When the page last asked. */
  asked: number;
  /** When the person last touched it. */
  touched: number;
  /** The person has just come back to the tab. */
  back: boolean;
  /** The server said that something changed. */
  told?: boolean;
}

/** Whether it is time to ask the server for what others changed. */
export const isDue = ({ now, asked, touched, back, told }: Moment): boolean =>
  now - asked >= (told ? TOLD : back ? SOON : EVERY) && now - touched >= (back ? 0 : STILL) && now - touched < AWAY;
