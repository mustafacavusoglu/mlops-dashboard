# Ekranlar Ve Özelleştirme

Bir ekran, kart kataloğundan seçilmiş kartların sıralı listesidir. Yönetici görünümündeki dört sayfa da aynı biçimde tanımlıdır; yeni bir ekran onlar gibi davranır.

## Ekran Türleri

| Tür | Nerede durur | Kim görür | Nasıl değişir |
|---|---|---|---|
| **Hazır** | Uygulamanın içinde | Herkes | Editör “Bu sayfayı düzenle” ile değiştirir; değişiklik ortak dosyaya girince herkes için geçerli olur (aşağıda “Yönetici Sayfalarını Düzenleme”). “Kopyala ve düzenle” ayrı bir kişisel kopya açar. |
| **Ortak** | Azure Repos’taki ekran dosyasında (`AZURE_SCREENS_PATH`) | Herkes | Dosyaya yapılan, gözden geçirilmiş bir commit ile. Uygulama dosyayı `PROJECT_REFRESH_INTERVAL` aralığıyla yeniden okur; yeniden kurulum gerekmez. |
| **Kişisel** | Kullanıcının tarayıcısında (`localStorage`) | Yalnızca o tarayıcı | Arayüzden: “Yeni ekran” ya da “Kopyala ve düzenle”. |

Ekranı yalnızca editörler (yetki dosyasındaki `editors` listesi) oluşturur, kopyalar, düzenler, içe ve dışa aktarır; viewer rolündeki kullanıcı hazır ekranları ve yöneticiler için hazırlanmış ortak ekranları (`audience: manager`) yalnızca görür.

Uygulamanın yazma ucu yoktur: sunucu hiçbir ekranı kaydetmez. Bu bilinçli bir karardır; uygulama salt okunur ve durumsuz kalır, saldırı yüzeyi büyümez. Kişisel bir ekran herkese açılacaksa “Dışa aktar” ile JSON’u alınır ve ortak dosyaya eklenir.

## Arayüzden Ekran Kurma

1. Sol menüde **Yeni ekran**’a basın ya da bir Hazır/Ortak ekranda **Kopyala ve düzenle**’yi seçin.
2. Başlık, açıklama, ekranın hangi görünümde listeleneceği (MLOps ya da Yönetici) ve isterseniz sabit namespace’leri girin. Sabit namespace verilen ekran yalnızca onları gösterir; verilmezse üstteki namespace seçimini izler.
3. **Kart ekle** kataloğu açar. Kartlar gruplanmıştır; her birinin ne gösterdiği ve veri kaynağı yazar. Kaynağı kapalı olan kart (Thanos ya da LiteLLM ayarlı değilse) işaretlenir.
4. Her kartta yukarı/aşağı taşıma, genişlik, varsa seçenekler ve kaldırma düğmeleri vardır.
5. **Kaydet** ekranı tarayıcıya yazar. **Dışa aktar** JSON’unu verir, **İçe aktar** yapıştırılan JSON’u doğrulayıp ekler.

## Yönetici Sayfalarını Düzenleme

Yönetici görünümünün dört hazır sayfası (Özet, Kapasite, Kullanım, Güvenilirlik) MLOps ekibince değiştirilebilir: kart eklenir, çıkarılır, sıralanır, başlık ve açıklama değiştirilir. Bunun için `AZURE_SCREENS_PATH` tanımlı olmalıdır.

1. Editör, Yönetici görünümünde sayfayı açar ve **Bu sayfayı düzenle**’ye basar. Sayfanın bir taslağı açılır; taslak kişiseldir, yalnız o tarayıcıda durur ve kimsenin ekranını değiştirmez.
2. Kartlar düzenlenir, **Kaydet**’e basılır. Taslak sol menüde Kişisel ekranlar arasında görünür ve istenildiği kadar düzenlenir.
3. **Dışa aktar** ile JSON’u alınır ve ortak ekran dosyasının `screens` listesine eklenir. Kayıtta `"replaces": "exec-capacity"` gibi bir alan vardır: bu ekranın hangi hazır sayfanın yerini aldığını söyler.
4. Commit dosyanın dalına girince uygulama dosyayı bir sonraki okuyuşunda (`PROJECT_REFRESH_INTERVAL`) herkes, viewer’lar dahil, o sayfada yeni ekranı görür. Sayfanın sol menüdeki yeri ve adresi değişmez.

Yeniden düzenlemek için aynı adımlar izlenir ve dosyadaki eski kayıt yenisiyle değiştirilir. Kayıt dosyadan silinirse hazır sayfa geri gelir. Dosya okunamazsa son geçerli hâli kullanılır.

```json
{ "id": "kapasite-yeni", "title": "Kapasite", "audience": "manager", "replaces": "exec-capacity",
  "widgets": [ { "widget": "kpi-gpu-total" }, { "widget": "gpu-meters" }, { "widget": "gpu-namespaces" } ] }
```

Değişiklik neden doğrudan arayüzden kaydedilmiyor: uygulamanın yazma ucu yoktur ve yöneticilerin gördüğü ekranın her değişikliği, kimin yaptığı belli ve gözden geçirilmiş bir commit olarak kalır.

## Ortak Ekran Dosyası

Dosya, proje listesinin durduğu Azure deposunda ve aynı dalda tutulur. Örnek: [`deploy/screens.example.json`](../deploy/screens.example.json).

```json
{
  "version": 1,
  "metrics": [
    { "id": "bekleyen-istek", "title": "Bekleyen İstek", "unit": "istek", "view": "table",
      "label": "namespace", "query": "sum by (namespace) (vllm:num_requests_waiting)" }
  ],
  "screens": [
    { "id": "kredi-ekibi", "title": "Kredi Ekibi", "audience": "manager", "namespaces": ["kredi-skor"],
      "widgets": [
        { "widget": "kpi-models-serving" },
        { "widget": "problems", "width": "full", "options": { "limit": 10 } },
        { "widget": "metric", "options": { "metric": "bekleyen-istek" } }
      ] }
  ]
}
```

### Kurallar

| Alan | Kural |
|---|---|
| `version` | `1` olmalı. |
| `screens` | En çok 50 ekran. |
| `id` | `^[a-z0-9][a-z0-9-]{0,39}$`, dosya içinde tekil. |
| `title` | 1–60 karakter. `description` en çok 200. Kontrol karakteri olamaz. |
| `audience` | `manager` ya da `mlops`: ekranın listelendiği görünüm. |
| `replaces` | İsteğe bağlı: `exec` (Özet), `exec-capacity`, `exec-usage` ya da `exec-reliability`. Ekran o hazır yönetici sayfasının yerini alır. Yalnızca `audience: manager` ekranında bulunabilir; bir sayfanın yerini yalnızca bir ekran alabilir (ikincisi atlanır). |
| `namespaces` | İsteğe bağlı, en çok 50 geçerli namespace adı. |
| `widgets` | 1–40 kart. `widget` katalogdaki kart kimliği, `width` `kpi`, `half` ya da `full`. |
| `options` | En çok 10 anahtar; değerler metin (en çok 100 karakter), sayı ya da `true`/`false`. |
| `metrics` | En çok 20 özel metrik. `view`: `kpi`, `table` ya da `trend`. `query` 1–1000 karakter. |

Bilinmeyen alan içeren ya da bir kuralı bozan kayıt atlanır ve ekran sayfalarının üstündeki “Ortak ekranlar” uyarısında nedeniyle listelenir; diğer ekranlar yüklenmeye devam eder. Dosya okunamaz ya da bozuksa son geçerli hâli kullanılır. Aynı kurallar arayüzdeki “İçe aktar” için de geçerlidir. Katalogda olmayan bir kart kimliği “Bilinmeyen kart” olarak görünür.

Ekran tanımı yalnızca veridir: HTML, bağlantı ya da sorgu taşıyamaz.

## Özel Metrikler

Katalogda olmayan bir veri, ortak dosyanın `metrics` bölümünde PromQL ile tanımlanır ve `metric` kartıyla herhangi bir ekrana konur. Özellik varsayılan olarak **kapalıdır**; kurulumda `CUSTOM_METRICS=on` verilince açılır. Kapalıyken dosyadaki metrikler atlanır ve bu, “Ortak ekranlar” uyarısında yazar.

| Alan | Anlamı |
|---|---|
| `view: "kpi"` | Sorgu tek değer döndürür; büyük rakam olarak gösterilir. |
| `view: "table"` | Sorgu birden çok seri döndürür; en büyük 20 seri satır olur. `label`, satır adını veren etikettir. |
| `view: "trend"` | Son 7 gün saatlik eğri. Yalnızca bu görünümle tanımlanan metrik için geçmiş okunur. |

Güvenlik sınırları:

- Sorgu **yalnızca** bu dosyadan gelir. Tarayıcıdan, kişisel ekrandan ya da içe aktarılan JSON’dan sorgu gelemez; sorgu metni tarayıcıya da gönderilmez.
- Sunucu sorguları kendi zamanlamasıyla çalıştırır (anlık değerler dakikada bir, eğriler beş dakikada bir) ve sonucu bellekten sunar. Sayfa istekleri Thanos’a gitmez.
- Bir sorgunun hatası yalnızca kendi kartında görünür; ayrıntı sunucu günlüğündedir.
- Sınırlar: en çok 20 metrik, sorgu başına 1000 karakter ve 10 saniye, metrik başına en büyük 20 seri, satır adı en çok 120 karakter.

**Bilinmesi gereken:** Uygulama Thanos’a `cluster-monitoring-view` yetkisiyle bağlanır. Bu dosyaya commit atabilen kişi, tanımladığı sorgu ile cluster’daki herhangi bir metriği dashboard’a girebilen herkese gösterebilir. Bu yüzden özelliği açma kararı dosyayı düzenleyene değil, uygulamayı kurana aittir (`CUSTOM_METRICS`), ve dosyanın durduğu dalda zorunlu gözden geçirme (branch policy) olmalıdır.

## Kart Kataloğu

Kaynak sütunu kartın verisinin nereden geldiğini gösterir: **Küme** (OpenShift, her zaman açık), **Thanos** (`THANOS_URL` gerekir), **LiteLLM** (`LITELLM_URL` gerekir). Kaynağı kapalı olan kartlar ekranda gizlenir ve ekranın altında kaç kartın gösterilmediği yazar.

| Kimlik | Başlık | Kaynak | Genişlik | Seçenekler |
|---|---|---|---|---|
| `status-banner` | Genel durum | Küme | full | |
| `kpi-models-serving` | Hizmet veren model | Küme | kpi | `type` |
| `kpi-open-problems` | Açık sorun | Küme | kpi | |
| `problems` | Açık sorunlar | Küme | half | `limit` |
| `trend-tiles` | Son 7 günün seyri | Thanos | half | |
| `models` | Model listesi | Küme | full | `type`, `limit` |
| `kpi-gpu-occupancy` | GPU doluluk | Thanos | kpi | |
| `kpi-gpu-total` | Toplam GPU | Thanos | kpi | |
| `kpi-gpu-requested` | Ayrılan GPU | Thanos | kpi | |
| `kpi-gpu-free` | Boş GPU | Thanos | kpi | |
| `kpi-gpu-utilization` | GPU kullanım oranı | Thanos | kpi | |
| `kpi-gpu-idle` | Atıl GPU | Thanos | kpi | |
| `kpi-model-gpu` | Modellerin kullandığı GPU | Küme | kpi | |
| `gpu-meters` | Kapasite kullanımı | Thanos | full | |
| `gpu-trend` | GPU kapasitesi ve ayrılan | Thanos | half | `range` |
| `gpu-utilization-trend` | GPU kullanım oranı seyri | Thanos | half | `range` |
| `gpu-namespaces` | Proje alanlarına göre GPU | Küme | full | `limit` |
| `mig` | Paylaşımlı GPU dilimleri (MIG) | Küme | full | |
| `plan-deviation` | Ölçek planından sapma | Thanos | half | |
| `kpi-requests` | İstek · son 24 saat | Thanos | kpi | |
| `kpi-tokens` | Token · son 24 saat | Thanos | kpi | |
| `kpi-request-rate` | Şu anki yük | Thanos | kpi | |
| `kpi-waiting` | Bekleyen istek | Thanos | kpi | |
| `kpi-running` | İşlenen istek | Thanos | kpi | |
| `kpi-output-rate` | Çıktı hızı | Thanos | kpi | |
| `kpi-error-rate` | Hata oranı | Thanos | kpi | |
| `requests-trend` | Saatlik istek | Thanos | half | `range` |
| `tokens-trend` | Saatlik token | Thanos | half | `range` |
| `usage-models` | Modellere göre kullanım | Thanos | full | `limit` |
| `llm-engine` | Dil modeli motorları (vLLM) | Thanos | full | `limit` |
| `kpi-availability` | Erişilebilirlik | Thanos | kpi | |
| `kpi-downtime` | Toplam kesinti | Thanos | kpi | |
| `kpi-plan-compliance` | Plana uyum | Thanos | kpi | |
| `availability` | Modellerin erişilebilirliği | Thanos | full | `limit` |
| `plan-compliance` | Ölçek planına uyum | Thanos | half | |
| `scaling-fleet` | Ölçek planına uyum (ayrıntılı) | Thanos | full | |
| `kpi-batch-success` | Zamanlanmış iş başarısı | Küme | kpi | |
| `batch-failures` | Başarısız olan zamanlanmış işler | Küme | half | |
| `batch` | Zamanlanmış iş listesi | Küme | full | `limit` |
| `kpi-litellm-teams` | Geçitteki takım | LiteLLM | kpi | |
| `kpi-litellm-keys` | Aktif anahtar | LiteLLM | kpi | |
| `kpi-litellm-models` | Yayındaki model | LiteLLM | kpi | |
| `kpi-litellm-users` | Geçit kullanıcısı | LiteLLM | kpi | |
| `litellm-teams` | Geçitteki takımlar | LiteLLM | full | `limit` |
| `metric` | Özel metrik | Thanos | half | `metric`, `view` |

Seçenekler:

| Seçenek | Değer |
|---|---|
| `type` | `llm`, `ml` ya da `custom`: yalnızca o türdeki modeller. |
| `limit` | Gösterilecek satır sayısı, 1–100. |
| `range` | `day`: eğrinin son 24 saati. Verilmezse son 7 gün. |
| `metric` | Ortak dosyadaki özel metriğin `id` değeri. |
| `view` | `kpi`, `table` ya da `trend`: metriğin kendi görünümü yerine bu kullanılır. |

## Thanos’tan Okunan Metrikler

| Kart grubu | Metrik |
|---|---|
| GPU kapasitesi ve ayrılan | `kube_node_status_allocatable`, `kube_pod_container_resource_requests`, `kube_pod_status_phase` |
| GPU kullanım oranı, atıl GPU | `DCGM_FI_DEV_GPU_UTIL` (NVIDIA GPU operator) |
| Kullanım ve motor durumu (vLLM) | `vllm:request_success_total` (istek, hata oranı), `vllm:generation_tokens_total`, `vllm:prompt_tokens_total`, `vllm:num_requests_running`, `vllm:num_requests_waiting`, `vllm:kv_cache_usage_perc` (eski adı `gpu_cache_usage_perc`), `vllm:e2e_request_latency_seconds`, `vllm:time_to_first_token_seconds`, `vllm:request_queue_time_seconds`, `vllm:inter_token_latency_seconds` (eski adı `time_per_output_token_seconds`), `vllm:prefix_cache_hits_total`, `vllm:prefix_cache_queries_total`, `vllm:num_preemptions_total` |
| Erişilebilirlik, ölçek planı | `kube_deployment_spec_replicas`, `kube_deployment_status_replicas_available` |

Cluster’da bulunmayan bir metriğin kartı boş kalır ve nedenini yazar; diğer kartlar etkilenmez.

vLLM metrikleri modelle pod adı üzerinden eşleştirilir (`<model>-predictor-…`, `<model>-kserve-…`); böylece model başka bir adla sunulsa da (`--served-model-name`) doğru InferenceService’e bağlanır. Pod adı bu kalıba uymuyorsa sunulan ad ile kaynak adı eşleştirilir. Metriklerin Thanos’a ulaşması için modelin metrik uç noktasının izlenmesi gerekir (OpenShift AI’da modelin “metrics” seçeneği ya da bir ServiceMonitor). Erişilebilirlik, `<model>-predictor` ve `<model>-kserve` adlı Deployment’lar için hesaplanır: en az bir kopyanın ayakta olduğu sürenin payıdır ve bilerek sıfıra indirilen süre kesinti sayılmaz.
