/** Demo batch jobs (CronWorkflows): schedule, run history, pods, images and tables. */
import { DAY, HOUR, MINUTE, iso } from './common.ts'
import { BATCH_SEEDS, TEAMS } from './seeds.ts'
import type { CronWorkflow, RunSummary } from '../types.ts'

/** Next fire time for the simple cron forms used above (minute/hour fields only). */
function nextRun(schedule: string, now: number): number {
  const [minute, hour] = schedule.split(' ')
  const matches = (field: string, value: number) =>
    field === '*' || (field.startsWith('*/') ? value % Number(field.slice(2)) === 0 : Number(field) === value)
  const start = Math.ceil(now / MINUTE) * MINUTE
  for (let t = start; t < start + 8 * DAY; t += MINUTE) {
    const date = new Date(t)
    if (matches(minute, date.getMinutes()) && matches(hour, date.getHours())) return t
  }
  return start + DAY
}

function buildHistory(random: () => number, count: number, start: number, intervalMs: number, failRate: number): RunSummary[] {
  return Array.from({ length: count }, (_, i) => {
    const startedAt = start - i * intervalMs
    const failed = random() < failRate
    return {
      name: `run-${Math.floor(startedAt / MINUTE).toString(36)}`,
      phase: failed ? (random() < 0.3 ? 'Error' : 'Failed') : 'Succeeded',
      startedAt: iso(startedAt),
      finishedAt: iso(startedAt + (4 + random() * 40) * MINUTE),
    }
  })
}

export function buildCronWorkflow([namespace, name, schedule]: (typeof BATCH_SEEDS)[number], index: number, random: () => number, now: number): CronWorkflow {
  const suspended = index === 13
  const running = index % 6 === 1
  const failing = index === 2 || index === 9 || index === 16
  const missingImage = index === 4 || index === 11
  const neverRan = index === 18
  const interval = schedule.startsWith('*/') ? Number(schedule.split(' ')[0].slice(2)) * MINUTE
    : schedule.split(' ')[1].startsWith('*/') ? Number(schedule.split(' ')[1].slice(2)) * HOUR : DAY

  const history = neverRan ? [] : buildHistory(random, 6 + (index % 5), now - interval * (running ? 0.02 : 0.4), interval, 0.12)
  if (history[0]) history[0] = { ...history[0], phase: failing ? 'Failed' : 'Succeeded' }
  if (running && history[0]) history[0] = { ...history[0], phase: 'Running', finishedAt: undefined }
  const latest = history[0]
  const imageId = `${(index * 7919).toString(16)}a${(index * 104729).toString(16)}`

  const podPhase = latest?.phase === 'Running' ? 'Running' : latest?.phase === 'Succeeded' ? 'Succeeded' : 'Failed'
  return {
    namespace, name, schedules: [schedule],
    timezone: index % 5 === 0 ? 'UTC (assumed)' : 'Europe/Istanbul',
    suspended,
    active: running,
    lastScheduledAt: latest?.startedAt,
    nextScheduledAt: suspended ? undefined : iso(nextRun(schedule, now)),
    scheduleError: index % 5 === 0 ? 'timezone unset; next run assumes UTC' : undefined,
    history,
    lastRun: latest && {
      ...latest,
      scheduledAt: latest.startedAt,
      createdAt: latest.startedAt,
      pods: [
        { name: `${latest.name}-hazirlik`, phase: 'Succeeded', ready: 0, containers: 1, restarts: 0, containerStates: ['main: Terminated (Completed)'] },
        {
          name: `${latest.name}-skorlama`, phase: podPhase, ready: podPhase === 'Running' ? 1 : 0, containers: 1, restarts: 0,
          containerStates: [podPhase === 'Running' ? 'main: Running' : podPhase === 'Failed' ? 'main: Terminated (Error)' : 'main: Terminated (Completed)'],
        },
      ],
    },
    images: [{
      reference: `nexus.example.com/mlops/app-${namespace}/${name}:${imageId}`,
      imageId,
      url: `https://nexus.example.com/repository/docker-internal/v2/mlops/app-${namespace}/manifests/${imageId}`,
      status: missingImage ? 'missing' : 'exist',
      checkedAt: iso(now - (index + 1) * 13 * MINUTE),
    }],
    team: TEAMS[namespace],
    // most templates name their tables in env values; some read them elsewhere
    // one template names its tables in two places: the server sends none of them
    ...(index === 7 ? { tablesUnclear: true } : index % 5 === 4 ? {} : tables(name)),
    experimentId: `exp-${(index * 37 + 11).toString(36)}`,
    ...(index % 3 === 0 ? { limit: String(50_000 * (index + 1)) } : {}),
  }
}

/** The invented input and output table of a demo job. */
const tables = (name: string): Pick<CronWorkflow, 'input' | 'output'> => ({
  input: { server: 'sqlprod01.ic.example', database: 'ORNEK_GIRDI', schema: 'dbo', table: `${name.replaceAll('-', '_').toUpperCase()}_GIRDI` },
  output: { server: 'sqldw02.ic.example', database: 'ORNEK_SKOR', schema: 'MLOPS', table: `${name.replaceAll('-', '_').toUpperCase()}_SKOR` },
})
