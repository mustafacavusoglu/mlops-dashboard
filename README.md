# MLOps Monitor

OpenShift üzerindeki yapay zekâ platformunu tek adresten izleyen, salt okunur bir dashboard: LLM ve ML modelleri, batch işleri, GPU kapasitesi, kullanım ve LiteLLM gateway’i. Hiçbir sisteme yazmaz, veritabanı tutmaz.

Üst bardaki **MLOps | Yönetici** anahtarı iki görünüm arasında geçer; son seçim tarayıcıda hatırlanır.

| Görünüm | Kimin için | İçerik |
|---|---|---|
| **MLOps** | Platformu işleten ekip | Model, runtime, pod, ölçek planı ve batch ayrıntıları; LiteLLM anahtar, takım ve model erişimi. |
| **Yönetici** | Yöneticiler | Dört sade sayfa: Özet, Kapasite, Kullanım, Güvenilirlik. Kubernetes terimi içermez. |
| **Ekranlar** | Herkes | Kart kataloğundan kurulan özel ekranlar: hazır, ortak (Git’ten) ve kişisel. Ayrıntı: [docs/ekranlar.md](docs/ekranlar.md). |

Seçili sayfa, namespace ve filtre URL’de tutulur (`#/batch?ns=kredi-skor&f=critical`); filtreli görünüm link olarak paylaşılabilir.

## MLOps Görünümü

| Sayfa | Kaynak | Sınıflandırma |
|---|---|---|
| LLM modelleri | `LLMInferenceService`, `InferenceService` | Her `LLMInferenceService` LLM’dir. `InferenceService`, çalışan image’ı `LLM_RUNTIME_IMAGE_KEYWORDS` (ör. `vllm`) içeriyorsa LLM’dir. |
| ML modelleri | `InferenceService` | Image `ML_RUNTIME_IMAGE_KEYWORDS` (ör. `triton`) içeriyorsa ML’dir. İki listeye de uyan LLM sayılır. |
| Custom Serve | `InferenceService` | Image’ı iki listeye de uymayan tüm `InferenceService`’ler. |
| Batch modelleri | `CronWorkflow`, `Workflow`, pod | Cluster’daki tüm namespace’lerin CronWorkflow’ları, son çalışmaları ve pod’ları. |
| Projeler | Proje JSON’u | Her proje için namespace var mı, kaç CronWorkflow, InferenceService ve pod bulundu. |
| Genel bakış | Hepsi | Sayılar, namespace dağılımı, sağlık durumu ve “dikkat gerektirenler”. |

**Model türü ve runtime.** Tür, modelin çalışan predictor pod’unun image’ından belirlenir (`kserve-container`); pod yoksa ServingRuntime’ın image’ından. Runtime adı `spec.predictor.model.runtime` alanından, o boşsa KServe’ün kendi seçtiğini yazdığı `status.servingRuntimeName` / `status.clusterServingRuntimeName` alanından okunur (KServe 0.15 ve sonrası). InferenceService’in istediği ServingRuntime namespace’te yoksa model yine doğru sayfada kalır; satırında “InferenceService’in istediği runtime yok” uyarısı, ayrıntısında namespace’teki mevcut runtime adları ve KServe’ün kendi hata mesajı görünür.

**Pod ve replika.** `InferenceService` pod’ları `serving.kserve.io/inferenceservice`, `LLMInferenceService` pod’ları `app.kubernetes.io/name` ve `app.kubernetes.io/part-of=llminferenceservice` etiketleriyle bağlanır. Replika olarak yalnızca predictor (iş yükü) pod’ları sayılır; transformer ve explainer pod’ları listede görünür ama sayılmaz.

**Ölçek planına uyum (KEDA + Thanos).** Zaman bazlı ölçeklenen modeller için son 7 günün özeti: planına uyan model sayısı, ölçek artışı gecikmesi, hedefe ulaşılamayan artışlar, eksik ve fazla GPU-saat. Model ayrıntısında hedef ile sağlıklı replikayı üst üste çizen grafik ve olay tablosu vardır. ScaledObject’in durumu (hazır değil, fallback, duraklatılmış) model sorunu olarak gösterilir. Kurallar için bkz. [Durum kuralları](#durum-kuralları).

**Motor metrikleri (vLLM).** `THANOS_URL` açıksa LLM sayfasındaki her modelin satırında anlık yükü (istek/sn, işlenen istek) ve varsa uyarısı (kuyruk, dolu KV cache, yüksek hata oranı) görünür. Model ayrıntısında vLLM’in kendi metrikleri vardır: işlenen ve kuyruktaki istek, istek ve token hızı, ilk token süresi, token arası süre, yanıt süresi, kuyrukta bekleme (p95’ler), KV cache doluluğu, önbellek isabeti, kesilen istekler ve hata oranı. Aynı veriler “Dil modeli motorları” kartıyla özel ekranlara konabilir.

**Filtreleme.** Her grafikteki çubuk, segment ve KPI kartı tıklanınca o sayfanın listesini filtreler. Aktif filtreler listenin üstünde kaldırılabilir etiketler olarak görünür.

## Yönetici Görünümü

| Sayfa | Soru | İçerik |
|---|---|---|
| Özet | Platform şu an nasıl? | Tek cümlelik durum, hizmet veren model, GPU doluluk, plana uyum, batch başarısı, açık sorunlar ve 7 günlük seyir. |
| Kapasite | GPU’lar yetiyor mu, boşa duruyor mu? | Toplam, ayrılan, boş ve atıl GPU; kullanım oranı; proje alanlarına göre dağılım; MIG dilimleri; ölçek planından sapma. |
| Kullanım | Modeller ne kadar kullanılıyor? | Model başına istek, token, yanıt süresi (p95), ilk yanıt süresi, bekleyen istek; LiteLLM takım, anahtar ve model sayıları. |
| Güvenilirlik | Hizmet ne kadar kesintisiz? | 7 günlük erişilebilirlik ve kesinti süresi, plana uyum, batch başarısı, açık sorunlar. |

Küme verisiyle çalışan kartlar her zaman açıktır. GPU kapasitesi, kullanım oranı, kullanım ve erişilebilirlik kartları Thanos’tan beslenir (`THANOS_URL`); Thanos kapalıysa ya da bir metrik cluster’da yoksa o kart gizlenir veya nedenini yazar, sayfa bozulmaz. Okunan metriklerin listesi [docs/ekranlar.md](docs/ekranlar.md#thanostan-okunan-metrikler) içindedir.

Yönetici verisi sistemi yormaz: sunucu sabit bir sorgu listesini kendi zamanlamasıyla çalıştırır (anlık değerler dakikada bir, 7 günlük eğriler beş dakikada bir) ve sayfa isteklerini bellekten yanıtlar.

## Özel Ekranlar

Kullanıcı, kart kataloğundan kendi ekranını kurar: hangi veriler görünecek, hangi sırada, hangi namespace’ler için. Ekranlar üç türdür: uygulamayla gelen **Hazır**, Azure Repos’taki bir JSON dosyasından herkese gelen **Ortak** ve tarayıcıda saklanan **Kişisel**. Katalogda olmayan bir veri, ortak dosyada PromQL ile **özel metrik** olarak tanımlanır. Katalog, dosya biçimi ve güvenlik sınırları: [docs/ekranlar.md](docs/ekranlar.md).

## LiteLLM

LiteLLM proxy’sini master key ile **salt okunur** gösterir: sunucu LiteLLM’e yalnızca sabit bir listedeki `GET` uç noktalarını çağırır (`/key/list`, `/v2/team/list`, `/user/list`, `/model/info`, `/tag/list`, `/v1/access_group`).

Tarayıcıya yalnızca arayüzün okuduğu alanlar gider (sunucudaki izin listesi: `internal/litellm/handler.go`). Master key, anahtarların hash’i ve son karakterleri, `metadata` ve `config` içindeki callback ayarları, deployment’ların `api_base` ve `api_key` değerleri sunucudan çıkmaz. Hata mesajlarında LiteLLM’in yanıt metni yer almaz.

| Sayfa | Ne gösterir | Filtreler |
|---|---|---|
| Özet | Model, etiket ve takım başına anahtar sayısı | — |
| Anahtarlar | Etkin model erişimi, etiketler, takım, durum | model erişimi, erişim kapsamı, etiket, takım, kullanıcı, durum |
| Modeller | Deployment’lar ve erişen anahtar sayısı | anahtarın erişimi, erişim grubu, etiket, sağlayıcı, mod, erişen takım |
| Etiketler | Anahtar, takım ve model etiketleri | kullanıldığı yer |
| Takımlar, Kullanıcılar | Model erişimi, etiketler, anahtar ve üye sayıları | model erişimi, erişim kapsamı, etiket, takım, rol, durum |

**Etkin model erişimi** LiteLLM’in istek anındaki kuralıyla hesaplanır: anahtarın kendi model listesi, takımının listesiyle (takımı yoksa sahibi kullanıcınınkiyle) kesiştirilir. Boş liste kısıtlama yok demektir; `*` ve `all-proxy-models` tüm modeller, erişim grubu adı o grubun modelleri, `all-team-models` takımdan miras demektir. Kullanıcıda `no-default-models` varsa kişisel anahtarları hiçbir modeli kullanamaz. Kısıtlı bir anahtar ya da takım, unified access group’larındaki modelleri de kullanır. `openai/*` gibi bir joker modelin adına uygulanır.

Modellerdeki **etiketler**, LiteLLM’in yönlendirmede kullandığı `litellm_params.tags` alanıdır. Kendi etiketi olmayan modelde, LiteLLM’in Tag ekranında o modele atanmış etiketler gösterilir. **Erişen takım**, takımın model erişiminden hesaplanır.

Veri, bir LiteLLM sayfası açıldığında ve “Yenile”ye basıldığında istenir. Sunucu LiteLLM’i en çok 30 saniyede bir okur ve aynı anda gelen istekler tek okumayı paylaşır; bu yüzden master key ile yapılan çağrı sayısı kullanıcı sayısıyla artmaz. Harcama kayıtları (`/spend/logs`) bilerek gösterilmez.

## Performans

- Kubernetes verisi informer cache’inden okunur; tarayıcı isteği hiçbir zaman Kubernetes, Azure, Nexus, Thanos ya da LiteLLM’i beklemez (LiteLLM’in 30 saniyede bir yenilenen okuması hariç).
- Kaynaklar cluster genelinde kaynak başına tek watch ile izlenir. Yalnızca pod’lar, model ya da CronWorkflow bulunan namespace’lerde ayrı ayrı izlenir.
- Cache’e yalnızca okunan alanlar girer: pod’lardan container ortam değişkenleri, komut satırları ve volume’lar; Workflow’lardan şablonlar ve node ağacı atılır.
- `/api/dashboard` yanıtı 2 saniye boyunca paylaşılır; hesaplama maliyeti kullanıcı sayısıyla artmaz.
- Nexus kontrolleri arka planda yapılır, `IMAGE_CACHE_TTL` boyunca cache’lenir, eşzamanlılık `REGISTRY_CHECK_CONCURRENCY` ile sınırlanır.
- API yanıtı gzip ile, hash’li JS/CSS dosyaları önceden sıkıştırılmış olarak ve `immutable` cache başlığıyla sunulur.
- Arayüz `UI_REFRESH_INTERVAL` aralığıyla yenilenir, sekme gizliyken yenilemeyi durdurur. Grafikler bağımlılıksız SVG/CSS bileşenleridir.

## Konfigürasyon

Ortama özgü bütün değerler `deploy/openshift.yaml` Template’inin parametreleridir; Template bunları `<APP_NAME>-config` ConfigMap’ine yazar. Kodda varsayılan değer yoktur; eksik veya hatalı anahtarlar açılışta tek bir hata mesajında listelenir ve servis başlamaz.

| Anahtar | Açıklama |
|---|---|
| `HTTP_ADDR`, `WEB_DIR` | Dinlenen adres (`127.0.0.1:8080`; dışarıdan tek giriş oauth-proxy’dir) ve arayüz dosyalarının dizini. |
| `OPENSHIFT_CONSOLE_URL` | OpenShift console adresi; kaynak adlarının yanındaki ↗ linkleri burada açılır. |
| `UI_REFRESH_INTERVAL` | Arayüzün yenileme aralığı (ör. `30s`). |
| `UPSTREAM_TIMEOUT` | Azure, Nexus, LiteLLM ve yönetici metrikleri için HTTP zaman aşımı. Ölçek geçmişi sorguları kendi 30 saniyelik sınırını kullanır. |
| `AZURE_REPO_URL`, `AZURE_REPO_BRANCH`, `AZURE_PROJECTS_PATH` | Proje JSON’unun Azure Repos konumu. |
| `AZURE_SCREENS_PATH` | Ortak ekran dosyasının aynı depodaki yolu. Boşsa ortak ekranlar kapalıdır. |
| `CUSTOM_METRICS` | `on` ise ekran dosyasındaki özel metrikler (PromQL) çalıştırılır; varsayılan kapalıdır. Açmadan önce bkz. [docs/ekranlar.md](docs/ekranlar.md#özel-metrikler). |
| `PROJECT_REFRESH_INTERVAL` | Proje JSON’unun ve ekran dosyasının yenilenme aralığı. |
| `NEXUS_MANIFEST_URL_TEMPLATE` | `{namespace}` ve `{imageId}` içeren manifest URL şablonu. |
| `IMAGE_CACHE_TTL`, `REGISTRY_CHECK_CONCURRENCY` | Nexus sonuç cache süresi ve eşzamanlı kontrol sayısı. |
| `THANOS_URL` | Ölçek geçmişi ve yönetici metrikleri için Thanos querier adresi. `https://` ile başlamalıdır (ServiceAccount token’ı gönderilir). Boşsa bu bölümler kapalıdır. |
| `LITELLM_URL`, `LITELLM_MASTER_KEY` | LiteLLM adresi (ConfigMap) ve anahtarı (Secret). İkisi birlikte verilir; ikisi de boşsa LiteLLM sayfaları kapalıdır. `http://` adres açılışta uyarı loglar. |
| `LLM_RUNTIME_IMAGE_KEYWORDS`, `ML_RUNTIME_IMAGE_KEYWORDS` | Virgülle ayrılmış image anahtar kelimeleri. |
| `GPU_RESOURCE_NAME`, `MIG_RESOURCE_PREFIX` | GPU kaynak adı (`nvidia.com/gpu`) ve MIG dilimi öneki (`nvidia.com/mig-`). |
| `CRONWORKFLOW_RESOURCE`, `WORKFLOW_RESOURCE`, `INFERENCE_SERVICE_RESOURCE`, `SERVING_RUNTIME_RESOURCE`, `LLM_INFERENCE_SERVICE_RESOURCE`, `SCALED_OBJECT_RESOURCE` | İzlenen API’ler, `group/version/resource` biçiminde. |

Azure PAT ve LiteLLM anahtarı Secret’tan okunur ve loglanmaz. Template bu Secret’ları oluşturmaz, adına ve anahtarına göre başvurur; LiteLLM’in kendi Secret’ı da kullanılabilir. Ayrı bir Secret istenirse:

```sh
oc create secret generic mlops-dashboard-secrets --from-literal=AZURE_TOKEN=<AZURE_PAT> --from-literal=LITELLM_MASTER_KEY=<LITELLM_KEY> -n mlops-apps
```

LiteLLM için master key yerine yalnızca okuma yetkili bir anahtar (`proxy_admin_viewer` rolü) ve `https` adres önerilir.

### Proje JSON’u

```json
{
  "PAYMENTS_API": { "Serving": ["BATCH"] },
  "METIN_ANALIZ": { "Serving": ["BATCH"] }
}
```

Yalnızca proje key’leri kullanılır: key küçük harfe çevrilir ve `_` karakterleri `-` olur; sonuç namespace adıdır (`PAYMENTS_API` → `payments-api`). Azure geçici olarak erişilemezse son başarılı liste kullanılır ve kaynak “Sorunlu” görünür.

### Nexus Image Kontrolü

CronWorkflow spec’indeki her `image:` alanı okunur. Adında CronWorkflow’un namespace’i geçen image kontrol edilir; image ID son `:` sonrasıdır (digest için `@` sonrası) ve yalnızca geçerli bir etiket ya da digest ise URL’ye konur. HTTP 200 `Mevcut`, 404 `Bulunamadı`, diğer durumlar `Hata` olarak gösterilir.

## OpenShift Kurulumu

Kurulum tek bir OpenShift Template ile yapılır. Ortam değerlerini `deploy/params.example.env` dosyasından kopyaladığınız bir dosyaya yazın ve uygulayın:

```sh
oc process -f deploy/openshift.yaml --param-file=deploy/params.prod.env | oc apply -f -
```

Zorunlu değerler: `OPENSHIFT_CONSOLE_URL`, `AZURE_REPO_URL`, `AZURE_PROJECTS_PATH`, `NEXUS_MANIFEST_URL_TEMPLATE`, `VIEWER_GROUP`. Template cluster kapsamlı nesneler (ClusterRole, ClusterRoleBinding) içerdiği için cluster-admin yetkisiyle uygulanır. Parametrelerin tamamı ve varsayılanları: `oc process --parameters -f deploy/openshift.yaml`.

| Parametre | Varsayılan | Açıklama |
|---|---|---|
| `NAMESPACE`, `APP_NAME` | `mlops-apps`, `mlops-dashboard` | Kurulacağı proje ve nesnelerin adı. |
| `IMAGE` | — | Kurum içi registry’den, `@sha256` digest ile verin. |
| `VIEWER_GROUP` | **zorunlu** | Dashboard’u açabilecek OpenShift grubu. |
| `OAUTH_PROXY_IMAGE` | cluster’ın `openshift/oauth-proxy` ImageStream’i | Giriş proxy’si. Mirror varsa digest ile sabitleyin. |
| `COOKIE_SECRET` | her `oc process`’te üretilir | Oturum çerezi anahtarı. Oturumların yeniden kurulumda korunması için sabit verin. |
| `SESSION_DURATION` | `8h0m0s` | Oturum süresi. Yetki girişte kontrol edilir; gruptan çıkarılan kullanıcı en çok bu süre kadar erişmeye devam eder. |
| `ROUTE_HOST` | (boş) | Route adresi; boşsa OpenShift üretir. |
| `CPU_*`, `MEMORY_*` | `100m`/`1`, `128Mi`/`512Mi` | Kaynak istek ve limitleri. |
| `AZURE_SECRET_*`, `LITELLM_SECRET_*` | `mlops-dashboard-secrets` | Secret adı ve içindeki anahtar. |

Uygulama ayarlarının parametreleri [Konfigürasyon](#konfigürasyon) tablosundaki anahtarlarla aynı adı taşır.

### Erişim Ve Yetki

- Uygulama yalnızca pod içinde `127.0.0.1` üzerinde dinler; dışarıdan tek giriş oauth-proxy’dir. Kullanıcı OpenShift hesabıyla giriş yapar; proxy, kullanıcının uygulamanın Service’ini `get` edebildiğini OpenShift’e sorar.
- Bu yetki Template’teki Role ile `VIEWER_GROUP` grubuna verilir. Namespace’te zaten görüntüleme yetkisi olanlar ve cluster yöneticileri de girebilir.
- Oturum `SESSION_DURATION` kadar sürer (varsayılan 8 saat); süre dolunca açık sayfanın yenilenmesi gerekir. Route TLS (reencrypt) ve HSTS ile yayınlanır.
- NetworkPolicy pod’a yalnızca OpenShift router’dan ve yalnızca proxy portundan erişim verir. Çıkış trafiği kısıtlanmaz; isteniyorsa EgressFirewall ile API sunucusu, OAuth adresi, Azure DevOps, Nexus ve DNS’e izin verin.
- Görünümler arasında yetki ayrımı yoktur: giriş yapabilen herkes MLOps ve Yönetici görünümlerinin ikisini de görür.

### RBAC

ServiceAccount’a ClusterRole ile yalnızca `list` ve `watch` izni verilir:

- `argoproj.io`: `cronworkflows`, `workflows`
- core: `pods`, `namespaces`
- `serving.kserve.io`: `inferenceservices`, `servingruntimes`, `llminferenceservices`
- `keda.sh`: `scaledobjects`

Metrikler için ServiceAccount ayrıca OpenShift’in hazır `cluster-monitoring-view` ClusterRole’üne bağlanır (Thanos querier’dan yalnızca okuma). Açılışta her API discovery ile kontrol edilir: cluster’da sunulmayan bir kaynak atlanır, loglanır ve kaynak durumunda gösterilir.

## Güvenlik

Kod, imaj ve kurulum bağımsız bir güvenlik incelemesinden geçirildi; bulgular, yapılan düzeltmeler, kabul edilen riskler ve her düzeltmenin testi [docs/guvenlik-incelemesi.md](docs/guvenlik-incelemesi.md) içindedir. Özet:

- Giriş OpenShift OAuth ile zorunludur; uygulama salt okunurdur ve yalnızca `GET` kabul eder.
- Tarayıcıdan gelen hiçbir değer bir PromQL sorgusuna, başka bir sistemin adresine ya da HTML’e ulaşmaz.
- Her yanıtta Content-Security-Policy, `nosniff`, `X-Frame-Options: DENY` ve `Referrer-Policy` başlıkları vardır.
- İmaj distroless, root olmayan kullanıcıyla ve salt okunur dosya sistemiyle çalışır; base image’lar digest ile sabitlenmiştir.

## Geliştirme

Go 1.26 ve Node.js 22 gerekir.

```sh
# Arayüzü dummy verilerle çalıştırma (backend gerekmez)
cd web && npm ci && npm run dev              # http://localhost:5173
DEMO_THANOS=off npm run dev                  # Thanos kapalıyken görünüm
DEMO_SCREENS=off npm run dev                 # ortak ekran dosyası yokken görünüm

# Testler ve build
go vet ./... && go test -race -count=1 ./...
npm test --prefix web
npm run build --prefix web
docker buildx build --platform linux/amd64,linux/arm64 -t <registry>/monitor:<sürüm> --push .
```

`npm run dev`, Vite dev sunucusunda `/api/*` isteklerini `web/src/mock/` içindeki dummy veriyle yanıtlar. Bu dosyalar yalnızca dev sunucusunda yüklenir, production bundle’a girmez.

| Paket | Görev |
|---|---|
| `cmd/dashboard` | Kaynakları başlatır, `/api` yollarını bağlar; `healthcheck` alt komutu container probe’udur. |
| `internal/config` | Ortam değişkenlerini okur ve doğrular. |
| `internal/cluster` | Informer watcher’ı; cache’e yalnızca okunan alanları alır. |
| `internal/azure` | Azure Repos’tan tek dosya okur (proje listesi, ekran dosyası). |
| `internal/projects` | Proje JSON’unu namespace listesine çevirir. |
| `internal/screens` | Ortak ekran dosyasını doğrular: `GET /api/screens`. |
| `internal/batch` | CronWorkflow satırları, çalışma geçmişi ve image kontrolleri. |
| `internal/serving` | Modelleri sınıflandırır, runtime’ı çözer, KEDA planını hesaplar. |
| `internal/schedule` | Cron ifadelerini hata vermeden ayrıştırır. |
| `internal/registry` | Nexus manifest kontrolü ve TTL cache. |
| `internal/thanos` | Thanos için salt okunur istemci. |
| `internal/history` | Ölçek geçmişi (plan ve gerçek replika): `GET /api/history`. |
| `internal/insight` | Yönetici metrikleri ve özel metrikler: `GET /api/insight`. |
| `internal/dashboard` | Küme anlık görüntüsü: `GET /api/dashboard`. |
| `internal/litellm` | LiteLLM listeleri, izinli alanlarla: `GET /api/litellm`. |
| `internal/webui` | Arayüz dosyaları, güvenlik başlıkları, ortak JSON yanıtı. |
| `web/src` | React arayüzü: `pages/` (MLOps), `exec/` (yönetici görünümü, kart kataloğu, ekran düzenleyici), `litellm/`, `components/`, `lib/`. |

## Durum Kuralları

- **Model durumu** kaynağın `Ready` condition’ından gelir: `True` → Hazır, `False` → Hazır değil (reason/message gösterilir), condition yoksa Bilinmiyor.
- **Ayrılan GPU** = replika başına GPU limiti (yoksa request) × şu an GPU tutan replika sayısı (bir node’a yerleşmiş, `Running` ya da `Pending` predictor pod’ları). Pod bilgisi yoksa `minReplicas` (belirtilmemişse 1) kullanılır. MIG dilimleri profil bazında ayrı sayılır.
- **Zaman bazlı ölçekleme (KEDA):** Modelin iş yükünü (`<model>-predictor`, `<model>-kserve` ya da modelin adı) hedefleyen ScaledObject modele bağlanır. Her saatin hedef replikası, o saatte aktif cron tetikleyicilerinin en büyük `desiredReplicas` değeridir; hiçbiri aktif değilse `minReplicaCount` geçerlidir ve sonuç `maxReplicaCount` ile sınırlanır. Bir pencere, KEDA’daki gibi sonraki bitişi sonraki başlangıcından önce geliyorsa aktiftir. Sağlıklı replika, tüm container’ları hazır olan `Running` predictor pod sayısıdır. Hedef değiştikten sonraki 10 dakika ölçek artışı sayılır, sorun sayılmaz.
- **Plan ve gerçek (Thanos):** Hedef replika `kube_deployment_spec_replicas`, sağlıklı replika `kube_deployment_status_replicas_available` metriğinden 1 dakika çözünürlükle okunur. Açılışta son 7 gün günlük parçalar hâlinde, sonra dakikada bir yalnızca son dakikalar okunur; bir parça başarısız olursa öncekiler korunur. Aynı yöndeki ardışık hedef değişiklikleri (ör. KEDA’nın 0→1→N adımı) tek ölçek olayıdır; gecikme, sağlıklı replikanın son hedefe ulaştığı ana kadar geçen süredir. Thanos’un “hâlâ hedefin altında” dediği bir olay, canlı pod’lar hedefi karşılıyorsa gösterilmez. Yalnızca Deployment hedefleyen ScaledObject’lerin geçmişi vardır; başka türde hedef (ör. LeaderWorkerSet) arayüzde belirtilir.
- **Batch:** CronWorkflow’un son çalışması `workflows.argoproj.io/scheduled-time` annotation’ına, yoksa oluşturulma zamanına göre seçilir. Sonraki çalışma CronWorkflow timezone’uyla hesaplanır; timezone yoksa UTC varsayılır ve uyarı gösterilir. Okunamayan bir zamanlama yalnızca kendi satırında hata olarak görünür.
- **Kaynak durumları** (küme, pod’lar, proje listesi, Nexus, Thanos) ve son başarılı güncellenme zamanları sol menünün altında gösterilir.
