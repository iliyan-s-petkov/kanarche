// The alert record on this device and the browser side of web push. The reactive store is alerts.svelte.js.
import { safeStorage } from './storage.js'

export const ALERTS_KEY = 'kanarche:alerts'
const API = '/api/v1/alerts'

// { endpoint, sensorId, lang, limits, quiet, off? }. `off` marks a record the server has not confirmed deleting.
export function readAlerts(storage = safeStorage()) {
  try {
    const record = JSON.parse(storage?.getItem(ALERTS_KEY) ?? 'null')
    return typeof record?.endpoint === 'string' && record.limits ? record : null
  } catch {
    return null
  }
}

export function writeAlerts(record, storage = safeStorage()) {
  try {
    if (record === null) storage?.removeItem(ALERTS_KEY)
    else storage?.setItem(ALERTS_KEY, JSON.stringify(record))
  } catch {
    /* private mode, or a full quota: the alerts still work, this device forgets it has them */
  }
}

// 'ok', 'blocked', 'ios' or 'unsupported'. An iPhone has push only for a site opened from the Home Screen,
// and an iPad calls itself a Mac, so navigator.standalone is asked before the user agent.
export function pushSupport() {
  if ('serviceWorker' in navigator && 'PushManager' in globalThis && 'Notification' in globalThis) {
    return Notification.permission === 'denied' ? 'blocked' : 'ok'
  }
  return navigator.standalone === false || /iPhone|iPad/.test(navigator.userAgent) ? 'ios' : 'unsupported'
}

export function sendAlerts(method, body, path = '') {
  return fetch(API + path, { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
}

async function currentSubscription() {
  const reg = await navigator.serviceWorker?.getRegistration()
  return (await reg?.pushManager?.getSubscription()) ?? null
}

export async function subscribe(key) {
  await navigator.serviceWorker.register('/sw.js')
  const { pushManager } = await navigator.serviceWorker.ready
  const options = { userVisibleOnly: true, applicationServerKey: key }
  try {
    return await pushManager.subscribe(options)
  } catch (err) {
    // An old subscription made with another server key refuses the new one.
    if (err.name !== 'InvalidStateError') throw err
    await (await pushManager.getSubscription())?.unsubscribe()
    return pushManager.subscribe(options)
  }
}

// Ends the subscription in the browser and deletes the server's record. False when the server did not confirm.
export async function revoke(endpoint) {
  try {
    await (await currentSubscription())?.unsubscribe()
  } catch {
    /* the server's record still has to go */
  }
  try {
    return (await sendAlerts('DELETE', { endpoint })).ok
  } catch {
    return false
  }
}
