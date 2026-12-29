import { expect, test } from 'vite-plus/test';
import cases from './testdata/videos.json';
import { videoOf } from './video';

test.each(cases)('reads $from as the server does', ({ from, url, site, tall, embed }) => {
  const video = videoOf(from);
  expect(video?.url ?? '').toBe(url);
  if (url) expect(video).toEqual({ url, site, tall: tall ?? false, embed });
});
