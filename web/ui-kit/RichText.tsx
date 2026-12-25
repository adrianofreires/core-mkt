import './rich.css';
import { useLayoutEffect, useRef } from 'react';

/**
 * A rich text for reading. The server has cleaned it (sdk.Rich), so it has no script, no style, and no
 * class. The Content Security Policy refuses a style that comes in the HTML, so the colors go in later.
 */
export function RichText({
  html,
  me,
}: {
  html: string;
  /** Whoever reads it, for the calls of a comment. */ me?: string;
}) {
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    box.current?.querySelectorAll<HTMLElement>('[data-ink]').forEach((element) => {
      element.style.setProperty('--ink', element.dataset.ink ?? '');
    });
    box.current?.querySelectorAll<HTMLElement>('[data-mention]').forEach((element) => {
      element.toggleAttribute('data-me', element.dataset.mention === me);
    });
  }, [html, me]);

  return <div ref={box} dir="auto" className={me ? 'rich talk' : 'rich'} dangerouslySetInnerHTML={{ __html: html }} />;
}
