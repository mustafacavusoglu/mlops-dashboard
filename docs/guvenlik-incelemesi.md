# Güvenlik İncelemesi

**Tarih:** 2026-12-10 · **Kapsam:** Go sunucu, React arayüz, Dockerfile, OpenShift Template, bağımlılıklar, git geçmişi.

## Yöntem

İnceleme, kodu yazan oturumdan bağımsız çalışan denetçilerle beş turda yapıldı. Denetçilere şüpheli listesi verilmedi; her bulgu bir test ya da somut kod izi ile kanıtlandı.

| Tur | Hedef | Sonuç |
|---|---|---|
| 1 | Yayındaki sürüm (0.0.37, `v0.0.37` etiketi) | 2 yüksek, 7 orta, 12 düşük/bilgi bulgu (F-01 … F-20). |
| 2 | Düzeltmeler ve yeni kod (yönetici görünümü, ekranlar, özel metrikler) | Önceki bulguların durumu doğrulandı; 9 yeni bulgu (N-01 … N-09), en yükseği orta. |
| 4 | Yetki yönetimi (viewer ve editör rolleri, yetki dosyası), üç tur | İlk tasarımda 1 yüksek, 1 orta bulgu (R-01, R-02); ikisi de giderildi. |
| 5 | Batch tabloları: proje `values.yaml` dosyalarının okunması ve dosyadaki imaj kimliğinin Nexus kontrolü; ardından düzeltmelerin bağımsız doğrulaması | 1 yüksek, 3 orta, 11 düşük/bilgi bulgu (V-01 … V-15). Doğrulamada 11’i kapalı, 4’ü kısmen kapalı bulundu ve 5 ek madde çıktı; bunlar da giderildi, biri (V-06’nın bir kısmı) kabul edildi. |
| 3 | Arayüz, birbirinden bağımsız iki denetçi | Betik çalıştırma, işaretleme, CSS ya da adres enjeksiyonu bulunmadı. İkinci denetçi üç erişilebilirlik bulgusu çıkardı: 1 yüksek, 2 orta (W-01 … W-03), ayrıca düşük ve bilgi düzeyinde bulgular. |

Çalıştırılan araçlar: `go vet`, `go test -race`, `staticcheck`, `gosec`, `govulncheck`, `npm audit`, `go mod verify`, git geçmişinde sır taraması.

## Önceki Sürümdeki Bulgular

| No | Önem | Bulgu | Durum | Düzeltme | Test |
|---|---|---|---|---|---|
| F-01 | Yüksek | Giriş yoktu; Route’a ulaşan herkes tüm veriyi okuyordu. | Giderildi | OpenShift oauth-proxy; uygulama yalnızca `127.0.0.1`’de dinler; erişim yetki dosyasındaki OpenShift gruplarına verilir (aşağıda “Yetki Yönetimi”); NetworkPolicy. | `internal/access` testleri; giriş akışı cluster’da doğrulanacak |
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
| N-03 | Düşük | Gruptan çıkarılan kullanıcı oturum süresi boyunca erişmeye devam ediyordu. | Giderildi | Grup üyeliği artık her dakika OpenShift’ten yeniden okunur; gruptan çıkarılan kullanıcı yetkisini en geç bir dakikada kaybeder. | `TestAnswersAreKeptForAMinuteAndEveryoneNeedsNoQuestion` |
| N-04 | Düşük | Binlerce ScaledObject sorgu adresini büyütüp ölçek geçmişini herkes için bozabiliyordu. | Giderildi | İş yükleri 200’lük gruplarla sorgulanır. | — |
| N-05 | Bilgi | Atlanan kaydın nedeni dosyadaki kimliği sınırsız taşıyordu. | Giderildi | Kimlik tırnaklanır ve 40 karakterle kesilir. | `TestCustomMetricsAreOffByDefaultAndReasonsAreBounded` |
| N-06 | Bilgi | Sayısal kart seçeneklerinde aralık kontrolü yoktu. | Giderildi | ±1 000 000 sınırı. | Aynı test |
| N-07 | Bilgi | Yavaş LiteLLM, bekleyen istekleri biriktirebilirdi. | Giderildi | Bir okumanın tamamı 45 saniyeyle sınırlı. | — |
| N-08 | Bilgi | İstek yolu loglara kaçışsız yazılıyordu. | Giderildi | `%q`. | — |
| N-09 | Bilgi | Namespace’te görüntüleme yetkisi olan herkes ve cluster okuyucuları da girebiliyordu. | Giderildi | Erişim artık namespace yetkisine değil, yetki dosyasındaki gruplara bağlıdır. | `TestRolesByGroup` |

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

## Yetki Yönetimi

Giriş yapan kullanıcının rolü (viewer ya da editör) OpenShift gruplarından belirlenir. Proxy kullanıcının oturum token’ını iletir; uygulama bu token ile OpenShift’e kullanıcının kim olduğunu sorar (`users/~`) ve grupları yetki dosyasındaki listelerle karşılaştırır. Bu bölüm o mekanizmanın incelemesidir.

| No | Önem | Bulgu | Durum | Düzeltme | Test |
|---|---|---|---|---|---|
| R-01 | Yüksek | Viewer kısıtı yalnızca arayüzdeydi: viewer, API’yi doğrudan çağırarak MLOps görünümünün bütün verisini alabiliyordu. `viewers: "*"` ile bu, giriş yapabilen herkes demekti. | Giderildi | Sunucu viewer’a yalnızca Yönetici görünümünün kullandığı veriyi gönderir: imajlar, storage ve endpoint adresleri, node adları, ham hata metinleri, console ve registry adresleri ve batch işlerinin veritabanı tabloları çıkarılır; `/api/litellm` ve `/api/history` yalnızca editöre açıktır; ortak ekranlardan ve özel metriklerden yalnızca yöneticiler için olanlar gider. Viewer yine de model ve iş adlarını, namespace’leri, durumları ve sayıları görür: bunlar Yönetici görünümünün içeriğidir. | `TestViewerGetsTheManagerShareOnly`, `TestViewerGetsManagerScreensOnly`, `TestViewerGetsManagerMetricsOnly`, `TestGuards` |
| R-02 | Orta | Yetkiyi yalnızca uygulama denetlediği için, yeni Template eski bir imajla çalıştırılırsa herkes her şeyi görürdü. | Giderildi | Probe, yalnızca yetki dosyasını uygulayan imajlarda bulunan `/monitor probe` komutunu çağırır; eski imajla pod hazır olmaz (0.0.38 kodu okunarak doğrulandı; cluster’da denenmedi). Yetki dosyası yoksa ya da bozuksa uygulama başlamaz. | `TestAccessFileIsReadAgain` (dosya); probe için test yok |
| R-03 | Düşük | Yarıda kesilen bir istek, kullanıcının yetkisini 10 saniye düşürüyordu. | Giderildi | Grup sorgusu isteğin iptalinden bağımsız çalışır; geçici hata “yetkiniz yok” olarak değil “yeniden deneniyor” olarak bildirilir. | `TestAbandonedRequestDoesNotSpoilTheAnswer` |
| R-04 | Düşük | İstemcinin seçtiği bir token OpenShift’e sorulabiliyor ve önbellek toptan boşalıyordu. | Giderildi | Token’ın, proxy’nin giriş yaptırdığı kullanıcıya ait olması zorunlu; başarısız sorgu 10 saniye saklanır, aynı token için tek sorgu yapılır, en çok 16 eşzamanlı sorgu, önbellek kısmi boşaltılır. | `TestTokenMustBelongToTheSignedInUser`, `TestOneQuestionPerTokenAndExpiredTokens` |
| R-05 | Düşük | Liste yazımı yanıltabiliyordu (virgüllü grup adı, adların arasında `*`, ikinci YAML belgesi, büyük harfli anahtar, tırnaksız `yes` ya da sayı). | Giderildi | Yetki artık YAML listesi ve katı okunur: yalnızca `viewers` ve `editors` anahtarları, tek belge, yalnızca metin girdiler; `*` grup adlarıyla aynı listede reddedilir; okunan listeler açılışta ve her değişiklikte loglanır. Dosya değişirken verilen yanıt saklanmaz. | `TestParsePolicy`, `TestAnswerUnderAnOldPolicyIsNotKept` |
| R-06 | Bilgi | Token kapsamı gereğinden genişti. | Giderildi | `--scope=user:info`. | Cluster’da doğrulanacak |
| R-07 | Bilgi | Kullanıcı eşleştirmesinde zayıf bir yedek yol vardı. | Giderildi | `X-Forwarded-Email` zorunlu; yedek yol kaldırıldı. | `TestTokenMustBelongToTheSignedInUser` |
| R-08 | Bilgi | `*`, giriş yapabilen her kimliği kapsar (`kube:admin` dahil). Grupları ve yetki ConfigMap’ini kim değiştirebiliyorsa yetkiyi de o yönetir (namespace’te `edit` yetkisi olanlar, ConfigMap yazabilen otomasyon hesapları). | Belgelendi | README, “Yetki Dosyası”. Adlandırılmış gruplar önerilir; ConfigMap’e yazma yetkisi dar tutulmalıdır. | — |

## Batch Tabloları (values.yaml)

Batch sayfası her işin girdi ve çıktı tablosunu projenin kendi deposundaki `values.yaml` dosyasından okur. Bu dosyayı proje ekibi yazar: uygulama için güvenilmeyen bir girdidir. Proje listesindeki anahtarlar da depo adresine girdiği için aynı gözle incelendi.

| No | Önem | Bulgu | Durum | Düzeltme | Test |
|---|---|---|---|---|---|
| V-01 | Yüksek | Tek bir proje, `values.yaml` içine YAML alias’ları koyarak uygulamayı herkes için çökertebiliyordu: 258 KiB’lik dosya açılırken 1,2 GB bellek tutuyordu, pod limiti 512 Mi; dosya her yeniden başlamada tekrar okunduğu için pod ayağa kalkamıyordu. | Giderildi | Dosya düğüm düğüm okunur ve hiç açılmaz (`internal/yamlsafe`): anchor ve alias içeren dosya reddedilir, düğüm sayısı ve boyut (256 KiB) sınırlıdır, tek belge okunur. Aynı okuyucu yetki dosyasında da kullanılır. | `TestParseRefusesWhatWouldGrowOrMislead`, `TestParseReadsTheFileAsAStrangersFile` |
| V-02 | Orta | Eşleşen her kayıt namespace’teki her işe kopyalanıyordu; 50 kayıt ve çok sayıda iş, editör yanıtını yüzlerce kat büyütebiliyordu. | Giderildi | Bir işe en çok 3 kayıt bağlanır; aynı imaj birden çok kayıtta varsa zamanlama ayırır. | `TestAttachIsBoundedAndSaysWhenItGuesses` |
| V-03 | Orta | Azure istemcisi yönlendirmeleri izliyordu: aynı sunucudan düz `http` adresine yönlendirme PAT’i açık metin gönderirdi; başka sunucunun yanıtı da dosya diye okunurdu. | Giderildi | Azure, Thanos ve LiteLLM istemcileri yönlendirme izlemez; yönlendirme yanıtı hata sayılır. | `TestRedirectIsNotFollowed` |
| V-04 | Orta | Anahtarlar büyük/küçük harf ayırmadan okunuyordu: dosyaya `inputDB` yanında `inputdb` yazan proje, ekranda işin gerçekte kullandığından başka bir tablo gösterebiliyordu. Doğrulama turunda aynı sonucun etiketli anahtarla (`!!binary …`) ve birleştirme anahtarıyla (`<<`) hâlâ elde edilebildiği gösterildi. | Giderildi | Anahtarlar harfi harfine eşleşir; iki kez yazılan, etiketli ya da düz metin olmayan anahtar taşıyan dosya reddedilir. Ayrıca dosya chart’ın okuyucusuyla (Helm’in kullandığı `sigs.k8s.io/yaml`) ikinci kez okunur ve gösterilen herhangi bir değerde iki okuma ayrışıyorsa dosya reddedilir. | `TestParseReadsTheFileAsAStrangersFile`, `TestKeysAndScalarsAreReadAsWritten` |
| V-05 | Düşük | Proje anahtarı depo adresinde `/`, `\`, `;`, `@` gibi karakterler taşıyabiliyor, başka bir depoyu gösterebiliyordu. | Giderildi | Anahtar ya da namespace yalnızca düz bir ad ise (`harf, rakam, . _ -`) adrese konur; değilse o proje için istek yapılmaz. Depo adında `\` reddedilir. | `TestRepoURLTakesOnlyAPlainName`, `TestItemURLKeepsTheRepositoryInOneSegment` |
| V-06 | Düşük | Zamanlamaya göre ya da “tek iş, tek kayıt” kuralıyla yapılan eşleşme, tabloyu ait olmadığı işte gösterebiliyordu (yalnızca aynı namespace içinde). | Giderildi; bir kısmı kabul edildi | Eşleşme türü kaydedilir; imaj kimliğine dayanmayan eşleşme arayüzde “doğrulanmadı” diye gösterilir. İmaj eşleşmesi imaj kimliğine (etiket ya da digest) bakar, imajın tam adına değil: Nexus adres kalıbında da imajı namespace ve kimlik belirler. Aynı namespace’te `latest` gibi ortak bir etiket kullanan iki ayrı imaj varsa eşleşme yanlış işe düşebilir (bilgi düzeyi, yalnızca projenin kendi namespace’inde). | `TestAttachIsBoundedAndSaysWhenItGuesses` |
| V-07 | Düşük | Satır sonu içeren bir proje anahtarı log’a ve kaynak durumuna sahte satır ekleyebiliyordu. | Giderildi | Proje anahtarı geçerli bir namespace adı vermiyorsa liste okunurken atlanır; atlanan anahtar tırnaklı ve kısaltılmış yazılır. | `TestParseProjectsLeavesOutKeysThatAreNotNames` |
| V-08 | Düşük | Yön değiştiren ya da görünmeyen karakterler (U+202E, U+200B, U+2028) tablo ve sunucu adlarında kalıyor, bir adı başka bir ad gibi gösterebiliyordu. Doğrulama turunda biçim karakteri sayılmayan görünmez harflerin (U+3164, U+00A0, birleşen işaretler) hâlâ geçtiği gösterildi. | Giderildi | Yasak listesi yerine izin listesi: adlarda yalnızca yazdırılabilir ASCII ve Latin harfleri (Türkçe dahil) kabul edilir; başka karakter içeren ad gösterilmez. Yetki dosyasındaki grup adlarında da kontrol ve biçim karakteri reddedilir. | `TestParseReadsTheFileAsAStrangersFile`, `TestParsePolicy` |
| V-09 | Düşük | Depo adresi kalıbı gevşek doğrulanıyordu: başka bir sunucu (PAT oraya giderdi), kullanıcı adı, sorgu, tüm projeler için tek depo kabul ediliyordu. Yalnızca kurulumu yapan etkiler. | Giderildi | Kalıp `AZURE_REPO_URL` ile aynı sunucuda olmalı; kullanıcı adı, sorgu ve parça reddedilir; yer tutucu yalnızca `/_git/` sonrasındaki tek depo adında bulunabilir. | `TestValuesTemplateStaysOnTheServerAndNamesOneRepository` |
| V-10 | Bilgi | Bazı adlar değişerek gösteriliyordu (`0x1F` → `31`, `yes` → `true`). Yazıldığı gibi göstermek de yanlıştı: chart işe dönüştürülmüş değeri verir. | Giderildi | Yazılan ile chart’ın okuduğu aynıysa değer gösterilir; ayrışıyorsa dosya reddedilir ve log’da nedeni yazar (çözüm: adı tırnak içinde yazmak). Biçimi uymayan kayıt atlanır. | Aynı test |
| V-11 | Bilgi | Okunamayan dosyanın eski değerleri süresiz ekranda kalıyordu; hiçbir depoya erişilemediğinde uyarı yoktu. | Giderildi | Eski değerler “şu an okunamıyor” notuyla ve en çok 24 saat gösterilir; hiçbir projede dosya bulunamazsa kaynak “degraded” olur. | `TestSourceReadsEachProjectAndJoinsByImage`, `TestHealthNamesWhatWentWrong` |
| V-12 | Bilgi | Test ve demo verisindeki adlar gerçek kurum içi adlara benziyordu. | Giderildi | Hepsi uydurma adlarla değiştirildi. | — |
| V-13 | Düşük | Dosyadaki imaj kimliği işin kendi imajlarına ekleniyordu: Nexus’ta olmayan bir kimlik yazan proje, işi yönetici ekranlarında sorunlu gösterebiliyordu. | Giderildi | Dosyanın bildirdiği imajın kontrolü işin imajlarından ayrı tutulur: yalnızca editörün Batch sayfasında, kendi sayacında ve “values.yaml’daki image” notuyla görünür; işin image rozetine, “Image Nexus’ta yok” sayacına, yönetici sayılarına ve viewer’a gitmez. | `TestDeclaredImageIsCheckedApartFromTheJobsOwn`, `TestViewerGetsTheManagerShareOnly` |
| V-14 | Bilgi | `a:b` gibi geçersiz bir kimlik Nexus’a soruluyor, hata yanıtı Nexus kaynağını herkes için “degraded” gösterebiliyordu. | Giderildi | Yalnızca geçerli bir etiket ya da `sha256:` digest’i sorulur; dosyanın bildirdiği imajın hatası Nexus kaynağının durumunu değiştirmez. | Aynı test |
| V-15 | Bilgi | Aynı adlı iki imaj satırı arayüzde aynı React anahtarını alıyordu. | Giderildi | Bildirilen imaj artık ayrı listede; satır anahtarı sıra numarası. | — |

Düzeltmeler ayrı bir doğrulama turunda, düzeltmeyi yazan oturumdan bağımsız bir denetçiyle yeniden sınandı (29 saldırgan dosyayla bellek ölçümü: en kötü durumda 37 MiB; iki ayrıştırıcıda 4 dakika fuzz, 7,9 milyon çalıştırma, çökme yok). O turda bulunan ek maddeler: yetki dosyasında tırnaksız `*` yazımını düzelten kural satır dışına taşabiliyordu (yetki yükseltme yolu bulunmadı; kural tek satıra ve yalnızca yıldızdan oluşan girdiye daraltıldı), ve depo adresi kalıbında `%7B…%7D` ile yazılmış yer tutucu kabul ediliyordu (kalıpta `%` ve `\` artık reddedilir). Yetki dosyasında `"\x2a"` gibi kaçışla yazılmış bir `*` da herkes anlamına gelir; dosyayı yalnızca yönetici yazar ve okunan listeler log’a açıkça yazılır (`access: viewers everyone`).

İkinci doğrulama turunda beş düzeltmenin de tuttuğu görüldü (29 dosyalık karşılaştırma testi, 13,9 milyon fuzz çalıştırması, en kötü bellek 33 MiB) ve üç düşük bulgu daha çıktı; üçü de giderildi, ancak bu son üç düzeltme ayrıca bağımsız doğrulamadan geçmedi:

- Gösterilemeyen bir ad (izin listesi dışı karakter, uzunluk, liste) sessizce atlanıyor, böylece işin kullandığı bir tablo ekrandan gizlenebiliyordu. Artık böyle bir dosya bütünüyle reddedilir ve proje “okunamadı” olarak görünür (`TestParseKeepsOnlyTheTables`).
- “Uygulama yalnızca okur” testi kaynak kodda desen arıyordu ve gerçek yazma çağrılarını kaçırabiliyordu. Güvence artık çalışan programdadır: bütün HTTP ve Kubernetes istemcileri `GET`/`HEAD` dışındaki isteği göndermeden reddeden tek bir taşıyıcı üzerine kuruludur (`internal/readonly`, `TestOnlyReadingRequestsLeave`); kaynak taraması yalnızca uyarı teli olarak kaldı (`TestTheAppOnlyReads`).
- Giriş token’ının kapsamını `user:info`’da tutan bir şey yoktu. Test artık varsayılanı denetler ve parametre açıklaması geniş kapsamı yasaklar.

Aynı turda Nexus kontrolünün `GET` ile yapıldığı, bunun Nexus’ta imajın “son indirilme” zamanını güncelleyip temizlik kurallarını etkileyebileceği not edildi. Kontrol artık `HEAD` ile yapılır (`REGISTRY_CHECK_METHOD`, `TestRegistryIsAskedWithTheConfiguredMethod`).

Sağlam bulunanlar: bir proje yalnızca kendi namespace’inin işlerine tablo bağlayabilir; Nexus isteğinde yalnızca son yol parçasını (imaj kimliği) belirler ve istek kimlik bilgisi taşımaz; istek sayısı proje başına 50 kimlikle ve önbellekle sınırlıdır; tablo adları log’a yazılmaz; viewer’a tablo, imaj kimliği ya da hata metni gitmez; arayüz bu değerleri yalnızca metin olarak basar.

## Bilerek Kabul Edilenler

Bunlar bulgu olarak raporlandı ve değiştirilmedi. Kurumun güvenlik ekibi farklı karar verirse her biri için yapılacak iş belirtilmiştir.

| Konu | Neden | İstenirse |
|---|---|---|
| LiteLLM kullanıcı ve takım üyesi e-postaları giriş yapan herkese görünür. | Arayüzün Kullanıcılar ve Takımlar sayfaları bu veriyi gösterir; erişim artık kimlik doğrulamalı ve grup kısıtlıdır. | İzin listesinden `user_email` çıkarılır (tek satır). |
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
- Hazır yönetici sayfaları ortak ekran dosyasındaki bir kayıtla değiştirilebilir (`replaces`). Bu kayıt da diğer ekranlarla aynı doğrulayıcıdan geçer ve yalnızca katalogdaki kartları taşır; yeni bir yazma ucu ya da veri yolu eklenmedi. Yöneticilerin ne gördüğünü, ekran dosyasına yazabilenler belirler (bkz. Doğrulanamayanlar, 4).
- Ekran tanımı yalnızca katalogdaki kartları seçip sıralayabilir. Her yükleme yolu (içe aktarma, düzenleme, `localStorage`, `/api/screens`) aynı doğrulayıcıdan geçer; her kartın kendi hata sınırı vardır.
- Container: distroless, root olmayan kullanıcı, salt okunur kök dosya sistemi, yetki yükseltme kapalı, tüm capability’ler düşürülmüş, seccomp `RuntimeDefault`.
- Git geçmişinde (tüm dallar) sır ya da özel adres yoktur. `go mod verify` ve npm lockfile bütünlüğü temizdir.

## Doğrulanamayanlar

Bu maddeler kurumun ortamında yapılmalıdır; burada erişim yoktu.

1. **Template’in bir cluster’a uygulanması ve oauth-proxy’nin çalışması.** YAML ayrıştırıldı, parametreler ve seçiciler tutarlı; oauth-proxy argümanları ve `users/~` yanıtının grupları içerdiği kaynak kodundan doğrulandı. Gerçek giriş akışı, `user:info` kapsamıyla giriş, proxy’nin ilettiği başlıklar, `openshift/oauth-proxy:v4.4` ImageStream’i ve NetworkPolicy’nin router ile uyumu denenmedi.
2. **İmaj derlemesi ve imaj taraması** (Trivy, Grype, SBOM). Base image CVE’leri değerlendirilmedi.
3. **Gerçek Thanos üzerinde PromQL ifadeleri.** Sorgular sahte bir Thanos ile test edildi; gerçek sorgu motorunda çalıştırılmadı. Cluster’da bulunmayan metriğin kartı boş kalacak şekilde tasarlandı.
4. **Azure deposunda ekran dosyasına kimlerin yazabildiği** (N-01’in gerçek etkisini bu belirler).
5. **Viewer ve yetkisiz kullanıcı ekranlarının tarayıcıda görülmesi.** Rol kuralları birim testleriyle doğrulandı; tarayıcı aracı çalışmadığı için ekranlar gözle kontrol edilmedi.
6. **Sızma testi ve canlı sistem kontrolleri.**
7. **Azure DevOps sunucusunun davranışı.** Depo okuma yetkisi olmayan PAT’e 404 mü yoksa giriş sayfasına yönlendirme mi döndüğü (yönlendirme artık hata sayılır ve log’da `HTTP 302` olarak görünür); chart’ın `inputDB` ve `outputDB` anahtarlarını tam bu yazımla okuduğu.
8. **Nexus’un bilinmeyen etikete verdiği yanıt** (404 beklenir; başka bir kod “Hata” olarak görünür) ve `HEAD` isteğine yanıt verip vermediği (vermiyorsa `REGISTRY_CHECK_METHOD=GET`).
9. **Chart’ın `values.yaml` dosyasını nasıl okuduğu.** Karşılaştırma Helm 3’ün kullandığı okuyucuyla yapılır; kurumdaki chart ve dağıtım aracı başka bir okuyucu kullanıyorsa ayrışma kontrolü eksik kalabilir.

## Testleri Çalıştırma

```sh
go vet ./... && go test -race -count=1 ./...
npm test --prefix web && npm audit --prefix web
go run golang.org/x/vuln/cmd/govulncheck@latest ./...
```

Güvenlik regresyon testleri `internal/*/security_test.go`, `internal/access`, `internal/yamlsafe`, `internal/values`, `internal/azure`, `internal/schedule`, `internal/screens`, `internal/cluster/watch_trim_test.go` ve `web/test/` içindedir.

İkinci turdan sonra eklenen vLLM motor metrikleri (sabit sorgular ve bunları gösteren kartlar) ayrı bir denetim turundan geçmedi; aynı sabit sorgu tablosunu ve aynı kart bileşenlerini kullanır.
