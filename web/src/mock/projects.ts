/** Demo projects: the values.yaml of each on the three branches, and the project's display name. */
import type { BatchDeploy, CronWorkflow, Project, ProjectEnvironment } from '../types.ts'

const BRANCHES = ['PROD', 'UAT', 'PROD2'] // own first, then AZURE_VALUES_OTHER_BRANCHES

/** One values.yaml batch deploy per job, as the own branch declares it. */
const deployOf = (w: CronWorkflow): BatchDeploy => ({
  imageId: w.images[0]?.imageId, experimentId: w.experimentId, runId: `run-${w.name.length}`, limit: w.limit,
  enabled: !w.suspended, cron: w.schedules[0], input: w.input, output: w.output,
})

/**
 * The project on the three branches, with a few differences: UAT already runs a
 * newer image and experiment for some, PROD2 lacks some projects, has a job
 * switched off, and one file could not be read.
 */
export function environments(project: Project, index: number, jobs: CronWorkflow[]): ProjectEnvironment[] | undefined {
  if (project.key === 'BELGE_SINIFLANDIRMA') return BRANCHES.map((name) => ({ name, own: name === 'PROD', state: 'unknown', deployCount: 0 }))
  const own = jobs.map(deployOf).map((d, i) => ({ ...d, image: jobs[i].images[0] && { ...jobs[i].images[0] } }))
  const branch = (name: string): ProjectEnvironment => {
    const absent = (state: ProjectEnvironment['state']): ProjectEnvironment => ({ name, own: name === 'PROD', state, deployCount: 0 })
    if (project.key === 'ESKI_KAMPANYA') return absent('absent')
    if (project.key === 'ESKI_RAPOR') return { name, own: name === 'PROD', state: 'present', deployCount: 1, deploys: [{ imageId: '3e9a7c15', experimentId: 'exp-eski-rapor', cron: '0 3 1 * *', enabled: false }] }
    if (project.key === 'YENI_SKOR_MODEL') return name === 'UAT' ? { name, own: false, state: 'present', deployCount: 1, deploys: [{ imageId: 'b7e2a91c', experimentId: 'exp-yeni', cron: '0 5 * * *', enabled: true, input: { database: 'ORNEK_GIRDI', schema: 'dbo', table: 'YENI_SKOR_GIRDI' }, output: { database: 'ORNEK_SKOR', schema: 'MLOPS', table: 'YENI_SKOR_SKOR' } }] } : absent('absent')
    if (name === 'PROD') return { name, own: true, state: 'present', deployCount: own.length, deploys: own, ...(index === 6 ? { stale: true } : {}) }
    if (name === 'PROD2' && index % 4 === 1) return absent('absent')
    if (name === 'PROD2' && index === 2) return absent('error')
    const deploys = own.map(({ image: _image, ...d }, i): BatchDeploy => name === 'UAT' && index % 3 === 0 && i === 0
      ? { ...d, imageId: 'f91c0de7', experimentId: `${d.experimentId}-v2` }
      : name === 'PROD2' && index % 4 === 3 && i === 0 ? { ...d, enabled: false } : d)
    if (name === 'UAT' && index === 4) deploys.push({ imageId: '5d0e77aa', experimentId: 'exp-deneme', cron: '0 12 * * 1-5', enabled: true, input: { database: 'ORNEK_GIRDI', schema: 'dbo', table: 'DENEME_GIRDI' }, output: { database: 'ORNEK_SKOR', schema: 'MLOPS', table: 'DENEME_SKOR' } })
    return { name, own: false, state: 'present', deployCount: deploys.length, deploys }
  }
  return BRANCHES.map(branch)
}

/** "kredi-skor" → "Kredi Skor" */
export const projectName = (namespace: string) => namespace.split('-').map((word) => word.charAt(0).toLocaleUpperCase('tr-TR') + word.slice(1)).join(' ')
