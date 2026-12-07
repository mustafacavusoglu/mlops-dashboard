import type { Navigate, Page } from '../lib/useRoute'
import type { Litellm } from './access'
import { Keys } from './Keys'
import { LitellmModels } from './Models'
import { LitellmOverview } from './Overview'
import { Tags } from './Tags'
import { Teams } from './Teams'
import { Users } from './Users'

type LitellmPage = Extract<Page, `litellm${string}`>

export const LITELLM_TEXT: Record<LitellmPage, { title: string; subtitle: string }> = {
  litellm: { title: 'LiteLLM', subtitle: 'Hangi model hangi anahtarda, anahtarların etiketleri ve takımları (salt okunur)' },
  'litellm-keys': { title: 'LiteLLM anahtarları', subtitle: 'Sanal anahtarlar, etkin model erişimleri ve etiketleri' },
  'litellm-models': { title: 'LiteLLM modelleri', subtitle: 'Model deployment’ları ve onlara erişen anahtarlar' },
  'litellm-teams': { title: 'LiteLLM takımları', subtitle: 'Takımların model erişimi ve anahtarları' },
  'litellm-users': { title: 'LiteLLM kullanıcıları', subtitle: 'Kullanıcılar, takımları ve anahtarları' },
  'litellm-tags': { title: 'LiteLLM etiketleri', subtitle: 'Anahtar, takım ve model etiketleri' },
}

export const isLitellmPage = (page: Page) => page.startsWith('litellm')

export function LitellmApp({ lite, page, filter, navigate }: { lite: Litellm; page: Page; filter: string; navigate: Navigate }) {
  // Enterprise-only lists fail on open-source LiteLLM; that is expected, not an error to show.
  const problems = Object.entries(lite.errors).filter(([, error]) => !/enterprise/i.test(error))
  const props = { lite, filter, navigate }
  return <>
    {problems.map(([list, error]) => <div key={list} className="notice notice-warning" role="status"><strong>LiteLLM {list}:</strong> {error}</div>)}
    {page === 'litellm-keys' ? <Keys {...props} />
      : page === 'litellm-models' ? <LitellmModels {...props} />
      : page === 'litellm-teams' ? <Teams {...props} />
      : page === 'litellm-users' ? <Users {...props} />
      : page === 'litellm-tags' ? <Tags {...props} />
      : <LitellmOverview lite={lite} navigate={navigate} />}
  </>
}
