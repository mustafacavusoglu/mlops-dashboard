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
| 6 | 0.0.40: tabloların CronWorkflow spec’inden okunması, ortamlar, ekip, batch metrikleri, GPU profilleri, gruplu ekranlar; önceki turun açık maddeleri | Viewer’a giden kısım yeniden tanımlandı; 4 açık madde kapatıldı. Ardından bağımsız bir inceleme 6 bulgu çıkardı (2 orta, 2 düşük-orta, 2 düşük); hepsi giderildi (aşağıda “0.0.40 Turu”). Bu son düzeltmeler ayrıca yeniden denetlenmedi. |
| 7 | 0.0.41: dönem raporu (Thanos ve LiteLLM’den günlük rakamlar, uygulamanın kendi diskine yazdığı `report.json`) | Kodu yazan oturumun kendi incelemesi (aşağıda “0.0.41 Turu”); bağımsız bir denetçi henüz bakmadı. |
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
| V-02 | Orta | Eşleşen her kayıt namespace’teki her işe kopyalanıyordu; 50 kayıt ve çok sayıda iş, editör yanıtını yüzlerce kat büyütebiliyordu. | Giderildi; 0.0.40’ta konu kalktı | Bir işe en çok 3 kayıt bağlanıyordu. 0.0.40’ta kayıtlar işlere hiç bağlanmaz: tablolar işin kendi spec’inden okunur, kayıtlar projenin ortamlarında bir kez listelenir. | — |
| V-03 | Orta | Azure istemcisi yönlendirmeleri izliyordu: aynı sunucudan düz `http` adresine yönlendirme PAT’i açık metin gönderirdi; başka sunucunun yanıtı da dosya diye okunurdu. | Giderildi | Azure, Thanos ve LiteLLM istemcileri yönlendirme izlemez; yönlendirme yanıtı hata sayılır. | `TestRedirectIsNotFollowed` |
| V-04 | Orta | Anahtarlar büyük/küçük harf ayırmadan okunuyordu: dosyaya `inputDB` yanında `inputdb` yazan proje, ekranda işin gerçekte kullandığından başka bir tablo gösterebiliyordu. Doğrulama turunda aynı sonucun etiketli anahtarla (`!!binary …`) ve birleştirme anahtarıyla (`<<`) hâlâ elde edilebildiği gösterildi. | Giderildi | Anahtarlar harfi harfine eşleşir; iki kez yazılan, etiketli ya da düz metin olmayan anahtar taşıyan dosya reddedilir. Ayrıca dosya chart’ın okuyucusuyla (Helm’in kullandığı `sigs.k8s.io/yaml`) ikinci kez okunur ve gösterilen herhangi bir değerde iki okuma ayrışıyorsa dosya reddedilir. | `TestParseReadsTheFileAsAStrangersFile`, `TestKeysAndScalarsAreReadAsWritten` |
| V-05 | Düşük | Proje anahtarı depo adresinde `/`, `\`, `;`, `@` gibi karakterler taşıyabiliyor, başka bir depoyu gösterebiliyordu. | Giderildi | Anahtar ya da namespace yalnızca düz bir ad ise (`harf, rakam, . _ -`) adrese konur; değilse o proje için istek yapılmaz. Depo adında `\` reddedilir. | `TestRepoURLTakesOnlyAPlainName`, `TestItemURLKeepsTheRepositoryInOneSegment` |
| V-06 | Düşük | Zamanlamaya göre ya da “tek iş, tek kayıt” kuralıyla yapılan eşleşme, tabloyu ait olmadığı işte gösterebiliyordu (yalnızca aynı namespace içinde). | 0.0.40’ta konu kalktı | Eşleştirme kaldırıldı: bir işin tablosu, işin kendi container’ının ortam değişkenlerinden okunur; tahmin yoktur. | `TestJobTablesComeFromTheContainerEnv` |
| V-07 | Düşük | Satır sonu içeren bir proje anahtarı log’a ve kaynak durumuna sahte satır ekleyebiliyordu. | Giderildi | Proje anahtarı geçerli bir namespace adı vermiyorsa liste okunurken atlanır; atlanan anahtar tırnaklı ve kısaltılmış yazılır. | `TestParseProjectsLeavesOutKeysThatAreNotNames` |
| V-08 | Düşük | Yön değiştiren ya da görünmeyen karakterler (U+202E, U+200B, U+2028) tablo ve sunucu adlarında kalıyor, bir adı başka bir ad gibi gösterebiliyordu. Doğrulama turunda biçim karakteri sayılmayan görünmez harflerin (U+3164, U+00A0, birleşen işaretler) hâlâ geçtiği gösterildi. | Giderildi | Yasak listesi yerine izin listesi: adlarda yalnızca yazdırılabilir ASCII ve Latin harfleri (Türkçe dahil) kabul edilir; başka karakter içeren ad gösterilmez. Yetki dosyasındaki grup adlarında da kontrol ve biçim karakteri reddedilir. | `TestParseReadsTheFileAsAStrangersFile`, `TestParsePolicy` |
| V-09 | Düşük | Depo adresi kalıbı gevşek doğrulanıyordu: başka bir sunucu (PAT oraya giderdi), kullanıcı adı, sorgu, tüm projeler için tek depo kabul ediliyordu. Yalnızca kurulumu yapan etkiler. | Giderildi | Kalıp `AZURE_REPO_URL` ile aynı sunucuda olmalı; kullanıcı adı, sorgu ve parça reddedilir; yer tutucu yalnızca `/_git/` sonrasındaki tek depo adında bulunabilir. | `TestValuesTemplateStaysOnTheServerAndNamesOneRepository` |
| V-10 | Bilgi | Bazı adlar değişerek gösteriliyordu (`0x1F` → `31`, `yes` → `true`). Yazıldığı gibi göstermek de yanlıştı: chart işe dönüştürülmüş değeri verir. | Giderildi | Yazılan ile chart’ın okuduğu aynıysa değer gösterilir; ayrışıyorsa dosya reddedilir ve log’da nedeni yazar (çözüm: adı tırnak içinde yazmak). Biçimi uymayan kayıt atlanır. | Aynı test |
| V-11 | Bilgi | Okunamayan dosyanın eski değerleri süresiz ekranda kalıyordu; hiçbir depoya erişilemediğinde uyarı yoktu. | Giderildi | Eski değerler “şu an okunamıyor” notuyla ve en çok 24 saat gösterilir; hiçbir projede dosya bulunamazsa kaynak “degraded” olur. | `TestSourceReadsEveryEnvironmentOfEveryProject`, `TestHealthNamesWhatWentWrong` |
| V-12 | Bilgi | Test ve demo verisindeki adlar gerçek kurum içi adlara benziyordu. | Giderildi | Hepsi uydurma adlarla değiştirildi. | — |
| V-13 | Düşük | Dosyadaki imaj kimliği işin kendi imajlarına ekleniyordu: Nexus’ta olmayan bir kimlik yazan proje, işi yönetici ekranlarında sorunlu gösterebiliyordu. | Giderildi | Dosyanın bildirdiği imajın kontrolü işin imajlarından ayrı tutulur: yalnızca editörün Batch sayfasında, kendi sayacında ve “values.yaml’daki image” notuyla görünür; işin image rozetine, “Image Nexus’ta yok” sayacına, yönetici sayılarına ve viewer’a gitmez. | `TestDeclaredImageIsCheckedApartFromTheJobsOwn`, `TestViewerGetsTheManagerShareOnly` |
| V-14 | Bilgi | `a:b` gibi geçersiz bir kimlik Nexus’a soruluyor, hata yanıtı Nexus kaynağını herkes için “degraded” gösterebiliyordu. | Giderildi | Yalnızca geçerli bir etiket ya da `sha256:` digest’i sorulur; dosyanın bildirdiği imajın hatası Nexus kaynağının durumunu değiştirmez. | Aynı test |
| V-15 | Bilgi | Aynı adlı iki imaj satırı arayüzde aynı React anahtarını alıyordu. | Giderildi | Bildirilen imaj artık ayrı listede; satır anahtarı sıra numarası. | — |

Düzeltmeler ayrı bir doğrulama turunda, düzeltmeyi yazan oturumdan bağımsız bir denetçiyle yeniden sınandı (29 saldırgan dosyayla bellek ölçümü: en kötü durumda 37 MiB; iki ayrıştırıcıda 4 dakika fuzz, 7,9 milyon çalıştırma, çökme yok). O turda bulunan ek maddeler: yetki dosyasında tırnaksız `*` yazımını düzelten kural satır dışına taşabiliyordu (yetki yükseltme yolu bulunmadı; kural tek satıra ve yalnızca yıldızdan oluşan girdiye daraltıldı), ve depo adresi kalıbında `%7B…%7D` ile yazılmış yer tutucu kabul ediliyordu (kalıpta `%` ve `\` artık reddedilir). Yetki dosyasında `"\x2a"` gibi kaçışla yazılmış bir `*` da herkes anlamına gelir; dosyayı yalnızca yönetici yazar ve okunan listeler log’a açıkça yazılır (`access: viewers everyone`).

İkinci doğrulama turunda beş düzeltmenin de tuttuğu görüldü (29 dosyalık karşılaştırma testi, 13,9 milyon fuzz çalıştırması, en kötü bellek 33 MiB) ve üç düşük bulgu daha çıktı; üçü de giderildi, ancak bu son üç düzeltme ayrıca bağımsız doğrulamadan geçmedi:

- Gösterilemeyen bir ad (izin listesi dışı karakter, uzunluk, liste) sessizce atlanıyor, böylece işin kullandığı bir tablo ekrandan gizlenebiliyordu. Artık böyle bir dosya bütünüyle reddedilir ve proje “okunamadı” olarak görünür (`TestParseKeepsTheProjectAndEveryDeploy`).
- “Uygulama yalnızca okur” testi kaynak kodda desen arıyordu ve gerçek yazma çağrılarını kaçırabiliyordu. Güvence artık çalışan programdadır: bütün HTTP ve Kubernetes istemcileri `GET`/`HEAD` dışındaki isteği göndermeden reddeden tek bir taşıyıcı üzerine kuruludur (`internal/readonly`, `TestOnlyReadingRequestsLeave`); kaynak taraması yalnızca uyarı teli olarak kaldı (`TestTheAppOnlyReads`).
- Giriş token’ının kapsamını `user:info`’da tutan bir şey yoktu. Test artık varsayılanı denetler ve parametre açıklaması geniş kapsamı yasaklar.

Aynı turda Nexus kontrolünün `GET` ile yapıldığı, bunun Nexus’ta imajın “son indirilme” zamanını güncelleyip temizlik kurallarını etkileyebileceği not edildi. Kontrol artık `HEAD` ile yapılır (`REGISTRY_CHECK_METHOD`, `TestRegistryIsAskedWithTheConfiguredMethod`). `HEAD`’in “son indirilme” olarak kaydedilmediği ise doğrulanmadı; 0.0.40 turunda düzeltildi (aşağıda N4-02).

Sağlam bulunanlar (0.0.39): bir proje yalnızca kendi namespace’inin işlerine tablo bağlayabilir; Nexus isteğinde yalnızca son yol parçasını (imaj kimliği) belirler ve istek kimlik bilgisi taşımaz; istek sayısı proje başına 50 kimlikle ve önbellekle sınırlıdır; tablo adları log’a yazılmaz; viewer’a tablo, imaj kimliği ya da hata metni gitmez; arayüz bu değerleri yalnızca metin olarak basar. 0.0.40’ta viewer’a tablo adı (sunucusuz) gider; nedeni aşağıdadır.

## 0.0.40 Turu

Bu sürümde batch işlerinin tabloları `values.yaml` yerine CronWorkflow’un kendi spec’inden okunur; `values.yaml` artık projenin ekibini, adını, açıklamasını ve her ortamdaki `batchDeploys` kayıtlarını verir ve her projede birden çok dal (ortam) okunur. Yönetici görünümüne batch metrikleri, profil başına GPU listesi ve gruplara özel ekranlar eklendi.

### Viewer’a Giden Kısım

| Alan | 0.0.39 | 0.0.40 | Neden |
|---|---|---|---|
| Modelin endpoint adresi (`url`) | Çıkarılıyordu | Gönderilir | Yönetici görünümü modelin nerede yanıt verdiğini gösterir. Adres kimlik bilgisi taşımaz; yalnızca cluster içinden erişilebilen (cluster-local) bir modelde namespace ve model adından fazlasını açığa çıkarmaz. |
| İşin girdi ve çıktı tablosu | Gönderilmiyordu | Veritabanı, şema ve tablo gönderilir; **sunucu çıkarılır** | Yönetici hangi işin hangi tabloyu beslediğini görür; sunucu adı ağ yapısını anlatır ve yalnızca MLOps görünümünde gerekir. Gösterilen, CronWorkflow spec’inin bildirdiğidir; spec kesin değilse tablo gösterilmez. |
| Tablonun belirsiz olduğu (`tablesUnclear`) | — | Gönderilir | Tablo yokluğunun nedeni “bilinmiyor” değil “spec kesin değil”dir; iki rol de aynısını görür. |
| İşin `EXPERIMENT_ID` ve `LIMIT` değerleri | — | Gönderilmez | Çalıştırma ayarıdır, yönetici görünümünde kullanılmaz. |
| Ekip (`team`), proje adı (`name`) | — | Gönderilir | Yönetici sayfaları ekip bazında gruplar. |
| Proje açıklaması (`description`) | — | Gönderilmez | Serbest metindir; ekipler içine kullanıcı adı yazabilir. |
| Ortamlar | — | Yalnızca ad, kendi ortam mı, durum, eskimiş mi ve kayıt sayısı | `batchDeploys` kayıtları (imaj kimliği, deney, tablo ve sunucu adları) ve imaj kontrolünün sonucu yalnızca editöre gider. |
| Ekranın grup listesi (`groups`) | — | Hiç gönderilmez | Viewer yalnızca kendisinin üyesi olduğu gruplara ait ekranları alır; hangi grupların hangi ekranı gördüğünü öğrenmez. `/api/insight` özel metriklerden yalnızca kullanıcının görebildiği ekranlardakileri verir. |
| Batch metrikleri, profil başına GPU | — | Gönderilir | Yalnızca namespace adı ve sayı. Thanos’tan gelen etiket, namespace adı kuralına uymuyorsa satır atılır. |

Bu kurallar `TestViewerGetsTheManagerShareOnly`, `TestScreensWithGroupsGoOnlyToMembersAndEditors` ve `TestManagerMetricsFollowTheViewersGroups` ile sınanır.

### Yeni Girdiler

- **CronWorkflow ortam değişkenleri.** Yalnızca on ad okunur (`INPUT_*`, `OUTPUT_*`, `EXPERIMENT_ID`, `LIMIT`) ve yalnızca düz `value` değerleri; `valueFrom`, `{{…}}` Argo ifadesi, alanının biçiminde olmayan değer (sunucu bir ana makine adı, tablo düz bir ad olmalı; bkz. N4-16) ve gösterilemeyen karakter içeren değer gösterilmez. Spec `entrypoint`’ten adımlar ve DAG görevleri üzerinden izlenir ve yalnızca ulaşılan template’ler okunur. Tablolar yalnızca spec kesinse gösterilir: `entrypoint` çözülüyor, yol `templateRef` ya da `workflowTemplateRef` ile spec dışına çıkmıyor, ulaşılan container’lardan tam olarak biri bu değişkenleri taşıyor, işin yanında çalışan `onExit` ve `hooks` kayıtları spec dışına çıkmıyor ve bu değişkenleri taşıyan bir container’a ulaşmıyor, iki template aynı adı taşımıyor, `templateDefaults` taşımıyor, ve uygulanan hiçbir `podSpecPatch` çözümlendiğinde bir container’a `env` ya da `envFrom` vermiyor ve `{{` içermiyor. Değilse iş `tablesUnclear` olarak işaretlenir. Ulaşılmayan artık bir template sonucu etkilemez (`TestTablesAreShownOnlyWhenTheSpecIsUnambiguous`, `TestJobEnvValuesMustHaveTheFormOfTheirField`).
- **Önbellekte kalan.** CronWorkflow spec’i okunan alanlardan yeniden kurulur (izin listesi): `schedule`, `schedules`, `timezone`, `suspend`, `entrypoint`; her template’in adı; `container`, `script` ve `containerSet` container’larının `image` alanı ve bu on değişkeni (düz değeri ya da boş bir `valueFrom` işareti); init container ve sidecar’ların yalnızca `image` alanı; her adımın ve DAG görevinin çağırdığı template’in adı ve satır içi template’i (aynı biçimde); `templateRef` ve `workflowTemplateRef` yerine yalnızca spec dışına çıkan bir başvuru işareti; alanının biçiminde olmayan değer yerine boş değer; iş akışının, adımların ve görevlerin `onExit` template adı ve `hooks` kayıtlarının çağırdığı template adı (ya da spec dışı başvuru işareti); `templateDefaults` aynı biçimde; `podSpecPatch`’ten yalnızca tabloları değiştirebileceğine dair bir işaret (spec ve template başına); durumdan `lastScheduledTime` ve `active`. Parametre değerleri, komut satırları, betik kaynakları, HTTP başlıkları, kaynak manifestleri, `podSpecPatch` metni ve diğer ortam değişkenleri belleğe girmeden atılır (`TestTrimKeepsOnlyWhatIsReadOfACronWorkflow`, `TestTheTrimmedCronWorkflowGivesTheSameRow`).
- **`values.yaml` alanları.** `batchDeploys` için önceki katı kurallar sürer (iki okuma, izin listesi, en çok 200 kayıt). Ekip, ad ve açıklama tablo adı olmadığından, gösterilemeyen bir değer dosyayı reddettirmez, boş bırakılır.
- **Dal adları** (`AZURE_VALUES_BRANCH`, `AZURE_VALUES_OTHER_BRANCHES`) harf, rakam ve `._-/` ile sınırlıdır, `..` içeremez, en çok 100 karakter ve 10 dal. Log satırları yalnızca namespace’i ve dalı yazar.
- **Ekran grupları.** En çok 20 ad, yetki dosyasıyla aynı karakter kuralı; `*` ve tekrar reddedilir. Kullanıcının grupları yetki kararı için zaten yapılan tek OpenShift sorgusunun önbelleğinden okunur; ikinci bir istek yapılmaz.

### Kapatılan Açık Maddeler

| No | Önem | Bulgu | Durum | Düzeltme | Test |
|---|---|---|---|---|---|
| N4-01 | Orta | Nexus istemcisi yönlendirmeleri izliyordu: giriş sayfasına `3xx` veren ve o sayfa `200` döndüren bir Nexus, her imajı “Mevcut” gösterirdi. | Giderildi | Yönlendirme izlenmez; `3xx` yanıtı hata sayılır. | `TestARedirectIsAnErrorNotAnImage` |
| N4-02 | Düşük | Belgeler `HEAD` isteğinin Nexus’ta indirme olarak kaydedilmediğini kesin bilgi gibi yazıyordu; bu doğrulanmadı ve yanlış olabilir. Proxy ya da group depoda `HEAD`, Nexus’un manifesti upstream’den çekmesine de yol açabilir. | Düzeltildi (belge) | README, Template parametre açıklaması, parametre dosyası ve kod yorumu artık yalnızca `HEAD`’in manifesti aktarmadığını söyler; “son indirilme” kaydının Nexus’ta nasıl denetleneceği README’dedir; adres kalıbının hosted bir depoyu göstermesi önerilir. | — |
| N4-03 | Bilgi | “Salt okunur” bölümü, girişte proxy’nin OAuth token ucuna `POST` attığını ve OpenShift’in ServiceAccount istemcisi için bir `OAuthClientAuthorization` nesnesi oluşturabileceğini, sorun gidermedeki NetworkPolicy düzeltmesinin 8443 portunu host-network kaynaklarına açtığını yazmıyordu. | Belgelendi | README, “Salt Okunur Çalışma”. 8443’ün host-network kaynaklarına açılması kabul edildi: o porttaki proxy giriş ister. | — |
| N4-04 | Bilgi | İstemcilerin yalnızca okuduğu, kurucu fonksiyonlar üzerinden çalışırken sınanmıyordu. | Giderildi | `azure.New`, `registry.NewChecker`, `thanos.New`, `litellm.NewHandler` ve `access.New` ile kurulan istemcilerin `POST` göndermediği sınanır. | `TestTheAzureClientRefusesAPost`, `TestTheCheckerClientRefusesAPost`, `TestTheThanosClientRefusesAPost`, `TestTheLiteLLMClientRefusesAPost`, `TestCheckerClientOnlyReads` |

### Bağımsız İncelemenin Bulguları

| No | Önem | Bulgu | Durum | Düzeltme | Test |
|---|---|---|---|---|---|
| N4-05 | Orta | CronWorkflow önbellekte yalnızca `image` alanı olan container’larda kırpılıyordu: image’ını `templateDefaults`’tan alan bir container komut satırını, bütün ortam değişkenlerini ve betik kaynağını koruyordu; `podSpecPatch`, parametre değerleri, HTTP başlıkları ve kaynak manifestleri bütünüyle bellekte kalıyordu. | Giderildi | Kırpma izin listesine çevrildi: spec yalnızca okunan alanlardan yeniden kurulur (yukarıda “Önbellekte kalan”). | `TestTrimKeepsOnlyWhatIsReadOfACronWorkflow`, `TestTheTrimmedCronWorkflowGivesTheSameRow` |
| N4-06 | Orta | Zamanlama sayısında sınır yoktu: bir namespace sahibi on binlerce zamanlama yazıp her açık sekmeyi dondurabilirdi. | Giderildi | İlk 20 zamanlama okunur; fazlası varsa satırda “only the first 20 schedules are read” yazar. | `TestSchedulesAreBounded` |
| N4-07 | Düşük-Orta | `GPU_SHOWN_PROFILES` boşken MIG profil adı Thanos’taki `resource` etiketinden türetiliyor ve doğrulanmadan viewer’a gidiyordu (yön değiştiren karakter, satır sonu, 5000 bayt). | Giderildi | Türetilen ad `GPU_SHOWN_PROFILES` ile aynı kurala uymalıdır (NVIDIA’nın profil biçimi: `1g.20gb`, `1c.3g.20gb`, `1g.10gb+me`; N4-12’de sıkılaştırıldı) ve etiket MIG önekiyle başlamalıdır; uymayan seri `gpu.profiles`’a da `gpu.mig`’e de girmez. **Kalan risk:** metrik yayımlayabilen bir iş yükü kube-state-metrics’e benzeyen seriler yazıp GPU rakamlarını bozabilir; sorgulara `prometheus=` etiketi eklenmedi, çünkü burada doğrulanamaz ve etiket farklıysa kartları boşaltır. `GPU_SHOWN_PROFILES` verilirse gösterilen adlar yapılandırılanlarla sınırlanır. | `TestHostileMIGLabelsAreNotShown` |
| N4-08 | Düşük-Orta | `max by (model_name)`: `mlops_batch_job_status{model_name="A"} 1` yayımlayan herhangi bir iş yükü A’nın başarısızlığını gizleyebiliyordu. | Giderildi | Durum `min` ile toplanır (sahte bir “başarılı” gerçek bir başarısızlığı gizleyemez); diğer beş metrik `max`. Yeni isteğe bağlı ayar `BATCH_METRICS_NAMESPACE`: verilirse her batch sorgusu `namespace="<değer>"` ile yalnızca platform exporter’ının serilerini okur; değer namespace adı olarak doğrulanır. **Kalan risk:** ayar boşken metrik yayımlayabilen her iş yükü başka bir namespace’in işi için rakam yazabilir (örneğin ilerleme ya da satır sayısı). | `TestBatchQueriesTakeTheWorstStatusAndCanBeHeldToOneNamespace`, `TestNewKeysAreOptionalAndValidated` |
| N4-09 | Düşük | `/api/screens` viewer’a ekranları süzüyor ama bütün özel metrik tanımlarını (kimlik, başlık, birim, görünüm) gönderiyordu; başka bir grubun ya da MLOps ekranlarının metrikleri de gidiyordu. | Giderildi | Viewer’a yalnızca gördüğü ekranların kullandığı metriklerin tanımı gider (`ManagerMetrics(groups)`). | `TestViewerGetsOnlyTheMetricDefinitionsOfItsScreens` |
| N4-10 | Düşük | Tablo, giriş noktasının hiç çağırmadığı bir template’ten gelebiliyordu; `podSpecPatch` ve `templateDefaults` işin gerçekte aldığı değeri değiştirebiliyordu. | Giderildi (ilk düzeltme yetersizdi, bkz. N4-11) | Tablolar yalnızca spec kesinse gösterilir; değilse `tablesUnclear`. `podSpecPatch` önbelleğe girmediği için karar kırpma sırasında verilir ve template başına yalnızca bir işaret saklanır. Zararsız bir yama (`{"priorityClassName": "low"}`) tabloyu belirsiz yapmaz. | `TestTablesAreShownOnlyWhenTheSpecIsUnambiguous` |
| N4-11 | Orta (sürümü durdurdu) | N4-10 tutmuyordu: tablolar giriş noktasının ulaşıp ulaşmadığına bakılmadan her template’ten okunuyordu ve kırpma `templateRef`, adımların `template:` başvuruları ve `workflowTemplateRef` alanını atıyordu. Giriş noktası `templateRef` çalıştıran ya da `workflowTemplateRef` kullanan, yanında `INPUT_TABLE=sahte` taşıyan kullanılmayan bir template bulunan bir CronWorkflow sahte tabloyu `tablesUnclear=false` ile gösteriyordu. | Giderildi (ikinci incelemede N4-18 … N4-20 ile tamamlandı) | Kırpma, giriş noktasını izlemeye yetecek kadarını saklar (template adları, her adımın ve görevin çağırdığı template’in adı, spec dışına çıkan başvurular için işaret). Okuma `entrypoint`’ten başlar ve yalnızca ulaşılan template’lere bakar (döngüde her template bir kez); spec dışına çıkan başvuru, eksik ya da çözülmeyen giriş noktası, çözülmeyen çağrı ve ulaşılan birden çok tablolu container belirsizliktir. | `TestTablesAreShownOnlyWhenTheSpecIsUnambiguous` (templateRef ve workflowTemplateRef yanında yem, ulaşılan template yanında artık template, steps ve DAG zinciri, döngü, eksik giriş noktası), `TestTrimKeepsOnlyWhatIsReadOfACronWorkflow` |
| N4-12 | Düşük | InferenceService ya da pod kaynaklarındaki MIG anahtarları doğrulanmıyordu: `nvidia.com/mig-constructor` adlı bir kaynak arayüze ulaşıyordu. | Giderildi | MIG profil kuralı NVIDIA’nın biçimine daraltıldı (`1g.20gb`, `1c.3g.20gb`, `1g.10gb+me`) ve model kaynaklarında da uygulanır; uymayan anahtar atılır. Aynı kural `GPU_SHOWN_PROFILES` ve Thanos’tan türetilen adlar için de geçerlidir. | `TestOwnerTextThatCannotBeShownIsNotPassedOn` |
| N4-13 | Düşük | Ekiplerin yazdığı metin viewer’a doğrulanmadan ve sınırsız gidiyordu: CronWorkflow `timezone`’u ve zamanlamaları, `ModelFormat`, ScaledObject cron tetikleyicisinin başlangıç, bitiş ve timezone’u. | Giderildi | `display.Showable` ile sınırlanır (zamanlama ve tetikleyici alanları 100, timezone ve model biçimi 64 bayt); uymayan değer iletilmez, yerine boş değer ve “cannot be shown” hatası gelir. | `TestScheduleTextThatCannotBeShownIsNotPassedOn`, `TestOwnerTextThatCannotBeShownIsNotPassedOn` |
| N4-14 | Düşük | vLLM `model_name` ve `workload` etiketleri yalnızca kesiliyordu, doğrulanmıyordu; kesme iki seriyi aynı ada düşürebiliyordu. `GPU.Namespaces` namespace kuralından geçmiyordu. | Giderildi | Model adı gösterilemiyorsa seri atılır, iş yükü adı gösterilemiyorsa boş bırakılır; kesme yapılmaz. Namespace’ler her listede namespace adı kuralından geçer. | `TestVLLMLabelsThatCannotBeShownAreNotPassedOn` |
| N4-15 | Düşük | Çalışma geçmişinde sınır yoktu: bir işin adını taşıyan binlerce Workflow yanıtı şişirebiliyordu. | Giderildi | Bir CronWorkflow’un en yeni 50 Workflow’u okunur, başka bir hesap yapılmadan önce. | `TestRunHistoryIsBounded` |
| N4-16 | Düşük | `INPUT_SERVER` gibi değerler kimlik bilgisi taşıyabilir (`postgres://kullanici:parola@sunucu`, `Server=x;Password=y`). İlk düzeltmedeki yasak listesi gerçekçi değerleri kaçırıyordu (`AccountKey=`, `SharedAccessKey=`, SAS adresindeki `sig=`, `Pass = x`, `apikey=`). | Giderildi | Yasak listesi yerine alan başına izin listesi, kırpma sırasında ve okurken: sunucu bir ana makine adı (isteğe bağlı SQL Server örneği `\ÖRNEK` ve `,port`/`:port`); veritabanı, şema ve tablo harf (Türkçe dahil), rakam, boşluk ve `_ $ # . [ ] -` (en çok 128, `=` ve `;` yok); `EXPERIMENT_ID` harf, rakam ve `. _ -` (en çok 64); `LIMIT` en çok 12 rakam. Uymayan değer boş saklanır ve boş gösterilir. | `TestJobEnvValuesMustHaveTheFormOfTheirField` |
| N4-17 | Düşük | Önbellek her nesnenin annotation’larını tutuyordu. | Giderildi | Her türde yalnızca okunan annotation’lar kalır: `workflows.argoproj.io/scheduled-time`, `autoscaling.keda.sh/paused`, `autoscaling.keda.sh/paused-replicas`; `last-applied-configuration` dahil diğerleri atılır. InferenceService, LLMInferenceService, ServingRuntime ve ScaledObject spec’leri olduğu gibi önbellekte tutulur (bunlar namespace’e erişimi olanların zaten gördüğü nesnelerdir); yanıta bunlardan yalnızca model türü ve runtime adı, image’lar, model biçimi, `storageUri` (kimlik bilgisi ve sorgu atılmış), endpoint adresi, replika sınırları, GPU ve MIG sayıları, durum koşulları ve ScaledObject’in hedefi, sınırları, cron tetikleyicileri ve tetikleyici türleri gider. | `TestTrimKeepsOnlyTheAnnotationsThatAreRead` |
| N4-18 | Orta (sürümü durdurdu) | `podSpecPatch` metin olarak aranıyordu; kodlama ile atlatılıyordu (`"\x49NPUT_TABLE"` yazılmış bir YAML yaması). | Giderildi | Yama kırpma sırasında güvenli YAML okuyucusuyla çözülür (YAML ya da JSON). Çözülemezse, herhangi bir yerinde `{{` varsa ya da herhangi bir `containers`, `initContainers` veya `ephemeralContainers` kaydında `env` veya `envFrom` varsa belirsizdir; adlara bakılmaz. Yalnızca `priorityClassName`, `nodeSelector`, `tolerations`, `resources` değiştiren yama zararsızdır. Her düzeyde (spec, `templateDefaults`, her template) uygulanır; yalnızca işaret saklanır. | `TestTablesAreShownOnlyWhenTheSpecIsUnambiguous` (iş akışı düzeyinde JSON yaması, kaçışlı YAML adı, init container yaması, çözülmeyen yama, `templateDefaults` yaması, zararsız yama) |
| N4-19 | Orta (sürümü durdurdu) | Asıl iş giriş noktasından değil, `hooks` (iş akışı, adım ve görev düzeyinde, her kanca adıyla, `template` ya da `templateRef`) ya da `onExit` (iş akışı, adım ve görev düzeyinde) üzerinden çalışabiliyordu; giriş noktası yem olabiliyordu. | Giderildi | Kırpma bu başvuruları saklar. Bir kanca ya da `onExit` içindeki `templateRef` belirsizliktir; spec içindeki kanca ve çıkış template’leri çağrı gibi izlenir ve ulaşılan bir container iş değişkenlerini taşıyorsa belirsizdir: tablolar yalnızca giriş noktası yolundan ve tek bir container’dan gelir. İş değişkeni taşımayan bir çıkış işleyicisi (e-posta gönderen) zararsızdır. | Aynı test (`hooks.exit.template`, `onExit`, adım kancasında `templateRef`, görev `onExit`’i, e-posta çıkış işleyicisi) |
| N4-20 | Düşük | `workflowSpec.templates` içinde aynı adı taşıyan iki template’ten hangisinin okunduğu belirsizdi. | Giderildi | Aynı ad iki kez varsa belirsizdir. | Aynı test (“two templates with one name”) |
| N4-21 | Düşük | Adı Argo ifadesiyle kurulan bir ortam değişkeni (`name: "{{item}}"`) çalışma anında düz bir `INPUT_*`/`OUTPUT_*` değerini ezebiliyordu ve kırpma onu sessizce atıyordu; `podSpecPatch` içindeki strategic-merge yönergeleri (`$patch: replace`, `$retainKeys`, `$setElementOrder/…`) `env` anahtarı olmadan env’i silip değiştirebiliyordu; yamanın anahtarları büyük/küçük harfe duyarlı karşılaştırılıyordu (`Env`). | Giderildi | Adı düz bir değişken adı olmayan (`^[A-Za-z_][A-Za-z0-9_]*$`) ya da `{{` içeren bir girdi, ya da girdi listesi olmayan bir `env`, container’da bir işaret bırakır; ulaşılan bir container’da (ve `templateDefaults`’ta) bu işaret belirsizliktir. Yamada `$` ile başlayan herhangi bir anahtar belirsizliktir; `containers`, `env` ve benzeri anahtarlar büyük/küçük harf ayırmadan karşılaştırılır. | `TestTablesAreShownOnlyWhenTheSpecIsUnambiguous`, `TestTrimMarksEnvNamesMadeAtRunTime` |

## 0.0.41 Turu

Bu sürüm dönem raporunu ekler: son 7, 14 ve 30 günün, her ayın ve her yılın tahmin edilen satır, LLM isteği, token ve LiteLLM harcaması (README, “Dönem Raporu”). Uygulama ilk kez bir şey yazar: kendi diskine tek bir dosya. Bu turda değişen sınırlar aşağıdadır.

### Yeni Yazma Yolu

| Konu | Nasıl |
|---|---|
| Ne yazılır | Yalnızca `REPORT_DATA_DIR/report.json`: günlük ve aylık toplamlar (metrik → model adı → sayı). Anahtar, token, kullanıcı ya da takım yoktur. `REPORT_DATA_DIR` boşsa hiçbir şey yazılmaz. |
| Nereye | Template’in oluşturduğu `<APP_NAME>-report` PVC’si (`ReadWriteOnce`), yalnızca `dashboard` container’ına `/var/lib/mlops-monitor/report` olarak bağlanır. Kök dosya sistemi salt okunur kalır; oauth-proxy diski görmez. `fsGroup` verilmez (restricted SCC atar). Yol açılışta doğrulanır: mutlak ve temiz olmalı, `/` olamaz. |
| Nasıl | `os.CreateTemp` ile aynı dizinde `0600` izinli geçici dosya, `Sync`, ardından `os.Rename` ile yerine taşıma: çökme yarım dosya bırakmaz. Yalnızca içerik değiştiğinde ve en çok 15 dakikada bir yazılır. 16 MiB’ı aşan içerik yazılmaz; yazılamayan içerik kaynak durumunu “error” yapar. Açılışta yarım kalmış yazmaların `.report.json-*.tmp` dosyaları silinir. |
| Okurken | En çok 16 MiB okunur. Dosya JSON değilse ya da biçimi tutmuyorsa, `version` 1 değilse, sınırı aşıyorsa ya da JSON’dan sonra veri varsa dosya kullanılmaz ve **üzerine yazılmaz**: `report.json.bad-<unix>` adıyla kenara alınır (en yeni üç tanesi kalır). Kenara alınamazsa uygulama o çalışma boyunca hiç yazmaz. İzin verilmeyen tek bir kayıt (geçersiz gün ya da ay, bilinmeyen metrik, negatif ya da sonlu olmayan değer, `display.Showable`’dan geçmeyen ad, geçersiz gün sayısı) yalnızca kendisi atılır; log’a sorunun türü yazılır, değeri yazılmaz. Tarayıcıya giden hata metni sabittir, dosya yolu ya da ayrıştırıcı hatası içermez. |
| Kod | Dosya yazan tek kaynak `internal/report/store.go`’dur. `TestTheAppOnlyReads` başka bir dosyada `os.CreateTemp`, `os.Rename`, `os.Remove`, `os.WriteFile` vb. görürse, Template’e başka bir yazılabilir bağlama, başka bir PVC ya da yeni bir RBAC fiili eklenirse ve Deployment `Recreate` değilse kırılır. |
| Değişmeyen | Dışarıya yalnızca `GET`/`HEAD` gider (`internal/readonly`); yeni RBAC fiili yoktur; `/api/report` yalnızca `GET` kabul eder ve parametre almaz. |

### LiteLLM Alan İzin Listesi

Günlük harcama `GET /user/daily/activity?start_date&end_date&page&page_size=1000` ile, mevcut `internal/litellm` istemcisiyle okunur (yalnızca `GET`, yönlendirme izlenmez, yanıt en çok 16 MiB, hata metni LiteLLM’in yanıtını içermez). Yanıt, yalnızca şu alanları adlandıran tipli yapılara çözülür:

- `results[].date` (`YYYY-MM-DD` değilse gün atılır),
- `results[].breakdown.model_groups[<grup>].metrics.spend`, `.api_requests`, `.total_tokens` (yoksa `.prompt_tokens + .completion_tokens`),
- `metadata.total_pages`, `metadata.has_more` (en çok 20 sayfa).

`api_key_breakdown`, `api_keys`, `teams`, `entities` ve diğer alanlar (anahtar hash’leri, anahtar adları, kullanıcı kimlikleri) hiç çözülmez, saklanmaz, iletilmez. Grup adı `display.Showable`’dan geçmezse atılır. 404, “bu LiteLLM sürümünde uç yok” olarak sabit bir mesajla bildirilir. Testler: `TestLiteLLMDailyActivityReadsOnlyModelGroupFigures` (yanıttaki anahtar hash’i, anahtar adı, kullanıcı ve takım çıktıda yok), `TestLiteLLMWithoutTheDailyAPI`, `TestLiteLLMErrorsDoNotQuoteTheAnswer`.

### Thanos Sorguları Ve Viewer’a Giden Kısım

Sorgular sabittir; metne yalnızca ConfigMap’teki `BATCH_METRICS_NAMESPACE` ve `GPU_RESOURCE_NAME` (tırnaklı etiket değerleri olarak, mevcut kurallarla doğrulanmış; GPU ifadeleri `insight.GPUTotals` ile paylaşılır) ve sunucunun hesapladığı saniye sayısı girer. Model adları Kullanım sayfasıyla aynı kuraldan geçer (`insight.UsageKey`, `insight.IsNamespace`; kod paylaşılır, kopyalanmaz). `/api/report` viewer’a da gider: yalnızca toplamlar ve model ya da model grubu adları içerir; kaynak hata metinleri sabittir. Bellekteki ve dosyadaki veri metrik ve gün başına 500 adla, yanıt metrik başına 50 adla, aylar 36 ile sınırlıdır.

### Denetim Bulguları (0.0.41)

| No | Önem | Bulgu | Durum | Neden / Düzeltme | Test |
|---|---|---|---|---|---|
| M1 | Orta | Dosyadaki tek bir hatalı kayıt (ad, metrik, sayı, gün) bütün dosyayı reddettiriyor, aylık birikimin tamamını kenara aldırıyordu. | Düzeltildi | Hatalı kayıt atılır, türü log’a yazılır (değeri yazılmaz); yalnızca JSON olmayan, sürümü farklı, sınırı aşan ya da arkasında veri olan dosya kenara alınır. | `TestDecodeDropsBadEntriesAndKeepsTheRest`, `TestDecodeRefusesOnlyAFileItCannotRead` |
| M2 | Orta | Kapanmış günde Thanos rakamları yalnızca büyüdüğü için bir kez fazla okunan gün kendiliğinden düzelmez. | Kabul edildi | Saklama sonundaki eksik okumaya karşı kural gerekli; fazla sayım kalır ve operatör düzeltir: pod durdurulur, PVC’deki `report.json` (düz JSON) dosyasında o gün düzeltilir ya da silinir (README, “Dönem Raporu”). | `TestAClosedDaysThanosFiguresOnlyGrow` |
| L3 | Düşük | Yarım kalan bir yazmanın `.report.json-*.tmp` dosyaları diskte birikiyordu. | Düzeltildi | Açılışta yalnızca bu desene uyan dosyalar silinir. | `TestLoadRemovesLeftoverTemporaryFiles` |
| L4 | Düşük | `write`, kilidi `fsync` boyunca tutuyordu; yavaş bir disk `/api/report` yanıtlarını bekletiyordu. | Düzeltildi | Karar kilit altında, yazma kilit dışında, sonuç yeniden kilit altında kaydedilir; yazan tek goroutine’dir. | `go test -race ./internal/report/...` |
| L5 | Düşük | Aylar metrik başına 500 ada kadar büyüyebiliyor, 8 MiB sınırı aşılınca bellek ile disk ayrışabiliyordu. | Düzeltildi | Ay, günleri toplanınca metrik başına en büyük 100 adı tutar; sınır 16 MiB; yazılamayan içerik kaynak durumunu sabit bir mesajla “error” yapar ve bir yazma başarılı olana kadar öyle kalır. | `TestRollUpKeepsTheLargestKeysOfAMonth`, `TestSaveWritesOwnerOnlyAndLoadsBack` |
| L6 | Düşük | `REPLICAS` varsayılanı testle korunmuyordu; ReadWriteOnce diskin tek yazanı olmalıdır. | Düzeltildi | Test varsayılanın `"1"` olduğunu doğrular. | `TestTheAppOnlyReads` |
| L7 | Düşük | PVC’nin yazılabilir olması restricted SCC’nin `fsGroup` atamasına dayanır. | Kabul edildi | Template `fsGroup` vermez (SCC’ye bırakır); README’de kurulumdan sonra rapor dosyası hatası görülürse disk izinlerine bakılması anlatıldı. | — |
| L8 | Düşük | Kenara alınan dosya bir öncekini siliyordu: art arda iki bozulmada ilk kanıt kayboluyordu. | Düzeltildi | `report.json.bad-*` dosyalarından en yeni üç tanesi tutulur, yalnızca daha eskileri silinir. | `TestACorruptFileIsSetAsideNotOverwritten` |
| I9 | Bilgi | `REPORT_STORAGE_SIZE` varsayılanı `10Gi`, dosyanın boyutuna göre büyüktür. | Kabul edildi | Kurumun storage class’larının verdiği olağan en küçük boyut; dosya en çok birkaç on MiB’tır. | — |
| I10 | Bilgi | `web/src/lib/pdf.ts` başlığındaki `.replace(/[\u0080-ÿ]/g, '')` gereksizdi (sonucu sabit bir metindi). | Düzeltildi | Aynı çıktıyı veren düz metinle değiştirildi; PDF baytları değişmedi. | `web/test/pdf.test.ts` |
| I11 | Bilgi | `govulncheck` GO-2026-7038’i Go standart kütüphanesinde bildirdi. | Kabul edildi | `govulncheck`’e göre zafiyetli kod uygulamadan çağrılmıyor (erişilemez). Go ≥ 1.27.5 çıktığında imaj onunla yeniden derlenecek. | — |
| I12 | Bilgi | Thanos’un 24 saatlik adımı yaz saati uygulanan bir saat diliminde geçiş günlerinde takvim gününden bir saat kayar. | Kabul edildi | Gün doğru etiketlenir, yalnızca o günün penceresi bir saat kayar; `Europe/Istanbul`’da yaz saati yoktur. | — |
| L13 | Düşük | `REPORT_DATA_DIR` içindeki `*`, `?`, `[` geçici dosya temizliğinde ve `.bad-*` döndürmesinde desen olarak okunabilirdi. | Düzeltildi | Bu karakterler ve `\` yapılandırmada reddedilir; açılış hatası verir. | `internal/config` testleri |
| L14 | Düşük | Sınırın tamamı kadar küçük anahtarlarla doldurulmuş bir dosya bellekte birkaç kat büyüyebilirdi. | Düzeltildi | Dosya sınırı 16 MiB’a indi (olağan boyut birkaç MiB). Dosyaya yazabilen biri zaten uygulamanın kendi diskine erişebilendir. | — |
| L15 | Düşük | `/api/report` her istekte yeniden hesaplanıyordu; döngüyle istek atan oturum açmış bir kullanıcı CPU harcatabilirdi. | Düzeltildi | Hesaplanan yanıt 30 saniye boyunca tüm isteklere verilir. | `internal/report` testleri |
| I16 | Bilgi | M2 ile “taklit edilebilir Thanos serisi” kabulü birleşince, sahte bir örnek kapanmış güne yazılırsa 36 ay kalır. | Kabul edildi | Gizlilik değil bütünlük sorunu; düzeltme M2’deki elle düzeltmedir. Batch metrikleri için `BATCH_METRICS_NAMESPACE` mutlaka verilmelidir, böylece yalnızca platformun exporter’ı sayılır. | — |

## 0.0.45 Turu

Bu sürüm üç şey ekler: üçüncü bir rol (`managers`, yönetici), editörün yönetici sayfalarını doğrudan uygulamada düzenlemesi ve her sayfanın hangi rolün menüsünde görüneceğinin seçilmesi. Uygulama ilk kez dışarıdan bir yazma isteği kabul eder. Bu turda değişen sınırlar aşağıdadır.

### Yönetici Rolü

Yetki dosyasına isteğe bağlı üçüncü bir liste eklendi: `managers` (`viewers` ve `editors` ile aynı kurallar, `"*"` dahil; yazılmazsa kimse yönetici değildir). Kullanıcı en yüksek rolünü alır: editör > yönetici > viewer. `/api/me` `role: "editor" | "manager" | "viewer" | ""` döner. Yönetici sunucuda her konuda viewer gibi işlem görür: `forViewer` aynı kesimi uygular, editöre özel uçlar (`/api/litellm`, `/api/history`) `403` döner. Eski bir imaj `managers` anahtarını bilinmeyen anahtar sayıp açılmaz (kapalı başarısızlık). Testler: `TestManagersRole`, `TestExampleAccessFileIsValid`.

### Sayfa Görünürlüğü Bir Veri Sınırı Değildir

`GET /api/pages` yönetici ve viewer’a yalnızca kendi rolüne açık sayfaları, `roles` alanı olmadan gönderir; editör hepsini rolleriyle alır. Ama bütün yönetici sayfaları aynı veri uçlarını (`/api/dashboard`, `/api/insight`, `/api/report`) kullanır ve bu uçlar yönetici ile viewer’a aynı veriyi verir. Bir sayfayı bir rolden gizlemek menüyü düzenler, o sayfadaki rakamları o rolden saklamaz. README’de (“Yönetici Görünümü”, “Erişim Ve Yetki”) ve yetki dosyası örneğinde açıkça yazıldı. Test: `TestGetIsFilteredByRole`.

### Gelen İlk Yazma İsteği

| Konu | Nasıl |
|---|---|
| Ne kabul edilir | `PUT /api/pages/<id>` (gövde `{ "widgets": [...]?, "roles": [...] }`) ve `DELETE /api/pages/<id>`, ikisi de `204`. Diğer bütün yollar yalnızca `GET` kabul eder; `/api/pages` yalnızca `GET`, `/api/pages/<id>` yalnızca `PUT`/`DELETE` (`405`). |
| Kim | Rol sunucuda, isteğin kendi token’ıyla bulunan gruplardan denetlenir: yalnızca editör. Yönetici, viewer ve rolsüz kullanıcı `403` alır (rolsüz kullanıcı zaten `Guard`’da durur). |
| CSRF | `X-MLOps-Monitor: 1` başlığı zorunludur; başka bir sitenin sayfası bu başlığı CORS ön kontrolü olmadan ekleyemez ve uygulama ön kontrole hiçbir CORS başlığıyla yanıt vermez. Ayrıca `Sec-Fetch-Site` varsa `same-origin` olmalı, `Origin` varsa ana makinesi isteğin `Host`’uyla aynı olmalıdır (`null` reddedilir). Hepsi `403`. |
| Gövde | `Content-Type: application/json` (parametre serbest; değilse `415`); en çok 64 KiB (`http.MaxBytesReader`, aşınca `413`); bilinmeyen alanı ve arkasında ikinci bir değeri reddeden katı çözümleme; `roles` zorunlu ve yalnızca `manager`/`viewer`, tekrarsız; `widgets` verilirse ortak ekran dosyasıyla aynı doğrulayıcıdan geçer (`screens.CheckWidgets`: 1–40 kart, kimlik deseni, genişlik, en çok 10 düz seçenek; kod paylaşılır, kopyalanmaz). Hata `400`. |
| Sayfa kimliği | Yalnızca beş hazır yönetici sayfası: `exec`, `exec-usage`, `exec-capacity`, `exec-inventory`, `exec-teams`. Diğerleri (`exec-reliability` dahil) `404`. Kimlik dosya adına ya da yola hiç girmez. |
| Dosya | `REPORT_DATA_DIR/pages.json`, `0600`, aynı dizinde geçici dosya + `Sync` + `Rename`; en çok 256 KiB. Yazmalar tek bir kilitle sıralanır; dosyaya yazılamazsa bellek değişmez (`500`, sabit mesaj). Açılışta dosya katı çözümlenir; bozuksa üzerine yazılmaz, `pages.json.bad-<unix>` olarak kenara alınır (en yeni üçü kalır) ve sayfalar hazır hâliyle başlar; okunamaz ya da kenara alınamazsa düzenleme o çalışma boyunca kapalıdır. `REPORT_DATA_DIR` boşsa düzenleme kapalıdır: `GET` `editable: false` döner, yazma `409` alır. |
| Kod | Dosya yazan kod `internal/report/store.go`’dan `internal/datafile`’a taşındı ve iki dosya için ortaktır. `TestTheAppOnlyReads` artık şunları da yakalar: `internal/datafile` dışında bir dosya yazma çağrısı ve `internal/pages` dışında `http.MethodPut`/`http.MethodDelete` (`"PUT"` gibi düz metin hiçbir yerde kabul edilmez). |
| Denetim | Her başarılı yazma pod loguna bir satır yazar: `pages: audit: user "<X-Forwarded-User>" saved page <id> (<n> widgets, roles [...])` ya da `reset page <id> to the built-in one`. Gövde log’a yazılmaz; kullanıcı adı `%q` ile yazıldığı için satır sahtelenemez. Reddedilen istek denetim satırı bırakmaz. Test: `TestAuditLineNamesTheWriteNotTheBody`. |
| Değişmeyen | Dışarıya yalnızca `GET`/`HEAD` gider (`internal/readonly`); yeni RBAC fiili, yeni bağlama, yeni PVC yoktur; cluster’a, Azure’a, Thanos’a, LiteLLM’e ya da Nexus’a hiçbir şey yazılmaz. |

Testler: `TestWritesAreGuarded` (yönetici ve viewer `403`, başlıksız ve yanlış değerli CSRF, `cross-site`/`same-site`, başka ve `null` origin, bilinmeyen ve iç içe sayfa kimliği, yanlış yöntem, `Content-Type`, 64 KiB sınırı, bilinmeyen alan, eksik ya da geçersiz rol, boş ve 41 kartlık liste, izin verilmeyen seçenek, iki JSON değeri), `TestSaveResetAndReload`, `TestEditingIsOffWithoutADirectory`, `TestABadFileIsSetAsideNotOverwritten`, `internal/report` dosya testleri (ortak kod üzerinden).

### Denetim Bulguları (0.0.45)

| No | Önem | Bulgu | Durum | Neden / Düzeltme | Test |
|---|---|---|---|---|---|
| P1 | Bilgi | Sayfa görünürlüğü veri sınırı değildir; bir sayfayı gizlemek, o sayfanın verisini gizlemez. | Kabul edildi | Bütün yönetici sayfaları aynı uçları kullanır; görmemesi gereken kişiler uygulamaya hiç alınmamalıdır. README ve yetki dosyası örneğinde yazıyor. | `TestGetIsFilteredByRole` |
| P2 | Düşük | CSRF koruması ayrı bir token değil; özel başlığa ve tarayıcının fetch üst verisine dayanır. | Kabul edildi | Özel başlık, başka bir sitenin isteğini CORS ön kontrolüne zorlar ve uygulama ön kontrolü kabul etmez; `Sec-Fetch-Site` ve `Origin` ikinci bir kontroldür. Oturum çerezi oauth-proxy’nindir. | `TestWritesAreGuarded` |
| P3 | Düşük | `Origin` kontrolü, oauth-proxy’nin `Host` başlığını uygulamaya olduğu gibi iletmesine dayanır (`--pass-host-header`, varsayılan açık). | Kabul edildi | İletmezse sonuç kapalı başarısızlıktır: tarayıcıdan gelen kayıt `403` alır, açık bir yol oluşmaz. Cluster’da denenmeli (Doğrulanamayanlar, 12). | — |
| P4 | Düşük | İki editör aynı sayfayı aynı anda kaydederse sonuncusu kazanır; sürüm denetimi yoktur. | Kabul edildi | Editör sayısı az; her yazma denetim satırı bırakır, önceki hâl log’dan anlaşılır. | — |
| P5 | Düşük | Bir editörün yazma sıklığı sınırlı değildir. | Kabul edildi | Yazma yalnızca güvenilen editörlere açık, tek kilitle sıralı ve dosya 256 KiB ile sınırlı. | — |
| P6 | Bilgi | Denetim satırları yalnızca pod logundadır; saklama süresi cluster’ın log toplama ayarına bağlıdır. | Kabul edildi | İstenirse cluster log yönlendirmesinde `pages: audit:` satırları ayrıca saklanır. | — |
| P7 | Düşük | `GET /api/pages`, bir editörün kaydı diske yazılırken (fsync) aynı kilidi bekliyordu. | Düzeltildi | Okuma ayrı bir okuma kilidiyle yapılır; yazma kilidi yalnızca yazanları sıraya koyar. | `go test -race ./internal/pages/...` |
| P8 | Bilgi | JSON gövdesinde aynı anahtar iki kez geçerse sonuncusu alınır. | Kabul edildi | Doğrulama sonuçta kalan değere yapılır; atlatma yolu yoktur. | — |
| P9 | Bilgi | Editör grubundan çıkarılan biri, grup önbelleği yüzünden en çok 60 saniye daha yazabilir. | Kabul edildi | Önceden de okuma için geçerli olan önbellek süresidir; kısaltılırsa her istek OpenShift’e daha sık sorulur. | — |

## 0.0.47 Turu

Bu sürümde editör, tarayıcısında kurduğu kişisel ekranı Azure Repos’a PR açmadan uygulamadan yayınlar. Yayındaki ekranlar 0.0.45’in sayfa ayarlarıyla aynı dosyada (`pages.json`, isteğe bağlı yeni `screens` alanı; sürüm 1 kalır, eski dosyalar aynen okunur) ve aynı korumaların arkasında tutulur.

### Yeni Yazma Yolu

| Konu | Nasıl |
|---|---|
| Ne kabul edilir | `PUT /api/pages/screens/<id>` (gövde: ortak ekran dosyasındaki ekran biçimi + `roles`) ve `DELETE /api/pages/screens/<id>`, ikisi de `204`; olmayan ekranı silmek `404`. Kod `internal/pages/pages.go` içindedir; `TestTheAppOnlyReads` değişmeden geçer. |
| Kim, CSRF, gövde | Sayfa yazmasıyla aynı yoldan geçer: yalnızca editör (`403`), `X-MLOps-Monitor: 1`, `Sec-Fetch-Site`/`Origin` kontrolü, `application/json` (`415`), 64 KiB (`413`), katı çözümleme, tek yazma kilidi, dosya 256 KiB. |
| Doğrulama | Ortak dosyanın kuralları (`screens.CheckScreen`, kod paylaşılır): kimlik deseni, başlık, açıklama, `audience`, namespace’ler, kartlar, `groups` (`"*"` yok). Ek olarak: gövdedeki `id` adresle aynı; kimlik bir uygulama sayfası (`exec…`, `overview`, `screen` vb.) ya da ortak dosyadaki bir ekran olamaz; `replaces` kabul edilmez; `roles` yalnızca `manager`/`viewer`; `audience` `manager` değilse `roles` ve `groups` boş olmalı; en çok 50 ekran (`409`). |
| Sorgu yok | Yayındaki ekran PromQL taşıyamaz: `query` gibi bilinmeyen alanlar reddedilir, metrik kartı yalnızca ortak dosyada tanımlı bir metrik kimliğini gösterebilir (yoksa `400`). Sorgular yine yalnızca ortak dosyadan gelir. |
| Denetim | `pages: audit: user "<X-Forwarded-User>" published screen <id> (<n> widgets, roles [...], <n> groups)` ya da `unpublished screen <id>`. Gövde ve grup adları log’a yazılmaz. |

### Görünürlük Kuralı

Editör her yayındaki ekranı görür. Yönetici ya da viewer bir ekranı yalnızca `audience` `manager` ise **ve** rolü `roles` içindeyse **ya da** OpenShift gruplarından biri `groups` içindeyse görür; ikisi de boşsa ekran yalnızca editörlerindir. `GET /api/pages` ekranları kullanıcıya göre süzer ve editör olmayana `roles`/`groups` alanlarını göndermez.

Ortak dosyadaki ekranlarda olduğu gibi menü bir veri sınırı değildir, tek istisna özel metriklerdir: bir metriğin sonucu (`/api/insight`) ve tanımı (`/api/screens`) editör olmayana yalnızca görebildiği bir ortak ya da yayındaki ekran o metriği gösteriyorsa gönderilir (`ManagerMetrics` ∪ `pages.Store.Metrics`, aynı kural).

Testler: `TestPublishedScreensVisibility` (rol ve grupla görünürlük, `audience` kuralı, editör olmayana rol/grup gitmemesi, metrik görünürlüğü, kaldırma), `TestPublishIsGuarded` (yönetici ve viewer `403`, CSRF, `Content-Type`, 64 KiB, adresle uyuşmayan kimlik, sayfa ve ortak dosya kimliği çakışması, bilinmeyen metrik, `mlops` ekranında rol/grup, `"*"`, `replaces`, `query` alanı, 50 sınırı), `TestBadPublishedScreensInTheFile`, `TestAuditLineNamesTheWriteNotTheBody`, `TestExtraMetricsAreSentToTheViewer`.

### Denetim Bulguları (0.0.47)

| No | Önem | Bulgu | Durum | Neden / Düzeltme | Test |
|---|---|---|---|---|---|
| Y1 | Düşük | Aynı kimlikle yeniden `PUT` var olan yayındaki ekranın üzerine yazar. | Kabul edildi | Yalnızca editörler yazar ve “Kaydet” bunu bilerek kullanır; arayüz yeni yayında çakışan kimliğe boş bir kimlik verir. Her yazma denetim satırı bırakır. | — |
| Y2 | Bilgi | Ortak dosyaya sonradan yayındaki bir ekranla aynı kimlikte ekran eklenirse adres ortak dosyadakini açar. | Kabul edildi | Yayın sırasında çakışma reddedilir; sonradan oluşan çakışmada ortak dosya önceliklidir, yayındaki ekran editör menüsünde kalır. | web `pages.test.ts` |
| Y3 | Düşük | Bir editör, ortak dosyada yalnızca bir grubun ekranındaki bir özel metriği yayındaki bir ekrana koyarak başka rol ya da gruplara açabilir (tanım ve sonuç; PromQL asla). | Kabul edildi | Yayınlama editörlere açıktır ve editörler güvenilen kişilerdir; README “Ekran Yayınlama”da yazılıdır. İstenirse yayındaki ekranlarda yalnızca grupsuz ortak ekranlardaki metrikler kabul edilebilir. | — |
| Y4 | Bilgi | `system:authenticated` gibi OpenShift sanal grupları oturum açan herkesi kapsar. | Düzeltildi | Yayındaki ekranlarda `system:` ile başlayan grup adları reddedilir; herkese açmak için roller kullanılır. | `TestPublishedScreenRefusesSystemGroups` |

## Bilerek Kabul Edilenler

Bunlar bulgu olarak raporlandı ve değiştirilmedi. Kurumun güvenlik ekibi farklı karar verirse her biri için yapılacak iş belirtilmiştir.

| Konu | Neden | İstenirse |
|---|---|---|
| LiteLLM kullanıcı ve takım üyesi e-postaları giriş yapan herkese görünür. | Arayüzün Kullanıcılar ve Takımlar sayfaları bu veriyi gösterir; erişim artık kimlik doğrulamalı ve grup kısıtlıdır. | İzin listesinden `user_email` çıkarılır (tek satır). |
| LiteLLM varsayılan adresi `http`, anahtar master key. | Cluster içi servis adresi; mevcut kurulum böyle. | LiteLLM’de TLS açılır ve `proxy_admin_viewer` anahtarı verilir; kod değişikliği gerekmez. |
| Kubernetes watch hata metni ve node adları arayüzde görünür. | MLOps ekibinin teşhis için ihtiyacı var; görüntüleyenler yetkili. | Hata metni yerine sabit mesaj gösterilir. |
| Sırlar ortam değişkeni olarak gelir. | OpenShift’te yaygın desen; `AZURE_TOKEN_FILE` zaten destekleniyor. | LiteLLM anahtarı için de dosya desteği eklenir. |
| Batch tabloları, namespace sahibinin kendi CronWorkflow’unda bildirdiği değerlerdir. | Kurallar belirsiz bir spec’i göstermeyi reddettirir; bir işin çalışma anında gerçekte ne yaptığını kanıtlayamaz (ör. container’ın içindeki kod başka bir tabloya yazabilir). Hiçbir kural bir ekibin, başka bir ekibin işi için gösterileni değiştirmesine izin vermez: tablolar yalnızca işin kendi nesnesinden okunur. | İşin gerçekten yazdığı tablo, veritabanının kendi denetim kayıtlarından doğrulanır. |
| Çıkış trafiği kısıtsız. | Dış adresler NetworkPolicy ile tanımlanamaz. | Platform ekibi EgressFirewall tanımlar (adres listesi README’de). |
| LiteLLM harcaması model grubu başına viewer’a da görünür (dönem raporu). | Yönetici görünümünün amacı budur; yalnızca toplamdır, anahtar, kullanıcı ya da takım içermez. | `/api/report` viewer için `spend` alanlarını çıkarır (sunucuda birkaç satır). |
| Thanos’taki seriler, metrik yayımlayabilen her iş yükünce taklit edilebilir (GPU rakamları, `BATCH_METRICS_NAMESPACE` boşken batch metrikleri). | Kaynağı sınırlayan `prometheus=`/`job=` etiketleri bu ortamda doğrulanamadı; yanlış bir etiket kartları boşaltır. | Batch için `BATCH_METRICS_NAMESPACE` verilir; GPU adları `GPU_SHOWN_PROFILES` ile sınırlanır; doğrulandıktan sonra sorgulara kaynak etiketi eklenir. |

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
8. **Nexus’un bilinmeyen etikete verdiği yanıt** (404 beklenir; başka bir kod “Hata” olarak görünür), `HEAD` isteğine yanıt verip vermediği (vermiyorsa `REGISTRY_CHECK_METHOD=GET`) ve `HEAD`’i “Last downloaded” olarak kaydedip kaydetmediği (N4-02; nasıl denenir: README, “Nexus Image Kontrolü”).
9. **Chart’ın `values.yaml` dosyasını nasıl okuduğu.** Karşılaştırma Helm 3’ün kullandığı okuyucuyla yapılır; kurumdaki chart ve dağıtım aracı başka bir okuyucu kullanıyorsa ayrışma kontrolü eksik kalabilir.
10. **0.0.40’ın yeni sorguları ve verisi.** Batch metrikleri (`mlops_batch_*`) ve profil başına GPU sorguları sahte Thanos ile test edildi. CronWorkflow’ların ortam değişkenlerinin bu adlarla ve düz değer olarak yazıldığı, diğer ortamların dallarının Azure DevOps’ta yokken 404 döndüğü ve OAuth girişinde oluşan `OAuthClientAuthorization` nesnesi cluster’da görülmedi.

11. **0.0.41’in dönem raporu.** LiteLLM’in `/user/daily/activity` ucu kurumdaki sürümde denenmedi (yanıt biçimi LiteLLM kaynak kodundan alındı); PVC’nin restricted SCC altında yazılabilir olduğu, `Recreate` stratejisine `oc apply` ile geçiş (`rollingUpdate: null`) ve günlük sorguların gerçek Thanos’taki maliyeti cluster’da görülmedi.
12. **0.0.45’in sayfa düzenleme isteği gerçek giriş akışında.** oauth-proxy’nin `PUT`/`DELETE` isteklerini ve `X-MLOps-Monitor` başlığını uygulamaya ilettiği ve `Host` başlığını koruduğu (`Origin` kontrolü buna dayanır) cluster’da denenmedi; kaynak koduna göre böyledir.

## Testleri Çalıştırma

```sh
go vet ./... && go test -race -count=1 ./...
npm test --prefix web && npm audit --prefix web
go run golang.org/x/vuln/cmd/govulncheck@latest ./...
```

Güvenlik regresyon testleri `internal/*/security_test.go`, `internal/access`, `internal/yamlsafe`, `internal/values`, `internal/azure`, `internal/schedule`, `internal/screens`, `internal/cluster/watch_trim_test.go`, `internal/report`, `internal/pages`, `deploy/install_test.go` ve `web/test/` içindedir.

İkinci turdan sonra eklenen vLLM motor metrikleri (sabit sorgular ve bunları gösteren kartlar) ayrı bir denetim turundan geçmedi; aynı sabit sorgu tablosunu ve aynı kart bileşenlerini kullanır.
