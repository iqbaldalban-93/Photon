import { ref, computed } from 'vue'
import { ConfigManager, SyncService, SyncStatus } from '../../bindings/app/backend'
import { reportError } from '../utils/errors'

export const syncStatus = ref<SyncStatus>(SyncStatus.createFrom({ phase: 'idle' }))
export const syncSource = ref('')
export const syncTargets = ref<string[]>([])
export const syncThreads = ref(2)
export const syncHistoryCount = ref(0)

const ACTIVE_PHASES = ['listing', 'syncing', 'paused']

export const syncPhase = computed<string>(() => String(syncStatus.value.phase))

export const isSyncRunning = computed(() => ACTIVE_PHASES.includes(syncPhase.value))

let timer: ReturnType<typeof setInterval> | null = null

export async function refreshSyncStatus() {
  try {
    syncStatus.value = await SyncService.GetSyncStatus()
    if (!isSyncRunning.value) {
      syncHistoryCount.value = await SyncService.GetSyncHistoryCount()
    }
  } catch (error) {
    console.error('Failed to read sync status:', error)
  }
}

export async function loadSyncSettings() {
  const config = await ConfigManager.GetConfig()
  syncSource.value = config.syncSource || ''
  syncTargets.value = config.syncTargets || []
  syncThreads.value = config.syncThreads || 2
  syncHistoryCount.value = await SyncService.GetSyncHistoryCount()
}

export function startSyncPolling() {
  stopSyncPolling()
  void refreshSyncStatus()
  timer = setInterval(() => { void refreshSyncStatus() }, 800)
}

export function stopSyncPolling() {
  if (timer) clearInterval(timer)
  timer = null
}

export async function setSyncSource(email: string) {
  try {
    await SyncService.SetSyncSource(email)
    await loadSyncSettings()
  } catch (error) {
    reportError(error, 'Could not set the source account')
  }
}

export async function setSyncTargets(emails: string[]) {
  try {
    await SyncService.SetSyncTargets(emails)
    await loadSyncSettings()
  } catch (error) {
    reportError(error, 'Could not set the target accounts')
  }
}

export async function setSyncThreads(n: number) {
  try {
    await SyncService.SetSyncThreads(n)
    syncThreads.value = n
  } catch (error) {
    reportError(error, 'Could not change the number of threads')
  }
}

export async function startSync() {
  try {
    await SyncService.StartSync()
    await refreshSyncStatus()
  } catch (error) {
    reportError(error, 'Could not start the sync')
  }
}

export async function pauseSync() {
  await SyncService.PauseSync()
  await refreshSyncStatus()
}

export async function resumeSync() {
  await SyncService.ResumeSync()
  await refreshSyncStatus()
}

export async function cancelSync() {
  await SyncService.CancelSync()
  await refreshSyncStatus()
}

export async function clearSyncHistory() {
  try {
    await SyncService.ClearSyncHistory()
    syncHistoryCount.value = 0
  } catch (error) {
    reportError(error, 'Could not clear the sync history')
  }
}
