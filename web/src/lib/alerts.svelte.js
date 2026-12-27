// Alerts for one sensor as shared reactive state: the bell and the dialog read it.
import { safeStorage } from './storage.js'
import { readAlerts, writeAlerts, pushSupport, sendAlerts, subscribe, revoke } from './alerts.js'

export function createAlertStore({ key, lang, storage = safeStorage() }) {
  let record = $state.raw(readAlerts(storage))
  const set = (next) => {
    writeAlerts(next, storage)
    record = next
  }

  // One change at a time: a button tapped twice must not let an older request finish last.
  let queue = Promise.resolve()
  const serial = (fn) => {
    const run = queue.then(() => {
      if (storage) record = readAlerts(storage) // another tab may have changed it
      return fn()
    })
    queue = run.catch(() => {})
    return run
  }

  async function put({ sensorId, limits, quiet }) {
    const sub = await subscribe(key)
    const { p256dh, auth } = sub.toJSON().keys
    const body = { endpoint: sub.endpoint, p256dh, auth, sensorId, lang, limits, quiet }
    if (record && record.endpoint !== sub.endpoint) body.replaces = record.endpoint
    const res = await sendAlerts('PUT', body)
    if (!res.ok) {
      if (!record) await sub.unsubscribe()
      throw new Error(`alerts: ${res.status}`)
    }
    set({ endpoint: sub.endpoint, sensorId, lang, limits, quiet })
  }

  async function off() {
    if (!record) return
    const { endpoint } = record
    // Off for the reader at once. The record stays until the server confirms, so the next visit tries again.
    set({ ...record, off: true })
    if (await revoke(endpoint)) set(null)
  }

  return {
    get on() { return record !== null && !record.off },
    // The last settings, also after a failed delete, so the form opens on them.
    get settings() { return record },

    // Call it from a tap: the browser asks for permission only then.
    async save(settings) {
      if (await Notification.requestPermission() !== 'granted') throw new Error('alerts: no permission')
      return serial(() => put(settings))
    },
    off: () => serial(off),

    // Runs on load: makes the server agree with the page's language and the browser's subscription.
    // A PUT restarts the alert state on the server, so it goes out only for a real difference.
    sync: () => serial(async () => {
      if (!record) return
      if (record.off || pushSupport() !== 'ok' || Notification.permission !== 'granted') return off()
      const { endpoint } = await subscribe(key)
      if (endpoint !== record.endpoint || lang !== record.lang) await put(record)
    }),

    test: () => serial(async () => {
      const res = await sendAlerts('POST', { endpoint: record.endpoint }, '/test')
      if (res.status === 404) set(null) // the server dropped the record, so the alerts are off
      if (!res.ok) throw new Error(`alerts: ${res.status}`)
    }),
  }
}
