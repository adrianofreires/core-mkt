// The part of the browser that works with the pages closed (EM-98). It only shows what the server sent, and opens it. It
// keeps nothing, and answers no request of a page.
const ICON = '/icon/192';

self.addEventListener('install', () => self.skipWaiting());
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()));

self.addEventListener('push', (event) => {
  let message = {};
  try {
    message = event.data.json();
  } catch {
    // A browser that receives something has to show something, and this server sends nothing else.
  }
  event.waitUntil(show(message));
});

async function show({ title = '', body = '', same = '', count = 1, tag = '', url = '', all = '' }) {
  const before = tag ? await self.registration.getNotifications({ tag }) : [];
  const total = before.reduce((sum, one) => sum + ((one.data && one.data.count) || 1), count);

  return self.registration.showNotification(title || self.location.hostname, {
    body: total > 1 && same ? `${body}\n${same.replace('{count}', String(total))}` : body,
    icon: ICON,
    tag,
    renotify: tag !== '',
    data: { count: total, url: total > 1 ? all : url },
  });
}

self.addEventListener('notificationclick', (event) => {
  event.notification.close();
  event.waitUntil(open((event.notification.data && event.notification.data.url) || self.registration.scope));
});

// A page that is already open may have something half written, so the subject opens in a new one.
function open(url) {
  const to = new URL(url, self.location.origin);

  return self.clients.openWindow(to.origin === self.location.origin ? to.href : self.registration.scope);
}
