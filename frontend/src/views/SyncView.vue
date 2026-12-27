<script setup lang="ts">
import { computed, onMounted, onUnmounted } from 'vue'
import { ArrowRightLeft, CircleAlert, Database, Loader2, Pause, Play, Square } from '@lucide/vue'
import Button from '../components/ui/button/Button.vue'
import { Progress } from '../components/ui/progress'
import { ScrollArea } from '../components/ui/scroll-area'
import { Select, SelectContent, SelectTrigger, SelectValue } from '../components/ui/select'
import SelectItem from '../components/ui/CustomSelectItem.vue'
import SectionCard from '../components/app/SectionCard.vue'
import ToggleRow from '../components/app/ToggleRow.vue'
import EmptyState from '../components/app/EmptyState.vue'
import { accountOptions, refreshCredentials } from '../stores/credentials'
import {
  syncStatus, syncPhase, syncSource, syncTargets, syncHistoryCount, isSyncRunning,
  loadSyncSettings, startSyncPolling, stopSyncPolling,
  setSyncSource, setSyncTargets, startSync, pauseSync, resumeSync, cancelSync, clearSyncHistory,
} from '../stores/sync'
import { formatBytes } from '../utils/format'

onMounted(async () => {
  await refreshCredentials()
  await loadSyncSettings()
  startSyncPolling()
})
onUnmounted(stopSyncPolling)

const otherAccounts = computed(() =>
  accountOptions.value.filter(a => a.toLowerCase() !== syncSource.value.toLowerCase()),
)

const canStart = computed(() =>
  !isSyncRunning.value && !!syncSource.value && syncTargets.value.length > 0,
)

function isTarget(email: string) {
  return syncTargets.value.some(t => t.toLowerCase() === email.toLowerCase())
}

function toggleTarget(email: string, on: boolean) {
  const rest = syncTargets.value.filter(t => t.toLowerCase() !== email.toLowerCase())
  void setSyncTargets(on ? [...rest, email] : rest)
}

const percent = computed(() => {
  const s = syncStatus.value
  if (s.total <= 0) return syncPhase.value === 'done' ? 100 : 0
  return Math.min(100, Math.round(((s.finished + s.failed) / s.total) * 100))
})

const phaseLabel = computed(() => {
  switch (syncPhase.value) {
    case 'listing': return 'Reading the source library…'
    case 'syncing': return syncStatus.value.listingDone ? 'Copying files…' : 'Copying files… (still reading the library)'
    case 'paused': return 'Paused'
    case 'done': return 'Finished'
    case 'cancelled': return 'Cancelled'
    case 'failed': return 'Stopped by an error'
    default: return 'Ready'
  }
})

function stepLabel(step: string) {
  return step === 'downloading' ? 'Downloading' : step === 'hashing' ? 'Checking' : 'Uploading'
}

function fileProgress(done: number, total: number) {
  return total > 0 ? Math.min(100, Math.round((done / total) * 100)) : 0
}
</script>

<template>
  <div class="flex h-full flex-col">
    <ScrollArea class="min-h-0 flex-1">
      <div class="mx-auto flex max-w-xl flex-col gap-3 p-4 sm:max-w-2xl">
        <EmptyState
          v-if="accountOptions.length < 2"
          :icon="ArrowRightLeft"
          title="Add a second account"
          hint="Syncing copies the files of one Google Photos account to other accounts, so you need at least two accounts."
        />

        <template v-else>
          <SectionCard
            title="Accounts"
            :icon="ArrowRightLeft"
            hint="Every file of the source account is copied to each target account. A file is downloaded once into a temp folder, uploaded to every target, then deleted."
          >
            <div class="flex flex-col gap-1.5">
              <span class="text-xs text-muted-foreground">Copy from</span>
              <Select
                :model-value="syncSource"
                :disabled="isSyncRunning"
                @update:model-value="(v: unknown) => setSyncSource(String(v))"
              >
                <SelectTrigger>
                  <SelectValue placeholder="Choose the source account" />
                </SelectTrigger>
                <SelectContent class="max-h-64">
                  <SelectItem
                    v-for="a in accountOptions"
                    :key="a"
                    :value="a"
                    class="text-[13px]"
                  >
                    <span class="truncate">{{ a }}</span>
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div class="flex flex-col">
              <span class="text-xs text-muted-foreground">Copy to</span>
              <p
                v-if="!syncSource"
                class="py-2 text-[13px] text-muted-foreground"
              >
                Choose the source account first.
              </p>
              <ToggleRow
                v-for="a in otherAccounts"
                :key="a"
                :title="a"
                :model-value="isTarget(a)"
                :disabled="isSyncRunning || !syncSource"
                @update:model-value="(v: boolean) => toggleTarget(a, v)"
              />
            </div>
          </SectionCard>

          <SectionCard
            title="Sync"
            :icon="Loader2"
          >
            <div class="flex items-center justify-between text-[13px]">
              <span class="font-medium">{{ phaseLabel }}</span>
              <span
                v-if="syncStatus.total > 0"
                class="text-muted-foreground"
              >
                {{ syncStatus.finished + syncStatus.failed }} / {{ syncStatus.total }}{{ syncStatus.listingDone ? '' : '+' }} files
              </span>
            </div>
            <Progress :model-value="percent" />

            <div class="grid grid-cols-4 gap-2 text-center text-[12px]">
              <div class="rounded-2xl bg-background/50 p-2">
                <div class="text-base font-semibold">
                  {{ syncStatus.copied }}
                </div>
                <div class="text-muted-foreground">
                  Copied
                </div>
              </div>
              <div class="rounded-2xl bg-background/50 p-2">
                <div class="text-base font-semibold">
                  {{ syncStatus.existed }}
                </div>
                <div class="text-muted-foreground">
                  Already there
                </div>
              </div>
              <div class="rounded-2xl bg-background/50 p-2">
                <div class="text-base font-semibold">
                  {{ syncStatus.skipped }}
                </div>
                <div class="text-muted-foreground">
                  Done before
                </div>
              </div>
              <div class="rounded-2xl bg-background/50 p-2">
                <div class="text-base font-semibold">
                  {{ syncStatus.failed }}
                </div>
                <div class="text-muted-foreground">
                  Failed
                </div>
              </div>
            </div>

            <p class="text-[12px] text-muted-foreground">
              All numbers count files, not uploads. “Done before” files were synced earlier and are not in the total.
            </p>

            <ul
              v-if="syncStatus.active?.length"
              class="flex flex-col gap-2"
            >
              <li
                v-for="f in syncStatus.active"
                :key="f.mediaKey"
                class="flex flex-col gap-1 rounded-2xl bg-background/50 p-2.5"
              >
                <div class="flex items-center justify-between gap-2 text-[12.5px]">
                  <span class="truncate font-medium">{{ f.fileName }}</span>
                  <span class="shrink-0 text-muted-foreground">
                    {{ stepLabel(f.step) }}<template v-if="f.target"> → {{ f.target }}</template>
                  </span>
                </div>
                <Progress
                  v-if="f.total > 0 && f.step !== 'hashing'"
                  :model-value="fileProgress(f.done, f.total)"
                  class="h-1.5"
                />
                <span
                  v-if="f.total > 0 && f.step !== 'hashing'"
                  class="text-[11px] text-muted-foreground"
                >{{ formatBytes(f.done) }} / {{ formatBytes(f.total) }}</span>
              </li>
            </ul>

            <p
              v-if="syncStatus.error"
              class="flex items-start gap-2 rounded-2xl bg-destructive/15 p-2.5 text-[12.5px] text-destructive"
            >
              <CircleAlert
                :size="15"
                class="mt-0.5 shrink-0"
              />
              {{ syncStatus.error }}
            </p>

            <div class="flex gap-2">
              <Button
                v-if="!isSyncRunning"
                class="flex-1"
                :disabled="!canStart"
                @click="startSync"
              >
                <Play />
                {{ syncPhase === 'done' || syncPhase === 'cancelled' || syncPhase === 'failed' ? 'Sync again' : 'Start sync' }}
              </Button>
              <template v-else>
                <Button
                  v-if="syncPhase !== 'paused'"
                  variant="secondary"
                  class="flex-1"
                  @click="pauseSync"
                >
                  <Pause />
                  Pause
                </Button>
                <Button
                  v-else
                  class="flex-1"
                  @click="resumeSync"
                >
                  <Play />
                  Resume
                </Button>
                <Button
                  variant="destructive"
                  @click="cancelSync"
                >
                  <Square />
                  Cancel
                </Button>
              </template>
            </div>
            <p class="text-[12px] text-muted-foreground">
              Files already copied are remembered, so closing the app and syncing again never downloads them twice.
            </p>
          </SectionCard>

          <SectionCard
            v-if="syncStatus.failures?.length"
            title="Failed files"
            :icon="CircleAlert"
            hint="These are retried the next time you sync."
          >
            <ul class="flex flex-col gap-1.5">
              <li
                v-for="f in syncStatus.failures"
                :key="f.mediaKey + f.error"
                class="rounded-2xl bg-background/50 p-2.5 text-[12px]"
              >
                <div class="truncate font-medium">
                  {{ f.fileName }}
                </div>
                <div class="text-muted-foreground">
                  {{ f.error }}
                </div>
              </li>
            </ul>
          </SectionCard>

          <SectionCard
            title="Sync history"
            :icon="Database"
          >
            <div class="flex items-center justify-between gap-2 text-[13px]">
              <span class="text-muted-foreground">
                {{ syncHistoryCount }} file{{ syncHistoryCount === 1 ? '' : 's' }} remembered
              </span>
              <Button
                variant="secondary"
                size="sm"
                :disabled="isSyncRunning || syncHistoryCount === 0"
                @click="clearSyncHistory"
              >
                Clear
              </Button>
            </div>
          </SectionCard>
        </template>
      </div>
    </ScrollArea>
  </div>
</template>
