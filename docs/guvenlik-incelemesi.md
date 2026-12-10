# Güvenlik İncelemesi

**Tarih:** 2026-12-10 · **Kapsam:** Go sunucu, React arayüz, Dockerfile, OpenShift Template, bağımlılıklar, git geçmişi.

## Yöntem

İnceleme, kodu yazan oturumdan bağımsız çalışan denetçilerle üç turda yapıldı. Denetçilere şüpheli listesi verilmedi; her bulgu bir test ya da somut kod izi ile kanıtlandı.

| Tur | Hedef | Sonuç |
|---|---|---|
| 1 | Yayındaki sürüm (0.0.37, `e88256a`) | 2 yüksek, 7 orta, 12 düşük/bilgi bulgu (F-01 … F-20). |
| 2 | Düzeltmeler ve yeni kod (yönetici görünümü, ekranlar, özel metrikler) | Önceki bulguların durumu doğrulandı; 9 yeni bulgu (N-01 … N-09), en yükseği orta. |
| 3 | Arayüz, birbirinden bağımsız iki denetçi | Betik çalıştırma, işaretleme, CSS ya da adres enjeksiyonu bulunmadı. İkinci denetçi üç erişilebilirlik bulgusu çıkardı: 1 yüksek, 2 orta (W-01 … W-03), ayrıca düşük ve bilgi düzeyinde bulgular. |

Çalıştırılan araçlar: `go vet`, `go test -race`, `staticcheck`, `gosec`, `govulncheck`, `npm audit`, `go mod verify`, git geçmişinde sır taraması.

## Önceki Sürümdeki Bulgular

| No | Önem | Bulgu | Durum | Düzeltme | Test |
|---|---|---|---|---|---|
| F-01 | Yüksek | Giriş yoktu; Route’a ulaşan herkes tüm veriyi okuyordu. | Giderildi | OpenShift oauth-proxy; uygulama yalnızca `127.0.0.1`’de dinler; erişim `VIEWER_GROUP` grubuna verilir; NetworkPolicy. | Cluster’da doğrulanacak |
| F-03 | Yüksek | LiteLLM anahtar, takım ve kullanıcı nesneleri filtresiz tarayıcıya gidiyordu (anahtar hash’i, son karakterler, callback sırları). | Giderildi | Sunucuda alan izin listesi; hash yerine sunucunun ürettiği satır kimliği. | `TestOnlyAllowedFieldsLeaveTheServer` |
| F-02 | Orta | `TZ=UTC` gibi bir cron ifadesi her isteği çökertiyordu. | Giderildi | Hata vermeyen ayrıştırıcı; istek başına panic yakalama. | `TestParseNeverPanics`, `TestBadScheduleDoesNotStopTheDashboard`, `TestBadCronTriggerIsReportedNotFatal` |
| F-04 | Orta | Destek dışı Go 1.24 ve eski `x/net`, `x/text` (41 erişilebilir zafiyet). | Giderildi | Go 1.26.12; bağımlılıklar güncellendi. | `govulncheck`: zafiyet yok |
| F-05 | Orta | Her istek LiteLLM’i master key ile baştan okuyordu. | Giderildi | 30 saniyelik paylaşılan okuma; eşzamanlı istekler tek okumayı bekler. | `TestRequestsShareOneRead` |
| F-06 | Orta | Master key, salt okuma için kullanılıyor ve varsayılan adres `http`. | **Kabul edildi** | Açılışta uyarı loglanır. Öneri: `proxy_admin_viewer` anahtarı ve `https`. | — |
| F-07 | Orta | İstek maliyeti kiracıların cron tetikleyici sayısıyla büyüyordu. | Giderildi | ScaledObject başına 20 tetikleyici; haftalık plan nesne sürümü başına bir kez hesaplanır; 2 saniyelik paylaşılan yanıt. | `TestScaledObjectIsBounded`, `TestWeekIsComputedOncePerObjectVersion`, `TestRequestsShareOneSnapshot` |
| F-09 | Orta | İmaj kişisel Docker Hub hesabında, etiketle; base image’lar sabit değil. | Kısmen | Base image’lar digest ile sabitlendi. **Kalan:** imajın kurum içi hatta derlenip kurum içi registry’den digest ile kurulması, imzalama ve SBOM. | — |
| F-08 | Düşük | Üst sistemlerin hata metni ve iç adresler tarayıcıya gidiyordu. | Giderildi | Tarayıcıya yalnızca kaynak ve durum kodu; ayrıntı sunucu günlüğünde. | `TestUpstreamErrorsStayOnTheServer` |
| F-10 | Düşük | `storageUri` içinde kimlik bilgisi ya da imzalı sorgu gösterilebiliyordu. | Giderildi | Kullanıcı bilgisi, sorgu ve parça atılır. | `TestPublicURI` |
| F-06b | Düşük | RBAC gereğinden genişti. | Kısmen | `get` kaldırıldı. Pod’lar cluster genelinde `list`/`watch` ile okunmaya devam eder (izlenen namespace’ler değişken); ortam değişkenleri ve komut satırları artık bellekte tutulmaz. | `TestTrimKeepsOnlyWhatIsRead` |
| F-11 | Düşük | Çok büyük replika sayısı arayüzü kilitleyebiliyordu. | Giderildi | Sunucuda 10 000 sınırı; grafik ekseni en çok ~9 çizgi. | `TestScaledObjectIsBounded` |
| F-12 | Düşük | Güvenlik başlıkları yoktu. | Giderildi | CSP, `nosniff`, `X-Frame-Options`, `Referrer-Policy`, COOP/CORP; Route’ta HSTS. | `TestEveryResponseCarriesSecurityHeaders` |
| F-13 | Düşük | Nexus cache’i hiç boşalmıyordu. | Giderildi | Süresi dolmuş ve kullanılmayan kayıtlar silinir. | `TestCacheDropsExpiredUnusedImages` |
| F-15 | Düşük | Model adresi şema kontrolü olmadan bağlantı yapılıyordu. | Giderildi | Yalnızca `http(s)` adresler bağlantı olur. | Denetçi kanıtı |
| F-16 | Düşük | NetworkPolicy yoktu. | Giderildi (giriş) | Yalnızca router’dan, yalnızca proxy portuna. Çıkış trafiği açık: dış adresler NetworkPolicy ile tanımlanamaz; EgressFirewall önerilir. | Cluster’da doğrulanacak |
| F-17 | Düşük | Geliştirme araçlarında 2 yüksek uyarı; dev sunucusu tüm arayüzlerde dinliyordu. | Giderildi | `npm audit fix`; dev sunucusu yalnızca localhost; `npm ci --ignore-scripts`. | `npm audit`: zafiyet yok |
| F-18 | Düşük | Büyük nesneler bellekte tutuluyordu. | Kısmen | Workflow ve pod nesneleri yalnızca okunan alanlarla saklanır. | `TestTrimKeepsOnlyWhatIsRead` |
| F-14 | Bilgi | Image kimliği `..` olabiliyordu. | Giderildi | Yalnızca geçerli etiket ya da digest. | `TestProjectImagesIgnoresIDsThatAreNotTagsOrDigests` |
| F-19 | Bilgi | Sunucu zaman aşımları eksikti; istek başına log satırı. | Giderildi | Read/Write/Idle zaman aşımları; log yalnızca kontrol başlayınca. | — |
| F-20 | Bilgi | ServiceAccount token’ı `http` Thanos adresine gidebilirdi. | Giderildi | `THANOS_URL` `https` olmak zorunda. Sırlar ortam değişkeni olarak gelmeye devam eder (kabul edildi). | — |

## Yeni Kodda Bulunanlar

| No | Önem | Bulgu | Durum | Düzeltme | Test |
|---|---|---|---|---|---|
| N-01 | Orta | Özel metrik: ekran dosyasına yazabilen kişi herhangi bir PromQL sorgusunu uygulamanın yetkisiyle çalıştırıp sonucu herkese gösterebilir. | Sınırlandı, **karar gerekir** | Özellik varsayılan kapalı (`CUSTOM_METRICS=on` ile açılır); satır adları 120 karakterle sınırlı; sorgu metni tarayıcıya gitmez. Açılırsa dosyanın dalında zorunlu gözden geçirme şarttır. | `TestCustomMetricsAreOffByDefaultAndReasonsAreBounded`, `TestSourceServesScreensWithoutQueries` |
| N-02 | Düşük | 100+ ScaledObject ile anlık görüntü maliyeti hâlâ büyüyordu. | Giderildi | Haftalık plan nesne sürümü ve hafta başına bir kez hesaplanır. | `TestWeekIsComputedOncePerObjectVersion` |
| N-03 | Düşük | Gruptan çıkarılan kullanıcı oturum süresi boyunca erişmeye devam eder. | Sınırlandı | Süre parametre oldu (`SESSION_DURATION`, varsayılan 8 saat). Yetki yalnızca girişte kontrol edilir; daha sıkı politika için süre kısaltılır. | — |
| N-04 | Düşük | Binlerce ScaledObject sorgu adresini büyütüp ölçek geçmişini herkes için bozabiliyordu. | Giderildi | İş yükleri 200’lük gruplarla sorgulanır. | — |
| N-05 | Bilgi | Atlanan kaydın nedeni dosyadaki kimliği sınırsız taşıyordu. | Giderildi | Kimlik tırnaklanır ve 40 karakterle kesilir. | `TestCustomMetricsAreOffByDefaultAndReasonsAreBounded` |
| N-06 | Bilgi | Sayısal kart seçeneklerinde aralık kontrolü yoktu. | Giderildi | ±1 000 000 sınırı. | Aynı test |
| N-07 | Bilgi | Yavaş LiteLLM, bekleyen istekleri biriktirebilirdi. | Giderildi | Bir okumanın tamamı 45 saniyeyle sınırlı. | — |
| N-08 | Bilgi | İstek yolu loglara kaçışsız yazılıyordu. | Giderildi | `%q`. | — |
| N-09 | Bilgi | Namespace’te görüntüleme yetkisi olan herkes ve cluster okuyucuları da girebilir. | **Kabul edildi** | README’de belgelendi. Daha dar liste gerekirse erişim kontrolü özel bir kaynağa bağlanır. | — |

## Arayüzde Bulunanlar

| No | Önem | Bulgu | Durum | Düzeltme | Test |
|---|---|---|---|---|---|
| W-01 | Yüksek | LiteLLM’deki bir anahtar ya da takımın model listesindeki joker ifade doğrudan düzenli ifadeye çevriliyordu; özel hazırlanmış bir ifade her görüntüleyenin sekmesini donduruyordu. | Giderildi | Joker eşleşmesi artık düzenli ifade kullanmaz; yalnızca `*` özeldir ve süre doğrusaldır. | `web/test/access.test.ts` (hazırlanmış ifadeler 100 ms altında) |
| W-02 | Orta | Bir anahtarın `metadata` alanına yanlış türde değer yazmak (ör. `tags: "prod"`) LiteLLM verisinin tamamını herkes için düşürüyordu. | Giderildi | Sunucudaki izin listesi artık tür de denetler; beklenen türde olmayan alan gönderilmez. | `TestFieldsArriveInTheExpectedType` |
| W-03 | Orta | Zamanlaması olmayan tek bir CronWorkflow, Batch sayfasını herkes için düşürüyordu. | Giderildi | Sunucu boş liste gönderir; arayüz eksik listeye dayanıklıdır. | `TestBadScheduleDoesNotStopTheDashboard` ve arayüz koruması |
| W-04 | Düşük | `#/llm?f=constructor` gibi bir bağlantı sayfayı bozuyordu. | Giderildi | Filtre anahtarı yalnızca tanımlı filtrelerden biri olabilir. | Tarayıcıda denendi |
| W-05 | Düşük | Bir saniyenin altındaki yenileme aralığı sekmeleri aralıksız istek atar hâle getirirdi. | Giderildi | Sunucu 1 saniyenin altını reddeder; arayüz en sık 5 saniyede bir sorar. | — |
| W-06, W-07 | Düşük | Grafiklerde veriyle büyüyen döngü ve uzun dizilerde yığın taşması. | Giderildi | Gün çizgileri 31 ile sınırlı; en büyük/en küçük değerler döngüyle bulunur. | — |
| W-08 | Düşük | Kişisel ekran sayısında sınır yoktu; depolama dolunca bazı kaydetme yolları uyarmıyordu. | Giderildi | En çok 50 kişisel ekran; her kaydetme yolu uyarır. | — |
| W-09, W-11, FE-03, FE-10 | Bilgi | Nesne prototipinden gelen anahtarlarla yanlış etiket; console adresi şema kontrolsüz. | Giderildi | `Object.hasOwn`; console adresi yalnızca `https`. | — |
| W-12, FE-01, FE-02 | Bilgi | Beklenmeyen bir API yanıtı tüm uygulamayı boş bırakabilirdi. | Giderildi | En üstte hata sınırı; kaynak durumu alanları doğrulanır. | — |
| W-14, FE-06, FE-07 | Bilgi | Ekran başlığında çift yönlü metin karakterleri; bilinmeyen seçenek adları; çok anahtarlı nesnede yavaş ret. | Giderildi | Kontrol ve biçim karakterleri reddedilir; yalnızca katalogdaki beş seçenek adı; erken çıkış. | `web/test/screens.test.ts`, `TestParseSkipsBadEntries` |
| W-10, W-13, W-15 | Bilgi | Model adresi herhangi bir `http(s)` kökenine gidebilir; e-postalar görünür; Trusted Types başlığı yok. | Kabul edildi | Bağlantı metni adresin tamamıdır ve `noreferrer` taşır. E-posta için aşağıdaki tabloya bakın. Trusted Types denenmeden eklenmedi. | — |

## Bilerek Kabul Edilenler

Bunlar bulgu olarak raporlandı ve değiştirilmedi. Kurumun güvenlik ekibi farklı karar verirse her biri için yapılacak iş belirtilmiştir.

| Konu | Neden | İstenirse |
|---|---|---|
| LiteLLM kullanıcı ve takım üyesi e-postaları giriş yapan herkese görünür. | Arayüzün Kullanıcılar ve Takımlar sayfaları bu veriyi gösterir; erişim artık kimlik doğrulamalı ve grup kısıtlıdır. | İzin listesinden `user_email` çıkarılır (tek satır). |
| MLOps ve Yönetici görünümleri arasında yetki ayrımı yok. | Tek rol ile başlandı. | Uygulama, proxy’nin ilettiği kullanıcı için ikinci bir SubjectAccessReview yapar. |
| LiteLLM varsayılan adresi `http`, anahtar master key. | Cluster içi servis adresi; mevcut kurulum böyle. | LiteLLM’de TLS açılır ve `proxy_admin_viewer` anahtarı verilir; kod değişikliği gerekmez. |
| Kubernetes watch hata metni ve node adları arayüzde görünür. | MLOps ekibinin teşhis için ihtiyacı var; görüntüleyenler yetkili. | Hata metni yerine sabit mesaj gösterilir. |
| Sırlar ortam değişkeni olarak gelir. | OpenShift’te yaygın desen; `AZURE_TOKEN_FILE` zaten destekleniyor. | LiteLLM anahtarı için de dosya desteği eklenir. |
| Çıkış trafiği kısıtsız. | Dış adresler NetworkPolicy ile tanımlanamaz. | Platform ekibi EgressFirewall tanımlar (adres listesi README’de). |

## Sağlam Bulunanlar

- Tarayıcıdan ya da tarayıcıda saklanan hiçbir değer PromQL’e, bir üst sistem adresine ya da HTML/URL/CSS hedefine ulaşmaz. `/api/history` parametreleri yalnızca bellekte anahtar olarak kullanılır.
- Statik dosya sunumu web dizininin dışına çıkmaz (`..`, `%2e%2e`, `%2f`, `%5c` denemeleri); açık yönlendirme yoktur.
- Üst sistem istemcilerinin hepsinde zaman aşımı ve boyut sınırı vardır; TLS en az 1.2, sertifika doğrulaması kapatılmaz.
- Paylaşılan anlık görüntüler ve yeni kaynaklar `go test -race` altında yarışsızdır.
- Arayüzde `dangerouslySetInnerHTML`, `innerHTML`, `eval` ya da `new Function` yoktur. Build çıktısında satır içi betik, stil ya da dış kaynak yoktur; CSP `unsafe-inline` ve `unsafe-eval` gerektirmez. Production build, gerçek güvenlik başlıklarıyla tarayıcıda açılıp konsolda CSP ihlali olmadığı görülmüştür.
- Ekran tanımı yalnızca katalogdaki kartları seçip sıralayabilir. Her yükleme yolu (içe aktarma, düzenleme, `localStorage`, `/api/screens`) aynı doğrulayıcıdan geçer; her kartın kendi hata sınırı vardır.
- Container: distroless, root olmayan kullanıcı, salt okunur kök dosya sistemi, yetki yükseltme kapalı, tüm capability’ler düşürülmüş, seccomp `RuntimeDefault`.
- Git geçmişinde (tüm dallar) sır ya da özel adres yoktur. `go mod verify` ve npm lockfile bütünlüğü temizdir.

## Doğrulanamayanlar

Bu maddeler kurumun ortamında yapılmalıdır; burada erişim yoktu.

1. **Template’in bir cluster’a uygulanması ve oauth-proxy’nin çalışması.** YAML ayrıştırıldı, parametreler ve seçiciler tutarlı; oauth-proxy argümanları kaynak kodundan doğrulandı. Gerçek giriş akışı, `openshift/oauth-proxy:v4.4` ImageStream’i ve NetworkPolicy’nin router ile uyumu denenmedi.
2. **İmaj derlemesi ve imaj taraması** (Trivy, Grype, SBOM). Base image CVE’leri değerlendirilmedi.
3. **Gerçek Thanos üzerinde PromQL ifadeleri.** Sorgular sahte bir Thanos ile test edildi; gerçek sorgu motorunda çalıştırılmadı. Cluster’da bulunmayan metriğin kartı boş kalacak şekilde tasarlandı.
4. **Azure deposunda ekran dosyasına kimlerin yazabildiği** (N-01’in gerçek etkisini bu belirler).
5. **Sızma testi ve canlı sistem kontrolleri.**

## Testleri Çalıştırma

```sh
go vet ./... && go test -race -count=1 ./...
npm test --prefix web && npm audit --prefix web
go run golang.org/x/vuln/cmd/govulncheck@latest ./...
```

Güvenlik regresyon testleri `internal/*/security_test.go`, `internal/schedule`, `internal/screens`, `internal/cluster/watch_trim_test.go` ve `web/test/` içindedir.

İkinci turdan sonra eklenen vLLM motor metrikleri (sabit sorgular ve bunları gösteren kartlar) ayrı bir denetim turundan geçmedi; aynı sabit sorgu tablosunu ve aynı kart bileşenlerini kullanır.
