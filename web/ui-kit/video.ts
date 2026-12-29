/** A video of another site. The server reads the same addresses in internal/core/reviews/video.go, and both follow the cases of testdata/videos.json. */
export interface Video {
  url: string;
  embed: string;
  site: 'youtube' | 'vimeo';
  tall: boolean;
}

function tube(id: string, fits: boolean, tall = false): Video | undefined {
  if (!fits || !/^[\w-]{11}$/.test(id)) return undefined;

  return {
    url: tall ? `https://www.youtube.com/shorts/${id}` : `https://www.youtube.com/watch?v=${id}`,
    embed: `https://www.youtube-nocookie.com/embed/${id}`,
    site: 'youtube',
    tall,
  };
}

function vimeo(id: string, key: string, fits: boolean): Video | undefined {
  if (!fits || !/^\d{6,12}$/.test(id) || (key && !/^[0-9a-f]{8,20}$/.test(key))) return undefined;

  return {
    url: `https://vimeo.com/${id}${key && `/${key}`}`,
    embed: `https://player.vimeo.com/video/${id}${key && `?h=${key}`}`,
    site: 'vimeo',
    tall: false,
  };
}

/** Reads the address of a video of YouTube or of Vimeo, or returns undefined for anything else. */
export function videoOf(address: string): Video | undefined {
  const text = address.trim();
  let link: URL;
  try {
    link = new URL(text.includes('://') ? text : `https://${text}`);
  } catch {
    return undefined;
  }
  if (!/^https?:$/.test(link.protocol) || link.username || link.password || link.port) return undefined;
  const parts = link.pathname.replace(/^\/+|\/+$/g, '').split('/');
  const [first, second = ''] = parts;
  switch (link.hostname) {
    case 'youtu.be':
      return tube(first, parts.length === 1);
    case 'youtube.com':
    case 'www.youtube.com':
    case 'm.youtube.com':
    case 'www.youtube-nocookie.com':
      if (first === 'watch') return tube(link.searchParams.get('v') ?? '', parts.length === 1);
      if (first === 'shorts') return tube(second, parts.length === 2, true);
      return tube(second, parts.length === 2 && (first === 'embed' || first === 'live'));
    case 'vimeo.com':
    case 'www.vimeo.com':
      return vimeo(first, second, parts.length < 3);
    case 'player.vimeo.com':
      return vimeo(second, link.searchParams.get('h') ?? '', parts.length === 2 && first === 'video');
  }

  return undefined;
}
