import './rich.css';
import { useLayoutEffect, useRef } from 'react';

/**
 * A rich text for reading. The server has cleaned it (sdk.Rich), so it has no script, no style, and no
 * class. The Content Security Policy refuses a style that comes in the HTML, so the colors go in later.
 */
export function RichText({ html }: { html: string }) {
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    box.current?.querySelectorAll<HTMLElement>('[data-ink]').forEach((element) => {
      element.style.setProperty('--ink', element.dataset.ink ?? '');
    });
  }, [html]);

  return <div ref={box} dir="auto" className="rich" dangerouslySetInnerHTML={{ __html: html }} />;
}
