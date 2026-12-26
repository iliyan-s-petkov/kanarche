// Push alerts only. No fetch handler: nothing on the site is cached here.
self.addEventListener('push', (event) => {
  const { title, body, url, tag } = event.data.json()
  // renotify: a newer alert for the same metric replaces the older one and still makes itself heard.
  event.waitUntil(self.registration.showNotification(title, {
    body, tag, renotify: !!tag, icon: '/static/icon-192.png', data: { url },
  }))
})

self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  const url = new URL(event.notification.data?.url || '/', self.location.origin)
  if (url.origin === self.location.origin) event.waitUntil(self.clients.openWindow(url.href))
})
