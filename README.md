# MLOps Monitor

MLOps ekibinin uygulamalarını tek adreste toplayan dashboard. Sol menü uygulama gruplarına ayrılır: **Model dashboard** (OpenShift’teki modeller ve batch işleri) ve **LiteLLM** (gateway’in anahtarları, modelleri ve etiketleri). Yeni bir uygulama, kendi `/api/<uygulama>` ucu ve menü grubuyla eklenir.

Model dashboard, OpenShift üzerinde çalışan LLM modellerini, ML modellerini ve batch (Argo CronWorkflow) işlerini tek ekranda izler. Sol menüden tür seçilir, üst bardan namespace filtrelenir (varsayılan: tüm namespace’ler). Seçili sayfa ve namespace URL’de tutulur (`#/batch?ns=kredi-skor`), bu yüzden filtreli görünüm link olarak paylaşılabilir.

| Sayfa | Kaynak | Sınıflandırma |
|---|---|---|
| LLM modelleri | `LLMInferenceService`, `InferenceService` | Her `LLMInferenceService` LLM’dir. `InferenceService`, `spec.predictor.model.runtime` ile bağlı olduğu `ServingRuntime` image’ı `LLM_RUNTIME_IMAGE_KEYWORDS` (ör. `vllm`) içeriyorsa LLM’dir. |
| ML modelleri | `InferenceService` | Runtime image’ı `ML_RUNTIME_IMAGE_KEYWORDS` (ör. `triton`) içeriyorsa ML’dir. İki listeye de uyan runtime LLM sayılır; hiçbirine uymayanlar gösterilmez. |
| Custom Serve | `InferenceService`, `ServingRuntime`, pod | Runtime image’ı LLM veya ML anahtar kelimelerine uymayan (ya da runtime’ı bulunamayan) tüm `InferenceService`’ler. |
| Batch modelleri | `CronWorkflow`, `Workflow`, pod | Cluster’daki **tüm** namespace’lerin CronWorkflow’ları, son Workflow’ları ve pod’ları. |

InferenceService, `spec.predictor.model.runtime` alanındaki adla aynı namespace’teki ServingRuntime’a bağlanır: türü runtime image’ı belirler, InferenceService GPU/MIG tanımlamıyorsa runtime container’larının kaynakları sayılır, adı verilen ServingRuntime yoksa model sorunlu görünür. Her şey OpenShift’ten okunur ve türler kaynaklardan çıkarılır; proje JSON’u yalnızca proje namespace’lerini verir. Her `InferenceService`’in pod’ları (`serving.kserve.io/inferenceservice` etiketi) hazır/restart bilgisiyle model satırında gösterilir.

**Projeler** sayfası proje JSON’undaki her projeyi cluster’da bulunanlarla yan yana gösterir: namespace var mı, kaç CronWorkflow, InferenceService ve pod bulundu. Kaynağı eksik projeler en üstte listelenir; böylece dashboard’da görünmeyen bir projenin nedeni (namespace yok, kaynak yok) açıkça görülür. Okunamayan proje kayıtları (ör. JSON object olmayan değer veya aynı namespace’e dönüşen iki anahtar) tüm listeyi bozmaz; atlanır ve kaynak durumunda listelenir.

**Filtreleme:** Her grafikteki çubuk, segment, donut dilimi ve KPI kartı tıklanınca o sayfanın listesini filtreler; Genel bakış’taki grafikler ilgili türün sayfasını o filtreyle açar (ör. Sağlık durumu → Batch · Sorunlu). Aktif filtreler listenin üstünde kaldırılabilir etiketler olarak görünür ve URL’de tutulur (`#/batch?ns=kredi-skor&f=critical`), bu yüzden filtreli görünüm link olarak paylaşılabilir.

**Ölçek planına uyum (KEDA + Thanos):** Zaman bazlı ölçeklenen (KEDA cron) LLM’ler için LLM sayfasında son 7 günün özeti bulunur: planına uyan model sayısı, ortalama ölçek artışı gecikmesi, hedefe hiç ulaşılamayan artışlar ve eksik/fazla GPU-saat. Tablo planına en az uyan modeli üstte gösterir; şu an hedefin altındaki modelin yanında nedeni yazar (ör. pod’un yerleştirilemediğine dair scheduler mesajı). Model detayında şu an hedefin altındaysa uyarı, son 7 günün KPI’ları, hedef (KEDA) ile sağlıklı replikayı üst üste çizen grafik (son 24 saat / son 7 gün; hedefin altı kırmızı, üstü sarı, olaylar sonucuyla etiketli: “↑3: 21 dk”, “↓2: 38 dk geç”, “ulaşılmadı”) ve olay tablosu vardır. `THANOS_URL` boşsa detayda yalnızca haftalık plan grafiği görünür.

Genel bakış sayfası tüm türlerin sayılarını, namespace dağılımını, sağlık durumunu ve “dikkat gerektirenler” listesini (hazır olmayan modeller, son çalışması başarısız olan veya image’ı Nexus’ta bulunmayan batch işleri) gösterir.

## LiteLLM

LiteLLM proxy’sini master key ile **salt okunur** gösterir: sunucu LiteLLM’e yalnızca sabit bir listedeki `GET` uç noktalarını çağırır (`/key/list`, `/v2/team/list`, `/user/list`, `/model/info`, `/tag/list`, `/v1/access_group`); master key tarayıcıya gitmez. Model deployment’larının `api_base` gibi upstream ayarları da sunucuda ayıklanır.

| Sayfa | Ne gösterir | Filtreler |
|---|---|---|
| Özet | Model başına, etiket başına ve takım başına anahtar sayısı; çubuğa tıklayınca anahtar listesi o filtreyle açılır | — |
| Anahtarlar | Anahtarın etkin model erişimi, etiketleri, takımı, durumu | model erişimi, erişim kapsamı, etiket, takım, kullanıcı, durum (aktif / engelli / süresi dolmuş / 7 günde bitiyor / kullanılamıyor = engelli veya süresi dolmuş) |
| Modeller | Deployment’lar ve her birine erişen anahtar sayısı | anahtarın erişimi (bir anahtarın kullanabildiği modeller), erişim grubu, etiket, sağlayıcı, mod, erişen takım |
| Etiketler | Anahtar, takım ve model etiketleri; her biri kaç yerde kullanılıyor | kullanıldığı yer |
| Takımlar, Kullanıcılar | Model erişimi, etiketler, anahtar ve üye sayıları | model erişimi, erişim kapsamı, etiket, takım, rol, durum |

**Etkin model erişimi** LiteLLM’in istek anındaki kuralıyla hesaplanır: anahtarın kendi model listesi, takımının listesiyle (takımı yoksa sahibi kullanıcınınkiyle) kesiştirilir. Boş liste kısıtlama yok demektir; `*` ve `all-proxy-models` tüm modeller, erişim grubu adı o grubun modelleri, `all-team-models` takımdan miras demektir. Kullanıcıda `no-default-models` varsa kişisel anahtarları hiçbir modeli kullanamaz. Kısıtlı bir anahtar ya da takım, unified access group’larındaki (`access_group_ids`, `/v1/access_group`) modelleri de kullanır. `openai/*` gibi bir joker, LiteLLM’deki gibi modelin adına uygulanır: ad `openai/...` ile başlıyorsa ya da LiteLLM’in model kayıtlarında tanınan bir adsa (ör. `gpt-4o`) eşleşir; `embed` gibi takma adlar eşleşmez.

Modellerdeki **etiketler**, LiteLLM’in yönlendirmede kullandığı modelin kendi `tags` alanıdır (`litellm_params.tags`). Kendi etiketi olmayan bir modelde, LiteLLM’in Tag ekranında o modele atanmış etiketler gösterilir (Tag ekranı düzenlemeleri modelin alanına yazılmaz). Tag ekranında model adıyla seçim, o adı taşıyan tüm deployment’ları kapsar; bu yüzden aynı adlı iki deployment’tan biri `default` ise o, kendi etiketiyle kalır. İsteklerle gelen dinamik harcama etiketleri (`User-Agent: ...` gibi) yalnızca bir anahtar, takım veya modelde kullanılıyorsa listelenir. **Erişen takım**, takımın model erişiminden hesaplanır (LiteLLM’in `access_via_team_ids` alanı yalnızca çağıranın kendi takımlarını içerir).

Veri, bir LiteLLM sayfası ilk açıldığında ve “Yenile”ye basıldığında çekilir; otomatik yenileme yoktur. Bir yükleme LiteLLM’e liste başına bir istek atar (sayfalı listelerde 100 kayıtta bir); yaklaşık 250 anahtarlık bir kurulumda ~8 istek. `/v1/access_group` olmayan eski LiteLLM sürümlerinde o liste hatasız boş kalır. Harcama kayıtları (`/spend/logs`) bilerek gösterilmez. Enterprise gerektiren listeler hata vermeden boş kalır.

LiteLLM sayfaları da Route’u görebilen herkese açıktır (bkz. [Ağ erişimi](#ağ-erişimi)): anahtar adları, etiketler, bütçeler ve anahtarların hash’leri görünür, ham anahtarlar görünmez.

## Performans

- Kubernetes verisi informer cache’inden okunur; tarayıcı isteği hiçbir zaman Kubernetes, Azure veya Nexus’u beklemez.
- CronWorkflow, Workflow, InferenceService, ServingRuntime, LLMInferenceService ve Namespace kaynakları cluster genelinde kaynak başına tek watch ile izlenir ve projelere bellekte filtrelenir. Yalnızca pod’lar proje namespace’lerinde ayrı ayrı izlenir.
- Cache’e alınan nesnelerden `managedFields` ve `last-applied-configuration` atılır; nesneler kopyalanmadan okunur.
- Nexus kontrolleri arka planda yapılır, sonuçlar `IMAGE_CACHE_TTL` boyunca cache’lenir ve eşzamanlılık `REGISTRY_CHECK_CONCURRENCY` ile sınırlanır.
- API yanıtı gzip ile, hash’li JS/CSS dosyaları build sırasında önceden sıkıştırılmış olarak ve `immutable` cache başlığıyla sunulur.
- Arayüz `UI_REFRESH_INTERVAL` aralığıyla yenilenir, sekme gizliyken yenilemeyi durdurur. Grafikler bağımlılıksız SVG/CSS bileşenleridir.

## Konfigürasyon

Ortama özgü bütün değerler `deploy/openshift.yaml` OpenShift Template’inin parametreleridir; template bunları `<APP_NAME>-config` ConfigMap’ine yazar, uygulama da `envFrom` ile okur. Kodda varsayılan değer yoktur; eksik veya hatalı anahtarlar açılışta tek bir hata mesajında listelenir ve servis başlamaz.

| Anahtar | Açıklama |
|---|---|
| `HTTP_ADDR`, `WEB_DIR` | Dinlenen adres ve arayüz dosyalarının dizini (`/app/web`). |
| `OPENSHIFT_CONSOLE_URL` | OpenShift web console adresi; kaynak adlarının yanındaki ↗ linkleri burada yeni sekmede açılır (`/k8s/ns/<namespace>/<group~version~Kind>/<ad>`). |
| `UI_REFRESH_INTERVAL` | Arayüzün yenileme aralığı (ör. `30s`). |
| `UPSTREAM_TIMEOUT` | Azure ve Nexus HTTP istek zaman aşımı. |
| `AZURE_REPO_URL`, `AZURE_REPO_BRANCH`, `AZURE_PROJECTS_PATH` | Proje JSON’unun Azure Repos konumu. |
| `PROJECT_REFRESH_INTERVAL` | Proje JSON’unun yenilenme aralığı. |
| `NEXUS_MANIFEST_URL_TEMPLATE` | `{namespace}` ve `{imageId}` içeren manifest URL şablonu. |
| `IMAGE_CACHE_TTL`, `REGISTRY_CHECK_CONCURRENCY` | Nexus sonuç cache süresi ve aynı anda yapılabilecek kontrol sayısı. |
| `THANOS_URL` | Ölçek geçmişi (plan ve gerçek replika) için Thanos querier adresi. Boşsa geçmiş kapalıdır; model detayında yalnızca haftalık plan görünür. |
| `LITELLM_URL`, `LITELLM_MASTER_KEY` | LiteLLM proxy adresi (ConfigMap) ve master key (Secret). İsteğe bağlıdır ama ikisi birlikte verilir; ikisi de boşsa LiteLLM sayfaları “ayarlı değil” uyarısı gösterir. `UPSTREAM_TIMEOUT` LiteLLM istekleri için de geçerlidir. |
| `LLM_RUNTIME_IMAGE_KEYWORDS`, `ML_RUNTIME_IMAGE_KEYWORDS` | Virgülle ayrılmış ServingRuntime image anahtar kelimeleri. |
| `GPU_RESOURCE_NAME` | GPU kaynak adı (ör. `nvidia.com/gpu`). |
| `MIG_RESOURCE_PREFIX` | MIG dilimi kaynak öneki (ör. `nvidia.com/mig-`); kalan kısım profil adıdır (`1g.5gb`, `3g.20gb`). |
| `CRONWORKFLOW_RESOURCE`, `WORKFLOW_RESOURCE`, `INFERENCE_SERVICE_RESOURCE`, `SERVING_RUNTIME_RESOURCE`, `LLM_INFERENCE_SERVICE_RESOURCE`, `SCALED_OBJECT_RESOURCE` | İzlenen API’ler, `group/version/resource` biçiminde. Cluster’daki CRD sürümü farklıysa buradan değiştirilir. |

Azure PAT ve LiteLLM master key Secret’tan okunur ve loglanmaz. Template Secret oluşturmaz, adına ve anahtarına göre başvurur (`AZURE_SECRET_NAME`/`AZURE_SECRET_KEY`, `LITELLM_SECRET_NAME`/`LITELLM_SECRET_KEY`). Böylece LiteLLM’in kendi master key Secret’ı da doğrudan kullanılabilir. Ayrı bir Secret istenirse:

```sh
oc create secret generic mlops-dashboard-secrets --from-literal=AZURE_TOKEN=<AZURE_PAT> --from-literal=LITELLM_MASTER_KEY=<LITELLM_MASTER_KEY> -n mlops-apps
```

### Proje JSON’u

```json
{
  "PAYMENTS_API": { "Serving": ["BATCH"] },
  "METIN_ANALIZ": { "Serving": ["BATCH"] }
}
```

Yalnızca proje key’leri kullanılır: key küçük harfe çevrilir ve `_` karakterleri `-` olur; sonuç namespace adıdır (`PAYMENTS_API` → `payments-api`). Değerlerin içeriği okunmaz. Azure geçici olarak erişilemezse son başarılı liste kullanılmaya devam eder ve kaynak “Sorunlu” görünür.

### Nexus image kontrolü

CronWorkflow spec’indeki her `image:` alanı okunur (container, script, sidecar, init, containerSet veya inline template). Adında CronWorkflow’un namespace’i geçen image kontrol edilir; image ID son `:` sonrasıdır (digest için `@` sonrası). Şablondaki `{namespace}` CronWorkflow’un namespace’i, `{imageId}` bu ID’dir: `nexus.example.com.../mlops/app-metin-analiz:a1b2c3d4e5f6g7h` → `.../app-metin-analiz/manifests/a1b2c3d4e5f6g7h`. Kontrol edilecek image bulunamayan CronWorkflow’lar Batch sayfasında “Image kontrolü yok” kartıyla listelenir. HTTP 200 `Mevcut`, 404 `Bulunamadı`, diğer durumlar `Hata` olarak gösterilir. Her istek, sonuç ve cache kullanımı `INFO` seviyesinde loglanır.

## Geliştirme

Go 1.24 ve Node.js 22 gerekir.

```sh
# Arayüzü dummy verilerle çalıştırma (backend gerekmez)
cd web && npm ci && npm run dev    # http://localhost:5173

# Testler ve build
go test ./... -count=1
npm test --prefix web
npm run build --prefix web
docker buildx build --platform linux/amd64,linux/arm64 -t mustafa12/monitor:0.0.36 --push .
```

`npm run dev`, Vite dev sunucusunda `/api/dashboard` ve `/api/litellm` isteklerini `web/src/mock/` içindeki dummy veriyle yanıtlar. Bu dosya yalnızca dev sunucusunda yüklenir, production bundle’a girmez.

Kod yapısı:

| Paket | Görev |
|---|---|
| `internal/config` | ConfigMap’ten gelen ortam değişkenlerini okur ve doğrular. |
| `internal/cluster` | Değişen namespace kümesi için genel informer watcher’ı. |
| `internal/projects` | Azure Repos’tan proje JSON’unu okuyup batch namespace’lerini seçer. |
| `internal/batch` | CronWorkflow satırlarını, çalışma geçmişini ve image kontrollerini üretir. |
| `internal/serving` | InferenceService/LLMInferenceService’leri LLM/ML/Custom Serve olarak sınıflandırır. |
| `internal/registry` | Nexus manifest kontrolü ve TTL cache. |
| `internal/dashboard` | Model dashboard’un tek JSON uç noktası: `GET /api/dashboard`. |
| `internal/litellm` | LiteLLM’in tek JSON uç noktası: `GET /api/litellm` (listeleri paralel ve sayfa sayfa okur). |
| `web/src` | React arayüzü: `pages/` (model dashboard sayfaları), `litellm/` (LiteLLM sayfaları ve erişim hesabı), `components/` (tablo, KPI, grafikler), `lib/` (durum, format, polling, routing). |

## OpenShift kurulumu

`deploy/openshift.yaml` bir OpenShift Template’idir; ortama özgü her şey (namespace, uygulama adı, image, Route host, kaynak limitleri, Secret adları ve anahtarları, LiteLLM adresi, ConfigMap ayarları) parametredir. Parametrelerin listesi ve varsayılanları template’in başındadır. Her ortam için `deploy/params.example.env` dosyasını kopyalayıp değerleri yazın:

```sh
oc process -f deploy/openshift.yaml --param-file=deploy/params.prod.env | oc apply -f -
```

### Parametreler

| Parametre | Varsayılan | Açıklama |
|---|---|---|
| `NAMESPACE` | `mlops-apps` | Kurulacağı proje (namespace). |
| `APP_NAME` | `mlops-dashboard` | Deployment, Service, Route, ServiceAccount adı; ConfigMap `<APP_NAME>-config` olur. |
| `IMAGE` | `mustafa12/monitor:0.0.36` | Çalıştırılacak image. |
| `IMAGE_PULL_POLICY` | `IfNotPresent` | Image çekme politikası. |
| `REPLICAS` | `1` | Pod sayısı. |
| `ROUTE_HOST` | (boş) | Route adresi; boşsa OpenShift üretir. |
| `CPU_REQUEST` | `100m` | CPU isteği. |
| `CPU_LIMIT` | `1` | CPU limiti. |
| `MEMORY_REQUEST` | `128Mi` | Bellek isteği. |
| `MEMORY_LIMIT` | `512Mi` | Bellek limiti. |
| `AZURE_SECRET_NAME` | `mlops-dashboard-secrets` | Azure PAT’in bulunduğu Secret. |
| `AZURE_SECRET_KEY` | `AZURE_TOKEN` | O Secret’taki anahtar adı. |
| `LITELLM_SECRET_NAME` | `mlops-dashboard-secrets` | LiteLLM master key’in bulunduğu Secret (LiteLLM’in kendi Secret’ı olabilir). |
| `LITELLM_SECRET_KEY` | `LITELLM_MASTER_KEY` | O Secret’taki anahtar adı. |
| `OPENSHIFT_CONSOLE_URL` | **zorunlu** | OpenShift console adresi (kaynak linkleri). |
| `UI_REFRESH_INTERVAL` | `30s` | Uygulama ayarı; açıklaması Konfigürasyon tablosunda. |
| `UPSTREAM_TIMEOUT` | `10s` | Uygulama ayarı; açıklaması Konfigürasyon tablosunda. |
| `AZURE_REPO_URL` | **zorunlu** | Proje JSON’unun bulunduğu Azure Repos adresi. |
| `AZURE_REPO_BRANCH` | `main` | Uygulama ayarı; açıklaması Konfigürasyon tablosunda. |
| `AZURE_PROJECTS_PATH` | **zorunlu** | Repodaki proje JSON yolu. |
| `PROJECT_REFRESH_INTERVAL` | `5m` | Uygulama ayarı; açıklaması Konfigürasyon tablosunda. |
| `NEXUS_MANIFEST_URL_TEMPLATE` | **zorunlu** | `{namespace}` ve `{imageId}` içeren Nexus manifest URL şablonu. |
| `IMAGE_CACHE_TTL` | `24h` | Uygulama ayarı; açıklaması Konfigürasyon tablosunda. |
| `REGISTRY_CHECK_CONCURRENCY` | `4` | Uygulama ayarı; açıklaması Konfigürasyon tablosunda. |
| `LLM_RUNTIME_IMAGE_KEYWORDS` | `vllm` | Uygulama ayarı; açıklaması Konfigürasyon tablosunda. |
| `ML_RUNTIME_IMAGE_KEYWORDS` | `triton` | Uygulama ayarı; açıklaması Konfigürasyon tablosunda. |
| `GPU_RESOURCE_NAME` | `nvidia.com/gpu` | Uygulama ayarı; açıklaması Konfigürasyon tablosunda. |
| `MIG_RESOURCE_PREFIX` | `nvidia.com/mig-` | Uygulama ayarı; açıklaması Konfigürasyon tablosunda. |
| `CRONWORKFLOW_RESOURCE` | `argoproj.io/v1alpha1/cronworkflows` | Uygulama ayarı; açıklaması Konfigürasyon tablosunda. |
| `WORKFLOW_RESOURCE` | `argoproj.io/v1alpha1/workflows` | Uygulama ayarı; açıklaması Konfigürasyon tablosunda. |
| `INFERENCE_SERVICE_RESOURCE` | `serving.kserve.io/v1beta1/inferenceservices` | Uygulama ayarı; açıklaması Konfigürasyon tablosunda. |
| `SERVING_RUNTIME_RESOURCE` | `serving.kserve.io/v1alpha1/servingruntimes` | Uygulama ayarı; açıklaması Konfigürasyon tablosunda. |
| `LLM_INFERENCE_SERVICE_RESOURCE` | `serving.kserve.io/v1alpha1/llminferenceservices` | Uygulama ayarı; açıklaması Konfigürasyon tablosunda. |
| `SCALED_OBJECT_RESOURCE` | `keda.sh/v1alpha1/scaledobjects` | KEDA ScaledObject’leri; KEDA kurulu değilse atlanır. |
| `LITELLM_URL` | `http://litellm:4000` | LiteLLM proxy adresi; boşsa LiteLLM sayfaları kapalı. |
| `THANOS_URL` | `https://thanos-querier.openshift-monitoring.svc:9091` | Ölçek geçmişi için Thanos; boşsa kapalı. |

Aynı liste `oc process --parameters -f deploy/openshift.yaml` ile de görülür. Zorunlu olanlar (`OPENSHIFT_CONSOLE_URL`, `AZURE_REPO_URL`, `AZURE_PROJECTS_PATH`, `NEXUS_MANIFEST_URL_TEMPLATE`) verilmezse `oc process` hata verir. ClusterRole cluster genelinde olduğu için adı `<APP_NAME>-<NAMESPACE>-reader` biçimindedir; aynı cluster’da birden çok ortam çakışmaz. Deployment `/healthz` ile probe edilir, `:8080` portunda API ve arayüzü aynı origin’den sunar ve Route üzerinden TLS edge ile yayınlanır.

### RBAC

ServiceAccount’a ClusterRole ile yalnızca `get`, `list`, `watch` izni verilir:

- `argoproj.io`: `cronworkflows`, `workflows`
- core: `pods`, `namespaces`
- `serving.kserve.io`: `inferenceservices`, `servingruntimes`, `llminferenceservices`
- `keda.sh`: `scaledobjects`

Ölçek geçmişi için ServiceAccount ayrıca OpenShift’in hazır `cluster-monitoring-view` ClusterRole’üne bağlanır (Thanos querier’dan yalnızca okuma).

Kaynaklar cluster genelinde izlendiği için ClusterRoleBinding gerekir; pod okumaları yalnızca proje namespace’leriyle sınırlıdır. Kapsamı platform ekibinizle doğrulayın. Açılışta her API discovery ile kontrol edilir: cluster’da sunulmayan bir kaynak (ör. `LLMInferenceService` CRD’si kurulu değilse ya da sürümü farklıysa) atlanır, pod loguna `skipping resource not served by the cluster` yazılır ve kaynak durumunun açıklamasında gösterilir. CRD sonradan kurulursa pod’u yeniden başlatın.

### Ağ erişimi

Uygulama kullanıcı girişi sunmaz. Route’u yalnızca iç ağdan erişilebilir tutun veya kurumunuzun ingress, firewall ve kimlik doğrulama katmanlarıyla erişimi sınırlandırın. Pod’un Kubernetes API’sine, Azure Repos’a ve Nexus’a HTTPS ile erişebilmesi gerekir.

## Durum kuralları

- **Zaman bazlı ölçekleme (KEDA):** Modelin iş yükünü (`<model>-predictor`, `<model>-kserve` ya da modelin adı) hedefleyen ScaledObject modele bağlanır. Her saatin hedef replikası, o saatte aktif olan cron tetikleyicilerinin en büyük `desiredReplicas` değeridir; hiçbiri aktif değilse `minReplicaCount` geçerlidir ve sonuç `maxReplicaCount` ile sınırlanır (KEDA varsayılanları 0 ve 100). Bir pencere, KEDA’daki gibi sonraki bitişi sonraki başlangıcından önce geliyorsa aktiftir. Haftalık grafik ilk tetikleyicinin timezone’unda çizilir. Sağlıklı replika, tüm container’ları hazır olan `Running` pod sayısıdır.
- **Plan ve gerçek (Thanos):** ScaledObject’in ölçeklediği Deployment için hedef replika `kube_deployment_spec_replicas` (KEDA’nın HPA’sının istediği), sağlıklı replika `kube_deployment_status_replicas_available` metriğinden 1 dakika çözünürlükle okunur. Açılışta her iş yükünün son 7 günü bir kez, sonra 5 dakikada bir yalnızca son dakikalar çekilir; metrik başına tüm iş yükleri için tek sorgu atılır ve sonuç bellekte tutulur, sayfa istekleri Thanos’a gitmez. Hedef değişince ölçek artışı/inişi başlar; artışın gecikmesi sağlıklı replikanın hedefe ulaştığı ana kadar geçen süredir, hedef değişene kadar ulaşılmadıysa “ulaşılamadı” sayılır. Hedefe ulaşıldıktan sonra altına düşmek “düşüş” olayıdır. Eksik/fazla replika-saat, hedef ile sağlıklı replika farkının süreyle çarpımıdır; arayüz bunu replika başına GPU ile çarpar. Uygulama yeniden başlayınca geçmiş Thanos’tan yeniden okunur; platform Prometheus’un saklama süresi (varsayılan 15 gün) 7 günü karşılar.
- Model durumu kaynağın `Ready` condition’ından gelir: `True` → Hazır, `False` → Hazır değil (reason/message gösterilir), condition yoksa Bilinmiyor.
- Ayrılan GPU = replika başına GPU limiti (yoksa request) × `minReplicas` (belirtilmemişse 1). MIG dilimleri aynı şekilde profil bazında sayılır ve tam GPU’dan ayrı gösterilir; MIG “single” stratejisinde dilimler `nvidia.com/gpu` olarak göründüğü için tam GPU gibi sayılır.
- CronWorkflow’un son çalışması `workflows.argoproj.io/scheduled-time` annotation’ına, yoksa creation time’a göre seçilir. Çalışma geçmişi Argo’nun sakladığı Workflow’lardan oluşur (en fazla son 10 gösterilir).
- Pod’lar `workflows.argoproj.io/workflow` etiketiyle Workflow’a bağlanır.
- Sonraki çalışma CronWorkflow timezone’uyla hesaplanır; timezone yoksa UTC varsayılır ve uyarı gösterilir.
- Kaynak durumları (model, batch, proje listesi, Nexus) ve son başarılı güncellenme zamanları sol menünün altında gösterilir.
