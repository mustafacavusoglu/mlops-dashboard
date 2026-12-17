# MLOps Monitor

OpenShift üzerindeki yapay zekâ platformunu tek adresten izleyen, salt okunur bir dashboard: LLM ve ML modelleri, batch işleri, GPU kapasitesi, kullanım ve LiteLLM gateway’i. Hiçbir sisteme yazmaz, veritabanı tutmaz; yalnızca kendi diskinde iki küçük dosya tutar ([Salt Okunur Çalışma](#salt-okunur-çalışma)).

Giriş OpenShift hesabıyla yapılır ve üç rol vardır: **viewer** ve **yönetici** (`managers`) yalnızca Yönetici görünümünü görür, aynı veriyi alır ve yalnızca menüde listelenen sayfalarda ayrışır; **editör** her şeyi görür, ekran oluşturur, yönetici sayfalarını düzenler ve üst bardaki **MLOps | Yönetici** anahtarıyla iki görünüm arasında geçer. Kimin hangi rolde olduğu OpenShift gruplarıyla, küçük bir YAML dosyasından yönetilir ([yetki dosyası](#3-yetki-dosyası)): her rol için bir grup listesi ya da herkes için `*`.

| Görünüm | Kimin için | İçerik |
|---|---|---|
| **MLOps** | Platformu işleten ekip | Model, runtime, pod, ölçek planı ve batch ayrıntıları; LiteLLM anahtar, takım ve model erişimi. |
| **Yönetici** | Yöneticiler | Sade sayfalar: Özet, Kullanım, Kapasite, Envanter, Takımlar. Kubernetes terimi içermez. |
| **Ekranlar** | Editör kurar, herkes görür | Kart kataloğundan kurulan özel ekranlar: hazır, ortak (Git’ten) ve kişisel. Ayrıntı: [docs/ekranlar.md](docs/ekranlar.md). |

**Kurulum yapacaksanız** (ya da bir yapay zekâ asistanına yaptıracaksanız) doğrudan [Canlıya Alma Rehberi](#canlıya-alma-rehberi) bölümüne gidin: adımlar, komutlar ve beklenen sonuçlar sırayla oradadır.

Seçili sayfa, namespace ve filtre URL’de tutulur (`#/batch?ns=kredi-skor&f=critical`); filtreli görünüm link olarak paylaşılabilir.

## MLOps Görünümü

| Sayfa | Kaynak | Sınıflandırma |
|---|---|---|
| LLM modelleri | `LLMInferenceService`, `InferenceService` | Her `LLMInferenceService` LLM’dir. `InferenceService`, çalışan image’ı `LLM_RUNTIME_IMAGE_KEYWORDS` (ör. `vllm`) içeriyorsa LLM’dir. |
| ML modelleri | `InferenceService` | Image `ML_RUNTIME_IMAGE_KEYWORDS` (ör. `triton`) içeriyorsa ML’dir. İki listeye de uyan LLM sayılır. |
| Custom Serve | `InferenceService` | Image’ı iki listeye de uymayan tüm `InferenceService`’ler. |
| Batch modelleri | `CronWorkflow`, `Workflow`, pod | Cluster’daki tüm namespace’lerin CronWorkflow’ları, son çalışmaları ve pod’ları; her işin okuduğu ve yazdığı veritabanı tablosu (CronWorkflow spec’indeki ortam değişkenlerinden). |
| Projeler | Proje JSON’u, proje `values.yaml` | Her proje için namespace var mı, kaç CronWorkflow, InferenceService ve pod bulundu; ekibi, adı ve hangi ortamlarda kurulu olduğu. |
| Genel bakış | Hepsi | Sayılar, namespace dağılımı, sağlık durumu ve “dikkat gerektirenler”. |

**Model türü ve runtime.** Tür, modelin çalışan predictor pod’unun image’ından belirlenir (`kserve-container`); pod yoksa ServingRuntime’ın image’ından. Runtime adı `spec.predictor.model.runtime` alanından, o boşsa KServe’ün kendi seçtiğini yazdığı `status.servingRuntimeName` / `status.clusterServingRuntimeName` alanından okunur (KServe 0.15 ve sonrası). InferenceService’in istediği ServingRuntime namespace’te yoksa model yine doğru sayfada kalır; satırında “InferenceService’in istediği runtime yok” uyarısı, ayrıntısında namespace’teki mevcut runtime adları ve KServe’ün kendi hata mesajı görünür.

**Pod ve replika.** `InferenceService` pod’ları `serving.kserve.io/inferenceservice`, `LLMInferenceService` pod’ları `app.kubernetes.io/name` ve `app.kubernetes.io/part-of=llminferenceservice` etiketleriyle bağlanır. Replika olarak yalnızca predictor (iş yükü) pod’ları sayılır; transformer ve explainer pod’ları listede görünür ama sayılmaz.

**Ölçek planına uyum (KEDA + Thanos).** Zaman bazlı ölçeklenen modeller için son 7 günün özeti: planına uyan model sayısı, ölçek artışı gecikmesi, hedefe ulaşılamayan artışlar, eksik ve fazla GPU-saat. Model ayrıntısında hedef ile sağlıklı replikayı üst üste çizen grafik ve olay tablosu vardır. ScaledObject’in durumu (hazır değil, fallback, duraklatılmış) model sorunu olarak gösterilir. Kurallar için bkz. [Durum kuralları](#durum-kuralları).

**Motor metrikleri (vLLM).** `THANOS_URL` açıksa LLM sayfasındaki her modelin satırında anlık yükü (istek/sn, işlenen istek) ve varsa uyarısı (kuyruk, dolu KV cache, yüksek hata oranı) görünür. Model ayrıntısında vLLM’in kendi metrikleri vardır: işlenen ve kuyruktaki istek, istek ve token hızı, ilk token süresi, token arası süre, yanıt süresi, kuyrukta bekleme (p95’ler), KV cache doluluğu, önbellek isabeti, kesilen istekler ve hata oranı. Aynı veriler “Dil modeli motorları” kartıyla özel ekranlara konabilir.

**Batch işlerinin tabloları.** Bir işin girdi ve çıktı tablosu CronWorkflow’un kendi spec’inden okunur: `spec.workflowSpec.templates` içinde işi çalıştıran container’ın (`container`, `script` ya da `containerSet`; init container ve sidecar değil) ortam değişkenleri. Yalnızca şu on ad okunur ve yalnızca düz `value:` değerleri (`valueFrom` okunmaz):

| Değişken | Gösterilen |
|---|---|
| `INPUT_SERVER`, `INPUT_DATABASE`, `INPUT_SCHEMA`, `INPUT_TABLE` | Girdi tablosu: sunucu, veritabanı, şema, tablo |
| `OUTPUT_SERVER`, `OUTPUT_DATABASE`, `OUTPUT_SCHEMA`, `OUTPUT_TABLE` | Çıktı tablosu |
| `EXPERIMENT_ID`, `LIMIT` | İşin deney kimliği ve satır sınırı (yalnızca editöre) |

Gösterilen tablo, CronWorkflow spec’inin bildirdiğidir; spec bu konuda kesin değilse hiçbir tablo gösterilmez ve iş “tablosu belirsiz” olarak işaretlenir (`tablesUnclear`, editöre ve viewer’a gider). Spec, `entrypoint`’ten başlayarak adımların (`steps`) ve DAG görevlerinin çağırdığı template’ler üzerinden izlenir; yalnızca bu yolla ulaşılan template’lerin container’ları (`container`, `script`, `containerSet`, satır içi template’ler) okunur. Ulaşılmayan artık bir template ne gösterilir ne de sonucu belirsiz yapar. Kesin sayılması için: `entrypoint` olmalı ve bir template’e çıkmalı; iki template aynı adı taşımamalı; yol spec dışına çıkan bir başvuruya (`templateRef`, `workflowTemplateRef`) varmamalı, çünkü orada çalışanın ne olduğu bu nesnede yazmaz; ulaşılan container’lardan tam olarak biri `INPUT_*`/`OUTPUT_*` değişkeni (düz değer ya da `valueFrom`) taşımalı; işin yanında çalışanlar (iş akışının ya da bir adımın veya görevin `onExit`’i ve her `hooks` kaydı) spec dışına çıkmamalı ve ulaştıkları hiçbir container bu değişkenleri taşımamalı (bu değişkenleri taşımayan, ör. e-posta gönderen bir çıkış işleyicisi sorun değildir); `templateDefaults` bu değişkenleri taşımamalı; ve uygulanan hiçbir `podSpecPatch` (spec’in, `templateDefaults`’un ya da ulaşılan bir template’in) çözümlendiğinde herhangi bir container’a `env` ya da `envFrom` vermemeli, `{{` içermemeli ve çözümlenebilmeli (YAML ya da JSON). Yalnızca `priorityClassName`, `nodeSelector`, `tolerations` ya da `resources` değiştiren bir yama sorun değildir. `{{inputs.parameters.tablo}}` gibi bir Argo ifadesi, işin çalışırken aldığı değer olmadığı için gösterilmez; her değer alanının biçiminde olmalıdır, değilse (bağlantı dizesi, anahtar taşıyan bir adres, `Pass = x` gibi; kimlik bilgisi olabilir) ne gösterilir ne de önbellekte tutulur: sunucu bir ana makine adıdır, isteğe bağlı SQL Server örneği ve portuyla (`SQLPROD01\ANALIZ,1433`, `sqldw02.ic.example:1433`); veritabanı, şema ve tablo harf (Türkçe dahil), rakam, boşluk ve `_ $ # . [ ] -` karakterlerinden oluşur, en çok 128 karakter, `=` ve `;` içermez; `EXPERIMENT_ID` harf, rakam ve `. _ -` (en çok 64); `LIMIT` yalnızca rakam (en çok 12); görünmeyen ya da Latin olmayan karakter içeren, satır sonu taşıyan ya da 253 bayttan uzun değer de gösterilmez. Aynı ad iki kez yazılmışsa container’ın aldığı sonuncusu geçerlidir.

Cluster önbelleğine bir CronWorkflow’dan yalnızca okunanlar girer: `schedule`, `schedules`, `timezone`, `suspend`, `entrypoint`; her template’in adı, container’larının (init container ve sidecar dahil) `image` alanı ve işi çalıştıran container’ların bu on değişkeni (düz değeri, alanının biçiminde değilse boş değeri, ya da yalnızca `valueFrom` olduğu); her adımın ve DAG görevinin çağırdığı template’in adı ve satır içi template’i; iş akışının, adımların ve görevlerin `onExit` template adı ve `hooks` kayıtlarının çağırdığı template’in adı; `templateRef` ve `workflowTemplateRef` için yalnızca spec dışına çıkan bir başvuru olduğuna dair bir işaret; `templateDefaults`’tan aynıları; `podSpecPatch`’ten yalnızca tabloları değiştirebileceğine dair bir işaret; durumdan `lastScheduledTime` ve `active`; annotation’lardan yalnızca okunanlar (bkz. [Performans](#performans)). Diğer her şey (diğer ortam değişkenleri, parametre değerleri, komut satırları, betik kaynakları, HTTP başlıkları, kaynak manifestleri, `podSpecPatch` metni) belleğe alınmadan atılır: orada parola olabilir. Liste tablo adıyla da aranabilir. Viewer’a tablo adı gider, sunucu adı gitmez.

**Ekip ve ortamlar (values.yaml).** `AZURE_VALUES_REPO_URL_TEMPLATE` verilirse her projenin kendi deposundaki `values.yaml` (`AZURE_VALUES_PATH`, ör. `Projects/MainProject/values.yaml`) okunur: `project.team`, `project.name`, `project.description` ve `project.batchDeploys` kayıtlarının her biri (`imageId`, `experimentId`, `runId`, `limit`, `enabled`, `cronExpression`, `inputDB`, `outputDB`). Dosya her ortamın dalında okunur: bu cluster’ın ortamı `AZURE_VALUES_BRANCH` (ör. `UAT`), diğerleri `AZURE_VALUES_OTHER_BRANCHES` (ör. `PROD,PROD2`). Projeler sayfası her proje için ortamları gösterir: dosya okundu, o dalda proje ya da dosya yok (hata sayılmaz: proje o ortamda kurulu değildir), okunamadı, henüz okunmadı; ve her ortamdaki kayıt sayısı. Ekip, bu cluster’ın ortamındaki dosyadan alınır ve projenin modellerinde ve işlerinde de gösterilir. Kullanıcı listeleri, e-postalar ve diğer alanlar okunmaz. Kayıtların ayrıntısı ve açıklama yalnızca editörlere gönderilir; viewer ortam adını, durumunu ve kayıt sayısını görür.

Bu cluster’ın ortamındaki kayıtların `imageId` değeri ayrıca Nexus’ta kontrol edilir ve sonucu kaydın yanında gösterilir. Böylece dosyada yeni bir imaj kimliği yazılmış ama imaj Nexus’a gönderilmemişse dağıtımdan önce görülür. Bu kontrol işlerin kendi imajlarından ayrı tutulur: işin image rozetini, “Image Nexus’ta yok” sayacını, yönetici ekranlarındaki sayıları ve Nexus kaynağının durumunu etkilemez.

`values.yaml` proje ekibinin yazdığı bir dosyadır ve yabancı bir girdi gibi okunur: en çok 256 KiB, tek belge; `&`/`*` (anchor ve alias), etiketli anahtar ya da birleştirme anahtarı (`<<`) içeren dosya okunmaz; anahtarlar büyük/küçük harfine kadar aynen eşleşir; `project` ya da `batchDeploys` beklenen biçimde değilse (ör. liste yerine nesne) dosya okunmaz. Ekranda görünen, chart’ın gerçekten aldığı değer olmalıdır: dosya hem yazıldığı gibi hem de chart’ın okuduğu gibi (Helm’in YAML okuyucusuyla) okunur ve `batchDeploys` içindeki bir değerde ikisi ayrışıyorsa dosya reddedilir. Bu, tırnaksız yazılmış ve YAML’ın sayı ya da evet/hayır saydığı değerlerde olur (`017`, `0x1F`, `1e3`, `yes`, `on`, Helm’in `1.2345678e+07` diye yazdığı büyük sayılar); çözüm değeri tırnak içinde yazmaktır. `enabled` yalnızca gerçek bir evet/hayır değeriyse gösterilir (tırnaklı `"false"` metindir). Değerlerde yalnızca görünen karakterler kabul edilir (ASCII ve Türkçe dahil Latin harfleri). `batchDeploys` içinde gösterilemeyen bir değer (başka karakter, satır sonu, baştaki ya da sondaki boşluk, 253 bayttan uzun, liste ya da nesne) bulunan ya da 200’den fazla kayıt taşıyan dosya reddedilir: hiçbir kayıt sessizce eksik gösterilmez. Ekip, ad ve açıklama için ise gösterilemeyen değer dosyayı reddettirmez, boş bırakılır. Okunamayan bir dosyanın son okunan hâli en çok 24 saat, “şu an okunamıyor” notuyla gösterilir.

**Filtreleme.** Her grafikteki çubuk, segment ve KPI kartı tıklanınca o sayfanın listesini filtreler. Aktif filtreler listenin üstünde kaldırılabilir etiketler olarak görünür.

## Yönetici Görünümü

| Sayfa | Soru | İçerik |
|---|---|---|
| Özet | Nasıl gidiyoruz? | Seçilen dönemin özeti ve öne çıkanlar; envanter özeti ve takımlar. |
| Kullanım | Ne kadar kullanılıyor, ne kadara? | LLM ve Batch kullanımının seyri ve model başına dağılımı; LiteLLM harcaması. |
| Kapasite | GPU yetiyor mu? | GPU profilleri, dönem içindeki GPU seyri, projelere göre GPU. |
| Envanter | Neler çalışıyor? | Tüm modeller ve zamanlanmış işler, filtreleriyle: türü, takımı, durumu ve ortamı. |
| Takımlar | Hangi takımın nesi var? | Takım başına proje ve model sayıları, türlerine göre. |

**Sayfaları düzenleme ve kim görür.** Editör bir yönetici sayfasında **Bu sayfayı düzenle** ile kartları ekler, çıkarır, sıralar ve genişliklerini değiştirir; **Kim görebilir** ile sayfanın Yönetici (`managers`) ve İzleyici (`viewers`) rollerinden hangisinin menüsünde listeleneceğini seçer (editörler her sayfayı görür); **Kaydet** ile herkes için geçerli olur, **Varsayılana dön** sayfayı uygulamayla gelen hâline döndürür. Değişiklikler uygulamanın kendi diskinde, `report.json`’ın yanındaki `pages.json` dosyasında tutulur (`REPORT_DATA_DIR`; yoksa düzenleme kapalıdır ve sayfalar hazır hâliyle görünür). Kaydedilmiş bir sayfa, ortak dosyadaki aynı sayfanın yerine geçen ekrandan (`replaces`) önce gelir.

### Kim Hangi Ekranı Görür

Üç rol vardır; bir kullanıcı girdiği listelerin en yükseğindeki rolü alır (`editors` > `managers` > `viewers`, [yetki dosyası](#3-yetki-dosyası)).

| Ekran | Editör (`editors`) | Yönetici (`managers`) | İzleyici (`viewers`) |
|---|---|---|---|
| MLOps görünümü (Genel bakış, modeller, batch işleri, projeler, LiteLLM sayfaları) | Görür | Görmez | Görmez |
| Yönetici · Özet | Görür | Varsayılan: görür | Varsayılan: görür |
| Yönetici · Kullanım | Görür | Varsayılan: görür | Varsayılan: görür |
| Yönetici · Kapasite | Görür | Varsayılan: görür | Varsayılan: görür |
| Yönetici · Envanter | Görür | Varsayılan: görür | Varsayılan: görür |
| Yönetici · Takımlar | Görür | Varsayılan: görür | Varsayılan: görür |
| Ortak ekranlar (ekran dosyası) | Görür | Ekranın `groups` listesindeki gruptaysa | Ekranın `groups` listesindeki gruptaysa |
| Yayındaki ekranlar ([Ekran Yayınlama](#ekran-yayınlama)) | Görür | “Yönetici” işaretliyse ya da ekranın gruplarından birindeyse | “İzleyici” işaretliyse ya da ekranın gruplarından birindeyse |
| Paylaşılan sayfa ([Paylaşım Bağlantısı](#paylaşım-bağlantısı-ve-power-bi), `SHARE_LINKS=on`) | Paylaşım bağlantısını bilen herkes görür: girişsiz, rolsüz, uygulamanın kullanıcısı olmayanlar da | Paylaşım bağlantısını bilen herkes | Paylaşım bağlantısını bilen herkes |
| Yönetici sayfasını düzenleme, “Kim görebilir” ayarı, ekran yayınlama, paylaşım bağlantısı oluşturma ve iptal etme | Yapar | Yapamaz | Yapamaz |

- **Editör her ekranı görür.** “Kim görebilir” ayarı editörü kapsamaz; bir sayfayı editörden gizlemenin yolu yoktur.
- **“Varsayılan: görür”**, editörün bir sayfayı düzenlerken “Kim görebilir” kutularından Yönetici ya da İzleyici’yi kaldırmadığı sürece geçerlidir. Kaldırılırsa sayfa o rolün menüsünden çıkar; adresi doğrudan açan, kendi ilk sayfasına yönlendirilir. Bir rolün hiç sayfası kalmazsa o roldekiler “Size açılmış bir yönetici sayfası yok. Erişim için MLOps ekibine başvurun.” uyarısını görür.
- **MLOps görünümü ayarlanamaz:** yalnızca editörlere açıktır. İçindeki ayrıntılar (anahtarlar, iç adresler, ham hata metinleri, LiteLLM anahtar ve kullanıcıları) sunucuda editör olmayanlara hiç gönderilmez.
- **Görünürlük bir veri sınırı değildir.** Yönetici ve izleyici aynı yönetici verisini alır (sunucu ikisine de aynı kısmı gönderir); “Kim görebilir” yalnızca menüyü ve sayfa yönlendirmesini belirler. Bir rolden saklanması gereken bir veri varsa onu editöre özel bırakmak gerekir, sayfayı gizlemek yetmez.

**Sayfa görünürlüğü bir veri sınırı değildir.** Sunucu `GET /api/pages` yanıtında yönetici ve izleyiciye yalnızca kendi rolüne açık sayfaları gönderir, ama bütün yönetici sayfaları aynı veri uçlarını (`/api/dashboard`, `/api/insight`, `/api/report`) kullanır ve bu uçlar yönetici ile izleyiciye aynı veriyi verir. Bir sayfayı bir rolden gizlemek menüyü sadeleştirir; o sayfanın gösterdiği rakamları o rolden saklamaz. Bir rolün görmemesi gereken veri varsa o kişiler uygulamaya hiç alınmamalıdır.

### Ekran Yayınlama

Bir editör kendi tarayıcısında kurduğu kişisel ekranı Azure Repos’a PR açmadan doğrudan yayınlayabilir:

1. Kişisel ekranda **Yayınla**’ya basın.
2. “Kim görebilir” penceresinde **Yönetici** ve/veya **İzleyici** kutusunu işaretleyin, gerekirse **OpenShift grupları** alanına grup adlarını virgülle ayırarak yazın. Boş bırakılırsa ekranı yalnızca editörler görür.
3. Ekran sunucuya kaydedilir, tarayıcıdaki kişisel kopya kaldırılır ve menüde **Yayında** etiketiyle görünür. Editör onu **Düzenle** ile değiştirir (Kaydet yeniden yayınlar) ya da **Yayından kaldır** ile siler.

Kim görür: editörler her yayındaki ekranı görür. Yönetici ya da izleyici bir ekranı, ekran **Yönetici görünümünde** ise ve rolü işaretliyse ya da OpenShift gruplarından biri ekranın grupları arasındaysa görür. MLOps görünümündeki bir ekran yalnızca editörlere yayınlanır. Sunucu `GET /api/pages` yanıtında her kullanıcıya yalnızca görebildiği ekranları gönderir; yönetici ve izleyici rol ve grup listesini hiç almaz.

Bilinmesi gereken iki sınır:

- `system:` ile başlayan OpenShift grupları (ör. `system:authenticated`) oturum açan herkesi kapsadığı için kabul edilmez; herkese açmak için **Yönetici** ve **İzleyici** kutuları kullanılır.
- Yayındaki bir ekran, ortak dosyada tanımlı bir özel metriği kullanabilir. Bu metriğin değeri, ekranı görebilen herkese gider; ortak dosyada o metriği yalnızca belli grupların ekranında kullanmak, onu bu gruplarla sınırlamaz. Yayınlama yetkisi editörlerde olduğundan bu bilinçli bir kabuldür; bir metrik gerçekten belli bir grupla sınırlı kalmalıysa yayındaki ekranlarda kullanılmamalıdır.

Yayındaki ekranlar uygulamanın kendi diskinde, `REPORT_DATA_DIR/pages.json` içinde saklanır (en çok 50 ekran); `REPORT_DATA_DIR` yoksa yayınlama kapalıdır. Azure Repos’taki ortak ekran dosyası aynen çalışmaya devam eder; yayındaki bir ekran onun bir ekranıyla aynı kimliği alamaz. Ekran yalnızca kart kimlikleri ve düz ayarlar taşır: özel metrikler ve PromQL sorguları yine **yalnızca** ortak ekran dosyasından gelir. Yayındaki bir ekranın metrik kartı ancak o dosyada tanımlı bir metriği gösterebilir ve o metriğin sonucu yalnızca ekranı görebilenlere gönderilir.

`MANAGER_SHOW_PROBLEMS=off` ise Yönetici görünümü sorun listesi, sorun sayısı ve sorun rozeti göstermez; MLOps görünümü değişmez.

Küme verisiyle çalışan kartlar her zaman açıktır. GPU kapasitesi, kullanım oranı, kullanım ve erişilebilirlik kartları Thanos’tan beslenir (`THANOS_URL`); Thanos kapalıysa ya da bir metrik cluster’da yoksa o kart gizlenir veya nedenini yazar, sayfa bozulmaz. Okunan metriklerin listesi [docs/ekranlar.md](docs/ekranlar.md#thanostan-okunan-metrikler) içindedir.

Yönetici verisi sistemi yormaz: sunucu sabit bir sorgu listesini kendi zamanlamasıyla çalıştırır (anlık değerler dakikada bir, 7 günlük eğriler beş dakikada bir) ve sayfa isteklerini bellekten yanıtlar.

**Batch metrikleri.** Batch işlerinin kendi yayımladığı metrikler, iş başına (`model_name` etiketi, değeri namespace adıdır) okunur: `mlops_batch_input_max_id` (girdideki en büyük kimlik), `mlops_batch_current_offset` (işlenen konum), `mlops_batch_current_processed` (bu çalışmada işlenen), `mlops_batch_total_predicted_rows` (bu çalışmada tahmin edilen satır), `mlops_batch_cumulative_predicted_rows_total` (toplam tahmin edilen satır) ve `mlops_batch_job_status` (0 başarısız, 1 başarılı). Durum `min by (model_name) (...)`, diğerleri `max by (model_name) (...)` ile sorulur: aynı iş için “başarılı” diyen ikinci bir seri, gerçek bir başarısızlığı gizleyemez. Etiketi geçerli bir namespace adı olmayan satır atılır. `BATCH_METRICS_NAMESPACE` verilirse yalnızca o namespace’te (platformun batch metrik exporter’ı) toplanan seriler okunur; boşsa metrik yayımlayabilen her iş yükü başka bir namespace’in işi için rakam yazabilir.

**GPU profilleri.** Kapasite sayfası GPU’yu profil başına gösterir: tam GPU (`GPU_RESOURCE_NAME`, ekranda `GPU_FULL_NAME` adıyla, ör. `GH200`) ve her MIG dilimi (`1g.20gb` gibi). Kapasite `kube_node_status_allocatable`, ayrılan `kube_pod_container_resource_requests` metriğinden (yalnızca çalışan pod’lar) okunur; her profil için namespace başına ayrılan miktar da listelenir. `GPU_SHOWN_PROFILES` verilirse yalnızca o MIG profilleri gösterilir; boşsa hepsi.

## Paylaşım Bağlantısı Ve Power BI

Editör bir ya da birden çok yönetici sayfasını (ör. **Özet**, **Kullanım**, **Kapasite**) ve yayındaki yönetici ekranlarını, uygulamaya giriş yapamayan birine de tek bir bağlantıyla gösterebilir; bağlantı bir Power BI panosuna da konabilir. Açık gelir (`SHARE_LINKS=on`), ama bir editör bağlantı oluşturana kadar girişsiz açılan bir şey yoktur; `SHARE_LINKS=off` kapatır.

**Bağlantı neyi gösterir.** O sayfanın **izleyicinin (viewer) gördüğü** hâlini, salt okunur: sayfa başlığı, dönem bloğu, kartlar ve altta “MLOps Monitoring · paylaşılan görünüm · <saat>”. Veri, izleyiciye giden verinin aynısıdır (`/api/dashboard` için yönetici kısmı, `/api/insight` için yönetici kısmı, `/api/report`); editöre özel hiçbir alan gönderilmez. Özel metriklerden yalnızca paylaşılan sayfaların metrik kartlarındakiler gönderilir. Menü, üst bar, düzenleme, indirme ve detay sayfalarına geçiş yoktur. Sayfa, açık olduğu sürece normal görünüm gibi yenilenir.

**Oluşturma.** Editör sayfada **Paylaş**’a basar, **Sayfalar** listesinden bağlantıya girecek sayfaları işaretler (açık olan sayfa işaretli gelir; en az 1, en çok 10), isterse bir etiket (en çok 60 karakter) ve süre seçer (**Süresiz** varsayılan; 7, 30, 90 gün ya da bir tarih, en çok 2 yıl) ve **Bağlantı oluştur**’a basar. Bağlantı (`https://<uygulama adresi>/share#<anahtar>`) ve Power BI için hazır `<iframe>` kodu gösterilir. En çok 100 bağlantı olabilir; süresi dolanlar yeni bağlantıya yer açar.

**Bağlantıyı yeniden gösterme (0.0.49).** `SHARE_LINK_KEY` verilmişse (`<APP_NAME>-share` Secret’ı; bir kez elle oluşturulur, aşağıda) bağlantı sonradan da kopyalanabilir: **Paylaş** penceresindeki listede ya da **Paylaşım bağlantıları** sayfasında **Bağlantıyı göster**, tam adresi ve `<iframe>` kodunu **Kopyala** düğmeleriyle açar. Anahtar yoksa bağlantı yalnızca oluşturulurken bir kez gösterilir; kaybedilirse yenisi oluşturulur. Yeniden gösterilemeyen satırlarda “tekrar gösterilemez” yazar (anahtarsız ya da başka bir anahtarla oluşturulmuş, ya da 0.0.48’den kalma bağlantı); bunlar çalışmaya devam eder.

- **Ne saklanır.** Bağlantı her zaman anahtarın (token) SHA-256 özetiyle bulunur. `SHARE_LINK_KEY` varken her yeni bağlantının anahtarı ayrıca AES-256-GCM ile şifrelenip `pages.json`’da (`sealed`, base64) durur: şifreleme anahtarı `SHARE_LINK_KEY` değerinin SHA-256’sıdır, her kayıt için rastgele 12 baytlık nonce, ek veri olarak kaydın özeti (şifreli metin başka bir kayda taşınırsa açılmaz). Açık anahtar hiçbir yere yazılmaz, loglanmaz; liste şifreli metni de göndermez.
- **Anahtar nerede.** `<APP_NAME>-share` Secret’ının (adı `SHARE_SECRET_NAME` parametresi) `key` alanında; yalnızca `dashboard` konteynerine ortam değişkeni olarak (`secretKeyRef`, isteğe bağlı) verilir, proxy görmez, dosya olarak bağlanmaz. En az 32 karakter olmalıdır. Template bu Secret’ı oluşturmaz ve değer üretmez; ilk kurulumda bir kez elle oluşturulur, sonra pod yeniden başlatılır:

  ```sh
  oc create secret generic <APP_NAME>-share -n <NAMESPACE> --from-literal=key="$(openssl rand -base64 32)"
  oc rollout restart deployment/<APP_NAME> -n <NAMESPACE>
  ```

  Secret yoksa bağlantı yalnızca oluşturulurken bir kez gösterilir. Yeniden kurulum (`oc process … | oc apply`, tek dosyalı `oc apply`) Secret’ı hiç değiştirmez.
- **Kim açabilir.** `pages.json`’u (rapor PVC’si) ve bu Secret’ı birlikte okuyabilen herkes bütün bağlantıları açabilir. İkisi de uygulamanın namespace’indedir: namespace’te Secret okuma ve pod’a `exec`/PVC bağlama yetkisini (RBAC) yalnızca uygulamayı işletenlere verin.
- **Gösterme.** `GET /api/pages/shares/<12 hane>/link` yalnızca editöre ve yalnızca uygulamanın kendi sayfasından (yazmalarla aynı `X-MLOps-Monitor`, `Sec-Fetch-Site`, `Origin` denetimleri) yanıt verir; yanıt `Cache-Control: no-store`’dur. Her gösterme pod loguna bir satır yazar: `pages: audit: user "…" showed share link 1a2b3c4d5e6f again` (anahtar yazılmaz).
- **Anahtar değişimi.** Anahtar yalnızca Secret elle değiştirilince (ve pod yeniden başlayınca) değişir. Eski anahtarla şifrelenmiş değerler dosyada kalır: eski anahtar ileride PVC ile birlikte ele geçerse bu bağlantılar açılabilir. Bu yüzden anahtarı her değiştirdiğinizde eski bağlantıları **Paylaşım bağlantıları** sayfasından iptal edip yenilerini oluşturun. Eski bağlantılar çalışmaya devam eder (özetle bulunurlar) ama artık yeniden gösterilemez; yeni bağlantılar yeni anahtarla saklanır. Sızdığından şüphelenilen anahtar değiştirilir ve gösterilmiş olabilecek bağlantılar iptal edilir.

**Birden çok sayfa, tek iframe.** Birden çok sayfa işaretlenince **Düzen** sorulur: **Sekmeli** (varsayılan; üstte sayfa sekmeleri, klavyeyle de gezilir, dönem seçimi sekmeler arasında korunur) ya da **Alt alta** (bütün sayfalar tek sayfada, her biri kendi başlığıyla; en üstte hepsi için tek dönem bloğu). Sekmeler çerçevenin içinde kalır, başka bir adrese gitmez. Bağlantının sayfalarından biri sonradan yayından kalkar ya da yönetici ekranı olmaktan çıkarsa o sayfa atlanır; hiç sayfa kalmazsa bağlantı geçersiz olur. 0.0.48’de oluşturulmuş bağlantılar tek sayfalı olarak çalışmaya devam eder.

**Anahtar neden `#`’ten sonra.** Adresin `#`’ten sonraki kısmı (fragment) tarayıcıda kalır, hiçbir sunucuya gönderilmez. Paylaşım sayfası anahtarı oradan okur ve veriyi sabit adreslerden (`/api/share/meta`, `/dashboard`, `/insight`, `/report`) anahtarı `X-Share-Token` başlığında göndererek ister. Böylece anahtar hiçbir istek yolunda ya da sorgusunda yer almaz ve hiçbir erişim logu (OpenShift router, oauth-proxy, uygulama) onu yazamaz. Sayfa yeniden yüklendiğinde (çerçevede de) anahtar adreste durduğu için çalışmaya devam eder.

**İptal ve süre.** Aynı pencerede bu sayfayı gösteren bağlantılar (etiket, sayfalar, oluşturan, oluşturma zamanı, bitiş) listelenir; **Paylaşım bağlantıları** sayfası bütün bağlantıları sayfaları ve düzeniyle gösterir; **İptal et** bağlantıyı hemen geçersiz kılar. Süresi dolan, iptal edilen ya da sayfası kalmayan (ekran yayından kaldırıldı ya da artık yönetici ekranı değil) bağlantı “Bu bağlantı geçersiz ya da süresi dolmuş.” der; sunucu bu durumların hepsine aynı `404` yanıtını verir. Yayından kaldırılan ekran bağlantılardan çıkarılır (başka sayfası kalmayan bağlantı silinir); aynı kimlikle yeniden yayınlanan ekran eski bağlantılarla açılmaz.

**Power BI panosuna koyma.**

1. Özellik varsayılan olarak açıktır (`SHARE_LINKS=on`, `EMBED_ALLOWED_ORIGINS=https://app.powerbi.com`); başka bir site için `EMBED_ALLOWED_ORIGINS`’i değiştirin, kapatmak için `SHARE_LINKS=off` verin (ConfigMap’te iki anahtar; pod yeniden başlatılır).
2. Uygulamada sayfayı açın, **Paylaş** ile bağlantı oluşturun ve `<iframe>` kodunu kopyalayın:

   ```html
   <iframe src="https://mlops-dashboard.apps.CLUSTER.DOMAIN/share#<anahtar>" width="100%" height="900" style="border:0"></iframe>
   ```

3. Power BI’da panoyu (dashboard) düzenleyin: **Kutucuk ekle** (Add tile) → **Web içeriği** (Web content) → kodu **Ekleme kodu** (Embed code) alanına yapıştırın, başlık verin, **Uygula**. Kutucuğun boyutunu sayfaya göre büyütün.

Bilinmesi gerekenler:

- **Bağlantıyı açan tarayıcı uygulamanın Route’una erişebilmelidir.** Power BI kutucuğu içeriği Power BI sunucusundan değil, panoyu görüntüleyen kişinin tarayıcısından yükler. Route yalnızca kurum ağından erişilebiliyorsa kutucuk da yalnızca kurum ağında (ya da VPN’de) dolar; dışarıdan bakan boş bir çerçeve görür.
- **`EMBED_ALLOWED_ORIGINS`** paylaşım sayfasını çerçevede gösterebilecek siteleri, tam `https://alan-adı[:port]` olarak, virgülle listeler (küçük harf, yol yok, en çok 10). Alt alan adlarının hepsi için başa `*.` yazılabilir (`https://*.powerbi.com`); ardından en az iki etiket gelmeli ve bunlar ortak bir sonek olmamalıdır: `*.co.uk`, `*.com.tr` biçimi (ikinci etiket `co`, `com`, `org`, `net`, `gov`, `edu`, `ac`, `gen`, `biz`, `ltd`, `plc`, `nic`, `mil`, `sch`, son etiket iki harf) ve `*.github.io`, `*.gitlab.io`, `*.azurewebsites.net`, `*.cloudfront.net`, `*.herokuapp.com`, `*.appspot.com`, `*.web.app`, `*.firebaseapp.com`, `*.netlify.app`, `*.vercel.app`, `*.pages.dev`, `*.workers.dev` reddedilir. Bu liste tam değildir: yalnızca şirketin denetlediği ya da güvendiği alan adlarını yazın (Power BI için `https://*.powerbi.com` ya da `https://app.powerbi.com`). Boşsa paylaşım sayfası da hiçbir sitede çerçevelenemez (bağlantı yalnızca doğrudan açılır). Kutucuk boş kalır ve tarayıcı konsolunda `frame-ancestors` hatası görünürse, hatanın adını verdiği Power BI adresi bu listeye eklenir. Uygulamanın diğer bütün sayfaları her durumda çerçevelenemez (`frame-ancestors 'none'`, `X-Frame-Options: DENY`).
- Bağlantının açtığı sayfada giriş istenmez; uygulamanın kullanıcısı olmayan ve OpenShift hesabı olmayan da görür. Bağlantı adresi bir parola gibidir: parola gibi saklayın, sızdıysa hemen iptal edin.
- Anahtar hiçbir sunucuya istek yolunda gitmez (`#`’ten sonra durur, veri isteklerinde başlıktadır); router, oauth-proxy ve uygulama logları onu göremez.
- **Power BI bağlantıyı saklar.** Web içeriği kutucuğunun ekleme kodu, anahtarıyla birlikte panonun ayarlarında durur; panoyu düzenleyebilen herkes kodu, dolayısıyla bağlantıyı görebilir. Panoyu düzenleme yetkisini sınırlı tutun; pano paylaşılırken bağlantı da paylaşılmış sayılır.

**Güvenlik ekibi için.** Bu, uygulamanın girişsiz veri veren ilk ve tek yoludur. Sınırları:

| Konu | Nasıl |
|---|---|
| Varsayılan | Açık (`SHARE_LINKS=on`), ama bir editör bağlantı oluşturana kadar girişsiz açılan hiçbir şey yoktur. `SHARE_LINKS=off`: bütün paylaşım adresleri `404` verir, arayüz **Paylaş**’ı göstermez, `/api/pages` bağlantı sunmaz. |
| Girişsiz geçen adresler | oauth-proxy yalnızca şu üç kalıbı girişsiz geçirir: `^/share$`, `^/api/share/(meta\|dashboard\|insight\|report)$` ve uygulamanın kendi betik ve stil dosyaları `^/assets/[A-Za-z0-9_-][A-Za-z0-9._-]*$` (veri içermez; kaynak kodu zaten açıktır). İlk ikisi tam adreslerdir, içlerinde anahtar yoktur: başka bir adres eşleşemez (`deploy/install_test.go` ve `deploy/skipauth_attack_test.go` bunu sınar). `/share/<herhangi bir şey>` her zaman `404`’tür. `SHARE_LINKS=off` iken bu satırlar Template’te durur ama uygulama bu adreslere `404` verir. |
| Anahtar | `crypto/rand` ile 32 bayt (256 bit), base64url (43 karakter). Tahmin edilemez; bu yüzden ayrıca bir istek sınırı konmadı. |
| Saklama | Bağlantı `pages.json`’da anahtarın SHA-256 özetiyle bulunur. `SHARE_LINK_KEY` varsa anahtar ayrıca AES-256-GCM ile şifreli durur (yukarıda, “Bağlantıyı yeniden gösterme”); açık hâli hiçbir yere yazılmaz. Editörler bağlantıyı özetin ilk 12 hanesiyle görür ve iptal eder; süresi dolanlar listelenmez ve dosyadan silinir. |
| Loglar | Anahtar hiçbir istek yolunda ya da sorgusunda yoktur: bağlantıda `#`’ten sonra durur (tarayıcı göndermez), veri isteklerinde `X-Share-Token` başlığındadır. Router, oauth-proxy ve uygulama erişim logları yolu yazsa da anahtarı yazamaz. Ek olarak oauth-proxy istek logu kapalıdır (`--request-logging=false`) ve uygulama, bir istemcinin uydurduğu `/share/<43 karakter>` biçimini log satırlarında maskeler. |
| Gönderilen veri | İzleyicinin (viewer) aldığının aynısı, kod olarak da aynı fonksiyonlarla üretilir; özel metriklerden yalnızca paylaşılan sayfalardakiler. Kim oluşturdu, etiket, roller ve gruplar paylaşım yanıtında yoktur. |
| Geçersiz bağlantı | Başlığı olmayan, biçimi bozuk (tam 43 karakter base64url değil; sunucu özet almadan önce denetler), bilinmeyen, süresi dolmuş, iptal edilmiş ya da sayfası kalmamış bağlantı aynı `404` yanıtını alır; yanıt hangi bağlantıların var olduğunu ele vermez. |
| Kim oluşturur | Yalnızca editör (sunucuda denetlenir, `403`). `POST` ve `DELETE /api/pages/shares` diğer yazmalarla aynı CSRF korumalarından geçer (`X-MLOps-Monitor: 1`, `Sec-Fetch-Site`, `Origin`, JSON, 64 KiB). |
| Denetim | Her oluşturma ve iptal pod loguna bir satır yazar: kullanıcı, bağlantı kimliği (12 hane), sayfalar ve bitiş (`pages: audit: user "…" created share link 1a2b3c4d5e6f (page exec, page exec-usage, expires never)`); anahtar yazılmaz. |
| Birden çok sayfa | Bir bağlantı en çok 10 sayfa gösterir (aynı sayfa iki kez olamaz); her sayfa tek sayfalı bağlantının verdiği viewer verisinin aynısını verir, özel metriklerden yalnızca bağlantının sayfalarındakiler. Sayfası kalmayan bağlantı bilinmeyen bağlantıyla aynı `404`’ü alır. |
| Başlıklar | `/share` ve `/api/share/*` `Cache-Control: no-store`, `Referrer-Policy: no-referrer`, `X-Robots-Tag: noindex` alır, veri yanıtları ayrıca `Vary: X-Share-Token`; CSP aynıdır, yalnızca `frame-ancestors` `EMBED_ALLOWED_ORIGINS` olur ve `X-Frame-Options` gönderilmez (site adı alamaz). Diğer bütün adresler `frame-ancestors 'none'` ve `X-Frame-Options: DENY` alır. |
| Kabul edilen risk | Bağlantıyı bilen herkes, iptal edilene ya da süresi dolana kadar sayfanın yönetici verisini görür; bağlantının kime iletildiği uygulamanın denetiminde değildir. Bir gruba sınırlı yayındaki ekran paylaşılırsa bu sınır bağlantı için geçerli değildir. Süreli bağlantı tercih edilmeli, kullanılmayan bağlantılar iptal edilmelidir. |

## E-Posta Raporları

Editör, MLOps görünümündeki **E-posta raporları** sayfasında bir rapor şablonu tasarlar ve bir **gönderim** kurar; uygulama o şablonu seçilen günde ve saatte (`REPORT_TIMEZONE`) alıcılara e-posta olarak yollar. Yöneticiye yöneliktir: dönem özeti, günlük sütun grafiği, öne çıkanlar, en büyük kalemler. `MAIL_ENABLED=on` verilmedikçe kapalıdır: `/api/mail` adreslerinin hepsi `404` verir, zamanlayıcı çalışmaz, arayüz sayfayı göstermez.

**Ne gönderilir.** Seçilen dönemin (dün, son 7, 14 ya da 30 tam gün; bugün dahil değildir) özet rakamları: batch satırları, LLM isteği ve token, LiteLLM harcaması, GPU kullanımı ve ayrılan payı, model başına ve iş başına sıralamalar, zamanlanmış işlerin başarı oranı ve son çalışması başarısız olan işlerin adı, model ve iş sayıları, yanıt süreleri (p95), açık sorun sayıları. `MANAGER_SHOW_PROBLEMS=off` ise yönetici görünümü gibi açık sorunlar, başarısız iş adları ve sayısı ile “sağlıklı” oranı gönderilmez; yalnız kaçının çalıştığı ve başarı oranı (“M / N başarılı”) görünür. Bunlar uygulamada **izleyicinin (viewer) gördüğü** verinin aynısıdır ve aynı fonksiyonlarla üretilir (`/api/dashboard`, `/api/insight`, `/api/report` izleyici yanıtı). İmaj adları, adresler, sunucu adları, hata metinleri, LiteLLM anahtarları, kullanıcı ve ekip harcamaları **gönderilmez**. Şablon yalnız şu bölümlerden kurulur: `summary`, `highlights`, `batch-daily`, `batch-models`, `batch-health`, `llm-daily`, `llm-models`, `llm-latency`, `litellm-spend`, `gpu`, `inventory`, `problems`, `metric`.

**Bölümler ve görünümler.** Bir bölüm `{"kind", "limit"?, "view"?, "metric"?}` biçimindedir. `view` verilmezse bölüm ilk (varsayılan) görünümüyle çizilir; eski şablonlar bu yüzden aynen kalır. Listede olmayan bir görünüm ya da metrik, görünüm almayan bir bölüme `view`, `metric` dışındaki bir bölüme `metric` ve bilinmeyen bir alan `400` ile reddedilir.

| Bölüm | Görünümler (ilki varsayılan) | `limit` |
|---|---|---|
| `batch-daily`, `llm-daily` | `columns` (günlük sütun grafiği), `table` (tarih ve değer; `llm-daily` token sütunu da) | yok |
| `batch-models`, `llm-models`, `litellm-spend` | `bars` (yatay çubuk), `table` (aynı satır ve sütunlar, rakamla) | 1–20 (varsayılan 5) |
| `metric` | `total` (dönem değeri ve önceki döneme göre değişim), `daily` (günlük sütun ve yan rakamlar), `daily-table` (tarih ve değer), `models` (model başına ilk N yatay çubuk), `models-table` (ilk N satır: ad, değer, pay) | yalnız `models`, `models-table` ile, 1–20 (varsayılan 5) |
| diğerleri | görünüm almaz | `batch-health`, `llm-latency`: 1–20 |

**Metrik bloğu** (`"kind": "metric"`) bir şablonda birden çok kez kullanılabilir; diğer bölüm türleri bir şablonda en çok bir kez yer alır (editör de sunucu da ikincisini reddeder). Metrik bloğunda `metric` ve `view` zorunludur. Metrikler: `rows` (tahmin edilen satır), `requests` (LLM isteği), `tokens` (işlenen token), `spend` (LiteLLM harcaması), `gatewayRequests` (LiteLLM isteği), `gatewayTokens` (LiteLLM token), `gpuUtilization` (GPU kullanımı), `gpuAllocation` (ayrılan GPU). İki GPU metriği küme geneli ortalamadır (%0–100): model görünümleri onlar için reddedilir, `total` dönem ortalamasını, `daily` “Ortalama” ve “En yüksek gün”ü gösterir, “Toplam” yazmaz. Blok başlığı metrikten ve görünümden kurulur (“LLM isteği · günlük”); rengi metriğin grubudur (batch yeşil, LLM mavi, LiteLLM sarı, GPU gri). Metrik bloğu, ilgili bölüm gibi özet ve öne çıkanlar için konu sayılır. Her görünüm e-postanın düz metin kısmında da yer alır.

**Hazır şablonlar** (değiştirilemez, kopyalanıp düzenlenebilir; dönem 7 gün): **Haftalık Batch Raporu** (özet, günlük satır grafiği, öne çıkanlar, en çok satır tahmin eden işler, zamanlanmış işlerin durumu, envanter), **Haftalık LLM Raporu** (özet, günlük istek grafiği, öne çıkanlar, en çok kullanılan modeller, yanıt süreleri, GPU), **Haftalık LiteLLM Raporu** (özet, günlük harcama grafiği ve model grubu başına harcama, öne çıkanlar, en çok kullanılan modeller). Örnek çıktılar: `internal/mail/testdata/<id>.html` (uydurma verilerle, `internal/mail/sample.go`); bütün metrik görünümleri ve tablo görünümleri için `ornek-metrik.html`. Geliştirme aracı `go run ./cmd/mailpreview < sablon.json > onizleme.html` bir şablon JSON’unu (stdin, en çok 64 KiB, sıkı çözümleme ve şablon kuralları) aynı örnek verilerle, şablonun dönemi kadar günle (ör. `30d` için 30 gün) çizer; geçersiz girdide stderr’e yazıp `2` ile çıkar. Ağa bağlanmaz, dosya açmaz ve imaja girmez (Dockerfile yalnız `./cmd/dashboard`’u derler); web demosu özel şablonların önizlemesi için kullanır.

**Kim yönetir.** Yalnızca editörler: şablon ve gönderim ekleme, değiştirme, silme, önizleme ve **Şimdi gönder** sunucuda editör rolüyle sınırlıdır (`403`). Yazma istekleri diğer yazmalarla aynı korumalardan geçer (`X-MLOps-Monitor: 1`, `Sec-Fetch-Site`, `Origin`, JSON, 64 KiB). Şablonlar ve gönderimler rapor diskinde, `pages.json`’ın yanındaki kendi dosyaları `mail.json`’da durur (aynı yazma yolu: `0600`, geçici dosyaya yazılıp yerine taşınarak, en çok 256 KiB). Açılışta okunamayan ya da bu sürümün tanımadığı bir değer taşıyan (ör. daha yeni bir sürümün görünümü) `mail.json` yalnız kendisi `mail.json.bad-<unix zamanı>` adıyla kenara alınır ve e-posta ayarları boş başlar; sayfalar, yayınlar ve paylaşım bağlantıları (`pages.json`) etkilenmez, `pages.json`’daki bir sorun da e-posta ayarlarını etkilemez. En çok 30 şablon (her biri en çok 20 bölüm), 30 gönderim, gönderim başına 50 alıcı, konu en çok 120 karakter, başlık en çok 80 karakter; ikisi de en çok 200 bayt (Türkçe harf 2, simge 4 bayt sayılır). **Alıcı adresi** yalın olmalıdır: yerel kısım (`@`’den önce) küçük harfe çevrilince `^[a-z0-9][a-z0-9._+-]*$` kuralına uyar, yalnız ASCII’dir; `%`, `!`, tırnak, boşluk ya da Türkçe harf içeren adres kabul edilmez (relay’ler `ayse%dis.example@sirket.example` gibi adresleri başka alan adına iletebilir). Aynı kural `SMTP_FROM` için de geçerlidir.

**Zamanlama.** Zamanlayıcı dakikada bir bakar. Gönderim günlük (her gün `SS:DD`) ya da haftalık (seçilen gün `SS:DD`) olur; saat `REPORT_TIMEZONE`’un duvar saatidir (yaz saati geçişinde de 09:00, 09:00 kalır). Bir zaman dilimi (slot) bir kez gönderilir; gönderim başarısız olursa sonraki dakikalarda en çok 3 kez denenir, sonra bir sonraki zamana kadar beklenir ve **Son hata** sütununda genel bir metin görünür (“Gönderilemedi; ayrıntı pod logunda.”). Pod kapalıyken kaçan zaman 6 saatten yeniyse açılınca gönderilir, daha eskiyse atlanır. Kaydedildiği andan önceki bir zaman gönderilmez (15:00’te 09:00 için kurulan gönderim ertesi gün başlar). **Şimdi gönder** aynı gönderim için dakikada bir kez, bütün gönderimler için toplam dakikada en çok 20 kez çalışır (fazlası `429`); tarayıcı kapansa da başlamış gönderim yarıda kesilmez (en çok 45 sn). Tek pod varsayılır (`REPLICAS=1`, zaten gerekli).

**Ayarlar ve neden gerekli oldukları.** Adım adım açma, deneme gönderimi ve hata çözümü (bir asistanın izleyebileceği biçimde): [Adım 7: E-Posta Raporlarını Açma](#adım-7-e-posta-raporlarını-açma-isteğe-bağlı).

| Anahtar | Neden |
|---|---|
| `MAIL_ENABLED` | `on`/`off` (varsayılan `off`). Uygulamanın küme dışına HTTP okuması dışında bağlandığı tek yol budur; bilerek açılmalıdır. |
| `SMTP_HOST` | Şirketin SMTP sunucusu ya da relay’i (ad ya da IP, port yok). Postanın gidebileceği **tek** adres; açıkken zorunlu. Sertifikası bu ada göre denetlenir. |
| `SMTP_PORT` | Varsayılan `587` (submission, STARTTLS). `SMTP_TLS=tls` için genellikle `465`, küme içi relay için `25`. |
| `SMTP_TLS` | `starttls` (varsayılan): sunucu STARTTLS sunmazsa **hiçbir şey gönderilmez**. `tls`: bağlantı baştan TLS. `none`: şifresiz; yalnız `SMTP_ALLOW_PLAIN=on` ile kabul edilir. Her durumda en az TLS 1.2 ve imajın CA listesine göre sertifika denetimi (`ServerName = SMTP_HOST`); sertifika denetimini kapatan bir ayar yoktur. Kurum içi CA ile imzalı sertifika için CA’nın imaja ya da pod’un güvendiği listeye eklenmesi gerekir. |
| `SMTP_ALLOW_PLAIN` | `on`/`off` (varsayılan `off`). Yalnız küme içinde, aynı ağdaki bir relay için. Açıkken posta (ve varsa parola) ağda şifresiz gider; daha zayıftır. Kapalıyken şifresiz bağlantıda `AUTH` hiç denenmez. |
| `SMTP_FROM` | Gönderen adres (tek, yalın: `rapor@sirket.example`); relay’in kabul ettiği bir adres olmalı. Görünen ad “MLOps Monitoring”dir. |
| `MAIL_ALLOWED_DOMAINS` | Alıcıların olabileceği alan adları, virgülle, birebir (`sirket.example`; `alt.sirket.example` ayrı bir alan adıdır, `*` yok). Açıkken zorunludur: şirket rakamlarının dışarıya, kişisel ya da başka bir şirketin adresine gitmesini sunucuda engeller. Kural kayıtta ve **her gönderimde** yeniden uygulanır; listeden çıkarılan bir alan adına kayıtlı gönderim de gitmez. |
| `MAIL_SECRET_NAME` | SMTP kullanıcı adı ve parolasını taşıyan Secret (varsayılan `<APP_NAME>-mail`, anahtarları `username`, `password`). İsteğe bağlı: yoksa `AUTH` yapılmaz (kümeye güvenen relay). Parola loglanmaz, hata mesajlarına girmez. |

SMTP kimliği Template’te yoktur; bir kez elle oluşturulur, yeniden kurulum onu değiştirmez:

```sh
oc create secret generic <APP_NAME>-mail -n <NAMESPACE> --from-literal=username='rapor@sirket.example' --from-literal=password='...'
oc rollout restart deployment/<APP_NAME> -n <NAMESPACE>
```

Yalnızca `dashboard` konteyneri bu iki değeri ortam değişkeni olarak (`secretKeyRef`, isteğe bağlı) okur; proxy görmez. Sunucu `AUTH PLAIN` sunuyorsa onu, yoksa `AUTH LOGIN`’i kullanır (Exchange ve Microsoft 365 çoğunlukla yalnız `LOGIN` sunar). Microsoft 365’te kullanıcının “SMTP AUTH” izni açık olmalıdır; şirketin relay’i varsa o tercih edilmelidir.

**Outlook notları.** E-posta Outlook masaüstü (Word motoru), Outlook web ve mobilde aynı görünsün diye yalnız tablolarla kurulur: tek 640 piksellik orta sütun, bütün stiller satır içinde, renkler hem `bgcolor` hem stil olarak, genişlik için Outlook’a özel koşullu yorumlar (`<!--[if mso]>`), sistem yazı tipleri (Segoe UI, Arial). Grafikler resim değil tablo hücresidir (sütunlar ve yatay çubuklar renkli hücrelerdir); SVG, resim, betik, dış kaynak, web yazı tipi yoktur, bu yüzden “resimleri indir” uyarısı çıkmaz ve hiçbir şey dışarıdan yüklenmez. Her e-postanın düz metin (`text/plain`) eşi de vardır (`multipart/alternative`, UTF-8, quoted-printable). Başlıklar `Auto-Submitted: auto-generated` ve `X-Auto-Response-Suppress: All` taşır: otomatik yanıtlar (izin mesajları) geri dönmez. Sayılar Türkçe yazılır (“12,4 milyon”, “$1.234,56”).

**Kümeden ne çıkar.** Yalnız e-postanın kendisi, yalnız `SMTP_HOST:SMTP_PORT`’a: yukarıdaki özet rakamlar, şablonun başlığı ve alıcı adresleri. Alıcıların hepsi `To` satırında görünür (gizli alıcı yoktur). Bağlantı noktası bir `NetworkPolicy` ile sınırlanmaz (dışarıdaki bir sunucuyu adlandıramaz); gerekiyorsa `EgressFirewall` ile yalnız SMTP sunucusuna izin verilir.

**Önizleme.** Editör şablonu kaydedince önizleme, sunucunun hazırladığı e-postayı (`GET /api/mail/templates/<id>/preview`) uygulamanın kendi sayfasındaki kum havuzlu bir çerçevede gösterir. Yanıt `Content-Security-Policy: default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'self'; sandbox`, `X-Content-Type-Options: nosniff`, `Cache-Control: no-store` taşır: betik çalışmaz, hiçbir şey yüklenmez, başka bir site çerçeveye alamaz.

**Denetim.** Her değişiklik ve her gönderim pod loguna bir satır yazar; adres ve içerik yazılmaz, yalnız alıcı **sayısı**: `mail: audit: user "ayse" saved schedule pazartesi (template haftalik-batch, weekly 1 09:00, 12 recipients, enabled true)`, `mail: audit: sent schedule pazartesi (template haftalik-batch) on schedule to 12 recipients`. Başarısız gönderimde SMTP yanıtı yalnız koduyla yazılır (`SMTP reply 550`), çünkü metni adres içerebilir.

## Dönem Raporu

Yönetici görünümü ve MLOps özeti son 7, 14 ve 30 günün (bugün dahil, şu ana kadar; önceki dönemle karşılaştırırken önceki dönem geçen süreye göre ölçeklenir, böylece yarım gün düşüş gibi görünmez), her takvim ayının ve her yılın rakamlarını gösterir; her rakam bir önceki aynı uzunluktaki dönemle karşılaştırılır. Veriler `GET /api/report` ile gelir; viewer’lar da alır, çünkü yanıtta yalnızca toplamlar ve model adları vardır (LiteLLM anahtarı, kullanıcısı ya da takımı yoktur).

| Rakam | Kaynak | Model adı |
|---|---|---|
| Tahmin edilen satır (`rows`) | Thanos: `mlops_batch_cumulative_predicted_rows_total` sayacının gün sonundaki düzeyi ile bir önceki düzeyin farkı, `model_name` başına (`BATCH_METRICS_NAMESPACE` verilirse yalnızca oradaki seriler; aşağıya bakın) | Batch işinin `model_name` etiketi (çoğunlukla namespace’i; namespace adı olmayan, ör. büyük harfli ya da alt çizgili ad da sayılır ve düz metin gösterilir) |
| LLM isteği (`requests`) | Thanos: `increase(vllm:request_success_total[1d])` | `namespace/workload/model`, Kullanım sayfasındaki satır adıyla aynı |
| LLM token (`tokens`) | Thanos: `vllm:prompt_tokens_total` + `vllm:generation_tokens_total` artışı | Aynı |
| LiteLLM harcaması (`spend`, USD), ağ geçidi isteği ve token’ı (`gatewayRequests`, `gatewayTokens`) | LiteLLM: `GET /user/daily/activity` | LiteLLM model grubu |
| GPU kullanımı (`gpuUtilization`, 0-100) | Thanos: `avg(DCGM_FI_DEV_GPU_UTIL)`’in gün içindeki ortalaması (5 dakikalık örneklerle) | Yok, cluster geneli |
| GPU tahsisi (`gpuAllocation`, 0-100) | Thanos: çalışan pod’ların istediği tam GPU’ların (`GPU_RESOURCE_NAME`) node’lardaki ayrılabilir GPU’lara oranının gün içindeki ortalaması; Kapasite sayfasıyla aynı ifadeler, MIG dilimleri dahil değildir | Yok, cluster geneli |

**Nasıl okunur.** Sunucu 15 dakikada bir son 62 günü okur ve sayfaları bellekten yanıtlar. Gün, `REPORT_TIMEZONE` saat dilimindeki takvim günüdür: Thanos’a her metrik için bir aralık sorgusu (adım 24 saat, noktalar yerel gece yarılarında; D+1 gece yarısındaki nokta D gününün artışıdır, satırlarda D gününün düzeyidir) ve bugün için gece yarısından beri geçen süreyi kapsayan bir anlık sorgu gönderilir. LiteLLM’in günleri UTC günüdür ve olduğu gibi kullanılır: harcama günü, Türkiye saatiyle 03:00’te başlar.

**GPU rakamları ortalamadır.** `gpuUtilization` ve `gpuAllocation` toplanmaz: günün değeri o günün ortalamasıdır, bir dönemin ya da ayın değeri verisi olan günlerin ortalamasıdır. Ay kaydı ortalamayla birlikte kaç günün ortalaması olduğunu da tutar (yanıtta `averageDays`); yıl, ayların gün sayısıyla ağırlıklı ortalamasıdır. Kapanmış bir günün GPU ortalaması bir kez yazıldıktan sonra değişmez, yalnızca bugünün değeri her okumada yenilenir: yeniden okunan bir günün kaç örneğe dayandığı bilinemez. Uygulama bir günün sonunda kapalıysa o günün değeri son okunan kısmi ortalamada kalır.

**Satırlar düzey farkıyla hesaplanır.** Batch işleri metriği yalnızca çalışırken yayımlar ve her çalışma yeni bir seridir (pod, instance). `increase(...[1d])` yalnızca günün içindeki örnekler arasındaki artışı görür: önceki çalışmanın son değerinden bu çalışmanın ilk değerine olan sıçrama kaybolur, tek örnekli gün sıfır okunur; günlük artışların toplamı `increase(...[7d])`’nin çok altında kalıyordu. Bu yüzden her iş için günlük düzey okunur: aralık sorgusu `max by (model_name) (max_over_time(mlops_batch_cumulative_predicted_rows_total[1d]))` (bugün için son ızgara noktasından beri), ilk günden önceki düzey için bir kez `[31d]` ile aynı ifade. Uygulama günleri sırayla dolaşıp her işin son düzeyini taşır: günün satırı = günün düzeyi − önceki düzey; düzey düşmüşse sayaç sıfırlanmıştır ve günün düzeyinin tamamı o günündür; daha önce hiç görülmemiş iş yenidir, düzeyinin tamamı sayılır (31 günden uzun susan bir iş döndüğünde yeni sayılır). Kapanmış bir günün rakamı okumadan okumaya değişmez. Bir günü Observe’da denetlemek için o günün sonunda (`time` = ertesi gece yarısı) şunu çalıştırın (`BATCH_METRICS_NAMESPACE` verilmişse metriğe `{namespace="..."}` seçicisini ekleyin); sıfırlama yoksa uygulamanın toplamına eşittir:

```promql
sum(max by (model_name) (max_over_time(mlops_batch_cumulative_predicted_rows_total[31d])))
  - sum(max by (model_name) (max_over_time(mlops_batch_cumulative_predicted_rows_total[31d] offset 1d)))
```

**Varsayımlar.** vLLM istek ve token rakamları sayaç artışıdır; sayaç sıfırlanırsa `increase()` bunu düzeltir. Bir metrik Thanos’ta hiç yoksa o rakam yanıtta yer almaz ve arayüz onu göstermez. Önceki dönemle karşılaştırma, yalnızca o metriğin verisi önceki dönemin ilk gününe kadar uzanıyorsa yapılır (yarım dönem tam dönemle karşılaştırılmaz).

**Aylar nasıl tutulur.** `REPORT_DATA_DIR` verilmişse uygulama kendi diskine (`<APP_NAME>-report` PVC) dönem raporu için tek bir dosya yazar: `report.json` (yönetici sayfaları `pages.json`’a, e-posta ayarları `mail.json`’a ayrıca yazılır). Dosyada bu ay ile önceki iki ayın günlük rakamları ve daha eski ayların toplamları (en çok 36 ay) durur. Bir ay bu üç aylık pencereden çıkınca günleri toplanıp o ayın kaydına dönüşür. Kaynakların hâlâ tuttuğu bir gün her okumada yeniden yazılır; artık tutmadığı gün dosyadaki hâliyle kalır. Thanos rakamları (satır, istek, token) kapanmış bir günde yalnızca büyüyebilir: Thanos’un saklama süresinin sonuna gelen bir gün, örneklerinin bir kısmı silindiği için küçük okunur ve dosyadaki tam rakamın yerine geçmemelidir. LiteLLM rakamları her okumada olduğu gibi yazılır. Böylece Thanos yalnızca birkaç hafta saklasa da aylık ve yıllık rakamlar birikir. Yıl, aylarının toplamıdır (toplamayı arayüz yapar).

LiteLLM günlük harcamayı kendi veritabanında uzun süre tutar. Bu yüzden uygulama her açılışta, son 12 tamamlanmış aydan dosyada hiç kaydı olmayanları LiteLLM’den ay ay (sırayla) okur: yeni bir kurulum geçmiş yılın harcamasını hemen gösterir; satır ve LLM rakamları için bu mümkün değildir, onlar kurulumdan sonra birikir. LiteLLM bu ucu tanımıyorsa (eski sürüm, 404) kaynak durumu “LiteLLM sürümü günlük harcama API’sini desteklemiyor” olur ve diğer rakamlar gösterilmeye devam eder.

**Disk olmadan.** `REPORT_DATA_DIR` boşsa hiçbir şey yazılmaz; rapor yalnızca Thanos’un ve LiteLLM’in o an tuttuğu günleri kapsar ve pod yeniden başlayınca aylık birikim baştan başlar.

**Dosyanın korunması.** Dosya `0600` izniyle, önce geçici bir dosyaya yazılıp yerine taşınarak (yarım dosya kalmaz), yalnızca değiştiğinde ve en çok 15 dakikada bir yazılır; en çok 16 MiB’tır. Bir ay, günleri toplanınca metrik başına en büyük 100 adı tutar (arayüz zaten en çok 50 gösterir). Açılışta yarım kalmış bir yazmanın geçici dosyaları (`.report.json-*.tmp`) silinir. Dosya açılışta okunurken izin verilmeyen tek bir kayıt (geçersiz tarih ya da ay, bilinmeyen metrik, negatif ya da sonsuz değer, görünmez karakterli ad, geçersiz gün sayısı) yalnızca kendisi atılır ve log’a sorunun türü yazılır (değeri yazılmaz); dosyanın geri kalanı kullanılır. Dosya hiç JSON değilse, beklenen biçimde değilse, `version` 1 değilse, 16 MiB’ı aşıyorsa ya da JSON’dan sonra veri varsa dosya kullanılmaz, üzerine de yazılmaz: `report.json.bad-<unix zamanı>` adıyla kenara alınır (en yeni üç tanesi tutulur), rapor boş başlar ve kaynak durumunda bu yazar. Dosya yazılamazsa (disk dolu, izin yok, sınır aşıldı) kaynak durumu “error” olur ve bir yazma başarılı olana kadar öyle kalır: bellekteki rakamlar diskten sessizce ayrışmaz.

**Kapanmış bir günde fazla sayım.** Thanos rakamları kapanmış bir günde yalnızca büyüyebildiği için, bir gün bir kez fazla okunursa (ör. Thanos’ta yinelenen seriler) o fazla kendiliğinden düzelmez. Düzeltmek için: uygulamayı durdurun (`oc scale deployment/mlops-dashboard --replicas=0 -n mlops-apps`), `mlops-dashboard-report` PVC’sini bağlayan geçici bir pod açın (ör. `oc debug deployment/mlops-dashboard -n mlops-apps --image=<kabuk ve düzenleyici içeren bir imaj>`; PVC aynı yola bağlanır) ve `/var/lib/mlops-monitor/report/report.json` dosyasında (PVC’nin kökünde `report.json`) `days` altındaki o günün kaydını (`"YYYY-AA-GG"`) düzeltin ya da silin. Dosya düz JSON’dur; geçerli JSON olarak kalmalıdır. Sonra uygulamayı yeniden 1’e ölçekleyin; silinen gün kaynaklar hâlâ tutuyorsa bir sonraki okumada yeniden yazılır.

**Kurulum notları.** Template, `REPORT_STORAGE_SIZE` (varsayılan `10Gi`) boyutunda `ReadWriteOnce` bir PVC’yi her kurulumda oluşturur (isteğe bağlı değildir) ve yalnızca `dashboard` container’ına `/var/lib/mlops-monitor/report` olarak bağlar; oauth-proxy bu diski görmez. Cluster’ın varsayılan storage class’ı kullanılır. Başka bir class gerekiyorsa PVC’ye `storageClassName` eklenir (Template parametresi değildir: boş bir değer “varsayılan class” değil “class yok” anlamına gelir ve PVC bağlanmaz). Disk tek pod’a bağlandığı için Deployment `Recreate` stratejisiyle güncellenir (eski pod durur, yenisi başlar; birkaç saniyelik kesinti) ve `REPLICAS` 1 kalmalıdır. `fsGroup` verilmez; OpenShift’in restricted SCC’si pod’a kendisi atar ve disk yazılabilir olur. Diskte yalnızca üç dosya durur: `report.json` (dönem raporu), `pages.json` (yönetici sayfaları, yayınlanan ekranlar, paylaşım bağlantıları) ve `mail.json` (e-posta şablonları ve gönderimleri); bir de açılışta bozuk bulunup kenara alınanlar (`<ad>.bad-<unix zamanı>`, her dosya için en yeni üçü). Her dosya ötekilerden bağımsız okunur ve kenara alınır.

**Disk İzinleri.** PVC’nin yazılabilir olması, restricted SCC’nin pod’a `fsGroup` atamasına dayanır. Kurulumdan sonra dönem raporunun kaynak durumunda rapor dosyası hatası görünüyorsa önce disk izinlerine bakın: pod’un SCC’si (`oc get pod -n mlops-apps -o yaml | grep scc`) ve bağlanan dizinin grup izni. `REPORT_STORAGE_SIZE` varsayılanı `10Gi` kalır; dosyanın kendisi küçüktür (en çok birkaç on MiB).

### Sayfayı İndirme

Her yönetici sayfasında **İndir…** bir pencere açar: sayfadaki konular (Özet, Dil Modelleri, Batch Modeller, LiteLLM Harcaması, GPU ve Kapasite, Genel Durum) seçilir ve biçim belirlenir:

| Seçenek | Sonuç |
|---|---|
| PDF · seçilenler tek dosyada | Tek PDF (A4 yatay); her konu yeni sayfadan başlar, kartlar sayfa arasında bölünmez. |
| PDF · her konu ayrı dosya | Konu başına bir PDF. |
| PNG · seçilenler tek görselde | Konular alt alta, her biri kendi başlığıyla tek görselde. |
| PNG · her konu ayrı görsel | Konu başına bir görsel. |

Her sayfanın ya da görselin başında konu, seçili dönem ve tarihleri, oluşturulma zamanı ve (PDF’te) sayfa numarası yazar; seçili filtreler geçerlidir, butonlar ve seçiciler çıktıya girmez. Dosya tarayıcıda hazırlanır (sunucuya bir şey gönderilmez) ve hazır olunca indirme başlar. Hazırlık birkaç saniye sürdüğü için bazı tarayıcılar bu indirmeyi kullanıcının tıklaması saymayıp bekletir; pencere açık kalır ve altında dosyanın bağlantısı gösterilir, ona tıklamak yeter. Brave’de indirme simgesinde onay bekleyen bir dosya da görünebilir.

## Özel Ekranlar

Kullanıcı, kart kataloğundan kendi ekranını kurar: hangi veriler görünecek, hangi sırada, hangi namespace’ler için. Ekranlar üç türdür: uygulamayla gelen **Hazır**, Azure Repos’taki bir JSON dosyasından herkese gelen **Ortak** ve tarayıcıda saklanan **Kişisel**. Yönetici görünümünün hazır sayfalarını (Özet, Kullanım, Kapasite, Envanter, Takımlar; `exec`, `exec-usage`, `exec-capacity`, `exec-inventory`, `exec-teams`) editör doğrudan uygulamada düzenler ([Yönetici Görünümü](#yönetici-görünümü)); ortak dosyada bir sayfanın yerine geçen ekran (`replaces`) da çalışmaya devam eder, ama uygulamada kaydedilmiş sayfa ondan önce gelir. Ortak bir ekran `groups` alanıyla OpenShift gruplarına sınırlanabilir: o ekranı yalnızca bu grupların üyeleri ve editörler alır; viewer grup listesini hiçbir zaman görmez. Katalogda olmayan bir veri, ortak dosyada PromQL ile **özel metrik** olarak tanımlanır; görünümü `kpi`, `table`, `trend` ya da `bar` (yatay çubuklar) olabilir. Katalog, dosya biçimi ve güvenlik sınırları: [docs/ekranlar.md](docs/ekranlar.md).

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
- Cache’e yalnızca okunan alanlar girer: her nesnenin annotation’larından yalnızca okunanlar kalır (`workflows.argoproj.io/scheduled-time`, `autoscaling.keda.sh/paused`, `autoscaling.keda.sh/paused-replicas`; `last-applied-configuration` dahil diğerleri atılır); pod’lardan container ortam değişkenleri, komut satırları ve volume’lar; Workflow’lardan şablonlar ve node ağacı atılır; CronWorkflow’lar yalnızca zamanlama, template adları, image’lar ve batch tablolarının on değişkeniyle yeniden kurulur ([ayrıntı](#mlops-görünümü)).
- `/api/dashboard` yanıtı 2 saniye boyunca paylaşılır; hesaplama maliyeti kullanıcı sayısıyla artmaz.
- Nexus kontrolleri arka planda yapılır, `IMAGE_CACHE_TTL` boyunca cache’lenir, eşzamanlılık `REGISTRY_CHECK_CONCURRENCY` ile sınırlanır.
- API yanıtı gzip ile, hash’li JS/CSS dosyaları önceden sıkıştırılmış olarak ve `immutable` cache başlığıyla sunulur.
- Arayüz `UI_REFRESH_INTERVAL` aralığıyla yenilenir, sekme gizliyken yenilemeyi durdurur. Grafikler bağımlılıksız SVG/CSS bileşenleridir.

## Konfigürasyon

Ortama özgü bütün değerler `deploy/openshift.yaml` Template’inin parametreleridir; Template bunları `<APP_NAME>-config` ConfigMap’ine yazar. Kodda varsayılan değer yoktur; eksik veya hatalı anahtarlar açılışta tek bir hata mesajında listelenir ve servis başlamaz. 0.0.40’ta eklenen üç anahtar (`AZURE_VALUES_OTHER_BRANCHES`, `GPU_FULL_NAME`, `GPU_SHOWN_PROFILES`) 0.0.41’de eklenen iki anahtar (`REPORT_TIMEZONE`, `REPORT_DATA_DIR`) 0.0.48’de eklenen iki anahtar (`SHARE_LINKS`, `EMBED_ALLOWED_ORIGINS`) ve 0.0.52’de eklenen e-posta anahtarları (`MAIL_ENABLED`, `SMTP_*`, `MAIL_ALLOWED_DOMAINS`) isteğe bağlıdır: eski bir ConfigMap’te yoklarsa uygulama yine başlar.

| Anahtar | Açıklama |
|---|---|
| `HTTP_ADDR`, `WEB_DIR` | Dinlenen adres (`127.0.0.1:8080`; dışarıdan tek giriş oauth-proxy’dir) ve arayüz dosyalarının dizini. |
| `OPENSHIFT_CONSOLE_URL` | OpenShift console adresi; kaynak adlarının yanındaki ↗ linkleri burada açılır. |
| `UI_REFRESH_INTERVAL` | Arayüzün yenileme aralığı (ör. `30s`). |
| `UPSTREAM_TIMEOUT` | Azure, Nexus, LiteLLM ve yönetici metrikleri için HTTP zaman aşımı. Ölçek geçmişi sorguları kendi 30 saniyelik sınırını kullanır. |
| `AZURE_REPO_URL`, `AZURE_REPO_BRANCH`, `AZURE_PROJECTS_PATH` | Proje JSON’unun Azure Repos konumu. |
| `ACCESS_FILE` | Yetki dosyasının yolu (Template, yetki ConfigMap’ini `/etc/mlops-monitor/access/access.yaml` olarak bağlar). Zorunludur; dosya yoksa ya da bozuksa uygulama başlamaz (yanlışlıkla herkese açık kalmasın diye). Dosya 30 saniyede bir yeniden okunur. |
| `AZURE_VALUES_REPO_URL_TEMPLATE`, `AZURE_VALUES_BRANCH`, `AZURE_VALUES_PATH` | Projelerin kendi depoları ve içlerindeki `values.yaml`: projenin ekibi, adı, açıklaması ve ortam başına `batchDeploys` kayıtları buradan okunur. `AZURE_VALUES_BRANCH` bu cluster’ın ortamının dalıdır (ör. `UAT`). Adres `AZURE_REPO_URL` ile aynı sunucuda olmalıdır (PAT yalnızca oraya gönderilir). `{namespace}` (projenin namespace’i) ya da `{project}` (proje listesindeki anahtar) yalnızca `/_git/` sonrasındaki depo adında kullanılır, ör. `https://dev.azure.com/ORG/PROJECT/_git/{namespace}`, `…/_git/app-{namespace}` ya da kurum içi Azure DevOps Server’da `https://git.example.com/DefaultCollection/PROJECT/_git/{namespace}`; yanında yalnızca harf, rakam, `.`, `_`, `-` bulunabilir. Anahtarı depo adı olamayacak bir proje (içinde `/`, boşluk vb.) için istek yapılmaz. Adres boşsa kapalıdır. Azure PAT’in bu depoları okuyabilmesi gerekir. |
| `AZURE_VALUES_OTHER_BRANCHES` | İsteğe bağlı. Diğer ortamların dalları, virgülle (ör. `PROD,PROD2`); her projede okunur. Dalı ya da dosyası olmayan proje o ortamda “yok” görünür, hata sayılmaz. Dal adlarında yalnızca harf, rakam ve `._-/` bulunabilir (en çok 100 karakter, en çok 10 dal). Boşsa yalnızca `AZURE_VALUES_BRANCH` okunur. |
| `AZURE_SCREENS_PATH` | Ortak ekran dosyasının aynı depodaki yolu. Boşsa ortak ekranlar kapalıdır; yönetici sayfalarının herkes için düzenlenebilmesi de bu dosyaya bağlıdır. |
| `MANAGER_SHOW_PROBLEMS` | İsteğe bağlı, `on` (varsayılan; yoksa ya da boşsa da) ya da `off`; başka değer açılış hatasıdır. `off` ise Yönetici görünümünde sorun listesi, sorun sayıları ve sorun rozeti gösterilmez; MLOps görünümü değişmez. Sunucu yalnızca ayarı bildirir (`managerProblems`), gizlemeyi arayüz yapar. |
| `SHARE_LINKS` | İsteğe bağlı, `on` (varsayılan; yoksa ya da boşsa da) ya da `off`; başka değer açılış hatasıdır. `on` ise editörler girişsiz açılan [paylaşım bağlantısı](#paylaşım-bağlantısı-ve-power-bi) oluşturabilir. `off` iken bütün paylaşım adresleri `404` verir. |
| `EMBED_ALLOWED_ORIGINS` | İsteğe bağlı. Paylaşım sayfasını çerçevede (`<iframe>`) gösterebilecek siteler, tam origin olarak, virgülle (ör. `https://app.powerbi.com`): `https`, küçük harfli ASCII alan adı (uluslararası ad `xn--` biçiminde), port verilirse 1–65535, yol ve boşluk yok, en çok 10; alt alan adlarının hepsi için başa `*.` yazılabilir (ör. `https://*.powerbi.com`; ardından en az iki etiket gelmeli, `https://*.com` kabul edilmez, `*` başka yerde olamaz; `*.co.uk`, `*.com.tr`, `*.github.io` gibi ortak sonekler reddedilir, kural yukarıda “Paylaşım Bağlantısı Ve Power BI”da; yalnızca şirketin denetlediği ya da güvendiği alan adları yazılır); uymayan değer açılış hatasıdır. Boşsa paylaşım sayfası da çerçevelenemez. Uygulamanın diğer sayfalarını etkilemez. |
| `MAIL_ENABLED`, `SMTP_HOST`, `SMTP_PORT`, `SMTP_TLS`, `SMTP_ALLOW_PLAIN`, `SMTP_FROM`, `MAIL_ALLOWED_DOMAINS` | İsteğe bağlı; `MAIL_ENABLED` yoksa ya da `off` ise diğerleri okunmaz. Açıkken `SMTP_HOST`, `SMTP_FROM`, `MAIL_ALLOWED_DOMAINS` zorunludur; `SMTP_TLS=none` yalnız `SMTP_ALLOW_PLAIN=on` ile kabul edilir; uymayan değer açılış hatasıdır. Her birinin ne işe yaradığı [E-Posta Raporları](#e-posta-raporları)’ndadır. `SMTP_USERNAME`, `SMTP_PASSWORD` Secret’tan gelir. |
| `CUSTOM_METRICS` | `on` ise ekran dosyasındaki özel metrikler (PromQL) çalıştırılır; varsayılan kapalıdır. Açmadan önce bkz. [docs/ekranlar.md](docs/ekranlar.md#özel-metrikler). |
| `PROJECT_REFRESH_INTERVAL` | Proje JSON’unun ve ekran dosyasının yenilenme aralığı. |
| `NEXUS_MANIFEST_URL_TEMPLATE` | `{namespace}` ve `{imageId}` içeren manifest URL şablonu. |
| `IMAGE_CACHE_TTL`, `REGISTRY_CHECK_CONCURRENCY` | Nexus sonuç cache süresi ve eşzamanlı kontrol sayısı. |
| `REGISTRY_CHECK_METHOD` | `HEAD` (varsayılan) ya da `GET`: Nexus’a imajın nasıl sorulduğu. `HEAD` manifesti aktarmaz, `GET` aktarır. Nexus’un bir `HEAD` isteğini “son indirilme” sayıp saymadığı Nexus’a bağlıdır ve orada denenmelidir ([Nexus Image Kontrolü](#nexus-image-kontrolü)). `GET` yalnızca Nexus `HEAD` isteğine yanıt vermiyorsa kullanılır. |
| `THANOS_URL` | Ölçek geçmişi ve yönetici metrikleri için Thanos querier adresi. `https://` ile başlamalıdır (ServiceAccount token’ı gönderilir). Boşsa bu bölümler kapalıdır. |
| `LITELLM_URL`, `LITELLM_MASTER_KEY` | LiteLLM adresi (ConfigMap) ve anahtarı (Secret). İkisi birlikte verilir; ikisi de boşsa LiteLLM sayfaları kapalıdır. `http://` adres açılışta uyarı loglar. |
| `LLM_RUNTIME_IMAGE_KEYWORDS`, `ML_RUNTIME_IMAGE_KEYWORDS` | Virgülle ayrılmış image anahtar kelimeleri. |
| `GPU_RESOURCE_NAME`, `MIG_RESOURCE_PREFIX` | GPU kaynak adı (`nvidia.com/gpu`) ve MIG dilimi öneki (`nvidia.com/mig-`). |
| `GPU_FULL_NAME` | İsteğe bağlı. Tam GPU’nun ekrandaki adı (ör. `GH200`); yoksa `GPU`. Harf, rakam, boşluk, `.`, `_`, `-`; en çok 40 karakter. |
| `GPU_SHOWN_PROFILES` | İsteğe bağlı. Gösterilen MIG profilleri, virgülle (ör. `1g.20gb,2g.20gb,4g.40gb`); boşsa hepsi (Thanos’tan gelen ve profil adı biçiminde olmayan ad gösterilmez). Kapasite sayfasındaki profil listesini ve MIG tablosunu sınırlar. |
| `BATCH_METRICS_NAMESPACE` | İsteğe bağlı. Batch metriklerini (`mlops_batch_*`) yayımlayan exporter’ın namespace’i; verilirse yalnızca orada toplanan seriler okunur. Boşsa her namespace’ten okunur. Namespace adı kuralına uymalıdır. |
| `REPORT_TIMEZONE` | İsteğe bağlı. [Dönem raporunun](#dönem-raporu) günlerini sayan IANA saat dilimi (Template’te `Europe/Istanbul`); yoksa ya da boşsa UTC. Gerekli, çünkü “bugün”, “bu hafta” ve “bu ay” yöneticinin takvimine göre kesilmelidir; UTC’de gün Türkiye saatiyle 03:00’te başlardı. Geçersiz ad açılış hatasıdır. LiteLLM harcama günleri her durumda UTC günüdür. |
| `REPORT_DATA_DIR` | İsteğe bağlı. Dönem raporunun `report.json`, düzenlenen yönetici sayfalarının `pages.json` ve e-posta şablonlarıyla gönderimlerinin `mail.json` dosyasını yazdığı dizin; Template bunu uygulamanın kendi diskine (`/var/lib/mlops-monitor/report`) ayarlar. Gerekli, çünkü Thanos genellikle yalnızca birkaç hafta saklar: aylık ve yıllık rakamlar ancak uygulama ayları kendisi tutarsa mümkündür. Temiz, mutlak bir yol olmalıdır. Boşsa hiçbir şey yazılmaz, rapor yalnızca kaynakların o an tuttuğu günleri kapsar ve yönetici sayfaları düzenlenemez. Uygulamanın yazdığı tek yer burasıdır. |
| `CRONWORKFLOW_RESOURCE`, `WORKFLOW_RESOURCE`, `INFERENCE_SERVICE_RESOURCE`, `SERVING_RUNTIME_RESOURCE`, `LLM_INFERENCE_SERVICE_RESOURCE`, `SCALED_OBJECT_RESOURCE` | İzlenen API’ler, `group/version/resource` biçiminde. |

Azure PAT ve LiteLLM anahtarı Secret’tan okunur ve loglanmaz. Template bu Secret’ları oluşturmaz, adına ve anahtarına göre başvurur ([kurulum, 2. adım](#2-secret)). LiteLLM için master key yerine yalnızca okuma yetkili bir anahtar (`proxy_admin_viewer` rolü) ve `https` adres önerilir.

### Proje JSON’u

```json
{
  "PAYMENTS_API": { "Serving": ["BATCH"] },
  "METIN_ANALIZ": { "Serving": ["BATCH"] }
}
```

Yalnızca proje key’leri kullanılır: key küçük harfe çevrilir ve `_` karakterleri `-` olur; sonuç namespace adıdır (`PAYMENTS_API` → `payments-api`). Geçerli bir namespace adı vermeyen key (boşluk, `/`, `.` içeren) atlanır ve proje listesi kaynağının durumunda sayılır. Azure geçici olarak erişilemezse son başarılı liste kullanılır ve kaynak “Sorunlu” görünür.

### Nexus Image Kontrolü

CronWorkflow spec’indeki her `image:` alanı okunur. Adında CronWorkflow’un namespace’i geçen image ve, proje `values.yaml`’ı okunuyorsa, bu cluster’ın ortamındaki `batchDeploys[].imageId` değerleri kontrol edilir; image ID son `:` sonrasıdır (digest için `@` sonrası) ve yalnızca geçerli bir etiket ya da `sha256:` digest’i ise URL’ye konur. HTTP 200 `Mevcut`, 404 `Bulunamadı`, diğer durumlar `Hata` olarak gösterilir. Yönlendirme (`3xx`) izlenmez ve `Hata` sayılır: giriş sayfasına yönlendiren ve o sayfası `200` dönen bir Nexus her imajı “Mevcut” gösterirdi.

İstek `HEAD` ile yapılır (`REGISTRY_CHECK_METHOD`): manifest aktarılmaz. Nexus’un bir `HEAD` isteğini imajın “Last downloaded” (son indirilme) zamanına yazıp yazmadığı ise Nexus’un sürümüne ve ayarına bağlıdır; burada doğrulanmadı. Temizlik kuralları bu zamana göre çalışıyorsa kurulumdan önce denenmelidir:

1. Nexus arayüzünde bilinen bir imajın manifest asset’ini açın ve “Last downloaded” değerini not edin.
2. Aynı manifesti `HEAD` ile isteyin: `curl -sI -H 'Accept: application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json' https://nexus.example.com/repository/docker-internal/v2/mlops/app-ornek-skor/manifests/v1`
3. Asset’i yeniden açın ve değeri karşılaştırın. Değiştiyse kontrol, temizlik kurallarının gözünde imajı “kullanılıyor” gösterir; kuralı buna göre düzenleyin ya da `IMAGE_CACHE_TTL` ile kontrol sıklığını düşürün.

`NEXUS_MANIFEST_URL_TEMPLATE` hosted bir depoyu göstermelidir. Proxy ya da group depoda bir `HEAD` isteği, Nexus’un manifesti upstream’den çekmesine yol açabilir.

## Salt Okunur Çalışma

Uygulama cluster’da ve konuştuğu hiçbir sistemde (Azure Repos, Nexus, Thanos, LiteLLM) bir şeyi oluşturmaz, değiştirmez, silmez. Tek giden yazma, açıkça açılırsa [e-posta raporlarıdır](#e-posta-raporları): yalnız `SMTP_HOST:SMTP_PORT`’a SMTP ile posta gönderir (`TestOnlyTheMailSenderDials`: programda başka bir bağlantı kuran ya da dinleyen kod yoktur). Yazdığı yalnızca kendi diskindeki üç dosyadır: [dönem raporu](#dönem-raporu) (`report.json`), editörlerin düzenlediği [yönetici sayfaları](#yönetici-görünümü), [yayınladığı ekranlar](#ekran-yayınlama) ile oluşturduğu [paylaşım bağlantıları](#paylaşım-bağlantısı-ve-power-bi) (`pages.json`) ve [e-posta](#e-posta-raporları) şablonlarıyla gönderimleri (`mail.json`); `REPORT_DATA_DIR` boşsa hiçbiri yoktur. Bu dört katmanda sağlanır:

| Katman | Nasıl |
|---|---|
| Cluster yetkisi | ServiceAccount’un ClusterRole’ünde yalnızca `list` ve `watch` vardır ([RBAC](#rbac)); `create`, `update`, `patch`, `delete` yoktur, kod istese de API sunucusu reddeder. İkinci bağlama OpenShift’in salt okunur `cluster-monitoring-view` rolüdür. |
| Çalışan program | Bütün HTTP ve Kubernetes istemcileri tek bir taşıyıcı üzerine kuruludur (`internal/readonly`): `GET` ve `HEAD` dışındaki her istek gönderilmeden reddedilir. Yani ileride yanlışlıkla bir yazma çağrısı eklense bile istek çıkmaz. Uygulamanın kendi API’si yalnızca `GET` kabul eder; tek istisna `PUT` ve `DELETE /api/pages/<id>` ile `/api/pages/screens/<id>`, `POST /api/pages/shares` ve `DELETE /api/pages/shares/<id>`’dir (aşağıda). |
| Disk | Container’ın dosya sistemi salt okunurdur. Yazılabilir tek bağlama, yalnızca `dashboard` container’ına bağlanan `<APP_NAME>-report` PVC’sidir; program orada yalnızca `report.json`, `pages.json` ve `mail.json` dosyalarını (ve onları yazarken bir geçici dosyayı, bozuk bir dosyayı kenara alırken `*.bad-*` dosyasını) oluşturur; dosya yazan tek yer `internal/datafile`’dır. Dosyalar diske yazılır, hiçbir sisteme gönderilmez. Bu PVC kurulumun oluşturduğu bir nesnedir; uygulama cluster’da PVC ya da başka bir nesne oluşturmaz. |
| Kullanıcı token’ı | Giriş proxy’sinin uygulamaya ilettiği token’ın kapsamı `user:info`’dur: kullanıcının adını ve gruplarını okumaktan başka işe yaramaz. `OAUTH_SCOPE` daha geniş bir kapsamla (`user:full`) değiştirilmemelidir. |

Nexus’a imaj `HEAD` ile sorulur; manifest aktarılmaz. Nexus’un bunu “son indirilme” sayıp saymadığı Nexus’a bağlıdır ([Nexus Image Kontrolü](#nexus-image-kontrolü)). `TestTheAppOnlyReads` ve `internal/readonly` testleri bu katmanları yerinde tutar: Template’e başka bir yetki, yazılabilir başka bir bağlama ya da programa taşıyıcıyı kullanmayan bir istemci eklenirse, `internal/datafile` dışında bir dosya yazma çağrısı ya da `internal/pages` (`pages.go`, `mail.go`) dışında `PUT`/`DELETE`/`POST` yazılırsa ya da program bu üç dosyadan başka bir dosya adı tanımlarsa test kırılır; her istemcinin kurucu fonksiyonla kurulduğunda da `POST` göndermediği ayrıca sınanır.

**Gelen tek yazma isteği.** Uygulamanın kabul ettiği `GET` dışındaki tek istek, editörün yönetici sayfasını kaydetmesi (`PUT /api/pages/<id>`) ya da varsayılana döndürmesi (`DELETE /api/pages/<id>`) , bir ekranı yayınlaması (`PUT /api/pages/screens/<id>`) ya da yayından kaldırması (`DELETE /api/pages/screens/<id>`) ve bir paylaşım bağlantısı oluşturması (`POST /api/pages/shares`) ya da iptal etmesidir (`DELETE /api/pages/shares/<id>`). Bu istekler yalnızca `pages.json` dosyasını değiştirir (e-posta rotalarının yazmaları, `/api/mail`, yalnızca `mail.json`’u); cluster’a, Azure’a, Thanos’a, LiteLLM’e ya da Nexus’a hiçbir şey yazılmaz ve dışarıya giden istekler yine yalnızca `GET`/`HEAD` olabilir. Korumalar:

- Rol sunucuda denetlenir: yalnızca editör (`403` diğerlerine). Sayfa kimliği yalnızca beş hazır yönetici sayfasından biri olabilir (`404`). Yayınlanan ekran ortak ekran dosyasının kurallarıyla doğrulanır; kimliği bir sayfa adı ya da ortak dosyadaki bir ekran olamaz, en çok 50 ekran yayınlanabilir, metrik kartı yalnızca ortak dosyadaki bir metriği gösterebilir (sorgu taşıyamaz).
- Tarayıcıdan sahte istek (CSRF) engellenir: `X-MLOps-Monitor: 1` başlığı zorunludur (başka bir site bu başlığı ön kontrol olmadan ekleyemez, uygulama da ön kontrole yanıt vermez); `Sec-Fetch-Site` varsa `same-origin`, `Origin` varsa uygulamanın kendi adresi olmalıdır (`403`).
- `PUT` ve `POST` gövdesi: `Content-Type: application/json` (`415`), en çok 64 KiB (`413`), bilinmeyen alan kabul etmeyen katı JSON; kartlar ortak ekran dosyasıyla aynı kurallarla (en çok 40 kart, kart kimliği deseni, genişlik, seçenekler) ve roller yalnızca `manager`/`viewer` olarak doğrulanır (`400`).
- Aynı anda tek yazma yapılır; dosya `0600` izniyle, geçici dosyaya yazılıp yerine taşınarak yazılır, en çok 256 KiB’tır. Açılışta bozuk bulunan dosya üzerine yazılmaz, `pages.json.bad-<unix zamanı>` adıyla kenara alınır. `mail.json` aynı kurallarla ama ayrı okunur ve kenara alınır: birindeki bozuk bir kayıt ötekini boşaltmaz. `MAIL_ENABLED` kapalıyken `mail.json` hiç okunmaz, kenara da alınmaz.
- Her yazma pod loguna bir denetim satırı bırakır: kullanıcı adı, sayfa, işlem ve kart sayısı (`pages: audit: user "…" saved page exec (5 widgets, roles ["manager"])`, `… published screen gpu-takibi (2 widgets, roles [], 1 groups)`); gövde yazılmaz.

Uygulamanın dışında kalanlar:

- Kurulum, kendi namespace’inde nesneler ve cluster kapsamında bir ClusterRole ile iki binding oluşturur (bunu `oc apply` çalıştıran kişi yapar).
- Girişte oauth-proxy (uygulama değil) OpenShift’in OAuth token ucuna bir `POST` gönderir ve OpenShift o oturum için bir token üretir (console’a girişteki gibi). OpenShift ayrıca ServiceAccount istemcisi için kullanıcı başına bir `OAuthClientAuthorization` nesnesi oluşturabilir (kullanıcının bu istemciye `user:info` kapsamını verdiğinin kaydı).
- [Sorun Giderme](#7-sorun-giderme)’deki HostNetwork düzeltmesi uygulanırsa NetworkPolicy 8443 portunu host-network kaynaklarına (node’lardaki her host-network pod’una) da açar. Bu kabul edilebilir: o portta giriş isteyen proxy dinler.
- Okuma isteklerinin karşı sistemde bıraktığı izler (erişim ve denetim log’ları) doğal olarak oluşur.

## Canlıya Alma Rehberi

Bu bölüm kurulumun baştan sona sırasıdır. Bir kişi ya da bir yapay zekâ asistanı (ör. GitHub Copilot) yukarıdan aşağıya izleyerek kurulumu tamamlayabilir: her adımda çalıştırılacak komut, beklenen sonuç ve sonuç farklıysa bakılacak yer yazar. Ayrıntılar [OpenShift Kurulumu](#openshift-kurulumu) bölümündedir.

### Asistan İçin Kurallar

Kurulumu bir asistan yapıyorsa şu kurallara uyar:

- Yalnızca `deploy/*.prod.*` adlı kopyaları düzenle. `deploy/install.example.yaml` üretilen bir dosyadır, `deploy/openshift.yaml` Template’tir; ortam değerleri bu ikisine yazılmaz.
- `deploy/*.prod.*` dosyaları sır içerir: commit etme, içeriğini sohbete ya da log’a yazma. Token ve anahtarları kullanıcıdan iste; değer uydurma.
- “DEĞİŞTİR” işaretli bir satırın değerini bilmiyorsan kullanıcıya sor. Örnek değerleri (`ORG`, `CLUSTER.DOMAIN`, `/path/to/...`, `example.com`) yerinde bırakma.
- Komutları sırayla çalıştır. Her adımın “Beklenen” sonucunu gör; farklıysa [Sorun Giderme](#7-sorun-giderme) tablosuna bak, tahminle ilerleme.
- Bir sorunu çözmek için güvenlik ayarlarını gevşetme: TLS doğrulamasını kapatma, yetki ConfigMap’ini kaldırma, kullanıcıya sormadan `viewers` ya da `editors` listesine `*` yazma, ClusterRole’e izin ekleme, `securityContext` alanlarını değiştirme, NetworkPolicy’yi kalıcı olarak silme.
- Kurulum yalnızca hedef namespace’e (`mlops-apps`) ve üç cluster kapsamlı nesneye (bir ClusterRole, iki ClusterRoleBinding) dokunur. Başka bir namespace’te hiçbir şey değiştirme.
- Uygulama salt okunurdur. Bu rehberdeki hiçbir adım modellere, CronWorkflow’lara, LiteLLM’e ya da Azure depolarına yazmaz (tek istisna: Adım 6’da ekran dosyasının depoya eklenmesi; onu kullanıcı yapar).

### Adım 1: Ön Koşullar Ve Toplanacak Bilgiler

```sh
oc whoami                                        # doğru cluster ve kullanıcı
oc auth can-i create clusterrolebinding          # "yes" beklenir (cluster-admin)
```

| Değer | Nasıl bulunur | Dosyadaki satır |
|---|---|---|
| Console adresi | `oc whoami --show-console` | `OPENSHIFT_CONSOLE_URL` |
| Grup adları | `oc get groups` | `viewers`, `managers` (isteğe bağlı), `editors` |
| Proje listesinin deposu, dalı ve dosya yolu | Azure Repos; dal `main` değilse `AZURE_REPO_BRANCH` de değişir | `AZURE_REPO_URL`, `AZURE_REPO_BRANCH`, `AZURE_PROJECTS_PATH` |
| Azure PAT | “Code (Read)” kapsamı yeterlidir. Proje listesinin deposunu ve, batch tabloları isteniyorsa, proje depolarını okuyabilmelidir. | `AZURE_TOKEN` |
| Proje depolarının ad kalıbı | Depo adı namespace ile aynıysa `…/_git/{namespace}`, proje anahtarıyla aynıysa `…/_git/{project}`; önek ya da sonek olabilir (`…/_git/app-{namespace}`). Kurum içi Azure DevOps Server’da kalıp `https://git.example.com/DefaultCollection/PROJECT/_git/{namespace}` biçimindedir. Sunucu `AZURE_REPO_URL` ile aynı olmalıdır. `values.yaml` başka bir yoldaysa `AZURE_VALUES_PATH` de değişir. İstenmiyorsa boş bırakılır. | `AZURE_VALUES_REPO_URL_TEMPLATE`, `AZURE_VALUES_PATH` |
| Ortamların dalları | Proje depolarında bu cluster’ın ortamının dalı (ör. `UAT`) ve diğer ortamların dalları (ör. `PROD,PROD2`). Bilinen bir projede `git ls-remote --heads <depo-adresi>` dalları listeler. | `AZURE_VALUES_BRANCH`, `AZURE_VALUES_OTHER_BRANCHES` |
| Batch metrik exporter’ı | `mlops_batch_*` metriklerini yayımlayan servisin namespace’i; Thanos’ta `count by (namespace) (mlops_batch_job_status)` sorgusu gösterir. Bilinmiyorsa boş bırakılır (bkz. [Batch metrikleri](#yönetici-görünümü)). | `BATCH_METRICS_NAMESPACE` (işaretsiz) |
| GPU adı ve MIG profilleri | `oc get nodes -o json \| grep -o '"nvidia.com/mig-[^"]*"' \| sort -u` cluster’daki MIG profillerini; `oc get nodes -L nvidia.com/gpu.product` GPU modelini gösterir. İstenmiyorsa varsayılan kalır. | `GPU_FULL_NAME`, `GPU_SHOWN_PROFILES` |
| Ekran dosyasının yolu | Proje listesiyle aynı depo ve dalda bir JSON dosyası. Dosya henüz yoksa Adım 6’da oluşturulur. İstenmiyorsa boş bırakılır. | `AZURE_SCREENS_PATH` |
| Nexus manifest adresi | `{namespace}` ve `{imageId}` aynen kalır; hosted bir depoyu göstermelidir (proxy ya da group değil). Bilinen bir iş için adres elle kurulup `curl -sI <adres>` ile denenebilir; `200` beklenir. Temizlik kuralları “Last downloaded” zamanına göre çalışıyorsa [bu kontrol](#nexus-image-kontrolü) de yapılır. | `NEXUS_MANIFEST_URL_TEMPLATE` |
| Thanos | `oc get svc thanos-querier -n openshift-monitoring`; varsayılan adres çoğu cluster’da doğrudur. | `THANOS_URL` |
| LiteLLM adresi ve anahtarı | `oc get svc -A \| grep -i litellm`; adres `http://<servis>.<namespace>.svc:<port>` biçimindedir. Varsayılan `http://litellm:4000` yalnızca LiteLLM aynı namespace’teyse çözülür. Kullanılmayacaksa adres boş bırakılır ve anahtar satırı silinir. | `LITELLM_URL`, `LITELLM_MASTER_KEY` |
| İzlenen API sürümleri | `oc api-resources \| grep -i -E "kserve\|argoproj\|keda"`; çıktıdaki sürümler dosyadaki `*_RESOURCE` satırlarıyla aynı olmalıdır. | `CRONWORKFLOW_RESOURCE` ve diğerleri |
| Giriş proxy’si imajı | `oc get istag -n openshift oauth-proxy:v4.4`; yoksa mirror’daki `ose-oauth-proxy` imajı yazılır. | oauth-proxy container’ının `image` satırı |
| Uygulama imajı | Adım 2 | dashboard container’ının `image` satırı |

Cluster’dan dışarıya gereken erişim: Azure DevOps sunucusu ve Nexus (ikisi de `https`). Cluster içinde: API sunucusu, Thanos querier ve LiteLLM servisi. LiteLLM’in namespace’inde giriş trafiğini kısıtlayan bir NetworkPolicy varsa `mlops-apps` namespace’inden gelen trafiğe izin verilmelidir.

### Adım 2: İmajı Kurum İçi Registry’ye Alma

Kapalı ağda imaj kurum içi registry’den ve digest ile kullanılır. İnternete çıkabilen bir makinede:

```sh
# Hedef adresi kendi registry'nize göre yazın
skopeo copy --all docker://docker.io/mustafa12/monitor:0.0.52 docker://registry.example.com/mlops/monitor:0.0.52
skopeo inspect --format '{{.Digest}}' docker://registry.example.com/mlops/monitor:0.0.52
```

Beklenen: ikinci komut, [Sürümler](#sürümler) tablosundaki digest’i yazar. Dosyadaki `image` satırı `registry.example.com/mlops/monitor@sha256:<digest>` olur. `skopeo` yoksa `oc image mirror docker.io/mustafa12/monitor:0.0.52 registry.example.com/mlops/monitor:0.0.52 --keep-manifest-list=true` aynı işi yapar.

İmaj kaynak koddan da derlenebilir: `Dockerfile` içindeki üç `FROM` satırı kurum içi mirror’a çevrilir (digest’ler aynı kalır) ve `docker buildx build --platform linux/amd64 -t registry.example.com/mlops/monitor:0.0.52 --push .` çalıştırılır.

Registry kimlik doğrulaması istiyorsa, ilk `oc apply` sonrasında pull secret ServiceAccount’a bağlanır: `oc secrets link mlops-dashboard <pull-secret-adı> --for=pull -n mlops-apps`.

### Adım 3: Kurulum Dosyasını Doldurma

```sh
cp deploy/install.example.yaml deploy/install.prod.yaml
openssl rand -hex 16                             # session_secret için 32 karakter
```

`deploy/install.prod.yaml` içinde `# <-- DEĞİŞTİR` ile işaretli her satır Adım 1’deki değerlerle doldurulur ve doldurulan satırdan işaret silinir. Satırların açıklaması: [Tek Dosyayla Kurulum](#tek-dosyayla-kurulum). Yetki listelerinin yazımı: [Yetki Dosyası](#3-yetki-dosyası).

```sh
grep -n -E "<-- DEĞİŞTİR|DEGISTIR|CLUSTER\.DOMAIN|/path/to|ORG/PROJECT|example\.com" deploy/install.prod.yaml
```

Beklenen: çıktı boştur. Çıktıda satır varsa o satır hâlâ örnek değer taşıyordur.

Uygulama zaten kuruluysa ve Secret’ı (`mlops-dashboard-secrets`) değiştirmek istemiyorsanız, dosyadaki `kind: Secret` + `name: mlops-dashboard-secrets` belgesini silin; yoksa `oc apply` Secret’ı dosyadaki değerlerle değiştirir.

### Adım 4: Yedek Ve Kuru Çalıştırma

Uygulama `0.0.37` olarak zaten kuruluysa önce [Eski Sürümden (0.0.37) Geçiş](#eski-sürümden-0037-geçiş) bölümünü okuyun: bu kurulumla giriş zorunlu olur.

```sh
# Uygulama zaten kuruluysa: geri dönüş için mevcut hâli saklayın
oc get deployment,service,route,configmap -n mlops-apps -o yaml > mlops-dashboard-yedek.yaml

# Cluster'a dokunmadan ne oluşacağını görün
oc apply --dry-run=server -f deploy/install.prod.yaml
```

Beklenen: her nesne için `created (server dry run)` ya da `configured (server dry run)` satırı; hata yok. `forbidden` hatası cluster-admin olmadığınızı gösterir. İlk kurulumda namespace henüz olmadığı için `namespaces "mlops-apps" not found` hatası görülür: önce `oc create namespace mlops-apps` çalıştırın ya da `--dry-run=client` kullanın.

### Adım 5: Uygulama Ve Doğrulama

```sh
oc apply -f deploy/install.prod.yaml
oc rollout status deployment/mlops-dashboard -n mlops-apps --timeout=5m
oc get pods -n mlops-apps -l app.kubernetes.io/name=mlops-dashboard
oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps | grep -E "access:|listening|warning"
oc get route mlops-dashboard -n mlops-apps -o jsonpath='https://{.spec.host}{"\n"}'
```

Beklenen:

- `deployment "mlops-dashboard" successfully rolled out` ve pod `2/2 Running`.
- Log’da okunan yetki listeleri ve dinleme satırı: `access: viewers ["risk-ekibi"], managers ["yonetim"], editors ["mlops-team"]` (`managers` yazılmadıysa `managers []`) ve `dashboard listening on 127.0.0.1:8080`. Listeler dosyaya yazdığınızla aynı olmalıdır; herkes için `everyone` yazar.
- Route adresi tarayıcıda OpenShift giriş ekranını açar.

Üç kullanıcıyla denenir:

| Kullanıcı | Beklenen |
|---|---|
| `editors` listesindeki gruptan biri | Üst barda “MLOps \| Yönetici” anahtarı; MLOps görünümü ve LiteLLM sayfaları açılır. |
| `managers` ya da `viewers` listesindeki gruptan biri (editör değil) | Doğrudan Yönetici özeti; anahtar, MLOps sayfaları ve **Bu sayfayı düzenle** yok. |
| İki listede de olmayan biri | “Bu uygulamayı görme yetkiniz yok” sayfası. |

### Adım 6: Kurulum Sonrası Kontroller

Editör olarak girip sol menünün altındaki kaynak durumlarına bakın; hepsi “Hazır” olmalıdır.

| Kaynak | Hazır değilse |
|---|---|
| Kubernetes kaynakları, Pod’lar | `oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps`; CRD sürümü farklıysa ilgili `*_RESOURCE` satırı. |
| Proje listesi | `AZURE_REPO_URL`, `AZURE_REPO_BRANCH`, `AZURE_PROJECTS_PATH` ve PAT. Log’da `HTTP 401`/`403` yetki, `HTTP 404` adres ya da yol, `HTTP 302`/`203` giriş sayfasına yönlendirme (PAT geçersiz) demektir. |
| Nexus registry | `NEXUS_MANIFEST_URL_TEMPLATE`; Batch sayfasında bir işin image satırındaki adres tarayıcıda denenir. |
| Thanos (ölçek geçmişi), Thanos (yönetici metrikleri) | `THANOS_URL`; `oc get clusterrolebinding mlops-dashboard-mlops-apps-monitoring-view`. İlk 7 günlük geçmişin okunması birkaç dakika sürer. |
| Proje values.yaml | `oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps \| grep "values source"`: okunamayan her dosya için namespace, dal ve neden; her turda sayılar (`own_read`, `own_without_file`, `failed`) yazar. |

Sonra özellikler tek tek denenir:

1. **Batch tabloları.** Batch sayfasında “Girdi → Çıktı” sütunu, CronWorkflow’ları `INPUT_*`/`OUTPUT_*` ortam değişkenlerini taşıyan işlerde dolu olmalıdır. Bir işin değişkenleri `oc get cronworkflow <ad> -n <namespace> -o yaml` ile görülebilir.
2. **Ekip ve ortamlar.** Projeler sayfasında projelerin ekibi ve ortamları (`UAT`, `PROD`, …) görünür; açılan projede bu ortamın kayıtları ve her `imageId` için Nexus durumu vardır.
3. **Ortak ekran dosyası.** `AZURE_SCREENS_PATH` verildiyse ve dosya henüz yoksa, depoya şu içerikle eklenir (bunu kullanıcı yapar):

   ```json
   { "version": 1, "screens": [] }
   ```

   Dosya yokken ekran sayfalarının üstünde “Ortak ekranlar” uyarısı görünür; dosya eklendikten sonra en geç `PROJECT_REFRESH_INTERVAL` (5 dakika) içinde kaybolur.
4. **Yönetici sayfasını düzenleme.** Yönetici görünümünde bir sayfada **Bu sayfayı düzenle** → kartları değiştir → **Kaydet** → **Dışa aktar**; JSON ekran dosyasının `screens` listesine eklenir ve commit edilir. Beş dakika içinde sayfa herkes için yeni hâliyle görünür. Adımlar: [docs/ekranlar.md](docs/ekranlar.md#yönetici-sayfalarını-düzenleme).
5. **LiteLLM.** MLOps görünümünde LiteLLM sayfaları anahtar, takım ve model listelerini gösterir. “LiteLLM verisi alınamadı” uyarısı adres, anahtar ya da NetworkPolicy sorunudur.

### Adım 7: E-Posta Raporlarını Açma (İsteğe Bağlı)

Bu adım e-posta raporlarını (`0.0.52` ve sonrası) açar. Atlanırsa özellik kapalı kalır, uygulama başka bir şey için SMTP’ye bağlanmaz. Ayarların anlamı: [E-Posta Raporları](#e-posta-raporları).

**Asistan için ek kurallar** (yukarıdaki [Asistan İçin Kurallar](#asistan-için-kurallar) da geçerlidir):

- Değerleri **kullanıcıdan iste**, tahmin etme. Örnek adları (`smtp.sirket.example`, `sirket.example`) gerçek değer sanma.
- SMTP parolasını sohbete, dosyaya ya da komut satırına yazdırma; Secret’ı kullanıcı aşağıdaki `read -rs` komutuyla kendi terminalinde oluşturur.
- `SMTP_TLS=none` ve `SMTP_ALLOW_PLAIN=on` yalnız kullanıcı “küme içi, şifresiz relay” dediğinde yazılır. Bir hatayı geçmek için şifrelemeyi kapatma; sertifika denetimini kapatan bir ayar zaten yoktur.
- `MAIL_ALLOWED_DOMAINS`’e yalnız kullanıcının adını verdiği alan adlarını yaz; `*`, `gmail.com` gibi genel alan adları ya da “her ihtimale karşı” eklenen alan adları yazma.
- Deneme gönderimi yalnız kullanıcının verdiği deneme adresine yapılır.

**7.1. Kullanıcıdan alınacak bilgiler**

| Bilgi | Örnek | Ayar | Not |
|---|---|---|---|
| SMTP sunucusu (ad ya da IP, port yok) | `smtp.sirket.example` | `SMTP_HOST` | Sertifika bu ada göre denetlenir; IP verilirse sertifika o IP’yi taşımalıdır. |
| Port ve bağlantı türü | `587` + STARTTLS | `SMTP_PORT`, `SMTP_TLS` | `587` → `starttls`; `465` → `tls`; küme içi şifresiz relay `25` → `none` (+ `SMTP_ALLOW_PLAIN=on`). |
| Kimlik doğrulama var mı | evet / hayır | Secret `mlops-dashboard-mail` | Relay kümeye IP ile güveniyorsa “hayır”; Secret oluşturulmaz. Microsoft 365’te hesabın “SMTP AUTH” izni açık olmalıdır. |
| Gönderen adres | `rapor@sirket.example` | `SMTP_FROM` | Sunucunun bu hesap ya da relay için kabul ettiği adres. |
| Alıcı alan adları | `sirket.example` | `MAIL_ALLOWED_DOMAINS` | Virgülle, küçük harf, birebir (`alt.sirket.example` ayrı yazılır). |
| Deneme alıcısı | `ayse.yilmaz@sirket.example` | (yalnız 7.5) | Alan adı yukarıdaki listede olmalı. |

**7.2. SMTP kimliği (yalnız kimlik doğrulama varsa).** Kullanıcı kendi terminalinde çalıştırır; parola ekrana ve kabuk geçmişine düşmez:

```sh
read -r  SMTP_USER   # kullanıcı adı, ör. rapor@sirket.example
read -rs SMTP_PASS   # parola (ekranda görünmez)
oc create secret generic mlops-dashboard-mail -n mlops-apps \
  --from-literal=username="$SMTP_USER" --from-literal=password="$SMTP_PASS"
unset SMTP_PASS
oc get secret mlops-dashboard-mail -n mlops-apps -o jsonpath='{.data}' | grep -o '"[a-z]*"'
```

Beklenen: son komut `"password"` ve `"username"` yazar (değerleri değil). Secret `APP_NAME` farklıysa `<APP_NAME>-mail` adını alır (Template’te `MAIL_SECRET_NAME`). Parola değişince yalnız bu Secret yeniden oluşturulur (`oc delete secret … && oc create secret …`) ve 7.4’teki `rollout restart` çalıştırılır.

**7.3. Ayarları yazma.** Kurulum hangi yolla yapıldıysa o dosya düzenlenir.

- **Tek dosya** (`deploy/install.prod.yaml`): `mlops-dashboard-config` ConfigMap’indeki satırlar:

  ```yaml
  MAIL_ENABLED: "on"
  SMTP_HOST: "smtp.sirket.example"        # 7.1
  SMTP_PORT: "587"
  SMTP_TLS: "starttls"
  SMTP_ALLOW_PLAIN: "off"
  SMTP_FROM: "rapor@sirket.example"
  MAIL_ALLOWED_DOMAINS: "sirket.example"
  ```

  ```sh
  oc apply --dry-run=server -f deploy/install.prod.yaml && oc apply -f deploy/install.prod.yaml
  ```

- **Parametre dosyası** (`deploy/params.prod.env`): dosyadaki yorumlu `MAIL_ENABLED`, `SMTP_*`, `MAIL_ALLOWED_DOMAINS` satırları açılıp doldurulur (aynı değerler, tırnaksız), sonra:

  ```sh
  oc process -f deploy/openshift.yaml --param-file=deploy/params.prod.env | oc apply -f -
  ```

**7.4. Yeniden başlatma ve açılış satırı.** Ayarlar ortam değişkeni olarak okunduğu için pod yeniden başlatılır:

```sh
oc rollout restart deployment/mlops-dashboard -n mlops-apps
oc rollout status deployment/mlops-dashboard -n mlops-apps --timeout=5m
oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps | grep -E "mail:|SMTP_|MAIL_"
```

Beklenen satır: `mail: on, SMTP smtp.sirket.example:587 (starttls), 1 recipient domains, SMTP AUTH: true` (Secret yoksa `SMTP AUTH: false`). Bu satır **bağlantı denemez**, yalnız ayarların okunduğunu gösterir. Pod açılmıyorsa (`CrashLoopBackOff`) önceki konteynerin logu (`oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps --previous`) ayarın hangisinin yanlış olduğunu yazar:

| Log | Düzeltme |
|---|---|
| `SMTP_HOST must be the SMTP server's host name or IP address` | Port ya da `smtp://` yazılmış; yalnız ad. |
| `SMTP_TLS=none … needs SMTP_ALLOW_PLAIN=on` | Şifresiz bağlantı istenmiyorsa `SMTP_TLS=starttls`; isteniyorsa (yalnız küme içi relay) kullanıcıya sorup `SMTP_ALLOW_PLAIN=on`. |
| `SMTP_FROM must be one bare e-mail address` | Ad içermeyen tek adres: `rapor@sirket.example`. |
| `MAIL_ALLOWED_DOMAINS is required` / `takes lower-case domain names` | En az bir alan adı, küçük harf, `@` ve `*` olmadan. |
| `SMTP_USERNAME and SMTP_PASSWORD must be given together` | Secret’ta iki anahtar da olmalı (`username`, `password`); 7.2. |

**7.5. Deneme gönderimi.** Editör olarak girilir: MLOps görünümü → **E-posta raporları** → **Yeni gönderim** → şablon **Haftalık batch raporu** (ya da LLM, LiteLLM), alıcı yalnız deneme adresi → **Kaydet** → satırda **Şimdi gönder**. Sonra:

```sh
oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps --since=5m | grep "mail: audit"
```

Beklenen: `mail: audit: sent schedule <id> (template haftalik-batch) by user "<editör>" to 1 recipients` ve deneme kutusunda “Haftalık Batch Raporu · <tarihler>” konulu e-posta (gelmediyse önce gereksiz/karantina klasörüne bakılır). Başarısızsa satır `… failed: <neden>` biçimindedir; tabloda neden ve çözüm:

| `failed:` sonrası | Anlamı | Yapılacak |
|---|---|---|
| `timeout` ya da `connection refused`, `no such host` | Pod sunucuya ulaşamıyor. | Adın küme içinden çözüldüğünü ve `SMTP_HOST:SMTP_PORT`’a çıkışın açık olduğunu (EgressFirewall, şirket güvenlik duvarı) ağ ekibiyle doğrula. NetworkPolicy çıkışı kısıtlamaz. |
| `the SMTP server does not offer STARTTLS` | Sunucu bu portta STARTTLS sunmuyor. | Sunucu 465’te TLS destekliyorsa `SMTP_TLS=tls`, `SMTP_PORT=465`. Şifresize geçme; yalnız kullanıcı küme içi relay derse 7.1’deki kural. |
| `x509: certificate signed by unknown authority` | Sunucu sertifikası kurum içi CA ile imzalı. | CA’nın imajın güvendiği listeye eklenmesi gerekir (imajı yeniden üretmek); sertifika denetimi kapatılamaz. Kullanıcıya bildir. |
| `x509: certificate is valid for …, not …` | `SMTP_HOST` sertifikadaki adla aynı değil. | Sertifikadaki adı (ya da relay’in asıl adını) `SMTP_HOST`’a yaz. |
| `SMTP AUTH failed` | Kullanıcı adı ya da parola yanlış, ya da hesapta SMTP AUTH kapalı (Microsoft 365). | 7.2’yi yeniden yap; Microsoft 365’te yöneticiden hesap için “Authenticated SMTP” izni iste. |
| `the SMTP server offers no AUTH, but SMTP_USERNAME is set` | Relay kimlik istemiyor. | Secret’ı sil (`oc delete secret mlops-dashboard-mail -n mlops-apps`), 7.4’teki yeniden başlatma. |
| `SMTP reply 530` | Sunucu önce kimlik ya da şifreleme istiyor. | 7.2 (Secret) ve `SMTP_TLS`’i kontrol et. |
| `SMTP reply 550`, `553`, `554` ya da `recipient refused` | Sunucu göndereni ya da alıcıyı reddetti (relay izni yok, `SMTP_FROM` bu hesaba ait değil). | `SMTP_FROM`’u hesabın adresiyle aynı yap ya da posta ekibinden bu adres için relay izni iste. |
| `SMTP reply 421`, `451`, `452` | Geçici ret. | Zamanlanmış gönderim aynı zaman dilimi içinde 3 kez yeniden denenir; **Şimdi gönder** bir dakika sonra yeniden denenebilir. Sürerse posta ekibine bildir. |

**7.6. Gerçek gönderimleri kurma.** Deneme geçince editörler şablonları ve gönderimleri arayüzden kurar (şablon tasarımı, metrik blokları, görünümler: [E-Posta Raporları](#e-posta-raporları)). Kapatmak için `MAIL_ENABLED: "off"` yazılıp 7.3–7.4 tekrarlanır; kayıtlı şablon ve gönderimler `mail.json`’da kalır, yeniden açınca geri gelir.

### Eski Sürümden (0.0.37) Geçiş

Nesne adları aynı olduğu için aynı `oc apply` mevcut kurulumu yerinde günceller; adres (Route host) değişmez. Değişenler:

- **Giriş zorunlu olur.** `0.0.37` girişsiz açılıyordu; yeni sürümde herkes OpenShift hesabıyla girer ve yalnızca yetki dosyasındaki grupların üyeleri veri görür. Kullanıcılara önceden duyurun; `viewers` ve `editors` listelerini geçişten önce kararlaştırın.
- Pod’a bir giriş proxy’si container’ı eklenir (`2/2`); Service portu `8443` olur; Route `reencrypt` TLS ile yayınlanır; bir NetworkPolicy ve bir proxy Secret’ı (`mlops-dashboard-proxy`) oluşur.
- Eski parametre dosyanız (`params.*.env`) varsa değerleri aynen geçerlidir; yeni zorunlu parametre yoktur, ama yetki ConfigMap’i (`mlops-dashboard-access`) pod başlamadan önce var olmalıdır. Tek dosyayla kurulumda bu ConfigMap dosyanın içindedir.

Geri dönüş (eski sürüme):

```sh
git show v0.0.37:deploy/openshift.yaml > /tmp/openshift-0.0.37.yaml
oc process -f /tmp/openshift-0.0.37.yaml --param-file=deploy/params.prod.env --ignore-unknown-parameters=true \
  -p IMAGE=<registry>/monitor:0.0.37 | oc apply -f -
oc delete networkpolicy/mlops-dashboard secret/mlops-dashboard-proxy -n mlops-apps
```

Parametre dosyanız yoksa (tek dosyayla kurduysanız) Adım 4’te alınan `mlops-dashboard-yedek.yaml` uygulanır ve aynı `oc delete` çalıştırılır. Eski sürümde giriş olmadığını unutmayın.

### Bu Ortamda Denenmemiş Olanlar

Aşağıdakiler gerçek bir cluster’da denenmedi; ilk kurulumda sorun çıkarsa önce bunlara bakın. Her birinin belirtisi ve çözümü [Sorun Giderme](#7-sorun-giderme) tablosundadır.

| Konu | Neden belirsiz |
|---|---|
| OpenShift girişi (oauth-proxy), `user:info` kapsamı, proxy’nin ilettiği `X-Forwarded-Email` başlığı | Kaynak kodundan doğrulandı; cluster’ın OAuth ayarına ve proxy sürümüne bağlıdır. |
| NetworkPolicy’nin router’a izin vermesi | Ingress controller’ın yayınlanma biçimine (HostNetwork ya da değil) bağlıdır. |
| Azure DevOps, Nexus ya da LiteLLM kurum içi bir sertifika otoritesi kullanıyorsa TLS güveni | İmajda yalnızca genel kök sertifikalar vardır. |
| Thanos sorgularının (GPU, vLLM, erişilebilirlik) gerçek metrik adlarıyla sonuç vermesi | Sahte bir Thanos ile test edildi; olmayan metriğin kartı boş kalır, sayfa bozulmaz. |
| Proje depolarının ad kalıbı ve chart’ın `inputDB`/`outputDB` anahtarlarını tam bu yazımla kullanması | Ortama özgüdür. |
| CronWorkflow’ların tabloları `INPUT_*`/`OUTPUT_*` ortam değişkenleriyle ve düz değer olarak taşıması | Ortama özgüdür; değerler parametreyle (`{{…}}`) veriliyorsa tablo gösterilmez. |
| Olmayan bir dalın Azure DevOps’ta `404` döndürmesi (“bu ortamda yok”) | Azure DevOps Services için belgelenen davranış; kurum içi sunucuda denenmedi. Başka bir kod dönerse ortam “okunamadı” görünür. |
| Batch metrikleri (`mlops_batch_*`) ve profil başına GPU sorguları | Sahte bir Thanos ile test edildi. |
| Nexus’un `HEAD` isteğini “Last downloaded” sayıp saymadığı | Nexus’a bağlıdır; [Nexus Image Kontrolü](#nexus-image-kontrolü)’ndeki adımlarla denenir. |
| İmajın kurum içi tarayıcıdan (Trivy vb.) geçmesi | Burada imaj taraması yapılmadı. |

## OpenShift Kurulumu

İki yol vardır; ikisi de aynı nesneleri kurar.

| Yol | Ne zaman | Dosya |
|---|---|---|
| **Tek dosyayla** | Tek ortam, hızlı kurulum: bir YAML doldurulur ve uygulanır. | `deploy/install.example.yaml` |
| **Parametreli** | Birden çok ortam ya da farklı namespace/ad: OpenShift Template ve ortam başına parametre dosyası. | `deploy/openshift.yaml`, `deploy/params.example.env`, `deploy/access.example.yaml` |

Komutlardaki `mlops-apps` ve `mlops-dashboard` adları varsayılan namespace ve uygulama adıdır.

### Tek Dosyayla Kurulum

```sh
cp deploy/install.example.yaml deploy/install.prod.yaml
```

Dosyada `DEĞİŞTİR` yazan satırlar doldurulur:

| Satır | Ne yazılır |
|---|---|
| `AZURE_TOKEN`, `LITELLM_MASTER_KEY` | Azure Repos PAT’i ve LiteLLM anahtarı. LiteLLM yoksa satır silinir ve `LITELLM_URL` boş bırakılır. |
| `viewers`, `managers`, `editors` | OpenShift grup adları (`oc get groups`); her grup satırı işaretlidir. Herkes için `- "*"`. Ayrıntı: [yetki dosyası](#3-yetki-dosyası). |
| `OPENSHIFT_CONSOLE_URL` | Console adresi, `https://` ile. |
| `AZURE_REPO_URL`, `AZURE_PROJECTS_PATH` | Proje listesinin deposu ve dosya yolu. |
| `NEXUS_MANIFEST_URL_TEMPLATE` | Nexus manifest adresi; `{namespace}` ve `{imageId}` aynen kalır. |
| `LITELLM_URL`, `THANOS_URL` | Ortamdaki adresler; kullanılmayan boş bırakılır. |
| `AZURE_VALUES_REPO_URL_TEMPLATE` | Proje depolarının adresi; depo adı namespace ile aynıysa `{namespace}`, proje anahtarıyla aynıysa `{project}`; kurum içi sunucuda `https://git.example.com/DefaultCollection/PROJECT/_git/{namespace}`. Ekip ve ortamlar istenmiyorsa boş bırakılır. |
| `AZURE_VALUES_OTHER_BRANCHES` | Diğer ortamların dalları (örnekte `PROD,PROD2`); yalnızca bu ortam okunacaksa boş bırakılır. `AZURE_VALUES_BRANCH` (işaretsiz, varsayılan `main`) bu ortamın dalıdır; farklıysa o da değişir. |
| `GPU_FULL_NAME`, `GPU_SHOWN_PROFILES` | Tam GPU’nun ekrandaki adı (örnekte `GH200`) ve gösterilen MIG profilleri (örnekte `1g.20gb,2g.20gb,4g.40gb`). Varsayılan için `GPU` ve boş yazılır. |
| `AZURE_SCREENS_PATH` | Ortak ekran dosyasının depodaki yolu; yönetici sayfalarını herkes için düzenlemek de bununla olur. İstenmiyorsa boş bırakılır. |
| `session_secret` | 32 karakterlik rastgele değer: `openssl rand -hex 16`. Değiştirilmezse giriş proxy’si başlamaz. |
| `image` | Kapalı ağda kurum içi registry’den, `@sha256` digest ile. |

```sh
oc apply -f deploy/install.prod.yaml          # cluster-admin ile
oc rollout status deployment/mlops-dashboard -n mlops-apps
oc get route mlops-dashboard -n mlops-apps -o jsonpath='{.spec.host}{"\n"}'
```

Doldurulmuş dosya sır içerir; `deploy/*.prod.*` adları `.gitignore` içindedir. Yetkiyi ya da bir ayarı sonradan değiştirmek için dosya düzenlenir ve aynı `oc apply` yeniden çalıştırılır: yetki listeleri pod yeniden başlamadan bir iki dakikada geçerli olur; diğer ayarlar için `oc rollout restart deployment/mlops-dashboard -n mlops-apps` gerekir. [Doğrulama](#6-doğrulama) ve [sorun giderme](#7-sorun-giderme) aşağıdadır.

`deploy/install.example.yaml`, Template’ten üretilir (`UPDATE=1 go test ./deploy/`) ve bir test ikisinin aynı kaldığını denetler.

### Parametreli Kurulum

Template ortam başına bir parametre dosyasıyla işlenir; adımlar aşağıdadır.

### Sürümler

| İmaj | Template ile uyum |
|---|---|
| `0.0.52` | Bu Template. Zamanlanmış e-posta raporları ([E-Posta Raporları](#e-posta-raporları)): editör MLOps görünümünde şablon tasarlar, günlük ya da haftalık gönderim kurar; üç hazır şablon (haftalık Batch, LLM, LiteLLM). `MAIL_ENABLED` açılmadıkça kapalıdır. **Geri dönüş:** şablonlar ve gönderimler ayrı bir dosyadadır (`mail.json`); `pages.json` 0.0.51’in okuduğu biçimde kalır (kartlarda kaydedilen grafik seçimleri de 0.0.51’in bildiği `view` ve `metric` seçenek adlarıyla saklanır), bu yüzden 0.0.51’e dönüşte sayfalar, yayınlar ve paylaşım bağlantıları korunur. 0.0.51 `mail.json`’u okumaz; `MAIL_ENABLED` kapalıyken 0.0.52 de ona dokunmaz. Dosya diskte kalır ve e-posta açık bir 0.0.52’ye geçince kullanılır. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:a82f846eb7cbda40ca47fed53ac2c7660c1fb99d21251f199b51d1ed8c367348` |
| `0.0.51` | Bu Template ile çalışır (e-posta raporu yoktur; `MAIL_*`, `SMTP_*` anahtarlarını okumaz). Ekran düzenlerken seçilen genişlik (“Yarım”, “Küçük”) artık uygulanır: tek kalan yarım kart tam satıra yayılmaz, küçük kartlar en az dört sütunlu satırda durur; Öne Çıkanlar kutunun genişliğine uyar. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:d3bd00b980f9854feb4106d2b865afcac339792e8c36efb696f91b727af770a3` |
| `0.0.50` | Bu Template ile çalışır. Dönem raporunda “Tahmin edilen satır” artık birikmiş sayacın günlük seviye farkından hesaplanır (seyrek çalışan batch işlerinde günlük `increase()` eksik sayıyordu); namespace biçiminde olmayan `model_name` değerleri de sayılır. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:99529232969706933ac079f1e4e2d60899e1dbc5b038f36339d1d93d757beb49` |
| `0.0.49` | Bu Template ile çalışır (batch satırlarını eksik sayar). Paylaşım bağlantısı birden çok sayfa gösterebilir ve `<APP_NAME>-share` Secret’ı (bir kez elle oluşturulur) varsa sonradan yeniden gösterilebilir; `EMBED_ALLOWED_ORIGINS` alt alan adı için `*.` kabul eder. **Geri dönüş:** 0.0.49 `pages.json`’a yeni alanlar yazar; 0.0.48 bunları tanımaz, dosyayı geçersiz sayıp `pages.json.bad-<unix zamanı>` adıyla kenara alır ve bütün sayfalar, yayınlar ve bağlantılar boş başlar. Dosya silinmez: geri dönüşten sonra rapor diskindeki `pages.json.bad-<unix zamanı>` yeniden `pages.json` yapılarak geri yüklenir; 0.0.48 yeni alanları yine reddedeceği için bu, 0.0.49’a yeniden geçince yapılır. Bunu istemeyen 0.0.49’da kalır. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:0618bb5661bcae6bff2fe1964bf39d3d0283b8c8cb4ac5372d2c1f7ec0e3a7c6` |
| `0.0.48` | Bu Template ile çalışır (çok sayfalı bağlantı ve bağlantıyı yeniden gösterme yoktur). Editör, bir yönetici sayfası ya da yayındaki yönetici ekranı için girişsiz açılan, süreli ya da süresiz paylaşım bağlantısı oluşturur ve Power BI panosuna web içeriği kutucuğu olarak koyabilir (`SHARE_LINKS`, `EMBED_ALLOWED_ORIGINS`, varsayılan açık ama bağlantı oluşturulana kadar girişsiz açılan bir şey yok; bağlantı `/share#<anahtar>`, anahtar hiçbir istek yolunda yer almaz; oauth-proxy’ye üç `--skip-auth-regex` satırı ve `--request-logging=false`). Tüm bağlantılar MLOps görünümündeki **Paylaşım bağlantıları** sayfasında listelenir ve iptal edilir. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:67394b85d606ce0875712b3947cd4ae41180cb0efa70f75ae676c61056a072cb` |
| `0.0.47` | Bu Template ile çalışır (paylaşım bağlantısı yoktur; `SHARE_LINKS`’i okumaz). Editör kişisel ekranını doğrudan yayınlar (rollere ya da OpenShift gruplarına; `pages.json`); yeni sürümü açılamayıp eski sürümü hizmet veren modeller “Eski sürüm çalışıyor” olarak gösterilir; `values.yaml`’da açık dağıtımı olmayan projeler hata yerine “Dağıtım kapalı” görünür; telefonda üst bar düzeltildi. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:3eeaecea7fc0563a26e2bb1cee41ed188ba58bfda6334cb14d7e41dea362b80b` |
| `0.0.46` | Bu Template ile çalışır. İndirme düzeltmesi: dosya blob adresiyle iner (büyük PDF’ler de), hazır olunca pencere açık kalır ve dosya bağlantısı gösterilir; tarayıcı otomatik indirmeyi bekletirse bağlantıya tıklamak yeter. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:71974a88d90dae9d134a03a8d2547b712875316fd55ae8d4369ba8e4823d200f` |
| `0.0.45` | Bu Template ile çalışır. Üç rol (`editors`, `managers`, `viewers`); editör yönetici sayfalarını doğrudan düzenler ve hangi rolün hangi sayfayı göreceğini seçer (`pages.json`, uygulamanın kendi diskinde; uygulamanın ilk ve tek gelen yazma isteği, yalnızca editörden `/api/pages`’e); sadeleştirilmiş beş yönetici sayfası; indirmede PDF ve PNG için tek dosya ya da konu başına ayrı dosya. Yetki dosyasına `managers:` eklenecekse önce imaj güncellenmelidir (eski imaj bu listeyi tanımaz ve açılmaz). Çok mimarili (amd64, arm64) imajın digest’i: `sha256:bf3e3134f6f22167d4ebe5a710fb0afee01c01a33c57d3ac66a7beebddf6f59a` |
| `0.0.44` | Bu Template ile çalışır (`managers:` listesi olmadan). Dışa aktarma konu başlıklı ve sayfalı: Özet, Dil Modelleri, Batch Modeller, LiteLLM Harcaması, GPU ve Kapasite, Genel Durum; PDF’te her konu yeni sayfada (yatay A4, başlık ve sayfa numarasıyla, kutular bölünmeden), PNG’de konu başına bir görsel. Dönemde verisi olmayan bir metrik 0 ve “bu dönemde veri yok” olarak gösterilir. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:67868ab0530007d60a14203803f6852d239c7193f669a36197e79b935b60195a` |
| `0.0.43` | Bu Template ile çalışır. Dönemler bugünü de kapsar (önceki dönem geçen süreye ölçeklenerek karşılaştırılır); sayılar “bin, milyon, milyar” diye yazılır; dönem seçici kapsadığı tarihlerle bir blokta; yönetici özeti “Dönemsel Rapor” ve “Genel Durum” bölümlerine ayrıldı; açık sorunlar üst barda turuncu bir butonda (üzerine gelince özet, tıklayınca liste). Çok mimarili (amd64, arm64) imajın digest’i: `sha256:d194c5b352de5386dfcb66c082e8854476530fa2b23dfb97edae253049135c3a` |
| `0.0.42` | Bu Template ile çalışır. Sayılar (istek, token, satır, harcama) zaman içinde sütun grafikle, seviyeler (GPU kullanımı) çizgiyle gösterilir. `GPU_FULL_NAME` varsayılanı `GH200`, `GPU_SHOWN_PROFILES` varsayılanı `1g.20gb,2g.20gb,4g.40gb`. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:18da84378df3e1c03306ac2e70b0216caed2e0f985f8dd9a0fb782171d862502` |
| `0.0.41` | Bu Template ile çalışır (çizgi grafikler). Dönem raporu (haftalık, iki haftalık, aylık, yıllık; batch satırı, LLM isteği ve token, LiteLLM harcaması, GPU kullanımı), Öne Çıkanlar, sayfaların görsel ve PDF olarak indirilmesi. Template rapor için bir PVC (`<APP_NAME>-report`, varsayılan `10Gi`) oluşturur ve Deployment’ı `Recreate` ile günceller; yeni anahtarlar (`REPORT_TIMEZONE`, `REPORT_DATA_DIR`) isteğe bağlıdır. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:829ad04d9064564e493aadd980e108403f7386323ece3bc946fc46a35cdc568e` |
| `0.0.40` | Bu Template ile çalışır (dönem raporunu göstermez, yeni anahtarları okumaz). Batch tabloları CronWorkflow spec’inden; ekip ve ortamlar `values.yaml` dallarından; batch metrikleri, GPU profilleri, gruplu ekranlar. Yeni anahtarlar (`AZURE_VALUES_OTHER_BRANCHES`, `GPU_FULL_NAME`, `GPU_SHOWN_PROFILES`) isteğe bağlıdır; zorunlu `REGISTRY_CHECK_METHOD` 0.0.39’dan beri vardır. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:f4c948352e95f5dc2bb4d21c7cfec31d4e4cb1ee21a09b28e9b61b0ddf973caa` |
| `0.0.39` | Bu Template ile çalışır (yeni anahtarları okumaz). Yetki, yetki dosyasındaki OpenShift gruplarıyla. Çok mimarili (amd64, arm64) imajın digest’i: `sha256:dc7a85a5800ff525a604a2b7719af86ef371685afb96095cdce1d31522e2d816` |
| `0.0.38` ve öncesi | Bu Template ile çalışmaz: pod hazır olmaz. Bu bilerek böyledir; eski imaj yetki dosyasını tanımaz ve herkese açık kalırdı. |

### 1. Proje

```sh
oc new-project mlops-apps            # varsa: oc project mlops-apps
```

### 2. Secret

Azure Repos PAT’i ve LiteLLM anahtarı bir Secret’tan okunur. Template bu Secret’ı oluşturmaz.

```sh
oc create secret generic mlops-dashboard-secrets -n mlops-apps \
  --from-literal=AZURE_TOKEN=<AZURE_PAT> \
  --from-literal=LITELLM_MASTER_KEY=<LITELLM_ANAHTARI>
```

LiteLLM kullanılmayacaksa `LITELLM_URL` boş bırakılır ve ikinci satır yazılmaz. LiteLLM’in kendi Secret’ı kullanılacaksa `LITELLM_SECRET_NAME` ve `LITELLM_SECRET_KEY` parametreleri ona göre verilir.

Paylaşım bağlantılarının anahtarı (isteğe bağlı; yoksa bir bağlantı yalnızca oluşturulurken bir kez gösterilir) ayrı bir Secret’tadır. Template bunu da oluşturmaz; bir kez oluşturulur ve hiçbir yeniden kurulum onu değiştirmez ([Paylaşım Bağlantısı Ve Power BI](#paylaşım-bağlantısı-ve-power-bi)):

```sh
oc create secret generic mlops-dashboard-share -n mlops-apps --from-literal=key="$(openssl rand -base64 32)"
```

### 3. Yetki Dosyası

```sh
cp deploy/access.example.yaml deploy/access.prod.yaml
oc get groups                        # cluster'daki gruplar
```

Dosyadaki listeler OpenShift grup adlarıyla doldurulur (`managers` isteğe bağlıdır):

```yaml
data:
  access.yaml: |
    # Uygulamayı açabilir ve yalnızca Yönetici görünümünü görür.
    viewers:
      - risk-ekibi

    # Viewers ile aynı veriyi görür; menüde editörlerin yöneticilere açtığı sayfalar listelenir.
    managers:
      - yonetim

    # Ayrıca MLOps görünümünü ve LiteLLM sayfalarını görür; ekran oluşturur, yönetici sayfalarını düzenler.
    editors:
      - mlops-team
```

```sh
oc apply -f deploy/access.prod.yaml
```

| Rol | Ne görür |
|---|---|
| viewer | Yalnızca Yönetici görünümü: editörlerin İzleyici rolüne açtığı yönetici sayfaları ve yöneticiler için hazırlanmış ortak ekranlar. |
| yönetici (`managers`) | Viewer ile aynı veri; menüde editörlerin Yönetici rolüne açtığı sayfalar. |
| editör | Her şey: MLOps görünümü, LiteLLM sayfaları, bütün yönetici sayfaları. Ekran oluşturur; yönetici sayfalarını düzenler ve kimin göreceğini seçer. |

Sık kullanılan düzenler:

| İstenen | `viewers` | `editors` |
|---|---|---|
| Belirli ekipler görsün, MLOps ekibi düzenlesin | `- yonetim`<br>`- risk-ekibi` | `- mlops-team` |
| Giriş yapabilen herkes yönetici ekranlarını görsün | `- "*"` | `- mlops-team` |
| İki ekip editör olsun | `- yonetim` | `- mlops-team`<br>`- platform-team` |
| Yalnızca editörler girsin | `[]` | `- mlops-team` |
| Giriş yapan herkes her şeyi görsün | `- "*"` | `- "*"` |

Kurallar:

- Grup adı OpenShift’teki adla birebir aynı yazılır (büyük/küçük harf dahil). Boşluk ya da virgül içeren ad tırnak içinde yazılabilir. Dizinden (LDAP/AD) eşitlenen gruplar da kullanılır.
- `*`, giriş yapabilen her OpenShift kullanıcısı demektir (tüm kimlik sağlayıcıların kullanıcıları ve `kube:admin` dahil) ve grup adlarıyla aynı listede yazılamaz. `system:authenticated` gibi sanal gruplar da aynı anlama gelir.
- Kullanıcı, girdiği listelerin en yükseğindeki rolü alır: `editors` > `managers` > `viewers`. Kimsenin iki listeye yazılması gerekmez. Boş liste (`[]`) kimseye izin vermez; `managers` hiç yazılmazsa kimse yönetici değildir.
- Yönetici ile viewer arasındaki fark yalnızca menüdeki sayfalardır, veri değil ([sayfa görünürlüğü](#yönetici-görünümü)).
- Hiçbir listede olmayan kullanıcı giriş yapabilir ama “Bu uygulamayı görme yetkiniz yok” sayfasını görür ve hiçbir veri almaz.
- Dosyada `viewers`, `managers` ve `editors` (küçük harfle) dışında anahtar ve `---` ile ayrılmış ikinci bir bölüm olamaz; yanlış yazılan anahtar hata verir, sessizce boş liste olmaz. `yes`, `no`, `on` ya da yalnızca rakamdan oluşan bir grup adı tırnak içinde yazılır.
- Bu ConfigMap’i değiştirebilen, yetkiyi de değiştirebilir: namespace’te `edit` yetkisini ve ConfigMap yazabilen otomasyon hesaplarını dar tutun. Her değişiklik pod loguna yazılır (`access: policy changed`).

**Sonradan değiştirmek:** dosya düzenlenir ve `oc apply -f deploy/access.prod.yaml` yeniden çalıştırılır. Değişiklik bir iki dakika içinde, pod yeniden başlamadan geçerli olur (ConfigMap’in pod’a ulaşması bir dakika kadar sürer, uygulama dosyayı 30 saniyede bir okur). Dosya bozuksa son geçerli hâli kullanılmaya devam eder ve hata pod loguna yazılır. Bir gruba kullanıcı eklemek ya da çıkarmak için hiçbir şey uygulamak gerekmez; değişiklik en geç bir dakikada yansır.

Grup yoksa oluşturmak için:

```sh
oc adm groups new mlops-team
oc adm groups add-users mlops-team <kullanici1> <kullanici2>
```

### 4. Parametre Dosyası

```sh
cp deploy/params.example.env deploy/params.prod.env
```

Dosyanın “ZORUNLU” bölümündeki dört değer ortama göre değiştirilir; diğerleri varsayılanla çalışır ve dosyada açıklamalarıyla durur.

| Parametre | Örnek | Açıklama |
|---|---|---|
| `OPENSHIFT_CONSOLE_URL` | `https://console-openshift-console.apps.CLUSTER.DOMAIN` | Kaynak bağlantılarının açıldığı console adresi. |
| `AZURE_REPO_URL` | `https://dev.azure.com/ORG/PROJECT/_git/REPOSITORY` | Proje listesinin durduğu depo. |
| `AZURE_PROJECTS_PATH` | `/path/to/project.json` | Depodaki proje JSON’unun yolu. |
| `NEXUS_MANIFEST_URL_TEMPLATE` | `https://nexus.example.com/.../app-{namespace}/manifests/{imageId}` | Nexus manifest adresi şablonu. |

Sık değiştirilen diğerleri:

| Parametre | Varsayılan | Açıklama |
|---|---|---|
| `IMAGE` | `mustafa12/monitor:0.0.52` | Kapalı ağda kurum içi registry’den, `@sha256` digest ile verin. |
| `ROUTE_HOST` | (boş) | Route adresi; boşsa OpenShift üretir. |
| `THANOS_URL` | `https://thanos-querier.openshift-monitoring.svc:9091` | Boşsa ölçek geçmişi, yönetici metrikleri ve vLLM metrikleri kapalıdır. |
| `LITELLM_URL` | `http://litellm:4000` | Boşsa LiteLLM sayfaları kapalıdır. |
| `ACCESS_CONFIGMAP` | `mlops-dashboard-access` | Yetki dosyasını taşıyan ConfigMap’in adı (3. adımdaki dosyadaki adla aynı). |
| `AZURE_VALUES_REPO_URL_TEMPLATE` | (boş) | Proje depoları (`…/_git/{namespace}`); projelerin ekibi ve ortamları. Boşsa kapalıdır. |
| `AZURE_VALUES_BRANCH` | `main` | Bu cluster’ın ortamının dalı (ör. `UAT`). |
| `AZURE_VALUES_OTHER_BRANCHES` | (boş) | Diğer ortamların dalları, virgülle (ör. `PROD,PROD2`). |
| `GPU_FULL_NAME` | `GH200` | Tam GPU’nun ekrandaki adı. |
| `GPU_SHOWN_PROFILES` | `1g.20gb,2g.20gb,4g.40gb` | Gösterilen MIG profilleri; boşsa hepsi. |
| `BATCH_METRICS_NAMESPACE` | (boş) | Batch metrik exporter’ının namespace’i; verilirse yalnızca oradaki seriler okunur. |
| `REPORT_TIMEZONE` | `Europe/Istanbul` | Dönem raporunun günlerini sayan saat dilimi; boşsa UTC. |
| `REPORT_STORAGE_SIZE` | `10Gi` | Dönem raporunun diskinin (`<APP_NAME>-report` PVC) boyutu. Gerekli, çünkü aylık rakamlar pod yeniden başlasa da kalmalıdır; Template diski her kurulumda oluşturur. Dosya en çok 16 MiB’tır, olağan boyutu çok daha küçüktür; 10Gi, kurumun storage class’larının verdiği olağan en küçük boyuttur ve bol pay bırakır. |
| `REPLICAS` | `1` | 1 kalmalı: dönem raporunun diski (`ReadWriteOnce`) tek pod’a bağlanır. |
| `AZURE_SCREENS_PATH` | (boş) | Ortak ekran dosyası; boşsa ortak ekranlar kapalıdır. |
| `CUSTOM_METRICS` | `off` | `on` ise ekran dosyasındaki özel metrikler çalışır. |
| `MANAGER_SHOW_PROBLEMS` | `on` | `off` ise Yönetici görünümünde sorunlar (liste, sayı, rozet) gösterilmez. |
| `SHARE_LINKS` | `on` | Editörler girişsiz açılan paylaşım bağlantısı oluşturabilir; `off` kapatır ([Paylaşım Bağlantısı Ve Power BI](#paylaşım-bağlantısı-ve-power-bi)). |
| `SHARE_SECRET_NAME` | `mlops-dashboard-share` | Paylaşım bağlantılarının anahtarını (`SHARE_LINK_KEY`, `key` alanı, en az 32 karakter) tutan Secret; editör bağlantıyı yeniden görebilir. Template oluşturmaz, bir kez elle oluşturulur ([Paylaşım Bağlantısı Ve Power BI](#paylaşım-bağlantısı-ve-power-bi)); yoksa bağlantı bir kez gösterilir. `APP_NAME` değişirse bu da verilir. |
| `EMBED_ALLOWED_ORIGINS` | `https://app.powerbi.com` | Paylaşım sayfasını çerçeveleyebilecek siteler; boşsa hiçbiri. |
| `SESSION_DURATION` | `8h0m0s` | Oturum süresi. |
| `COOKIE_SECRET` | her `oc process`’te üretilir | Sabit verilirse yeniden kurulumda oturumlar korunur. |
| `OAUTH_PROXY_IMAGE` | cluster’ın `openshift/oauth-proxy:v4.4` ImageStream’i | Mirror varsa digest ile sabitleyin. |

Parametrelerin tamamı: `oc process --parameters -f deploy/openshift.yaml`.

### 5. Uygulama

Template cluster kapsamlı nesneler (ClusterRole, ClusterRoleBinding) içerdiği için **cluster-admin** ile uygulanır.

```sh
# Önce ne oluşacağına bakın (cluster'a dokunmaz)
oc process -f deploy/openshift.yaml --param-file=deploy/params.prod.env | oc apply --dry-run=client -f -

# Uygulayın
oc process -f deploy/openshift.yaml --param-file=deploy/params.prod.env | oc apply -f -
```

Oluşan nesneler: ConfigMap, Secret (oturum çerezi anahtarı), ServiceAccount, ClusterRole ve iki ClusterRoleBinding, Deployment (uygulama + oauth-proxy), Service, Route, NetworkPolicy.

### 6. Doğrulama

```sh
oc rollout status deployment/mlops-dashboard -n mlops-apps
oc get pods -n mlops-apps -l app.kubernetes.io/name=mlops-dashboard     # 2/2 Running beklenir
oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps | grep "access:"   # okunan yetki listeleri
oc get route mlops-dashboard -n mlops-apps -o jsonpath='{.spec.host}{"\n"}'
```

Adres tarayıcıda açılır; OpenShift giriş ekranı gelir. Editör üst barda “MLOps | Yönetici” anahtarını görür; viewer doğrudan Yönetici özetine düşer ve anahtarı görmez; iki listede de olmayan kullanıcı yetki uyarısını görür.

### 7. Sorun Giderme

| Belirti | Bakılacak yer |
|---|---|
| Pod `ContainerCreating`’de kalıyor | Yetki ConfigMap’i yok: `oc get cm mlops-dashboard-access -n mlops-apps` (3. adım). |
| Pod `1/2` kalıyor ya da yeniden başlıyor | `oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps`: eksik ayarlar ve bozuk yetki dosyası açılışta tek satırda yazılır. İmaj `0.0.38` ya da daha eskiyse pod hazır olmaz. |
| “Bu uygulamayı görme yetkiniz yok” | Kullanıcı listelerdeki gruplardan hiçbirinde değil: `oc get groups`, `oc get cm mlops-dashboard-access -n mlops-apps -o yaml`. Grup adı birebir aynı yazılmalı. Üyelik en geç 1 dakikada yansır. |
| Editör yalnızca Yönetici görünümünü görüyor | Grubu `editors` listesinde mi; `oc logs ... -c dashboard \| grep "access:"`. Loglarda “token does not belong to the signed-in user” varsa proxy’nin `X-Forwarded-Email` başlığı beklenenden farklıdır; proxy sürümünü bildirin. |
| “Oturumunuz yenilenmeli” | OpenShift token’ının süresi dolmuş ya da oturum eski sürümde açılmış; “Yeniden giriş yap” yeterlidir. |
| Giriş “invalid_scope” hatası veriyor | Cluster `user:info` kapsamını tek başına kabul etmiyor: `OAUTH_SCOPE=user:info user:check-access` parametresiyle yeniden uygulayın. Daha geniş bir kapsam (`user:full`) yazmayın. |
| Bütün image kontrolleri “Hata” (`unexpected HTTP status 405` ya da `400`) | Nexus `HEAD` isteğine yanıt vermiyor: `REGISTRY_CHECK_METHOD=GET` ile yeniden uygulayın. `GET`, Nexus’ta imajın “son indirilme” zamanını güncelleyebilir. |
| Bütün image kontrolleri “Hata” (`unexpected HTTP status 302` ya da `301`) | Nexus adresi bir giriş sayfasına ya da başka bir adrese yönlendiriyor; yönlendirme izlenmez. `NEXUS_MANIFEST_URL_TEMPLATE` doğrudan manifesti veren adres olmalıdır (`curl -sI <adres>` `200` ya da `404` dönmeli). |
| Giriş ekranı gelmiyor, proxy başlamıyor | `oc logs deploy/mlops-dashboard -c oauth-proxy -n mlops-apps`; `oc get istag -n openshift oauth-proxy:v4.4` ile imajın varlığı. |
| “Thanos” kaynağı sorunlu | `oc get clusterrolebinding mlops-dashboard-mlops-apps-monitoring-view`. |
| Batch sayfasında tablolar görünmüyor | İş “tablosu belirsiz” diye işaretliyse spec kesin değildir: `entrypoint` yok ya da çözülmüyor, iki template aynı adı taşıyor, iş `templateRef`/`workflowTemplateRef` ile başka bir nesnedeki template’i çalıştırıyor, ulaşılan birden çok container `INPUT_*`/`OUTPUT_*` taşıyor, bir `onExit` ya da `hooks` kaydı bu değişkenleri taşıyan bir container’a ulaşıyor ya da spec dışına çıkıyor, `templateDefaults` taşıyor ya da bir `podSpecPatch` container’a `env`/`envFrom` veriyor veya `{{` içeriyor. Tablo görünüyor ama sunucu ya da tablo boşsa değer alanının biçiminde değildir (bağlantı dizesi gibi) ([kural](#mlops-görünümü)). Değilse tablolar CronWorkflow’dan okunur: `oc get cronworkflow <ad> -n <namespace> -o yaml` çıktısında işi çalıştıran container’da `INPUT_*` / `OUTPUT_*` ortam değişkenleri düz `value:` ile yazılmış olmalıdır. `valueFrom` ya da `{{…}}` parametresiyle verilen değer gösterilmez; görünmeyen karakter ya da satır sonu içeren değer de gösterilmez. |
| Ekip ya da ortamlar görünmüyor | Sol menüde “Proje values.yaml” kaynağının durumu; `oc logs deploy/mlops-dashboard -c dashboard -n mlops-apps \| grep "values source"`. Okunamayan her dosya için namespace, dal ve neden yazar. Depo adı kalıbı (`{namespace}` / `{project}`), dal adları (`AZURE_VALUES_BRANCH`, `AZURE_VALUES_OTHER_BRANCHES`), `AZURE_VALUES_PATH` ve PAT’in o depoları okuma yetkisi. Başka bir ortamda dalı ya da dosyası olmayan proje “yok” görünür, hata sayılmaz; bu ortamın dalında hiçbir projede dosya bulunamazsa kaynak “degraded” olur (adres, dal ya da yetki yanlıştır). Nedenler: `not valid YAML`, `anchors and aliases ... are not read`, `is not a mapping`, `HTTP 401`. `read differently by the chart`, `batchDeploys` içinde tırnaksız yazılmış ve YAML’ın sayı ya da evet/hayır saydığı bir değer demektir: proje ekibi değeri tırnak içine alır. `cannot be shown as it is`, değerde görünmeyen ya da Latin olmayan bir karakter, baştaki/sondaki boşluk ya da satır sonu demektir. Ekip adı gösterilemiyorsa dosya okunur ama ekip boş kalır. |
| Pod `ImagePullBackOff` | `oc describe pod -n mlops-apps -l app.kubernetes.io/name=mlops-dashboard`: hangi container’ın imajı çekilemiyor. Uygulama imajı için registry adresi, digest ve pull secret (`oc secrets link mlops-dashboard <secret> --for=pull -n mlops-apps`); `oauth-proxy` için `OAUTH_PROXY_IMAGE`. |
| Route `503` veriyor ya da zaman aşımına uğruyor, pod `2/2` | NetworkPolicy router’ı içeri almıyor olabilir. Ayırmak için: `oc delete networkpolicy mlops-dashboard -n mlops-apps` ve yeniden deneyin (aynı `oc apply` geri getirir). Böyle düzeliyorsa ingress controller HostNetwork ile yayınlanıyordur (`oc get ingresscontroller default -n openshift-ingress-operator -o jsonpath='{.status.endpointPublishingStrategy.type}'`); NetworkPolicy’deki `namespaceSelector` etiketine `policy-group.network.openshift.io/host-network: ""` taşıyan ikinci bir `from` kaydı eklenir. Bu kayıt 8443 portunu host-network kaynaklarına da açar; o portta giriş isteyen proxy dinlediği için kabul edilebilir. NetworkPolicy’yi silinmiş bırakmayın. |
| Pod `1/2`, `oauth-proxy` yeniden başlıyor, log’unda `cookie_secret must be 16, 24, or 32 bytes` | `session_secret` 32 karakter değil: `openssl rand -hex 16` ile üretip yeniden uygulayın, sonra `oc rollout restart deployment/mlops-dashboard -n mlops-apps`. |
| Log’da `x509: certificate signed by unknown authority` (Azure, Nexus ya da LiteLLM) | Sunucu kurum içi bir sertifika otoritesi kullanıyor. Cluster’ın güvenilen CA paketi pod’a bağlanır (burada denenmedi): `oc create configmap mlops-dashboard-trusted-ca -n mlops-apps`, `oc label configmap mlops-dashboard-trusted-ca -n mlops-apps config.openshift.io/inject-trusted-cabundle=true`, `oc set volume deployment/mlops-dashboard -n mlops-apps -c dashboard --add --name=trusted-ca --type=configmap --configmap-name=mlops-dashboard-trusted-ca --mount-path=/etc/trusted-ca --read-only`, `oc set env deployment/mlops-dashboard -n mlops-apps -c dashboard SSL_CERT_FILE=/etc/trusted-ca/ca-bundle.crt`. Kurum CA’sı cluster’ın paketinde yoksa ConfigMap, CA dosyasından oluşturulur: `oc create configmap mlops-dashboard-trusted-ca -n mlops-apps --from-file=ca-bundle.crt=<kurum-ca.pem>`. TLS doğrulaması kapatılamaz. |
| “Ortak ekranlar” uyarısı | Ekran dosyası `AZURE_SCREENS_PATH` yolunda yok (`HTTP 404`) ya da geçersiz; uyarı nedeni yazar. Boş başlangıç dosyası: `{ "version": 1, "screens": [] }`. |
| Yönetici sayfasında yapılan düzenleme başkalarında görünmüyor | Taslak yalnız tarayıcıda durur: JSON’u “Dışa aktar” ile alınıp ekran dosyasına eklenmeli ve kayıtta `"replaces"` alanı bulunmalıdır. Aynı sayfanın yerini alan iki kayıt varsa ikincisi atlanır ve “Ortak ekranlar” uyarısında yazar. |
| Bir kaynak türü görünmüyor | CRD sürümü farklı olabilir: `oc api-resources \| grep -i -E "kserve\|argoproj\|keda"`, sonra ilgili `*_RESOURCE` parametresi. |

### Güncelleme Ve Kaldırma

`0.0.38` ve öncesinden geçerken: kullanıcıların o sürümde açtığı oturumlarda token yoktur; uygulama onlardan bir kez yeniden giriş ister.

```sh
# Yeni sürüm: params dosyasında IMAGE değiştirilir, aynı komut yeniden çalıştırılır
oc process -f deploy/openshift.yaml --param-file=deploy/params.prod.env | oc apply -f -

# Kaldırma
oc process -f deploy/openshift.yaml --param-file=deploy/params.prod.env | oc delete -f -
oc delete -f deploy/access.prod.yaml
```

### Erişim Ve Yetki

- **Giriş.** Uygulama yalnızca pod içinde `127.0.0.1` üzerinde dinler; dışarıdan tek giriş oauth-proxy’dir. Kullanıcı OpenShift hesabıyla giriş yapar. Tek istisna, `SHARE_LINKS=on` iken geçerli bir [paylaşım bağlantısının](#paylaşım-bağlantısı-ve-power-bi) adresleridir: girişsiz açılır ve yalnızca o sayfanın izleyici verisini verir.
- **Yetki.** Proxy, kullanıcının OpenShift oturum token’ını uygulamaya iletir; uygulama bu token ile OpenShift’e kullanıcının kim olduğunu sorar (`users/~`) ve yanıttaki grupları yetki dosyasındaki listelerle karşılaştırır. Token’ın, proxy’nin giriş yaptırdığı kullanıcıya ait olması gerekir; başkasının token’ı kabul edilmez. Token yalnızca bu soru için kullanılır; loglanmaz ve saklanmaz. Kapsamı `user:info` olduğundan kullanıcının kimliğini okumaktan başka bir işe yaramaz. Yanıt bir dakika saklanır. OpenShift’e ulaşılamazsa kullanıcı yalnızca `*` ile herkese verilmiş olanı alır ve arayüz yeniden dener; token’ın süresi dolmuşsa arayüz yeniden giriş ister.
- **Sunucunun viewer’a vermediği.** Yönetici (`managers`) her konuda viewer gibi işlem görür. Listelerin hiçbirinde olmayan kullanıcıya hiçbir veri ucu yanıt vermez (`403`). Viewer’a `/api/litellm` (anahtarlar, takımlar, kullanıcılar) ve `/api/history` (dakikalık replika geçmişi) kapalıdır; `/api/dashboard` yanıtından imajlar, storage adresleri, veritabanı sunucuları, işlerin deney kimliği ve satır sınırı, proje açıklamaları ve `values.yaml` kayıtları, node adları, cluster’ın ham hata metinleri, console bağlantıları ve registry adresleri çıkarılır; `/api/screens` yalnızca yöneticiler için hazırlanmış ve kullanıcının gruplarına açık ekranları, grup listesi olmadan verir; `/api/insight` özel metriklerden yalnızca o ekranlardakileri verir. Yani viewer, API’yi doğrudan çağırsa da Yönetici görünümünün gösterdiğinden fazlasını alamaz.
- **Viewer’ın gördüğü.** Model ve iş adları, namespace’leri, ekipleri, durumları, replika ve GPU sayıları, ölçek planı, kullanım ve erişilebilirlik rakamları, modellerin endpoint adresleri, işlerin tablo adları (sunucusuz) ya da tablolarının belirsiz olduğu, projelerin hangi ortamlarda kurulu olduğu, batch metrikleri, dönem raporunun toplamları (model ve model grubu başına satır, istek, token ve harcama): Yönetici görünümünün içeriği. `viewers` listesine `*` yazmak bu bilgiyi giriş yapabilen herkese açar.
- **Arayüz kuralı olan.** Kişisel ekranlar tarayıcıda durduğu için “ekranı yalnızca editör oluşturur” kuralı arayüz kuralıdır. Hangi yönetici sayfasının hangi rolün menüsünde görüneceği de bir düzen kuralıdır, veri sınırı değildir: sunucu `/api/pages` yanıtında sayfayı gizler, ama sayfanın kullandığı veri uçları yönetici ve viewer’a aynı veriyi verir. Sunucudaki yazma uçları (`/api/pages/<id>`, `/api/pages/screens/<id>`, `/api/pages/shares`) yalnızca editöre açıktır.
- **Oturum.** `SESSION_DURATION` kadar sürer (varsayılan 8 saat); süre dolunca açık sayfanın yenilenmesi gerekir. Gruptan çıkarılan kullanıcı yetkisini en geç bir dakikada kaybeder.
- **Ağ.** Route TLS (reencrypt) ve HSTS ile yayınlanır. NetworkPolicy pod’a yalnızca OpenShift router’dan ve yalnızca proxy portundan erişim verir. Çıkış trafiği kısıtlanmaz; isteniyorsa EgressFirewall ile API sunucusu, OAuth adresi, Azure DevOps, Nexus ve DNS’e izin verin.

### RBAC

ServiceAccount’a ClusterRole ile yalnızca `list` ve `watch` izni verilir:

- `argoproj.io`: `cronworkflows`, `workflows`
- core: `pods`, `namespaces`
- `serving.kserve.io`: `inferenceservices`, `servingruntimes`, `llminferenceservices`
- `keda.sh`: `scaledobjects`

Metrikler için ServiceAccount ayrıca OpenShift’in hazır `cluster-monitoring-view` ClusterRole’üne bağlanır (Thanos querier’dan yalnızca okuma). Yetki kontrolü için ServiceAccount’a ek izin verilmez ve Role/RoleBinding oluşturulmaz: kullanıcının grupları kullanıcının kendi token’ıyla okunur. Açılışta her API discovery ile kontrol edilir: cluster’da sunulmayan bir kaynak atlanır, loglanır ve kaynak durumunda gösterilir.

## Güvenlik

Kod, imaj ve kurulum bağımsız bir güvenlik incelemesinden geçirildi; bulgular, yapılan düzeltmeler, kabul edilen riskler ve her düzeltmenin testi [docs/guvenlik-incelemesi.md](docs/guvenlik-incelemesi.md) içindedir. Özet:

- Giriş OpenShift OAuth ile zorunludur (tek istisna, açıkça açılırsa paylaşım bağlantılarıdır: [Paylaşım Bağlantısı Ve Power BI](#paylaşım-bağlantısı-ve-power-bi)); erişim OpenShift gruplarıyla verilir ve LiteLLM verisi (dönem raporundaki model grubu toplamları dışında) yalnızca editörlere açıktır; uygulama salt okunurdur: dışarıya yalnızca `GET`/`HEAD` gönderebilir, `GET` dışında yalnızca editörün yönetici sayfası kaydını, ekran yayınlamasını, paylaşım bağlantılarını ve e-posta ayarlarını (`PUT`/`DELETE /api/pages/<id>` ve `/api/pages/screens/<id>`, `POST`/`DELETE /api/pages/shares`, `/api/mail`, CSRF korumalı) kabul eder ve yazdığı yalnızca kendi diskindeki üç dosyadır, `report.json`, `pages.json` ve `mail.json` ([Salt Okunur Çalışma](#salt-okunur-çalışma)).
- Tarayıcıdan gelen hiçbir değer bir PromQL sorgusuna, başka bir sistemin adresine ya da HTML’e ulaşmaz.
- Her yanıtta Content-Security-Policy, `nosniff`, `X-Frame-Options: DENY` ve `Referrer-Policy` başlıkları vardır; farklar: paylaşım adresleri `EMBED_ALLOWED_ORIGINS`’teki sitelerce çerçevelenebilir (orada `X-Frame-Options` yoktur), e-posta önizlemesi yalnız uygulamanın kendi sayfasında, `sandbox` ile çerçevelenir.
- E-posta raporları (`MAIL_ENABLED`, varsayılan kapalı) yalnız `SMTP_HOST:SMTP_PORT`’a, TLS 1.2+ ve sertifika denetimiyle, yalnız `MAIL_ALLOWED_DOMAINS` içindeki alıcılara, izleyicinin gördüğü özet veriyle gider ([E-Posta Raporları](#e-posta-raporları)).
- İmaj distroless, root olmayan kullanıcıyla ve salt okunur dosya sistemiyle çalışır; base image’lar digest ile sabitlenmiştir.

## Geliştirme

Go 1.26 ve Node.js 22 gerekir.

```sh
# Arayüzü dummy verilerle çalıştırma (backend gerekmez)
cd web && npm ci && npm run dev              # http://localhost:5173
DEMO_THANOS=off npm run dev                  # Thanos kapalıyken görünüm
DEMO_SCREENS=off npm run dev                 # ortak ekran dosyası yokken görünüm
DEMO_ROLE=viewer npm run dev                 # viewer rolünün gördüğü (DEMO_ROLE=none: yetkisiz kullanıcı)
DEMO_ROLE=viewer DEMO_GROUPS=mlops npm run dev  # mlops grubundaki viewer: gruba yayınlanmış ekranı da görür

# Testler ve build
go vet ./... && go test -race -count=1 ./...
npm test --prefix web
npm run build --prefix web
docker buildx build --platform linux/amd64,linux/arm64 -t <registry>/monitor:<sürüm> --push .
```

`npm run dev`, Vite dev sunucusunda `/api/*` isteklerini `web/src/mock/` içindeki dummy veriyle yanıtlar. Bu dosyalar yalnızca dev sunucusunda yüklenir, production bundle’a girmez.

| Paket | Görev |
|---|---|
| `cmd/dashboard` | Kaynakları başlatır, `/api` yollarını bağlar; `probe` alt komutu container probe’udur. |
| `internal/config` | Ortam değişkenlerini okur ve doğrular. |
| `internal/cluster` | Informer watcher’ı; cache’e yalnızca okunan alanları alır. |
| `internal/access` | Yetki dosyasını okur, kullanıcının OpenShift gruplarını kullanıcının token’ıyla öğrenir ve rolünü belirler: `GET /api/me`, tüm API’nin ve editöre özel uçların koruması. |
| `internal/azure` | Azure Repos’tan tek dosya okur (proje listesi, ekran dosyası, projelerin `values.yaml`’ı). |
| `internal/projects` | Proje JSON’unu namespace listesine çevirir. |
| `internal/values` | Her projenin `values.yaml` dosyasını her ortamın dalında okur: ekip, ad, açıklama ve `batchDeploys` kayıtları. |
| `internal/display` | Başkasının yazdığı bir adın gösterilebilir olup olmadığı kuralı (`values.yaml`, CronWorkflow ortam değişkenleri). |
| `internal/yamlsafe` | Başkasının yazdığı küçük YAML dosyalarını (yetki dosyası, `values.yaml`) açmadan okur: alias yok, tek belge, sınırlı boyut, anahtarlar harfi harfine. |
| `internal/screens` | Ortak ekran dosyasını doğrular: `GET /api/screens`. |
| `internal/pages` | Editörlerin düzenlediği yönetici sayfaları ve kimin göreceği (`pages.json`): `GET /api/pages`, `PUT`/`DELETE /api/pages/<id>`; e-posta şablonları, gönderimleri ve zamanlayıcı (`mail.json`, `/api/mail`). |
| `internal/datafile` | Uygulamanın dosya yazan tek yeri: `REPORT_DATA_DIR` içinde tüm dosyayı geçici dosya ve yeniden adlandırmayla yazar, bozuk dosyayı kenara alır. |
| `internal/batch` | CronWorkflow satırları, işlerin tabloları (ortam değişkenlerinden), çalışma geçmişi ve image kontrolleri. |
| `internal/serving` | Modelleri sınıflandırır, runtime’ı çözer, KEDA planını hesaplar. |
| `internal/schedule` | Cron ifadelerini hata vermeden ayrıştırır. |
| `internal/registry` | Nexus manifest kontrolü ve TTL cache. |
| `internal/thanos` | Thanos için salt okunur istemci. |
| `internal/history` | Ölçek geçmişi (plan ve gerçek replika): `GET /api/history`. |
| `internal/insight` | Yönetici metrikleri ve özel metrikler: `GET /api/insight`. |
| `internal/dashboard` | Küme anlık görüntüsü: `GET /api/dashboard` (viewer’a yalnızca Yönetici görünümünün kullandığı kısım). |
| `internal/litellm` | LiteLLM listeleri, izinli alanlarla: `GET /api/litellm`. |
| `internal/webui` | Arayüz dosyaları, güvenlik başlıkları, ortak JSON yanıtı. |
| `internal/readonly` | Bütün istemcilerin üzerine kurulduğu taşıyıcı: `GET` ve `HEAD` dışındaki istekleri göndermeden reddeder. |
| `web/src` | React arayüzü: `pages/` (MLOps), `exec/` (yönetici görünümü, kart kataloğu, ekran düzenleyici), `litellm/`, `components/`, `lib/`. |

## Durum Kuralları

- **Model durumu** kaynağın `Ready` condition’ından gelir: `True` → Hazır, `False` → Hazır değil (reason/message gösterilir), condition yoksa Bilinmiyor.
- **Ayrılan GPU** = replika başına GPU limiti (yoksa request) × şu an GPU tutan replika sayısı (bir node’a yerleşmiş, `Running` ya da `Pending` predictor pod’ları). Pod bilgisi yoksa `minReplicas` (belirtilmemişse 1) kullanılır. MIG dilimleri profil bazında ayrı sayılır.
- **Zaman bazlı ölçekleme (KEDA):** Modelin iş yükünü (`<model>-predictor`, `<model>-kserve` ya da modelin adı) hedefleyen ScaledObject modele bağlanır. Her saatin hedef replikası, o saatte aktif cron tetikleyicilerinin en büyük `desiredReplicas` değeridir; hiçbiri aktif değilse `minReplicaCount` geçerlidir ve sonuç `maxReplicaCount` ile sınırlanır. Bir pencere, KEDA’daki gibi sonraki bitişi sonraki başlangıcından önce geliyorsa aktiftir. Sağlıklı replika, tüm container’ları hazır olan `Running` predictor pod sayısıdır. Hedef değiştikten sonraki 10 dakika ölçek artışı sayılır, sorun sayılmaz.
- **Plan ve gerçek (Thanos):** Hedef replika `kube_deployment_spec_replicas`, sağlıklı replika `kube_deployment_status_replicas_available` metriğinden 1 dakika çözünürlükle okunur. Açılışta son 7 gün günlük parçalar hâlinde, sonra dakikada bir yalnızca son dakikalar okunur; bir parça başarısız olursa öncekiler korunur. Aynı yöndeki ardışık hedef değişiklikleri (ör. KEDA’nın 0→1→N adımı) tek ölçek olayıdır; gecikme, sağlıklı replikanın son hedefe ulaştığı ana kadar geçen süredir. Thanos’un “hâlâ hedefin altında” dediği bir olay, canlı pod’lar hedefi karşılıyorsa gösterilmez. Yalnızca Deployment hedefleyen ScaledObject’lerin geçmişi vardır; başka türde hedef (ör. LeaderWorkerSet) arayüzde belirtilir.
- **Batch:** Bir CronWorkflow’un en yeni 50 çalışması okunur; daha eskiler geçmişte görünmez. En çok 20 zamanlama okunur. Gösterilemeyen bir zamanlama ya da timezone (görünmeyen karakter, zamanlamada 100, timezone’da 64 bayttan uzun) iletilmez, satırda neden yazar. CronWorkflow’un son çalışması `workflows.argoproj.io/scheduled-time` annotation’ına, yoksa oluşturulma zamanına göre seçilir. Sonraki çalışma CronWorkflow timezone’uyla hesaplanır; timezone yoksa UTC varsayılır ve uyarı gösterilir. Okunamayan bir zamanlama yalnızca kendi satırında hata olarak görünür.
- **Kaynak durumları** (küme, pod’lar, proje listesi, Nexus, Thanos) ve son başarılı güncellenme zamanları sol menünün altında gösterilir.
