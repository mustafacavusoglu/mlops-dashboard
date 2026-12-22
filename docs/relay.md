# Geçici API Köprüsü

Bir uzak ortamın API sunucusuna (`6443`) uygulamanın ağından henüz ulaşılamıyorsa, ama aynı kümenin Route’larına (`443`) ulaşılabiliyorsa kullanılan, **güvenlik onaylı ve geçici** bir köprüdür. Güvenlik duvarında `6443` açılınca kaldırılır. Kurulum ve kaldırma komutları: [SETUP.md, Adım 8](../SETUP.md#adım-8-ortam-ekleme-i̇steğe-bağlı), **8.13**.

## Ne İşe Yarar

Uygulama bir uzak kümeyi o kümedeki okuyucu ServiceAccount’un token’ıyla, API sunucusuna doğrudan bağlanarak okur ([Ortamlar](ortamlar.md#ortamlar)). Bazı kümelerde `6443` uygulamanın ağına kapalıdır ama Thanos gibi Route’lar açıktır. Köprü, uzak kümede okuyucu hesabın namespace’inde (`mlops-apps`) çalışan küçük bir ters vekildir: `443`’teki bir Route’tan gelen istekleri kümenin kendi API sunucusuna (`kubernetes.default.svc`) iletir.

- Uygulamanın kodu ve imajı değişmez: o ortamın `apiURL`’ü köprünün Route adresi olur, `<id>.ca.crt` Route’un (ingress) CA’sını taşır.
- Köprü ayrı bir imajdır (`mustafa12/monitor-relay`, [`Dockerfile.relay`](../Dockerfile.relay)), kaynak kodu `cmd/relay` ve `internal/relay`; nesneleri [`deploy/relay.example.yaml`](../deploy/relay.example.yaml).
- Köprü yalnız Kubernetes API’si içindir. Thanos (yönetici metrikleri, ölçek geçmişi, dönem raporu, [özel metrikler](ekranlar.md#özel-metrikler)) ve LiteLLM her zamanki gibi kendi Route’larından okunur; köprüden geçmez.

## Nasıl Çalışır

```mermaid
flowchart LR
  A["Uygulama (prod2)<br/>okuyucu token'ı ile<br/>discovery + list/watch"] -->|"HTTPS 443"| R["Uzak kümenin router'ı<br/>Route: reencrypt<br/>IP izin listesi, bağlantı sınırı"]
  R -->|"HTTPS 8443<br/>(yalnız router, NetworkPolicy)"| K["Köprü pod'u<br/>yalnız GET, yol ve parametre listesi<br/>başlıklar ayıklanır<br/>kimlik bilgisi yok"]
  K -->|"HTTPS, küme CA'sı<br/>aynı Bearer token"| S["kubernetes.default.svc"]
  S --> B["RBAC: okuyucu rol<br/>yalnız list ve watch"]
```

1. Uygulama, doğrudan API’ye bağlanıyormuş gibi istek yapar: önce keşif (`/api/v1`, `/apis/<grup>/<sürüm>`), sonra izlenen her kaynak için bir `list` ve uzun ömürlü bir `watch`. Token istekte `Authorization: Bearer` başlığındadır.
2. Uzak kümenin router’ı TLS’i açar, kaynak adres izin listesinde değilse bağlantıyı keser, istemcinin adresini tek `X-Forwarded-For` değeri olarak yazar (`set-forwarded-headers: replace`), sonra isteği köprünün servis sertifikasıyla yeniden şifreleyerek iletir (`reencrypt`).
3. Köprü önce kaynağı denetler: son `X-Forwarded-For` değeri `RELAY_ALLOWED_SOURCES`’ta değilse `403`. Sonra isteği kendi kurallarına göre denetler (aşağıdaki tablo). Geçmeyen istek **API sunucusuna hiç gitmez**, köprü kendisi yanıt verir.
4. Geçen istekten yalnız `Authorization` (olduğu gibi), `Accept`, `Accept-Encoding` ve `User-Agent` başlıkları kalır; yol ve sorgu yeniden yazılır, istek `kubernetes.default.svc`’ye gider. Köprü bu bağlantıda yalnız kümenin CA’sına güvenir.
5. Yetkiyi API sunucusu verir: token okuyucu hesabındır ve o hesabın rolü yalnız `list` ve `watch`’tır ([`deploy/remote-reader.example.yaml`](../deploy/remote-reader.example.yaml)). Köprünün kendi yetkisi yoktur.
6. Yanıtın durumu ve gövdesi geri döner; watch akışı her okumada hemen iletilir (tamponlanmaz). Sıkıştırılmış (`gzip`) yanıtlar açılmadan geçer.

## Neleri Geçirir, Neleri Reddeder

Her yol **tam ve gönderildiği gibi** karşılaştırılır: temizleme, kod çözme ya da önek eşleşmesi yoktur. Sürümler uygulamanın `*_RESOURCE` ayarlarıyla aynı ortam değişkenlerinden okunur; yalnız sürüm değişebilir, grup ve kaynak adı sabittir.

| Geçer | Ne için |
|---|---|
| `GET /version`, `/api`, `/apis`, `/api/v1` | Keşif (ve kurulumda `curl` denemesi). |
| `GET /apis/argoproj.io`, `/apis/serving.kserve.io`, `/apis/keda.sh` ve ayarlı her `/apis/<grup>/<sürüm>` | Keşif: uygulama her kaynağın sunulup sunulmadığını sorar. |
| `GET /api/v1/namespaces` | Namespace’lerin listesi ve watch’u (küme geneli). |
| `GET /apis/argoproj.io/v1alpha1/cronworkflows`, `…/workflows` | CronWorkflow ve Workflow (küme geneli). |
| `GET /apis/serving.kserve.io/v1beta1/inferenceservices`, `/apis/serving.kserve.io/v1alpha1/servingruntimes`, `…/llminferenceservices` | KServe kaynakları (küme geneli). |
| `GET /apis/keda.sh/v1alpha1/scaledobjects` | KEDA ScaledObject’leri (küme geneli). |
| `GET /api/v1/namespaces/<namespace>/pods` | Pod izleyicisinin namespace başına list ve watch’u; namespace adı DNS etiketi kuralına uymalıdır. |
| Sorgu parametreleri: `watch`, `resourceVersion`, `resourceVersionMatch`, `allowWatchBookmarks`, `timeoutSeconds`, `limit`, `continue`, `labelSelector`, `fieldSelector`, `sendInitialEvents`, `timeout` | client-go’nun list/watch parametreleri; her biri en çok bir kez, toplam 8 KiB. Keşif yollarında yalnız `timeout` (client-go’nun istek zaman aşımı). |
| `GET /healthz` | Köprünün kendi sağlık yanıtı; token istemez, API’ye gitmez. |

| Reddedilir (API’ye gitmez) | Yanıt |
|---|---|
| Kaynağı `RELAY_ALLOWED_SOURCES` dışında olan istek: router’ın yazdığı son `X-Forwarded-For` değeri listede değil, başlık yok ya da IP değil (`/healthz` hariç) | `403` |
| `GET` dışında her yöntem (`HEAD`, `POST`, `PUT`, `PATCH`, `DELETE`, …) | `405`, `Allow: GET` |
| `Authorization: Bearer <token>` olmayan, birden çok `Authorization` taşıyan ya da biçimi bozuk istek | `401` |
| Listede olmayan her yol: tek nesne (`…/pods/<ad>`, `…/namespaces/<ad>`), alt kaynaklar (`log`, `exec`, `attach`, `portforward`, `proxy`, `status`), Secret, ConfigMap, node, başka gruplar, `/openapi`, `/metrics`, küme geneli `/api/v1/pods` (uygulama pod’ları yalnız namespace başına okur) | `403` |
| Yazım hileleri: `%2F` ve her kodlanmış karakter, `..`, `.`, çift `/`, sondaki `/`, büyük harf, `;`, `#`, mutlak adres biçimi | `403` |
| Listede olmayan, tekrar eden ya da çözülemeyen sorgu parametresi (`pretty`, `dryRun`, `fieldManager`, …), `watch`’ın `true/false/1/0` dışı değeri (boş `watch=` dahil: API sunucusu onu watch sayar), gövdeli `GET` | `400` |
| Aynı anda açık istek sınırı aşıldı ya da list sırasında 30 saniye yer açılmadı | `429`, `Retry-After: 1` |
| API sunucusunun yönlendirmesi (`3xx`) ya da protokol yükseltmesi (`101`) | `502`; yönlendirme izlenmez, `Location` geri dönmez |

Başlıklar: `Impersonate-*`, `X-Remote-*`, `Cookie`, `X-Forwarded-*`, `Forwarded`, `Proxy-Authorization`, `Upgrade`, `Connection` ve listede olmayan her başlık API sunucusuna gitmez. Yanıtta yalnız `Content-Type`, `Content-Encoding`, `Content-Length`, `Cache-Control`, `Warning`, `Retry-After`, `Audit-Id` döner; `Set-Cookie` dönmez.

Bütün bu kurallar `internal/relay` testlerindedir; ayrıca uygulamanın kendi uzak istemcisi (`cluster.NewRemoteClients` ve izleyiciler) sahte bir API sunucusunun önündeki köprüden okutulur: keşif, sekiz informer’ın her biri için bir `list` ve bir `watch` geçer, hiçbir istek reddedilmez ve eşitlemeden sonra yeni istek gelmez (`TestTheAppReadsEverythingThroughTheRelay`).

## Yük

### Uygulamanın API Sunucusuna Yükü (Köprüden Bağımsız)

Uygulama Kubernetes’i **informer** ile okur: her kaynak için bir kez `list`, sonra açık kalan bir `watch` (`allowWatchBookmarks=true`; API sunucusu ara sıra yalnız sürüm numarası taşıyan bir “bookmark” gönderir, yeniden bağlanınca baştan listelemek gerekmez). Yoklama (polling) yoktur. Bu yük köprü olsa da olmasa da aynıdır; köprü ona istek eklemez (aşağıdaki ölçüm).

- **Açık watch sayısı: 7 + izlenen namespace sayısı.** 6 özel kaynak ve namespace’ler küme geneli birer watch’tır; pod’lar namespace başına izlenir, yalnız CronWorkflow, InferenceService ya da LLMInferenceService bulunan namespace’lerde. 500 namespace’te 507 watch.
- **İlk eşitleme:** 8 keşif isteği, 7 küme geneli `list` ve her izlenen namespace için bir pod `list`’i. İlk listeler `resourceVersion=0` ile gider, API sunucusu onları etcd’ye gitmeden kendi önbelleğinden (watch cache) verir. client-go’nun istemci tarafı hız sınırı (saniyede 5 istek, ani 10) listeleri sıraya koyar: eşitleme yaklaşık `(7 + namespace) / 5` saniye sürer, 500 namespace’te **yaklaşık 100 saniye**. En büyük tek liste genellikle küme genelindeki Workflow’lardır; 128 KiB’ın üstündeki yanıtları API sunucusu `gzip`’ler.
- **Sürekli durumda:** liste yok. client-go her watch’u 300–600 saniye arasında **rastgele** bir sürede kapatıp kaldığı sürümden yeniden açar (ölçülen istekler `timeoutSeconds` 300–599, liste tekrarlanmaz): 500 namespace’te ortalama saniyede 1,1 watch yenilemesi, herhangi bir saniyede en çok 6–7. Ek dağıtma (jitter) gerekmez.
- **Yeniden listeleme:** yalnız bir watch `410 Gone` ile bittiğinde o kaynak bir kez listelenir, son görülen sürümle (yine önbellekten). API sunucusu ya da köprü yeniden başlarsa bütün informer’lar yeniden listeler; bu da aynı 5 istek/saniye sınırıyla, 500 namespace’te yaklaşık 100 saniyeye yayılır.

### Ölçüm

`TestLoadHarness` ([`internal/relay/harness_test.go`](../internal/relay/harness_test.go)) uygulamanın **kendi** uzak istemcisini ve izleyicilerini (`cluster.NewRemoteClients`, `internal/environments`’taki gibi iki `Watcher`) sahte bir API sunucusuna karşı çalıştırır: `n` namespace’in her birinde 5 pod (yaklaşık 3 KiB), birer CronWorkflow, InferenceService, ServingRuntime, ScaledObject, iki Workflow (her 10 namespace’te bir LLMInferenceService), ayrıca iş yükü olmayan 50 namespace; saniyede `n/10` pod olayı, 30 saniyede bir 50 olaylık patlama, saniyede bir Workflow olayı, her watch’a 10 saniyede bir bookmark, 20 saniyede bir rastgele bir watch’a `410`; sonunda **bütün watch’lara aynı anda `410`**. Sahte API sunucusu HTTP/2 ve her listeyi 20 ms bekletir; köprü ayrı bir süreçte, varsayılan sınırlarıyla ve önünde HTTP/1.1 ile (router köprüye HTTP/1.1 konuşur: her açık istek bir TCP bağlantısıdır). Aynı senaryo bir kez köprüsüz, doğrudan çalıştırılır. Apple M4 Pro bir dizüstünde, 60 saniyelik sakin evreyle:

| n | Watch | İlk eşitleme | Köprüde bağlantı (= router tarafı) | Köprü CPU, sakin | Köprü CPU, eşitleme | Köprü RSS (heap+stack) | Sakinken API’ye istek/dk (list + watch) | Herkese 410: toparlanma, list, API’de eşzamanlı list en çok |
|---|---|---|---|---|---|---|---|---|
| 50 | 57 | 10 sn | 57 | %0,13 çekirdek | 216 ms | 36 MiB (11) | 3 + 3 | 12 sn, 58, 3 |
| 200 | 207 | 42 sn | 207 | %0,28 | 0,9 sn | 47 MiB (22) | 3 + 3 | 41 sn, 209, 8 |
| 500 | 507 | 1 dk 42 sn | 507 | %0,46 | 2,0 sn | 73 MiB (50) | 3 + 3 | 1 dk 41 sn, 512, 8 |

Okunuşu:

- **Köprü API sunucusuna istek eklemez.** Her n için köprülü ve doğrudan çalıştırmada API sunucusuna giden `list`, `watch` ve keşif sayıları aynıdır (500’de 512 list, 512 watch, 8 keşif), ve köprünün ilettiği istek sayısı API sunucusunun aldığına eşittir (test bunu denetler). Hiçbir istek `429` ya da başka bir hata almadı; olay kaybı yok.
- **Sakinken** dakikada 3 list ve 3 watch, tam olarak senaryonun dakikada üç zorla `410`’u kadardır: bunlar olmasa liste sıfır, watch yalnız yenilemelerdir. Köprü bu sırada 500 namespace’te saniyede 50’den çok pod olayını (dakikada ~6.200) ve bookmark’ları bir çekirdeğin binde beşinden az CPU ile iletir.
- **Bağlantı:** köprüde açık bağlantı sayısı açık watch sayısına eşittir (7 + n); router’ın kaynak adres başına bağlantı sınırı buna göre seçilir.
- **Toplu 410:** bütün informer’lar yeniden listeler; listeler client-go’nun 5 istek/saniyesiyle gelir, API sunucusunda aynı anda en çok 8 list görülür (köprünün list sınırı; köprüsüzken ilk eşitlemede istemcinin anlık sınırı olan 10). Eşzamanlı list sınırı bu uygulamada yalnız anlık patlamayı keser; asıl işi, köprüyü kullanan her istemci için (ikinci bir kopya, aynı token’la başka bir araç) API sunucusundaki eşzamanlı list sayısını sabit tutmaktır.
- Köprü bu testte bir test ikili dosyası olarak çalıştı (gerçek imajdan büyük); RSS gerçekte daha düşüktür. Sayılar bir dizüstünde ölçüldü; kümede birkaç kat farklı olabilir.

Tekrar çalıştırmak (yaklaşık 17 dakika; normal `go test ./...` bunu atlar):

```sh
RELAY_LOAD=50,200,500 go test ./internal/relay -run '^TestLoadHarness$' -v -timeout 90m
```

`RELAY_LOAD_STEADY=60s` sakin evrenin süresi, `RELAY_LOAD_DIRECT=0` köprüsüz çalıştırmayı atlar. Ayrıca `TestRelayCost` (her zaman çalışır) açık watch başına maliyeti ölçer: yaklaşık 65 KiB bellek ve 3 goroutine, iletilen her ~1 KiB olay için yaklaşık 16 µs CPU. Listeler belleğe alınmadan akıtılır (32 KiB tampon), watch’lar 8 KiB tamponla ve her okumada hemen iletilir; `gzip` yanıtlar açılmadan geçer.

### Sınırlar

| Sınır | Değer | Neden |
|---|---|---|
| Aynı anda açık istek | `RELAY_MAX_CONCURRENT`, varsayılan `1024` | Her açık watch bir yer tutar. 500 namespace 507 watch ve birkaç list ister; `1024` yaklaşık iki kat pay bırakır. Aşılınca `429`, `Retry-After: 1`. |
| Aynı anda API’ye giden list | `RELAY_MAX_LISTS`, varsayılan `8` | Bütün informer’lar birlikte yeniden listelediğinde API sunucusu listeleri sekizer sekizer görür. Fazlası 30 saniyeye kadar köprüde sırada bekler, sonra `429` + `Retry-After: 1` (client-go kendisi yeniden dener). Watch ve keşif bu sınıra girmez, sırada beklemez. |
| Watch olmayan tek yanıt | 256 MiB | Sonsuz bir gövdeyi durdurur; büyük bir listeyi değil (client-go listeleri büyük olabilir). Aşan yanıt yarıda kesilir, istemci eksik değil başarısız bir yanıt görür. `gzip` yanıtta sıkıştırılmış bayt sayılır. |
| Süre | list ve keşif 5 dakika (sırada bekleme hariç), watch 15 dakika; yanıt yazımı da aynı sürede kesilir | client-go watch’ları zaten en geç 10 dakikada (599 sn) yeniler; köprü canlı bir watch’u kesmez. Okumayı bırakan bir istemci yerini sürenin sonunda bırakır. |
| Başlık bekleme | API yanıt başlığı 1 dakika, istemci başlığı 10 saniye, boş bağlantı 2 dakika | |
| Router | `rate-limit-connections`: kaynak adres başına `1100` açık bağlantı, 3 saniyede `1000` HTTP isteği; `timeout: 11m` | HTTP/1.1’de her watch bir bağlantıdır (500 namespace’te 507); sınır köprününkinin üstündedir, böylece önce köprünün loglanan `429`’u görülür, router’ın sessiz bağlantı kesmesi değil. Köprü ya da router yeniden başlayınca bütün watch’lar birkaç saniye içinde yeniden bağlanır (507 istek); `1000` buna yeter, kontrolden çıkmış bir istemciyi keser. Sakin durumda 3 saniyede 5’ten az istek gelir. `11m`, client-go’nun en uzun watch’undan (10 dk) uzun, köprünün watch süresinden (15 dk) kısadır. Router birden çok kopyaysa sınır kopya başınadır. |
| Pod kaynakları | istek `20m` CPU / `96Mi`, sınır `500m` / `256Mi` | 500 namespace’te ölçülen ~73 MiB ve sakin durumda %1’in altında CPU; sınır `1024` watch’a payla yeter. Yeniden listeleme sırasında kısa bir CPU tepesi olur (500 namespace’te ~100 saniyede ~2 saniye CPU). |

### Uygulamanın Yükünü Azaltmak İçin Öneri (Uygulanmadı)

En büyük kaldıraç pod izleme biçimidir: namespace başına bir pod watch’u yerine **küme geneli, etiket seçicili üç watch**. Uygulama pod’lardan yalnız şunları okur ([`internal/serving`](../internal/serving/models.go), [`internal/batch`](../internal/batch/view.go)):

| Pod’lar | Etiket seçicisi |
|---|---|
| InferenceService pod’ları | `serving.kserve.io/inferenceservice` (var olması) |
| LLMInferenceService pod’ları | `app.kubernetes.io/part-of=llminferenceservice` |
| Argo Workflow pod’ları (CronWorkflow’ların son çalışması) | `workflows.argoproj.io/workflow` (var olması) |

Etiket seçicileri farklı anahtarları “ya da” ile birleştiremez; bu yüzden üç watch gerekir (biri yetmez). Kazanç: watch sayısı `7 + n` yerine her zaman **10**, ilk eşitleme ve toplu yeniden listeleme `7 + n` yerine 10 list (500 namespace’te ~100 saniye yerine ~2 saniye), router’da 507 yerine 10 bağlantı. Riskler:

- **Proje pod sayısı değişir.** Projeler görünümündeki `pods` sayısı bugün namespace’teki **bütün** pod’ları sayar; seçicili izlemede yalnız bu etiketleri taşıyanlar sayılır. Ya anlamı değişir ya bu sayı kaldırılır.
- **Liste maliyeti kümenin bütün pod’larına bağlanır.** Seçicili küme geneli bir `list` önbellekten verilirken API sunucusu kümedeki bütün pod’ları bellekte süzer (yalnız 3 list, ucuz); ama bir `410`’dan sonra `resourceVersion=""` ile yapılan tutarlı okuma etcd’de **bütün** pod’ları tarar (etcd’de etiket dizini yok), namespace başına okumadan çok daha ağırdır. Kubernetes 1.31+ (OpenShift 4.18+) `ConsistentListFromCache` ile bunu da önbellekten verir; daha eski kümelerde büyük kümelerde dikkat.
- **Köprü ve güvenlik.** Köprü bugün küme geneli `/api/v1/pods`’u bilerek reddeder; seçicili watch için yalnız bu üç sabit `labelSelector` değeriyle izin veren yeni bir kural ve güvenlik incelemesi gerekir. Okuyucu rol zaten küme genelidir (ClusterRole), RBAC değişmez; ama token’la okunabilen pod kümesi “izlenen namespace’ler” yerine “bu etiketleri taşıyan her pod” olur.
- **Eşitleme anlamı.** Bugün pod’lar namespace başına eşitlenir (`SyncedNamespaces`); küme geneli watch’ta hepsi birlikte eşitlenir. Görünümler buna göre sadeleşir ama test edilmelidir.

Öneri: izlenen namespace sayısı 100’ü geçen kümelerde değer; uygulamada (köprüde değil) `internal/cluster` ve `internal/environments` içinde, namespace başına izlemeyle sonuçları karşılaştıran bir testle yapılmalıdır. client-go’nun 5 istek/saniye sınırı korunmalıdır: toplu yeniden listelemeyi API sunucusu için yumuşatan odur.

## Güvenlik

Köprü, uygulamanın bir kimlik bilgisini başka bir küme içinde **bir kez daha** ileten yeni bir `443` uç noktasıdır. Kontroller:

- **Kimlik bilgisi yok.** Pod’a ServiceAccount token’ı bağlanmaz (`automountServiceAccountToken: false`, kendi ServiceAccount’u, rol ve bağlama yok); yalnız kümenin CA’sı (`kube-root-ca.crt` ConfigMap’inden, projected volume) ve kendi servis sertifikası salt okunur bağlanır. Köprü yalnız gelen isteğin token’ını, değiştirmeden, yalnız `kubernetes.default.svc`’ye iletir. Token yoksa istek iletilmez (`401`).
- **Yetki API sunucusunda.** Token’ın yapabileceği, okuyucu rolün izin verdiğidir: yalnız `list` ve `watch`. Köprü bunun üstüne yöntem, yol, parametre ve başlık listeleriyle daha da daraltır: tek nesne, Secret, alt kaynak (`exec`, `log`, `proxy` …), kimliğe bürünme (`Impersonate-*`) ve yazma, API sunucusuna hiç ulaşmaz.
- **Salt okunur taşıyıcı.** Köprünün API’ye giden tek istemcisi uygulamanın `readonly.Transport`’u üzerindedir (yalnız `GET`/`HEAD`), en az TLS 1.2, yalnız kümenin CA’sına güvenir, proxy kullanmaz, yönlendirme izlemez.
- **Ağ.** Route `reencrypt` (düz `http` yok); `haproxy.router.openshift.io/ip_whitelist` yalnız uygulamanın kümesinin çıkış (ya da NAT) adresleri; bağlantı ve istek hızı sınırı. NetworkPolicy köprüye yalnız router’ın namespace’lerinden ve yalnız `8443`’e izin verir. Örnek dosyadaki izin listesi belgeleme adresleridir (`203.0.113.x`): doldurulmazsa kimse bağlanamaz.
- **İzin listesi iki katmanlıdır.** Router geçersiz bir `ip_whitelist` değerini (virgül, ad, geçersiz CIDR, baştaki/sondaki boşluk) **sessizce yok sayar ve Route’u herkese açar**. Bu yüzden köprü de aynı listeyi kendisi uygular, kapalı başarısız: `RELAY_ALLOWED_SOURCES` zorunludur (boş ya da geçersizse, IPv4’te `/8`’den ya da IPv6’da `/32`’den geniş bir aralık taşıyorsa köprü açılmaz: o kadar geniş bir izin listesi hatadır; `::ffff:a.b.c.d/N` biçimi IPv4 `a.b.c.d/(N-96)` olarak okunur), Route’ta `set-forwarded-headers: replace` vardır ve köprü yalnız router’ın yazdığı son `X-Forwarded-For` değeri listedeyse iletir; istemcinin kendi eklediği değerler sayılmaz. Bu başlığa güvenilebilmesinin tek nedeni NetworkPolicy’nin pod’a yalnız router’ı yaklaştırmasıdır. Aynı denetim, `mlops-apps`’te `create routes` yetkisi olan birinin açabileceği izin listesiz ikinci bir Route’u **yalnız o Route’un `set-forwarded-headers` politikası `append` (varsayılan) ya da `replace` ise** kapatır; politika Route başınadır ve `if-none` ya da `never` taşıyan bir Route istemcinin yazdığı `X-Forwarded-For`’u değiştirmeden iletir, listedeki bir adresi taklit eden istek geçer. Bu yüzden SETUP 8.13 c) köprünün Service’ine giden tek Route’un `mlops-dashboard-relay` olduğunu denetletir; kabul edilen kalan risk: Route açabilen biri köprüye her adresten ulaşabilir, okuyabilmesi için yine okuyucu token’ı gerekir. Router’ın önünde kaynak adresi korumayan bir yük dengeleyici varsa iki katman da yük dengeleyicinin adresini görür: SETUP 8.13 c)’deki dışarıdan deneme zorunludur.
- **Pod.** `runAsNonRoot`, `readOnlyRootFilesystem`, `allowPrivilegeEscalation: false`, bütün yetenekler düşürülmüş, seccomp `RuntimeDefault`, tek kopya, CPU ve bellek sınırı; imaj distroless `static:nonroot` (kabuk yok), yalnız köprünün kodu ve `internal/readonly`.
- **Log.** Her istek için yalnız yöntem, yol kalıbı (namespace adı yerine `{namespace}`, reddedilende `-`), durum ve süre. Token, sorgu (seçiciler), namespace adı, reddedilen isteğin yolu ve API’ye ulaşılamadığında hatanın metni (adresi taşır) yazılmaz.
- **Testler.** `internal/relay` (kaynak adres denetimi ve sahte `X-Forwarded-For`, izin/ret matrisi, yazım hileleri, başlık ayıklama, token’sız istek, parametreler, watch akışı, yanıt sınırı, eşzamanlılık ve list sınırı, okumayı bırakan istemci, loglar, yönlendirme, uygulamanın kendi istemcisiyle uçtan uca okuma, maliyet ölçümü) ve `deploy/relay_test.go` (token yok, rol yok, sertleştirme alanları, NetworkPolicy, `reencrypt` ve izin listesi).

**Bilerek kabul edilen** (geçici olarak, güvenlik yöneticisinin onayıyla): uzak kümede, okuyucu token’ıyla `list`/`watch` isteklerini API sunucusuna ileten yeni bir `443` uç noktası açılır. Token zaten uygulamada ve aynı kümenin Thanos Route’una da gidiyordu; köprüyle o kümenin ingress katmanı bu token’ı bir kez daha görür (TLS router’da açılıp yeniden şifrelenir). Risk IP izin listesi, yol ve yöntem listeleri ve okuyucu rolün darlığıyla sınırlanır; `6443` açılınca köprü kaldırılır. Ayrıntı: [Güvenlik İncelemesi](guvenlik-incelemesi.md#geçici-api-köprüsü).

## Kurulum

Kurulum uzak kümede yapılır, okuyucu hesapla aynı namespace’te: [SETUP.md, Adım 8](../SETUP.md#adım-8-ortam-ekleme-i̇steğe-bağlı), **8.13**. Sıra: uygulamanın kümesinin çıkış adreslerini bulma (EgressIP, node adresleri, NAT; ağ ekibinin bildirdiği kaynak adres esastır), izin listesini router’ın kurallarıyla denetleme, `deploy/relay.example.yaml`’ın izin listesi (Route’taki `ip_whitelist` ve `RELAY_ALLOWED_SOURCES`, aynı değer) ve imajı doldurulmuş kopyasını uygulama, izin listesini (listede olmayan bir adresten deneme zorunlu) ve köprüyü `curl` ile doğrulama (`/version` `200`; `POST` `405`; Secret ve alt kaynaklar `403`; token’sız `401`), ortamın `apiURL`’ünü köprünün Route adresi yapma.

İmaj: `mustafa12/monitor-relay:0.1.0` ([SETUP.md, Sürümler](../SETUP.md#sürümler)). Kaynaktan: `docker buildx build --platform linux/amd64,linux/arm64 -f Dockerfile.relay -t <registry>/monitor-relay:0.1.0 --push .`

## Kaldırma

`6443` açılınca: önce uygulamanın ağından API’ye doğrudan erişim denenir, sonra ortamın `apiURL`’ü yeniden API adresi yapılır ve uygulama yeniden başlatılıp doğrulanır; ancak ondan sonra uzak kümede `oc delete -f deploy/relay.example.yaml` ve `oc delete secret mlops-dashboard-relay-tls -n mlops-apps --ignore-not-found`. Okuyucu hesap kalır. Komutlar ve beklenen çıktılar: [SETUP.md, Adım 8](../SETUP.md#adım-8-ortam-ekleme-i̇steğe-bağlı), **8.13 e)**. Güvenlik yöneticisine köprünün kaldırıldığı bildirilir.
